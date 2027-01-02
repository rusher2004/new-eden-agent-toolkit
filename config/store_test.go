package config_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
)

const legacyConfig = `{
  "characters": [{"id": 1, "name": "Main"}, {"id": 2, "name": "Alt"}],
  "facilityProfiles": [{"name": "Home Sotiyo", "kind": "upwell", "structureType": 35827, "systemId": 30001324, "notes": "measured 2026-11-17"}],
  "haulProfiles": [{"name": "JF Nomad", "shipTypeId": 28846, "pilotId": 1, "holdM3": 158400, "outbound": [30000142, 30001324], "prefs": {"optimize": "fuel"}}],
  "hubProfiles": [{"name": "Jita 4-4", "regionId": 10000002, "stationId": 60003760}],
  "analyticsDisabled": true
}`

func legacyStore(t *testing.T) (*config.Store, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacyConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.NewStoreAt(filepath.Join(dir, "config.json")), dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStore_MovesLegacySectionsToYAML(t *testing.T) {
	store, dir := legacyStore(t)
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Characters) != 2 || len(cfg.FacilityProfiles) != 1 || len(cfg.HaulProfiles) != 1 || len(cfg.HubProfiles) != len(config.BuiltinHubs) || !cfg.AnalyticsDisabled {
		t.Fatalf("loaded = %+v", cfg)
	}
	prof := cfg.HaulProfiles[0]
	if prof.OutboundRoute != "JF Nomad outbound" || prof.Prefs.Optimize != "fuel" {
		t.Errorf("haul profile = %+v", prof)
	}
	r, ok := cfg.Route("JF Nomad outbound")
	if !ok || len(r.Waypoints) != 2 || r.Waypoints[1].ID != 30001324 {
		t.Errorf("route = %+v, %v", r, ok)
	}
	if f, _ := cfg.FacilityProfile("home sotiyo"); f.Notes != "measured 2026-11-17" {
		t.Errorf("facility notes lost: %+v", f)
	}

	var left map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, "config.json"))), &left); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"characters", "facilityProfiles", "haulProfiles"} {
		if _, ok := left[k]; ok {
			t.Errorf("config.json still has %s", k)
		}
	}
	if left["analyticsDisabled"] != true || left["hubProfiles"] != nil || len(left["offeredHubIds"].([]any)) != len(config.BuiltinHubs) {
		t.Errorf("config.json = %v, want analytics kept, hubs moved and built-ins recorded as offered", left)
	}
	if h, _ := cfg.HubProfile(""); h.Name != "Jita 4-4" || h.Region.ID != 10000002 {
		t.Errorf("default hub = %+v, want the user's own Jita 4-4 first", h)
	}
	chars := read(t, filepath.Join(dir, "characters.yaml"))
	if !strings.HasPrefix(chars, "# Characters logged in to neat.") || !strings.Contains(chars, "- id: 1\n  name: Main\n") {
		t.Errorf("characters.yaml:\n%s", chars)
	}
	if hp := read(t, filepath.Join(dir, "haul_profiles.yaml")); !strings.Contains(hp, "outbound_route: JF Nomad outbound") || !strings.Contains(hp, "ship_type_id: 28846") {
		t.Errorf("haul_profiles.yaml:\n%s", hp)
	}

	again, err := store.Load()
	if err != nil || len(again.Characters) != 2 || len(again.Routes) != 1 {
		t.Errorf("second load = %+v, %v", again, err)
	}
}

