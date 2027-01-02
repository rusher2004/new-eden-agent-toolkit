package build_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
)

const (
	pilot  int32 = 90000001 // trained for industry, research, invention and reprocessing
	rookie int32 = 90000002 // no skills at all
	corp   int64 = 98000001

	jitaStation int64 = 60003760
	pfqhk       int64 = 30001324
	keepstar    int64 = 1022167642188 // the structure the Amamake hub is
)

// errUnread is what a world's call fails with when a test makes it unreadable.
var errUnread = errors.New("no scope")

// errUnopened is why an unopened world's clients can't be made.
var errUnopened = errors.New("no refresh token")

// pinnedNow is the services' clock.
var pinnedNow = time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC)

// world is ESI as the industry estimates read it. A call it doesn't fake
// panics on the nil client.
type world struct {
	*esi.Client
	holdings
	mu        sync.Mutex                // order books are read concurrently
	fail      map[string]bool           // calls that fail with errUnread
	failOnce  map[string]bool           // calls that do so the first time only
	unopened  bool                      // no character's client can be opened
	opensLeft *int                      // how many more can be; nil is no limit
	prices    map[int64]float64         // adjusted prices
	book      map[int64]float64         // sell prices at Jita 4-4
	scarce    map[int64]int64           // units for sale of a type there, if not plenty
	skills    map[int32]map[int64]int64 // character to skill levels
	implants  []int64                   // in every character's clone
	charJobs  []esiapi.CharactersCharacterIdIndustryJobsGetInner
	corpJobs  map[int32][]esiapi.CorporationsCorporationIdIndustryJobsGetInner // by page
	onJobs    func()                                                           // called while a job is being looked up
	opened    []int32                                                          // every client opened, in order
	calls     []string                                                         // every ESI call, in order
	markets   []int32                                                          // who read a structure's market
}

func (w *world) call(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, name)
	if w.fail[name] || w.failOnce[name] {
		delete(w.failOnce, name)
		return errUnread
	}
	return nil
}

// reads counts the calls of one name.
func (w *world) reads(name string) int {
	n := 0
	for _, c := range w.calls {
		if c == name {
			n++
		}
	}
	return n
}

// member is w read as one character.
type member struct {
	*world
	id int32
}

func (w *world) open(_ context.Context, id int32) (member, error) {
	w.opened = append(w.opened, id)
	if w.unopened || w.opensLeft != nil && *w.opensLeft == 0 {
		return member{}, errUnopened
	}
	if w.opensLeft != nil {
		*w.opensLeft--
	}
	return member{w, id}, nil
}

func (m member) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	out := &esiapi.CharactersSkills{}
	for id, lvl := range m.skills[m.id] {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: lvl, TrainedSkillLevel: lvl})
	}
	return out, m.call("skills")
}

func (m member) CharacterImplants(context.Context) ([]int64, error) {
	return m.implants, m.call("implants")
}

func (m member) CharacterIndustryJobs(_ context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error) {
	if m.onJobs != nil {
		m.onJobs()
	}
	if !includeCompleted {
		return m.running, m.call("character jobs")
	}
	return m.charJobs, m.call("character jobs")
}

func (m member) CorporationIndustryJobs(_ context.Context, corporation int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error) {
	if corporation != corp {
		return nil, 0, errors.New("the wrong corporation's jobs were asked for")
	}
	if !includeCompleted {
		return m.corpRunning[page], int32(len(m.corpRunning)), m.call("corporation jobs")
	}
	return m.corpJobs[max(page, 1)], int32(len(m.corpJobs)), m.call("corporation jobs")
}

func (m member) StructureMarketOrders(context.Context, int64, int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	m.world.markets = append(m.world.markets, m.id)
	var out []esiapi.MarketsStructuresStructureIdGetInner
	for id, p := range m.book {
		out = append(out, esiapi.MarketsStructuresStructureIdGetInner{TypeId: id, Price: 2 * p, VolumeRemain: 1e9, LocationId: keepstar})
	}
	return out, 1, m.call("structure market")
}

func (w *world) MarketPrices(context.Context) ([]esiapi.MarketsPricesGetInner, error) {
	// Capital Ship Construction has no adjusted price: it must be skipped.
	out := []esiapi.MarketsPricesGetInner{{TypeId: 22242}}
	for id, p := range w.prices {
		out = append(out, esiapi.MarketsPricesGetInner{TypeId: id, AdjustedPrice: new(p)})
	}
	return out, w.call("prices")
}

