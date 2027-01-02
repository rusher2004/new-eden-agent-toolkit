package sde

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"time"
)

// EVE Ref publishes an index.json beside each dataset listing every file with
// its etag. The archives themselves can't be version-checked directly: as of
// 2026-11-19 data.everef.net (Cloudflare) sends no ETag header, and its
// Last-Modified is the edge cache's fill time, which differs between
// requests. The index's etag is the origin's own and only changes when the
// archive does.
const (
	referenceDataIndexURL = "https://data.everef.net/reference-data/index.json"
	esiScrapeIndexURL     = "https://data.everef.net/esi-scrape/index.json"
)

// supplementsVersion identifies the shape of supplementsFile. Bump it when
// supplementsCache's fields or their meaning change, so an existing file is
// ignored and rebuilt rather than misread.
const supplementsVersion = "2"

// supplementsFile is the name, within the sde cache directory, of the file
// holding the values extracted from EVE Ref's archives.
const supplementsFile = "everef.json"

// supplementsCache is what's persisted to supplementsFile: the few values
// neat uses from each EVE Ref archive, plus the archive's etag when they
// were extracted, so a later process can skip downloading an unchanged
// archive, and when each was last checked. Either entry is nil if that archive
// has never been checked, and has check times but no values if no check of it
// has succeeded.
type supplementsCache struct {
	Version       string              `json:"version"`
	ReferenceData *referenceDataCache `json:"referenceData,omitempty"`
	EsiScrape     *esiScrapeCache     `json:"esiScrape,omitempty"`
}

type referenceDataCache struct {
	// ETag is "" when the index couldn't be read at download time, which
	// never matches, so the next sync downloads again.
	ETag      string            `json:"etag"`
	TypeRadii map[int64]float64 `json:"typeRadii"`
	checkTimes
}

type esiScrapeCache struct {
	ETag          string           `json:"etag"`
	RaceAlliances map[int64]int64  `json:"raceAlliances"`
	GraphicSofDNA map[int64]string `json:"graphicSofDNA"`
	checkTimes
}

// due reports which of the EVE Ref datasets should be checked at now.
func (c supplementsCache) due(now time.Time) (referenceData, esiScrape bool) {
	return c.ReferenceData == nil || c.ReferenceData.due(now), c.EsiScrape == nil || c.EsiScrape.due(now)
}

// useSupplements sets typeRadii, raceAlliances and graphicSofDNA from c,
// leaving a field nil when c has no values for it.
func (s *Store) useSupplements(c supplementsCache) {
	if c.ReferenceData != nil {
		s.typeRadii = c.ReferenceData.TypeRadii
	}
	if c.EsiScrape != nil {
		s.raceAlliances = c.EsiScrape.RaceAlliances
		s.graphicSofDNA = c.EsiScrape.GraphicSofDNA
	}
}

// syncSupplements checks whichever EVE Ref datasets are due, downloading an
// archive only when its etag in EVE Ref's index differs from the cached one
// (or either is unknown), then uses and saves the result. Best-effort
// throughout: any failure logs a warning and falls back to the cached values,
// or leaves the field nil when nothing is cached.
func (s *Store) syncSupplements(ctx context.Context, userAgent string, cache supplementsCache) {
	refDue, scrapeDue := cache.due(s.now())
	if refDue {
		cache.ReferenceData = s.syncReferenceData(ctx, userAgent, cache.ReferenceData)
	}
	if scrapeDue {
		cache.EsiScrape = s.syncEsiScrape(ctx, userAgent, cache.EsiScrape)
	}
	s.useSupplements(cache)
	if !refDue && !scrapeDue {
		return
	}
	cache.Version = supplementsVersion
	if err := s.writeSupplements(cache); err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to save EVE Ref data, it will be checked again next time", "error", err)
	}
}

// syncReferenceData checks the reference-data dataset and returns the values
// to use, with the check's outcome recorded on them.
func (s *Store) syncReferenceData(ctx context.Context, userAgent string, cached *referenceDataCache) *referenceDataCache {
	var next referenceDataCache
	if cached != nil {
		next = *cached
	}
	remote, current := checkSupplement(ctx, "reference-data", s.referenceDataIndexURL, s.referenceDataURL, userAgent, next.ETag)
	if !current {
		radii := fetchReferenceDataTypeRadii(ctx, versionedArchiveURL(s.referenceDataURL, remote), userAgent)
		if radii == nil {
			if next.TypeRadii != nil {
				slog.Default().WarnContext(ctx, "sde: using previously saved reference-data")
			}
			next.checkTimes = next.failed(s.now())
			return &next
		}
		next.ETag, next.TypeRadii = remote, radii
	}
	next.checkTimes = finished(s.now())
	return &next
}

