package ship_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
)

const pilot int32 = 7

// registry is a character registry with fixed characters.
type registry struct {
	chars []config.Character
	err   error
}

func (r registry) Load() (config.Config, error) { return config.Config{Characters: r.chars}, r.err }

var onePilot = registry{chars: []config.Character{{ID: pilot, Name: "Hauler"}}}

// esiRecord is what the fake ESI was asked, shared by every client it opens.
type esiRecord struct {
	mu     sync.Mutex
	opened []int32
	skills int
	names  int
}

// fakeESI serves one character's assets, ship names and skills.
type fakeESI struct {
	rec    *esiRecord
	assets []esiapi.CharactersCharacterIdAssetsGetInner
	named  map[int64]string
	skills map[int64]int64
}

func (f fakeESI) Assets(context.Context, int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	return f.assets, 1, nil
}

func (f fakeESI) AssetNames(_ context.Context, ids []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	f.rec.mu.Lock()
	f.rec.names++
	f.rec.mu.Unlock()
	var out []esiapi.CharactersCharacterIdAssetsNamesPostInner
	for _, id := range ids {
		if n, ok := f.named[id]; ok {
			out = append(out, esiapi.CharactersCharacterIdAssetsNamesPostInner{ItemId: id, Name: n})
		}
	}
	return out, nil
}

func (f fakeESI) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	f.rec.mu.Lock()
	f.rec.skills++
	f.rec.mu.Unlock()
	var out esiapi.CharactersSkills
	for id, lvl := range f.skills {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: lvl, TrainedSkillLevel: lvl})
	}
	return &out, nil
}

// countingSDE counts the type-basics reads a call makes, by the IDs asked.
type countingSDE struct {
	*sde.Store
	mu     sync.Mutex
	basics [][]int64
}

func (c *countingSDE) TypeBasics(ctx context.Context, ua string, ids []int64) (map[int64]sde.TypeBasic, error) {
	c.mu.Lock()
	c.basics = append(c.basics, slices.Clone(ids))
	c.mu.Unlock()
	return c.Store.TypeBasics(ctx, ua, ids)
}

// env is a Service over fakes.
type env struct {
	svc *ship.Service
	rec *esiRecord
	sde *countingSDE
}

func item(id, typeID, location int64, flag string, quantity int64, singleton bool) esiapi.CharactersCharacterIdAssetsGetInner {
	return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: location, LocationFlag: flag, LocationType: "station", Quantity: quantity, IsSingleton: singleton}
}

func newEnv(t *testing.T, client fakeESI) env {
	t.Helper()
	rec := &esiRecord{}
	store := &countingSDE{Store: sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))}
	svc := ship.New(func(_ context.Context, id int32) (fakeESI, error) {
		rec.mu.Lock()
		rec.opened = append(rec.opened, id)
		rec.mu.Unlock()
		c := client
		c.rec = rec
		return c, nil
	}, onePilot, store, "test")
	return env{svc, rec, store}
}

// run calls an operation the way an adapter does: decode the JSON input, run,
// encode the output.
func run(t *testing.T, svc *ship.Service, name, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != name {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("decoding %s: %v", input, err)
		}
		out, err := op.Run(context.Background(), in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("encoding output: %v", err)
		}
		return string(raw), nil
	}
	t.Fatalf("service has no %s operation", name)
	return "", nil
}

// An Ark with two Expanded Cargohold IIs, 100 Liquid Ozone in its hold and a
// name its owner gave it; Cynosural Field Theory is not trained.
var ownedArk = fakeESI{
	assets: []esiapi.CharactersCharacterIdAssetsGetInner{
		item(500, 28850, 60003760, "Hangar", 1, true),
		item(501, 1319, 500, "LoSlot0", 1, true),
		item(502, 1319, 500, "LoSlot1", 1, true),
		item(503, 16273, 500, "Cargo", 100, false),
	},
	named:  map[int64]string{500: "Big Box"},
	skills: map[int64]int64{20524: 4},
}

// A cyno Venture: an Expanded Cargohold II, three cargo rigs and an industrial
// cyno generator, with ozone aboard when asked.
func cynoVenture(ozone int64) fakeESI {
	assets := []esiapi.CharactersCharacterIdAssetsGetInner{
		item(600, 32880, 60003760, "Hangar", 1, true),
		item(601, 1319, 600, "LoSlot0", 1, true),
		item(602, 31117, 600, "RigSlot0", 1, true),
		item(603, 31117, 600, "RigSlot1", 1, true),
		item(604, 31117, 600, "RigSlot2", 1, true),
		item(605, 52694, 600, "HiSlot0", 1, true),
	}
	if ozone > 0 {
		assets = append(assets, item(606, 16273, 600, "Cargo", ozone, false))
	}
	return fakeESI{assets: assets, skills: map[int64]int64{21603: 5}}
}