func (w *world) IndustrySystems(context.Context) ([]esiapi.IndustrySystemsGetInner, error) {
	index := func(activity string, v float64) esiapi.IndustrySystemsGetInnerCostIndicesInner {
		return esiapi.IndustrySystemsGetInnerCostIndicesInner{Activity: activity, CostIndex: v}
	}
	return []esiapi.IndustrySystemsGetInner{
		{SolarSystemId: 30000142, CostIndices: []esiapi.IndustrySystemsGetInnerCostIndicesInner{index("manufacturing", 0.5)}},
		{SolarSystemId: pfqhk, CostIndices: []esiapi.IndustrySystemsGetInnerCostIndicesInner{
			index("manufacturing", 0.25), index("reaction", 0.125), index("copying", 0.0625), index("invention", 0.03125),
			index("researching_material_efficiency", 0.375), index("researching_time_efficiency", 0.75), index("duplicating", 9),
		}},
	}, w.call("indices")
}

func (w *world) MarketOrders(_ context.Context, _ int64, orderType string, typeID int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	if err := w.call("orders"); err != nil {
		return nil, 0, err
	}
	price, ok := w.book[typeID]
	if !ok || orderType == "buy" {
		return nil, 1, nil
	}
	volume, ok := w.scarce[typeID]
	if !ok {
		volume = 1e9
	}
	return []esiapi.MarketsRegionIdOrdersGetInner{{TypeId: typeID, Price: price, VolumeRemain: volume, LocationId: jitaStation}}, 1, nil
}

// fixtureSDE is the shared fixture, recording in the world's calls the reads
// the per-call memos save, with any attribute values a test changes.
type fixtureSDE struct {
	*sde.Store
	world *world
	attrs map[int64]map[int64]float64 // type to attribute overrides
	ores  []sde.Ore                   // compressed ores besides the fixture's
}

func (f *fixtureSDE) TypeAttributes(ctx context.Context, ua string, id int64) (map[int64]float64, error) {
	out, err := f.Store.TypeAttributes(ctx, ua, id)
	maps.Copy(out, f.attrs[id])
	return out, err
}

func (f *fixtureSDE) BlueprintsForProduct(ctx context.Context, ua string, id int64) ([]sde.BlueprintSource, error) {
	if err := f.world.call(fmt.Sprintf("blueprints of %d", id)); err != nil {
		return nil, err
	}
	return f.Store.BlueprintsForProduct(ctx, ua, id)
}

func (f *fixtureSDE) TargetFilters(ctx context.Context, ua string) (map[int64]sde.TargetFilter, error) {
	if err := f.world.call("target filters"); err != nil {
		return nil, err
	}
	return f.Store.TargetFilters(ctx, ua)
}

func (f *fixtureSDE) TypeBasics(ctx context.Context, ua string, ids []int64) (map[int64]sde.TypeBasic, error) {
	for _, id := range ids {
		if err := f.world.call(fmt.Sprintf("type %d", id)); err != nil {
			return nil, err
		}
	}
	return f.Store.TypeBasics(ctx, ua, ids)
}

func (f *fixtureSDE) CompressedOres(ctx context.Context, ua string) ([]sde.Ore, error) {
	if err := f.world.call("ores"); err != nil {
		return nil, err
	}
	out, err := f.Store.CompressedOres(ctx, ua)
	return append(out, f.ores...), err
}

// savedConfig is a real config store in a temp directory, counting the
// updates made to it.
type savedConfig struct {
	*config.Store
	updates int
}

func (s *savedConfig) Update(change func(*config.Config) error) ([]config.Change, error) {
	s.updates++
	return s.Store.Update(change)
}

// edit changes the saved config without counting as an update of the code
// under test.
func (s *savedConfig) edit(t *testing.T, change func(*config.Config)) {
	t.Helper()
	if _, err := s.Store.Update(func(cfg *config.Config) error { change(cfg); return nil }); err != nil {
		t.Fatal(err)
	}
}

func (s *savedConfig) profile(t *testing.T, name string) config.FacilityProfile {
	t.Helper()
	cfg, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, ok := cfg.FacilityProfile(name)
	if !ok {
		t.Fatalf("no profile %q saved", name)
	}
	return p
}

// env is what the industry operations run over: two logged-in characters, a
// nullsec Sotiyo and Tatara and a Jita station saved as profiles, and prices
// that are whole numbers, so every sum is exact.
type env struct {
	svc   *build.Service // made on first use
	world *world
	sde   *fixtureSDE
	store *savedConfig
}

