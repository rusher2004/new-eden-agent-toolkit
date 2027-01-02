package build_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// fakeStore is an in-memory config store. Update applies the change to a copy
// and keeps it only when the change succeeds, as the real store does.
type fakeStore struct {
	cfg     config.Config
	updates int
}

func (f *fakeStore) Load() (config.Config, error) { return f.cfg, nil }

func (f *fakeStore) Update(change func(*config.Config) error) ([]config.Change, error) {
	f.updates++
	next := f.cfg
	next.FacilityProfiles = slices.Clone(f.cfg.FacilityProfiles)
	if err := change(&next); err != nil {
		return nil, err
	}
	f.cfg = next
	return nil, nil
}

// fakeNames resolves the IDs it has a name for and drops the rest, as the SDE
// namers do.
type fakeNames struct{ types, systems, regions, stations map[int64]string }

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
func (f fakeNames) RegionNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.regions, ids)
}
func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}
func (f fakeNames) StationNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.stations, ids)
}

// fakeESI fakes the ESI calls the listing operations make and records the
// arguments. The embedded nil client stands for the calls they never make.
type fakeESI struct {
	*esi.Client
	charJobs   []esiapi.CharactersCharacterIdIndustryJobsGetInner
	corpJobs   []esiapi.CorporationsCorporationIdIndustryJobsGetInner
	charBps    []esiapi.CharactersCharacterIdBlueprintsGetInner
	corpBps    []esiapi.CorporationsCorporationIdBlueprintsGetInner
	facilities []esiapi.IndustryFacilitiesGetInner
	systems    []esiapi.IndustrySystemsGetInner
	totalPages int32
	err        error

	openedFor []int32
	calls     []string
}

func (f *fakeESI) CharacterIndustryJobs(_ context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error) {
	f.calls = append(f.calls, fmt.Sprintf("CharacterIndustryJobs completed=%v", includeCompleted))
	return f.charJobs, f.err
}
func (f *fakeESI) CorporationIndustryJobs(_ context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CorporationIndustryJobs corp=%d completed=%v page=%d", corporationID, includeCompleted, page))
	return f.corpJobs, f.totalPages, f.err
}
func (f *fakeESI) CharacterBlueprints(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CharacterBlueprints page=%d", page))
	return f.charBps, f.totalPages, f.err
}
func (f *fakeESI) CorporationBlueprints(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CorporationBlueprints corp=%d page=%d", corporationID, page))
	return f.corpBps, f.totalPages, f.err
}
func (f *fakeESI) IndustryFacilities(context.Context) ([]esiapi.IndustryFacilitiesGetInner, error) {
	f.calls = append(f.calls, "IndustryFacilities")
	return f.facilities, f.err
}
func (f *fakeESI) IndustrySystems(context.Context) ([]esiapi.IndustrySystemsGetInner, error) {
	f.calls = append(f.calls, "IndustrySystems")
	return f.systems, f.err
}

// newService builds a Service whose only logged-in character is 7 and whose
// store holds the given profiles; the opener records which character it was
// asked for, and opening a public client is recorded as a call.
func newService(fake *fakeESI, store *fakeStore, names fakeNames) *build.Service {
	store.cfg.Characters = []config.Character{{ID: 7}}
	return build.New(func(_ context.Context, id int32) (*fakeESI, error) {
		fake.openedFor = append(fake.openedFor, id)
		return fake, nil
	}, func() *fakeESI { return fake }, store, names, names, (*sde.Store)(nil), (*fakePlans)(nil), "test-agent")
}

// run calls the named operation the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *build.Service, tool, input string) (string, error) {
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

