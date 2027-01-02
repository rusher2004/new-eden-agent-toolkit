package sde

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/ulikunitz/xz"
)

const testUserAgent = "neat-test/0.1"

// testStart is when the first process of a test syncs.
var testStart = time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

// sourceURLs is where a Store under test downloads from.
type sourceURLs struct {
	dump, referenceData, referenceDataIndex, esiScrape, esiScrapeIndex string
}

// openAt opens a Store over dbPath whose clock stands still at now, closed
// when the test ends.
func openAt(t *testing.T, dbPath string, now time.Time, urls sourceURLs) *Store {
	t.Helper()
	s, err := Open(dbPath, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	s.dumpURL = urls.dump
	s.referenceDataURL, s.referenceDataIndexURL = urls.referenceData, urls.referenceDataIndex
	s.esiScrapeURL, s.esiScrapeIndexURL = urls.esiScrape, urls.esiScrapeIndex
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return s
}

// nextProcess opens prev's cache as a neat process started a day later would,
// when every source is due a check again.
func nextProcess(t *testing.T, prev *Store) *Store {
	t.Helper()
	return openAt(t, prev.dbPath, prev.now().Add(24*time.Hour), sourceURLs{
		dump:          prev.dumpURL,
		referenceData: prev.referenceDataURL, referenceDataIndex: prev.referenceDataIndexURL,
		esiScrape: prev.esiScrapeURL, esiScrapeIndex: prev.esiScrapeIndexURL,
	})
}

// buildDumpGzip builds a minimal valid sqlite file (testSchema, no rows) and
// gzips it, standing in for fuzzwork's latest-sqlite.db.gz.
func buildDumpGzip(t *testing.T) []byte {
	t.Helper()
	srcPath := filepath.Join(t.TempDir(), "src.db")
	db, err := sql.Open("sqlite", srcPath)
	if err != nil {
		t.Fatalf("open source db: %v", err)
	}
	if _, err := db.Exec(testSchema); err != nil {
		t.Fatalf("apply schema to source db: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO invTypes (typeID, groupID, typeName, published) VALUES (587, 25, 'Rifter', 1)`); err != nil {
		t.Fatalf("seed source db: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO chrRaces (raceID, raceName) VALUES (1, 'Caldari'); INSERT INTO eveGraphics (graphicID, graphicFile) VALUES (2, 'res:/a.red')`); err != nil {
		t.Fatalf("seed source db: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close source db: %v", err)
	}
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatalf("read source db: %v", err)
	}

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		t.Fatalf("gzip source db: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
	return buf.Bytes()
}

// buildEsiScrapeArchive builds a minimal esi-scrape tar.xz containing only
// the two members sync() still reads (races.en-us.yaml, graphics.yaml).
func buildEsiScrapeArchive(t *testing.T) []byte {
	t.Helper()
	files := map[string]string{
		esiScrapePathPrefix + "races.en-us.yaml": "- race_id: 1\n  alliance_id: 500001\n",
		esiScrapePathPrefix + "graphics.yaml":    "\"2\":\n  sof_dna: \"caldari:caldari:cal\"\n",
	}

	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(content)), Mode: 0o600}); err != nil {
			t.Fatalf("write tar header %s: %v", name, err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("write tar content %s: %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}

	var xzBuf bytes.Buffer
	xw, err := xz.NewWriter(&xzBuf)
	if err != nil {
		t.Fatalf("create xz writer: %v", err)
	}
	if _, err := xw.Write(tarBuf.Bytes()); err != nil {
		t.Fatalf("write xz content: %v", err)
	}
	if err := xw.Close(); err != nil {
		t.Fatalf("close xz writer: %v", err)
	}
	return xzBuf.Bytes()
}

// buildReferenceDataArchive builds a minimal reference-data tar.xz containing
// a types.json with one type that has a radius and one that doesn't, standing
// in for EVE Ref's reference-data-latest.tar.xz.
func buildReferenceDataArchive(t *testing.T) []byte {
	t.Helper()
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	content := []byte(`{"587": {"type_id": 587, "radius": 31.0}, "34": {"type_id": 34}}`)
	if err := tw.WriteHeader(&tar.Header{Name: "types.json", Size: int64(len(content)), Mode: 0o600}); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("write tar content: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
	var xzBuf bytes.Buffer
	xw, err := xz.NewWriter(&xzBuf)
	if err != nil {
		t.Fatalf("create xz writer: %v", err)
	}
	if _, err := xw.Write(tarBuf.Bytes()); err != nil {
		t.Fatalf("write xz content: %v", err)
	}
	if err := xw.Close(); err != nil {
		t.Fatalf("close xz writer: %v", err)
	}
	return xzBuf.Bytes()
}

// serveBody starts an httptest server that answers HEAD with just an ETag and
// GET with body.
func serveBody(t *testing.T, etag string, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Method != http.MethodHead {
			w.Write(body)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// testServers wires up three httptest servers standing in for fuzzwork's
// dump, EVE Ref's reference-data export, and EVE Ref's esi-scrape export, and
// returns a Store pointed at them plus the dump's ETag.
func testServers(t *testing.T) (store *Store, dumpEtag string) {
	t.Helper()

	dumpBody := buildDumpGzip(t)
	dumpEtag = `"dump-etag-1"`
	dumpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", dumpEtag)
		if r.Method == http.MethodHead {
			return
		}
		w.Write(dumpBody)
	}))
	t.Cleanup(dumpSrv.Close)

	scrapeBody := buildEsiScrapeArchive(t)
	scrapeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"scrape-etag-1"`)
		if r.Method == http.MethodHead {
			return
		}
		w.Write(scrapeBody)
	}))
	t.Cleanup(scrapeSrv.Close)
	refSrv := serveBody(t, `"ref-etag-1"`, buildReferenceDataArchive(t))

	dbPath := filepath.Join(t.TempDir(), "eve.db")
	store = openAt(t, dbPath, testStart, sourceURLs{dump: dumpSrv.URL, referenceData: refSrv.URL, esiScrape: scrapeSrv.URL})
	// openAt closes the Store when the test ends, but a leftover open
	// *sql.DB handle blocks a later rename/delete of the same
	// file on Windows (unlike POSIX, which allows unlinking/renaming an
	// open file) -- a test must also close it before constructing any "second
	// process" Store pointed at the same dbPath (see nextProcess).
	return store, dumpEtag
}

func TestSync_FirstRun_DownloadsDumpAndAugmentation(t *testing.T) {
	store, dumpEtag := testServers(t)

	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("sync returned error: %v", err)
	}

	if store.db == nil {
		t.Fatal("sync did not open a db connection")
	}
	var name string
	if err := store.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 587`).Scan(&name); err != nil {
		t.Fatalf("query downloaded db: %v", err)
	}
	if name != "Rifter" {
		t.Errorf("typeName = %q, want Rifter", name)
	}

	if r, ok := store.typeRadii[587]; !ok || r != 31.0 {
		t.Errorf("typeRadii[587] = %v, %v, want 31, true", r, ok)
	}
	if _, ok := store.typeRadii[34]; ok {
		t.Error("typeRadii[34] present, want omitted for a type with no radius in reference-data")
	}
	if a, ok := store.raceAlliances[1]; !ok || a != 500001 {
		t.Errorf("raceAlliances[1] = %v, %v, want 500001, true", a, ok)
	}
	if dna, ok := store.graphicSofDNA[2]; !ok || dna != "caldari:caldari:cal" {
		t.Errorf("graphicSofDNA[2] = %v, %v, want caldari:caldari:cal, true", dna, ok)
	}

	meta, err := store.readMeta()
	if err != nil {
		t.Fatalf("readMeta returned error: %v", err)
	}
	if meta.DumpVersion != dumpEtag || meta.SchemaVersion != schemaVersion {
		t.Errorf("meta = %+v, want DumpVersion=%s SchemaVersion=%s", meta, dumpEtag, schemaVersion)
	}
}

func TestSync_UnchangedDump_SkipsRedownload(t *testing.T) {
	store, dumpEtag := testServers(t)
	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("first sync returned error: %v", err)
	}
	firstInfo, err := os.Stat(store.dbPath)
	if err != nil {
		t.Fatalf("stat db after first sync: %v", err)
	}

	// A second Store pointed at the same dbPath/metaPath, simulating a new
	// process starting up with an already-synced cache on disk -- close the
	// first store first, exactly as a real prior process would have exited
	// (and released its file handle) before this one starts.
	store.Close()
	second := nextProcess(t, store)
	if err := second.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("second sync returned error: %v", err)
	}
	secondInfo, err := os.Stat(second.dbPath)
	if err != nil {
		t.Fatalf("stat db after second sync: %v", err)
	}
	if !firstInfo.ModTime().Equal(secondInfo.ModTime()) {
		t.Error("db file was rewritten on an unchanged-ETag sync, want it left untouched")
	}
	if second.db == nil {
		t.Error("second sync did not open a db connection to the existing file")
	}

	_ = dumpEtag
}