func TestStore_ExistingYAMLWinsOverLegacy(t *testing.T) {
	store, dir := legacyStore(t)
	if err := os.WriteFile(filepath.Join(dir, "characters.yaml"), []byte("- id: 9\n  name: Already here\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Characters) != 1 || cfg.Characters[0].ID != 9 {
		t.Errorf("characters = %+v, want the YAML file's", cfg.Characters)
	}
}

func TestStore_SaveKeepsHandEditsAndReportsChanges(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	hand := "# My characters\n- id: 1\n  name: Main\n  notes: |\n    My main. Written by hand.\n  fleet_role: fc # my own key\n- id: 2\n  name: Alt\n"
	if err := os.WriteFile(filepath.Join(dir, "characters.yaml"), []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Characters[0].Notes != "My main. Written by hand.\n" {
		t.Errorf("notes = %q", cfg.Characters[0].Notes)
	}
	if _, err := cfg.SetCharacterAccount(2, "Alts"); err != nil {
		t.Fatal(err)
	}
	changes, err := store.SaveChanges(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0] != (config.Change{File: "characters.yaml", Entry: "2", Field: "account", New: "Alts"}) {
		t.Errorf("changes = %+v", changes)
	}
	got := read(t, filepath.Join(dir, "characters.yaml"))
	for _, want := range []string{"# My characters\n", "    My main. Written by hand.\n", "  fleet_role: fc # my own key\n", "- id: 2\n  name: Alt\n  account: Alts\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("characters.yaml is missing %q:\n%s", want, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "facilities.yaml")); !os.IsNotExist(err) {
		t.Error("saving created an empty facilities.yaml")
	}
}

func TestStore_BrokenYAMLFailsLoadAndSave(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	broken := "- id: 1\n  name: [oops\n"
	if err := os.WriteFile(filepath.Join(dir, "characters.yaml"), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), "characters.yaml isn't valid YAML") {
		t.Errorf("load err = %v", err)
	}
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 1, Name: "X"}}}); err == nil {
		t.Error("save over a broken file: want an error")
	}
	if got := read(t, filepath.Join(dir, "characters.yaml")); got != broken {
		t.Errorf("broken file changed: %q", got)
	}
}

func TestStore_BuiltinHubsSeededOnceAndDeletionsStick(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.HubProfiles) != len(config.BuiltinHubs) || cfg.HubProfiles[0].StationID != 60003760 {
		t.Fatalf("hubs = %+v", cfg.HubProfiles)
	}
	if !strings.HasPrefix(read(t, filepath.Join(dir, "hubs.yaml")), "# Trade hubs to buy and sell at.") {
		t.Error("hubs.yaml has no header")
	}
	if err := cfg.DeleteHubProfile("Amamake"); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	again, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(again.HubProfiles) != len(config.BuiltinHubs)-1 {
		t.Errorf("a deleted built-in hub came back: %d hubs", len(again.HubProfiles))
	}
	if _, ok := again.HubProfile("Amamake"); ok {
		t.Error("Amamake found after deleting it")
	}
	if h, ok := again.HubProfile("Perimeter - Tranquility Trading Tower"); !ok || !h.IsStructure() {
		t.Errorf("structure hub = %+v, %v", h, ok)
	}
	if h, ok := again.HubProfile("amarr"); !ok || h.StationID != 60008494 {
		t.Errorf("lookup by system name = %+v, %v", h, ok)
	}
}

func TestStore_LegacyBuiltinHubKeepsItsSystem(t *testing.T) {
	store, _ := legacyStore(t)
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := cfg.HubProfile("Jita")
	if !ok || h.Name != "Jita 4-4" || h.System == nil || h.System.ID != 30000142 || h.Region.Name != "The Forge" || h.Tier != "major" {
		t.Errorf("migrated Jita 4-4 = %+v, %v; want the user's name with the built-in hub's system, region and tier", h, ok)
	}
}

func TestConfig_HubBySharedSystemNameIsAmbiguous(t *testing.T) {
	cfg := config.Config{HubProfiles: slices.Clone(config.BuiltinHubs)}
	if h, ok := cfg.HubProfile("Perimeter"); ok {
		t.Errorf("Perimeter found %s, though two hubs are there", h.Name)
	}
	if err := cfg.DeleteHubProfile("Perimeter"); err == nil || !strings.Contains(err.Error(), "name one") {
		t.Errorf("delete Perimeter = %v, want an ambiguity error", err)
	}
	if len(cfg.HubProfiles) != len(config.BuiltinHubs) {
		t.Errorf("an ambiguous delete removed a hub")
	}
}

