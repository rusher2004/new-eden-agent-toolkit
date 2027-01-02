package structure_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/structure"
)

type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// Update is never reached by the corporation operations; the saved-structure
// tests use a real config.Store.
func (r registry) Update(func(*config.Config) error) ([]config.Change, error) {
	return nil, errors.New("registry: Update is not faked")
}

// fakeNames resolves the IDs it has a name for and drops the rest, as the SDE
// namers do.
type fakeNames struct{ types, systems, planets, moons map[int64]string }

func pick(known map[int64]string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := known[id]; ok {
			out[id] = n
		}
	}
	return out
}

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.types, ids)
}
func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}
func (f fakeNames) PlanetNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.planets, ids)
}
func (f fakeNames) MoonNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.moons, ids)
}

// fakeESI fakes every ESI call the operations make, as a character and as the
// public client.
type fakeESI struct {
	structures  []esiapi.CorporationsCorporationIdStructuresGetInner
	starbases   []esiapi.CorporationsCorporationIdStarbasesGetInner
	starbase    *esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet
	skyhooks    []esiapi.CorporationsStructuresSkyhooksListingSkyhook
	skyhook     *esiapi.CorporationsStructuresSkyhooksDetail
	hubs        []esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub
	hub         *esiapi.CorporationsStructuresSovereigntyHubsDetail
	raidable    []esiapi.SkyhooksRaidableVulnerableskyhook
	totalPages  int32
	err         error
	openedFor   []int32
	publicOpens int
	gotPage     int32
	gotIDs      []int64 // corporation, then the starbase/skyhook/hub, then the system

	structureIDs   []int64
	detail         *esiapi.UniverseStructuresStructureIdGet
	gotFilter      string
	gotStructureID int64
}

func (f *fakeESI) CorporationStructures(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
	f.gotPage, f.gotIDs = page, []int64{corporationID}
	return f.structures, f.totalPages, f.err
}
func (f *fakeESI) CorporationStarbases(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
	f.gotPage, f.gotIDs = page, []int64{corporationID}
	return f.starbases, f.totalPages, f.err
}
func (f *fakeESI) CorporationStarbaseDetail(_ context.Context, corporationID, starbaseID, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
	f.gotIDs = []int64{corporationID, starbaseID, systemID}
	return f.starbase, f.err
}
func (f *fakeESI) CorporationSkyhooks(_ context.Context, corporationID int64) ([]esiapi.CorporationsStructuresSkyhooksListingSkyhook, error) {
	f.gotIDs = []int64{corporationID}
	return f.skyhooks, f.err
}
func (f *fakeESI) CorporationSkyhookDetail(_ context.Context, corporationID, skyhookID int64) (*esiapi.CorporationsStructuresSkyhooksDetail, error) {
	f.gotIDs = []int64{corporationID, skyhookID}
	return f.skyhook, f.err
}
func (f *fakeESI) CorporationSovereigntyHubs(_ context.Context, corporationID int64) ([]esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub, error) {
	f.gotIDs = []int64{corporationID}
	return f.hubs, f.err
}
func (f *fakeESI) CorporationSovereigntyHubDetail(_ context.Context, corporationID, hubID int64) (*esiapi.CorporationsStructuresSovereigntyHubsDetail, error) {
	f.gotIDs = []int64{corporationID, hubID}
	return f.hub, f.err
}
func (f *fakeESI) RaidableSkyhooks(context.Context) ([]esiapi.SkyhooksRaidableVulnerableskyhook, error) {
	return f.raidable, f.err
}
func (f *fakeESI) UniverseStructureDetail(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
	f.gotStructureID = structureID
	return f.detail, f.err
}
func (f *fakeESI) UniverseStructures(_ context.Context, filter string) ([]int64, error) {
	f.gotFilter = filter
	return f.structureIDs, f.err
}

// CharacterClones and UniverseNamesByID belong to the saved-structure
// operations, which the tests of those use the world fakes for.
func (f *fakeESI) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	return nil, errors.New("fakeESI: CharacterClones is not faked")
}
func (f *fakeESI) UniverseNamesByID(context.Context, []int64) ([]esiapi.UniverseNamesPostInner, error) {
	return nil, errors.New("fakeESI: UniverseNamesByID is not faked")
}

// noSDE is an SDE that knows nothing.
type noSDE struct{}

func (noSDE) Station(context.Context, string, int64) (sde.Station, bool, error) {
	return sde.Station{}, false, nil
}
func (noSDE) TypeBasics(context.Context, string, []int64) (map[int64]sde.TypeBasic, error) {
	return map[int64]sde.TypeBasic{}, nil
}
func (noSDE) RoutingSystems(context.Context, string) ([]sde.RoutingSystem, error) { return nil, nil }

// clockAt is the date the saved-structure tests run on.
var clockAt = time.Date(2026, 11, 20, 15, 4, 5, 0, time.UTC)

func fixedNow() time.Time { return clockAt }

// newService builds a Service whose only logged-in character is 7; the
// openers record what they were asked for.
func newService(fake *fakeESI, names fakeNames) *structure.Service {
	return structure.New(func(_ context.Context, id int32) (*fakeESI, error) {
		fake.openedFor = append(fake.openedFor, id)
		return fake, nil
	}, func() *fakeESI {
		fake.publicOpens++
		return fake
	}, registry{ids: []int32{7}}, names, names, noSDE{}, "test", fixedNow)
}

// run calls the named operation the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *structure.Service, tool, input string) (string, error) {
	t.Helper()
	return runWith(t, context.Background(), svc, tool, input)
}

// runWith is run with the context the adapter would pass.
func runWith(t *testing.T, ctx context.Context, svc *structure.Service, tool, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("%s: decoding %s: %v", tool, input, err)
		}
		out, err := op.Run(ctx, in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("%s: encoding output: %v", tool, err)
		}
		return string(raw), nil
	}
	t.Fatalf("service has no operation %q", tool)
	return "", nil
}