const ventureFit = `"shipType":"Venture","modules":["Expanded Cargohold II","Small Cargohold Optimization I","Small Cargohold Optimization I","Small Cargohold Optimization I"]`

func TestOperations_NameKindAndPlaceholders(t *testing.T) {
	ops := newEnv(t, fakeESI{}).svc.Operations()
	if len(ops) != 2 || ops[0].Name != "estimate_ship_hold" || ops[1].Name != "estimate_cyno" || ops[0].Kind != operation.Read || ops[1].Kind != operation.Read {
		t.Fatalf("operations = %+v, want Read estimate_ship_hold and estimate_cyno", ops)
	}
	// The embedded Spec's fields are the operations' own properties, so the
	// CLI makes them flags, and the item ID's text names the tools that moved
	// through placeholders and the one still in mcp literally.
	for _, op := range ops {
		props := op.InputSchema().Properties
		for _, name := range []string{"shipItemId", "ownerId", "shipType", "modules"} {
			if props[name] == nil {
				t.Errorf("%s has no %s property", op.Name, name)
			}
		}
		want := "an assembled ship the user owns, by item ID (from {{op list_haul_ships}}, {{op list_location_assets}}, {{op list_assets}} or {{op get_logistics_overview}}); its fit and cargo are read from the owner's assets"
		if got := props["shipItemId"].Description; got != want {
			t.Errorf("%s shipItemId = %q, want %q", op.Name, got, want)
		}
		if props["modules"].Items == nil || props["modules"].Items.Type != "string" {
			t.Errorf("%s modules = %+v, want a list of names", op.Name, props["modules"])
		}
	}
}

// arkHold is estimate_ship_hold's answer for ownedArk flown by its owner with
// Spaceship Command-trained cargo skills: the Ark's two Expanded Cargohold IIs
// take its 135,000 m³ to 263,351.25 m³, and the 100 Liquid Ozone aboard use 40.
const arkHold = `{"alignSeconds":54.89725670034767,"cargoFreeM3":263311.24999999994,"cargoUsedM3":40,"holds":[{"baseM3":135000,"fittedM3":263351.24999999994,"hold":"cargo"},{"baseM3":12000,"fittedM3":12000,"hold":"fuel_bay"}],"jumpFuelPerLy":8800,"jumpRangeLy":5,"maxVelocityMPerSecond":58.10430283004435,"modules":["Expanded Cargohold II","Expanded Cargohold II"],"pilot":"Hauler","ship":"Ark","shipName":"Big Box","warpSpeedAuPerSecond":1.5}`