func TestStore_FillingEmptyPrefsWritesBlockYAML(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	cfg := config.Config{HaulProfiles: []config.HaulProfile{{Name: "JF", ShipTypeID: 28846, PilotID: 1, HoldM3: 100}}}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "haul_profiles.yaml")); !strings.Contains(got, "  prefs: {}\n") {
		t.Fatalf("empty prefs aren't written as {}:\n%s", got)
	}
	cfg.HaulProfiles[0].Prefs.AvoidSystems = []int64{30000142, 30001324}
	cfg.HaulProfiles[0].Prefs.Optimize = "fuel"
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	// A block list merged into the flow mapping {} isn't valid YAML, even
	// where a lenient parser reads it back, so the mapping is re-added whole.
	got := read(t, filepath.Join(dir, "haul_profiles.yaml"))
	if !strings.Contains(got, "  prefs:\n") || strings.Contains(got, "{") {
		t.Errorf("prefs aren't written as a block mapping:\n%s", got)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p := loaded.HaulProfiles[0].Prefs; len(p.AvoidSystems) != 2 || p.Optimize != "fuel" {
		t.Errorf("prefs = %+v", p)
	}
}

func TestStore_ConcurrentUpdatesKeepEveryChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() {
			// A Store per writer, as separate tool handlers would hold.
			_, err := config.NewStoreAt(path).Update(func(c *config.Config) error {
				c.UpsertCharacter(config.Character{ID: int32(i + 1), Name: fmt.Sprintf("Pilot %d", i+1)})
				return nil
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.NewStoreAt(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Characters) != n {
		t.Fatalf("got %d characters after %d concurrent updates, want %d", len(cfg.Characters), n, n)
	}
}

func TestStore_UpdateErrorSavesNothing(t *testing.T) {
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 1, Name: "Main"}}}); err != nil {
		t.Fatal(err)
	}
	want := errors.New("refused")
	if _, err := store.Update(func(c *config.Config) error {
		c.Characters = nil
		return want
	}); !errors.Is(err, want) {
		t.Fatalf("Update error = %v, want %v", err, want)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Characters) != 1 {
		t.Fatalf("got %d characters, want the 1 saved before the failed update", len(cfg.Characters))
	}
}

// The environment of a helper process: what it does, and which one it is.
const (
	helperModeEnv = "CONFIG_HELPER"
	helperIDEnv   = "CONFIG_HELPER_ID"
)

const (
	helperUpdates   = 25
	planSize        = 1 << 18
	planWrites      = 20
	doneFile        = "writer-done"
	readyFilePrefix = "reader-ready-"
)

// TestHelperProcess is not a test: it is the body of the helper processes the
// cross-process tests start. It does nothing unless helperModeEnv is set.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperModeEnv)
	if mode == "" {
		return
	}
	id, err := strconv.Atoi(os.Getenv(helperIDEnv))
	if err != nil {
		t.Fatal(err)
	}
	store, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(store.Path())
	switch mode {
	case "update":
		for i := range helperUpdates {
			addCharacter(t, store, id*helperUpdates+i+1)
		}
	case "load":
		// Loads until the writer is done. Characters are only ever added, so
		// a count that drops means a load read a file as missing or empty.
		for last, loads := 0, 0; ; loads++ {
			_, doneErr := os.Stat(filepath.Join(dir, doneFile))
			cfg, err := store.Load()
			if err != nil {
				t.Fatalf("load %d: %v", loads, err)
			}
			if len(cfg.Characters) < last || !reflect.DeepEqual(cfg.HubProfiles, config.BuiltinHubs) {
				t.Fatalf("load %d: %d characters after %d, %d hubs", loads, len(cfg.Characters), last, len(cfg.HubProfiles))
			}
			last = len(cfg.Characters)
			if loads == 0 {
				writeTestFile(t, filepath.Join(dir, readyFilePrefix+strconv.Itoa(id)), "")
			}
			if doneErr == nil {
				return
			}
		}
	case "plan":
		for range planWrites {
			if _, err := store.SavePlan("same.json", planData(id)); err != nil {
				t.Fatal(err)
			}
		}
	case "first-run":
		// Loads and updates from several goroutines at once, with a
		// migration and hubs pending for whichever gets there first.
		var wg sync.WaitGroup
		for i := range 4 {
			wg.Go(func() {
				if _, err := store.Load(); err != nil {
					t.Errorf("load: %v", err)
				}
			})
			wg.Go(func() {
				if _, err := store.Update(func(c *config.Config) error {
					c.UpsertCharacter(config.Character{ID: int32(100 + id*4 + i), Name: "Added"})
					return nil
				}); err != nil {
					t.Errorf("update: %v", err)
				}
			})
		}
		wg.Wait()
	default:
		t.Fatalf("unknown helper mode %q", mode)
	}
}

