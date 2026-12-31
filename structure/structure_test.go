package structure_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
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

// newService builds a Service whose only logged-in character is 7; the
// openers record what they were asked for.
func newService(fake *fakeESI, names fakeNames) *structure.Service {
	return structure.New(func(_ context.Context, id int32) (*fakeESI, error) {
		fake.openedFor = append(fake.openedFor, id)
		return fake, nil
	}, func() *fakeESI {
		fake.publicOpens++
		return fake
	}, registry{ids: []int32{7}}, names, names)
}

// run calls the named operation the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *structure.Service, tool, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("%s: decoding %s: %v", tool, input, err)
		}
		out, err := op.Run(context.Background(), in)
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
	var got []string
	for _, op := range newService(&fakeESI{}, fakeNames{}).Operations() {
		if op.Kind != operation.Read {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
		got = append(got, op.Name)
	}
	want := []string{
		"get_corporation_skyhook", "get_corporation_sovereignty_hub", "get_corporation_starbase",
		"list_corporation_skyhooks", "list_corporation_sovereignty_hubs", "list_corporation_starbases",
		"list_corporation_structures", "list_raidable_skyhooks",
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
		func() *fakeESI { return &fakeESI{} }, registry{ids: []int32{7}}, fakeNames{}, fakeNames{})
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