func TestEstimateHold_OwnedArkWithPilotSkills(t *testing.T) {
	e := newEnv(t, ownedArk)
	got, err := run(t, e.svc, "estimate_ship_hold", `{"shipItemId":500,"pilotId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != arkHold {
		t.Errorf("output\n%s\nwant\n%s", got, arkHold)
	}
}

func TestEstimateHold_NamedFitUntrained(t *testing.T) {
	e := newEnv(t, fakeESI{})
	got, err := run(t, e.svc, "estimate_ship_hold", `{`+ventureFit+`}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"alignSeconds":5.988791640037927,"cargoFreeM3":96.95578124999996,"cargoUsedM3":0,"holds":[{"baseM3":50,"fittedM3":96.95578124999996,"hold":"cargo"},{"baseM3":5000,"fittedM3":5000,"hold":"mining_hold"},{"baseM3":10,"fittedM3":10,"hold":"drone_bay"}],"maxVelocityMPerSecond":274.7,"modules":["Expanded Cargohold II","Small Cargohold Optimization I","Small Cargohold Optimization I","Small Cargohold Optimization I"],"ship":"Venture","warpSpeedAuPerSecond":5}`
	if got != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
	if e.rec.skills != 0 || len(e.rec.opened) != 0 {
		t.Errorf("read skills %d times and opened %v, want an untrained pilot to read nothing", e.rec.skills, e.rec.opened)
	}
}

// A jump hull gets its range and fuel from the same math as plan_jump_route,
// with the pilot's jump skills.
func TestEstimateHold_JumpRangeAndFuel(t *testing.T) {
	e := newEnv(t, fakeESI{skills: map[int64]int64{21611: 3, 21610: 4, 29029: 2}})
	got, err := run(t, e.svc, "estimate_ship_hold", `{"shipType":"Ark","pilotId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"alignSeconds":65.19049233166285,"cargoFreeM3":141750,"cargoUsedM3":0,"holds":[{"baseM3":135000,"fittedM3":141750,"hold":"cargo"},{"baseM3":12000,"fittedM3":12000,"hold":"fuel_bay"}],"jumpFuelPerLy":4224,"jumpRangeLy":8,"maxVelocityMPerSecond":84,"modules":[],"pilot":"Hauler","ship":"Ark","warpSpeedAuPerSecond":1.5}`
	if got != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
}

// A charge loaded in a module carries the module's slot flag, but it isn't a
// fitted module.
func TestEstimateHold_LoadedChargeIsNotAModule(t *testing.T) {
	client := ownedArk
	client.assets = append(slices.Clone(ownedArk.assets), item(504, 222, 500, "LoSlot0", 100, false))
	got, err := run(t, newEnv(t, client).svc, "estimate_ship_hold", `{"shipItemId":500,"pilotId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != arkHold {
		t.Errorf("output\n%s\nwant the same as without the charge\n%s", got, arkHold)
	}
}

// With a shipItemId given, shipType and modules are ignored, even ones that
// would fail: no error is added for the conflict.
func TestEstimateHold_ShipItemWinsOverShipTypeAndModules(t *testing.T) {
	got, err := run(t, newEnv(t, ownedArk).svc, "estimate_ship_hold", `{"shipItemId":500,"ownerId":7,"shipType":"Rhea","modules":["Nope"],"pilotId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != arkHold {
		t.Errorf("output\n%s\nwant the owned Ark\n%s", got, arkHold)
	}
}

// The pilot defaults to the owner, whose skills then apply.
func TestEstimateHold_PilotDefaultsToTheOwner(t *testing.T) {
	got, err := run(t, newEnv(t, ownedArk).svc, "estimate_ship_hold", `{"shipItemId":500,"ownerId":7}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != arkHold {
		t.Errorf("output\n%s\nwant\n%s", got, arkHold)
	}
}

func TestEstimateHold_Errors(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		badInput          bool
	}{
		{"unknown module", `{"shipType":"Venture","modules":["Nope"]}`, `estimate ship hold: unknown type "Nope"`, true},
		{"nothing given", `{}`, "estimate ship hold: give shipItemId, or shipType with its modules", true},
		{"item needs an owner", `{"shipItemId":500}`, "estimate ship hold: shipItemId needs ownerId or a pilot: the logged-in character who owns it", true},
		{"unknown owner", `{"shipItemId":500,"ownerId":9}`, "estimate ship hold: character 9: character not found", false},
		{"item not owned", `{"shipItemId":999,"ownerId":7}`, "estimate ship hold: character 7 has no asset with item ID 999", false},
		{"item not a ship", `{"shipItemId":503,"ownerId":7}`, "estimate ship hold: item 503 is a Liquid Ozone, not a ship", false},
		{"unknown pilot", `{"shipType":"Venture","pilotId":9}`, "character 9: character not found", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := run(t, newEnv(t, ownedArk).svc, "estimate_ship_hold", tc.input)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if errors.Is(err, operation.ErrInvalidInput) != tc.badInput {
				t.Errorf("errors.Is(err, ErrInvalidInput) = %v, want %v", !tc.badInput, tc.badInput)
			}
		})
	}
}

func TestEstimateHold_UnopenableClient(t *testing.T) {
	store := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))
	svc := ship.New(func(context.Context, int32) (fakeESI, error) { return fakeESI{}, errors.New("no refresh token") }, onePilot, store, "test")
	_, err := run(t, svc, "estimate_ship_hold", `{"shipItemId":500,"pilotId":7}`)
	if err == nil || err.Error() != "estimate ship hold: read the owner's assets: no refresh token" {
		t.Errorf("err = %v, want the open error", err)
	}
}

// A nil *sde.Store, as the catalog and a machine with no SDE have, answers a
// ship by name with the store's own unavailable error, unchanged.
func TestEstimateHold_NilSDE(t *testing.T) {
	svc := ship.New(func(context.Context, int32) (fakeESI, error) { return fakeESI{}, nil }, onePilot, (*sde.Store)(nil), "test")
	_, err := run(t, svc, "estimate_ship_hold", `{"shipType":"Venture"}`)
	if !errors.Is(err, sde.ErrUnavailable) || err.Error() != "estimate ship hold: "+sde.ErrUnavailable.Error() {
		t.Errorf("err = %v, want the unavailable error under the tool's prefix", err)
	}
}

// The Venture carries one light's fuel per hold, so three lights take three
// loads; Cynosural Field Theory IV and V set the fuel per light.
func TestEstimateCyno_VentureByName(t *testing.T) {
	for _, tc := range []struct {
		name  string
		level int64
		cyno  string
		want  string
	}{
		{"cft4", 4, "industrial", `{"cargoM3":96.95578124999996,"cycleSeconds":600,"fills":3,"fuel":"Liquid Ozone","fuelForLights":720,"fuelM3PerLight":96,"fuelPerLight":240,"fuelSpaceM3":96.95578124999996,"generator":"Industrial Cynosural Field Generator","lights":3,"lightsPerHold":1,"loads":[{"addUnits":240,"beforeLight":1,"fuelAfter":240,"lights":1},{"addUnits":240,"beforeLight":2,"fuelAfter":240,"lights":1},{"addUnits":240,"beforeLight":3,"fuelAfter":240,"lights":1}],"ship":"Venture"}`},
		{"cft5 and the kind in any case", 5, " Industrial ", `{"cargoM3":96.95578124999996,"cycleSeconds":600,"fills":3,"fuel":"Liquid Ozone","fuelForLights":600,"fuelM3PerLight":80,"fuelPerLight":200,"fuelSpaceM3":96.95578124999996,"generator":"Industrial Cynosural Field Generator","lights":3,"lightsPerHold":1,"loads":[{"addUnits":200,"beforeLight":1,"fuelAfter":200,"lights":1},{"addUnits":200,"beforeLight":2,"fuelAfter":200,"lights":1},{"addUnits":200,"beforeLight":3,"fuelAfter":200,"lights":1}],"ship":"Venture"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, fakeESI{skills: map[int64]int64{21603: tc.level}})
			got, err := run(t, e.svc, "estimate_cyno", `{`+ventureFit+`,"lighterId":7,"cyno":"`+tc.cyno+`","lights":3}`)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("output\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// A hull that can't fit the generator says so, and an untrained lighter is
// told the skill it lacks.
func TestEstimateCyno_GeneratorDoesntFitAndMissingSkill(t *testing.T) {
	got, err := run(t, newEnv(t, fakeESI{}).svc, "estimate_cyno", `{"shipType":"Ark","lighterId":7,"cyno":"industrial"}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"cargoM3":141750,"cycleSeconds":600,"fuel":"Liquid Ozone","fuelM3PerLight":320,"fuelPerLight":800,"fuelSpaceM3":141750,"generator":"Industrial Cynosural Field Generator","generatorDoesntFit":true,"lightsPerHold":442,"missingSkills":["Cynosural Field Theory I"],"ship":"Ark"}`
	if got != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
}

// A cyno Venture loaded with its own Liquid Ozone (issue #37): the fuel
// aboard isn't cargo in the way, so a full load still covers a light, and the
// fills start from what's aboard.
func TestEstimateCyno_OwnedVentureCountsFuelAboard(t *testing.T) {
	got, err := run(t, newEnv(t, cynoVenture(242)).svc, "estimate_cyno", `{"shipItemId":600,"lighterId":7,"cyno":"industrial","lights":2}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"cargoM3":0.15578124999994714,"cycleSeconds":600,"fills":1,"fuel":"Liquid Ozone","fuelAboard":242,"fuelForLights":400,"fuelM3PerLight":80,"fuelPerLight":200,"fuelSpaceM3":96.95578124999996,"generator":"Industrial Cynosural Field Generator","lights":2,"lightsAboard":1,"lightsPerHold":1,"loads":[{"addUnits":158,"beforeLight":2,"fuelAfter":200,"lights":1}],"ship":"Venture"}`
	if got != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
}

// An owned cyno Venture with no fuel aboard: two lights at one light per load
// take two fills, the first load included, the same as the hull by name.
func TestEstimateCyno_OwnedEmptyHoldCountsFirstFill(t *testing.T) {
	e := newEnv(t, cynoVenture(0))
	owned, err := run(t, e.svc, "estimate_cyno", `{"shipItemId":600,"lighterId":7,"cyno":"industrial","lights":2}`)
	if err != nil {
		t.Fatal(err)
	}
	named, err := run(t, e.svc, "estimate_cyno", `{`+ventureFit+`,"lighterId":7,"cyno":"industrial","lights":2}`)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"cargoM3":96.95578124999996,"cycleSeconds":600,"fills":2,"fuel":"Liquid Ozone","fuelForLights":400,"fuelM3PerLight":80,"fuelPerLight":200,"fuelSpaceM3":96.95578124999996,"generator":"Industrial Cynosural Field Generator","lights":2,"lightsPerHold":1,"loads":[{"addUnits":200,"beforeLight":1,"fuelAfter":200,"lights":1},{"addUnits":200,"beforeLight":2,"fuelAfter":200,"lights":1}],"ship":"Venture"}`
	if owned != want || named != want {
		t.Errorf("owned\n%s\nnamed\n%s\nwant both\n%s", owned, named, want)
	}
}

func TestEstimateCyno_InputErrors(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"unknown kind", `{"shipType":"Venture","lighterId":7,"cyno":"big"}`, `estimate cyno: cyno must be standard, industrial or covert, not "big"`},
		{"no lighter", `{"shipType":"Venture","lighterId":0,"cyno":"industrial"}`, "estimate cyno: lighterId is required"},
		{"no ship", `{"lighterId":7,"cyno":"industrial"}`, "estimate cyno: give shipItemId, or shipType with its modules"},
		{"unknown module", `{"shipType":"Venture","modules":["Nope"],"lighterId":7,"cyno":"industrial"}`, `estimate cyno: unknown type "Nope"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, fakeESI{})
			_, err := run(t, e.svc, "estimate_cyno", tc.input)
			if err == nil || err.Error() != tc.want || !errors.Is(err, operation.ErrInvalidInput) {
				t.Errorf("err = %v (bad input %v), want bad input saying %q", err, errors.Is(err, operation.ErrInvalidInput), tc.want)
			}
			if len(e.rec.opened) != 0 {
				t.Errorf("opened clients for %v, want none before the input is known good", e.rec.opened)
			}
		})
	}
}

// What a run reads is remembered for that run only: skills are read once in a
// run and again in the next, and no type is asked for twice within a run.
func TestRun_ReadsAreRememberedPerCallNotPerService(t *testing.T) {
	e := newEnv(t, cynoVenture(242))
	const input = `{"shipItemId":600,"lighterId":7,"cyno":"industrial","lights":2}`
	for run1 := 1; run1 <= 2; run1++ {
		before := len(e.sde.basics)
		if _, err := run(t, e.svc, "estimate_cyno", input); err != nil {
			t.Fatal(err)
		}
		if e.rec.skills != run1 {
			t.Errorf("after run %d the skills were read %d times, want %d: once per run", run1, e.rec.skills, run1)
		}
		seen := map[int64]bool{}
		for _, ids := range e.sde.basics[before:] {
			for _, id := range ids {
				if seen[id] {
					t.Errorf("run %d asked for type %d twice", run1, id)
				}
				seen[id] = true
			}
		}
		if !seen[32880] {
			t.Errorf("run %d never asked for the hull's basics: it reused the last run's", run1)
		}
	}
}

// Resolve and Hold are what the haul profile saver builds on: an owned ship's
// hull, and its hold and dogma fit for a pilot.
func TestResolveAndHold(t *testing.T) {
	e := newEnv(t, ownedArk)
	r, err := e.svc.Resolve(context.Background(), ship.Spec{ShipItemID: 500}, pilot)
	if err != nil {
		t.Fatal(err)
	}
	if r.Hull != 28850 || r.HullName != "Ark" || r.ShipName != "Big Box" || !r.Owned || r.CargoM3 != 40 || r.CargoUnits[16273] != 100 || len(r.Modules) != 2 {
		t.Errorf("resolved = %+v", r)
	}
	out, f, err := e.svc.Hold(context.Background(), r, pilot)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(f.ShipAttr(sde.AttrCapacity)-263351.25) > 1e-6 || out.Holds[0].FittedM3 != f.ShipAttr(sde.AttrCapacity) {
		t.Errorf("fit capacity %v, holds %+v, want 263351.25", f.ShipAttr(sde.AttrCapacity), out.Holds)
	}
	if _, err := e.svc.Resolve(context.Background(), ship.Spec{ShipItemID: 500}, 0); err == nil || !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("no owner or pilot: err = %v, want bad input", err)
	}
}