func TestSync_MissingDBFile_ReDownloadsDespiteUnchangedMeta(t *testing.T) {
	store, _ := testServers(t)
	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("first sync returned error: %v", err)
	}

	// Simulate a user deleting eve.db to reclaim disk space while meta.json
	// survives untouched -- the desync case that used to leave sync()
	// thinking nothing changed, skipping the download, and opening a fresh,
	// table-less sqlite file at s.dbPath instead. Close store first -- an
	// open handle would block the delete on Windows the same way it'd block
	// a rename, and a real user reclaiming disk space implies the process
	// that had the file open already exited.
	store.Close()
	if err := os.Remove(store.dbPath); err != nil {
		t.Fatalf("remove db file: %v", err)
	}

	second := nextProcess(t, store)
	if err := second.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("second sync returned error: %v", err)
	}
	if second.db == nil {
		t.Fatal("second sync did not open a db connection")
	}

	var name string
	if err := second.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 587`).Scan(&name); err != nil {
		t.Fatalf("query re-downloaded db: %v", err)
	}
	if name != "Rifter" {
		t.Errorf("typeName = %q, want Rifter", name)
	}
}

func TestSync_ChangedETag_Redownloads(t *testing.T) {
	// TestSync_UnchangedDump_SkipsRedownload covers "ETag unchanged, skip";
	// this covers the other half of the freshness mechanism -- a genuinely
	// new remote ETag must trigger a real re-download, not just avoid
	// re-downloading forever. See PR #14 review suggestions.
	firstBody := buildDumpGzip(t) // seeds typeID 587 "Rifter"
	secondSrcPath := filepath.Join(t.TempDir(), "second.db")
	secondDB, err := sql.Open("sqlite", secondSrcPath)
	if err != nil {
		t.Fatalf("open second source db: %v", err)
	}
	if _, err := secondDB.Exec(testSchema); err != nil {
		t.Fatalf("apply schema to second source db: %v", err)
	}
	if _, err := secondDB.Exec(`INSERT INTO invTypes (typeID, groupID, typeName, published) VALUES (588, 25, 'Slasher', 1)`); err != nil {
		t.Fatalf("seed second source db: %v", err)
	}
	if err := secondDB.Close(); err != nil {
		t.Fatalf("close second source db: %v", err)
	}
	secondRaw, err := os.ReadFile(secondSrcPath)
	if err != nil {
		t.Fatalf("read second source db: %v", err)
	}
	var secondBuf bytes.Buffer
	gz := gzip.NewWriter(&secondBuf)
	if _, err := gz.Write(secondRaw); err != nil {
		t.Fatalf("gzip second source db: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
	secondBody := secondBuf.Bytes()

	etag := `"dump-etag-1"`
	dumpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		if r.Method == http.MethodHead {
			return
		}
		if etag == `"dump-etag-1"` {
			w.Write(firstBody)
		} else {
			w.Write(secondBody)
		}
	}))
	t.Cleanup(dumpSrv.Close)
	scrapeBody := buildEsiScrapeArchive(t)
	scrapeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"scrape-etag-1"`)
		if r.Method != http.MethodHead {
			w.Write(scrapeBody)
		}
	}))
	t.Cleanup(scrapeSrv.Close)

	dbPath := filepath.Join(t.TempDir(), "eve.db")
	store := openAt(t, dbPath, testStart, sourceURLs{dump: dumpSrv.URL, referenceData: serveBody(t, `"ref-etag-1"`, buildReferenceDataArchive(t)).URL, esiScrape: scrapeSrv.URL})
	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("first sync returned error: %v", err)
	}
	var name string
	if err := store.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 587`).Scan(&name); err != nil {
		t.Fatalf("query db after first sync: %v", err)
	}
	if name != "Rifter" {
		t.Fatalf("typeName = %q, want Rifter after first sync", name)
	}

	// The remote ETag genuinely changes -- a new dump was published. Close
	// store first: a real prior process would have exited (releasing its
	// file handle) before a new one starts and finds the fresh ETag, and an
	// open handle would block the rename below on Windows regardless.
	store.Close()
	etag = `"dump-etag-2"`
	second := nextProcess(t, store)
	if err := second.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("second sync returned error: %v", err)
	}

	var count int
	if err := second.db.QueryRow(`SELECT COUNT(*) FROM invTypes WHERE typeID = 587`).Scan(&count); err != nil {
		t.Fatalf("query old row after second sync: %v", err)
	}
	if count != 0 {
		t.Error("typeID 587 still present after a changed-ETag re-download, want the old dump's content replaced")
	}
	if err := second.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 588`).Scan(&name); err != nil {
		t.Fatalf("query new row after second sync: %v", err)
	}
	if name != "Slasher" {
		t.Errorf("typeName = %q, want Slasher (the new dump's content)", name)
	}

	meta, err := second.readMeta()
	if err != nil {
		t.Fatalf("readMeta returned error: %v", err)
	}
	if meta.DumpVersion != etag {
		t.Errorf("meta.DumpVersion = %q, want %q", meta.DumpVersion, etag)
	}
}

