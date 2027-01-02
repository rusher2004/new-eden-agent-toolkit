package sde

import (
	"archive/tar"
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
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/ulikunitz/xz"
)

const dumpURL = "https://www.fuzzwork.co.uk/dump/latest-sqlite.db.gz"
const referenceDataURL = "https://data.everef.net/reference-data/reference-data-latest.tar.xz"
const esiScrapeURL = "https://data.everef.net/esi-scrape/eve-ref-esi-scrape-latest.tar.xz"
const esiScrapePathPrefix = "eve-ref-esi-scrape/data/tranquility/universe/"

// schemaVersion identifies the shape of what sync() writes to dbPath/metaPath
// -- independent of the dump's own ETag. Bumped here from the old bbolt
// design's "2" to "3" to mark the move to a directly-queried sqlite file, so
// an install that synced under the old bbolt schema (a different dbPath,
// eve.db vs the old sde.db, in fact -- but bumping this too is cheap
// insurance and documents the shape change explicitly) forces a fresh
// download rather than trying to open a file that was never written by this
// code. Bumped again to "4" when Type started SELECTing invTypes.packagedVolume
// (a column fuzzwork's dump only started carrying 2026-08-11) -- without this,
// an install whose cached eve.db predates that column would hit "no such
// column: packagedVolume" on every Type lookup in the degraded-mode branches
// that keep serving an existing cache after a failed version-check or
// re-download, rather than self-healing via a forced re-download.
const schemaVersion = "4"

const (
	// checkWindow is how long a finished check of a source counts for: no
	// process sharing the cache asks again within it.
	checkWindow = 6 * time.Hour
	// retryDelay is how long after a failed check the next one waits, so an
	// unreachable source or a refused rename doesn't cost every command an
	// attempt.
	retryDelay = 15 * time.Minute
	// syncLockTimeout is how long to wait for another process's sync. It is
	// above the longest one: three downloads of up to httpClient.Timeout each.
	syncLockTimeout = 20 * time.Minute
	// syncLockNotice is how long to wait for it before saying so.
	syncLockNotice = 3 * time.Second
)

// syncLockFile is the name, within the sde cache directory, of the lock a
// process holds while it checks sources and replaces files.
const syncLockFile = "sync.lock"

// Timeout covers the entire request including body read, so it must be sized
// for the largest download this client makes, not just a typical one -- the
// fuzzwork dump is ~176MB compressed, which a 30s timeout would require
// ~47 Mbit/s sustained to finish within. 5 minutes is generous enough for a
// slow connection on this one-time-per-process download without leaving a
// truly hung request unbounded forever.
var httpClient = &http.Client{Timeout: 5 * time.Minute}

// ensureSynced runs sync exactly once per Store lifetime (via s.syncOnce): it
// opens the cache, and checks fuzzwork and EVE Ref for updates unless some
// process did so recently. A failed sync is cached
// too -- lookups fall back to whatever's already on disk (nothing, on a
// never-synced install) rather than retrying every call. SDE data is
// enrichment, not a hard requirement for any ESI tool to function -- callers
// are expected to discard this method's return value, but the failure is
// still logged here (once, at the point it happens) so it isn't completely
// invisible when it does occur.
func (s *Store) ensureSynced(ctx context.Context, userAgent string) error {
	s.syncOnce.Do(func() {
		s.syncErr = s.sync(ctx, userAgent)
		if s.syncErr != nil {
			slog.Default().ErrorContext(ctx, "sde: sync failed, falling back to cached data", "error", s.syncErr)
		}
	})
	return s.syncErr
}

// syncBestEffort runs ensureSynced for a lookup that can answer from the
// cache already on disk. It deliberately drops the error: ensureSynced logs
// it, and a lookup with no usable cache reports that itself (s.db is nil, or
// requireDB fails for the industry accessors). This is the one documented
// best-effort path of sde's read-through lookups (see CLAUDE.md).
func (s *Store) syncBestEffort(ctx context.Context, userAgent string) {
	_ = s.ensureSynced(ctx, userAgent)
}

