package haul_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

const (
	jfPilot      int32 = 101 // trained for jump freighters
	carrierPilot int32 = 102
	corpID       int64 = 98000001

	jita    int64 = 30000142
	hakonen int64 = 30001448
	nl6v7   int64 = 30000855
	pfqhk   int64 = 30001324

	jitaStation int64 = 60003760
	keepstar    int64 = 1049345291823 // the structure the Amamake hub is
	isotopes    int64 = 17889
)

// errUnread is what a world's call fails with when a test makes it unreadable.
var errUnread = errors.New("no scope")

// world is ESI as the haul operations read it. A call it doesn't fake panics
// on the nil client.
type world struct {
	*esi.Client
	fail       map[string]bool                                              // calls that fail with errUnread
	unopened   map[int32]bool                                               // characters whose client can't be opened
	noPrice    map[int64]bool                                               // types whose order book can't be read
	skills     map[int32]map[int64]int64                                    // character to skill levels
	assets     map[int32][]esiapi.CharactersCharacterIdAssetsGetInner       // character to assets
	pages      int32                                                        // pages of assets ESI reports; 0 is one
	corpAssets map[int64][]esiapi.CorporationsCorporationIdAssetsGetInner   // corporation to assets
	names      map[int32][]esiapi.CharactersCharacterIdAssetsNamesPostInner // character to its items' names
	opened     []int32                                                      // every client opened, in order
	skillReads []int32                                                      // whose skills were read
	marketRead []int32                                                      // who read a structure's market
	refusal    error                                                        // what a failing call fails with; nil is errUnread
	onOpen     func(id int32)                                               // called as each client is opened
	onOrders   func(typeID int64)                                           // called as an order book is read
}

func (w *world) refused() error {
	if w.refusal != nil {
		return w.refusal
	}
	return errUnread
}

func (w *world) err(call string) error {
	if w.fail[call] {
		return w.refused()
	}
	return nil
}

// member is w read as one character.
type member struct {
	*world
	id int32
}

func (w *world) open(_ context.Context, id int32) (member, error) {
	w.opened = append(w.opened, id)
	if w.onOpen != nil {
		w.onOpen(id)
	}
	if w.unopened[id] {
		return member{}, errors.New("no refresh token")
	}
	return member{w, id}, nil
}

func (m member) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	m.skillReads = append(m.world.skillReads, m.id)
	out := &esiapi.CharactersSkills{}
	for id, lvl := range m.skills[m.id] {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: lvl, TrainedSkillLevel: lvl})
	}
	return out, m.err("skills")
}

func (m member) Assets(context.Context, int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	a, ok := m.assets[m.id]
	if !ok {
		return nil, 0, m.refused()
	}
	return a, max(m.pages, 1), m.err("assets")
}

func (m member) CorporationAssets(_ context.Context, corporation int64, _ int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	return m.corpAssets[corporation], 1, m.err("corporation assets")
}

func (m member) AssetNames(context.Context, []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	return m.names[m.id], m.err("names")
}

func (m member) StructureMarketOrders(context.Context, int64, int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	m.world.marketRead = append(m.world.marketRead, m.id)
	return []esiapi.MarketsStructuresStructureIdGetInner{
		{TypeId: 34, Price: 5, VolumeRemain: 1e12, LocationId: keepstar},
		{TypeId: isotopes, Price: 700, VolumeRemain: 1e12, LocationId: keepstar},
	}, 1, m.err("structure market")
}

func (w *world) MarketOrders(_ context.Context, _ int64, _ string, typeID int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	if w.onOrders != nil {
		w.onOrders(typeID)
	}
	if w.noPrice[typeID] {
		return nil, 0, w.refused()
	}
	price, ok := map[int64]float64{34: 4, 35: 16, isotopes: 590}[typeID]
	if !ok {
		return nil, 1, nil
	}
	return []esiapi.MarketsRegionIdOrdersGetInner{{TypeId: typeID, Price: price, VolumeRemain: 1e12, LocationId: jitaStation}}, 1, nil
}

func (w *world) UniverseSystemKills(context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	return nil, w.err("kills")
}

// fixtureSDE is the shared fixture with a stargate between Jita and Hakonen,
// counting the reads of basic type data. A set typesErr fails TypesByName.
type fixtureSDE struct {
	*sde.Store
	basicsReads [][]int64
	typesErr    error
}

func (f *fixtureSDE) TypesByName(ctx context.Context, ua string, names []string) (map[string]int64, error) {
	if f.typesErr != nil {
		return nil, f.typesErr
	}
	return f.Store.TypesByName(ctx, ua, names)
}

func (f *fixtureSDE) StargateConnections(context.Context, string) ([][2]int64, error) {
	return [][2]int64{{jita, hakonen}, {hakonen, jita}}, nil
}

func (f *fixtureSDE) TypeBasics(ctx context.Context, ua string, ids []int64) (map[int64]sde.TypeBasic, error) {
	f.basicsReads = append(f.basicsReads, ids)
	return f.Store.TypeBasics(ctx, ua, ids)
}

// savedConfig is a real config store in a temp directory, counting the calls
// made to it.
type savedConfig struct {
	*config.Store
	loads, updates int
}

func (s *savedConfig) Load() (config.Config, error) {
	s.loads++
	return s.Store.Load()
}

func (s *savedConfig) Update(change func(*config.Config) error) ([]config.Change, error) {
	s.updates++
	return s.Store.Update(change)
}