func at(day int) time.Time { return time.Date(2026, 7, day, 0, 0, 0, 0, time.UTC) }

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func TestOperations_NamesAndKinds(t *testing.T) {
	writes := map[string]bool{"list_structures": true, "save_structure": true, "delete_structure": true}
	var got []string
	for _, op := range newService(&fakeESI{}, fakeNames{}).Operations() {
		if want := operation.Read; writes[op.Name] {
			if op.Kind != operation.Write {
				t.Errorf("%s kind = %v, want Write", op.Name, op.Kind)
			}
		} else if op.Kind != want {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
		got = append(got, op.Name)
	}
	want := []string{
		"delete_structure", "get_corporation_skyhook", "get_corporation_sovereignty_hub", "get_corporation_starbase",
		"get_universe_structure", "list_corporation_skyhooks", "list_corporation_sovereignty_hubs", "list_corporation_starbases",
		"list_corporation_structures", "list_raidable_skyhooks", "list_structures", "list_universe_structures", "save_structure",
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// --- list_corporation_structures ---

func TestList_PinsFullOutputWithNames(t *testing.T) {
	fake := &fakeESI{totalPages: 2, structures: []esiapi.CorporationsCorporationIdStructuresGetInner{
		{
			CorporationId: 98000001, FuelExpires: new(at(1)), Name: new("My Keepstar"),
			NextReinforceApply: new(at(2)), NextReinforceHour: new(int64(18)), ProfileId: 101,
			ReinforceHour: new(int64(19)), Services: []esiapi.CorporationsCorporationIdStructuresGetInnerServicesInner{{Name: "Clone Bay", State: "online"}},
			State: "shield_vulnerable", StateTimerEnd: new(at(3)), StateTimerStart: new(at(4)),
			StructureId: 1000000000001, SystemId: 30000142, TypeId: 35832, UnanchorsAt: new(at(5)),
		},
		{CorporationId: 98000001, State: "unanchoring", StructureId: 2, SystemId: 30000143, TypeId: 99},
	}}
	svc := newService(fake, fakeNames{types: map[int64]string{35832: "Keepstar"}, systems: map[int64]string{30000142: "Jita"}})
	got, err := run(t, svc, "list_corporation_structures", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"page":1,"structures":[` +
		`{"corporationId":98000001,"fuelExpires":"2026-07-01T00:00:00Z","name":"My Keepstar","nextReinforceApply":"2026-07-02T00:00:00Z","nextReinforceHour":18,"profileId":101,"reinforceHour":19,"services":[{"name":"Clone Bay","state":"online"}],"state":"shield_vulnerable","stateTimerEnd":"2026-07-03T00:00:00Z","stateTimerStart":"2026-07-04T00:00:00Z","structureId":1000000000001,"systemId":30000142,"systemName":"Jita","typeId":35832,"typeName":"Keepstar","unanchorsAt":"2026-07-05T00:00:00Z"},` +
		`{"corporationId":98000001,"profileId":0,"state":"unanchoring","structureId":2,"systemId":30000143,"typeId":99}` +
		`],"totalPages":2}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.gotIDs, []int64{98000001}) || fake.gotPage != 0 {
		t.Errorf("opened for %v, asked for %v page %d; want [7], [98000001], page 0 (omitted)", fake.openedFor, fake.gotIDs, fake.gotPage)
	}
}

func TestList_PageIsPassedAndReported(t *testing.T) {
	fake := &fakeESI{totalPages: 5}
	got, err := run(t, newService(fake, fakeNames{}), "list_corporation_structures", `{"characterId":7,"corporationId":98000001,"page":3}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"page":3,"structures":[],"totalPages":5}`
	if got != want || fake.gotPage != 3 {
		t.Errorf("result = %s (ESI page %d), want %s (ESI page 3)", got, fake.gotPage, want)
	}
}

// --- list_corporation_starbases ---

func TestStarbases_PinsFullOutputWithNames(t *testing.T) {
	fake := &fakeESI{totalPages: 2, starbases: []esiapi.CorporationsCorporationIdStarbasesGetInner{
		{
			MoonId: new(int64(40000001)), OnlinedSince: new(at(1)), ReinforcedUntil: new(at(2)),
			StarbaseId: 900, State: new("online"), SystemId: 30000142, TypeId: 16213, UnanchorAt: new(at(3)),
		},
		{StarbaseId: 901, SystemId: 30000143, TypeId: 16214},
	}}
	svc := newService(fake, fakeNames{
		types: map[int64]string{16213: "Caldari Control Tower"}, systems: map[int64]string{30000142: "Jita"},
		moons: map[int64]string{40000001: "Jita IV - Moon 4"},
	})
	got, err := run(t, svc, "list_corporation_starbases", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"page":1,"starbases":[` +
		`{"moonId":40000001,"moonName":"Jita IV - Moon 4","onlinedSince":"2026-07-01T00:00:00Z","reinforcedUntil":"2026-07-02T00:00:00Z","starbaseId":900,"state":"online","systemId":30000142,"systemName":"Jita","typeId":16213,"typeName":"Caldari Control Tower","unanchorAt":"2026-07-03T00:00:00Z"},` +
		`{"starbaseId":901,"systemId":30000143,"typeId":16214}` +
		`],"totalPages":2}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.gotIDs, []int64{98000001}) {
		t.Errorf("opened for %v, asked for %v; want [7], [98000001]", fake.openedFor, fake.gotIDs)
	}
}

// --- get_corporation_starbase ---

func TestStarbase_PinsFullOutputWithFuelNames(t *testing.T) {
	fake := &fakeESI{starbase: &esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet{
		AllowAllianceMembers: true, AllowCorporationMembers: true, Anchor: "starbaseFuelTechnician",
		AttackIfAtWar: true, AttackIfOtherSecurityStatusDropping: true,
		AttackSecurityStatusThreshold: new(0.5), AttackStandingThreshold: new(0.0),
		FuelBayTake: "starbaseFuelTechnician", FuelBayView: "corporationMembers",
		Fuels:   []esiapi.CorporationsCorporationIdStarbasesStarbaseIdGetFuelsInner{{Quantity: 100, TypeId: 4312}, {Quantity: 5, TypeId: 4313}},
		Offline: "a", Online: "b", Unanchor: "c", UseAllianceStandings: true,
	}}
	svc := newService(fake, fakeNames{types: map[int64]string{4312: "Nitrogen Isotopes"}})
	got, err := run(t, svc, "get_corporation_starbase", `{"characterId":7,"corporationId":98000001,"starbaseId":900,"systemId":30000142}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"detail":{"allowAllianceMembers":true,"allowCorporationMembers":true,"anchor":"starbaseFuelTechnician","attackIfAtWar":true,"attackIfOtherSecurityStatusDropping":true,"attackSecurityStatusThreshold":0.5,"attackStandingThreshold":0,"fuelBayTake":"starbaseFuelTechnician","fuelBayView":"corporationMembers","fuels":[{"quantity":100,"typeId":4312,"typeName":"Nitrogen Isotopes"},{"quantity":5,"typeId":4313}],"offline":"a","online":"b","unanchor":"c","useAllianceStandings":true},"starbaseId":900}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.gotIDs, []int64{98000001, 900, 30000142}) || !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("asked for %v as %v, want corporation, starbase, system as [7]", fake.gotIDs, fake.openedFor)
	}
}

func TestStarbase_NoFuelsOrThresholdsOmitsThem(t *testing.T) {
	fake := &fakeESI{starbase: &esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet{Anchor: "a", FuelBayTake: "b", FuelBayView: "c", Offline: "d", Online: "e", Unanchor: "f"}}
	got, err := run(t, newService(fake, fakeNames{}), "get_corporation_starbase", `{"characterId":7,"corporationId":98000001,"starbaseId":900,"systemId":30000142}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"detail":{"allowAllianceMembers":false,"allowCorporationMembers":false,"anchor":"a","attackIfAtWar":false,"attackIfOtherSecurityStatusDropping":false,"fuelBayTake":"b","fuelBayView":"c","offline":"d","online":"e","unanchor":"f","useAllianceStandings":false},"starbaseId":900}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

// --- list_corporation_skyhooks ---

func TestSkyhooks_PinsFullOutputWithPlanetNames(t *testing.T) {
	fake := &fakeESI{skyhooks: []esiapi.CorporationsStructuresSkyhooksListingSkyhook{{Id: 2001, PlanetId: 40000001}, {Id: 2002, PlanetId: 40000002}}}
	svc := newService(fake, fakeNames{planets: map[int64]string{40000001: "Jita IV"}})
	got, err := run(t, svc, "list_corporation_skyhooks", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"skyhooks":[{"id":2001,"planetId":40000001,"planetName":"Jita IV"},{"id":2002,"planetId":40000002}]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.gotIDs, []int64{98000001}) {
		t.Errorf("opened for %v, asked for %v; want [7], [98000001]", fake.openedFor, fake.gotIDs)
	}
}

// --- get_corporation_skyhook ---

func TestSkyhook_PinsFullOutputWithNames(t *testing.T) {
	fake := &fakeESI{skyhook: &esiapi.CorporationsStructuresSkyhooksDetail{
		EffectiveWorkforce: new(int64(500)), Id: 2001, PlanetId: 40000001, IsActive: true, State: "gathering_workforce",
		Reagents: []esiapi.CorporationsStructuresSkyhooksDetailReagent{
			{LastCycle: at(1), SecuredStock: 100, TypeId: 16274, UnsecuredStock: 50},
			{LastCycle: at(2), SecuredStock: 1, TypeId: 16275, UnsecuredStock: 2},
		},
		ReinforcementTimer: &esiapi.CorporationsStructuresSkyhooksDetailReinforcementtimer{End: at(3)},
		TheftVulnerability: &esiapi.CorporationsStructuresSkyhooksDetailTheftvulnerability{Start: at(4), End: at(5)},
	}}
	svc := newService(fake, fakeNames{types: map[int64]string{16274: "Oxygen"}, planets: map[int64]string{40000001: "Jita IV"}})
	got, err := run(t, svc, "get_corporation_skyhook", `{"characterId":7,"corporationId":98000001,"skyhookId":2001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"effectiveWorkforce":500,"id":2001,"isActive":true,"planetId":40000001,"planetName":"Jita IV","reagents":[{"lastCycle":"2026-07-01T00:00:00Z","securedStock":100,"typeId":16274,"typeName":"Oxygen","unsecuredStock":50},{"lastCycle":"2026-07-02T00:00:00Z","securedStock":1,"typeId":16275,"unsecuredStock":2}],"reinforcementEnd":"2026-07-03T00:00:00Z","state":"gathering_workforce","theftVulnerabilityEnd":"2026-07-05T00:00:00Z","theftVulnerabilityStart":"2026-07-04T00:00:00Z"}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.gotIDs, []int64{98000001, 2001}) || !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("asked for %v as %v, want corporation and skyhook as [7]", fake.gotIDs, fake.openedFor)
	}
}

func TestSkyhook_SparseDetailOmitsOptionalFields(t *testing.T) {
	fake := &fakeESI{skyhook: &esiapi.CorporationsStructuresSkyhooksDetail{Id: 2001, PlanetId: 40000001, State: "unpowered"}}
	got, err := run(t, newService(fake, fakeNames{}), "get_corporation_skyhook", `{"characterId":7,"corporationId":98000001,"skyhookId":2001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"id":2001,"isActive":false,"planetId":40000001,"state":"unpowered"}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

// --- list_raidable_skyhooks ---

func TestRaidableSkyhooks_PinsFullOutputOnThePublicClient(t *testing.T) {
	fake := &fakeESI{raidable: []esiapi.SkyhooksRaidableVulnerableskyhook{
		{PlanetId: 40009086, SolarSystemId: 30000142, TheftVulnerability: esiapi.SkyhooksRaidableTheftvulnerability{Start: at(1), End: at(2)}},
		{PlanetId: 40009087, SolarSystemId: 30000143, TheftVulnerability: esiapi.SkyhooksRaidableTheftvulnerability{Start: at(3), End: at(4)}},
	}}
	svc := newService(fake, fakeNames{systems: map[int64]string{30000142: "Jita"}, planets: map[int64]string{40009086: "Jita IV"}})
	got, err := run(t, svc, "list_raidable_skyhooks", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"skyhooks":[` +
		`{"planetId":40009086,"planetName":"Jita IV","solarSystemId":30000142,"solarSystemName":"Jita","theftVulnerabilityEnd":"2026-07-02T00:00:00Z","theftVulnerabilityStart":"2026-07-01T00:00:00Z"},` +
		`{"planetId":40009087,"solarSystemId":30000143,"theftVulnerabilityEnd":"2026-07-04T00:00:00Z","theftVulnerabilityStart":"2026-07-03T00:00:00Z"}]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if len(fake.openedFor) != 0 || fake.publicOpens != 1 {
		t.Errorf("character clients opened for %v, public opened %d times; want none and once", fake.openedFor, fake.publicOpens)
	}
}

// --- list_corporation_sovereignty_hubs ---

func TestSovereigntyHubs_PinsFullOutputWithSystemNames(t *testing.T) {
	fake := &fakeESI{hubs: []esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub{{Id: 3001, SolarSystemId: 30000142}, {Id: 3002, SolarSystemId: 30000143}}}
	svc := newService(fake, fakeNames{systems: map[int64]string{30000142: "Jita"}})
	got, err := run(t, svc, "list_corporation_sovereignty_hubs", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"hubs":[{"id":3001,"solarSystemId":30000142,"solarSystemName":"Jita"},{"id":3002,"solarSystemId":30000143}]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.gotIDs, []int64{98000001}) {
		t.Errorf("opened for %v, asked for %v; want [7], [98000001]", fake.openedFor, fake.gotIDs)
	}
}

// --- get_corporation_sovereignty_hub ---

const hubInput = `{"characterId":7,"corporationId":98000001,"sovereigntyHubId":3001}`

func hubBase(transport esiapi.CorporationsStructuresSovereigntyHubsDetailTransport) *esiapi.CorporationsStructuresSovereigntyHubsDetail {
	return &esiapi.CorporationsStructuresSovereigntyHubsDetail{
		FuelAccessListId: new(int64(5001)), Id: 3001, SolarSystemId: 30000142,
		ReagentBay: esiapi.CorporationsStructuresSovereigntyHubsDetailReagentbay{
			LastUpdated: at(20),
			Reagents: []esiapi.CorporationsStructuresSovereigntyHubsDetailReagent{
				{Amount: 1000, BurningPerHour: 10, TypeId: 16274}, {Amount: 1, BurningPerHour: 2, TypeId: 16275},
			},
		},
		Resources: esiapi.CorporationsStructuresSovereigntyHubsDetailResources{
			Power:     esiapi.CorporationsStructuresSovereigntyHubsDetailResourcepower{Allocated: 100, Available: 200},
			Workforce: esiapi.CorporationsStructuresSovereigntyHubsDetailResourceworkforce{Allocated: 50, Available: 75},
		},
		Upgrades:            []esiapi.CorporationsStructuresSovereigntyHubsDetailUpgrade{{PowerState: "online", TypeId: 81000}, {PowerState: "offline", TypeId: 81001}},
		VulnerabilityWindow: &esiapi.CorporationsStructuresSovereigntyHubsDetailVulnerabilitywindow{Start: at(25), End: at(26)},
		WorkforceTransport:  transport,
	}
}

// hubHead is the part of the output every variant shares, up to the transport.
const hubHead = `{"fuelAccessListId":5001,"id":3001,"reagentBay":{"lastUpdated":"2026-07-20T00:00:00Z","reagents":[{"amount":1000,"burningPerHour":10,"typeId":16274,"typeName":"Oxygen"},{"amount":1,"burningPerHour":2,"typeId":16275}]},"resources":{"power":{"allocated":100,"available":200},"workforce":{"allocated":50,"available":75}},"solarSystemId":30000142,"solarSystemName":"Jita","upgrades":[{"powerState":"online","typeId":81000,"typeName":"Cartel Hub"},{"powerState":"offline","typeId":81001}],"vulnerabilityWindowEnd":"2026-07-26T00:00:00Z","vulnerabilityWindowStart":"2026-07-25T00:00:00Z","workforceTransport":`

func hubNames() fakeNames {
	return fakeNames{
		types:   map[int64]string{16274: "Oxygen", 81000: "Cartel Hub"},
		systems: map[int64]string{30000142: "Jita", 30000144: "Perimeter"},
	}
}

func TestSovereigntyHub_ExportVariantPinsFullOutput(t *testing.T) {
	fake := &fakeESI{hub: hubBase(esiapi.CorporationsStructuresSovereigntyHubsDetailTransport{
		Configuration: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportConfiguration{
			Export: &esiapi.Export{Export: &esiapi.CorporationsStructuresSovereigntyHubsDetailTransportconfigurationexport{Amount: 300, SolarSystemId: new(int64(30000144))}},
		},
		State: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportState{
			Export1: &esiapi.Export1{Export: &esiapi.CorporationsStructuresSovereigntyHubsDetailTransportstateexport{Amount: new(int64(150)), SolarSystemId: new(int64(30000144))}},
		},
	})}
	got, err := run(t, newService(fake, hubNames()), "get_corporation_sovereignty_hub", hubInput)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := hubHead + `{"configuration":{"exportAmount":300,"exportSolarSystemId":30000144,"exportSolarSystemName":"Perimeter","kind":"export"},"state":{"exportAmount":150,"exportSolarSystemId":30000144,"exportSolarSystemName":"Perimeter","kind":"export"}}}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.gotIDs, []int64{98000001, 3001}) || !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("asked for %v as %v, want corporation and hub as [7]", fake.gotIDs, fake.openedFor)
	}
}

func TestSovereigntyHub_ImportVariantNamesWhatItCanAndKeepsPositions(t *testing.T) {
	fake := &fakeESI{hub: hubBase(esiapi.CorporationsStructuresSovereigntyHubsDetailTransport{
		Configuration: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportConfiguration{
			ModelImport: &esiapi.ModelImport{Import: &esiapi.CorporationsStructuresSovereigntyHubsDetailTransportconfigurationimport{
				Sources: []esiapi.CorporationsStructuresSovereigntyHubsDetailTransportconfigurationsource{{SolarSystemId: 30000144}, {SolarSystemId: 30000145}},
			}},
		},
		State: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportState{
			Import1: &esiapi.Import1{Import: &esiapi.CorporationsStructuresSovereigntyHubsDetailTransportstateimport{
				Sources: []esiapi.CorporationsStructuresSovereigntyHubsDetailTransportstateimportsource{{Amount: 500, SolarSystemId: 30000144}, {Amount: 7, SolarSystemId: 30000145}},
			}},
		},
	})}
	got, err := run(t, newService(fake, hubNames()), "get_corporation_sovereignty_hub", hubInput)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := hubHead + `{"configuration":{"importSolarSystemIds":[30000144,30000145],"importSolarSystemNames":["Perimeter",""],"kind":"import"},"state":{"importSources":[{"amount":500,"solarSystemId":30000144,"solarSystemName":"Perimeter"},{"amount":7,"solarSystemId":30000145}],"kind":"import"}}}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestSovereigntyHub_ImportNamesStayNilOnATotalMiss(t *testing.T) {
	fake := &fakeESI{hub: hubBase(esiapi.CorporationsStructuresSovereigntyHubsDetailTransport{
		Configuration: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportConfiguration{
			ModelImport: &esiapi.ModelImport{Import: &esiapi.CorporationsStructuresSovereigntyHubsDetailTransportconfigurationimport{
				Sources: []esiapi.CorporationsStructuresSovereigntyHubsDetailTransportconfigurationsource{{SolarSystemId: 30000145}, {SolarSystemId: 30000146}},
			}},
		},
	})}
	got, err := run(t, newService(fake, hubNames()), "get_corporation_sovereignty_hub", hubInput)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := hubHead + `{"configuration":{"importSolarSystemIds":[30000145,30000146],"kind":"import"},"state":{"kind":"unknown"}}}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestSovereigntyHub_TransitVariantPinsFullOutput(t *testing.T) {
	fake := &fakeESI{hub: hubBase(esiapi.CorporationsStructuresSovereigntyHubsDetailTransport{
		Configuration: esiapi.CorporationsStructuresSovereigntyHubsDetailTransportConfiguration{Transit: &esiapi.Transit{Transit: *esiapi.NewNullableBool(new(true))}},
		State:         esiapi.CorporationsStructuresSovereigntyHubsDetailTransportState{Transit1: &esiapi.Transit1{Transit: *esiapi.NewNullableBool(new(false))}},
	})}
	got, err := run(t, newService(fake, hubNames()), "get_corporation_sovereignty_hub", hubInput)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := hubHead + `{"configuration":{"kind":"transit","transit":true},"state":{"kind":"transit","transit":false}}}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestSovereigntyHub_UnknownVariantAndNoNamesPinsFullOutput(t *testing.T) {
	fake := &fakeESI{hub: &esiapi.CorporationsStructuresSovereigntyHubsDetail{Id: 3001, SolarSystemId: 30000142}}
	got, err := run(t, newService(fake, fakeNames{}), "get_corporation_sovereignty_hub", hubInput)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"id":3001,"reagentBay":{"lastUpdated":"0001-01-01T00:00:00Z","reagents":[]},"resources":{"power":{"allocated":0,"available":0},"workforce":{"allocated":0,"available":0}},"solarSystemId":30000142,"upgrades":[],"workforceTransport":{"configuration":{"kind":"unknown"},"state":{"kind":"unknown"}}}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

// errorCases is every operation with the text its failures carry.
var errorCases = []struct {
	tool, input, what, esiText string
	characterClient            bool
}{
	{"list_corporation_structures", `{"characterId":%d,"corporationId":98000001}`, "list corporation structures", "list corporation structures: upstream failure", true},
	{"list_corporation_starbases", `{"characterId":%d,"corporationId":98000001}`, "list corporation starbases", "list corporation starbases: upstream failure", true},
	{"get_corporation_starbase", `{"characterId":%d,"corporationId":98000001,"starbaseId":900,"systemId":30000142}`, "get corporation starbase", "get corporation starbase: upstream failure", true},
	{"list_corporation_skyhooks", `{"characterId":%d,"corporationId":98000001}`, "list corporation skyhooks", "list corporation skyhooks: read skyhooks of corporation 98000001: upstream failure", true},
	{"get_corporation_skyhook", `{"characterId":%d,"corporationId":98000001,"skyhookId":2001}`, "get corporation skyhook", "get corporation skyhook: read skyhook 2001 of corporation 98000001: upstream failure", true},
	{"get_universe_structure", `{"characterId":%d,"structureId":1000000000001}`, "get universe structure", "get universe structure: upstream failure", true},
	{"list_raidable_skyhooks", `{"characterId":%d}`, "list raidable skyhooks", "list raidable skyhooks: upstream failure", false},
	{"list_corporation_sovereignty_hubs", `{"characterId":%d,"corporationId":98000001}`, "list corporation sovereignty hubs", "list corporation sovereignty hubs: read sovereignty hubs of corporation 98000001: upstream failure", true},
	{"get_corporation_sovereignty_hub", `{"characterId":%d,"corporationId":98000001,"sovereigntyHubId":3001}`, "get corporation sovereignty hub", "get corporation sovereignty hub: read sovereignty hub 3001 of corporation 98000001: upstream failure", true},
}

func TestOperations_UnknownCharacterOpensNothing(t *testing.T) {
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			fake := &fakeESI{}
			_, err := run(t, newService(fake, fakeNames{}), tc.tool, fmt.Sprintf(tc.input, 999))
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want wrapping character.ErrNotFound", err)
			}
			if want := tc.what + " for character 999: character not found"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if len(fake.openedFor) != 0 || fake.publicOpens != 0 {
				t.Errorf("opened for %v and public %d times, want no client opened", fake.openedFor, fake.publicOpens)
			}
		})
	}
}

func TestOperations_ESIErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("upstream failure")
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, newService(&fakeESI{err: wantErr}, fakeNames{}), tc.tool, fmt.Sprintf(tc.input, 7))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if err.Error() != tc.esiText {
				t.Errorf("err = %q, want %q", err, tc.esiText)
			}
		})
	}
}