func addCharacter(t *testing.T, store *config.Store, id int) {
	t.Helper()
	if _, err := store.Update(func(c *config.Config) error {
		c.UpsertCharacter(config.Character{ID: int32(id), Name: fmt.Sprintf("Pilot %d", id)})
		return nil
	}); err != nil {
		t.Fatalf("update adding %d: %v", id, err)
	}
}

// planData is a plan whose every byte names its writer, and whose length
// does too, so a mix of two plans or part of one shows.
func planData(id int) []byte {
	return bytes.Repeat([]byte{byte('a' + id)}, planSize+id*1000)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// homeStore is the default store over a temporary home, which helper
// processes inherit, and its directory.
func homeStore(t *testing.T, opts ...config.Option) (*config.Store, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store, err := config.NewStore(opts...)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".neat")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return store, dir
}

// startHelper runs TestHelperProcess in another process. The returned wait
// fails the test if the helper did; the helper is killed if the test ends or
// two minutes pass first.
func startHelper(t *testing.T, mode string, id int) (wait func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), helperModeEnv+"="+mode, helperIDEnv+"="+strconv.Itoa(id))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	wait = sync.OnceFunc(func() {
		defer cancel()
		if err := cmd.Wait(); err != nil {
			t.Errorf("%s helper %d: %v\n%s", mode, id, err, out.String())
		}
	})
	t.Cleanup(func() {
		cancel()
		wait()
	})
	return wait
}