// env is the haul operations over a world, the fixture SDE and a saved config.
type env struct {
	world *world
	sde   *fixtureSDE
	store *savedConfig
}

// newEnv saves two logged-in characters, a Nomad's and an Archon's haul
// profile, routes between Jita and PF-QHK and two structures; edit changes
// that before it is stored, and nil leaves it.
func newEnv(t *testing.T, w *world, edit func(*config.Config)) *env {
	t.Helper()
	cfg := config.Config{
		Characters: []config.Character{{ID: jfPilot, Name: "Freighter Pilot"}, {ID: carrierPilot, Name: "Carrier Pilot"}},
		Structures: []config.Structure{
			{ID: keepstar, Name: "Jita Keepstar", Kind: config.StructureUpwell, System: &config.NamedID{ID: jita, Name: "Jita"}, Type: &config.NamedID{ID: 35834, Name: "Keepstar"}},
			{ID: 1049000000001, Name: "NL6V-7 Astrahus", Kind: config.StructureUpwell, System: &config.NamedID{ID: nl6v7, Name: "NL6V-7"}, Type: &config.NamedID{ID: 35832, Name: "Astrahus"}},
		},
		HaulProfiles: []config.HaulProfile{
			{Name: "JF", ShipTypeID: 28846, ShipName: "Nomad", PilotID: int64(jfPilot), HoldM3: 158400, OutboundRoute: "JF out", ReturnRoute: "JF back"},
			{Name: "JF two", ShipTypeID: 28846, ShipName: "Nomad", PilotID: int64(carrierPilot), HoldM3: 100000},
			{Name: "Carrier", ShipTypeID: 23757, ShipName: "Archon", PilotID: int64(carrierPilot), HoldM3: 1000},
		},
		Routes: []config.Route{
			{Name: "JF out", Waypoints: []config.RouteWaypoint{{ID: jita, Name: "Jita"}, {ID: hakonen, Name: "Hakonen"}, {ID: nl6v7, Name: "NL6V-7"}, {ID: pfqhk, Name: "PF-QHK"}}},
			{Name: "JF back", Waypoints: []config.RouteWaypoint{{ID: pfqhk, Name: "PF-QHK"}, {ID: nl6v7, Name: "NL6V-7"}, {ID: hakonen, Name: "Hakonen"}, {ID: jita, Name: "Jita"}}},
		},
	}
	if edit != nil {
		edit(&cfg)
	}
	if w.skills == nil {
		trained := map[int64]int64{21611: 5, 21610: 5, 29029: 4}
		w.skills = map[int32]map[int64]int64{jfPilot: trained, carrierPilot: trained}
	}
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return &env{world: w, store: &savedConfig{Store: store},
		sde: &fixtureSDE{Store: sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))}}
}

// run runs the tool of that name through its operation, as an adapter does,
// with a Service made for the call. The result has its keys sorted.
func (e *env) run(t *testing.T, tool, input string) (string, error) {
	t.Helper()
	return e.runWith(t, context.Background(), tool, input)
}

func (e *env) runWith(t *testing.T, ctx context.Context, tool, input string) (string, error) {
	t.Helper()
	svc := haul.New(e.world.open, func() *world { return e.world }, e.store, universe.NewNamer(e.sde, "test"), e.sde, "test")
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
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		sorted, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(sorted), nil
	}
	t.Fatalf("service has no operation %q", tool)
	return "", nil
}

// saved is the config on disk.
func (e *env) saved(t *testing.T) config.Config {
	t.Helper()
	cfg, err := e.store.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// result runs tool and decodes its answer into T.
func result[T any](t *testing.T, e *env, tool, input string) T {
	t.Helper()
	got, err := e.run(t, tool, input)
	if err != nil {
		t.Fatalf("%s %s: %v", tool, input, err)
	}
	var out T
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// failure is one input a tool refuses or fails on.
type failure struct {
	name, in, want string
	bad            bool // the caller's input is at fault
	world          *world
	edit           func(*config.Config)
}

// checkFailures runs tool for each case and checks the error's full text, and
// that the config is as it was.
func checkFailures(t *testing.T, tool string, cases []failure) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := tc.world
			if w == nil {
				w = &world{}
			}
			e := newEnv(t, w, tc.edit)
			before := e.saved(t)
			_, err := e.run(t, tool, tc.in)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if got := errors.Is(err, operation.ErrInvalidInput); got != tc.bad {
				t.Errorf("bad input = %v, want %v", got, tc.bad)
			}
			if after := e.saved(t); !reflect.DeepEqual(after, before) {
				t.Errorf("config after the failure = %+v, want it unchanged", after)
			}
		})
	}
}

// longFraction matches a number with more than six decimals, whose last
// digits depend on whether the processor fuses multiply and add.
var longFraction = regexp.MustCompile(`\d+\.\d{7,}`)

// rounded is JSON with its long fractions cut to six decimals.
func rounded(t *testing.T, data string) string {
	t.Helper()
	return longFraction.ReplaceAllStringFunc(data, func(s string) string {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return strconv.FormatFloat(f, 'f', 6, 64)
	})
}