// Every operation but the public one opens the acting character's client.
func TestOperations_OpenErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("keychain locked")
	svc := structure.New(func(context.Context, int32) (*fakeESI, error) { return nil, wantErr },
		func() *fakeESI { return &fakeESI{} }, registry{ids: []int32{7}}, fakeNames{}, fakeNames{}, noSDE{}, "test", fixedNow)
	for _, tc := range errorCases {
		if !tc.characterClient {
			continue
		}
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, svc, tc.tool, fmt.Sprintf(tc.input, 7))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if want := tc.what + ": keychain locked"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}

// --- list_universe_structures ---

func TestPublic_PinsFullOutputAndPassesTheFilter(t *testing.T) {
	fake := &fakeESI{structureIDs: []int64{1000000000001, 1000000000002}}
	got, err := run(t, newService(fake, fakeNames{}), "list_universe_structures", `{"filter":"market"}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"ids":[1000000000001,1000000000002]}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if fake.gotFilter != "market" || fake.publicOpens != 1 || len(fake.openedFor) != 0 {
		t.Errorf("filter %q, public opens %d, character opens %v; want market, 1, none", fake.gotFilter, fake.publicOpens, fake.openedFor)
	}
}

func TestPublic_NoFilterAsksForEverything(t *testing.T) {
	fake := &fakeESI{structureIDs: []int64{1}}
	if _, err := run(t, newService(fake, fakeNames{}), "list_universe_structures", `{}`); err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if fake.gotFilter != "" {
		t.Errorf("filter = %q, want none", fake.gotFilter)
	}
}

func TestPublic_RejectsAnInvalidFilterAsBadInputWithoutCallingESI(t *testing.T) {
	fake := &fakeESI{}
	_, err := run(t, newService(fake, fakeNames{}), "list_universe_structures", `{"filter":"bogus"}`)
	if !errors.Is(err, operation.ErrInvalidInput) {
		t.Fatalf("err = %v, want bad input", err)
	}
	if want := `list universe structures: invalid filter "bogus", must be empty, market, or manufacturing_basic`; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if fake.publicOpens != 0 {
		t.Errorf("opened the public client %d times, want 0", fake.publicOpens)
	}
}

func TestPublic_ESIErrorIsWrappedAndIsNotBadInput(t *testing.T) {
	wantErr := errors.New("upstream failure")
	_, err := run(t, newService(&fakeESI{err: wantErr}, fakeNames{}), "list_universe_structures", `{}`)
	if !errors.Is(err, wantErr) || errors.Is(err, operation.ErrInvalidInput) {
		t.Fatalf("err = %v, want the wrapped cause and not bad input", err)
	}
	if want := "list universe structures: upstream failure"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

// --- get_universe_structure ---

func TestGet_PinsFullOutput(t *testing.T) {
	typeID := int64(35832)
	fake := &fakeESI{detail: &esiapi.UniverseStructuresStructureIdGet{
		Name: "Test Citadel", OwnerId: 98000001, SolarSystemId: 30000142, TypeId: &typeID,
		Position: &esiapi.UniverseStructuresStructureIdGetPosition{X: 1, Y: 2, Z: 3},
	}}
	got, err := run(t, newService(fake, fakeNames{}), "get_universe_structure", `{"characterId":7,"structureId":1000000000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"name":"Test Citadel","ownerId":98000001,"position":{"x":1,"y":2,"z":3},"solarSystemId":30000142,"typeId":35832}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || fake.gotStructureID != 1000000000001 {
		t.Errorf("opened for %v, asked for %d; want [7], 1000000000001", fake.openedFor, fake.gotStructureID)
	}
}

func TestGet_NoPositionOrTypeOmitsThem(t *testing.T) {
	fake := &fakeESI{detail: &esiapi.UniverseStructuresStructureIdGet{Name: "Test Citadel", OwnerId: 98000001, SolarSystemId: 30000142}}
	got, err := run(t, newService(fake, fakeNames{}), "get_universe_structure", `{"characterId":7,"structureId":1}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"name":"Test Citadel","ownerId":98000001,"solarSystemId":30000142}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestGetFunction_ReadsAStructureThroughAClient(t *testing.T) {
	typeID := int64(35827)
	fake := &fakeESI{detail: &esiapi.UniverseStructuresStructureIdGet{
		Name: "Test Citadel", OwnerId: 5, SolarSystemId: 6, TypeId: &typeID,
		Position: &esiapi.UniverseStructuresStructureIdGetPosition{X: 1.5, Y: 2.5, Z: 3.5},
	}}
	got, err := structure.Get(context.Background(), fake, 99)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Name != "Test Citadel" || got.OwnerID != 5 || got.SolarSystemID != 6 || got.TypeID == nil || *got.TypeID != 35827 ||
		got.Position == nil || got.Position.X != 1.5 || got.Position.Y != 2.5 || got.Position.Z != 3.5 || fake.gotStructureID != 99 {
		t.Errorf("Get = %+v (asked for %d)", got, fake.gotStructureID)
	}
	wantErr := errors.New("403 Forbidden")
	if _, err := structure.Get(context.Background(), &fakeESI{err: wantErr}, 99); err != wantErr {
		t.Errorf("Get error = %v, want %v returned as it is", err, wantErr)
	}
}

// --- saved structures ---

const (
	sotiyo   = int64(1049345291823)
	jita44   = int64(60003760)
	pilot    = int32(7)
	noScope  = int32(8)
	pilotNam = "Test Pilot"
)

// fakeSDE is the static data the save tool reads.
type fakeSDE struct {
	stations   map[int64]sde.Station
	types      map[int64]sde.TypeBasic
	systems    []sde.RoutingSystem
	stationErr error
	typesErr   error
	systemsErr error
}

func (f fakeSDE) Station(_ context.Context, _ string, id int64) (sde.Station, bool, error) {
	if f.stationErr != nil {
		return sde.Station{}, false, f.stationErr
	}
	st, ok := f.stations[id]
	return st, ok, nil
}

func (f fakeSDE) TypeBasics(_ context.Context, _ string, ids []int64) (map[int64]sde.TypeBasic, error) {
	if f.typesErr != nil {
		return nil, f.typesErr
	}
	out := map[int64]sde.TypeBasic{}
	for _, id := range ids {
		if b, ok := f.types[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

func (f fakeSDE) RoutingSystems(context.Context, string) ([]sde.RoutingSystem, error) {
	return f.systems, f.systemsErr
}

func universeSDE() fakeSDE {
	owner := int64(1000035)
	return fakeSDE{
		stations: map[int64]sde.Station{jita44: {ID: jita44, Name: "Jita IV - Moon 4 - Caldari Navy Assembly Plant", SystemID: 30000142, TypeID: 1531, Owner: &owner}},
		types:    map[int64]sde.TypeBasic{35827: {TypeID: 35827, Name: "Sotiyo"}, 1531: {TypeID: 1531, Name: "Test Station Type"}},
		systems:  []sde.RoutingSystem{{ID: 30000142, Name: "Jita"}, {ID: 30001324, Name: "PF-QHK"}},
	}
}

// world fakes what ESI says to each character: whether it can dock at a
// structure, and where its jump clones are. A character missing from clones
// fails to read them.
type world struct {
	mu          sync.Mutex
	docking     map[int32]bool
	clones      map[int32][]int64
	detail      func(characterID int32, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
	onClones    func()
	openErr     error
	owners      map[int64]string
	namesErr    error
	detailCalls int
}

// worldChar and worldPublic embed fakeESI for the corporation calls the
// saved-structure tests never make.
type worldChar struct {
	*fakeESI
	w  *world
	id int32
}

type worldPublic struct {
	*fakeESI
	w *world
}

func (w *world) open(_ context.Context, id int32) (worldChar, error) {
	if w.openErr != nil {
		return worldChar{}, w.openErr
	}
	return worldChar{fakeESI: &fakeESI{}, w: w, id: id}, nil
}

func (w *world) public() worldPublic { return worldPublic{fakeESI: &fakeESI{}, w: w} }

func (c worldChar) UniverseStructureDetail(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
	c.w.mu.Lock()
	c.w.detailCalls++
	detail, docking := c.w.detail, c.w.docking[c.id]
	c.w.mu.Unlock()
	if detail != nil {
		return detail(c.id, structureID)
	}
	if !docking {
		return nil, errors.New("403 Forbidden")
	}
	typeID := int64(35827)
	return &esiapi.UniverseStructuresStructureIdGet{Name: "CX7-70 - Sugar Daddy's Stronghold", OwnerId: 98435559, SolarSystemId: 30001324, TypeId: &typeID}, nil
}

func (c worldChar) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	c.w.mu.Lock()
	hook := c.w.onClones
	locations, ok := c.w.clones[c.id]
	c.w.mu.Unlock()
	if hook != nil {
		hook()
	}
	if !ok {
		return nil, errors.New("missing scope")
	}
	out := &esiapi.CharactersCharacterIdClonesGet{}
	for i, loc := range locations {
		out.JumpClones = append(out.JumpClones, esiapi.CharactersCharacterIdClonesGetJumpClonesInner{JumpCloneId: int64(i + 1), LocationId: loc, LocationType: "structure"})
	}
	return out, nil
}

func (p worldPublic) UniverseNamesByID(_ context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error) {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	if p.w.namesErr != nil {
		return nil, p.w.namesErr
	}
	var out []esiapi.UniverseNamesPostInner
	for _, id := range ids {
		if n, ok := p.w.owners[id]; ok {
			out = append(out, esiapi.UniverseNamesPostInner{Category: "corporation", Id: id, Name: n})
		}
	}
	return out, nil
}

// env is a Service over a real config.Store in a temporary HOME, with the
// ESI world and the SDE the test sets up.
type env struct {
	t     *testing.T
	store *config.Store
	world *world
	sde   fakeSDE
	now   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	// An explicit path, not HOME: Windows finds the home directory through
	// USERPROFILE, so setting HOME there would leave every test on the real
	// ~/.neat.
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: pilot, Name: pilotNam}}}); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, store: store, sde: universeSDE(), now: clockAt, world: &world{
		docking: map[int32]bool{}, clones: map[int32][]int64{}, owners: map[int64]string{98435559: "The Blue Donut", 1000035: "Caldari Navy"},
	}}
}

func (e *env) service() *structure.Service {
	now := e.now
	return structure.New(e.world.open, e.world.public, e.store, fakeNames{}, fakeNames{}, e.sde, "test", func() time.Time { return now })
}

func (e *env) run(tool, input string) (string, error) {
	e.t.Helper()
	return runWith(e.t, context.Background(), e.service(), tool, input)
}

// seed saves the structures to the store, as a user's earlier saves would.
func (e *env) seed(structures ...config.Structure) {
	e.t.Helper()
	cfg, err := e.store.Load()
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range structures {
		cfg.UpsertStructure(s)
	}
	if err := e.store.Save(cfg); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) addCharacter(id int32, name string) {
	e.t.Helper()
	cfg, err := e.store.Load()
	if err != nil {
		e.t.Fatal(err)
	}
	cfg.Characters = append(cfg.Characters, config.Character{ID: id, Name: name})
	if err := e.store.Save(cfg); err != nil {
		e.t.Fatal(err)
	}
}

// saved reads a structure back from the store.
func (e *env) saved(id int64) (config.Structure, bool) {
	e.t.Helper()
	cfg, err := e.store.Load()
	if err != nil {
		e.t.Fatal(err)
	}
	return cfg.Structure(id)
}

// cliNames words operations and inputs as the CLI does.
type cliNames struct{}

func (cliNames) Op(name string) string { return "neat " + name }
func (cliNames) Input(_, field string) string {
	return map[string]string{"characterId": "--character", "cloneBay": "--clone-bay"}[field]
}

const sotiyoSave = `{"id":1049345291823,"characterId":7,"uses":["manufacturing"],"cloneBay":"yes","notes":"XL rig, measured fee 6.7%"}`

func TestSave_UpwellFromESIWithUserFactsPinsFullOutput(t *testing.T) {
	e := newEnv(t)
	e.world.docking[pilot] = true

	got, err := e.run("save_structure", sotiyoSave)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[{"entry":"1049345291823","file":"structures.yaml","new":"added"}],` +
		`"structure":{"cloneBay":{"checked":"2026-11-20","source":"user","status":"yes"},"id":1049345291823,"kind":"upwell",` +
		`"name":"CX7-70 - Sugar Daddy's Stronghold","notes":"XL rig, measured fee 6.7%","owner":{"id":98435559,"name":"The Blue Donut"},` +
		`"system":{"id":30001324,"name":"PF-QHK"},"type":{"id":35827,"name":"Sotiyo"},"uses":["manufacturing"]}}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}
}

// Updating later without a character keeps the game facts and the notes.
func TestSave_UpdateWithoutACharacterKeepsFactsAndWarns(t *testing.T) {
	e := newEnv(t)
	e.world.docking[pilot] = true
	if _, err := e.run("save_structure", sotiyoSave); err != nil {
		t.Fatal(err)
	}
	got, err := e.run("save_structure", `{"id":1049345291823,"uses":["manufacturing","staging"]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[{"entry":"1049345291823","field":"uses","file":"structures.yaml","new":"[\"manufacturing\",\"staging\"]","old":"[\"manufacturing\"]"}],` +
		`"structure":{"cloneBay":{"checked":"2026-11-20","source":"user","status":"yes"},"id":1049345291823,"kind":"upwell",` +
		`"name":"CX7-70 - Sugar Daddy's Stronghold","notes":"XL rig, measured fee 6.7%","owner":{"id":98435559,"name":"The Blue Donut"},` +
		`"system":{"id":30001324,"name":"PF-QHK"},"type":{"id":35827,"name":"Sotiyo"},"uses":["manufacturing","staging"]},` +
		`"warnings":["kept the saved name, type, system and owner: 1049345291823 isn't an NPC station, so it's read as an Upwell structure, which needs characterId: a logged-in character with docking access"]}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}
}

func TestSave_NPCStationFromSDEPinsFullOutput(t *testing.T) {
	e := newEnv(t)
	got, err := e.run("save_structure", `{"id":60003760,"uses":["market"]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[{"entry":"60003760","file":"structures.yaml","new":"added"}],` +
		`"structure":{"id":60003760,"kind":"npc_station","name":"Jita IV - Moon 4 - Caldari Navy Assembly Plant",` +
		`"owner":{"id":1000035,"name":"Caldari Navy"},"system":{"id":30000142,"name":"Jita"},"type":{"id":1531,"name":"Test Station Type"},"uses":["market"]}}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}
}

func TestSave_ClearingTheFacilityProfileAndUnknownCloneBay(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: jita44, Name: "Jita 4-4", Kind: config.StructureNPCStation, CloneBay: &config.CloneBay{Status: "yes", Source: "user", Checked: "2026-10-01"}})
	if _, err := e.run("save_structure", `{"id":60003760,"cloneBay":"unknown"}`); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.saved(jita44); s.CloneBay != nil {
		t.Errorf("clone bay = %+v, want cleared by unknown", s.CloneBay)
	}

	cfg, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "Home Sotiyo", Kind: "upwell"})
	if err := e.store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := e.run("save_structure", `{"id":60003760,"facilityProfile":"home sotiyo"}`); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.saved(jita44); s.FacilityProfile != "Home Sotiyo" {
		t.Errorf("facility profile = %q, want the profile's own capitalization", s.FacilityProfile)
	}
	if _, err := e.run("save_structure", `{"id":60003760,"facilityProfile":""}`); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.saved(jita44); s.FacilityProfile != "" {
		t.Errorf("facility profile = %q, want cleared by an empty string", s.FacilityProfile)
	}
}

func TestSave_TheCloneBayDateIsTheClockUTCDate(t *testing.T) {
	e := newEnv(t)
	// 01:00 on the 21st at UTC+13 is the 20th in UTC.
	e.now = time.Date(2026, 11, 21, 1, 0, 0, 0, time.FixedZone("UTC+13", 13*3600))
	if _, err := e.run("save_structure", `{"id":60003760,"cloneBay":"yes"}`); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.saved(jita44); s.CloneBay == nil || s.CloneBay.Checked != "2026-11-20" {
		t.Errorf("clone bay = %+v, want checked 2026-11-20", s.CloneBay)
	}
}

func TestSave_RejectsBadInput(t *testing.T) {
	const upwellNeedsCharacter = "save structure: 1049345291823 isn't an NPC station, so it's read as an Upwell structure, which needs characterId: a logged-in character with docking access"
	for _, tc := range []struct {
		name, input, wantText string
		badInput              bool
	}{
		{"no id", `{"id":0}`, "save structure: id is required", true},
		{"bad clone bay", `{"id":60003760,"cloneBay":"maybe"}`, `save structure: cloneBay must be yes, no or unknown, not "maybe"`, true},
		{"unknown character", `{"id":1049345291823,"characterId":42}`, "save structure through character 42: character not found", false},
		{"unknown facility", `{"id":60003760,"facilityProfile":"Nope"}`, `save structure: no facility profile named "Nope"`, true},
		{"upwell without a character", `{"id":1049345291823}`, upwellNeedsCharacter, true},
		{"no docking access", `{"id":1049345291823,"characterId":7}`, "save structure: read structure 1049345291823 through character 7 (it needs docking access and the structures scope group): 403 Forbidden", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			_, err := e.run("save_structure", tc.input)
			if err == nil {
				t.Fatal("want an error")
			}
			if err.Error() != tc.wantText {
				t.Errorf("err = %q, want %q", err, tc.wantText)
			}
			if got := errors.Is(err, operation.ErrInvalidInput); got != tc.badInput {
				t.Errorf("bad input = %v, want %v", got, tc.badInput)
			}
			cfg, err := e.store.Load()
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Structures) != 0 {
				t.Errorf("a rejected save wrote structures: %+v", cfg.Structures)
			}
		})
	}
}

func TestSave_UnknownCharacterIsNotFound(t *testing.T) {
	e := newEnv(t)
	_, err := e.run("save_structure", `{"id":1049345291823,"characterId":42}`)
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("err = %v, want wrapping character.ErrNotFound", err)
	}
}

// The Upwell-needs-a-character error names the input, so each adapter words
// it its own way: MCP text is the plain text and the CLI names its flag.
func TestSave_UpwellWithoutACharacterErrorIsWordedPerAdapter(t *testing.T) {
	e := newEnv(t)
	_, err := e.run("save_structure", `{"id":1049345291823}`)
	if err == nil {
		t.Fatal("want an error")
	}
	const mcp = "save structure: 1049345291823 isn't an NPC station, so it's read as an Upwell structure, which needs characterId: a logged-in character with docking access"
	const cli = "save structure: 1049345291823 isn't an NPC station, so it's read as an Upwell structure, which needs --character: a logged-in character with docking access"
	if got := operation.ErrorText(err, operation.NamesFrom(context.Background())); got != mcp {
		t.Errorf("MCP text = %q, want %q", got, mcp)
	}
	if got := operation.ErrorText(err, cliNames{}); got != cli {
		t.Errorf("CLI text = %q, want %q", got, cli)
	}
}

func TestSave_CloneBayErrorIsWordedPerAdapter(t *testing.T) {
	e := newEnv(t)
	_, err := e.run("save_structure", `{"id":60003760,"cloneBay":"maybe"}`)
	if err == nil {
		t.Fatal("want an error")
	}
	const mcp = `save structure: cloneBay must be yes, no or unknown, not "maybe"`
	const cli = `save structure: --clone-bay must be yes, no or unknown, not "maybe"`
	if got := operation.ErrorText(err, operation.NamesFrom(context.Background())); got != mcp {
		t.Errorf("MCP text = %q, want %q", got, mcp)
	}
	if got := operation.ErrorText(err, cliNames{}); got != cli {
		t.Errorf("CLI text = %q, want %q", got, cli)
	}
}

// A warning built from the worded error is worded for the adapter too.
func TestSave_WarningFromTheWordedErrorIsWordedPerAdapter(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	ctx := operation.WithNames(context.Background(), cliNames{})
	got, err := runWith(t, ctx, e.service(), "save_structure", `{"id":1049345291823,"notes":"x"}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `"warnings":["kept the saved name, type, system and owner: 1049345291823 isn't an NPC station, so it's read as an Upwell structure, which needs --character: a logged-in character with docking access"]`
	if !strings.Contains(got, want) {
		t.Errorf("result = %s, want it to contain %s", got, want)
	}
}

func TestSave_StationLookupErrorIsWrapped(t *testing.T) {
	e := newEnv(t)
	e.sde.stationErr = errors.New("sde offline")
	_, err := e.run("save_structure", `{"id":60003760}`)
	if err == nil || err.Error() != "save structure: look up station 60003760: sde offline" {
		t.Errorf("err = %v", err)
	}
}

func TestSave_UnopenableClient(t *testing.T) {
	e := newEnv(t)
	e.world.openErr = errors.New("no refresh token")
	_, err := e.run("save_structure", `{"id":1049345291823,"characterId":7}`)
	if err == nil || !strings.Contains(err.Error(), "no refresh token") {
		t.Fatalf("err = %v, want the open error", err)
	}
	if want := "save structure: open ESI client to read structure 1049345291823 through character 7: no refresh token"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

// Names are for reading the file, so a lookup that fails leaves the name out
// rather than failing the save.
func TestSave_NamesThatCantBeReadAreLeftOut(t *testing.T) {
	e := newEnv(t)
	e.world.docking[pilot] = true
	e.sde.typesErr, e.sde.systemsErr, e.world.namesErr = errors.New("a"), errors.New("b"), errors.New("c")
	got, err := e.run("save_structure", `{"id":1049345291823,"characterId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[{"entry":"1049345291823","file":"structures.yaml","new":"added"}],` +
		`"structure":{"id":1049345291823,"kind":"upwell","name":"CX7-70 - Sugar Daddy's Stronghold","owner":{"id":98435559},"system":{"id":30001324},"type":{"id":35827}}}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}
}

// A saved name survives a lookup of the same ID that fails.
func TestSave_ASavedNameSurvivesAFailedLookup(t *testing.T) {
	e := newEnv(t)
	e.world.docking[pilot] = true
	if _, err := e.run("save_structure", `{"id":1049345291823,"characterId":7}`); err != nil {
		t.Fatal(err)
	}
	e.sde.typesErr, e.sde.systemsErr, e.world.namesErr = errors.New("a"), errors.New("b"), errors.New("c")
	if _, err := e.run("save_structure", `{"id":1049345291823,"characterId":7,"notes":"again"}`); err != nil {
		t.Fatal(err)
	}
	s, _ := e.saved(sotiyo)
	if s.Owner.Name != "The Blue Donut" || s.System.Name != "PF-QHK" || s.Type.Name != "Sotiyo" || s.Notes != "again" {
		t.Errorf("saved = %+v owner %+v system %+v type %+v, want the names kept", s, s.Owner, s.System, s.Type)
	}
}

// A cancelled call saves nothing, whether its lookup failed or had just
// succeeded, instead of keeping the saved facts and writing the rest.
func TestSave_CancelledDuringTheLookupSavesNothing(t *testing.T) {
	found := &esiapi.UniverseStructuresStructureIdGet{Name: "Renamed", OwnerId: 98435559, SolarSystemId: 30001324}
	for name, read := range map[string]struct {
		detail *esiapi.UniverseStructuresStructureIdGet
		err    error
	}{
		"lookup fails":    {nil, context.Canceled},
		"lookup succeeds": {found, nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell, Notes: "old"})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.world.detail = func(int32, int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
				cancel()
				return read.detail, read.err
			}
			_, err := runWith(t, ctx, e.service(), "save_structure", `{"id":1049345291823,"characterId":7,"notes":"new"}`)
			if want := "save structure 1049345291823: context canceled"; err == nil || err.Error() != want || !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want %q", err, want)
			}
			if s, _ := e.saved(sotiyo); s.Name != "Sotiyo" || s.Notes != "old" {
				t.Errorf("a cancelled save wrote %+v", s)
			}
		})
	}
}

func TestSave_ConcurrentSavesKeepEveryStructure(t *testing.T) {
	e := newEnv(t)
	e.world.docking[pilot] = true
	var save operation.Operation
	for _, op := range e.service().Operations() {
		if op.Name == "save_structure" {
			save = op
		}
	}
	const n = 10
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Go(func() {
			in, err := save.Decode(fmt.Appendf(nil, `{"id":%d,"characterId":7,"notes":"structure %d"}`, sotiyo+int64(i), i))
			if err == nil {
				_, err = save.Run(context.Background(), in)
			}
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
	cfg, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Structures) != n {
		t.Errorf("saved %d structures after %d concurrent saves, want %d", len(cfg.Structures), n, n)
	}
}

// --- list_structures ---

func TestList_ProvesCloneBaysAndChecksDockingPinsFullOutput(t *testing.T) {
	e := newEnv(t)
	e.addCharacter(noScope, "No Scope")
	e.seed(
		config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell, CloneBay: &config.CloneBay{Status: "no", Source: "user", Checked: "2026-10-01"}},
		config.Structure{ID: jita44, Name: "Jita 4-4", Kind: config.StructureNPCStation},
	)
	e.world.docking[pilot] = true
	e.world.clones[pilot] = []int64{sotiyo}

	got, err := e.run("list_structures", `{"characterIds":[7,8]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[` +
		`{"entry":"1049345291823","field":"clone_bay.status","file":"structures.yaml","new":"yes","old":"no"},` +
		`{"entry":"1049345291823","field":"clone_bay.source","file":"structures.yaml","new":"jump_clone","old":"user"},` +
		`{"entry":"1049345291823","field":"clone_bay.checked","file":"structures.yaml","new":"2026-11-20","old":"2026-10-01"}],` +
		`"structures":[` +
		`{"cloneBay":{"checked":"2026-11-20","source":"jump_clone","status":"yes"},"docking":[` +
		`{"access":"yes","characterId":7,"characterName":"Test Pilot"},` +
		`{"access":"unknown","characterId":8,"characterName":"No Scope","detail":"403 Forbidden"}],` +
		`"id":1049345291823,"kind":"upwell","name":"Sotiyo"},` +
		`{"id":60003760,"kind":"npc_station","name":"Jita 4-4"}],` +
		`"warnings":["couldn't read No Scope's jump clones, so their clone bays weren't checked: missing scope"]}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}

	again, err := e.run("list_structures", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(again, `"changes"`) {
		t.Errorf("a second call changed things again: %s", again)
	}
}

func TestList_KeepsWritesMadeDuringLookups(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	e.world.clones[pilot] = []int64{sotiyo}
	e.world.onClones = func() {
		// Another tool saves a structure while this call waits on ESI.
		c, err := e.store.Load()
		if err != nil {
			t.Error(err)
			return
		}
		c.UpsertStructure(config.Structure{ID: jita44, Name: "Jita 4-4", Kind: config.StructureNPCStation})
		if err := e.store.Save(c); err != nil {
			t.Error(err)
		}
	}
	if _, err := e.run("list_structures", `{}`); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.saved(jita44); !ok {
		t.Error("list_structures saved over a structure added while it read jump clones")
	}
	if s, _ := e.saved(sotiyo); s.CloneBayStatus() != config.CloneBayYes {
		t.Errorf("clone bay = %q, want yes", s.CloneBayStatus())
	}
}

// With no clone bay to record, listing works while another neat holds the
// lock on saved state, and shows what was saved during its lookups.
func TestList_WithNothingToRecordNeedsNoLock(t *testing.T) {
	e := newEnv(t)
	e.store = config.NewStoreAt(e.store.Path(), config.WithLockTimeout(50*time.Millisecond))
	e.seed(
		config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell, CloneBay: &config.CloneBay{Status: "yes", Source: "jump_clone", Checked: "2026-11-20"}},
		config.Structure{ID: jita44, Name: "Jita 4-4", Kind: config.StructureNPCStation},
	)
	e.world.docking[pilot] = true
	e.world.clones[pilot] = []int64{sotiyo}
	hold := sync.OnceFunc(func() {
		e.seed(config.Structure{ID: jita44, Name: "Jita 4-4", Kind: config.StructureNPCStation, Notes: "saved meanwhile"})
		release, err := filelock.Acquire(t.Context(), filepath.Join(filepath.Dir(e.store.Path()), "config.lock"), 5*time.Second)
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() {
			if err := release(); err != nil {
				t.Error(err)
			}
		})
	})
	e.world.onClones = hold

	got, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"structures":[` +
		`{"cloneBay":{"checked":"2026-11-20","source":"jump_clone","status":"yes"},"docking":[` +
		`{"access":"yes","characterId":7,"characterName":"Test Pilot"}],` +
		`"id":1049345291823,"kind":"upwell","name":"Sotiyo"},` +
		`{"id":60003760,"kind":"npc_station","name":"Jita 4-4","notes":"saved meanwhile"}]}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}

	// A clone bay to record still needs the lock.
	e.world.clones[pilot] = []int64{jita44}
	if out, err := e.run("list_structures", `{}`); !errors.Is(err, filelock.ErrTimeout) {
		t.Errorf("recording with the lock held = %s, %v, want filelock.ErrTimeout", out, err)
	}
}

