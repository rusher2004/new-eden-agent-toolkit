package mcp

import (
	"context"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// --- list_universe_regions / get_universe_region / list_universe_constellations /
// get_universe_constellation / list_universe_systems / get_universe_system ---
//
// fakeRegionCache/fakeConstellationCache/fakeSystemCache stand in for a real
// *sde.Store, which would otherwise attempt live network I/O on every test run.

type fakeRegionCache struct {
	region    sde.Region
	regionOK  bool
	regionErr error
	ids       []int64
	idsErr    error
	putErr    error
	putCalls  []sde.Region
}

func (f *fakeRegionCache) Region(ctx context.Context, userAgent string, id int64) (sde.Region, bool, error) {
	return f.region, f.regionOK, f.regionErr
}
func (f *fakeRegionCache) PutRegion(r sde.Region) error {
	f.putCalls = append(f.putCalls, r)
	return f.putErr
}
func (f *fakeRegionCache) RegionIDs(ctx context.Context, userAgent string) ([]int64, error) {
	return f.ids, f.idsErr
}

type fakeConstellationCache struct {
	constellation   sde.Constellation
	constellationOK bool
	err             error
	ids             []int64
	idsErr          error
	putErr          error
	putCalls        []sde.Constellation
}

func (f *fakeConstellationCache) Constellation(ctx context.Context, userAgent string, id int64) (sde.Constellation, bool, error) {
	return f.constellation, f.constellationOK, f.err
}
func (f *fakeConstellationCache) PutConstellation(c sde.Constellation) error {
	f.putCalls = append(f.putCalls, c)
	return f.putErr
}
func (f *fakeConstellationCache) ConstellationIDs(ctx context.Context, userAgent string) ([]int64, error) {
	return f.ids, f.idsErr
}

type fakeSystemCache struct {
	system   sde.System
	systemOK bool
	err      error
	ids      []int64
	idsErr   error
	putErr   error
	putCalls []sde.System
}

func (f *fakeSystemCache) System(ctx context.Context, userAgent string, id int64) (sde.System, bool, error) {
	return f.system, f.systemOK, f.err
}
func (f *fakeSystemCache) PutSystem(s sde.System) error {
	f.putCalls = append(f.putCalls, s)
	return f.putErr
}
func (f *fakeSystemCache) SystemIDs(ctx context.Context, userAgent string) ([]int64, error) {
	return f.ids, f.idsErr
}

func TestListUniverseRegions_CacheHit_ReturnsCachedIDs(t *testing.T) {
	cache := &fakeRegionCache{ids: []int64{10000001, 10000002}}

	ids, err := listUniverseRegions(context.Background(), cache, nil, "test-agent")
	if err != nil {
		t.Fatalf("listUniverseRegions returned error: %v", err)
	}
	if len(ids) != 2 || ids[0] != 10000001 {
		t.Errorf("ids = %v, want [10000001 10000002]", ids)
	}
}

func TestGetUniverseRegion_CacheHit_MapsFields(t *testing.T) {
	cache := &fakeRegionCache{
		region: sde.Region{
			ID: 10000001, Name: "Derelik",
			Description: new("A dangerous frontier region."), ConstellationIDs: []int64{20000001},
		},
		regionOK: true,
	}

	got, err := getUniverseRegion(context.Background(), cache, nil, "test-agent", 10000001)
	if err != nil {
		t.Fatalf("getUniverseRegion returned error: %v", err)
	}
	if got.RegionID != 10000001 || got.Name != "Derelik" || got.Description == nil || *got.Description != "A dangerous frontier region." {
		t.Errorf("got = %+v, want RegionID=10000001 Name=Derelik Description=\"A dangerous frontier region.\"", got)
	}
	if len(got.ConstellationIDs) != 1 || got.ConstellationIDs[0] != 20000001 {
		t.Errorf("ConstellationIDs = %v, want [20000001]", got.ConstellationIDs)
	}
	if len(cache.putCalls) != 0 {
		t.Errorf("PutRegion called %d times on a cache hit, want 0", len(cache.putCalls))
	}
}

func TestGetUniverseRegion_CacheHit_NoDescription_ReturnsNilDescription(t *testing.T) {
	cache := &fakeRegionCache{
		region:   sde.Region{ID: 10000002, Name: "No Description"},
		regionOK: true,
	}

	got, err := getUniverseRegion(context.Background(), cache, nil, "test-agent", 10000002)
	if err != nil {
		t.Fatalf("getUniverseRegion returned error: %v", err)
	}
	if got.Description != nil {
		t.Errorf("Description = %v, want nil", got.Description)
	}
}

func TestGetUniverseConstellation_CacheHit_MapsFields(t *testing.T) {
	cache := &fakeConstellationCache{
		constellation: sde.Constellation{
			ID: 20000001, RegionID: 10000001, Name: "San Matar",
			Position: sde.Position{X: 1, Y: 2, Z: 3}, SystemIDs: []int64{30000001},
		},
		constellationOK: true,
	}

	got, err := getUniverseConstellation(context.Background(), cache, nil, "test-agent", 20000001)
	if err != nil {
		t.Fatalf("getUniverseConstellation returned error: %v", err)
	}
	if got.ConstellationID != 20000001 || got.RegionID != 10000001 || got.Name != "San Matar" {
		t.Errorf("got = %+v, want ConstellationID=20000001 RegionID=10000001 Name=San Matar", got)
	}
	if got.Position != (Position{X: 1, Y: 2, Z: 3}) {
		t.Errorf("Position = %+v, want {1 2 3}", got.Position)
	}
	if len(got.SystemIDs) != 1 || got.SystemIDs[0] != 30000001 {
		t.Errorf("SystemIDs = %v, want [30000001]", got.SystemIDs)
	}
}

func TestGetUniverseSystem_CacheHit_MapsFieldsIncludingPlanets(t *testing.T) {
	secClass := "B"
	starID := int64(40000001)
	cache := &fakeSystemCache{
		system: sde.System{
			ID: 30000001, ConstellationID: 20000001, Name: "Tanoo",
			Position: sde.Position{X: 1, Y: 2, Z: 3}, SecurityStatus: 0.85, SecurityClass: &secClass,
			StarID: &starID, StargateIDs: []int64{50000056}, StationIDs: []int64{60000001},
			Planets: []sde.SystemPlanet{{PlanetID: 40000002, MoonIDs: []int64{40000004}, AsteroidBeltIDs: []int64{40000003}}},
		},
		systemOK: true,
	}

	got, err := getUniverseSystem(context.Background(), cache, nil, "test-agent", 30000001)
	if err != nil {
		t.Fatalf("getUniverseSystem returned error: %v", err)
	}
	if got.SystemID != 30000001 || got.ConstellationID != 20000001 || got.Name != "Tanoo" || got.SecurityStatus != 0.85 {
		t.Errorf("got = %+v, want SystemID=30000001 ConstellationID=20000001 Name=Tanoo SecurityStatus=0.85", got)
	}
	if len(got.StargateIDs) != 1 || got.StargateIDs[0] != 50000056 {
		t.Errorf("StargateIDs = %v, want [50000056]", got.StargateIDs)
	}
	if len(got.StationIDs) != 1 || got.StationIDs[0] != 60000001 {
		t.Errorf("StationIDs = %v, want [60000001]", got.StationIDs)
	}
	if len(got.Planets) != 1 || got.Planets[0].PlanetID != 40000002 || len(got.Planets[0].MoonIDs) != 1 || len(got.Planets[0].AsteroidBeltIDs) != 1 {
		t.Errorf("Planets = %+v, want one entry PlanetID=40000002 with 1 moon and 1 belt (from a cache hit, not only a cache miss)", got.Planets)
	}
	if got.SecurityDisplay != "0.9" || got.SecurityColor != "#399AEB" {
		t.Errorf("security = %q %q, want the displayed 0.9 and its in-game color", got.SecurityDisplay, got.SecurityColor)
	}
	if len(cache.putCalls) != 0 {
		t.Errorf("PutSystem called %d times on a cache hit, want 0", len(cache.putCalls))
	}
}

// --- get_universe_asteroid_belt ---

type fakeAsteroidBeltCache struct {
	belt    sde.AsteroidBelt
	ok      bool
	err     error
	putErr  error
	putCall *sde.AsteroidBelt
}

func (f *fakeAsteroidBeltCache) AsteroidBelt(ctx context.Context, userAgent string, id int64) (sde.AsteroidBelt, bool, error) {
	return f.belt, f.ok, f.err
}
func (f *fakeAsteroidBeltCache) PutAsteroidBelt(b sde.AsteroidBelt) error {
	f.putCall = &b
	return f.putErr
}

func TestGetUniverseAsteroidBelt_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakeAsteroidBeltCache{belt: sde.AsteroidBelt{ID: 40000003, Name: "Tanoo I - Asteroid Belt 1", SystemID: 30000001}, ok: true}
	out, err := getUniverseAsteroidBelt(context.Background(), cache, nil, "test-agent", 40000003)
	if err != nil {
		t.Fatalf("getUniverseAsteroidBelt returned error: %v", err)
	}
	if out.Name != "Tanoo I - Asteroid Belt 1" || out.SystemID != 30000001 {
		t.Errorf("got %+v, want Name=\"Tanoo I - Asteroid Belt 1\" SystemID=30000001", out)
	}
}