func TestOperations_NamesAndKinds(t *testing.T) {
	got := map[string]operation.Kind{}
	for _, op := range haul.New((&world{}).open, func() *world { return nil }, &savedConfig{}, universe.NewNamer(&sde.Store{}, ""), &sde.Store{}, "").Operations() {
		got[op.Name] = op.Kind
	}
	want := map[string]operation.Kind{"plan_haul": operation.Read, "list_haul_ships": operation.Read, "compare_haul_hulls": operation.Read,
		"save_haul_profile": operation.Write, "list_haul_profiles": operation.Read, "delete_haul_profile": operation.Write}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// What the mcp/ handlers plan_haul and save_haul_profile were moved from returned for the same
// inputs, keys sorted.
const (
	wantHaul   = `{"freightPerM3":374.65,"fuelCostPerTrip":59344560,"fuelM3PerTrip":3017.52,"fuelName":"Hydrogen Isotopes","fuelPerTrip":100584,"loads":[{"byDest":{"Home":5000,"PF-QHK":10000},"cargoValue":12000000,"items":[{"dest":"Home","m3":5000,"name":"Pyerite","quantity":500000,"typeId":35},{"dest":"PF-QHK","m3":10000,"name":"Tritanium","quantity":1000000,"typeId":34}],"m3":15000,"multibuy":"Pyerite\t500000\nTritanium\t1000000\nHydrogen Isotopes\t100584","number":1}],"outboundRoute":{"dotlanLinks":[{"label":"Jumps: Jita → PF-QHK","url":"https://evemaps.dotlan.net/jump/Nomad,554/Jita:Hakonen:NL6V-7:PF-QHK"}],"fatigueMinutes":48.719372,"fuel":59025,"gates":0,"highsecGates":0,"jumps":3,"label":"Your route","legs":[{"From":30000142,"FromName":"Jita","Kind":"jump","To":30001448,"ToName":"Hakonen","cooldownMinutes":1.710014,"fatigueAfterMinutes":17.100136,"fromSecurity":{"band":"highsec","color":"#399AEB","display":"0.9","status":0.945913},"fuel":17466,"ly":7.100136,"toSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379}},{"From":30001448,"FromName":"Hakonen","Kind":"jump","To":30000855,"ToName":"NL6V-7","cooldownMinutes":1.713182,"fatigueAfterMinutes":26.366075,"fromSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"fuel":17544,"ly":7.131817,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748}},{"From":30000855,"FromName":"NL6V-7","Kind":"jump","To":30001324,"ToName":"PF-QHK","cooldownMinutes":2.465289,"fatigueAfterMinutes":48.719372,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"fuel":24015,"ly":9.762131,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402}}],"ly":23.994084,"systems":[30000142,30001448,30000855,30001324]},"returnRoute":{"dotlanLinks":[{"label":"Jumps: PF-QHK → Hakonen","url":"https://evemaps.dotlan.net/jump/Nomad,554/PF-QHK:NL6V-7:Hakonen"},{"label":"Gates: Hakonen → Jita","url":"https://evemaps.dotlan.net/route/Hakonen:Jita"}],"fatigueMinutes":30.470509,"fuel":41559,"gates":1,"highsecGates":1,"jumps":2,"label":"Your route","legs":[{"From":30001324,"FromName":"PF-QHK","Kind":"jump","To":30000855,"ToName":"NL6V-7","cooldownMinutes":1.976213,"fatigueAfterMinutes":19.762131,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402},"fuel":24015,"ly":9.762131,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748}},{"From":30000855,"FromName":"NL6V-7","Kind":"jump","To":30001448,"ToName":"Hakonen","cooldownMinutes":1.778592,"fatigueAfterMinutes":30.470509,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"fuel":17544,"ly":7.131817,"toSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379}},{"From":30001448,"FromName":"Hakonen","Kind":"gate","To":30000142,"ToName":"Jita","fromSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"toSecurity":{"band":"highsec","color":"#399AEB","display":"0.9","status":0.945913}}],"ly":16.893948,"systems":[30001324,30000855,30001448,30000142]},"totalM3":15000}`
	wantShared = `{"freightPerM3":459.323220,"fuelCostPerTrip":118689120,"fuelM3PerTrip":6035.04,"fuelName":"Hydrogen Isotopes","fuelPerTrip":100584,"hulls":[{"fuelName":"Hydrogen Isotopes","fuelPerTrip":100584,"haulProfile":"JF","holdM3":158400,"ship":"Nomad"},{"fuelName":"Hydrogen Isotopes","fuelPerTrip":100584,"haulProfile":"JF two","holdM3":100000,"ship":"Nomad"}],"loads":[{"byDest":{"PF-QHK":200000},"byHull":[{"haulProfile":"JF","load":{"byDest":{"PF-QHK":122600.62},"items":[{"dest":"PF-QHK","m3":122600.62,"name":"Tritanium","quantity":12260062,"typeId":34}],"m3":122600.62,"number":1}},{"haulProfile":"JF two","load":{"byDest":{"PF-QHK":77399.38},"items":[{"dest":"PF-QHK","m3":77399.38,"name":"Tritanium","quantity":7739938,"typeId":34}],"m3":77399.38,"number":1}}],"cargoValue":80000000,"items":[{"dest":"PF-QHK","m3":200000,"name":"Tritanium","quantity":20000000,"typeId":34}],"m3":200000,"multibuy":"Tritanium\t20000000\nHydrogen Isotopes\t201168","number":1},{"byDest":{"PF-QHK":200000},"byHull":[{"haulProfile":"JF","load":{"byDest":{"PF-QHK":122600.62},"items":[{"dest":"PF-QHK","m3":122600.62,"name":"Tritanium","quantity":12260062,"typeId":34}],"m3":122600.62,"number":2}},{"haulProfile":"JF two","load":{"byDest":{"PF-QHK":77399.38},"items":[{"dest":"PF-QHK","m3":77399.38,"name":"Tritanium","quantity":7739938,"typeId":34}],"m3":77399.38,"number":2}}],"cargoValue":80000000,"items":[{"dest":"PF-QHK","m3":200000,"name":"Tritanium","quantity":20000000,"typeId":34}],"m3":200000,"multibuy":"Tritanium\t20000000\nHydrogen Isotopes\t201168","number":2}],"outboundRoute":{"dotlanLinks":[{"label":"Jumps: Jita → PF-QHK","url":"https://evemaps.dotlan.net/jump/Nomad,554/Jita:Hakonen:NL6V-7:PF-QHK"}],"fatigueMinutes":48.719372,"fuel":59025,"gates":0,"highsecGates":0,"jumps":3,"label":"Your route","legs":[{"From":30000142,"FromName":"Jita","Kind":"jump","To":30001448,"ToName":"Hakonen","cooldownMinutes":1.710014,"fatigueAfterMinutes":17.100136,"fromSecurity":{"band":"highsec","color":"#399AEB","display":"0.9","status":0.945913},"fuel":17466,"ly":7.100136,"toSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379}},{"From":30001448,"FromName":"Hakonen","Kind":"jump","To":30000855,"ToName":"NL6V-7","cooldownMinutes":1.713182,"fatigueAfterMinutes":26.366075,"fromSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"fuel":17544,"ly":7.131817,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748}},{"From":30000855,"FromName":"NL6V-7","Kind":"jump","To":30001324,"ToName":"PF-QHK","cooldownMinutes":2.465289,"fatigueAfterMinutes":48.719372,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"fuel":24015,"ly":9.762131,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402}}],"ly":23.994084,"systems":[30000142,30001448,30000855,30001324]},"returnRoute":{"dotlanLinks":[{"label":"Jumps: PF-QHK → Hakonen","url":"https://evemaps.dotlan.net/jump/Nomad,554/PF-QHK:NL6V-7:Hakonen"},{"label":"Gates: Hakonen → Jita","url":"https://evemaps.dotlan.net/route/Hakonen:Jita"}],"fatigueMinutes":30.470509,"fuel":41559,"gates":1,"highsecGates":1,"jumps":2,"label":"Your route","legs":[{"From":30001324,"FromName":"PF-QHK","Kind":"jump","To":30000855,"ToName":"NL6V-7","cooldownMinutes":1.976213,"fatigueAfterMinutes":19.762131,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402},"fuel":24015,"ly":9.762131,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748}},{"From":30000855,"FromName":"NL6V-7","Kind":"jump","To":30001448,"ToName":"Hakonen","cooldownMinutes":1.778592,"fatigueAfterMinutes":30.470509,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"fuel":17544,"ly":7.131817,"toSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379}},{"From":30001448,"FromName":"Hakonen","Kind":"gate","To":30000142,"ToName":"Jita","fromSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"toSecurity":{"band":"highsec","color":"#399AEB","display":"0.9","status":0.945913}}],"ly":16.893948,"systems":[30001324,30000855,30001448,30000142]},"sharedCynoTypes":["standard","industrial"],"totalM3":400000}`
	wantSaved  = `{"holdM3":158400,"name":"Main Run","notes":"Only under 300M ISK.","outboundRoute":"Main Run outbound","pilotId":101,"pilotName":"Freighter Pilot","prefs":{"avoidSystems":[30001448],"maxGates":0,"midpoints":[30000855]},"returnRoute":"JF back","shipName":"Nomad","shipTypeId":28846}`
)

// --- plan_haul ---

const trip = `"from":"Jita","to":"PF-QHK","items":[{"name":"Tritanium","quantity":1000000},{"name":"Pyerite","quantity":500000,"dest":"Home"}]`

func TestPlanHaul_PinsFullOutput(t *testing.T) {
	e := newEnv(t, &world{}, nil)
	const in = `{"haulProfile":"jf",` + trip + `}`
	got, err := e.run(t, "plan_haul", in)
	if err != nil {
		t.Fatal(err)
	}
	if rounded(t, got) != wantHaul {
		t.Errorf("result = %s\nwant %s", rounded(t, got), wantHaul)
	}
	reads := len(e.sde.basicsReads)
	again, err := e.run(t, "plan_haul", in)
	if err != nil || again != got {
		t.Errorf("second run = %s, %v, want the same", again, err)
	}
	// What one run reads is remembered for that run only.
	if !slices.Equal(e.world.skillReads, []int32{jfPilot, jfPilot}) || len(e.sde.basicsReads) != 2*reads {
		t.Errorf("two runs read skills of %v and type data %d times, want the pilot's once each and %d", e.world.skillReads, len(e.sde.basicsReads), 2*reads)
	}
}

// Two ships fly the trip together: each load is split between their holds,
// their fuel is one Multibuy line, and every pilot's skills are read once.
func TestPlanHaul_SeveralShipsShareTheTrip(t *testing.T) {
	e := newEnv(t, &world{}, nil)
	got, err := e.run(t, "plan_haul",
		`{"haulProfile":"JF","with":["JF two"],"from":"Jita","to":"PF-QHK","items":[{"name":"Tritanium","quantity":40000000}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if rounded(t, got) != wantShared {
		t.Errorf("result = %s\nwant %s", rounded(t, got), wantShared)
	}
	var out haul.PlanHaulOutput
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Hulls) != 2 || out.Hulls[0].HaulProfile != "JF" || out.Hulls[1].HaulProfile != "JF two" || out.Hulls[1].Ship != "Nomad" || out.Hulls[1].HoldM3 != 100000 {
		t.Fatalf("hulls = %+v, want both Nomads", out.Hulls)
	}
	if !slices.Equal(out.SharedCynoTypes, []string{"standard", "industrial"}) {
		t.Errorf("shared cyno types = %v", out.SharedCynoTypes)
	}
	fuel := out.Hulls[0].FuelPerTrip + out.Hulls[1].FuelPerTrip
	if fuel != 2*out.FuelPerTrip || math.Abs(out.FuelM3PerTrip-float64(fuel)*0.03) > 1e-6 || math.Abs(out.FuelCostTrip-590*float64(fuel)) > 1e-3 ||
		math.Abs(out.FreightPerM3-out.FuelCostTrip/258400) > 1e-9 {
		t.Errorf("fuel %d, %v m³, %v ISK, freight %v, want both ships' together over both holds", fuel, out.FuelM3PerTrip, out.FuelCostTrip, out.FreightPerM3)
	}
	if len(out.Loads) != 2 {
		t.Fatalf("loads = %d, want 2 (400,000 m³ in 258,400)", len(out.Loads))
	}
	for _, l := range out.Loads {
		if len(l.ByHull) != 2 || l.ByHull[0].HaulProfile != "JF" || l.ByHull[0].Load.M3 > 158400+1e-6 || l.ByHull[1].Load.M3 > 100000+1e-6 ||
			math.Abs(l.ByHull[0].Load.M3+l.ByHull[1].Load.M3-l.M3) > 1e-6 {
			t.Errorf("load %d split = %+v, want it all in the two holds", l.Number, l.ByHull)
		}
		if want := "Hydrogen Isotopes\t" + strconv.FormatInt(fuel, 10); strings.Count(l.Multibuy, "Hydrogen Isotopes") != 1 || !strings.Contains(l.Multibuy, want) {
			t.Errorf("load %d multibuy = %q, want one line %q", l.Number, l.Multibuy, want)
		}
	}
	if !slices.Equal(e.world.skillReads, []int32{jfPilot, carrierPilot}) {
		t.Errorf("read the skills of %v, want each pilot's once", e.world.skillReads)
	}
}

// What doesn't stop the trip is a note beside the plan.
func TestPlanHaul_Notes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		in    string
		world *world
		edit  func(*config.Config)
		want  []string
	}{
		{"fuel unpriced", `{"haulProfile":"JF",` + trip + `}`, &world{noPrice: map[int64]bool{isotopes: true}}, nil,
			[]string{"fuel price unavailable, so fuel cost and freight are 0: sell orders for type 17889: page 1: no scope"}},
		{"pinned routes deleted", `{"haulProfile":"JF",` + trip + `}`, &world{}, func(c *config.Config) { c.Routes = nil },
			[]string{`haul profile "JF" pins the route "JF out", which isn't saved any more, so a route was searched instead`,
				`haul profile "JF" pins the route "JF back", which isn't saved any more, so a route was searched instead`}},
		{"pinned routes run the other way", `{"haulProfile":"JF",` + trip + `}`, &world{}, func(c *config.Config) {
			c.HaulProfiles[0].OutboundRoute, c.HaulProfiles[0].ReturnRoute = "JF back", "JF out"
		}, []string{`haul profile "JF"'s pinned outbound route doesn't run from Jita to PF-QHK, so a route was searched instead`,
			`haul profile "JF"'s pinned return route doesn't run from PF-QHK to Jita, so a route was searched instead`}},
		{"another ship's notes are labelled", `{"haulProfile":"JF","with":["JF two"],` + trip + `}`, &world{fail: map[string]bool{"kills": true}}, nil,
			[]string{"recent kills unavailable: no scope", "JF two: recent kills unavailable: no scope"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := result[haul.PlanHaulOutput](t, newEnv(t, tc.world, tc.edit), "plan_haul", tc.in)
			if !slices.Equal(out.Notes, tc.want) {
				t.Errorf("notes = %q, want %q", out.Notes, tc.want)
			}
			if len(out.Loads) != 1 || len(out.Route.Systems) == 0 || out.ReturnRoute == nil {
				t.Errorf("out = %+v, want one load and both routes", out)
			}
		})
	}
}

