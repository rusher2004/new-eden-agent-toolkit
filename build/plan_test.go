package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
)

// The public reads route planning makes: empty space, nobody hostile.
func (w *world) SovereigntySystems(context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error) {
	return nil, w.call("sovereignty")
}

func (w *world) Incursions(context.Context) ([]esiapi.IncursionsGetInner, error) {
	return nil, w.call("incursions")
}

func (w *world) UniverseSystemKills(context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	return nil, w.call("kills")
}

func (w *world) CharacterAffiliations(_ context.Context, ids []int64) ([]esiapi.CharactersAffiliationPostInner, error) {
	return []esiapi.CharactersAffiliationPostInner{{CharacterId: ids[0], CorporationId: corp}}, w.call("affiliations")
}

func (m member) CharacterContacts(context.Context, int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	return nil, 1, m.call("character contacts")
}

func (m member) CorporationContacts(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	return nil, 1, m.call("corporation contacts")
}

// planEnv is an env whose corporation owns one free 10-run Capital Siege Array
// copy, everything it takes is on sale at Jita, and a Nomad with a pinned route
// to the Sotiyo is saved as a haul profile.
func planEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	maps.Copy(e.world.skills[pilot], map[int64]int64{21611: 5, 21610: 5, 29029: 4})
	e.world.book = map[int64]float64{34: 4, 35: 16, 36: 55, 37: 206, 38: 780, 39: 1079, 40: 2094, 2876: 2.14e6, 57457: 3466, 62555: 2000, 17889: 590, 21039: 11.88e6,
		57453: 100, 57454: 200, 57455: 300}
	e.world.corpBlueprints = map[int32][]esiapi.CorporationsCorporationIdBlueprintsGetInner{
		1: {{ItemId: 1, TypeId: siegeBlueprint, MaterialEfficiency: 10, TimeEfficiency: 20, Runs: 10, Quantity: -2, LocationId: 99, LocationFlag: "CorpSAG6"}},
	}
	e.store.edit(t, func(cfg *config.Config) {
		cfg.UpsertRoute(config.Route{Name: "JF Nomad outbound", Waypoints: []config.RouteWaypoint{{ID: 30000142}, {ID: 30001448}, {ID: 30000855}, {ID: pfqhk}}})
		cfg.UpsertHaulProfile(config.HaulProfile{Name: "JF Nomad", ShipTypeID: 28846, PilotID: int64(pilot), HoldM3: 158400, OutboundRoute: "JF Nomad outbound"})
	})
	return e
}

// plansDir is where plan_build saves, beside the config file.
func (e *env) plansDir() string { return filepath.Join(filepath.Dir(e.store.Path()), "plans") }

// siege is a plan_build call for the corporation's Capital Siege Array.
func siege(rest string) string {
	return `{"characterId":90000001,"corporationId":98000001,"product":"Capital Siege Array","facility":"Home Sotiyo"` + rest + `}`
}