// holdLock holds config.lock in dir, as another neat would, until released
// or the test ends.
func holdLock(t *testing.T, dir string) (release func()) {
	t.Helper()
	unlock, err := filelock.Acquire(t.Context(), filepath.Join(dir, "config.lock"), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	release = sync.OnceFunc(func() {
		if err := unlock(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(release)
	return release
}

func characterIDs(cfg config.Config) []int {
	var ids []int
	for _, c := range cfg.Characters {
		ids = append(ids, int(c.ID))
	}
	slices.Sort(ids)
	return ids
}

func idsUpTo(n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i + 1
	}
	return ids
}

// wantNoTempFiles fails if a write left its temporary file behind.
func wantNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
}

// captureLog collects what neat logs during the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &b
}

func TestUpdateSerializesAcrossProcesses(t *testing.T) {
	store, dir := homeStore(t)
	const helpers = 4
	var waits []func()
	for id := range helpers {
		waits = append(waits, startHelper(t, "update", id))
	}
	for _, wait := range waits {
		wait()
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := characterIDs(cfg), idsUpTo(helpers*helperUpdates); !slices.Equal(got, want) {
		t.Errorf("%d characters = %v, want all %d", len(got), got, len(want))
	}
	wantNoTempFiles(t, dir)
}

func TestUpdateReportsLockTimeout(t *testing.T) {
	const timeout = 50 * time.Millisecond
	dir := t.TempDir()
	lock := filepath.Join(dir, "config.lock")
	store := config.NewStoreAt(filepath.Join(dir, "config.json"), config.WithLockTimeout(timeout))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 1, Name: "Main"}}}); err != nil {
		t.Fatal(err)
	}
	before := read(t, filepath.Join(dir, "characters.yaml"))

	writes := map[string]func() error{
		"Update": func() error {
			_, err := store.Update(func(*config.Config) error {
				t.Error("Update ran the change without the lock")
				return nil
			})
			return err
		},
		"Save": func() error { return store.Save(config.Config{}) },
		"SaveChanges": func() error {
			_, err := store.SaveChanges(config.Config{})
			return err
		},
	}
	check := func(t *testing.T) {
		t.Helper()
		for name, write := range writes {
			start := time.Now()
			err := write()
			if !errors.Is(err, filelock.ErrTimeout) || !strings.Contains(err.Error(), lock) {
				t.Errorf("%s = %v, want filelock.ErrTimeout naming %s", name, err, lock)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("%s took %v with a %v timeout", name, d, timeout)
			}
		}
		if got := read(t, filepath.Join(dir, "characters.yaml")); got != before {
			t.Errorf("characters.yaml changed without the lock:\n%s", got)
		}
	}

	t.Run("held by another process", func(t *testing.T) {
		release := holdLock(t, dir)
		check(t)
		release()
		if _, err := store.Update(func(*config.Config) error { return nil }); err != nil {
			t.Errorf("Update after the lock was released: %v", err)
		}
	})
	t.Run("held by this process", func(t *testing.T) {
		if _, err := config.NewStoreAt(store.Path()).Update(func(*config.Config) error {
			check(t)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestLoadOnUpToDateInstallDoesNotLock(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "config.lock")
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if _, err := store.Update(func(c *config.Config) error {
		c.UpsertCharacter(config.Character{ID: 1, Name: "Main"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := config.Config{Characters: []config.Character{{ID: 1, Name: "Main"}}, HubProfiles: config.BuiltinHubs}
	check := func() {
		t.Helper()
		start := time.Now()
		got, err := store.Load()
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Load = %+v, %v, want %+v", got, err, want)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("Load took %v", d)
		}
	}
	release := holdLock(t, dir)
	check()
	release()

	// Nor does it leave a lock file where there was none.
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Load created %s (stat: %v)", lock, err)
	}
}

func TestSavePlanIsAtomic(t *testing.T) {
	_, dir := homeStore(t)
	plan := filepath.Join(dir, "plans", "same.json")
	complete := func(data []byte) bool {
		return len(data) > 0 && bytes.Equal(data, planData(int(data[0]-'a')))
	}
	const helpers = 4
	done := make(chan struct{})
	var waits []func()
	for id := range helpers {
		waits = append(waits, startHelper(t, "plan", id))
	}
	go func() {
		defer close(done)
		for _, wait := range waits {
			wait()
		}
	}()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		data, err := os.ReadFile(plan)
		if running && (errors.Is(err, os.ErrNotExist) || (err != nil && runtime.GOOS == "windows")) {
			continue // not written yet, or Windows refusing to open it mid-rename
		}
		if err != nil {
			t.Fatal(err)
		}
		if !complete(data) {
			t.Fatalf("plan of %d bytes isn't one writer's whole plan", len(data))
		}
	}
	entries, err := os.ReadDir(filepath.Dir(plan))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("plans/ holds %v, want only same.json", entries)
	}
}

func TestUpdateOnFreshAndLegacyInstall(t *testing.T) {
	added := config.Character{ID: 3, Name: "New"}
	legacyHubs := slices.Clone(config.BuiltinHubs)
	legacyHubs[0].Name = "Jita 4-4"
	for name, tc := range map[string]struct {
		configJSON string
		want       config.Config
		files      []string
	}{
		"fresh": {
			want:  config.Config{Characters: []config.Character{added}, HubProfiles: config.BuiltinHubs},
			files: []string{"characters.yaml", "config.json", "config.lock", "hubs.yaml"},
		},
		"legacy": {
			configJSON: legacyConfig,
			want: config.Config{
				Characters:       []config.Character{{ID: 1, Name: "Main"}, {ID: 2, Name: "Alt"}, added},
				FacilityProfiles: []config.FacilityProfile{{Name: "Home Sotiyo", Kind: "upwell", StructureType: 35827, SystemID: 30001324, Notes: "measured 2026-11-17"}},
				HaulProfiles:     []config.HaulProfile{{Name: "JF Nomad", ShipTypeID: 28846, PilotID: 1, HoldM3: 158400, OutboundRoute: "JF Nomad outbound", Prefs: config.RoutePrefs{Optimize: "fuel"}}},
				Routes: []config.Route{{Name: "JF Nomad outbound", Notes: "Moved from config.json, where it was pinned on the haul profile.",
					Waypoints: []config.RouteWaypoint{{ID: 30000142}, {ID: 30001324}}}},
				HubProfiles:       legacyHubs,
				AnalyticsDisabled: true,
			},
			files: []string{"characters.yaml", "config.json", "config.lock", "facilities.yaml", "haul_profiles.yaml", "hubs.yaml", "routes.yaml"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			store, dir := homeStore(t)
			if tc.configJSON != "" {
				writeTestFile(t, store.Path(), tc.configJSON)
			}
			start := time.Now()
			changes, err := store.Update(func(c *config.Config) error {
				c.UpsertCharacter(added)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d > 5*time.Second {
				t.Errorf("Update took %v: did it wait for its own lock?", d)
			}
			if want := []config.Change{{File: "characters.yaml", Entry: "3", New: "added"}}; !slices.Equal(changes, want) {
				t.Errorf("changes = %+v, want %+v", changes, want)
			}
			got, err := store.Load()
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Load = %+v, %v\nwant %+v", got, err, tc.want)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			var files []string
			for _, e := range entries {
				files = append(files, e.Name())
			}
			if !slices.Equal(files, tc.files) {
				t.Errorf("files = %v, want %v", files, tc.files)
			}
			var left map[string]any
			if err := json.Unmarshal([]byte(read(t, store.Path())), &left); err != nil {
				t.Fatal(err)
			}
			var offered []any
			for _, h := range config.BuiltinHubs {
				offered = append(offered, float64(h.StationID))
			}
			want := map[string]any{"offeredHubIds": offered}
			if tc.want.AnalyticsDisabled {
				want["analyticsDisabled"] = true
			}
			if !reflect.DeepEqual(left, want) {
				t.Errorf("config.json = %v, want %v", left, want)
			}
		})
	}
}

// Several processes, each loading and updating from several goroutines, all
// find a legacy install to move: none waits on a lock it or another holds in
// the wrong order, and nothing is lost.
func TestConcurrentFirstRunsMigrateOnceWithoutDeadlock(t *testing.T) {
	store, dir := homeStore(t)
	writeTestFile(t, store.Path(), legacyConfig)
	const helpers = 3
	start := time.Now()
	var waits []func()
	for id := range helpers {
		waits = append(waits, startHelper(t, "first-run", id))
	}
	for _, wait := range waits {
		wait()
	}
	if d := time.Since(start); d > 25*time.Second {
		t.Errorf("took %v, near the 30s lock timeout", d)
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []int{1, 2}
	for i := range helpers * 4 {
		want = append(want, 100+i)
	}
	if got := characterIDs(cfg); !slices.Equal(got, want) {
		t.Errorf("characters = %v, want %v", got, want)
	}
	if len(cfg.FacilityProfiles) != 1 || len(cfg.HaulProfiles) != 1 || len(cfg.Routes) != 1 || len(cfg.HubProfiles) != len(config.BuiltinHubs) || !cfg.AnalyticsDisabled {
		t.Errorf("loaded = %+v", cfg)
	}
	wantNoTempFiles(t, dir)
}

// unwritable are the ways config.lock can't be had, each set up on dir.
var unwritable = map[string]func(t *testing.T, dir string){
	"lock held": func(t *testing.T, dir string) { holdLock(t, dir) },
	"lock path unusable": func(t *testing.T, dir string) {
		if err := os.Mkdir(filepath.Join(dir, "config.lock"), 0o700); err != nil {
			t.Fatal(err)
		}
	},
	"unwritable directory": func(t *testing.T, dir string) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("directory permissions don't stop this user from writing")
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Error(err)
			}
		})
	},
}

func TestLoadSeedingFailureKeepsBuiltinHubs(t *testing.T) {
	legacyHubs := append([]config.HubProfile{{StationID: 60000004, Name: "My market", Kind: config.HubNPCStation, Region: config.NamedID{ID: 10000016}}}, config.BuiltinHubs...)
	for name, block := range unwritable {
		for _, tc := range []struct {
			name, configJSON string
			want             config.Config
		}{
			{"fresh", "", config.Config{HubProfiles: config.BuiltinHubs}},
			{"saved hubs", `{"hubProfiles": [{"name": "My market", "regionId": 10000016, "stationId": 60000004}], "analyticsDisabled": true}`,
				config.Config{HubProfiles: legacyHubs, AnalyticsDisabled: true}},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				store, dir := homeStore(t, config.WithLockTimeout(50*time.Millisecond))
				if tc.configJSON != "" {
					writeTestFile(t, store.Path(), tc.configJSON)
				}
				log := captureLog(t)
				block(t, dir)
				got, err := store.Load()
				if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Errorf("Load = %+v, %v\nwant %+v", got, err, tc.want)
				}
				if n := strings.Count(log.String(), "level=WARN"); n != 1 || !strings.Contains(log.String(), "couldn't write hubs.yaml") || !strings.Contains(log.String(), "config.lock") {
					t.Errorf("log = %q, want one warning about hubs.yaml naming config.lock", log.String())
				}
				if _, err := os.Stat(filepath.Join(dir, "hubs.yaml")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("hubs.yaml written without the lock (stat: %v)", err)
				}
			})
		}
		t.Run(name+"/pending migration", func(t *testing.T) {
			store, dir := homeStore(t, config.WithLockTimeout(50*time.Millisecond))
			writeTestFile(t, store.Path(), legacyConfig)
			block(t, dir)
			cfg, err := store.Load()
			if err == nil || !strings.HasPrefix(err.Error(), "move saved data out of config.json: ") || !strings.Contains(err.Error(), filepath.Join(dir, "config.lock")) {
				t.Errorf("Load error = %v, want the failed move naming config.lock", err)
			}
			if name == "lock held" && !errors.Is(err, filelock.ErrTimeout) {
				t.Errorf("Load error = %v, want filelock.ErrTimeout", err)
			}
			if !reflect.DeepEqual(cfg, config.Config{}) {
				t.Errorf("Load = %+v with its error", cfg)
			}
			if got := read(t, store.Path()); got != legacyConfig {
				t.Errorf("config.json changed without the lock:\n%s", got)
			}
		})
		t.Run(name+"/update", func(t *testing.T) {
			store, dir := homeStore(t, config.WithLockTimeout(50*time.Millisecond))
			block(t, dir)
			if _, err := store.Update(func(*config.Config) error { return nil }); err == nil || !strings.HasPrefix(err.Error(), "lock saved state: ") || !strings.Contains(err.Error(), filepath.Join(dir, "config.lock")) {
				t.Errorf("Update error = %v, want the failed lock naming config.lock", err)
			}
		})
	}
}

