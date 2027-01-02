// Package config manages neat's non-secret user state under ~/.neat/:
// config.json for internal state, and YAML files the user can edit too for
// characters, facility profiles, haul profiles and routes.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/rusher2004/new-eden-agent-toolkit/sharedfile"
)

// Character identifies a known EVE character by ID and display name, with
// what the user has told neat about it.
type Character struct {
	ID   int32  `json:"id" yaml:"id"`
	Name string `json:"name" yaml:"name"`
	// Account is a label the user chose for the EVE account the character
	// is on: characters with the same label share an account, so they can't
	// be logged in at the same time. Empty means unknown, not "on an
	// account of its own". ESI has no way to tell, so only the user can set it.
	Account string `json:"account,omitempty" yaml:"account,omitempty"`
	// Notes is free text about the character: what it's for, what it's
	// trained in, anything a plan should know.
	Notes string `json:"notes,omitempty" yaml:"notes,omitempty"`
}

// Config is neat's persisted, non-secret state. Most of it lives in YAML
// files under ~/.neat/ that the user can edit too (see Store); config.json
// keeps only internal state.
type Config struct {
	Characters       []Character
	FacilityProfiles []FacilityProfile
	HaulProfiles     []HaulProfile
	Routes           []Route
	Structures       []Structure
	HubProfiles      []HubProfile
	// AnalyticsDisabled turns off neat's anonymous usage statistics (see
	// analytics/). The zero value leaves it on; `neat analytics off` sets it.
	AnalyticsDisabled bool
}

// fileConfig is config.json. Characters, facility profiles and haul profiles
// were kept here before they moved to YAML; they're read only to move them.
type fileConfig struct {
	Characters        []Character         `json:"characters,omitempty"`
	FacilityProfiles  []FacilityProfile   `json:"facilityProfiles,omitempty"`
	HaulProfiles      []legacyHaulProfile `json:"haulProfiles,omitempty"`
	HubProfiles       []legacyHub         `json:"hubProfiles,omitempty"`
	AnalyticsDisabled bool                `json:"analyticsDisabled,omitempty"`
	// OfferedHubIDs are the built-in hubs already added to hubs.yaml, so a
	// hub the user deleted isn't added back.
	OfferedHubIDs []int64 `json:"offeredHubIds,omitempty"`
}

// legacyHaulProfile is a haul profile as config.json held it, with its
// pinned routes inline as system IDs.
type legacyHaulProfile struct {
	HaulProfile
	Outbound []int64 `json:"outbound,omitempty"`
	Return   []int64 `json:"return,omitempty"`
}

// Store reads and writes neat's state: config.json, plus one YAML file per
// kind of saved data next to it, which the user can edit by hand. Writes
// change only the fields that differ, so the user's comments, ordering,
// notes and their own keys survive.
type Store struct {
	path        string
	lockTimeout time.Duration
}

// defaultLockTimeout is how long a write waits for another neat to finish
// its own. A write takes milliseconds, so only a stuck process holds the
// lock this long.
const defaultLockTimeout = 30 * time.Second

// Option changes how a Store works.
type Option func(*Store)

// WithLockTimeout sets how long a write waits for the lock on neat's saved
// state before it fails with an error wrapping filelock.ErrTimeout. The
// default is 30 seconds.
func WithLockTimeout(d time.Duration) Option {
	return func(s *Store) { s.lockTimeout = d }
}

// NewStore resolves the default config path, ~/.neat/config.json.
func NewStore(opts ...Option) (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory: %w", err)
	}
	return NewStoreAt(filepath.Join(home, ".neat", "config.json"), opts...), nil
}

// NewStoreAt returns a Store backed by an explicit path, for tests and
// callers that need to override the location. The YAML files sit in the
// same directory.
func NewStoreAt(path string, opts ...Option) *Store {
	s := &Store{path: path, lockTimeout: defaultLockTimeout}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Path returns config.json's path.
func (s *Store) Path() string {
	return s.path
}

// SavePlan writes a build plan to a file of this name in plans/, beside
// config.json, and returns its path.
func (s *Store) SavePlan(name string, data []byte) (string, error) {
	dir := s.file("plans")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create plans directory: %w", err)
	}
	path := filepath.Join(dir, name)
	if err := writeAtomic(path, data); err != nil {
		return "", fmt.Errorf("write plan: %w", err)
	}
	return path, nil
}