// A cancelled call records no clone bay and returns no partial list.
func TestList_CancelledWhileReadingClonesRecordsNothing(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	e.world.clones[pilot] = []int64{sotiyo}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.world.onClones = cancel
	_, err := runWith(t, ctx, e.service(), "list_structures", `{}`)
	if want := "list structures: read jump clones: context canceled"; err == nil || err.Error() != want || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want %q", err, want)
	}
	if s, _ := e.saved(sotiyo); s.CloneBay != nil {
		t.Errorf("a cancelled list recorded clone bay %+v", s.CloneBay)
	}
}

// A cancelled docking lookup isn't a refusal, and no more are made.
func TestList_CancelledWhileCheckingDocking(t *testing.T) {
	e := newEnv(t)
	e.seed(upwellStructures(3)...)
	e.world.clones[pilot] = nil
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.world.detail = func(int32, int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		cancel()
		return nil, context.Canceled
	}
	_, err := runWith(t, ctx, e.service(), "list_structures", `{"characterIds":[7]}`)
	if want := "check docking for character 7 at structure 1049345291823: context canceled"; err == nil || err.Error() != want || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want %q", err, want)
	}
	if e.world.detailCalls != 1 {
		t.Errorf("made %d docking lookups, want 1", e.world.detailCalls)
	}
}