func TestGetUniverseAsteroidBelt_CacheReadError_ReturnsError(t *testing.T) {
	cache := &fakeAsteroidBeltCache{err: errors.New("boom")}
	_, err := getUniverseAsteroidBelt(context.Background(), cache, nil, "test-agent", 40000003)
	if err == nil {
		t.Fatal("getUniverseAsteroidBelt returned nil error, want the cache read error surfaced")
	}
}

// --- get_universe_moon ---

type fakeMoonCache struct {
	moon    sde.Moon
	ok      bool
	err     error
	putErr  error
	putCall *sde.Moon
}

func (f *fakeMoonCache) Moon(ctx context.Context, userAgent string, id int64) (sde.Moon, bool, error) {
	return f.moon, f.ok, f.err
}
func (f *fakeMoonCache) PutMoon(m sde.Moon) error {
	f.putCall = &m
	return f.putErr
}

func TestGetUniverseMoon_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakeMoonCache{moon: sde.Moon{ID: 40000004, Name: "Tanoo I - Moon 1", SystemID: 30000001}, ok: true}
	out, err := getUniverseMoon(context.Background(), cache, nil, "test-agent", 40000004)
	if err != nil {
		t.Fatalf("getUniverseMoon returned error: %v", err)
	}
	if out.MoonID != 40000004 || out.Name != "Tanoo I - Moon 1" {
		t.Errorf("got %+v, want MoonID=40000004 Name=\"Tanoo I - Moon 1\"", out)
	}
}

// --- get_universe_planet ---

type fakePlanetCache struct {
	planet  sde.Planet
	ok      bool
	err     error
	putErr  error
	putCall *sde.Planet
}

func (f *fakePlanetCache) Planet(ctx context.Context, userAgent string, id int64) (sde.Planet, bool, error) {
	return f.planet, f.ok, f.err
}
func (f *fakePlanetCache) PutPlanet(p sde.Planet) error {
	f.putCall = &p
	return f.putErr
}

func TestGetUniversePlanet_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakePlanetCache{planet: sde.Planet{ID: 40000002, Name: "Tanoo I", TypeID: 11, SystemID: 30000001}, ok: true}
	out, err := getUniversePlanet(context.Background(), cache, nil, "test-agent", 40000002)
	if err != nil {
		t.Fatalf("getUniversePlanet returned error: %v", err)
	}
	if out.Name != "Tanoo I" || out.TypeID != 11 {
		t.Errorf("got %+v, want Name=\"Tanoo I\" TypeID=11", out)
	}
}

// --- get_universe_stargate ---

type fakeStargateCache struct {
	stargate sde.Stargate
	ok       bool
	err      error
	putErr   error
	putCall  *sde.Stargate
}

func (f *fakeStargateCache) Stargate(ctx context.Context, userAgent string, id int64) (sde.Stargate, bool, error) {
	return f.stargate, f.ok, f.err
}
func (f *fakeStargateCache) PutStargate(g sde.Stargate) error {
	f.putCall = &g
	return f.putErr
}