// Hubs that couldn't be written are written by the next load that can, and a
// deleted one doesn't come back from memory meanwhile.
func TestLoadSeedsHubsOnceTheLockIsFree(t *testing.T) {
	store, dir := homeStore(t, config.WithLockTimeout(50*time.Millisecond))
	release := holdLock(t, dir)
	captureLog(t)
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	release()
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "hubs.yaml")); strings.Count(got, "\n- id: ") != len(config.BuiltinHubs) {
		t.Errorf("hubs.yaml after a load with the lock free:\n%s", got)
	}

	// Amamake deleted, and Jita new in this release.
	offered := make([]int64, 0, len(config.BuiltinHubs))
	for _, h := range config.BuiltinHubs[1:] {
		offered = append(offered, h.StationID)
	}
	fc, err := json.Marshal(map[string]any{"offeredHubIds": offered})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, store.Path(), string(fc))
	writeTestFile(t, filepath.Join(dir, "hubs.yaml"), "- id: 60008494\n  name: Amarr\n  region:\n    id: 10000043\n    name: Domain\n")
	holdLock(t, dir)
	cfg, err := store.Load()
	want := []config.HubProfile{{StationID: 60008494, Name: "Amarr", Region: config.NamedID{ID: 10000043, Name: "Domain"}}, config.BuiltinHubs[0]}
	if err != nil || !reflect.DeepEqual(cfg.HubProfiles, want) {
		t.Errorf("hubs = %+v, %v, want the saved hub and the new one", cfg.HubProfiles, err)
	}
}

func TestLoadDuringUpdateNeverFails(t *testing.T) {
	store, dir := homeStore(t)
	const readers = 3
	var waits []func()
	for id := range readers {
		waits = append(waits, startHelper(t, "load", id))
	}
	deadline := time.Now().Add(time.Minute)
	for id := range readers {
		for {
			if _, err := os.Stat(filepath.Join(dir, readyFilePrefix+strconv.Itoa(id))); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("reader %d never loaded", id)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	startHelper(t, "update", 0)()
	writeTestFile(t, filepath.Join(dir, doneFile), "")
	for _, wait := range waits {
		wait()
	}
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := characterIDs(cfg), idsUpTo(helperUpdates); !slices.Equal(got, want) {
		t.Errorf("characters = %v, want %v", got, want)
	}
}