func TestOperations_NamesAndKinds(t *testing.T) {
	want := map[string]operation.Kind{
		"list_character_industry_jobs": operation.Read, "list_corporation_industry_jobs": operation.Read,
		"list_character_blueprints": operation.Read, "list_corporation_blueprints": operation.Read,
		"list_industry_facilities": operation.Read, "list_industry_systems": operation.Read,
		"list_facility_profiles": operation.Read, "delete_facility_profile": operation.Write,
		"save_facility_profile": operation.Write, "describe_facility": operation.Read, "calibrate_facility_profile": operation.Write,
		"check_build_skills": operation.Read, "estimate_job_cost": operation.Read, "estimate_research": operation.Read,
		"estimate_invention": operation.Read, "estimate_reprocessing_yield": operation.Read,
		"find_owned_blueprints": operation.Read, "check_material_stock": operation.Read, "solve_ore_mix": operation.Read, "plan_build": operation.Write,
	}
	got := map[string]operation.Kind{}
	for _, op := range newService(&fakeESI{}, &fakeStore{}, fakeNames{}).Operations() {
		got[op.Name] = op.Kind
	}
	if len(got) != len(want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	for name, kind := range want {
		if got[name] != kind {
			t.Errorf("%s kind = %v, want %v", name, got[name], kind)
		}
	}
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func TestCharacterJobs_PinsFullOutputWithNamesAndForwardsIncludeCompleted(t *testing.T) {
	end := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	done := time.Date(2026, 8, 1, 13, 0, 0, 0, time.UTC)
	fake := &fakeESI{charJobs: []esiapi.CharactersCharacterIdIndustryJobsGetInner{
		{
			ActivityId: 1, BlueprintId: 2, BlueprintLocationId: 3, BlueprintTypeId: 4, Duration: 3600,
			EndDate: end, FacilityId: 5, InstallerId: 6, JobId: 7, OutputLocationId: 8, Runs: 9,
			StartDate: start, Status: "delivered", StationId: 60003760,
			CompletedCharacterId: new(int64(101)), CompletedDate: &done, Cost: new(1234.5), LicensedRuns: new(int64(10)),
			PauseDate: &done, Probability: new(0.75), ProductTypeId: new(int64(950)), SuccessfulRuns: new(int64(9)),
		},
		{BlueprintTypeId: 999, JobId: 8, Status: "active", StationId: 60000001, EndDate: end, StartDate: start},
	}}
	names := fakeNames{
		types:    map[int64]string{4: "Rifter Blueprint", 950: "Rifter"},
		stations: map[int64]string{60003760: "Jita IV - Moon 4 - Caldari Navy Assembly Plant"},
	}
	got, err := run(t, newService(fake, &fakeStore{}, names), "list_character_industry_jobs", `{"characterId":7,"includeCompleted":true}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"includeCompleted":true,"jobs":[` +
		`{"activityId":1,"blueprintId":2,"blueprintLocationId":3,"blueprintTypeId":4,"blueprintTypeName":"Rifter Blueprint",` +
		`"completedCharacterId":101,"completedDate":"2026-08-01T13:00:00Z","cost":1234.5,"duration":3600,"endDate":"2026-08-01T12:00:00Z",` +
		`"facilityId":5,"installerId":6,"jobId":7,"licensedRuns":10,"outputLocationId":8,"pauseDate":"2026-08-01T13:00:00Z","probability":0.75,` +
		`"productTypeId":950,"productTypeName":"Rifter","runs":9,"startDate":"2026-07-31T12:00:00Z","stationId":60003760,` +
		`"stationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","status":"delivered","successfulRuns":9},` +
		`{"activityId":0,"blueprintId":0,"blueprintLocationId":0,"blueprintTypeId":999,"duration":0,"endDate":"2026-08-01T12:00:00Z","facilityId":0,` +
		`"installerId":0,"jobId":8,"outputLocationId":0,"runs":0,"startDate":"2026-07-31T12:00:00Z","stationId":60000001,"status":"active"}]}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
	// The character's jobs are one call: there is no page to pass.
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.calls, []string{"CharacterIndustryJobs completed=true"}) {
		t.Errorf("opened for %v and called %v, want [7] and one unpaginated call with includeCompleted", fake.openedFor, fake.calls)
	}
}

func TestCharacterJobs_IncludeCompletedDefaultsToFalse(t *testing.T) {
	fake := &fakeESI{}
	got, err := run(t, newService(fake, &fakeStore{}, fakeNames{}), "list_character_industry_jobs", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"characterId":7,"includeCompleted":false,"jobs":[]}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CharacterIndustryJobs completed=false"}) {
		t.Errorf("calls = %v, want includeCompleted false", fake.calls)
	}
}

func TestCorporationJobs_PinsFullOutputWithLocationAndNoStationNames(t *testing.T) {
	end := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	fake := &fakeESI{totalPages: 3, corpJobs: []esiapi.CorporationsCorporationIdIndustryJobsGetInner{
		{BlueprintTypeId: 4, JobId: 7, Status: "active", LocationId: 1000000000001, StartDate: start, EndDate: end, ProductTypeId: new(int64(950))},
	}}
	names := fakeNames{types: map[int64]string{4: "Rifter Blueprint", 950: "Rifter"}, stations: map[int64]string{1000000000001: "must not be used"}}
	got, err := run(t, newService(fake, &fakeStore{}, names), "list_corporation_industry_jobs", `{"characterId":7,"corporationId":98000001,"includeCompleted":true,"page":2}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"includeCompleted":true,"jobs":[` +
		`{"activityId":0,"blueprintId":0,"blueprintLocationId":0,"blueprintTypeId":4,"blueprintTypeName":"Rifter Blueprint","duration":0,` +
		`"endDate":"2026-08-01T12:00:00Z","facilityId":0,"installerId":0,"jobId":7,"locationId":1000000000001,"outputLocationId":0,` +
		`"productTypeId":950,"productTypeName":"Rifter","runs":0,"startDate":"2026-07-31T12:00:00Z","status":"active"}],"page":2,"totalPages":3}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
	// The corporation's jobs are paginated: the page is forwarded and
	// includeCompleted travels with it.
	if !slices.Equal(fake.calls, []string{"CorporationIndustryJobs corp=98000001 completed=true page=2"}) {
		t.Errorf("calls = %v, want a paginated call for page 2 with includeCompleted", fake.calls)
	}
}

func TestCorporationJobs_PageDefaultsTo1InTheOutput(t *testing.T) {
	fake := &fakeESI{}
	got, err := run(t, newService(fake, &fakeStore{}, fakeNames{}), "list_corporation_industry_jobs", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"characterId":7,"corporationId":98000001,"includeCompleted":false,"jobs":[],"page":1,"totalPages":0}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CorporationIndustryJobs corp=98000001 completed=false page=0"}) {
		t.Errorf("calls = %v, want the page as given (0)", fake.calls)
	}
}

func TestCharacterBlueprints_PinsFullOutputWithNames(t *testing.T) {
	fake := &fakeESI{totalPages: 2, charBps: []esiapi.CharactersCharacterIdBlueprintsGetInner{
		{ItemId: 1, TypeId: 950, LocationId: 60003760, LocationFlag: "Hangar", Quantity: -2, Runs: 10, MaterialEfficiency: 10, TimeEfficiency: 20},
		{ItemId: 2, TypeId: 951, LocationId: 60003760, LocationFlag: "Hangar", Quantity: 1, Runs: -1},
	}}
	names := fakeNames{types: map[int64]string{950: "Rifter Blueprint"}}
	got, err := run(t, newService(fake, &fakeStore{}, names), "list_character_blueprints", `{"characterId":7,"page":1}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"blueprints":[` +
		`{"itemId":1,"locationFlag":"Hangar","locationId":60003760,"materialEfficiency":10,"quantity":-2,"runs":10,"timeEfficiency":20,"typeId":950,"typeName":"Rifter Blueprint"},` +
		`{"itemId":2,"locationFlag":"Hangar","locationId":60003760,"materialEfficiency":0,"quantity":1,"runs":-1,"timeEfficiency":0,"typeId":951}],"characterId":7,"page":1,"totalPages":2}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CharacterBlueprints page=1"}) {
		t.Errorf("calls = %v, want page 1", fake.calls)
	}
}

func TestCharacterBlueprints_PageDefaultsTo1InTheOutput(t *testing.T) {
	fake := &fakeESI{}
	got, err := run(t, newService(fake, &fakeStore{}, fakeNames{}), "list_character_blueprints", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"blueprints":[],"characterId":7,"page":1,"totalPages":0}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CharacterBlueprints page=0"}) {
		t.Errorf("calls = %v, want the page as given (0)", fake.calls)
	}
}

func TestCorporationBlueprints_PinsFullOutputWithNames(t *testing.T) {
	fake := &fakeESI{totalPages: 2, corpBps: []esiapi.CorporationsCorporationIdBlueprintsGetInner{
		{ItemId: 1001, LocationFlag: "CorpSAG1", LocationId: 60003760, MaterialEfficiency: 10, Quantity: -1, Runs: -1, TimeEfficiency: 20, TypeId: 950},
		{ItemId: 1002, TypeId: 951},
	}}
	names := fakeNames{types: map[int64]string{950: "Rifter Blueprint"}}
	got, err := run(t, newService(fake, &fakeStore{}, names), "list_corporation_blueprints", `{"characterId":7,"corporationId":98000001,"page":2}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"blueprints":[` +
		`{"itemId":1001,"locationFlag":"CorpSAG1","locationId":60003760,"materialEfficiency":10,"quantity":-1,"runs":-1,"timeEfficiency":20,"typeId":950,"typeName":"Rifter Blueprint"},` +
		`{"itemId":1002,"locationFlag":"","locationId":0,"materialEfficiency":0,"quantity":0,"runs":0,"timeEfficiency":0,"typeId":951}],` +
		`"characterId":7,"corporationId":98000001,"page":2,"totalPages":2}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.calls, []string{"CorporationBlueprints corp=98000001 page=2"}) {
		t.Errorf("opened for %v and called %v, want the acting character 7 and corporation 98000001 page 2", fake.openedFor, fake.calls)
	}
}