// syncEsiScrape checks the esi-scrape dataset and returns the values to use,
// with the check's outcome recorded on them.
func (s *Store) syncEsiScrape(ctx context.Context, userAgent string, cached *esiScrapeCache) *esiScrapeCache {
	var next esiScrapeCache
	if cached != nil {
		next = *cached
	}
	remote, current := checkSupplement(ctx, "esi-scrape", s.esiScrapeIndexURL, s.esiScrapeURL, userAgent, next.ETag)
	if !current {
		data, ok := fetchEsiScrapeSupplements(ctx, versionedArchiveURL(s.esiScrapeURL, remote), userAgent)
		if !ok {
			if next.RaceAlliances != nil || next.GraphicSofDNA != nil {
				slog.Default().WarnContext(ctx, "sde: using previously saved esi-scrape data")
			}
			next.checkTimes = next.failed(s.now())
			return &next
		}
		next.ETag, next.RaceAlliances, next.GraphicSofDNA = remote, data.raceAlliances, data.graphicSofDNA
	}
	next.checkTimes = finished(s.now())
	return &next
}

// checkSupplement looks up archiveURL's etag in EVE Ref's index at indexURL.
// current is true only when that etag is known and equals cachedETag. A
// failed lookup returns ("", false), so the caller downloads the archive as
// if no version check existed.
func checkSupplement(ctx context.Context, name, indexURL, archiveURL, userAgent, cachedETag string) (remote string, current bool) {
	remote, err := fetchEveRefETag(ctx, indexURL, archiveURL, userAgent)
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: couldn't check EVE Ref's index, downloading the archive", "dataset", name, "error", err)
		return "", false
	}
	return remote, cachedETag != "" && cachedETag == remote
}

// versionedArchiveURL returns archiveURL with etag added as a query
// parameter, so the download can't be served from a Cloudflare edge copy
// filled before the archive changed. data.everef.net caches both index.json
// and the archive for up to 120 seconds, keyed by full URL: without this, a
// fresh index paired with a stale edge copy of the archive would save the old
// archive's values under the new etag, and they'd never be replaced until EVE
// Ref published yet another version. The origin ignores the parameter.
// archiveURL is returned unchanged when etag is unknown or it won't parse.
func versionedArchiveURL(archiveURL, etag string) string {
	if etag == "" {
		return archiveURL
	}
	u, err := url.Parse(archiveURL)
	if err != nil {
		return archiveURL
	}
	q := u.Query()
	q.Set("etag", etag)
	u.RawQuery = q.Encode()
	return u.String()
}

// eveRefIndex is the part of an EVE Ref index.json that neat reads.
type eveRefIndex struct {
	Files []struct {
		Name string `json:"name"`
		ETag string `json:"etag"`
	} `json:"files"`
}

// fetchEveRefETag returns the etag EVE Ref's index at indexURL lists for the
// file archiveURL names, matched by its last path segment.
func fetchEveRefETag(ctx context.Context, indexURL, archiveURL, userAgent string) (string, error) {
	if indexURL == "" {
		return "", errors.New("no index URL configured")
	}
	u, err := url.Parse(archiveURL)
	if err != nil {
		return "", fmt.Errorf("parse archive URL: %w", err)
	}
	name := path.Base(u.Path)

	body, err := fetchBytes(ctx, indexURL, userAgent)
	if err != nil {
		return "", fmt.Errorf("fetch index: %w", err)
	}
	var idx eveRefIndex
	if err := json.Unmarshal(body, &idx); err != nil {
		return "", fmt.Errorf("parse index: %w", err)
	}
	for _, f := range idx.Files {
		if f.Name == name {
			if f.ETag == "" {
				return "", fmt.Errorf("index lists %s with no etag", name)
			}
			return f.ETag, nil
		}
	}
	return "", fmt.Errorf("index doesn't list %s", name)
}

func (s *Store) supplementsPath() string {
	return filepath.Join(filepath.Dir(s.dbPath), supplementsFile)
}

// readSupplements returns the saved EVE Ref values, or an empty cache when
// the file is missing, unreadable, or from a different supplementsVersion.
func (s *Store) readSupplements(ctx context.Context) supplementsCache {
	data, err := os.ReadFile(s.supplementsPath())
	if errors.Is(err, os.ErrNotExist) {
		return supplementsCache{}
	}
	if err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to read saved EVE Ref data, downloading it again", "error", err)
		return supplementsCache{}
	}
	var c supplementsCache
	if err := json.Unmarshal(data, &c); err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to parse saved EVE Ref data, downloading it again", "error", err)
		return supplementsCache{}
	}
	if c.Version != supplementsVersion {
		return supplementsCache{}
	}
	return c
}

// writeSupplements saves c via a temp file and rename, so a process that
// dies mid-write, or two neat processes saving at once, never leave a
// half-written file behind.
func (s *Store) writeSupplements(c supplementsCache) error {
	data, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal EVE Ref data: %w", err)
	}
	dst := s.supplementsPath()
	tmp, err := os.CreateTemp(filepath.Dir(dst), supplementsFile+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(fmt.Errorf("write temp file: %w", err), discardTemp(tmp, tmpPath))
	}
	if err := tmp.Close(); err != nil {
		return errors.Join(fmt.Errorf("close temp file: %w", err), removeTemp(tmpPath))
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return errors.Join(fmt.Errorf("replace %s: %w", supplementsFile, err), removeTemp(tmpPath))
	}
	return nil
}