func decodePlan(t *testing.T, data string) build.PlanBuildOutput {
	t.Helper()
	var out build.PlanBuildOutput
	if err := json.Unmarshal([]byte(data), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *env) plan(t *testing.T, input string) build.PlanBuildOutput {
	t.Helper()
	got, err := e.run(t, "plan_build", input)
	if err != nil {
		t.Fatalf("plan_build %s: %v", input, err)
	}
	return decodePlan(t, got)
}

// --- plan_build ---

func TestPlan_EndToEnd(t *testing.T) {
	e := planEnv(t)
	out := decodePlan(t, e.matches(t, "plan_build", siege(`,"refineFacility":"Home Tatara","haulProfile":"JF Nomad","useCompressedOre":true,"ignoreStock":true`), "plan_end_to_end"))
	if out.Units != 10 {
		t.Errorf("units = %d, want 10 (one 10-run copy)", out.Units)
	}
	if out.OreMix == nil || len(out.OreMix.Ores) == 0 || out.OreMix.Ores[0].Name != "Compressed Gneiss IV-Grade" {
		t.Fatalf("ore mix = %+v", out.OreMix)
	}
	if out.ShuttleM3 <= 0 {
		t.Error("no refined-mineral shuttle volume reported")
	}
	if out.Haul == nil || len(out.Haul.Loads) == 0 || !strings.Contains(out.Haul.Loads[0].Multibuy, "Hydrogen Isotopes\t") {
		t.Fatalf("haul = %+v", out.Haul)
	}
	if got := out.Haul.Route.Links[0].URL; got != "https://evemaps.dotlan.net/jump/Nomad,554/Jita:Hakonen:NL6V-7:PF-QHK" {
		t.Errorf("route link = %s", got)
	}
	if out.Haul.Route.Fuel != 59025 {
		t.Errorf("outbound fuel = %d, want dotlan's 59,025", out.Haul.Route.Fuel)
	}
	byDest := out.Haul.Loads[0].ByDest
	if byDest["Home Tatara"] == 0 || byDest["Home Sotiyo"] == 0 {
		t.Errorf("load drop-offs = %v", byDest)
	}
	if len(out.BuildVsBuy) != 0 {
		t.Errorf("the final product shouldn't appear in build vs buy: %+v", out.BuildVsBuy)
	}
	if out.TotalCost <= 0 || out.PerUnit <= 0 || !strings.Contains(out.Multibuy, "Wetware Mainframe\t10") {
		t.Errorf("cost %v per unit %v multibuy %q", out.TotalCost, out.PerUnit, out.Multibuy)
	}
	if _, err := os.Stat(out.PlanPath); err != nil {
		t.Errorf("plan not saved: %v", err)
	}
}

func TestPlan_QuantityStillUsesOwnedCopies(t *testing.T) {
	e := planEnv(t)
	out := decodePlan(t, e.matches(t, "plan_build", siege(`,"quantity":4,"ignoreStock":true`), "plan_quantity"))
	if out.Units != 4 {
		t.Errorf("units = %d, want 4 built from the owned 10-run copy", out.Units)
	}
	for _, d := range out.Decisions {
		if d.Name == "Capital Siege Array" && d.Bought != 0 {
			t.Errorf("bought %d of the product instead of building it", d.Bought)
		}
	}
}

// Without a quantity, a plan runs the free copies of the product: all of them
// or those named, never one that is in a job.
func TestPlan_ChoosesTheCopies(t *testing.T) {
	e := planEnv(t)
	ownedByCorp(e.world) // 11 (10 runs) and 15 (4) are free, 12, 13 and 14 are in jobs
	for in, want := range map[string]int64{"": 14, `,"blueprintItemIds":[15]`: 4, `,"blueprintItemIds":[12,15]`: 4} {
		if got := e.plan(t, siege(`,"ignoreStock":true`+in)).Units; got != want {
			t.Errorf("units with %q = %d, want %d", in, got, want)
		}
	}
	e.fails(t, "plan_build", siege(`,"ignoreStock":true,"blueprintItemIds":[12]`), `plan build: no free copies of the Capital Siege Array blueprint found; pass quantity to plan from an original or without owned blueprints`, true)
}

func TestPlan_NoCopiesNeedsQuantity(t *testing.T) {
	e := planEnv(t)
	e.world.corpBlueprints = nil
	e.fails(t, "plan_build", siege(`,"ignoreStock":true`), `plan build: no free copies of the Capital Siege Array blueprint found; pass quantity to plan from an original or without owned blueprints`, true)
	// A quantity with no blueprint at all buys the product.
	out := e.plan(t, siege(`,"ignoreStock":true,"quantity":2`))
	if len(out.Jobs) != 0 || len(out.Shopping) != 1 || out.Shopping[0].Quantity != 2 {
		t.Errorf("jobs %+v, shopping %+v, want the 2 units bought", out.Jobs, out.Shopping)
	}
}

// reactionBlueprint gives the character a formula for the Reinforced Carbon
// Fiber the Siege Array takes, and an original of the Siege Array.
func reactionBlueprint(w *world) {
	w.blueprints = map[int32][]esiapi.CharactersCharacterIdBlueprintsGetInner{1: {
		{ItemId: 1, TypeId: siegeBlueprint, Quantity: -1, Runs: -1, MaterialEfficiency: 10, TimeEfficiency: 20, LocationId: jitaStation},
		{ItemId: 2, TypeId: 57493, Quantity: -1, Runs: -1, LocationId: jitaStation},
	}}
}

// An intermediate whose static data can't be read, even just once as its
// facility bonuses are worked out, fails the plan and saves none: without the
// bonuses its materials would be wrong, and nothing would say so.
func TestPlan_UnreadFacilityBonusesAreAnError(t *testing.T) {
	e := planEnv(t)
	reactionBlueprint(e.world)
	e.world.failOnce = map[string]bool{"type 57457": true}
	e.fails(t, "plan_build", `{"characterId":90000001,"product":"Capital Siege Array","facility":"Home Sotiyo","reactionFacility":"Home Tatara","ignoreStock":true,"quantity":4}`,
		"plan build: facility bonuses for type 57457: no scope", false)
	if _, err := os.Stat(e.plansDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the plans directory: %v, want none after a failed plan", err)
	}
}

// An intermediate someone can build is built, compared with buying it, and run
// in the reaction facility when one is named.
func TestPlan_BuildVersusBuy(t *testing.T) {
	const in = `{"characterId":90000001,"product":"Capital Siege Array","facility":"Home Sotiyo","ignoreStock":true,"quantity":4`
	e := planEnv(t)
	reactionBlueprint(e.world)
	hours := func(out build.PlanBuildOutput) float64 {
		for _, j := range out.Jobs {
			if j.Product == "Reinforced Carbon Fiber" {
				return j.HoursPerJob
			}
		}
		t.Fatalf("no reaction job in %+v", out.Jobs)
		return 0
	}
	there := decodePlan(t, e.matches(t, "plan_build", in+`,"reactionFacility":"Home Tatara"}`, "plan_reaction"))
	if len(there.BuildVsBuy) != 1 || there.BuildVsBuy[0].Name != "Reinforced Carbon Fiber" {
		t.Errorf("build vs buy = %+v, want the one intermediate", there.BuildVsBuy)
	}
	// The Tatara reacts in 0.75 of the time the Sotiyo, with no bonus, does.
	here := e.plan(t, in+`}`)
	if ratio := hours(there) / hours(here); ratio < 0.7499 || ratio > 0.7501 {
		t.Errorf("the reaction takes %v of the time at the Tatara, want 0.75", ratio)
	}
	// The caller's decision wins over the default, and is said to be theirs.
	bought := decodePlan(t, e.matches(t, "plan_build", in+`,"reactionFacility":"Home Tatara","decisions":{"Reinforced Carbon Fiber":"buy"}}`, "plan_decided"))
	for _, d := range bought.Decisions {
		if d.Name == "Reinforced Carbon Fiber" && (d.Decision != industry.DecideBuy || d.Reason != "your choice" || d.Built != 0) {
			t.Errorf("decision = %+v, want it bought by the caller's choice", d)
		}
	}
	// A builder without the skills doesn't get the job; one of two with them does.
	for builders, want := range map[string]string{`[90000002]`: industry.DecideBuy, `[90000002,90000001]`: industry.DecideBuild} {
		for _, d := range e.plan(t, in+`,"builderIds":`+builders+`}`).Decisions {
			if d.Name == "Reinforced Carbon Fiber" && d.Decision != want {
				t.Errorf("with builders %s: %+v, want %s", builders, d, want)
			}
		}
	}
}

// Stock is what is where the job is installed, or where the caller says, and
// in the division they name.
func TestPlan_UsesStock(t *testing.T) {
	e := planEnv(t)
	ownedByCorp(e.world)
	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.StationID = jitaStation
		cfg.UpsertFacilityProfile(p)
	})
	e.matches(t, "plan_build", siege(`,"quantity":1`), "plan_stock")
	for in, want := range map[string]int64{
		"":                                 147,
		`,"stockDivision":"CorpSAG3"`:      140,
		`,"stockLocationId":1022167642188`: 5,
		`,"stockLocationId":5`:             0,
	} {
		var got int64
		for _, s := range e.plan(t, siege(`,"quantity":1`+in)).StockUsed {
			if s.Name == "Tritanium" {
				got = s.Quantity
			}
		}
		if got != want {
			t.Errorf("Tritanium from stock with %q = %d, want %d", in, got, want)
		}
	}
	// Ignoring stock, or having nowhere to look, reads no assets.
	reads := e.world.reads("corporation assets")
	if out := e.plan(t, siege(`,"quantity":1,"ignoreStock":true`)); len(out.StockUsed) != 0 {
		t.Errorf("used stock %+v while ignoring it", out.StockUsed)
	}
	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.StationID = 0
		cfg.UpsertFacilityProfile(p)
	})
	e.plan(t, siege(`,"quantity":1`))
	if e.world.reads("corporation assets") != reads {
		t.Error("read the assets with no stock to look for")
	}
}