func newEnv(t *testing.T) *env {
	t.Helper()
	store := &savedConfig{Store: config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))}
	store.edit(t, func(cfg *config.Config) {
		cfg.Characters = []config.Character{{ID: pilot, Name: "Test Pilot"}, {ID: rookie, Name: "Rookie"}}
		for _, p := range []config.FacilityProfile{
			{Name: "Home Sotiyo", Kind: industry.KindUpwell, StructureType: 35827, SystemID: pfqhk, RigTypeIDs: []int64{37180, 43704},
				Services: []string{industry.SvcManufacturing, industry.SvcCapitalShipyard, industry.SvcResearch, industry.SvcInvention}, FacilityTax: 0.0625},
			{Name: "Home Tatara", Kind: industry.KindUpwell, StructureType: 35836, SystemID: pfqhk,
				Services: []string{industry.SvcReprocessing, industry.SvcCompositeReactor}, ReprocessingRigTier: 1, ReprocessingTax: 0.01},
			{Name: "Jita", Kind: industry.KindNPCStation, StationID: jitaStation, SystemID: 30000142, Standing: 3.335},
		} {
			cfg.UpsertFacilityProfile(p)
		}
	})
	w := &world{
		prices: map[int64]float64{34: 4, 35: 16, 36: 64, 37: 256, 38: 768, 39: 1024, 40: 2048, 2876: 2e6, 57457: 3456,
			57453: 100, 57454: 200, 57455: 300, 16242: 1e6, 11399: 1e4, 11530: 5e4, 11538: 6e4, 11542: 7e4, 11536: 8e4},
		book: map[int64]float64{20172: 1e5, 20411: 5e4, 34201: 1e6, 34202: 2e6, 34203: 3e6, 34204: 4e6, 34205: 5e5, 34206: 6e5, 34207: 7e6},
		skills: map[int32]map[int64]int64{pilot: {3380: 5, 3388: 4, 3387: 5, 24625: 4, 22242: 4, 45746: 4, 45748: 3, 3406: 5, 24624: 2,
			3385: 5, 3389: 4, 60379: 4, 3402: 5, 3403: 3, 3409: 4, 11433: 4, 11445: 3, 21791: 5, 3395: 1}},
	}
	static := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("invention"))
	return &env{world: w, sde: &fixtureSDE{Store: static, world: w}, store: store}
}

var fraction = regexp.MustCompile(`":-?\d+\.\d+`)

// run calls an operation of the env's Service, which is the same one for every
// call a test makes.
func (e *env) run(t *testing.T, tool, input string) (string, error) {
	t.Helper()
	if e.svc == nil {
		e.svc = build.New(e.world.open, func() *world { return e.world }, e.store, fakeNames{}, fakeNames{}, e.sde, e.store, "test-agent",
			build.WithClock(func() time.Time { return pinnedNow }))
	}
	return run(t, e.svc, tool, input)
}

// rounded is JSON with its fractions cut to 12 significant digits: the last
// bits of a float differ between processors that fuse a multiply and an add
// and those that don't.
func rounded(t *testing.T, data string) string {
	t.Helper()
	return fraction.ReplaceAllStringFunc(data, func(s string) string {
		f, err := strconv.ParseFloat(s[2:], 64)
		if err != nil {
			t.Fatal(err)
		}
		if f, err = strconv.ParseFloat(strconv.FormatFloat(f, 'g', 12, 64), 64); err != nil {
			t.Fatal(err)
		}
		return `":` + strconv.FormatFloat(f, 'f', -1, 64)
	})
}

// ok runs a tool that must succeed and compares its whole output, rounded.
func (e *env) ok(t *testing.T, tool, input, want string) {
	t.Helper()
	got, err := e.run(t, tool, input)
	if err != nil {
		t.Fatalf("%s %s: %v", tool, input, err)
	}
	if got = rounded(t, got); got != want {
		t.Errorf("%s %s\n got %s\nwant %s", tool, input, got, want)
	}
}

// fails runs a tool that must fail with exactly want, as the caller's bad
// input or not.
func (e *env) fails(t *testing.T, tool, input, want string, bad bool) {
	t.Helper()
	got, err := e.run(t, tool, input)
	if err == nil {
		t.Fatalf("%s %s returned %s, want the error %q", tool, input, got, want)
	}
	if err.Error() != want {
		t.Errorf("%s %s\n err %s\nwant %s", tool, input, err, want)
	}
	if errors.Is(err, operation.ErrInvalidInput) != bad {
		t.Errorf("%s %s: bad input = %v, want %v (%v)", tool, input, !bad, bad, err)
	}
}