// sync opens the cache on disk and, if a source is due a check, brings it up
// to date under sync.lock. An error with s.db set means the cache is usable
// but couldn't be checked or its check times couldn't be saved; with s.db nil
// there is no usable cache.
func (s *Store) sync(ctx context.Context, userAgent string) (err error) {
	meta, saved := s.openCache(ctx)
	refDue, scrapeDue := saved.due(s.now())
	if !s.dumpDue(meta) && !refDue && !scrapeDue {
		s.useSupplements(saved)
		return nil
	}

	// Whoever holds the lock may be about to replace the database. An open
	// handle would block its rename on Windows, and elsewhere would go on
	// reading the replaced file, so wait without one and reopen afterwards.
	if err := s.closeDB(); err != nil {
		return fmt.Errorf("close sde db before waiting for the sync lock: %w", err)
	}
	release, lockErr := s.acquireSyncLock(ctx)
	meta, saved = s.openCache(ctx)
	if lockErr != nil {
		s.useSupplements(saved)
		return fmt.Errorf("lock sde cache for syncing: %w", lockErr)
	}
	defer func() {
		if rerr := release(); rerr != nil {
			err = errors.Join(err, fmt.Errorf("release sde sync lock: %w", rerr))
		}
	}()

	// The previous holder may just have done the work, so both steps decide
	// again what is due from the files as they are now.
	dumpErr := s.syncDump(ctx, userAgent, meta)
	if s.db == nil {
		return dumpErr
	}
	// The reference-data/esi-scrape augmentation (see everef.go) is
	// best-effort and runs whenever there is a usable dump, including one
	// whose own check just failed, so a fuzzwork hiccup never also drops
	// Radius/AllianceID/SofDNA for the rest of the process.
	s.syncSupplements(ctx, userAgent, saved)
	return dumpErr
}

// acquireSyncLock takes sync.lock, logging once if that takes a while, since
// the holder may be downloading for minutes.
func (s *Store) acquireSyncLock(ctx context.Context) (release func() error, err error) {
	logged := make(chan struct{})
	notice := time.AfterFunc(s.lockNotice, func() {
		defer close(logged)
		slog.Default().InfoContext(ctx, "sde: waiting for another neat process to finish updating EVE's static data")
	})
	defer func() {
		if !notice.Stop() {
			<-logged
		}
	}()
	return filelock.Acquire(ctx, filepath.Join(filepath.Dir(s.dbPath), syncLockFile), s.lockTimeout)
}

// openCache opens the database on disk, leaving s.db nil if it is missing or
// unusable, and reads what is saved beside it. It makes no network call, so a
// later failure (a HEAD timeout, a broken download) degrades to "keep serving
// what's already there" instead of leaving s.db nil for the rest of this
// process's life -- every accessor's s.db == nil guard otherwise treats a
// transient network hiccup on an already-synced install identically to "no
// cache has ever existed," silently routing every SDE-backed tool to live ESI
// until the next restart.
//
// meta.json is read before the database is opened, because an update replaces
// the database first: whoever reads the new meta.json also opens the new file.
func (s *Store) openCache(ctx context.Context) (storeMeta, supplementsCache) {
	meta, err := s.readMeta()
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: can't read which dump version is saved, treating it as never checked", "error", err)
		meta = storeMeta{}
	}
	// A missing or unusable file is expected here (first run, or a corrupt
	// dump): the download replaces it, so this failure needs no report.
	if db, oerr := s.openAndVerify(s.dbPath); oerr == nil {
		s.db = db
	}
	return meta, s.readSupplements(ctx)
}

// closeDB closes the database, if one is open.
func (s *Store) closeDB() error {
	if s.db == nil {
		return nil
	}
	db := s.db
	s.db = nil
	return db.Close()
}

// dumpDue reports whether the dump should be checked. Without a usable
// database it always should. A database of another schema version is checked
// whenever it last was, but still waits out a failed update, so a rename that
// keeps being refused doesn't download the dump again on every command.
func (s *Store) dumpDue(meta storeMeta) bool {
	now := s.now()
	switch {
	case s.db == nil:
		return true
	case meta.SchemaVersion != schemaVersion:
		return !meta.retryPending(now)
	default:
		return meta.due(now)
	}
}