// A flat freight rate is charged on what is bought, what the hub can't supply
// is a warning, and a calibrated facility charges its own fee rate.
func TestPlan_FreightShortfallAndCalibratedFees(t *testing.T) {
	e := planEnv(t)
	e.world.scarce = map[int64]int64{2876: 3}
	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.Calibration = &config.Calibration{FeeRate: 0.5, FromJobID: 1}
		cfg.UpsertFacilityProfile(p)
	})
	out := decodePlan(t, e.matches(t, "plan_build", siege(`,"ignoreStock":true,"freightPerM3":1000`), "plan_freight"))
	const want = "Wetware Mainframe: Jita IV - Moon 4 - Caldari Navy Assembly Plant sells only 3 of the 10 needed; the total cost leaves out the 7 it can't supply"
	if !slices.Contains(out.Warnings, want) {
		t.Errorf("warnings = %q, want %q", out.Warnings, want)
	}
	// With compressed ore the freight is on the ore instead of its minerals.
	e.matches(t, "plan_build", siege(`,"ignoreStock":true,"freightPerM3":1000,"useCompressedOre":true,"refineFacility":"Home Tatara"`), "plan_freight_ore")
}

// The refiner's skills and implant set the ore's yield; the refiner is the
// acting character when nobody is named.
func TestPlan_Refiner(t *testing.T) {
	e := planEnv(t)
	e.world.implants = []int64{27174}
	for in, want := range map[string]string{
		"":                    "yields per ore at Home Tatara by character 90000001 with Zainou 'Beancounter' Reprocessing RX-804, after 1.00% reprocessing tax",
		`,"useImplant":false`: "yields per ore at Home Tatara by character 90000001, after 1.00% reprocessing tax",
		`,"refinerId":90000002,"useImplant":true`: "yields per ore at Home Tatara by character 90000002 with Zainou 'Beancounter' Reprocessing RX-804, after 1.00% reprocessing tax",
	} {
		out := e.plan(t, siege(`,"ignoreStock":true,"useCompressedOre":true,"refineFacility":"Home Tatara"`+in))
		if out.OreMix == nil || out.OreMix.Yield != want {
			t.Errorf("with %q the ore mix is %+v, want its yield %q", in, out.OreMix, want)
		}
	}
}