// --- estimate_job_cost ---

func TestJobCost_FromTheCostIndexOrTheCalibratedRate(t *testing.T) {
	e := newEnv(t)
	e.ok(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":2,"facility":"home sotiyo"}`, `{"calibrated":false,"costIndex":0.25,"estimatedItemValue":18361968,"facilityTax":0.0625,"fee":6243069.12,"feeRate":0.34,"structureCostBonus":0.95}`)
	e.ok(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":2,"facility":"Home Sotiyo","alpha":true}`, `{"calibrated":false,"costIndex":0.25,"estimatedItemValue":18361968,"facilityTax":0.0625,"fee":6288974.04,"feeRate":0.3425,"structureCostBonus":0.95}`)
	e.ok(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Jita"}`, `{"calibrated":false,"costIndex":0.5,"estimatedItemValue":9180984,"facilityTax":0.0025,"fee":4980683.82,"feeRate":0.5425,"structureCostBonus":1}`)
	// A reaction reads its own recipe and cost index.
	e.ok(t, "estimate_job_cost", `{"product":"Reinforced Carbon Fiber","runs":10,"facility":"Home Tatara"}`, `{"calibrated":false,"costIndex":0.125,"estimatedItemValue":802000,"facilityTax":0,"fee":132330,"feeRate":0.165,"structureCostBonus":1}`)
	// Zero runs is worth nothing, and has no rate.
	e.ok(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":0,"facility":"Home Sotiyo"}`, `{"calibrated":false,"costIndex":0.25,"estimatedItemValue":0,"facilityTax":0.0625,"fee":0,"feeRate":0,"structureCostBonus":0.95}`)
	if len(e.world.opened) != 0 {
		t.Errorf("opened clients for %v, want none: a job's cost is public", e.world.opened)
	}

	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.Calibration = &config.Calibration{FeeRate: 0.5, FromJobID: 1}
		cfg.UpsertFacilityProfile(p)
	})
	indices := e.world.reads("indices")
	e.ok(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":2,"facility":"Home Sotiyo","alpha":true}`, `{"calibrated":true,"costIndex":0,"estimatedItemValue":18361968,"facilityTax":0.0625,"fee":9180984,"feeRate":0.5,"structureCostBonus":0}`)
	if e.world.reads("indices") != indices {
		t.Error("read the cost indices with a calibrated rate to use")
	}
}

func TestJobCost_Errors(t *testing.T) {
	e := newEnv(t)
	e.fails(t, "estimate_job_cost", `{"product":"Nothing","runs":1,"facility":"Home Sotiyo"}`, `unknown item "Nothing"`, true)
	e.fails(t, "estimate_job_cost", `{"product":"Tritanium","runs":1,"facility":"Home Sotiyo"}`, `Tritanium isn't manufactured or reacted`, true)
	e.fails(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Nope"}`, `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.world.fail = map[string]bool{"indices": true}
	e.fails(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Home Sotiyo"}`, `cost indices: no scope`, false)
	e.world.fail = map[string]bool{"prices": true}
	e.fails(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Home Sotiyo"}`, `adjusted prices: no scope`, false)
	e.store.edit(t, func(cfg *config.Config) {
		cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "Lost", Kind: industry.KindUpwell, StructureType: 35827, SystemID: 5})
	})
	e.fails(t, "estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Lost"}`, `facility "Lost": unknown solar system 5`, false)
}

// --- estimate_research ---

func TestResearch_TimeAndFeeByKind(t *testing.T) {
	e := newEnv(t)
	in := func(kind, rest string) string {
		return `{"blueprint":"Thrasher Blueprint","kind":"` + kind + `","characterId":90000001,"facility":"Home Sotiyo"` + rest + `}`
	}
	e.ok(t, "estimate_research", in("me", `,"fromLevel":8,"toLevel":10`), `{"fee":2311872017.76,"feeNote":"research fees use EVE University's formula, which is unverified against the game; calibrate against a real research job before relying on it","hours":865.459444444,"seconds":3115654}`)
	e.ok(t, "estimate_research", in("te", `,"toLevel":1`), `{"fee":2046337.86,"feeNote":"research fees use EVE University's formula, which is unverified against the game; calibrate against a real research job before relying on it","hours":0.458055555556,"seconds":1649}`)
	e.ok(t, "estimate_research", in("copy", `,"copies":3,"runsPerCopy":10`), `{"fee":110334,"hours":27.72,"seconds":99792}`)
	// Copies and runs per copy left out are one of each, and copying ignores levels.
	e.ok(t, "estimate_research", in("copy", `,"fromLevel":9,"toLevel":2`), `{"fee":3677.8,"hours":0.923888888889,"seconds":3326}`)
	// A research fee never uses the rate calibrated from a manufacturing job.
	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.Calibration = &config.Calibration{FeeRate: 0.5, FromJobID: 1}
		cfg.UpsertFacilityProfile(p)
	})
	e.ok(t, "estimate_research", in("te", `,"toLevel":1`), `{"fee":2046337.86,"feeNote":"research fees use EVE University's formula, which is unverified against the game; calibrate against a real research job before relying on it","hours":0.458055555556,"seconds":1649}`)
	// A reaction formula has no manufacturing materials, so its value is the
	// reaction's; it has no copying time.
	e.ok(t, "estimate_research", `{"blueprint":"Reinforced Carbon Fiber Reaction Formula","kind":"copy","characterId":90000002,"facility":"Home Sotiyo"}`, `{"fee":259.6475,"hours":0,"seconds":0}`)
}

func TestResearch_Errors(t *testing.T) {
	e := newEnv(t)
	in := func(kind, blueprint string, from, to string, rest string) string {
		return `{"blueprint":"` + blueprint + `","kind":"` + kind + `","characterId":90000001,"facility":"Home Sotiyo","fromLevel":` + from + `,"toLevel":` + to + rest + `}`
	}
	const levels = "fromLevel and toLevel must be research levels 0-10 with fromLevel below toLevel, got %; for TE a level is the TE percent divided by 2 (TE 14 is level 7)"
	for got, input := range map[string]string{
		"-1 and 5": in("me", "Thrasher Blueprint", "-1", "5", ""),
		"0 and 20": in("te", "Thrasher Blueprint", "0", "20", ""),
		"5 and 5":  in("te", "Nothing", "5", "5", ""),
		"0 and 0":  in("me", "Thrasher Blueprint", "0", "0", ""),
	} {
		e.fails(t, "estimate_research", input, strings.Replace(levels, "%", got, 1), true)
	}
	if len(e.world.calls) != 0 {
		t.Errorf("called %v for bad levels, want nothing", e.world.calls)
	}
	e.fails(t, "estimate_research", in("me", "Nothing", "0", "1", ""), `unknown item "Nothing"`, true)
	e.fails(t, "estimate_research", in("me", "Tritanium", "0", "1", ""), `Tritanium has no industry data`, true)
	e.fails(t, "estimate_research", in("invent", "Thrasher Blueprint", "0", "1", ""), `kind must be me, te or copy`, true)
	e.fails(t, "estimate_research", `{"blueprint":"Thrasher Blueprint","kind":"copy","characterId":90000001,"facility":"Nope"}`, `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.fails(t, "estimate_research", `{"blueprint":"Thrasher Blueprint","kind":"copy","characterId":5,"facility":"Home Sotiyo"}`, `character 5: character not found`, false)
	e.world.fail = map[string]bool{"skills": true}
	e.fails(t, "estimate_research", in("me", "Thrasher Blueprint", "0", "1", ""), `skills of 90000001: no scope`, false)
}

// --- estimate_invention ---

func TestInvention_ChanceAndCostPerDecryptor(t *testing.T) {
	e := newEnv(t)
	// No Optimized Augmentation Decryptor is for sale, so it is skipped with a note.
	e.ok(t, "estimate_invention", `{"product":"Sabre","characterId":90000001,"facility":"Home Sotiyo"}`, `{"notes":["the invention job fee is charged on 2% of the T2 item's estimated value per attempt, by analogy with copying; calibrate against a real invention job","Optimized Augmentation Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant"],"options":[{"attemptCost":2961532.8125,"chance":0.7335,"costPerRun":807507.242672,"costPerSuccess":4037536.21336,"decryptor":"Attainment Decryptor","me":1,"runs":5,"te":8},{"attemptCost":1561532.8125,"chance":0.4075,"costPerRun":1277327.45399,"costPerSuccess":3831982.36196,"decryptor":"Symmetry Decryptor","me":3,"runs":3,"te":12},{"attemptCost":3961532.8125,"chance":0.2445,"costPerRun":1620258.81902,"costPerSuccess":16202588.1902,"decryptor":"Augmentation Decryptor","me":0,"runs":10,"te":6},{"attemptCost":1961532.8125,"chance":0.489,"costPerRun":2005657.27249,"costPerSuccess":4011314.54499,"decryptor":"Accelerant Decryptor","me":4,"runs":2,"te":14},{"attemptCost":4961532.8125,"chance":0.61125,"costPerRun":2029256.77403,"costPerSuccess":8117027.09611,"decryptor":"Parity Decryptor","me":3,"runs":4,"te":2},{"attemptCost":961532.8125,"chance":0.4075,"costPerRun":2359589.72393,"costPerSuccess":2359589.72393,"decryptor":"none","me":2,"runs":1,"te":4},{"attemptCost":1461532.8125,"chance":0.44825,"costPerRun":3260530.53542,"costPerSuccess":3260530.53542,"decryptor":"Process Decryptor","me":5,"runs":1,"te":10},{"attemptCost":7961532.8125,"chance":0.77425,"costPerRun":3427632.25164,"costPerSuccess":10282896.7549,"decryptor":"Optimized Attainment Decryptor","me":3,"runs":3,"te":2}],"t1Blueprint":"Thrasher Blueprint"}`)
	// A datacore nobody sells is left out of the cost, and said to be.
	e.world.book = map[int64]float64{20172: 1e5}
	e.ok(t, "estimate_invention", `{"product":"Sabre","characterId":90000002,"facility":"Home Sotiyo","hub":"Jita"}`, `{"notes":["the invention job fee is charged on 2% of the T2 item's estimated value per attempt, by analogy with copying; calibrate against a real invention job","Datacore - High Energy Physics has no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant; attempt costs leave it out","Accelerant Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Attainment Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Augmentation Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Optimized Attainment Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Optimized Augmentation Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Parity Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Process Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant","Symmetry Decryptor skipped: no sell orders at Jita IV - Moon 4 - Caldari Navy Assembly Plant"],"options":[{"attemptCost":761532.8125,"chance":0.3,"costPerRun":2538442.70833,"costPerSuccess":2538442.70833,"decryptor":"none","me":2,"runs":1,"te":4}],"t1Blueprint":"Thrasher Blueprint"}`)
}

// --hub names a player structure too: it is read through the character that
// last read it, and never through the one inventing.
func TestInvention_AtAStructureHub(t *testing.T) {
	e := newEnv(t)
	const in = `{"product":"Sabre","characterId":90000001,"facility":"Home Sotiyo","hub":"Amamake"}`
	got, err := e.run(t, "estimate_invention", in)
	if err == nil || !strings.Contains(err.Error(), "is a player structure, so its market can only be read through a character with docking access") || !errors.Is(err, operation.ErrInvalidInput) {
		t.Fatalf("returned %s, %v, want a structure market no character can read", got, err)
	}
	e.store.edit(t, func(cfg *config.Config) {
		hub, _ := cfg.HubProfile("Amamake")
		hub.ReadVia = &config.NamedID{ID: int64(rookie)}
		cfg.UpsertHubProfile(hub)
	})
	e.ok(t, "estimate_invention", in, `{"notes":["the invention job fee is charged on 2% of the T2 item's estimated value per attempt, by analogy with copying; calibrate against a real invention job","Optimized Augmentation Decryptor skipped: no sell orders at Amamake - 5 times nearly AT winners"],"options":[{"attemptCost":5561532.8125,"chance":0.7335,"costPerRun":1516437.03136,"costPerSuccess":7582185.15678,"decryptor":"Attainment Decryptor","me":1,"runs":5,"te":8},{"attemptCost":2761532.8125,"chance":0.4075,"costPerRun":2258922.54601,"costPerSuccess":6776767.63804,"decryptor":"Symmetry Decryptor","me":3,"runs":3,"te":12},{"attemptCost":7561532.8125,"chance":0.2445,"costPerRun":3092651.45706,"costPerSuccess":30926514.5706,"decryptor":"Augmentation Decryptor","me":0,"runs":10,"te":6},{"attemptCost":3561532.8125,"chance":0.489,"costPerRun":3641649.09254,"costPerSuccess":7283298.18507,"decryptor":"Accelerant Decryptor","me":4,"runs":2,"te":14},{"attemptCost":1561532.8125,"chance":0.4075,"costPerRun":3831982.36196,"costPerSuccess":3831982.36196,"decryptor":"none","me":2,"runs":1,"te":4},{"attemptCost":9561532.8125,"chance":0.61125,"costPerRun":3910647.36708,"costPerSuccess":15642589.4683,"decryptor":"Parity Decryptor","me":3,"runs":4,"te":2},{"attemptCost":2561532.8125,"chance":0.44825,"costPerRun":5714518.26548,"costPerSuccess":5714518.26548,"decryptor":"Process Decryptor","me":5,"runs":1,"te":10},{"attemptCost":15561532.8125,"chance":0.77425,"costPerRun":6699615.89172,"costPerSuccess":20098847.6752,"decryptor":"Optimized Attainment Decryptor","me":3,"runs":3,"te":2}],"t1Blueprint":"Thrasher Blueprint"}`)
	if !slices.Equal(e.world.markets, []int32{rookie}) {
		t.Errorf("the structure's market was read by %v, want [%d]", e.world.markets, rookie)
	}
}

func TestInvention_Errors(t *testing.T) {
	e := newEnv(t)
	in := func(product, facility, hub string) string {
		return `{"product":"` + product + `","characterId":90000001,"facility":"` + facility + `","hub":"` + hub + `"}`
	}
	e.fails(t, "estimate_invention", in("Nothing", "Home Sotiyo", ""), `unknown item "Nothing"`, true)
	e.fails(t, "estimate_invention", in("Tritanium", "Home Sotiyo", ""), `Tritanium isn't manufactured`, true)
	e.fails(t, "estimate_invention", in("Thrasher", "Home Sotiyo", ""), `nothing invents the Thrasher blueprint`, true)
	e.fails(t, "estimate_invention", in("Sabre", "Home Sotiyo", "Nope"), `no hub profile named "Nope"`, true)
	e.fails(t, "estimate_invention", in("Sabre", "Nope", ""), `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.world.unopened = true
	e.fails(t, "estimate_invention", in("Sabre", "Home Sotiyo", ""), `read skills: no refresh token`, false)
	// An SDE that can't be read isn't the caller's mistake, whatever was named.
	e.world.fail = map[string]bool{"blueprints of 22456": true}
	e.fails(t, "estimate_invention", in("Sabre", "Home Sotiyo", ""), `Sabre isn't manufactured: no scope`, false)
	if _, err := e.run(t, "estimate_invention", in("Sabre", "Home Sotiyo", "")); !errors.Is(err, errUnread) {
		t.Errorf("err = %v, want it to wrap its cause", err)
	}
}

// --- estimate_reprocessing_yield ---

func TestReprocessingYield_ImplantRigAndStation(t *testing.T) {
	e := newEnv(t)
	e.world.implants = []int64{34, 27175, 27174} // the better of the two counts
	const without = `{"basis":"EVE University reprocessing formula; yields are before tax","tax":0.01,"yields":[{"level":4,"oreProcessingSkill":"Variegated Ore Processing","yield":0.80832499776}]}`
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, `{"basis":"EVE University reprocessing formula; yields are before tax","implant":"Zainou 'Beancounter' Reprocessing RX-804","tax":0.01,"yields":[{"level":4,"oreProcessingSkill":"Variegated Ore Processing","yield":0.84065799767}]}`)
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara","useImplant":true}`, `{"basis":"EVE University reprocessing formula; yields are before tax","implant":"Zainou 'Beancounter' Reprocessing RX-804","tax":0.01,"yields":[{"level":4,"oreProcessingSkill":"Variegated Ore Processing","yield":0.84065799767}]}`)
	if e.world.reads("implants") != 2 {
		t.Errorf("read implants %d times, want once for each call", e.world.reads("implants"))
	}
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara","useImplant":false}`, without)
	if e.world.reads("implants") != 2 {
		t.Error("read the implants with useImplant false")
	}
	// None plugged in is the same as not counting it.
	e.world.implants = nil
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, without)
	// An NPC station's yield is its own, and standing lowers its tax.
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Jita"}`, `{"basis":"EVE University reprocessing formula; yields are before tax","tax":0.025,"yields":[{"level":4,"oreProcessingSkill":"Variegated Ore Processing","yield":0.67068}]}`)
	// The structure's bonus is the SDE's at the time, not a number in code.
	e.sde.attrs = map[int64]map[int64]float64{35836: {sde.AttrStrRefiningYieldBonus: 0}}
	e.ok(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, `{"basis":"EVE University reprocessing formula; yields are before tax","tax":0.01,"yields":[{"level":4,"oreProcessingSkill":"Variegated Ore Processing","yield":0.766184832}]}`)
}

func TestReprocessingYield_Errors(t *testing.T) {
	e := newEnv(t)
	const in = `{"characterId":90000001,"facility":"Home Tatara"}`
	e.fails(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Nope"}`, `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.fails(t, "estimate_reprocessing_yield", `{"characterId":5,"facility":"Home Tatara"}`, `character 5: character not found`, false)
	e.world.fail = map[string]bool{"implants": true}
	e.fails(t, "estimate_reprocessing_yield", in, `implants of 90000001: no scope`, false)
	e.store.edit(t, func(cfg *config.Config) {
		cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "Gone", Kind: industry.KindNPCStation, StationID: 5})
	})
	e.fails(t, "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Gone","useImplant":false}`, `reprocessing at "Gone": station 5 not found`, false)
}

// --- check_build_skills ---

func TestCheckSkills_SlotsTimesAndWhatEachCanBuild(t *testing.T) {
	e := newEnv(t)
	// The Siege Array's own tree reaches the Reinforced Carbon Fiber reaction.
	e.ok(t, "check_build_skills", `{"characterIds":[90000001,90000002],"product":"Capital Siege Array"}`, `{"builders":[{"canBuild":{"Capital Siege Array":"yes","Reinforced Carbon Fiber":"yes"},"characterId":90000001,"name":"Test Pilot","slots":{"manufacturing":10,"reaction":4,"science":8},"timeMultipliers":{"manufacturing":0.704,"reaction":0.84}},{"canBuild":{"Capital Siege Array":"needs Capital Ship Construction 1 (has 0)","Reinforced Carbon Fiber":"needs Reactions 3 (has 0)"},"characterId":90000002,"name":"Rookie","slots":{"manufacturing":1,"reaction":0,"science":1},"timeMultipliers":{"manufacturing":1,"reaction":1}}]}`)
	e.ok(t, "check_build_skills", `{"characterIds":[90000001],"product":"Sabre"}`, `{"builders":[{"canBuild":{"Sabre":"needs Graviton Physics 1 (has 0)","Thrasher":"yes"},"characterId":90000001,"name":"Test Pilot","slots":{"manufacturing":10,"reaction":4,"science":8},"timeMultipliers":{"manufacturing":0.704,"reaction":0.84}}]}`)
	// Something nobody builds needs no skills.
	e.ok(t, "check_build_skills", `{"characterIds":[90000002],"product":"Tritanium"}`, `{"builders":[{"canBuild":{},"characterId":90000002,"name":"Rookie","slots":{"manufacturing":1,"reaction":0,"science":1},"timeMultipliers":{"manufacturing":1,"reaction":1}}]}`)
}

func TestCheckSkills_Errors(t *testing.T) {
	e := newEnv(t)
	e.fails(t, "check_build_skills", `{"characterIds":[90000001],"product":"Nothing"}`, `unknown item "Nothing"`, true)
	e.fails(t, "check_build_skills", `{"characterIds":[90000001,5],"product":"Sabre"}`, `character 5: character not found`, false)
}

// What one call reads is remembered for that call only: once within a run,
// and again in the next.
func TestEstimates_RememberReadsForOneCallOnly(t *testing.T) {
	e := newEnv(t)
	for run := 1; run <= 2; run++ {
		for _, tc := range []struct {
			tool, input string
			want        []string // what it reads, each exactly once
		}{
			// The fee needs the type data of the product three times over.
			{"estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Home Sotiyo"}`, []string{"prices", "indices", "blueprints of 21039", "target filters", "type 21039"}},
			// The yield and the skill levels listed come from one read.
			{"estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, []string{"skills", "implants"}},
			// Both builders are the same character, and Tritanium is in both the
			// Siege Array's recipe and no blueprint's product.
			{"check_build_skills", `{"characterIds":[90000002,90000002],"product":"Capital Siege Array"}`, []string{"skills", "blueprints of 21039", "blueprints of 34"}},
			{"estimate_invention", `{"product":"Sabre","characterId":90000001,"facility":"Home Sotiyo"}`, []string{"skills", "prices", "indices", "blueprints of 22456"}},
		} {
			e.world.calls = nil
			if _, err := e.run(t, tc.tool, tc.input); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.want {
				if got := e.world.reads(name); got != 1 {
					t.Errorf("run %d of %s: read %s %d times, want once", run, tc.tool, name, got)
				}
			}
		}
	}
}