// A way back that can't be flown is a note too, and the trip's fuel is the way
// there only.
func TestPlanHaul_NoReturnRouteIsANote(t *testing.T) {
	out := result[haul.PlanHaulOutput](t, newEnv(t, &world{}, func(c *config.Config) {
		c.Routes[1].Waypoints = []config.RouteWaypoint{{ID: pfqhk}, {ID: jita}}
	}), "plan_haul", `{"haulProfile":"JF",`+trip+`}`)
	if out.ReturnRoute != nil || out.FuelPerTrip != out.Route.Fuel || len(out.Notes) != 1 || !strings.HasPrefix(out.Notes[0], "no return route found: ") {
		t.Errorf("return %+v, fuel %d of %d, notes %q, want no way back", out.ReturnRoute, out.FuelPerTrip, out.Route.Fuel, out.Notes)
	}
}

// A structure hub's market is read through the character it remembers, and
// never by trying characters when it remembers none.
func TestPlanHaul_ReadsAStructureHubOnlyThroughItsCharacter(t *testing.T) {
	remember := func(c *config.Config) {
		c.HubProfiles = []config.HubProfile{{Name: "Keepstar", Kind: config.HubStructure, StationID: keepstar, ReadVia: &config.NamedID{ID: int64(carrierPilot)}}}
	}
	const in = `{"haulProfile":"JF","hub":"Keepstar",` + `"from":"Jita","to":"PF-QHK","items":[{"name":"Tritanium","quantity":10}]}`
	e := newEnv(t, &world{}, remember)
	out := result[haul.PlanHaulOutput](t, e, "plan_haul", in)
	if out.Loads[0].CargoValue != 50 || out.FuelCostTrip != 700*float64(out.FuelPerTrip) {
		t.Errorf("cargo %v, fuel %v, want the Keepstar's prices", out.Loads[0].CargoValue, out.FuelCostTrip)
	}
	for _, id := range e.world.marketRead {
		if id != carrierPilot {
			t.Errorf("market read through %v, want only %d", e.world.marketRead, carrierPilot)
		}
	}

	e = newEnv(t, &world{}, func(c *config.Config) { remember(c); c.HubProfiles[0].ReadVia = nil })
	if _, err := e.run(t, "plan_haul", in); err == nil || !strings.Contains(err.Error(), "can only be read through a character with docking access") {
		t.Errorf("err = %v, want a character asked for", err)
	}
	if len(e.world.opened) != 0 || len(e.world.marketRead) != 0 {
		t.Errorf("opened %v, read the market through %v, want nobody tried", e.world.opened, e.world.marketRead)
	}
}