// syncDump checks the dump if it is due and records the outcome in meta.json.
// A failed check is not an error while s.db is usable: it logs a warning and
// the existing cache keeps serving. A check that failed because ctx ended says
// nothing about the source, so it records nothing and the next process checks.
func (s *Store) syncDump(ctx context.Context, userAgent string, meta storeMeta) error {
	if !s.dumpDue(meta) {
		return nil
	}
	version, err := s.updateDump(ctx, userAgent, meta)
	if err != nil {
		if s.db != nil {
			slog.Default().WarnContext(ctx, "sde: dump check failed, continuing with existing cache", "error", err)
			err = nil
		}
		if ctx.Err() != nil {
			return err
		}
		// The versions stay as they were, so the update stays due.
		meta.checkTimes = meta.failed(s.now())
	} else {
		meta = storeMeta{SchemaVersion: schemaVersion, DumpVersion: version, checkTimes: finished(s.now())}
	}
	if werr := s.writeMeta(meta); werr != nil {
		err = errors.Join(err, fmt.Errorf("write sde meta: %w", werr))
	}
	return err
}

// updateDump brings s.db up to date with fuzzwork's dump and returns its
// version. When it fails, s.db is the previous database, or nil if there is
// no usable one.
func (s *Store) updateDump(ctx context.Context, userAgent string, meta storeMeta) (string, error) {
	remote, err := fetchRemoteVersion(ctx, s.dumpURL, userAgent)
	if err != nil {
		return "", fmt.Errorf("check sde dump version: %w", err)
	}

	// s.db == nil here covers both "the file is simply missing" (the
	// meta.json/eve.db desync case: a user deletes eve.db while meta.json
	// survives) and "the file exists but failed openAndVerify's sentinel
	// query" (a corrupt or truncated file) -- either way, forcing a
	// download regardless of whether meta already claims to be current is
	// what makes both cases self-healing rather than a permanent,
	// human-intervention-only failure.
	if meta.SchemaVersion == schemaVersion && meta.DumpVersion == remote && s.db != nil {
		return remote, nil
	}

	hadExisting := s.db != nil
	// Close before downloadDump's rename -- an open handle on the destination
	// can make the rename fail on Windows, and there's no reason to hold a
	// connection open to a file about to be replaced on any platform.
	if err := s.closeDB(); err != nil {
		return "", fmt.Errorf("close sde db before refresh: %w", err)
	}
	if err := s.downloadDump(ctx, userAgent); err != nil {
		err = fmt.Errorf("download sde dump: %w", err)
		if hadExisting {
			// downloadDump only renames over dbPath on full success, so
			// a failure here leaves the previous file untouched --
			// reopen it rather than leaving the cache unusable for the
			// rest of this process over what may be a transient issue.
			db, oerr := s.openAndVerify(s.dbPath)
			if oerr != nil {
				return "", errors.Join(err, fmt.Errorf("reopen previous sde dump: %w", oerr))
			}
			s.db = db
		}
		return "", err
	}

	db, err := s.openAndVerify(s.dbPath)
	if err != nil {
		// The freshly downloaded file itself is unusable (a corrupt or
		// truncated transfer) -- remove it so the next sync sees a
		// missing file and retries, rather than inheriting a broken
		// database that meta.json would otherwise mark as current
		// forever.
		err = fmt.Errorf("verify downloaded sde dump: %w", err)
		if rerr := os.Remove(s.dbPath); rerr != nil {
			err = errors.Join(err, fmt.Errorf("remove unusable sde dump: %w", rerr))
		}
		return "", err
	}
	s.db = db
	return remote, nil
}