func upwellStructures(n int) []config.Structure {
	var out []config.Structure
	for i := range n {
		out = append(out, config.Structure{ID: sotiyo + int64(i), Name: "Upwell", Kind: config.StructureUpwell})
	}
	return out
}

// accessCounts tallies each docking answer in a list_structures result.
func accessCounts(t *testing.T, raw string) map[string]int {
	t.Helper()
	var out struct {
		Structures []struct {
			Docking []struct{ Access string }
		}
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	counts := map[string]int{}
	for _, s := range out.Structures {
		for _, d := range s.Docking {
			counts[d.Access]++
		}
	}
	return counts
}

// ESI counts every refused lookup against its error limit, so the lookup
// stops after ten.
func TestList_StopsDockingChecksAfterTenRefusals(t *testing.T) {
	e := newEnv(t)
	e.seed(upwellStructures(15)...)
	e.world.clones[pilot] = nil
	got, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	if e.world.detailCalls != 10 {
		t.Errorf("ESI calls = %d, want 10", e.world.detailCalls)
	}
	if counts := accessCounts(t, got); counts["unknown"] != 10 || counts["not_checked"] != 5 || counts["yes"] != 0 {
		t.Errorf("answers = %v, want 10 unknown and 5 not_checked", counts)
	}
	const warning = `"warnings":["stopped checking docking after ESI refused 10 lookups, since each refusal counts against ESI's error limit; the remaining checks are not_checked. Ask the user which character should have access to the structures that matter rather than checking every character again"]`
	if !strings.Contains(got, warning) {
		t.Errorf("result = %s, want it to contain %s", got, warning)
	}
	if !strings.Contains(got, `"detail":"not checked: ESI had already refused 10 docking lookups in this call"`) {
		t.Errorf("result = %s, want the not_checked detail", got)
	}
}

// A character without the scope isn't refused by ESI, so those lookups don't
// count toward the ten.
func TestList_AMissingScopeIsNotADockingRefusal(t *testing.T) {
	e := newEnv(t)
	e.seed(upwellStructures(15)...)
	e.world.clones[pilot] = nil
	missing := &esi.MissingScopeError{CharacterID: pilot, Scope: "esi-universe.read_structures.v1", Group: "structures"}
	e.world.detail = func(int32, int64) (*esiapi.UniverseStructuresStructureIdGet, error) { return nil, missing }
	got, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	if e.world.detailCalls != 15 {
		t.Errorf("ESI calls = %d, want every structure checked (15)", e.world.detailCalls)
	}
	if counts := accessCounts(t, got); counts["unknown"] != 15 || counts["not_checked"] != 0 {
		t.Errorf("answers = %v, want 15 unknown", counts)
	}
	if strings.Contains(got, `"warnings"`) {
		t.Errorf("result = %s, want no warning", got)
	}
	if !strings.Contains(got, `"detail":"character 7 hasn't granted neat the ESI scope esi-universe.read_structures.v1 (scope group \"structures\")`) {
		t.Errorf("result = %s, want the scope message as the detail", got)
	}
}

// Missing scopes are skipped in the count: five of them and then refusals
// make fifteen lookups, ten of them refused.
func TestList_OnlyRefusalsCountTowardTheLimit(t *testing.T) {
	e := newEnv(t)
	e.seed(upwellStructures(20)...)
	e.world.clones[pilot] = nil
	missing := &esi.MissingScopeError{CharacterID: pilot, Scope: "esi-universe.read_structures.v1", Group: "structures"}
	e.world.detail = func(_ int32, id int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		if id < sotiyo+5 {
			return nil, missing
		}
		return nil, errors.New("403 Forbidden")
	}
	got, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	if e.world.detailCalls != 15 {
		t.Errorf("ESI calls = %d, want 15 (five missing scopes and ten refusals)", e.world.detailCalls)
	}
	if counts := accessCounts(t, got); counts["unknown"] != 15 || counts["not_checked"] != 5 {
		t.Errorf("answers = %v, want 15 unknown and 5 not_checked", counts)
	}
}

// A character whose ESI client can't be opened counts as a refused docking
// check and an unread set of jump clones, like any other failure.
func TestList_UnopenableClient(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	e.world.openErr = errors.New("no refresh token")
	got, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"structures":[{"docking":[{"access":"unknown","characterId":7,"characterName":"Test Pilot","detail":"open ESI client to look up structure 1049345291823: no refresh token"}],` +
		`"id":1049345291823,"kind":"upwell","name":"Sotiyo"}],` +
		`"warnings":["couldn't read Test Pilot's jump clones, so their clone bays weren't checked: no refresh token"]}`
	if got != want {
		t.Errorf("result = %s\nwant %s", got, want)
	}
}

func TestList_UnknownCharacterIsNotFound(t *testing.T) {
	e := newEnv(t)
	_, err := e.run("list_structures", `{"characterIds":[42]}`)
	if !errors.Is(err, character.ErrNotFound) {
		t.Fatalf("err = %v, want wrapping character.ErrNotFound", err)
	}
	if want := "check docking for character 42: character not found"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

// A warning built from a missing-scope error is worded for the adapter.
func TestList_WarningFromAMissingScopeIsWordedPerAdapter(t *testing.T) {
	e := newEnv(t)
	e.world.openErr = &esi.MissingScopeError{CharacterID: pilot, Scope: "esi-clones.read_clones.v1", Group: "clones"}
	ctx := operation.WithNames(context.Background(), cliNames{})
	got, err := runWith(t, ctx, e.service(), "list_structures", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "neat add_character") || strings.Contains(got, "call add_character") {
		t.Errorf("result = %s, want the CLI's wording of the missing scope", got)
	}
}

// A docking detail built from a missing-scope error is worded per adapter.
func TestList_DockingDetailIsWordedPerAdapter(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	e.world.clones[pilot] = nil
	missing := &esi.MissingScopeError{CharacterID: pilot, Scope: "esi-universe.read_structures.v1", Group: "structures"}
	e.world.detail = func(int32, int64) (*esiapi.UniverseStructuresStructureIdGet, error) { return nil, missing }
	mcp, err := e.run("list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := operation.WithNames(context.Background(), cliNames{})
	cli, err := runWith(t, ctx, e.service(), "list_structures", `{"characterIds":[7]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mcp, "call add_character with characterId 7") || strings.Contains(mcp, "neat add_character") {
		t.Errorf("MCP detail = %s, want the tool wording", mcp)
	}
	if !strings.Contains(cli, "call neat add_character with --character 7") || strings.Contains(cli, "call add_character") {
		t.Errorf("CLI detail = %s, want the CLI wording", cli)
	}
}

// --- delete_structure ---

func TestDelete_PinsFullOutputAndFailsWhenItIsGone(t *testing.T) {
	e := newEnv(t)
	e.seed(config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell})
	got, err := e.run("delete_structure", `{"id":1049345291823}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"deleted":"Sotiyo"}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if _, ok := e.saved(sotiyo); ok {
		t.Error("the structure is still saved")
	}
	_, err = e.run("delete_structure", `{"id":1049345291823}`)
	if err == nil || err.Error() != "no saved structure with ID 1049345291823" {
		t.Errorf("deleting twice: err = %v", err)
	}
	if !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("deleting twice: err = %v, want bad input", err)
	}
}