func TestPlanHaul_Errors(t *testing.T) {
	checkFailures(t, "plan_haul", []failure{
		{"unknown profile", `{"haulProfile":"Nope",` + trip + `}`, `no haul profile named "Nope"`, true, nil, nil},
		{"unknown second profile", `{"haulProfile":"JF","with":["Nope"],` + trip + `}`, `no haul profile named "Nope"`, true, nil, nil},
		{"one pilot, two ships", `{"haulProfile":"JF two","with":["Carrier"],` + trip + `}`, `haul profiles "JF two" and "Carrier" have the same pilot, who can't fly two ships at once`, true, nil, nil},
		{"unknown hub", `{"haulProfile":"JF","hub":"Nope",` + trip + `}`, `no hub profile named "Nope"`, true, nil, nil},
		{"unknown system", `{"haulProfile":"JF","from":"Nowhere","to":"PF-QHK","items":[]}`, `unknown system "Nowhere"`, true, nil, nil},
		{"unknown item", `{"haulProfile":"JF","from":"Jita","to":"PF-QHK","items":[{"name":"Unobtainium","quantity":1}]}`, `unknown item "Unobtainium"`, true, nil, nil},
		{"cargo unpriced", `{"haulProfile":"JF",` + trip + `}`, "sell orders for type 34: page 1: no scope", false, &world{noPrice: map[int64]bool{34: true}}, nil},
		{"pilot not logged in", `{"haulProfile":"JF",` + trip + `}`, "outbound route: character 101: character not found", false, nil, func(c *config.Config) { c.Characters = c.Characters[1:] }},
		{"pilot's client won't open", `{"haulProfile":"JF",` + trip + `}`, "outbound route: read skills: no refresh token", false, &world{unopened: map[int32]bool{jfPilot: true}}, nil},
		{"skills unread", `{"haulProfile":"JF",` + trip + `}`, "outbound route: skills of 101: no scope", false, &world{fail: map[string]bool{"skills": true}}, nil},
	})
}