func TestFacilities_PinsFullOutputWithNamesAndNeedsNoCharacter(t *testing.T) {
	fake := &fakeESI{facilities: []esiapi.IndustryFacilitiesGetInner{
		{FacilityId: 60003760, OwnerId: 1000035, RegionId: 10000002, SolarSystemId: 30000142, TypeId: 2502, Tax: new(0.1)},
		{FacilityId: 60003761, OwnerId: 1000036, RegionId: 10000043, SolarSystemId: 30002187, TypeId: 2503},
	}}
	names := fakeNames{
		types:   map[int64]string{2502: "Assembly Plant"},
		regions: map[int64]string{10000002: "The Forge"}, systems: map[int64]string{30000142: "Jita"},
	}
	store := &fakeStore{}
	svc := build.New(func(context.Context, int32) (*fakeESI, error) {
		t.Error("a public operation opened a character's client")
		return fake, nil
	}, func() *fakeESI { return fake }, store, names, names, (*sde.Store)(nil), (*fakePlans)(nil), "test-agent")
	got, err := run(t, svc, "list_industry_facilities", `{}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"facilities":[` +
		`{"facilityId":60003760,"ownerId":1000035,"regionId":10000002,"regionName":"The Forge","solarSystemId":30000142,"solarSystemName":"Jita","tax":0.1,"typeId":2502,"typeName":"Assembly Plant"},` +
		`{"facilityId":60003761,"ownerId":1000036,"regionId":10000043,"solarSystemId":30002187,"typeId":2503}]}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
}

func TestSystems_PinsFullOutputWithNamesAndNeedsNoCharacter(t *testing.T) {
	fake := &fakeESI{systems: []esiapi.IndustrySystemsGetInner{
		{SolarSystemId: 30000142, CostIndices: []esiapi.IndustrySystemsGetInnerCostIndicesInner{
			{Activity: "manufacturing", CostIndex: 0.05}, {Activity: "invention", CostIndex: 0.02},
		}},
		{SolarSystemId: 30000144},
	}}
	names := fakeNames{systems: map[int64]string{30000142: "Jita"}}
	svc := build.New(func(context.Context, int32) (*fakeESI, error) {
		t.Error("a public operation opened a character's client")
		return fake, nil
	}, func() *fakeESI { return fake }, &fakeStore{}, names, names, (*sde.Store)(nil), (*fakePlans)(nil), "test-agent")
	got, err := run(t, svc, "list_industry_systems", `{}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"systems":[` +
		`{"costIndices":[{"activity":"manufacturing","costIndex":0.05},{"activity":"invention","costIndex":0.02}],"solarSystemId":30000142,"solarSystemName":"Jita"},` +
		`{"costIndices":[],"solarSystemId":30000144}]}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
}