func (s *Store) file(name string) string { return filepath.Join(filepath.Dir(s.path), name) }

func (s *Store) characters() yamlList[Character] {
	return yamlList[Character]{path: s.file("characters.yaml"), key: func(c Character) string { return strconv.Itoa(int(c.ID)) }, header: `Characters logged in to neat. neat keeps this file up to date, and you can edit it too.
account: your label for the EVE account the character is on. Characters with the same label share an account,
  so they can't be logged in at the same time. Leave it out if you don't know.
notes: anything about the character worth knowing when planning.`}
}

func (s *Store) facilities() yamlList[FacilityProfile] {
	return yamlList[FacilityProfile]{path: s.file("facilities.yaml"), key: func(p FacilityProfile) string { return strings.ToLower(p.Name) }, header: `Industry and reprocessing facilities neat plans with. neat keeps this file up to date, and you can edit it too.
Bonuses come from EVE's static data; this file records what EVE can't tell neat: rigs, services and taxes.`}
}

func (s *Store) haulProfiles() yamlList[HaulProfile] {
	return yamlList[HaulProfile]{path: s.file("haul_profiles.yaml"), key: func(p HaulProfile) string { return strings.ToLower(p.Name) }, header: `Hauling ships, their pilots and routing preferences. neat keeps this file up to date, and you can edit it too.
outbound_route and return_route name routes in routes.yaml.`}
}

func (s *Store) structures() yamlList[Structure] {
	return yamlList[Structure]{path: s.file("structures.yaml"), key: structureKey, header: `NPC stations and Upwell structures you work from. neat keeps this file up to date, and you can edit it too.
Names, types, systems and owners come from the game. The rest is what the game won't tell neat:
uses: what you use it for. clone_bay: yes, no or unknown, and how that's known (jump_clone: a character has a
  jump clone there; user: you checked in game). notes: anything else worth knowing when planning.`}
}

func (s *Store) hubs() yamlList[HubProfile] {
	return yamlList[HubProfile]{path: s.file("hubs.yaml"), key: hubKey, header: `Trade hubs to buy and sell at. neat keeps this file up to date, and you can edit it too.
neat starts it with the main hubs; delete any you don't use and they stay deleted. The first hub is the default.
validation is measured by neat on ESI data (validate_trade_hub). Structure hubs need a character with docking access (read_via).`}
}

func (s *Store) routes() yamlList[Route] {
	return yamlList[Route]{path: s.file("routes.yaml"), key: func(r Route) string { return strings.ToLower(r.Name) }, header: `Saved jump routes, by name: the systems in order. neat keeps this file up to date, and you can edit it too.
notes: why the route goes the way it does, for whoever plans with it next.`}
}

// Load reads neat's state. Missing files are empty, not errors, so first run
// has nothing special to handle. The first load after an upgrade moves
// characters, facility profiles and haul profiles out of config.json into
// their YAML files, and the first load of all starts hubs.yaml.
//
// Load takes the lock on neat's saved state only when it has one of those to
// do, so reading an up-to-date install never waits for a writer. Without the
// lock, a pending move is an error, and hubs that couldn't be added are
// returned from memory for the next load to write.
func (s *Store) Load() (cfg Config, err error) {
	fc, err := s.loadFile()
	if err != nil {
		return Config{}, err
	}
	if !fc.hasLegacySections() && !fc.hubsDue() {
		return s.loadLists(fc, nil)
	}
	release, lockErr := s.lockUpdates()
	if lockErr == nil {
		defer releaseInto(&err, release)
		return s.load()
	}
	// Whoever held the lock may have done the work meanwhile.
	if fc, err = s.loadFile(); err != nil {
		return Config{}, err
	}
	if fc.hasLegacySections() {
		return Config{}, fmt.Errorf("move saved data out of config.json: %w", lockErr)
	}
	if !fc.hubsDue() {
		return s.loadLists(fc, nil)
	}
	hubs, _, err := s.withFreshHubs(fc)
	if err != nil {
		return Config{}, err
	}
	warnHubsNotWritten(lockErr)
	return s.loadLists(fc, hubs)
}