// Every other ship has to manage the first one's route: a carrier can't jump
// out of highsec Jita.
func TestPlanHaul_AnotherShipThatCantFlyTheRoute(t *testing.T) {
	_, err := newEnv(t, &world{}, nil).run(t, "plan_haul", `{"haulProfile":"JF","with":["Carrier"],`+trip+`}`)
	if err == nil || !strings.HasPrefix(err.Error(), "Carrier can't fly the same outbound route: ") {
		t.Errorf("err = %v, want the carrier refused", err)
	}
}

func TestPortionFor_KeepsOnlyOreInWholePortions(t *testing.T) {
	for _, tc := range []struct {
		name string
		b    sde.TypeBasic
		want int64
	}{
		{"ore", sde.TypeBasic{CategoryID: 25, PortionSize: 100}, 100},
		{"ore in ones", sde.TypeBasic{CategoryID: 25, PortionSize: 1}, 1},
		{"ammunition", sde.TypeBasic{CategoryID: 8, PortionSize: 100}, 1},
	} {
		if got := haul.PortionFor(tc.b); got != tc.want {
			t.Errorf("%s: portion = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// --- haul profiles ---

// A profile saved again keeps its capitalization and the notes left out, and
// its pinned route keeps the class and notes the user gave it.
func TestSaveHaulProfile_PinsRoutesAndKeepsWhatIsLeftOut(t *testing.T) {
	e := newEnv(t, &world{}, func(c *config.Config) {
		c.Routes = append(c.Routes, config.Route{Name: "Main Run outbound", ShipClass: "jump_freighter", Notes: "quiet"})
	})
	got, err := e.run(t, "save_haul_profile", `{"name":" Main Run ","ship":"Nomad","pilotId":101,"holdM3":158400,"outbound":["Jita","Hakonen","NL6V-7","PF-QHK"],"returnRoute":"jf BACK",`+
		`"prefs":{"midpoints":["NL6V-7"],"avoidSystems":["Hakonen"],"maxGates":0},"notes":" Only under 300M ISK. "}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != wantSaved {
		t.Errorf("result = %s\nwant %s", got, wantSaved)
	}
	if e.store.updates != 1 || e.store.loads != 0 {
		t.Errorf("%d updates and %d loads, want one update and nothing loaded outside it", e.store.updates, e.store.loads)
	}
	r, _ := e.saved(t).Route("Main Run outbound")
	if !slices.Equal(r.SystemIDs(), []int64{jita, hakonen, nl6v7, pfqhk}) || r.ShipClass != "jump_freighter" || r.Notes != "quiet" {
		t.Errorf("pinned route = %+v, want the systems with the class and notes it had", r)
	}

	prof := result[config.HaulProfile](t, e, "save_haul_profile", `{"name":"main RUN","ship":"Nomad","pilotId":101,"holdM3":160000,"outboundRoute":"Main Run outbound","prefs":{}}`)
	want := config.HaulProfile{Name: "Main Run", ShipTypeID: 28846, ShipName: "Nomad", PilotID: 101, PilotName: "Freighter Pilot", HoldM3: 160000, OutboundRoute: "Main Run outbound", Notes: "Only under 300M ISK."}
	if !reflect.DeepEqual(prof, want) {
		t.Errorf("saved again = %+v, want %+v (no gate limit, not a limit of 0)", prof, want)
	}
	if saved, _ := e.saved(t).HaulProfile("Main Run"); !reflect.DeepEqual(saved, want) {
		t.Errorf("on disk = %+v, want %+v", saved, want)
	}
	if cleared := result[config.HaulProfile](t, e, "save_haul_profile", `{"name":"Main Run","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{},"notes":""}`); cleared.Notes != "" {
		t.Errorf("notes = %q, want them cleared", cleared.Notes)
	}
}

// ark is an Ark with two Expanded Cargohold IIs in Jita.
func ark(w *world) *world {
	asset := func(id, typeID, loc int64, flag string) esiapi.CharactersCharacterIdAssetsGetInner {
		return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: loc, LocationType: "item", LocationFlag: flag, Quantity: 1, IsSingleton: true}
	}
	w.assets = map[int32][]esiapi.CharactersCharacterIdAssetsGetInner{
		jfPilot: {asset(500, 28850, jitaStation, "Hangar"), asset(501, 1319, 500, "LoSlot0"), asset(502, 1319, 500, "LoSlot1")}}
	w.skills = map[int32]map[int64]int64{jfPilot: {20524: 4}, carrierPilot: {20524: 3}}
	return w
}

// The hold comes from the ship's real fit and the pilot's skills, and an owner
// other than the pilot can be named.
func TestSaveHaulProfile_HoldFromTheShipItself(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     float64
	}{
		{"pilot's own ship", `"pilotId":101,"shipItemId":500`, 263351.25},
		{"hull named in another case", `"ship":"ark","pilotId":101,"shipItemId":500`, 263351.25},
		{"someone else's ship, a less trained pilot", `"ship":"Ark","pilotId":102,"shipItemId":500,"shipOwnerId":101`, 252378.28125},
		{"hold given too", `"ship":"Ark","pilotId":101,"shipItemId":500,"holdM3":1000`, 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.in, `"ship":`) {
				tc.in = `"ship":"",` + tc.in
			}
			prof := result[config.HaulProfile](t, newEnv(t, ark(&world{}), nil), "save_haul_profile", `{"name":"Ark run",`+tc.in+`,"prefs":{}}`)
			if prof.ShipTypeID != 28850 || prof.ShipName != "Ark" || math.Abs(prof.HoldM3-tc.want) > 1e-6 {
				t.Errorf("profile = %+v, want an Ark holding %v m³", prof, tc.want)
			}
		})
	}
}

func TestSaveHaulProfile_Errors(t *testing.T) {
	nomad := func(rest string) string {
		return `{"name":"X","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{}` + rest + `}`
	}
	checkFailures(t, "save_haul_profile", []failure{
		{"no name", `{"name":" ","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{}}`, "save haul profile: name is required", true, nil, nil},
		{"no hold", `{"name":"X","ship":"Nomad","pilotId":101,"prefs":{}}`, "save haul profile: give ship and holdM3, or shipItemId for neat to work them out", true, nil, nil},
		{"unknown hull", `{"name":"X","ship":"Nomda","pilotId":101,"holdM3":1,"prefs":{}}`, `save haul profile: unknown ship "Nomda"`, true, nil, nil},
		{"hull isn't the item's", `{"name":"X","ship":"Rhea","pilotId":101,"shipItemId":500,"prefs":{}}`, `save haul profile: ship "Rhea" doesn't match shipItemId 500, which is a Ark`, true, ark(&world{}), nil},
		{"no such item", `{"name":"X","ship":"Ark","pilotId":101,"shipItemId":9,"prefs":{}}`, "save haul profile: character 101 has no asset with item ID 9", false, ark(&world{}), nil},
		{"bad prefs", `{"name":"X","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{"maxGates":-1}}`, "save haul profile: maxGates must be 0 (no gates) or more, or omitted for no limit, not -1", true, nil, nil},
		{"unknown pinned system", nomad(`,"outbound":["Jita","Nowhere"]`), `save haul profile: unknown system "Nowhere"`, true, nil, nil},
		{"one pinned system", nomad(`,"return":["Jita"]`), `save haul profile: route "X return" needs at least two systems`, true, nil, nil},
		{"systems and a route", nomad(`,"outbound":["Jita","Hakonen"],"outboundRoute":"JF out"`), "save haul profile: give outbound systems or a saved outbound route by name, not both", true, nil, nil},
		{"unknown route", nomad(`,"returnRoute":"Nope"`), `save haul profile: no saved route named "Nope"; save it with save_route first`, true, nil, nil},
		// The outbound route is good, but nothing is saved when the return isn't.
		{"second route unknown", nomad(`,"outbound":["Jita","Hakonen"],"returnRoute":"Nope"`), `save haul profile: no saved route named "Nope"; save it with save_route first`, true, nil, nil},
	})
}

// Input wrong on its face never takes the config lock; a pinned route is
// resolved inside it, in the one Update.
func TestSaveHaulProfile_WhatIsCheckedUnderTheLock(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want int
	}{
		"bad prefs":             {`{"name":"X","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{"avoidSystems":["Nowhere"]}}`, 0},
		"unknown pinned system": {`{"name":"X","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{},"outbound":["Jita","Nowhere"]}`, 1},
	} {
		e := newEnv(t, &world{}, nil)
		if _, err := e.run(t, "save_haul_profile", tc.in); err == nil || e.store.updates != tc.want {
			t.Errorf("%s: err = %v after %d updates, want an error after %d", name, err, e.store.updates, tc.want)
		}
	}
}