// openAndVerify opens dbPath and confirms it's a genuinely usable SDE
// database, not merely a valid-but-empty SQLite file -- sql.Open+Ping alone
// can't tell the difference, since SQLite happily creates a fresh, valid,
// empty database for any missing or zero-byte path (verified directly
// against modernc.org/sqlite). It returns an error if the path doesn't
// exist, can't be opened, or fails the sentinel query; any *sql.DB opened
// along the way is closed first, so a caller never leaks a handle to an
// unusable file.
func (s *Store) openAndVerify(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("stat sde dump: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sde dump %s: %w", path, err)
	}
	var name string
	if err := db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'invTypes'`).Scan(&name); err != nil {
		err = fmt.Errorf("sde dump %s failed sentinel query: %w", path, err)
		if cerr := db.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("close sde dump %s: %w", path, cerr))
		}
		return nil, err
	}
	return db, nil
}

// downloadDump fetches and gunzips the fuzzwork dump, writing it to a
// process-unique temp path and atomically renaming it over s.dbPath --
// never leaves a partially-written db in place if the process dies
// mid-download. The temp path is unique per call (via os.CreateTemp), not a
// fixed name, so a neat too old to take sync.lock, downloading at the same
// time, can't truncate or interleave-write into this download: whichever
// renames over dbPath last "wins", and neither corrupts the other's data.
func (s *Store) downloadDump(ctx context.Context, userAgent string) (err error) {
	slog.Default().InfoContext(ctx, "sde: downloading EVE's static data (about 180 MB); this happens on first use and when the data changes")
	body, err := fetchBytes(ctx, s.dumpURL, userAgent)
	if err != nil {
		return fmt.Errorf("download dump: %w", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("open gzip stream: %w", err)
	}
	defer closeInto(&err, gz, "gzip reader")

	tmp, err := os.CreateTemp(filepath.Dir(s.dbPath), "eve.db.*.tmp")
	if err != nil {
		return fmt.Errorf("create temp dump file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, ctxReader{ctx: ctx, r: gz}); err != nil {
		return errors.Join(fmt.Errorf("decompress dump: %w", err), discardTemp(tmp, tmpPath))
	}
	if err := tmp.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync temp dump file: %w", err), discardTemp(tmp, tmpPath))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(fmt.Errorf("close temp dump file: %w", err), removeTemp(tmpPath))
	}
	if err := s.rename(tmpPath, s.dbPath); err != nil {
		return errors.Join(fmt.Errorf("replace dump file: %w", err), removeTemp(tmpPath))
	}
	return nil
}

// ctxReader fails a read once ctx is done, so decompressing the dump stops
// when neat is interrupted and the temp file is removed.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// fetchRemoteVersion does a lightweight HEAD request to check a URL's
// current version (ETag, falling back to Last-Modified) without downloading
// its body.
func fetchRemoteVersion(ctx context.Context, url, userAgent string) (_ string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return "", fmt.Errorf("build HEAD request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("execute HEAD request: %w", err)
	}
	defer closeInto(&err, resp.Body, "response body")
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d from HEAD %s", resp.StatusCode, url)
	}
	if etag := resp.Header.Get("ETag"); etag != "" {
		return etag, nil
	}
	if lastModified := resp.Header.Get("Last-Modified"); lastModified != "" {
		return lastModified, nil
	}
	return "", fmt.Errorf("HEAD %s returned neither ETag nor Last-Modified", url)
}

func fetchBytes(ctx context.Context, url, userAgent string) (_ []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer closeInto(&err, resp.Body, "response body")
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

// fetchReferenceDataTypeRadii fetches EVE Ref's reference-data dataset and
// returns typeID -> radius for every type that has one. Returns nil (not an
// error) on any failure -- reference-data is a best-effort augmentation,
// never fatal to the rest of sync(). Chosen over esi-scrape, which also
// carries radius, because esi-scrape has not been regenerated since
// 2025-11-26 while reference-data is rebuilt from each new SDE (verified in
// the 2026-11-18 audit: built the same day, from the live server's build).
func fetchReferenceDataTypeRadii(ctx context.Context, url, userAgent string) map[int64]float64 {
	body, err := fetchBytes(ctx, url, userAgent)
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to fetch reference-data, skipping Radius augmentation", "error", err)
		return nil
	}
	members, err := extractTarXZMembers(body, map[string]bool{"types.json": true})
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to extract reference-data, skipping Radius augmentation", "error", err)
		return nil
	}
	typesJSON, ok := members["types.json"]
	if !ok {
		slog.Default().WarnContext(ctx, "sde: reference-data archive missing types.json, skipping Radius augmentation")
		return nil
	}
	var raw map[string]struct {
		Radius *float64 `json:"radius"`
	}
	if err := json.Unmarshal(typesJSON, &raw); err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to parse reference-data types.json, skipping Radius augmentation", "error", err)
		return nil
	}
	out := make(map[int64]float64, len(raw))
	for idStr, rec := range raw {
		if rec.Radius == nil {
			continue
		}
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			continue
		}
		out[id] = *rec.Radius
	}
	return out
}

// esiScrapeData bundles the two values fetchEsiScrapeSupplements extracts
// from EVE Ref's esi-scrape dataset -- races.en-us.yaml's AllianceID and
// graphics.yaml's SofDNA. Every other resource this dataset used to supply
// (celestial bodies, systemPlanets) is now sourced directly from the fuzzwork
// dump's mapDenormalize/mapJumps/mapCelestialStatistics tables instead (see
// Tasks 6-7).
type esiScrapeData struct {
	raceAlliances map[int64]int64
	graphicSofDNA map[int64]string
}

type esiScrapeRace struct {
	AllianceID int64 `yaml:"alliance_id"`
	RaceID     int64 `yaml:"race_id"`
}

type esiScrapeGraphic struct {
	SofDNA *string `yaml:"sof_dna"`
}

// fetchEsiScrapeSupplements fetches EVE Ref's esi-scrape dataset. ok is true
// if the fetch/extract/parse succeeded overall (an individual missing member
// still leaves its own field nil within data) -- callers use ok to decide
// whether to keep the previous cycle's values or overwrite with (possibly
// nil) new ones.
func fetchEsiScrapeSupplements(ctx context.Context, url, userAgent string) (data esiScrapeData, ok bool) {
	body, err := fetchBytes(ctx, url, userAgent)
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to fetch esi-scrape, skipping AllianceID/SofDNA augmentation", "error", err)
		return esiScrapeData{}, false
	}

	want := map[string]bool{
		esiScrapePathPrefix + "races.en-us.yaml": true,
		esiScrapePathPrefix + "graphics.yaml":    true,
	}
	members, err := extractTarXZMembers(body, want)
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to extract esi-scrape, skipping AllianceID/SofDNA augmentation", "error", err)
		return esiScrapeData{}, false
	}

	data, err = parseEsiScrapeMembers(ctx, members)
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to parse esi-scrape, skipping AllianceID/SofDNA augmentation", "error", err)
		return esiScrapeData{}, false
	}
	return data, true
}

// esiScrapeMemberPresent reports whether key was actually extracted from the
// archive, warning if not.
func esiScrapeMemberPresent(ctx context.Context, members map[string][]byte, key string) bool {
	if _, ok := members[key]; ok {
		return true
	}
	slog.Default().WarnContext(ctx, "sde: esi-scrape archive missing expected member, skipping its augmentation", "member", key)
	return false
}

func parseEsiScrapeMembers(ctx context.Context, members map[string][]byte) (esiScrapeData, error) {
	var data esiScrapeData

	if key := esiScrapePathPrefix + "races.en-us.yaml"; esiScrapeMemberPresent(ctx, members, key) {
		var races []esiScrapeRace
		if err := yaml.Unmarshal(members[key], &races); err != nil {
			return esiScrapeData{}, fmt.Errorf("parse races.en-us.yaml: %w", err)
		}
		data.raceAlliances = make(map[int64]int64, len(races))
		for _, r := range races {
			data.raceAlliances[r.RaceID] = r.AllianceID
		}
	}

	if key := esiScrapePathPrefix + "graphics.yaml"; esiScrapeMemberPresent(ctx, members, key) {
		var graphics map[string]esiScrapeGraphic
		if err := yaml.Unmarshal(members[key], &graphics); err != nil {
			return esiScrapeData{}, fmt.Errorf("parse graphics.yaml: %w", err)
		}
		data.graphicSofDNA = make(map[int64]string, len(graphics))
		for idStr, g := range graphics {
			if g.SofDNA == nil {
				continue
			}
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err != nil {
				continue
			}
			data.graphicSofDNA[id] = *g.SofDNA
		}
	}

	return data, nil
}

// extractTarXZMembers decompresses an XZ-compressed tar archive and returns
// the raw bytes of every member whose path is in want, keyed by that same
// path. Members not in want are skipped without being read into memory.
func extractTarXZMembers(body []byte, want map[string]bool) (map[string][]byte, error) {
	xr, err := xz.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("open xz stream: %w", err)
	}
	tr := tar.NewReader(xr)
	out := make(map[string][]byte, len(want))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar header: %w", err)
		}
		if !want[hdr.Name] {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("read tar member %s: %w", hdr.Name, err)
		}
		out[hdr.Name] = data
	}
	return out, nil
}