// load is Load for a caller that holds the lock from lockUpdates, which it
// never takes itself: a second acquire in the same process would wait for
// the first.
func (s *Store) load() (Config, error) {
	fc, err := s.loadFile()
	if err != nil {
		return Config{}, err
	}
	if fc.hasLegacySections() {
		if fc, err = s.migrate(fc); err != nil {
			return Config{}, err
		}
	}
	var hubs []HubProfile
	if fc.hubsDue() {
		if hubs, err = s.seedHubs(fc); err != nil {
			return Config{}, err
		}
	}
	return s.loadLists(fc, hubs)
}

// loadLists reads the YAML files. hubs, if not nil, is used instead of
// hubs.yaml, which may not hold them if it couldn't be written.
func (s *Store) loadLists(fc fileConfig, hubs []HubProfile) (Config, error) {
	cfg := Config{AnalyticsDisabled: fc.AnalyticsDisabled, HubProfiles: hubs}
	var err error
	if cfg.Characters, err = s.characters().load(); err != nil {
		return Config{}, err
	}
	if cfg.FacilityProfiles, err = s.facilities().load(); err != nil {
		return Config{}, err
	}
	if cfg.HaulProfiles, err = s.haulProfiles().load(); err != nil {
		return Config{}, err
	}
	if cfg.Routes, err = s.routes().load(); err != nil {
		return Config{}, err
	}
	if cfg.Structures, err = s.structures().load(); err != nil {
		return Config{}, err
	}
	if hubs == nil {
		if cfg.HubProfiles, err = s.hubs().load(); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

// hasLegacySections reports whether config.json still holds data that
// belongs in the YAML files.
func (fc fileConfig) hasLegacySections() bool {
	return len(fc.Characters)+len(fc.FacilityProfiles)+len(fc.HaulProfiles) > 0
}

// hubsDue reports whether hubs.yaml is missing hubs: built-in ones not
// offered yet, or ones config.json used to hold.
func (fc fileConfig) hubsDue() bool {
	return len(fc.HubProfiles) > 0 || len(fc.freshHubs()) > 0
}

// freshHubs are the built-in hubs not yet offered to the user.
func (fc fileConfig) freshHubs() []HubProfile {
	var fresh []HubProfile
	for _, h := range BuiltinHubs {
		if !slices.Contains(fc.OfferedHubIDs, h.StationID) {
			fresh = append(fresh, h)
		}
	}
	return fresh
}

func (s *Store) loadFile() (fileConfig, error) {
	data, err := sharedfile.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, nil
	}
	if err != nil {
		return fileConfig{}, fmt.Errorf("read config %s: %w", s.path, err)
	}
	var fc fileConfig
	if err := json.Unmarshal(data, &fc); err != nil {
		return fileConfig{}, fmt.Errorf("parse config %s: %w", s.path, err)
	}
	return fc, nil
}

// migrate moves config.json's characters, facility profiles and haul
// profiles into their YAML files. A YAML file that already exists wins (a
// previous move was interrupted after writing it). config.json loses each
// section only after its YAML file is written. The caller holds the lock from
// lockUpdates.
func (s *Store) migrate(fc fileConfig) (fileConfig, error) {
	unlock := lockFile(s.path)
	defer unlock()
	if len(fc.Characters) > 0 {
		if err := moveTo(s.characters(), fc.Characters); err != nil {
			return fc, err
		}
	}
	if len(fc.FacilityProfiles) > 0 {
		if err := moveTo(s.facilities(), fc.FacilityProfiles); err != nil {
			return fc, err
		}
	}
	if len(fc.HaulProfiles) > 0 {
		var profiles []HaulProfile
		var routes []Route
		for _, lp := range fc.HaulProfiles {
			p := lp.HaulProfile
			if len(lp.Outbound) > 0 {
				p.OutboundRoute = p.Name + " outbound"
				routes = append(routes, legacyRoute(p.OutboundRoute, lp.Outbound))
			}
			if len(lp.Return) > 0 {
				p.ReturnRoute = p.Name + " return"
				routes = append(routes, legacyRoute(p.ReturnRoute, lp.Return))
			}
			profiles = append(profiles, p)
		}
		if len(routes) > 0 {
			if err := moveTo(s.routes(), routes); err != nil {
				return fc, err
			}
		}
		if err := moveTo(s.haulProfiles(), profiles); err != nil {
			return fc, err
		}
	}
	fc.Characters, fc.FacilityProfiles, fc.HaulProfiles = nil, nil, nil
	return fc, s.writeFile(fc)
}

func legacyRoute(name string, ids []int64) Route {
	r := Route{Name: name, Notes: "Moved from config.json, where it was pinned on the haul profile."}
	for _, id := range ids {
		r.Waypoints = append(r.Waypoints, RouteWaypoint{ID: id})
	}
	return r
}

// moveTo writes entries to a YAML file that doesn't exist yet.
func moveTo[T any](l yamlList[T], entries []T) error {
	if _, err := os.Stat(l.path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check %s: %w", l.path, err)
	}
	if _, err := l.sync(entries); err != nil {
		return fmt.Errorf("move %s out of config.json: %w", l.name(), err)
	}
	return nil
}

// updateLocks holds one in-process lock per config.lock path: a channel that
// takes one token, so waiting for it can time out. It lets this process's
// writers queue instead of polling the file lock against each other.
var updateLocks sync.Map

// lockUpdates takes the lock on all of neat's saved state, config.json and
// the YAML files: first within this process, then config.lock beside
// config.json, which keeps out other neat processes. It is always taken
// before any lockFile, never while holding one, and never twice by one call
// path, since the second would wait for the first. Both waits together last
// at most the store's lock timeout.
func (s *Store) lockUpdates() (release func() error, err error) {
	path := s.file("config.lock")
	deadline := time.Now().Add(s.lockTimeout)
	v, _ := updateLocks.LoadOrStore(path, make(chan struct{}, 1))
	local := v.(chan struct{})
	timer := time.NewTimer(s.lockTimeout)
	defer timer.Stop()
	select {
	case local <- struct{}{}:
	case <-timer.C:
		return nil, fmt.Errorf("lock saved state: wait for lock %s: %w", path, filelock.ErrTimeout)
	}
	unlock, err := filelock.Acquire(context.Background(), path, time.Until(deadline))
	if err != nil {
		<-local
		return nil, fmt.Errorf("lock saved state: %w", err)
	}
	return func() error {
		defer func() { <-local }()
		return unlock()
	}, nil
}

// releaseInto releases a lock in a defer, adding any failure to the
// function's own error.
func releaseInto(err *error, release func() error) {
	if rerr := release(); rerr != nil {
		*err = errors.Join(*err, fmt.Errorf("release saved state: %w", rerr))
	}
}

// Update loads neat's state, applies change to it and saves the result,
// holding one lock, against other goroutines and other neat processes, from
// the load to the save. Every writer goes through Update: a Save of a Config
// loaded earlier writes back that whole Config, undoing whatever another
// writer saved in between (the login page, parallel tool calls and other
// neat commands can all write). If change returns an error, nothing is
// saved. change must not write through a Store itself: it would wait for the
// lock its own Update holds. Update returns every value it changed in the
// YAML files.
func (s *Store) Update(change func(*Config) error) (changes []Change, err error) {
	release, err := s.lockUpdates()
	if err != nil {
		return nil, err
	}
	defer releaseInto(&err, release)
	cfg, err := s.load()
	if err != nil {
		return nil, err
	}
	if err := change(&cfg); err != nil {
		return nil, err
	}
	return s.saveChanges(cfg)
}

// Save writes cfg, changing only what differs from what's on disk. It
// replaces everything with cfg, so use Update to change state that's
// already saved.
func (s *Store) Save(cfg Config) error {
	_, err := s.SaveChanges(cfg)
	return err
}

// SaveChanges writes cfg like Save and returns every value it changed in the
// YAML files.
func (s *Store) SaveChanges(cfg Config) (changes []Change, err error) {
	release, err := s.lockUpdates()
	if err != nil {
		return nil, err
	}
	defer releaseInto(&err, release)
	return s.saveChanges(cfg)
}

func (s *Store) saveChanges(cfg Config) ([]Change, error) {
	if err := s.saveFile(cfg); err != nil {
		return nil, err
	}
	var all []Change
	for _, sync := range []func() ([]Change, error){
		func() ([]Change, error) { return s.characters().sync(cfg.Characters) },
		func() ([]Change, error) { return s.facilities().sync(cfg.FacilityProfiles) },
		func() ([]Change, error) { return s.haulProfiles().sync(cfg.HaulProfiles) },
		func() ([]Change, error) { return s.routes().sync(cfg.Routes) },
		func() ([]Change, error) { return s.structures().sync(cfg.Structures) },
		func() ([]Change, error) { return s.hubs().sync(cfg.HubProfiles) },
	} {
		c, err := sync()
		if err != nil {
			return all, err
		}
		all = append(all, c...)
	}
	return all, nil
}

func (s *Store) saveFile(cfg Config) error {
	unlock := lockFile(s.path)
	defer unlock()
	fc, err := s.loadFile()
	if err != nil {
		return err
	}
	if _, err := os.Stat(s.path); err == nil && fc.AnalyticsDisabled == cfg.AnalyticsDisabled && !fc.hasLegacySections() {
		return nil
	}
	// Legacy hub profiles stay until seedHubs has written them to hubs.yaml.
	return s.writeFile(fileConfig{AnalyticsDisabled: cfg.AnalyticsDisabled, OfferedHubIDs: fc.OfferedHubIDs, HubProfiles: fc.HubProfiles})
}

// seedHubs starts hubs.yaml with the built-in hubs and any hub profiles
// config.json had, and adds built-in hubs a later neat release introduced.
// A built-in hub is offered once: if the user deletes it, it stays deleted.
// It returns the hubs. Failing to write is not an error, since loading must
// work even where neat can't write: the hubs are returned anyway, and the
// next load tries again. The caller holds the lock from lockUpdates.
func (s *Store) seedHubs(fc fileConfig) ([]HubProfile, error) {
	unlock := lockFile(s.path)
	defer unlock()
	hubs, fc, err := s.withFreshHubs(fc)
	if err != nil {
		return nil, err
	}
	if _, err := s.hubs().sync(hubs); err != nil {
		warnHubsNotWritten(err)
		return hubs, nil
	}
	if err := s.writeFile(fc); err != nil {
		slog.Default().Warn("config: couldn't record the built-in hubs added to hubs.yaml in config.json", "error", err)
	}
	return hubs, nil
}

func warnHubsNotWritten(err error) {
	slog.Default().Warn("config: couldn't write hubs.yaml; using the built-in hubs in memory and trying again next time", "error", err)
}

// withFreshHubs returns hubs.yaml's hubs plus the ones it's missing, and fc
// recording them as added. It writes nothing.
func (s *Store) withFreshHubs(fc fileConfig) ([]HubProfile, fileConfig, error) {
	l := s.hubs()
	hubs, err := l.load()
	if err != nil {
		return nil, fc, err
	}
	if _, err := os.Stat(l.path); errors.Is(err, os.ErrNotExist) {
		// Hubs the user saved before come first, so the default stays theirs.
		for _, lh := range fc.HubProfiles {
			hubs = append(hubs, lh.hub())
		}
	}
	have := map[int64]bool{}
	for _, h := range hubs {
		have[h.StationID] = true
	}
	for _, h := range fc.freshHubs() {
		if !have[h.StationID] {
			hubs = append(hubs, h)
		}
		fc.OfferedHubIDs = append(fc.OfferedHubIDs, h.StationID)
	}
	fc.HubProfiles = nil
	return hubs, fc, nil
}

// writeFile writes config.json atomically (temp file + rename), creating
// parent directories as needed.
func (s *Store) writeFile(fc fileConfig) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}

	data, err := json.MarshalIndent(fc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	if err := writeAtomic(s.path, data); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// writeAtomic replaces the file at path with data through a temporary file
// of its own in the same directory, so a reader sees the old contents or the
// new, never part of either, and two processes writing at once never share a
// temporary file. The file is readable by the user only.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		return errors.Join(fmt.Errorf("write %s: %w", tmp, err), f.Close(), os.Remove(tmp))
	}
	if err := f.Close(); err != nil {
		return errors.Join(fmt.Errorf("close %s: %w", tmp, err), os.Remove(tmp))
	}
	if err := sharedfile.Rename(tmp, path); err != nil {
		return errors.Join(fmt.Errorf("move %s into place: %w", tmp, err), os.Remove(tmp))
	}
	return nil
}