func TestListIndustrySystems_IsTheExportedReadThePlannerUses(t *testing.T) {
	fake := &fakeESI{systems: []esiapi.IndustrySystemsGetInner{{SolarSystemId: 30000142, CostIndices: []esiapi.IndustrySystemsGetInnerCostIndicesInner{{Activity: "reaction", CostIndex: 0.01}}}}}
	got, err := build.ListIndustrySystems(context.Background(), fake)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := []build.IndustrySystem{{SolarSystemID: 30000142, CostIndices: []build.CostIndex{{Activity: "reaction", CostIndex: 0.01}}}}
	if !slices.EqualFunc(got, want, func(a, b build.IndustrySystem) bool {
		return a.SolarSystemID == b.SolarSystemID && a.SolarSystemName == "" && slices.Equal(a.CostIndices, b.CostIndices)
	}) {
		t.Errorf("systems = %+v, want %+v (no names)", got, want)
	}
}

func TestExportedJobAndBlueprintReads_ReturnDomainTypesWithoutNames(t *testing.T) {
	fake := &fakeESI{
		totalPages: 4,
		charJobs:   []esiapi.CharactersCharacterIdIndustryJobsGetInner{{BlueprintId: 2, BlueprintTypeId: 4, JobId: 7, StationId: 60003760}},
		corpJobs:   []esiapi.CorporationsCorporationIdIndustryJobsGetInner{{BlueprintId: 3, BlueprintTypeId: 5, JobId: 8, LocationId: 99}},
		charBps:    []esiapi.CharactersCharacterIdBlueprintsGetInner{{ItemId: 1, TypeId: 950}},
		corpBps:    []esiapi.CorporationsCorporationIdBlueprintsGetInner{{ItemId: 2, TypeId: 951}},
	}
	ctx := context.Background()
	cj, err := build.ListCharacterIndustryJobs(ctx, fake, true)
	if err != nil || len(cj) != 1 || cj[0].JobID != 7 || cj[0].BlueprintID != 2 || cj[0].StationID != 60003760 || cj[0].BlueprintTypeName != "" {
		t.Errorf("character jobs = %+v, %v", cj, err)
	}
	pj, total, err := build.ListCorporationIndustryJobs(ctx, fake, 98000001, false, 3)
	if err != nil || total != 4 || len(pj) != 1 || pj[0].JobID != 8 || pj[0].LocationID != 99 {
		t.Errorf("corporation jobs = %+v, %d, %v", pj, total, err)
	}
	cb, total, err := build.ListCharacterBlueprints(ctx, fake, 2)
	if err != nil || total != 4 || len(cb) != 1 || cb[0].TypeID != 950 || cb[0].TypeName != "" {
		t.Errorf("character blueprints = %+v, %d, %v", cb, total, err)
	}
	pb, total, err := build.ListCorporationBlueprints(ctx, fake, 98000001, 2)
	if err != nil || total != 4 || len(pb) != 1 || pb[0].TypeID != 951 {
		t.Errorf("corporation blueprints = %+v, %d, %v", pb, total, err)
	}
	want := []string{"CharacterIndustryJobs completed=true", "CorporationIndustryJobs corp=98000001 completed=false page=3", "CharacterBlueprints page=2", "CorporationBlueprints corp=98000001 page=2"}
	if !slices.Equal(fake.calls, want) {
		t.Errorf("calls = %v, want %v", fake.calls, want)
	}
}