// A structure hub is read through the acting character, unless it remembers
// who reads it.
func TestPlan_AtAStructureHub(t *testing.T) {
	e := planEnv(t)
	e.world.fail = map[string]bool{"structure market": true}
	in := siege(`,"ignoreStock":true,"hub":"Amamake"`)
	e.fails(t, "plan_build", in, `plan build: read structure 1022167642188's market through character 90000001 (it needs docking access and the market scope group): page 1: no scope`, false)
	e.store.edit(t, func(cfg *config.Config) {
		hub, _ := cfg.HubProfile("Amamake")
		hub.ReadVia = &config.NamedID{ID: int64(rookie)}
		cfg.UpsertHubProfile(hub)
	})
	e.fails(t, "plan_build", in, `plan build: read structure 1022167642188's market through character 90000002 (it needs docking access and the market scope group): page 1: no scope`, false)
	if !slices.Equal(e.world.markets, []int32{pilot, rookie}) {
		t.Errorf("the market was read by %v, want [%d %d]", e.world.markets, pilot, rookie)
	}
}

// A facility that can't run the job is a warning, not a failure.
func TestPlan_WarnsWhenTheFacilityCannotRunIt(t *testing.T) {
	e := planEnv(t)
	in := strings.Replace(siege(`,"ignoreStock":true`), "Home Sotiyo", "Home Tatara", 1)
	out := decodePlan(t, e.matches(t, "plan_build", in, "plan_warned"))
	if out.Units != 10 || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Home Tatara has no manufacturing service") {
		t.Errorf("units %d, warnings %q, want the plan with a warning that the Tatara can't manufacture", out.Units, out.Warnings)
	}
}