// A process's first SDE read may wait minutes for another process's sync, so
// one is always made before the config lock is taken: the pinned routes' reads
// inside it then find the SDE synced.
func TestSaveHaulProfile_ReadsTheSDEBeforeTheLock(t *testing.T) {
	e := newEnv(t, &world{}, nil)
	e.sde.typesErr = errors.New("sde not ready")
	_, err := e.run(t, "save_haul_profile", `{"name":"X","ship":"Nomad","pilotId":101,"holdM3":1,"prefs":{},"outbound":["Jita","Hakonen"]}`)
	if !errors.Is(err, e.sde.typesErr) || e.store.updates != 0 {
		t.Errorf("err = %v after %d updates, want %v after none", err, e.store.updates, e.sde.typesErr)
	}
}

func TestListHaulProfiles(t *testing.T) {
	e := newEnv(t, &world{}, func(c *config.Config) { c.HaulProfiles = c.HaulProfiles[:1] })
	const want = `{"profiles":[{"holdM3":158400,"name":"JF","outboundRoute":"JF out","pilotId":101,"prefs":{},"returnRoute":"JF back","shipName":"Nomad","shipTypeId":28846}]}`
	if got, err := e.run(t, "list_haul_profiles", `{}`); err != nil || got != want {
		t.Errorf("result = %s, %v\nwant %s", got, err, want)
	}
	e = newEnv(t, &world{}, func(c *config.Config) { c.HaulProfiles = nil })
	if got, err := e.run(t, "list_haul_profiles", `{}`); err != nil || got != `{"profiles":null}` {
		t.Errorf("with none saved = %s, %v, want null as it has always been", got, err)
	}
}