func TestListProfiles_ReturnsTheSavedProfilesInFileOrder(t *testing.T) {
	store := &fakeStore{cfg: config.Config{FacilityProfiles: []config.FacilityProfile{
		{Name: "Zeta", Kind: "npc_station", SystemID: 30000142},
		{Name: "Alpha", Kind: "upwell", SystemID: 30000144, Services: []string{"manufacturing"}, Notes: "home"},
	}}}
	got, err := run(t, newService(&fakeESI{}, store, fakeNames{}), "list_facility_profiles", `{}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"profiles":[{"kind":"npc_station","name":"Zeta","systemId":30000142},` +
		`{"kind":"upwell","name":"Alpha","notes":"home","services":["manufacturing"],"systemId":30000144}]}`
	if got != want {
		t.Errorf("result = %s\nwant    %s", got, want)
	}
}

func TestDeleteProfile_RemovesOnlyTheNamedProfile(t *testing.T) {
	store := &fakeStore{cfg: config.Config{FacilityProfiles: []config.FacilityProfile{
		{Name: "Home", Kind: "upwell", SystemID: 1}, {Name: "Away", Kind: "upwell", SystemID: 2},
	}}}
	got, err := run(t, newService(&fakeESI{}, store, fakeNames{}), "delete_facility_profile", `{"name":"home"}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"deleted":"home"}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if len(store.cfg.FacilityProfiles) != 1 || store.cfg.FacilityProfiles[0].Name != "Away" {
		t.Errorf("profiles = %+v, want only Away left", store.cfg.FacilityProfiles)
	}
	if store.updates != 1 {
		t.Errorf("Update called %d times, want once", store.updates)
	}
}

// A missing name is found inside the Update closure: the closure returns the
// error, the config is unchanged, and the caller's mistake is bad input.
func TestDeleteProfile_UnknownNameChangesNothingAndIsBadInput(t *testing.T) {
	store := &fakeStore{cfg: config.Config{FacilityProfiles: []config.FacilityProfile{{Name: "Home", Kind: "upwell", SystemID: 1}}}}
	_, err := run(t, newService(&fakeESI{}, store, fakeNames{}), "delete_facility_profile", `{"name":"Nope"}`)
	if err == nil || err.Error() != `no profile named "Nope"` {
		t.Fatalf("err = %v, want no profile named \"Nope\"", err)
	}
	if !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("err = %v, want it marked as bad input", err)
	}
	if store.updates != 1 {
		t.Errorf("Update called %d times, want once (the closure reports the miss)", store.updates)
	}
	if len(store.cfg.FacilityProfiles) != 1 || store.cfg.FacilityProfiles[0].Name != "Home" {
		t.Errorf("profiles = %+v, want Home unchanged", store.cfg.FacilityProfiles)
	}
}

var errorCases = []struct {
	tool, input, what string
}{
	{"list_character_industry_jobs", `{"characterId":%d}`, "list character industry jobs"},
	{"list_corporation_industry_jobs", `{"characterId":%d,"corporationId":98000001}`, "list corporation industry jobs"},
	{"list_character_blueprints", `{"characterId":%d}`, "list character blueprints"},
	{"list_corporation_blueprints", `{"characterId":%d,"corporationId":98000001}`, "list corporation blueprints"},
}

func TestOperations_UnknownCharacterOpensNothing(t *testing.T) {
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			fake := &fakeESI{}
			_, err := run(t, newService(fake, &fakeStore{}, fakeNames{}), tc.tool, fmt.Sprintf(tc.input, 999))
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want wrapping character.ErrNotFound", err)
			}
			if want := tc.what + " for character 999: character not found"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if len(fake.openedFor) != 0 || len(fake.calls) != 0 {
				t.Errorf("opened for %v and called %v, want nothing", fake.openedFor, fake.calls)
			}
		})
	}
}

func TestOperations_ESIErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("upstream failure")
	cases := append(slices.Clone(errorCases),
		struct{ tool, input, what string }{"list_industry_facilities", `{}`, "list industry facilities"},
		struct{ tool, input, what string }{"list_industry_systems", `{}`, "list industry systems"},
	)
	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, newService(&fakeESI{err: wantErr}, &fakeStore{}, fakeNames{}), tc.tool, strings.Replace(tc.input, "%d", "7", 1))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if want := tc.what + ": upstream failure"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}

func TestOperations_OpenErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("no refresh token")
	store := &fakeStore{cfg: config.Config{Characters: []config.Character{{ID: 7}}}}
	svc := build.New(func(context.Context, int32) (*fakeESI, error) { return nil, wantErr },
		func() *fakeESI { return &fakeESI{} }, store, fakeNames{}, fakeNames{}, (*sde.Store)(nil), (*fakePlans)(nil), "test-agent")
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, svc, tc.tool, fmt.Sprintf(tc.input, 7))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if want := tc.what + ": no refresh token"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}