func TestSync_DumpFetchFails_LeavesDBNil(t *testing.T) {
	const nowhere = "http://127.0.0.1:0/does-not-exist"
	store := openAt(t, filepath.Join(t.TempDir(), "eve.db"), testStart, sourceURLs{dump: nowhere, referenceData: nowhere, esiScrape: nowhere})

	err := store.sync(context.Background(), testUserAgent)
	if err == nil {
		t.Fatal("sync returned nil error, want an error when the dump can't be fetched")
	}
	if store.db != nil {
		t.Error("db was opened despite a failed dump fetch")
	}
}

func TestSync_CorruptDBFile_ReDownloadsAndSelfHeals(t *testing.T) {
	store, _ := testServers(t)
	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("first sync returned error: %v", err)
	}

	// Simulate a corrupt/truncated eve.db that still exists on disk (unlike
	// TestSync_MissingDBFile_ReDownloadsDespiteUnchangedMeta, which deletes
	// the file outright) -- sql.Open+Ping alone can't tell this apart from a
	// real database, since SQLite creates a valid empty schema for any
	// zero-byte file. Close store first: an open handle would block the
	// rewrite below on Windows, and this simulates the file being corrupted
	// (e.g. by a crash) after the process that had it open is already gone.
	store.Close()
	if err := os.WriteFile(store.dbPath, []byte("not a real sqlite file"), 0o600); err != nil {
		t.Fatalf("corrupt db file: %v", err)
	}

	second := nextProcess(t, store)
	if err := second.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("second sync returned error: %v", err)
	}
	if second.db == nil {
		t.Fatal("second sync did not open a db connection")
	}

	var name string
	if err := second.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 587`).Scan(&name); err != nil {
		t.Fatalf("query re-downloaded db: %v", err)
	}
	if name != "Rifter" {
		t.Errorf("typeName = %q, want Rifter", name)
	}
}

func TestSync_VersionCheckFailsWithExistingCache_ContinuesServingIt(t *testing.T) {
	store, _ := testServers(t)
	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("first sync returned error: %v", err)
	}

	// A second Store pointed at the same already-synced files, but with a
	// dumpURL that can never be reached -- simulating a transient network
	// failure (a HEAD timeout, a DNS blip) on a process that already has a
	// perfectly good cache on disk. This must not leave db nil for the rest
	// of the process's life. Close store first (a real new process
	// wouldn't inherit the prior one's open handle), then let second open
	// its own connection to the same, untouched file.
	store.Close()
	second := nextProcess(t, store)
	second.dumpURL = "http://127.0.0.1:0/unreachable"
	if err := second.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("sync returned error: %v, want nil (should fall back to the existing cache)", err)
	}
	if second.db == nil {
		t.Fatal("sync left db nil despite a usable pre-existing cache on disk")
	}

	var name string
	if err := second.db.QueryRow(`SELECT typeName FROM invTypes WHERE typeID = 587`).Scan(&name); err != nil {
		t.Fatalf("query existing cache: %v", err)
	}
	if name != "Rifter" {
		t.Errorf("typeName = %q, want Rifter", name)
	}
	if r, ok := second.typeRadii[587]; !ok || r != 31.0 {
		t.Errorf("typeRadii[587] = %v, %v, want 31, true (augmentation must still run when falling back to the existing cache)", r, ok)
	}
	if second.raceAlliances == nil {
		t.Error("raceAlliances = nil, want esi-scrape augmentation to still run when falling back to the existing cache")
	}
}

func TestSync_ReferenceDataFetchFails_DumpStillSucceeds(t *testing.T) {
	store, _ := testServers(t)
	store.referenceDataURL = "http://127.0.0.1:0/does-not-exist"

	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("sync returned error: %v", err)
	}
	if store.db == nil {
		t.Error("dump sync did not proceed despite reference-data fetch failure")
	}
	if store.typeRadii != nil {
		t.Errorf("typeRadii = %v, want nil after a failed reference-data fetch", store.typeRadii)
	}
	if store.raceAlliances == nil {
		t.Error("raceAlliances = nil, want esi-scrape augmentation unaffected by a reference-data failure")
	}
}

func TestSync_EsiScrapeFetchFails_DumpStillSucceeds(t *testing.T) {
	store, _ := testServers(t)
	store.esiScrapeURL = "http://127.0.0.1:0/does-not-exist"

	if err := store.sync(context.Background(), testUserAgent); err != nil {
		t.Fatalf("sync returned error: %v", err)
	}
	if store.db == nil {
		t.Error("dump sync did not proceed despite esi-scrape fetch failure")
	}
	if store.raceAlliances != nil {
		t.Errorf("raceAlliances = %v, want nil after a failed esi-scrape fetch", store.raceAlliances)
	}
	if store.graphicSofDNA != nil {
		t.Errorf("graphicSofDNA = %v, want nil after a failed esi-scrape fetch", store.graphicSofDNA)
	}
}

// cancelAfterBody cancels once the response body has been read in full, so the
// interruption lands after the download, while the dump is decompressed.
type cancelAfterBody struct{ cancel context.CancelFunc }

func (c cancelAfterBody) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	if err := errors.Join(err, resp.Body.Close()); err != nil {
		return nil, err
	}
	c.cancel()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

func TestDownloadDump_CancelledWhileDecompressing_LeavesNoTempFile(t *testing.T) {
	store, _ := testServers(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	old := httpClient
	httpClient = &http.Client{Transport: cancelAfterBody{cancel}}
	t.Cleanup(func() { httpClient = old })

	err := store.downloadDump(ctx, testUserAgent)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "decompress dump") {
		t.Fatalf("downloadDump = %v, want a cancellation while decompressing", err)
	}
	entries, err := os.ReadDir(filepath.Dir(store.dbPath))
	if err != nil {
		t.Fatalf("read cache dir: %v", err)
	}
	for _, e := range entries {
		t.Errorf("%s was left behind", e.Name())
	}
}

// --- check window and sync lock ---

// fakeSources serves the dump and both EVE Ref datasets from one server and
// records every request, as "METHOD /path".
type fakeSources struct {
	srv      *httptest.Server
	dump     []byte
	archives map[string][]byte

	mu       sync.Mutex
	dumpETag string
	failing  []string // requests to refuse
	requests []string
	// getDelay holds back each dump download, so processes that don't take
	// turns overlap.
	getDelay time.Duration
	// hangOn is a request that is never answered; onHang runs when it arrives.
	hangOn string
	onHang func()
	// refuseRename makes processes fail to put a downloaded dump in place.
	refuseRename bool
}

const (
	headDump      = "HEAD /dump"
	getDump       = "GET /dump"
	refIndex      = "GET /reference-data/index.json"
	refArchive    = "GET /reference-data/ref.tar.xz"
	scrapeIndex   = "GET /esi-scrape/index.json"
	scrapeArchive = "GET /esi-scrape/scrape.tar.xz"
)

func newFakeSources(t *testing.T) *fakeSources {
	t.Helper()
	f := &fakeSources{dump: buildDumpGzip(t), dumpETag: "dump-1", archives: map[string][]byte{
		refArchive: buildReferenceDataArchive(t), scrapeArchive: buildEsiScrapeArchive(t),
	}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSources) serve(w http.ResponseWriter, r *http.Request) {
	req := r.Method + " " + r.URL.Path
	f.mu.Lock()
	f.requests = append(f.requests, req)
	refused, etag := slices.Contains(f.failing, req), f.dumpETag
	hang, onHang := req == f.hangOn, f.onHang
	f.mu.Unlock()
	if hang {
		onHang()
		<-r.Context().Done()
		return
	}
	if refused {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	switch req {
	case headDump:
		w.Header().Set("ETag", etag)
	case getDump:
		time.Sleep(f.getDelay)
		w.Write(f.dump)
	case refIndex:
		fmt.Fprint(w, `{"files":[{"name":"ref.tar.xz","etag":"ref-1"}]}`)
	case scrapeIndex:
		fmt.Fprint(w, `{"files":[{"name":"scrape.tar.xz","etag":"scrape-1"}]}`)
	case refArchive, scrapeArchive:
		w.Write(f.archives[req])
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeSources) urls() sourceURLs {
	return sourceURLs{
		dump:          f.srv.URL + "/dump",
		referenceData: f.srv.URL + "/reference-data/ref.tar.xz", referenceDataIndex: f.srv.URL + "/reference-data/index.json",
		esiScrape: f.srv.URL + "/esi-scrape/scrape.tar.xz", esiScrapeIndex: f.srv.URL + "/esi-scrape/index.json",
	}
}

// set changes the dump's ETag and which requests are refused.
func (f *fakeSources) set(dumpETag string, failing ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dumpETag, f.failing = dumpETag, failing
}

// hang makes req go unanswered, calling onHang when it arrives; "" undoes it.
func (f *fakeSources) hang(req string, onHang func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hangOn, f.onHang = req, onHang
}

// wantRequests checks the requests made since it was last called.
func (f *fakeSources) wantRequests(t *testing.T, when string, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.requests, want) {
		t.Errorf("%s: requests = %q, want %q", when, f.requests, want)
	}
	f.requests = nil
}

// answers is one lookup of each kind that needs the database and a value from
// EVE Ref.
type answers struct {
	Type    Type
	Race    Race
	Graphic Graphic
}

func lookUp(ctx context.Context, s *Store) (answers, error) {
	var a answers
	var err error
	var ok [3]bool
	if a.Type, ok[0], err = s.Type(ctx, testUserAgent, 587); err != nil {
		return a, err
	}
	if a.Race, ok[1], err = s.Race(ctx, testUserAgent, 1); err != nil {
		return a, err
	}
	if a.Graphic, ok[2], err = s.Graphic(ctx, testUserAgent, 2); err != nil {
		return a, err
	}
	if ok != [3]bool{true, true, true} {
		return a, fmt.Errorf("found type, race, graphic = %v, want all", ok)
	}
	return a, nil
}

func wantAnswers() answers {
	return answers{
		Type:    Type{ID: 587, GroupID: 25, Name: "Rifter", Published: true, Radius: new(31.0)},
		Race:    Race{ID: 1, Name: "Caldari", AllianceID: new(int64(500001))},
		Graphic: Graphic{ID: 2, GraphicFile: new("res:/a.red"), SofDNA: new("caldari:caldari:cal")},
	}
}

// process runs one neat process over dbPath at now: it looks things up, fails
// the test if the answers aren't the full ones, closes, and returns the error
// its sync ended in.
func process(t *testing.T, f *fakeSources, dbPath string, now time.Time) error {
	t.Helper()
	return processCtx(t, t.Context(), f, dbPath, now)
}

// processCtx is process with a context that ends during the sync; the lookups
// that follow have one of their own.
func processCtx(t *testing.T, ctx context.Context, f *fakeSources, dbPath string, now time.Time) error {
	t.Helper()
	s := openAt(t, dbPath, now, f.urls())
	s.lockTimeout = 50 * time.Millisecond
	if f.refuseRename {
		s.rename = func(string, string) error { return errors.New("the file is in use") }
	}
	s.syncBestEffort(ctx, testUserAgent)
	got, err := lookUp(t.Context(), s)
	if err != nil {
		t.Errorf("look up at %s: %v", now.Sub(testStart), err)
	} else if !reflect.DeepEqual(got, wantAnswers()) {
		t.Errorf("answers at %s = %+v, want %+v", now.Sub(testStart), got, wantAnswers())
	}
	if err := s.closeDB(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	return s.syncErr
}

// savedState is what the files beside the database say about checks.
type savedState struct {
	Meta                     storeMeta
	ReferenceData, EsiScrape checkTimes
}

func readState(t *testing.T, dbPath string) savedState {
	t.Helper()
	s := openAt(t, dbPath, testStart, sourceURLs{})
	meta, err := s.readMeta()
	if err != nil {
		t.Fatal(err)
	}
	c := s.readSupplements(t.Context())
	if c.ReferenceData == nil || c.EsiScrape == nil {
		t.Fatalf("everef.json = %+v, want both datasets", c)
	}
	return savedState{Meta: meta, ReferenceData: c.ReferenceData.checkTimes, EsiScrape: c.EsiScrape.checkTimes}
}

func wantState(t *testing.T, when, dbPath string, want savedState) {
	t.Helper()
	if got := readState(t, dbPath); got != want {
		t.Errorf("%s: saved state = %+v, want %+v", when, got, want)
	}
}

// checkedAll is the saved state after every source was checked at now.
func checkedAll(dumpVersion string, now time.Time) savedState {
	c := checkTimes{CheckedAt: now}
	return savedState{Meta: storeMeta{SchemaVersion: schemaVersion, DumpVersion: dumpVersion, checkTimes: c}, ReferenceData: c, EsiScrape: c}
}

// syncedCache is a cache directory that a first process synced at testStart.
func syncedCache(t *testing.T) (*fakeSources, string) {
	t.Helper()
	f := newFakeSources(t)
	dbPath := filepath.Join(t.TempDir(), "eve.db")
	if err := process(t, f, dbPath, testStart); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	f.wantRequests(t, "first sync", headDump, getDump, refIndex, refArchive, scrapeIndex, scrapeArchive)
	wantState(t, "first sync", dbPath, checkedAll("dump-1", testStart))
	return f, dbPath
}

// editMeta rewrites meta.json as another version of neat left it.
func editMeta(t *testing.T, dbPath string, edit func(*storeMeta)) {
	t.Helper()
	s := openAt(t, dbPath, testStart, sourceURLs{})
	m, err := s.readMeta()
	if err != nil {
		t.Fatal(err)
	}
	edit(&m)
	if err := s.writeMeta(m); err != nil {
		t.Fatal(err)
	}
}

func TestSyncSkipsChecksInsideWindow(t *testing.T) {
	f, dbPath := syncedCache(t)
	f.set("dump-2")
	// Not even the lock is needed.
	holdSyncLock(t, dbPath)
	for _, after := range []time.Duration{time.Hour, checkWindow - time.Second} {
		if err := process(t, f, dbPath, testStart.Add(after)); err != nil {
			t.Errorf("sync after %s: %v", after, err)
		}
		f.wantRequests(t, after.String())
	}
	wantState(t, "inside the window", dbPath, checkedAll("dump-1", testStart))
}

func TestSyncChecksAfterWindow(t *testing.T) {
	f, dbPath := syncedCache(t)
	later := testStart.Add(7 * time.Hour)
	if err := process(t, f, dbPath, later); err != nil {
		t.Fatal(err)
	}
	f.wantRequests(t, "7 hours later", headDump, refIndex, scrapeIndex)
	wantState(t, "7 hours later", dbPath, checkedAll("dump-1", later))
}

// A check recorded in the future, by a clock since set back, doesn't count.
func TestSyncIgnoresCheckTimesInTheFuture(t *testing.T) {
	f, dbPath := syncedCache(t)
	before := testStart.Add(-24 * time.Hour)
	if err := process(t, f, dbPath, before); err != nil {
		t.Fatal(err)
	}
	f.wantRequests(t, "a day earlier", headDump, refIndex, scrapeIndex)
	wantState(t, "a day earlier", dbPath, checkedAll("dump-1", before))
}

func TestFailedChecksSetRetryAfter(t *testing.T) {
	later := testStart.Add(7 * time.Hour)
	failedAt := func(checked, failed time.Time) checkTimes {
		return checkTimes{CheckedAt: checked, RetryAfter: failed.Add(15 * time.Minute)}
	}
	everefFailed := checkedAll("dump-1", later)
	everefFailed.ReferenceData, everefFailed.EsiScrape = failedAt(testStart, later), failedAt(testStart, later)
	dumpFailed := checkedAll("dump-1", later)
	dumpFailed.Meta.checkTimes = failedAt(testStart, later)
	soon := testStart.Add(time.Hour)
	schemaFailed := checkedAll("dump-1", testStart)
	schemaFailed.Meta.SchemaVersion, schemaFailed.Meta.checkTimes = "3", failedAt(testStart, soon)

	for name, tc := range map[string]struct {
		at      time.Time
		etag    string
		schema  string // what meta.json says before the failing check
		failing []string
		refused bool // the downloaded dump can't be put in place
		tried   []string
		state   savedState
		retried []string
		healed  func(retry time.Time) savedState
	}{
		"version check fails": {
			at: later, etag: "dump-2", failing: []string{headDump},
			tried: []string{headDump, refIndex, scrapeIndex}, state: dumpFailed,
			retried: []string{headDump, getDump},
			healed: func(retry time.Time) savedState {
				s := checkedAll("dump-2", later)
				s.Meta.CheckedAt = retry
				return s
			},
		},
		"dump download fails": {
			at: later, etag: "dump-2", failing: []string{getDump},
			tried: []string{headDump, getDump, refIndex, scrapeIndex}, state: dumpFailed,
			retried: []string{headDump, getDump},
			healed: func(retry time.Time) savedState {
				s := checkedAll("dump-2", later)
				s.Meta.CheckedAt = retry
				return s
			},
		},
		"putting the dump in place fails": {
			at: later, etag: "dump-2", refused: true,
			tried: []string{headDump, getDump, refIndex, scrapeIndex}, state: dumpFailed,
			retried: []string{headDump, getDump},
			healed: func(retry time.Time) savedState {
				s := checkedAll("dump-2", later)
				s.Meta.CheckedAt = retry
				return s
			},
		},
		"EVE Ref fails": {
			at: later, etag: "dump-1", failing: []string{refIndex, refArchive, scrapeIndex, scrapeArchive},
			tried: []string{headDump, refIndex, refArchive, scrapeIndex, scrapeArchive}, state: everefFailed,
			retried: []string{refIndex, scrapeIndex},
			healed: func(retry time.Time) savedState {
				s := checkedAll("dump-1", retry)
				s.Meta.CheckedAt = later
				return s
			},
		},
		"download for a schema bump fails": {
			at: soon, etag: "dump-1", schema: "3", failing: []string{getDump},
			tried: []string{headDump, getDump}, state: schemaFailed,
			retried: []string{headDump, getDump},
			healed: func(retry time.Time) savedState {
				s := checkedAll("dump-1", testStart)
				s.Meta.CheckedAt = retry
				return s
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, dbPath := syncedCache(t)
			if tc.schema != "" {
				editMeta(t, dbPath, func(m *storeMeta) { m.SchemaVersion = tc.schema })
			}
			f.set(tc.etag, tc.failing...)
			f.refuseRename = tc.refused
			if err := process(t, f, dbPath, tc.at); err != nil {
				t.Errorf("failing sync = %v, want nil with a usable cache", err)
			}
			f.wantRequests(t, "failing check", tc.tried...)
			wantState(t, "failing check", dbPath, tc.state)
			if left, err := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "*.tmp")); err != nil || left != nil {
				t.Errorf("temporary files left behind: %q, %v", left, err)
			}

			f.set(tc.etag)
			f.refuseRename = false
			if err := process(t, f, dbPath, tc.at.Add(5*time.Minute)); err != nil {
				t.Error(err)
			}
			f.wantRequests(t, "5 minutes later")
			wantState(t, "5 minutes later", dbPath, tc.state)

			retry := tc.at.Add(16 * time.Minute)
			if err := process(t, f, dbPath, retry); err != nil {
				t.Error(err)
			}
			f.wantRequests(t, "16 minutes later", tc.retried...)
			wantState(t, "16 minutes later", dbPath, tc.healed(retry))
		})
	}
}

// A check the caller stopped says nothing about the source, so the next
// process makes it at once; the checks that finished count.
func TestCancelledCheckIsRetriedAtOnce(t *testing.T) {
	later := testStart.Add(7 * time.Hour)
	beforeScrape := checkedAll("dump-2", later)
	beforeScrape.EsiScrape = checkTimes{CheckedAt: testStart}
	onlyDump := beforeScrape
	onlyDump.ReferenceData = checkTimes{CheckedAt: testStart}
	for name, tc := range map[string]struct {
		during       string
		tried, again []string
		state        savedState
	}{
		"dump version check": {headDump, []string{headDump},
			[]string{headDump, getDump, refIndex, scrapeIndex}, checkedAll("dump-1", testStart)},
		"dump download": {getDump, []string{headDump, getDump},
			[]string{headDump, getDump, refIndex, scrapeIndex}, checkedAll("dump-1", testStart)},
		"first dataset": {refIndex, []string{headDump, getDump, refIndex},
			[]string{refIndex, scrapeIndex}, onlyDump},
		"second dataset": {scrapeIndex, []string{headDump, getDump, refIndex, scrapeIndex},
			[]string{scrapeIndex}, beforeScrape},
	} {
		t.Run(name, func(t *testing.T) {
			f, dbPath := syncedCache(t)
			f.set("dump-2")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.hang(tc.during, cancel)
			if err := processCtx(t, ctx, f, dbPath, later); err != nil {
				t.Errorf("cancelled sync = %v, want nil with a usable cache", err)
			}
			f.wantRequests(t, "cancelled", tc.tried...)
			wantState(t, "cancelled", dbPath, tc.state)

			f.hang("", nil)
			if err := process(t, f, dbPath, later); err != nil {
				t.Error(err)
			}
			f.wantRequests(t, "next process", tc.again...)
			wantState(t, "next process", dbPath, checkedAll("dump-2", later))
		})
	}
}

// A source that never answers is a failure of the source, not a cancellation.
func TestTimedOutCheckSetsRetryAfter(t *testing.T) {
	f, dbPath := syncedCache(t)
	old := httpClient
	httpClient = &http.Client{Timeout: 500 * time.Millisecond}
	t.Cleanup(func() { httpClient = old })
	f.hang(headDump, func() {})
	later := testStart.Add(7 * time.Hour)
	if err := process(t, f, dbPath, later); err != nil {
		t.Error(err)
	}
	f.wantRequests(t, "timed out", headDump, refIndex, scrapeIndex)
	want := checkedAll("dump-1", later)
	want.Meta.checkTimes = checkTimes{CheckedAt: testStart, RetryAfter: later.Add(retryDelay)}
	wantState(t, "timed out", dbPath, want)
}

// Only a clock since set back leaves a retry further off than retryDelay.
func TestSyncIgnoresRetryAfterTooFarAhead(t *testing.T) {
	later := testStart.Add(7 * time.Hour)
	for _, tc := range []struct {
		wait     time.Duration
		requests []string
	}{
		{retryDelay, []string{refIndex, scrapeIndex}},
		{retryDelay + time.Second, []string{headDump, refIndex, scrapeIndex}},
	} {
		f, dbPath := syncedCache(t)
		editMeta(t, dbPath, func(m *storeMeta) { m.RetryAfter = later.Add(tc.wait) })
		if err := process(t, f, dbPath, later); err != nil {
			t.Error(err)
		}
		f.wantRequests(t, "retry in "+tc.wait.String(), tc.requests...)
	}
}

// everef.json as neat wrote it before it saved check times.
func TestSupplementsWithoutCheckTimes(t *testing.T) {
	const saved = `{"version":"1","referenceData":{"etag":"ref-1","typeRadii":{"587":31}},"esiScrape":{"etag":"scrape-1","raceAlliances":{"1":500001},"graphicSofDNA":{"2":"caldari:caldari:cal"}}}`
	soon := testStart.Add(time.Hour)
	checked, failed := checkTimes{CheckedAt: soon}, checkTimes{RetryAfter: soon.Add(retryDelay)}
	for name, tc := range map[string]struct {
		failing, requests []string
		times             checkTimes
	}{
		"unchanged":    {nil, []string{refIndex, scrapeIndex}, checked},
		"EVE Ref down": {[]string{refIndex, refArchive, scrapeIndex, scrapeArchive}, []string{refIndex, refArchive, scrapeIndex, scrapeArchive}, failed},
	} {
		t.Run(name, func(t *testing.T) {
			f, dbPath := syncedCache(t)
			if err := os.WriteFile(filepath.Join(filepath.Dir(dbPath), "everef.json"), []byte(saved), 0o600); err != nil {
				t.Fatal(err)
			}
			f.set("dump-1", tc.failing...)
			if err := process(t, f, dbPath, soon); err != nil {
				t.Error(err)
			}
			f.wantRequests(t, name, tc.requests...)
			want := checkedAll("dump-1", testStart)
			want.ReferenceData, want.EsiScrape = tc.times, tc.times
			wantState(t, name, dbPath, want)
		})
	}
}

// A wait for another process's sync is announced once, and only if it lasts.
func TestSyncLockWaitIsLogged(t *testing.T) {
	const notice = "sde: waiting for another neat process to finish updating EVE's static data"
	for _, tc := range []struct {
		after time.Duration
		want  int
	}{{10 * time.Millisecond, 1}, {time.Hour, 0}} {
		f, dbPath := syncedCache(t)
		holdSyncLock(t, dbPath)
		var logs bytes.Buffer
		old := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
		s := openAt(t, dbPath, testStart.Add(7*time.Hour), f.urls())
		s.lockTimeout, s.lockNotice = 200*time.Millisecond, tc.after
		err := s.sync(t.Context(), testUserAgent)
		slog.SetDefault(old)
		if !errors.Is(err, filelock.ErrTimeout) {
			t.Errorf("sync = %v, want one wrapping filelock.ErrTimeout", err)
		}
		if got := strings.Count(logs.String(), notice); got != tc.want {
			t.Errorf("notice after %s: logged %d times, want %d:\n%s", tc.after, got, tc.want, logs.String())
		}
	}
}

func TestFailedFirstDownloadIsRetriedAtOnce(t *testing.T) {
	f := newFakeSources(t)
	dbPath := filepath.Join(t.TempDir(), "eve.db")
	f.set("dump-1", getDump)
	s := openAt(t, dbPath, testStart, f.urls())
	err := s.sync(t.Context(), testUserAgent)
	if want := "download sde dump: download dump: unexpected status 500 from " + f.srv.URL + "/dump"; err == nil || err.Error() != want {
		t.Errorf("sync = %v, want %q", err, want)
	}
	if s.db != nil {
		t.Error("db is open though nothing was downloaded")
	}
	f.wantRequests(t, "first download", headDump, getDump)

	f.set("dump-1")
	if err := process(t, f, dbPath, testStart); err != nil {
		t.Error(err)
	}
	f.wantRequests(t, "next process", headDump, getDump, refIndex, refArchive, scrapeIndex, scrapeArchive)
	wantState(t, "next process", dbPath, checkedAll("dump-1", testStart))
}

// holdSyncLock holds the sync lock beside dbPath, as another neat would, until
// the test ends.
func holdSyncLock(t *testing.T, dbPath string) {
	t.Helper()
	release, err := filelock.Acquire(t.Context(), filepath.Join(filepath.Dir(dbPath), "sync.lock"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	})
}

func TestLockFailureKeepsUsableCache(t *testing.T) {
	later := testStart.Add(7 * time.Hour)

	t.Run("held", func(t *testing.T) {
		f, dbPath := syncedCache(t)
		holdSyncLock(t, dbPath)
		if err := process(t, f, dbPath, later); !errors.Is(err, filelock.ErrTimeout) {
			t.Errorf("sync = %v, want one wrapping filelock.ErrTimeout", err)
		}
		f.wantRequests(t, "lock held")
		wantState(t, "lock held", dbPath, checkedAll("dump-1", testStart))
	})

	t.Run("cancelled while waiting", func(t *testing.T) {
		f, dbPath := syncedCache(t)
		holdSyncLock(t, dbPath)
		s := openAt(t, dbPath, later, f.urls())
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := s.ensureSynced(ctx, testUserAgent); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("sync = %v, want the context's error", err)
		}
		if got, err := lookUp(t.Context(), s); err != nil || !reflect.DeepEqual(got, wantAnswers()) {
			t.Errorf("answers = %+v, %v, want %+v", got, err, wantAnswers())
		}
		f.wantRequests(t, "cancelled")
	})

	t.Run("no database", func(t *testing.T) {
		f := newFakeSources(t)
		dbPath := filepath.Join(t.TempDir(), "eve.db")
		holdSyncLock(t, dbPath)
		s := openAt(t, dbPath, testStart, f.urls())
		s.lockTimeout = 50 * time.Millisecond
		if _, err := s.TypesByName(t.Context(), testUserAgent, []string{"Rifter"}); !errors.Is(err, filelock.ErrTimeout) {
			t.Errorf("TypesByName = %v, want an error wrapping filelock.ErrTimeout", err)
		}
		f.wantRequests(t, "no database")
	})
}

func TestSchemaBumpIgnoresWindow(t *testing.T) {
	f, dbPath := syncedCache(t)
	editMeta(t, dbPath, func(m *storeMeta) { m.SchemaVersion = "3" })
	soon := testStart.Add(time.Hour)
	if err := process(t, f, dbPath, soon); err != nil {
		t.Fatal(err)
	}
	f.wantRequests(t, "schema bump", headDump, getDump)
	want := checkedAll("dump-1", testStart)
	want.Meta.CheckedAt = soon
	wantState(t, "schema bump", dbPath, want)
}

func TestCorruptMetaCountsAsNeverChecked(t *testing.T) {
	soon := testStart.Add(time.Hour)
	dumpChecked, everefChecked := checkedAll("dump-1", testStart), checkedAll("dump-1", soon)
	dumpChecked.Meta.CheckedAt, everefChecked.Meta.CheckedAt = soon, testStart
	for name, tc := range map[string]struct {
		file, content string // "" deletes the file
		requests      []string
		state         savedState
	}{
		"corrupt meta.json":   {"meta.json", "{not json", []string{headDump, getDump}, dumpChecked},
		"missing meta.json":   {"meta.json", "", []string{headDump, getDump}, dumpChecked},
		"corrupt everef.json": {"everef.json", "{not json", []string{refIndex, refArchive, scrapeIndex, scrapeArchive}, everefChecked},
		"missing everef.json": {"everef.json", "", []string{refIndex, refArchive, scrapeIndex, scrapeArchive}, everefChecked},
	} {
		t.Run(name, func(t *testing.T) {
			f, dbPath := syncedCache(t)
			path := filepath.Join(filepath.Dir(dbPath), tc.file)
			var err error
			if tc.content == "" {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, []byte(tc.content), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := process(t, f, dbPath, soon); err != nil {
				t.Error(err)
			}
			f.wantRequests(t, name, tc.requests...)
			wantState(t, name, dbPath, tc.state)
		})
	}
}

// The environment variables that make TestHelperSync a helper process: the
// database's path and the fake server's address.
const (
	helperDBEnv     = "SDE_HELPER_DB"
	helperServerEnv = "SDE_HELPER_SERVER"
)

// TestHelperSync is not a test: it is the body of the helper processes
// TestConcurrentStoresDownloadOnce starts. It does nothing unless helperDBEnv
// is set. It says it is ready, waits for a line on stdin, and prints its
// answers as JSON.
func TestHelperSync(t *testing.T) {
	dbPath := os.Getenv(helperDBEnv)
	if dbPath == "" {
		return
	}
	s := openAt(t, dbPath, testStart, (&fakeSources{srv: &httptest.Server{URL: os.Getenv(helperServerEnv)}}).urls())
	fmt.Println("ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	got, err := lookUp(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if s.syncErr != nil {
		t.Fatal(s.syncErr)
	}
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("answers %s\n", out)
}

// syncHelper is a running TestHelperSync process.
type syncHelper struct {
	cmd    *exec.Cmd
	stdin  io.Writer
	stdout *bufio.Scanner
	stderr bytes.Buffer
}

// startSyncHelper starts a helper over dbPath and waits until it is ready.
func startSyncHelper(t *testing.T, f *fakeSources, dbPath string) *syncHelper {
	t.Helper()
	home := t.TempDir()
	h := &syncHelper{cmd: exec.Command(os.Args[0], "-test.run=^TestHelperSync$")}
	h.cmd.Env = append(os.Environ(), helperDBEnv+"="+dbPath, helperServerEnv+"="+f.srv.URL, "HOME="+home, "USERPROFILE="+home)
	h.cmd.Stderr = &h.stderr
	stdin, err := h.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := h.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	h.stdin, h.stdout = stdin, bufio.NewScanner(stdout)
	if err := h.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// A helper that hangs is killed, which ends the reads below.
	watchdog := time.AfterFunc(time.Minute, func() { h.cmd.Process.Kill() })
	t.Cleanup(func() {
		watchdog.Stop()
		if h.cmd.ProcessState == nil {
			h.cmd.Process.Kill()
			h.cmd.Wait()
		}
	})
	h.read(t, "ready")
	return h
}

// read returns what follows prefix on the helper's next line that starts with
// it.
func (h *syncHelper) read(t *testing.T, prefix string) string {
	t.Helper()
	var seen []string
	for h.stdout.Scan() {
		if rest, ok := strings.CutPrefix(h.stdout.Text(), prefix); ok {
			return rest
		}
		seen = append(seen, h.stdout.Text())
	}
	err := h.cmd.Wait()
	t.Fatalf("helper ended (%v) without printing %q:\n%s\n%s", err, prefix, strings.Join(seen, "\n"), h.stderr.String())
	return ""
}

func TestConcurrentStoresDownloadOnce(t *testing.T) {
	everef := []string{refIndex, refArchive, scrapeIndex, scrapeArchive}
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, dbPath string)
	}{
		"empty directory": {func(*testing.T, string) {}},
		// As an older neat left it: Type fails on this database, so a helper
		// that kept it open while it waited would show.
		"older schema without a column Type reads": {func(t *testing.T, dbPath string) {
			db, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(testSchema + `ALTER TABLE invTypes DROP COLUMN packagedVolume; INSERT INTO invTypes (typeID, groupID, typeName, published) VALUES (587, 25, 'Rifter', 1)`); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			editMeta(t, dbPath, func(m *storeMeta) {
				*m = storeMeta{SchemaVersion: "3", DumpVersion: "dump-1", checkTimes: checkTimes{CheckedAt: testStart}}
			})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSources(t)
			f.getDelay = 500 * time.Millisecond
			dbPath := filepath.Join(t.TempDir(), "eve.db")
			tc.prepare(t, dbPath)

			helpers := []*syncHelper{startSyncHelper(t, f, dbPath), startSyncHelper(t, f, dbPath)}
			for _, h := range helpers {
				if _, err := io.WriteString(h.stdin, "go\n"); err != nil {
					t.Fatal(err)
				}
			}
			for i, h := range helpers {
				var got answers
				if err := json.Unmarshal([]byte(h.read(t, "answers ")), &got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, wantAnswers()) {
					t.Errorf("helper %d answers = %+v, want %+v", i, got, wantAnswers())
				}
				for h.stdout.Scan() { // Wait needs the pipe drained
				}
				if err := h.cmd.Wait(); err != nil {
					t.Errorf("helper %d: %v\n%s", i, err, h.stderr.String())
				}
			}
			f.wantRequests(t, "both helpers", append([]string{headDump, getDump}, everef...)...)
			wantState(t, "both helpers", dbPath, checkedAll("dump-1", testStart))
		})
	}
}