// Whether the profile exists is found out inside the one Update.
func TestDeleteHaulProfile(t *testing.T) {
	e := newEnv(t, &world{}, nil)
	if got, err := e.run(t, "delete_haul_profile", `{"name":"jf"}`); err != nil || got != `{"deleted":"jf"}` {
		t.Errorf("result = %s, %v", got, err)
	}
	cfg := e.saved(t)
	if _, ok := cfg.HaulProfile("JF"); ok || len(cfg.HaulProfiles) != 2 || len(cfg.Routes) != 2 {
		t.Errorf("config = %+v, want only the profile gone", cfg)
	}
	_, err := e.run(t, "delete_haul_profile", `{"name":"jf"}`)
	if err == nil || !strings.Contains(err.Error(), `"jf"`) || !errors.Is(err, operation.ErrInvalidInput) || e.store.updates != 2 {
		t.Errorf("deleting it again: err = %v after %d updates, want bad input from inside the second", err, e.store.updates)
	}
}

// cliNames words operations as a command line would.
type cliNames struct{}

func (cliNames) Op(name string) string        { return "neat " + name }
func (cliNames) Input(_, field string) string { return "--" + field }

// A fuel price that needs a scope not granted names the adapter's own command,
// for the first ship and the others.
func TestPlanHaul_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	w := &world{noPrice: map[int64]bool{isotopes: true}, refusal: &esi.MissingScopeError{CharacterID: jfPilot, Scope: "esi-markets.structure_markets.v1", Group: "market"}}
	ctx := operation.WithNames(context.Background(), cliNames{})
	got, err := newEnv(t, w, nil).runWith(t, ctx, "plan_haul", `{"haulProfile":"JF","with":["JF two"],`+trip+`}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "call neat add_character") != 2 || strings.Contains(got, "call add_character") {
		t.Errorf("result = %s, want both notes to name the adapter's command", got)
	}
}

// Interrupted while pricing fuel, it fails instead of returning a free trip.
func TestPlanHaul_CancelledIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &world{noPrice: map[int64]bool{isotopes: true}, onOrders: func(typeID int64) {
		if typeID == isotopes {
			cancel()
		}
	}}
	if got, err := newEnv(t, w, nil).runWith(t, ctx, "plan_haul", `{"haulProfile":"JF",`+trip+`}`); !errors.Is(err, context.Canceled) {
		t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
	}
}