func TestGetUniverseStargate_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakeStargateCache{stargate: sde.Stargate{ID: 50000001, Name: "Stargate (G-EURJ)", DestinationStargateID: 50000482}, ok: true}
	out, err := getUniverseStargate(context.Background(), cache, nil, "test-agent", 50000001)
	if err != nil {
		t.Fatalf("getUniverseStargate returned error: %v", err)
	}
	if out.Name != "Stargate (G-EURJ)" || out.DestinationStargateID != 50000482 {
		t.Errorf("got %+v, want Name=\"Stargate (G-EURJ)\" DestinationStargateID=50000482", out)
	}
}

// --- get_universe_star ---

type fakeStarCache struct {
	star    sde.Star
	ok      bool
	err     error
	putErr  error
	putCall *sde.Star
}

func (f *fakeStarCache) Star(ctx context.Context, userAgent string, id int64) (sde.Star, bool, error) {
	return f.star, f.ok, f.err
}
func (f *fakeStarCache) PutStar(s sde.Star) error {
	f.putCall = &s
	return f.putErr
}

func TestGetUniverseStar_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakeStarCache{star: sde.Star{ID: 40000001, Name: "Tanoo - Star", SpectralClass: "K2 V"}, ok: true}
	out, err := getUniverseStar(context.Background(), cache, nil, "test-agent", 40000001)
	if err != nil {
		t.Fatalf("getUniverseStar returned error: %v", err)
	}
	if out.Name != "Tanoo - Star" || out.SpectralClass != "K2 V" {
		t.Errorf("got %+v, want Name=\"Tanoo - Star\" SpectralClass=\"K2 V\"", out)
	}
}

// --- get_universe_station ---

type fakeStationCache struct {
	station sde.Station
	ok      bool
	err     error
	putErr  error
	putCall *sde.Station
}

func (f *fakeStationCache) Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error) {
	return f.station, f.ok, f.err
}
func (f *fakeStationCache) PutStation(s sde.Station) error {
	f.putCall = &s
	return f.putErr
}

func TestGetUniverseStation_CacheHit_ReturnsRecordWithoutESICall(t *testing.T) {
	cache := &fakeStationCache{station: sde.Station{ID: 60000001, Name: "Test Station", SystemID: 30000001}, ok: true}
	out, err := getUniverseStation(context.Background(), cache, nil, "test-agent", 60000001)
	if err != nil {
		t.Fatalf("getUniverseStation returned error: %v", err)
	}
	if out.Name != "Test Station" || out.SystemID != 30000001 {
		t.Errorf("got %+v, want Name=\"Test Station\" SystemID=30000001", out)
	}
}

// --- get_universe_structure (private -- the only private tool in this batch) ---

func TestGetUniverseStructureHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := fakeUniverseStructureESI{universeStructureDetail: func(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		return &esiapi.UniverseStructuresStructureIdGet{Name: "Test Citadel", OwnerId: 98000001, SolarSystemId: 30000142, Position: &esiapi.UniverseStructuresStructureIdGetPosition{X: 1, Y: 2, Z: 3}}, nil
	}}

	handler := getUniverseStructureHandler(openNarrow[universeStructureESI](fake), store)
	_, out, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Name != "Test Citadel" || out.OwnerID != 98000001 || out.SolarSystemID != 30000142 {
		t.Errorf("out = %+v, want Name=Test Citadel OwnerID=98000001 SolarSystemID=30000142", out)
	}
	if out.Position == nil || out.Position.X != 1 {
		t.Errorf("Position = %v, want X=1", out.Position)
	}
}

func TestGetUniverseStructureHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	handler := getUniverseStructureHandler(noNarrow[universeStructureESI](t), store)
	_, _, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 999, StructureID: 1000000000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestGetUniverseStructureHandler_PropagatesError(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	wantErr := errors.New("upstream failure")
	fake := fakeUniverseStructureESI{universeStructureDetail: func(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		return &esiapi.UniverseStructuresStructureIdGet{}, wantErr
	}}

	handler := getUniverseStructureHandler(openNarrow[universeStructureESI](fake), store)
	_, _, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// Each handler reports a client that can't be opened, wrapping the cause.
func TestUniverseStructureHandlers_PropagateOpenError(t *testing.T) {
	store := characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
	wantErr := errors.New("no refresh token")
	for name, call := range map[string]func() error{
		"get_universe_structure": func() error {
			_, _, err := getUniverseStructureHandler(failNarrow[universeStructureESI](wantErr), store)(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
			return err
		},
	} {
		if err := call(); !errors.Is(err, wantErr) {
			t.Errorf("%s: err = %v, want wrapping %v", name, err, wantErr)
		}
	}
}

// fakeUniverseReadESI fakes every public universe ESI interface the SDE
// read-through tools fall back to; a nil func field fails as an unfaked call.
type fakeUniverseReadESI struct {
	regions             func(ctx context.Context) ([]int64, error)
	regionDetail        func(ctx context.Context, regionID int64) (*esiapi.UniverseRegionsRegionIdGet, error)
	constellations      func(ctx context.Context) ([]int64, error)
	constellationDetail func(ctx context.Context, constellationID int64) (*esiapi.UniverseConstellationsConstellationIdGet, error)
	systems             func(ctx context.Context) ([]int64, error)
	systemDetail        func(ctx context.Context, systemID int64) (*esiapi.UniverseSystemsSystemIdGet, error)
	asteroidBeltDetail  func(ctx context.Context, asteroidBeltID int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error)
	moonDetail          func(ctx context.Context, moonID int64) (*esiapi.UniverseMoonsMoonIdGet, error)
	planetDetail        func(ctx context.Context, planetID int64) (*esiapi.UniversePlanetsPlanetIdGet, error)
	stargateDetail      func(ctx context.Context, stargateID int64) (*esiapi.UniverseStargatesStargateIdGet, error)
	starDetail          func(ctx context.Context, starID int64) (*esiapi.UniverseStarsStarIdGet, error)
	stationDetail       func(ctx context.Context, stationID int64) (*esiapi.UniverseStationsStationIdGet, error)
	structures          func(ctx context.Context, filter string) ([]int64, error)
}

func (f fakeUniverseReadESI) UniverseRegions(ctx context.Context) ([]int64, error) {
	if f.regions == nil {
		return nil, errNotFaked
	}
	return f.regions(ctx)
}

func (f fakeUniverseReadESI) UniverseRegionDetail(ctx context.Context, regionID int64) (*esiapi.UniverseRegionsRegionIdGet, error) {
	if f.regionDetail == nil {
		return nil, errNotFaked
	}
	return f.regionDetail(ctx, regionID)
}

func (f fakeUniverseReadESI) UniverseConstellations(ctx context.Context) ([]int64, error) {
	if f.constellations == nil {
		return nil, errNotFaked
	}
	return f.constellations(ctx)
}

func (f fakeUniverseReadESI) UniverseConstellationDetail(ctx context.Context, constellationID int64) (*esiapi.UniverseConstellationsConstellationIdGet, error) {
	if f.constellationDetail == nil {
		return nil, errNotFaked
	}
	return f.constellationDetail(ctx, constellationID)
}

func (f fakeUniverseReadESI) UniverseSystems(ctx context.Context) ([]int64, error) {
	if f.systems == nil {
		return nil, errNotFaked
	}
	return f.systems(ctx)
}

func (f fakeUniverseReadESI) UniverseSystemDetail(ctx context.Context, systemID int64) (*esiapi.UniverseSystemsSystemIdGet, error) {
	if f.systemDetail == nil {
		return nil, errNotFaked
	}
	return f.systemDetail(ctx, systemID)
}

func (f fakeUniverseReadESI) UniverseAsteroidBeltDetail(ctx context.Context, asteroidBeltID int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error) {
	if f.asteroidBeltDetail == nil {
		return nil, errNotFaked
	}
	return f.asteroidBeltDetail(ctx, asteroidBeltID)
}

func (f fakeUniverseReadESI) UniverseMoonDetail(ctx context.Context, moonID int64) (*esiapi.UniverseMoonsMoonIdGet, error) {
	if f.moonDetail == nil {
		return nil, errNotFaked
	}
	return f.moonDetail(ctx, moonID)
}

func (f fakeUniverseReadESI) UniversePlanetDetail(ctx context.Context, planetID int64) (*esiapi.UniversePlanetsPlanetIdGet, error) {
	if f.planetDetail == nil {
		return nil, errNotFaked
	}
	return f.planetDetail(ctx, planetID)
}

func (f fakeUniverseReadESI) UniverseStargateDetail(ctx context.Context, stargateID int64) (*esiapi.UniverseStargatesStargateIdGet, error) {
	if f.stargateDetail == nil {
		return nil, errNotFaked
	}
	return f.stargateDetail(ctx, stargateID)
}

func (f fakeUniverseReadESI) UniverseStarDetail(ctx context.Context, starID int64) (*esiapi.UniverseStarsStarIdGet, error) {
	if f.starDetail == nil {
		return nil, errNotFaked
	}
	return f.starDetail(ctx, starID)
}

func (f fakeUniverseReadESI) UniverseStationDetail(ctx context.Context, stationID int64) (*esiapi.UniverseStationsStationIdGet, error) {
	if f.stationDetail == nil {
		return nil, errNotFaked
	}
	return f.stationDetail(ctx, stationID)
}

func (f fakeUniverseReadESI) UniverseStructures(ctx context.Context, filter string) ([]int64, error) {
	if f.structures == nil {
		return nil, errNotFaked
	}
	return f.structures(ctx, filter)
}

// pos3 is the position every ESI fixture below carries.
var pos3 = esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: 1, Y: 2, Z: 3}

// --- Handlers: each tool reads through its SDE cache (a hit never calls ESI,
// so the ESI fake is left empty) and reports a cache failure wrapped. ---

func TestListUniverseRegionsHandler_MapsFields(t *testing.T) {
	handler := listUniverseRegionsHandler("v1", publicNarrow[universeRegionsESI](fakeUniverseReadESI{}), &fakeRegionCache{ids: []int64{10000002, 10000043}})
	_, out, err := handler(context.Background(), nil, ListUniverseRegionsInput{})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.IDs) != 2 || out.IDs[0] != 10000002 {
		t.Errorf("out = %+v, want IDs=[10000002 10000043]", out)
	}
}

func TestListUniverseRegionsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := listUniverseRegionsHandler("v1", publicNarrow[universeRegionsESI](fakeUniverseReadESI{}), &fakeRegionCache{idsErr: wantErr})
	_, _, err := handler(context.Background(), nil, ListUniverseRegionsInput{})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseRegionHandler_MapsFields(t *testing.T) {
	desc := "desc"
	cache := &fakeRegionCache{region: sde.Region{ID: 10000002, Name: "The Forge", Description: &desc, ConstellationIDs: []int64{20000020}}, regionOK: true}

	handler := getUniverseRegionHandler("v1", publicNarrow[universeRegionsESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseRegionInput{RegionID: 10000002})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.RegionID != 10000002 || out.Name != "The Forge" || len(out.ConstellationIDs) != 1 {
		t.Errorf("out = %+v, want RegionID=10000002 Name=The Forge ConstellationIDs=[20000020]", out)
	}
}

func TestGetUniverseRegionHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseRegionHandler("v1", publicNarrow[universeRegionsESI](fakeUniverseReadESI{}), &fakeRegionCache{regionErr: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseRegionInput{RegionID: 10000002})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestListUniverseConstellationsHandler_MapsFields(t *testing.T) {
	handler := listUniverseConstellationsHandler("v1", publicNarrow[universeConstellationsESI](fakeUniverseReadESI{}), &fakeConstellationCache{ids: []int64{20000020}})
	_, out, err := handler(context.Background(), nil, ListUniverseConstellationsInput{})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.IDs) != 1 || out.IDs[0] != 20000020 {
		t.Errorf("out = %+v, want IDs=[20000020]", out)
	}
}

func TestListUniverseConstellationsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := listUniverseConstellationsHandler("v1", publicNarrow[universeConstellationsESI](fakeUniverseReadESI{}), &fakeConstellationCache{idsErr: wantErr})
	_, _, err := handler(context.Background(), nil, ListUniverseConstellationsInput{})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseConstellationHandler_MapsFields(t *testing.T) {
	cache := &fakeConstellationCache{constellation: sde.Constellation{
		ID: 20000020, RegionID: 10000002, Name: "Kimotoro",
		Position: sde.Position{X: 1, Y: 2, Z: 3}, SystemIDs: []int64{30000142, 30000144},
	}, constellationOK: true}

	handler := getUniverseConstellationHandler("v1", publicNarrow[universeConstellationsESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseConstellationInput{ConstellationID: 20000020})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.ConstellationID != 20000020 || out.RegionID != 10000002 || out.Name != "Kimotoro" || len(out.SystemIDs) != 2 {
		t.Errorf("out = %+v, want ConstellationID=20000020 RegionID=10000002 Name=Kimotoro SystemIDs=[30000142 30000144]", out)
	}
	if out.Position.X != 1 || out.Position.Y != 2 || out.Position.Z != 3 {
		t.Errorf("Position = %+v, want X=1 Y=2 Z=3", out.Position)
	}
}

func TestGetUniverseConstellationHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseConstellationHandler("v1", publicNarrow[universeConstellationsESI](fakeUniverseReadESI{}), &fakeConstellationCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseConstellationInput{ConstellationID: 20000020})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestListUniverseSystemsHandler_MapsFields(t *testing.T) {
	handler := listUniverseSystemsHandler("v1", publicNarrow[universeSystemsESI](fakeUniverseReadESI{}), &fakeSystemCache{ids: []int64{30000142}})
	_, out, err := handler(context.Background(), nil, ListUniverseSystemsInput{})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.IDs) != 1 || out.IDs[0] != 30000142 {
		t.Errorf("out = %+v, want IDs=[30000142]", out)
	}
}

func TestListUniverseSystemsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := listUniverseSystemsHandler("v1", publicNarrow[universeSystemsESI](fakeUniverseReadESI{}), &fakeSystemCache{idsErr: wantErr})
	_, _, err := handler(context.Background(), nil, ListUniverseSystemsInput{})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseSystemHandler_MapsFields(t *testing.T) {
	starID := int64(40000001)
	secClass := "B"
	cache := &fakeSystemCache{system: sde.System{
		ID: 30000142, ConstellationID: 20000020, Name: "Jita",
		Position: sde.Position{X: 1, Y: 2, Z: 3}, SecurityStatus: 0.9459, SecurityClass: &secClass,
		StarID: &starID, StargateIDs: []int64{50000342}, StationIDs: []int64{60003760},
		Planets: []sde.SystemPlanet{{PlanetID: 40000004, AsteroidBeltIDs: []int64{40000002}, MoonIDs: []int64{40000003}}},
	}, systemOK: true}

	handler := getUniverseSystemHandler("v1", publicNarrow[universeSystemsESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseSystemInput{SystemID: 30000142})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.SystemID != 30000142 || out.Name != "Jita" || out.ConstellationID != 20000020 {
		t.Errorf("out = %+v, want SystemID=30000142 Name=Jita ConstellationID=20000020", out)
	}
	if out.SecurityStatus != 0.9459 || out.SecurityClass == nil || *out.SecurityClass != "B" {
		t.Errorf("SecurityStatus/Class = %v/%v, want 0.9459/B", out.SecurityStatus, out.SecurityClass)
	}
	if len(out.Planets) != 1 || out.Planets[0].PlanetID != 40000004 || len(out.Planets[0].AsteroidBeltIDs) != 1 || len(out.Planets[0].MoonIDs) != 1 {
		t.Errorf("Planets = %+v, want one entry PlanetID=40000004 with one asteroid belt and one moon", out.Planets)
	}
}

func TestGetUniverseSystemHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseSystemHandler("v1", publicNarrow[universeSystemsESI](fakeUniverseReadESI{}), &fakeSystemCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseSystemInput{SystemID: 30000142})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseAsteroidBeltHandler_MapsFields(t *testing.T) {
	cache := &fakeAsteroidBeltCache{belt: sde.AsteroidBelt{ID: 40000002, Name: "Jita IV - Asteroid Belt 1", Position: sde.Position{X: 1, Y: 2, Z: 3}, SystemID: 30000142}, ok: true}

	handler := getUniverseAsteroidBeltHandler("v1", publicNarrow[universeAsteroidBeltESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseAsteroidBeltInput{AsteroidBeltID: 40000002})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Name != "Jita IV - Asteroid Belt 1" || out.SystemID != 30000142 {
		t.Errorf("out = %+v, want Name=Jita IV - Asteroid Belt 1 SystemID=30000142", out)
	}
}

func TestGetUniverseAsteroidBeltHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseAsteroidBeltHandler("v1", publicNarrow[universeAsteroidBeltESI](fakeUniverseReadESI{}), &fakeAsteroidBeltCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseAsteroidBeltInput{AsteroidBeltID: 40000002})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseMoonHandler_MapsFields(t *testing.T) {
	cache := &fakeMoonCache{moon: sde.Moon{ID: 40000003, SystemID: 30000142, Name: "Jita IV - Moon 1", Position: sde.Position{X: 1, Y: 2, Z: 3}}, ok: true}

	handler := getUniverseMoonHandler("v1", publicNarrow[universeMoonESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseMoonInput{MoonID: 40000003})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.MoonID != 40000003 || out.SystemID != 30000142 || out.Name != "Jita IV - Moon 1" {
		t.Errorf("out = %+v, want MoonID=40000003 SystemID=30000142 Name=Jita IV - Moon 1", out)
	}
}

func TestGetUniverseMoonHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseMoonHandler("v1", publicNarrow[universeMoonESI](fakeUniverseReadESI{}), &fakeMoonCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseMoonInput{MoonID: 40000003})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniversePlanetHandler_MapsFields(t *testing.T) {
	cache := &fakePlanetCache{planet: sde.Planet{ID: 40000004, SystemID: 30000142, TypeID: 2016, Name: "Jita IV", Position: sde.Position{X: 1, Y: 2, Z: 3}}, ok: true}

	handler := getUniversePlanetHandler("v1", publicNarrow[universePlanetESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniversePlanetInput{PlanetID: 40000004})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.PlanetID != 40000004 || out.SystemID != 30000142 || out.TypeID != 2016 || out.Name != "Jita IV" {
		t.Errorf("out = %+v, want PlanetID=40000004 SystemID=30000142 TypeID=2016 Name=Jita IV", out)
	}
}

func TestGetUniversePlanetHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniversePlanetHandler("v1", publicNarrow[universePlanetESI](fakeUniverseReadESI{}), &fakePlanetCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniversePlanetInput{PlanetID: 40000004})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseStargateHandler_MapsFields(t *testing.T) {
	cache := &fakeStargateCache{stargate: sde.Stargate{
		ID: 50000342, SystemID: 30000142, TypeID: 16, Name: "Stargate (Perimeter)",
		Position: sde.Position{X: 1, Y: 2, Z: 3}, DestinationStargateID: 50000343, DestinationSystemID: 30000144,
	}, ok: true}

	handler := getUniverseStargateHandler("v1", publicNarrow[universeStargateESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseStargateInput{StargateID: 50000342})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.StargateID != 50000342 || out.SystemID != 30000142 || out.TypeID != 16 {
		t.Errorf("out = %+v, want StargateID=50000342 SystemID=30000142 TypeID=16", out)
	}
	if out.DestinationStargateID != 50000343 || out.DestinationSystemID != 30000144 {
		t.Errorf("Destination = %d/%d, want 50000343/30000144", out.DestinationStargateID, out.DestinationSystemID)
	}
}

func TestGetUniverseStargateHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseStargateHandler("v1", publicNarrow[universeStargateESI](fakeUniverseReadESI{}), &fakeStargateCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseStargateInput{StargateID: 50000342})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseStarHandler_MapsFields(t *testing.T) {
	cache := &fakeStarCache{star: sde.Star{
		ID: 40000001, Age: 15000000000, Luminosity: 0.02, Name: "Jita - Star", Radius: 100000,
		SolarSystemID: 30000142, SpectralClass: "K2 V", Temperature: 4465, TypeID: 3796,
	}, ok: true}

	handler := getUniverseStarHandler("v1", publicNarrow[universeStarESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseStarInput{StarID: 40000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.StarID != 40000001 || out.SolarSystemID != 30000142 || out.Name != "Jita - Star" || out.SpectralClass != "K2 V" {
		t.Errorf("out = %+v, want StarID=40000001 SolarSystemID=30000142 Name=Jita - Star SpectralClass=K2 V", out)
	}
}

func TestGetUniverseStarHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseStarHandler("v1", publicNarrow[universeStarESI](fakeUniverseReadESI{}), &fakeStarCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseStarInput{StarID: 40000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestGetUniverseStationHandler_MapsFields(t *testing.T) {
	owner := int64(1000035)
	services := []string{"market", "repair-facilities"}
	cache := &fakeStationCache{station: sde.Station{
		ID: 60003760, SystemID: 30000142, TypeID: 1529,
		Name: "Jita IV - Moon 4 - Caldari Navy Assembly Plant", Position: sde.Position{X: 1, Y: 2, Z: 3},
		MaxDockableShipVolume: 50000000, OfficeRentalCost: 10000, Owner: &owner,
		ReprocessingEfficiency: 0.5, ReprocessingStationsTake: 0.05, Services: &services,
	}, ok: true}

	handler := getUniverseStationHandler("v1", publicNarrow[universeStationESI](fakeUniverseReadESI{}), cache)
	_, out, err := handler(context.Background(), nil, GetUniverseStationInput{StationID: 60003760})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.StationID != 60003760 || out.SystemID != 30000142 || out.TypeID != 1529 {
		t.Errorf("out = %+v, want StationID=60003760 SystemID=30000142 TypeID=1529", out)
	}
	if out.Owner == nil || *out.Owner != 1000035 {
		t.Errorf("Owner = %v, want 1000035", out.Owner)
	}
	if out.Services == nil || len(*out.Services) != 2 {
		t.Errorf("Services = %v, want 2 entries", out.Services)
	}
}

func TestGetUniverseStationHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	handler := getUniverseStationHandler("v1", publicNarrow[universeStationESI](fakeUniverseReadESI{}), &fakeStationCache{err: wantErr})
	_, _, err := handler(context.Background(), nil, GetUniverseStationInput{StationID: 60003760})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- list_universe_structures ---

func TestListUniverseStructuresHandler_MapsFields(t *testing.T) {
	var gotFilter string
	fake := fakeUniverseReadESI{structures: func(_ context.Context, filter string) ([]int64, error) {
		gotFilter = filter
		return []int64{1000000000001}, nil
	}}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, out, err := handler(context.Background(), nil, ListUniverseStructuresInput{Filter: "market"})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if gotFilter != "market" {
		t.Errorf("captured filter = %q, want market", gotFilter)
	}
	if len(out.IDs) != 1 || out.IDs[0] != 1000000000001 {
		t.Errorf("out = %+v, want IDs=[1000000000001]", out)
	}
}

func TestListUniverseStructuresHandler_RejectsInvalidFilter(t *testing.T) {
	fake := fakeUniverseReadESI{structures: func(context.Context, string) ([]int64, error) {
		t.Fatal("list structures should not be called with an invalid filter")
		return nil, nil
	}}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, _, err := handler(context.Background(), nil, ListUniverseStructuresInput{Filter: "bogus"})
	if err == nil {
		t.Fatal("expected error for invalid filter")
	}
}

func TestListUniverseStructuresHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeUniverseReadESI{structures: func(context.Context, string) ([]int64, error) { return nil, wantErr }}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, _, err := handler(context.Background(), nil, ListUniverseStructuresInput{})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- Cache-miss/ESI-fallback/write-back coverage for the sde/-backed
// Universe tools ---
//
// Every cache-hit test above only exercises a pre-populated fake. These tests
// call the functions with a cache miss (ok=false / empty IDs) and a fake ESI,
// proving: (1) the ESI response maps onto the sde.* struct correctly, (2) Put*
// is called with that value, and (3) a Put* failure is logged-and-swallowed
// rather than failing the tool call.

func TestGetUniverseRegion_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	desc := "desc"
	fake := fakeUniverseReadESI{regionDetail: func(_ context.Context, id int64) (*esiapi.UniverseRegionsRegionIdGet, error) {
		return &esiapi.UniverseRegionsRegionIdGet{Constellations: []int64{20000020, 20000021}, Description: &desc, Name: "The Forge", RegionId: 10000002}, nil
	}}
	cache := &fakeRegionCache{regionOK: false, putErr: errors.New("put failed")}

	got, err := getUniverseRegion(context.Background(), cache, fake, "test-agent", 10000002)
	if err != nil {
		t.Fatalf("getUniverseRegion returned error: %v", err)
	}
	if got.RegionID != 10000002 || got.Name != "The Forge" || len(got.ConstellationIDs) != 2 {
		t.Errorf("got = %+v, want RegionID=10000002 Name=The Forge ConstellationIDs len=2", got)
	}
	if got.Description == nil || *got.Description != "desc" {
		t.Errorf("Description = %v, want desc", got.Description)
	}
	if len(cache.putCalls) != 1 || cache.putCalls[0].ID != 10000002 {
		t.Errorf("PutRegion calls = %+v, want one call with ID=10000002", cache.putCalls)
	}
}

func TestListUniverseRegions_CacheMiss_FetchesFromESI(t *testing.T) {
	fake := fakeUniverseReadESI{regions: func(context.Context) ([]int64, error) { return []int64{10000002, 10000043}, nil }}
	cache := &fakeRegionCache{ids: nil}

	got, err := listUniverseRegions(context.Background(), cache, fake, "test-agent")
	if err != nil {
		t.Fatalf("listUniverseRegions returned error: %v", err)
	}
	if len(got) != 2 || got[0] != 10000002 {
		t.Errorf("got = %v, want [10000002 10000043]", got)
	}
}

func TestGetUniverseConstellation_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{constellationDetail: func(_ context.Context, id int64) (*esiapi.UniverseConstellationsConstellationIdGet, error) {
		return &esiapi.UniverseConstellationsConstellationIdGet{ConstellationId: 20000020, Name: "Kimotoro", Position: pos3, RegionId: 10000002, Systems: []int64{30000142, 30000144}}, nil
	}}
	cache := &fakeConstellationCache{constellationOK: false, putErr: errors.New("put failed")}

	got, err := getUniverseConstellation(context.Background(), cache, fake, "test-agent", 20000020)
	if err != nil {
		t.Fatalf("getUniverseConstellation returned error: %v", err)
	}
	if got.ConstellationID != 20000020 || got.Name != "Kimotoro" || got.RegionID != 10000002 || len(got.SystemIDs) != 2 {
		t.Errorf("got = %+v, want ConstellationID=20000020 Name=Kimotoro RegionID=10000002 SystemIDs len=2", got)
	}
	if got.Position != (Position{X: 1, Y: 2, Z: 3}) {
		t.Errorf("Position = %+v, want {1 2 3}", got.Position)
	}
	if len(cache.putCalls) != 1 || cache.putCalls[0].ID != 20000020 {
		t.Errorf("PutConstellation calls = %+v, want one call with ID=20000020", cache.putCalls)
	}
}

func TestListUniverseConstellations_CacheMiss_FetchesFromESI(t *testing.T) {
	fake := fakeUniverseReadESI{constellations: func(context.Context) ([]int64, error) { return []int64{20000020, 20000021}, nil }}
	cache := &fakeConstellationCache{ids: nil}

	got, err := listUniverseConstellations(context.Background(), cache, fake, "test-agent")
	if err != nil {
		t.Fatalf("listUniverseConstellations returned error: %v", err)
	}
	if len(got) != 2 || got[0] != 20000020 {
		t.Errorf("got = %v, want [20000020 20000021]", got)
	}
}

func TestGetUniverseSystem_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	secClass := "B"
	starID := int64(40000001)
	fake := fakeUniverseReadESI{systemDetail: func(_ context.Context, id int64) (*esiapi.UniverseSystemsSystemIdGet, error) {
		return &esiapi.UniverseSystemsSystemIdGet{
			ConstellationId: 20000020, Name: "Jita", Position: pos3, SecurityClass: &secClass, SecurityStatus: 0.9459,
			StarId: &starID, Stargates: []int64{50000342}, Stations: []int64{60003760}, SystemId: 30000142,
			Planets: []esiapi.UniverseSystemsSystemIdGetPlanetsInner{{AsteroidBelts: []int64{40000002}, Moons: []int64{40000003}, PlanetId: 40000004}},
		}, nil
	}}
	cache := &fakeSystemCache{systemOK: false, putErr: errors.New("put failed")}

	got, err := getUniverseSystem(context.Background(), cache, fake, "test-agent", 30000142)
	if err != nil {
		t.Fatalf("getUniverseSystem returned error: %v", err)
	}
	if got.SystemID != 30000142 || got.Name != "Jita" || got.ConstellationID != 20000020 {
		t.Errorf("got = %+v, want SystemID=30000142 Name=Jita ConstellationID=20000020", got)
	}
	if len(got.Planets) != 1 || got.Planets[0].PlanetID != 40000004 || len(got.Planets[0].AsteroidBeltIDs) != 1 || len(got.Planets[0].MoonIDs) != 1 {
		t.Errorf("Planets = %+v, want one entry PlanetID=40000004 with one belt and one moon (fresh off ESI on a cache miss)", got.Planets)
	}
	if len(cache.putCalls) != 1 || cache.putCalls[0].ID != 30000142 {
		t.Errorf("PutSystem calls = %+v, want one call with ID=30000142", cache.putCalls)
	}
}

func TestListUniverseSystems_CacheMiss_FetchesFromESI(t *testing.T) {
	fake := fakeUniverseReadESI{systems: func(context.Context) ([]int64, error) { return []int64{30000142, 30000144}, nil }}
	cache := &fakeSystemCache{ids: nil}

	got, err := listUniverseSystems(context.Background(), cache, fake, "test-agent")
	if err != nil {
		t.Fatalf("listUniverseSystems returned error: %v", err)
	}
	if len(got) != 2 || got[0] != 30000142 {
		t.Errorf("got = %v, want [30000142 30000144]", got)
	}
}

func TestGetUniverseAsteroidBelt_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{asteroidBeltDetail: func(_ context.Context, id int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error) {
		return &esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet{Name: "Jita IV - Asteroid Belt 1", Position: pos3, SystemId: 30000142}, nil
	}}
	cache := &fakeAsteroidBeltCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniverseAsteroidBelt(context.Background(), cache, fake, "test-agent", 40000002)
	if err != nil {
		t.Fatalf("getUniverseAsteroidBelt returned error: %v", err)
	}
	if got.Name != "Jita IV - Asteroid Belt 1" || got.SystemID != 30000142 {
		t.Errorf("got = %+v, want Name=Jita IV - Asteroid Belt 1 SystemID=30000142", got)
	}
	if cache.putCall == nil || cache.putCall.ID != 40000002 {
		t.Errorf("PutAsteroidBelt call = %v, want one call with ID=40000002", cache.putCall)
	}
}

func TestGetUniverseMoon_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{moonDetail: func(_ context.Context, id int64) (*esiapi.UniverseMoonsMoonIdGet, error) {
		return &esiapi.UniverseMoonsMoonIdGet{MoonId: 40000003, Name: "Jita IV - Moon 1", Position: pos3, SystemId: 30000142}, nil
	}}
	cache := &fakeMoonCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniverseMoon(context.Background(), cache, fake, "test-agent", 40000003)
	if err != nil {
		t.Fatalf("getUniverseMoon returned error: %v", err)
	}
	if got.MoonID != 40000003 || got.Name != "Jita IV - Moon 1" || got.SystemID != 30000142 {
		t.Errorf("got = %+v, want MoonID=40000003 Name=Jita IV - Moon 1 SystemID=30000142", got)
	}
	if cache.putCall == nil || cache.putCall.ID != 40000003 {
		t.Errorf("PutMoon call = %v, want one call with ID=40000003", cache.putCall)
	}
}

func TestGetUniversePlanet_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{planetDetail: func(_ context.Context, id int64) (*esiapi.UniversePlanetsPlanetIdGet, error) {
		return &esiapi.UniversePlanetsPlanetIdGet{Name: "Jita IV", PlanetId: 40000004, Position: pos3, SystemId: 30000142, TypeId: 2016}, nil
	}}
	cache := &fakePlanetCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniversePlanet(context.Background(), cache, fake, "test-agent", 40000004)
	if err != nil {
		t.Fatalf("getUniversePlanet returned error: %v", err)
	}
	if got.PlanetID != 40000004 || got.Name != "Jita IV" || got.SystemID != 30000142 || got.TypeID != 2016 {
		t.Errorf("got = %+v, want PlanetID=40000004 Name=Jita IV SystemID=30000142 TypeID=2016", got)
	}
	if cache.putCall == nil || cache.putCall.ID != 40000004 {
		t.Errorf("PutPlanet call = %v, want one call with ID=40000004", cache.putCall)
	}
}

func TestGetUniverseStargate_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{stargateDetail: func(_ context.Context, id int64) (*esiapi.UniverseStargatesStargateIdGet, error) {
		return &esiapi.UniverseStargatesStargateIdGet{
			Destination: esiapi.UniverseStargatesStargateIdGetDestination{StargateId: 50000343, SystemId: 30000144},
			Name:        "Stargate (Perimeter)", Position: pos3, StargateId: 50000342, SystemId: 30000142, TypeId: 16,
		}, nil
	}}
	cache := &fakeStargateCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniverseStargate(context.Background(), cache, fake, "test-agent", 50000342)
	if err != nil {
		t.Fatalf("getUniverseStargate returned error: %v", err)
	}
	if got.StargateID != 50000342 || got.SystemID != 30000142 || got.TypeID != 16 {
		t.Errorf("got = %+v, want StargateID=50000342 SystemID=30000142 TypeID=16", got)
	}
	if got.DestinationStargateID != 50000343 || got.DestinationSystemID != 30000144 {
		t.Errorf("Destination = %d/%d, want 50000343/30000144", got.DestinationStargateID, got.DestinationSystemID)
	}
	if cache.putCall == nil || cache.putCall.ID != 50000342 {
		t.Errorf("PutStargate call = %v, want one call with ID=50000342", cache.putCall)
	}
}

func TestGetUniverseStar_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	fake := fakeUniverseReadESI{starDetail: func(_ context.Context, id int64) (*esiapi.UniverseStarsStarIdGet, error) {
		return &esiapi.UniverseStarsStarIdGet{
			Age: 15000000000, Luminosity: 0.02, Name: "Jita - Star", Radius: 100000,
			SolarSystemId: 30000142, SpectralClass: "K2 V", Temperature: 4465, TypeId: 3796,
		}, nil
	}}
	cache := &fakeStarCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniverseStar(context.Background(), cache, fake, "test-agent", 40000001)
	if err != nil {
		t.Fatalf("getUniverseStar returned error: %v", err)
	}
	if got.SolarSystemID != 30000142 || got.Name != "Jita - Star" || got.SpectralClass != "K2 V" || got.TypeID != 3796 {
		t.Errorf("got = %+v, want SolarSystemID=30000142 Name=Jita - Star SpectralClass=K2 V TypeID=3796", got)
	}
	if cache.putCall == nil || cache.putCall.ID != 40000001 {
		t.Errorf("PutStar call = %v, want one call with ID=40000001", cache.putCall)
	}
}

func TestGetUniverseStation_CacheMiss_FetchesFromESIAndWritesBack(t *testing.T) {
	owner, raceID := int64(1000035), int64(1)
	fake := fakeUniverseReadESI{stationDetail: func(_ context.Context, id int64) (*esiapi.UniverseStationsStationIdGet, error) {
		return &esiapi.UniverseStationsStationIdGet{
			MaxDockableShipVolume: 50000000, Name: "Jita IV - Moon 4 - Caldari Navy Assembly Plant",
			OfficeRentalCost: 10000, Owner: &owner, Position: pos3, RaceId: &raceID,
			ReprocessingEfficiency: 0.5, ReprocessingStationsTake: 0.05,
			Services: []string{"market", "repair-facilities"}, StationId: 60003760, SystemId: 30000142, TypeId: 1529,
		}, nil
	}}
	cache := &fakeStationCache{ok: false, putErr: errors.New("put failed")}

	got, err := getUniverseStation(context.Background(), cache, fake, "test-agent", 60003760)
	if err != nil {
		t.Fatalf("getUniverseStation returned error: %v", err)
	}
	if got.StationID != 60003760 || got.SystemID != 30000142 || got.TypeID != 1529 {
		t.Errorf("got = %+v, want StationID=60003760 SystemID=30000142 TypeID=1529", got)
	}
	if got.Owner == nil || *got.Owner != 1000035 {
		t.Errorf("Owner = %v, want 1000035", got.Owner)
	}
	if got.Services == nil || len(*got.Services) != 2 {
		t.Errorf("Services = %v, want 2 entries", got.Services)
	}
	if cache.putCall == nil || cache.putCall.ID != 60003760 {
		t.Errorf("PutStation call = %v, want one call with ID=60003760", cache.putCall)
	}
}