// What one plan reads it reads once, however often it is used, and the next
// plan reads it again.
func TestPlan_RemembersReadsForOneCallOnly(t *testing.T) {
	e := planEnv(t)
	reactionBlueprint(e.world)
	for run := 1; run <= 2; run++ {
		e.world.calls = nil
		e.plan(t, `{"characterId":90000001,"product":"Capital Siege Array","facility":"Home Sotiyo","reactionFacility":"Home Tatara","ignoreStock":true,"quantity":4,"builderIds":[90000001,90000001],"haulProfile":"JF Nomad"}`)
		for _, name := range []string{"blueprints of 21039", "blueprints of 57457", "blueprints of 34", "indices", "prices", "skills", "target filters", "type 57457", "character blueprints", "character jobs"} {
			if got := e.world.reads(name); got != 1 {
				t.Errorf("run %d read %s %d times, want once", run, name, got)
			}
		}
	}
}

func TestPlan_Errors(t *testing.T) {
	e := planEnv(t)
	const base = `,"ignoreStock":true`
	for _, tc := range []struct {
		name, in, want string
		bad            bool
	}{
		{"unknown product", strings.Replace(siege(base), "Capital Siege Array", "Nothing", 1), `plan build: unknown item "Nothing"`, true},
		{"raw material", strings.Replace(siege(base), "Capital Siege Array", "Tritanium", 1), `plan build: Tritanium isn't manufactured or reacted`, true},
		{"unknown hub", siege(base + `,"hub":"Nope"`), `plan build: no hub profile named "Nope"`, true},
		{"unknown facility", strings.Replace(siege(base), "Home Sotiyo", "Nope", 1), `plan build: no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true},
		{"unknown reaction facility", siege(base + `,"reactionFacility":"Nope"`), `plan build: no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true},
		{"unknown decision", siege(base + `,"decisions":{"Nothing":"buy"}`), `plan build: decisions: unknown item "Nothing"`, true},
		{"decision is neither", siege(base + `,"decisions":{"Tritanium":"steal"}`), `plan build: decisions: "Tritanium" must be build or buy`, true},
		{"unknown haul profile", siege(base + `,"haulProfile":"Nope"`), `plan build: no haul profile named "Nope"`, true},
		{"hauling from a structure", siege(base + `,"haulProfile":"JF Nomad","hub":"Amamake"`), `plan build: hub station 1022167642188 isn't an NPC station in the SDE`, true},
		{"ore without a refinery", siege(base + `,"useCompressedOre":true`), `plan build: useCompressedOre needs refineFacility`, true},
		{"unknown refinery", siege(base + `,"useCompressedOre":true,"refineFacility":"Nope"`), `plan build: no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true},
		{"unknown builder", siege(base + `,"builderIds":[5]`), `plan build: character 5: character not found`, false},
	} {
		t.Run(tc.name, func(t *testing.T) { e.fails(t, "plan_build", tc.in, tc.want, tc.bad) })
	}
	_, err := e.run(t, "plan_build", strings.Replace(siege(base), "90000001", "5", 1))
	if err == nil || err.Error() != "plan build: character 5: character not found" || !errors.Is(err, character.ErrNotFound) {
		t.Errorf("unknown character: %v, want wrapping character.ErrNotFound", err)
	}
	for call, want := range map[string]string{
		"corporation blueprints": "plan build: corporation blueprints: page 1: no scope",
		"corporation jobs":       "plan build: corporation jobs: page 1: no scope",
		"skills":                 "plan build: skills of 90000001: no scope",
		"prices":                 "plan build: adjusted prices: no scope",
		"indices":                "plan build: cost indices: no scope",
		"blueprints of 21039":    "plan build: no scope",
		"blueprints of 57457":    "plan build: no scope",
		"target filters":         "plan build: no scope",
	} {
		e.world.fail = map[string]bool{call: true}
		e.fails(t, "plan_build", siege(base), want, false)
	}
	// No failed plan saves a file.
	if _, err := os.Stat(e.plansDir()); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the plans directory: %v, want none after only failed plans", err)
	}
}

// --- the saved plan ---

func TestPlan_IsSavedBesideTheConfig(t *testing.T) {
	e := planEnv(t)
	out := e.plan(t, siege(`,"ignoreStock":true`))
	want := filepath.Join(e.plansDir(), "20270101T123000Z-capital-siege-array.json")
	if out.PlanPath != want {
		t.Errorf("planPath = %s, want %s", out.PlanPath, want)
	}
	raw, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	// The file is the plan, indented, from before it had a path.
	out.PlanPath = ""
	indented, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(indented) {
		t.Errorf("the file is\n%s\nwant\n%s", raw, indented)
	}
	if runtime.GOOS == "windows" {
		return // it has no such permission bits
	}
	for path, mode := range map[string]fs.FileMode{e.plansDir(): 0o700, want: 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: mode %v, %v, want %v", path, info.Mode().Perm(), err, mode)
		}
	}
}

// A plan that can't be saved is still the answer, with a warning and no path.
func TestPlan_UnwritablePlanIsAWarning(t *testing.T) {
	e := planEnv(t)
	if err := os.WriteFile(e.plansDir(), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := e.plan(t, siege(`,"ignoreStock":true`))
	if out.Units != 10 || out.PlanPath != "" {
		t.Errorf("units %d, planPath %q, want the plan with no path", out.Units, out.PlanPath)
	}
	if len(out.Warnings) != 1 || !strings.HasPrefix(out.Warnings[0], "plan not saved: create plans directory: ") {
		t.Errorf("warnings = %q, want only that the plan wasn't saved", out.Warnings)
	}
	// So is one whose file can't be written.
	if err := os.Remove(e.plansDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.plansDir(), "20270101T123000Z-capital-siege-array.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	out = e.plan(t, siege(`,"ignoreStock":true`))
	if out.Units != 10 || out.PlanPath != "" || len(out.Warnings) != 1 || !strings.HasPrefix(out.Warnings[0], "plan not saved: write plan: ") {
		t.Errorf("units %d, planPath %q, warnings %q, want the plan, unsaved", out.Units, out.PlanPath, out.Warnings)
	}
}

// fakePlans records what it is asked to save, or refuses.
type fakePlans struct {
	names []string
	err   error
}

func (f *fakePlans) SavePlan(name string, _ []byte) (string, error) {
	f.names = append(f.names, name)
	return "saved/" + name, f.err
}

// Each plan gets a name of its own from the clock, in UTC, and a failed plan
// none.
func TestPlan_NamesFilesByTheClock(t *testing.T) {
	e := planEnv(t)
	plans := &fakePlans{}
	now := time.Date(2027, 1, 1, 23, 59, 59, 0, time.FixedZone("west", -2*60*60))
	e.svc = build.New(e.world.open, func() *world { return e.world }, e.store, fakeNames{}, fakeNames{}, e.sde, plans, "test-agent",
		build.WithClock(func() time.Time { return now }))
	e.plan(t, siege(`,"ignoreStock":true`))
	now = now.Add(time.Second)
	if got := e.plan(t, siege(`,"ignoreStock":true`)).PlanPath; got != "saved/20270102T020000Z-capital-siege-array.json" {
		t.Errorf("planPath = %q, want what the store returned", got)
	}
	if want := []string{"20270102T015959Z-capital-siege-array.json", "20270102T020000Z-capital-siege-array.json"}; !slices.Equal(plans.names, want) {
		t.Errorf("saved %q, want %q", plans.names, want)
	}
	if _, err := e.run(t, "plan_build", siege(`,"ignoreStock":true,"builderIds":[5]`)); err == nil || len(plans.names) != 2 {
		t.Errorf("a failed plan: %v, saved %q, want an error and nothing more saved", err, plans.names)
	}
	plans.err = errors.New("disk full")
	if got := e.plan(t, siege(`,"ignoreStock":true`)); len(got.Warnings) != 1 || got.Warnings[0] != "plan not saved: disk full" {
		t.Errorf("warnings = %q, want the failure", got.Warnings)
	}
}
