package mcp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// errNotFaked is what a fake ESI call no test set up returns, the way a
// real call fails with no network or login.
var errNotFaked = errors.New("ESI call not faked")

// fakeESI is the ESI client the planner family tests open, built from each
// tool file's narrow fake: it has every call any planner-family handler
// makes. A narrow fake left zero fails its calls with errNotFaked.
type fakeESI struct {
	fakeAllianceContactsESI
	fakeAssetNamesESI
	fakeAssetsESI
	fakeCharacterAffiliationsESI
	fakeCharacterBlueprintsESI
	fakeCharacterClonesESI
	fakeCharacterContactsESI
	fakeCharacterFatigueESI
	fakeCharacterImplantsESI
	fakeCharacterIndustryJobsESI
	fakeCharacterLocationESI
	fakeCharacterOnlineESI
	fakeCharacterShipESI
	fakeCharacterSkillsESI
	fakeCorporationAssetNamesESI
	fakeCorporationAssetsESI
	fakeCorporationBlueprintsESI
	fakeCorporationContactsESI
	fakeCorporationIndustryJobsESI
	fakeIncursionsESI
	fakeIndustrySystemsESI
	fakeMarketOrdersESI
	fakeMarketPricesESI
	fakeSovereigntySystemsESI
	fakeStructureMarketOrdersESI
	fakeUniverseNamesESI
	fakeUniverseSystemKillsESI
}

// plannerOpen is the planner's opener for authenticated clients.
type plannerOpen = func(ctx context.Context, characterID int32) (plannerClient, error)

// openFakeESI opens f for every character.
func openFakeESI(f fakeESI) plannerOpen {
	return func(context.Context, int32) (plannerClient, error) { return f, nil }
}

// openFakeESIFor opens the fake for each character that f returns.
func openFakeESIFor(f func(characterID int32) fakeESI) plannerOpen {
	return func(_ context.Context, characterID int32) (plannerClient, error) { return f(characterID), nil }
}

// openFakePublicESI opens f for public calls.
func openFakePublicESI(f fakeESI) func() plannerPublicClient {
	return func() plannerPublicClient { return f }
}

// failOpenESI is an opener whose clients can't be built.
func failOpenESI(err error) plannerOpen {
	return func(context.Context, int32) (plannerClient, error) { return nil, err }
}

// fakeOpener opens the fakeESI values p's opener opens, for handlers whose
// client interface is wider than the planner's.
func fakeOpener(p *planner) func(context.Context, int32) (fakeESI, error) {
	return func(ctx context.Context, characterID int32) (fakeESI, error) {
		c, err := p.openESI(ctx, characterID)
		if err != nil {
			return fakeESI{}, err
		}
		return c.(fakeESI), nil
	}
}

// openFakeFor opens the fake f returns for each character, as the fake
// itself rather than a planner interface.
func openFakeFor(f func(characterID int32) fakeESI) func(context.Context, int32) (fakeESI, error) {
	return func(_ context.Context, characterID int32) (fakeESI, error) { return f(characterID), nil }
}

// fakeCharacterIndustryJobsESI fakes characterIndustryJobsESI; a nil characterIndustryJobs fails as an unfaked call.
type fakeCharacterIndustryJobsESI struct {
	characterIndustryJobs func(ctx context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error)
}

func (f fakeCharacterIndustryJobsESI) CharacterIndustryJobs(ctx context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error) {
	if f.characterIndustryJobs == nil {
		return nil, errNotFaked
	}
	return f.characterIndustryJobs(ctx, includeCompleted)
}

// fakeCorporationIndustryJobsESI fakes corporationIndustryJobsESI; a nil corporationIndustryJobs fails as an unfaked call.
type fakeCorporationIndustryJobsESI struct {
	corporationIndustryJobs func(ctx context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error)
}

func (f fakeCorporationIndustryJobsESI) CorporationIndustryJobs(ctx context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error) {
	if f.corporationIndustryJobs == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationIndustryJobs(ctx, corporationID, includeCompleted, page)
}

// fakeIndustrySystemsESI fakes industrySystemsESI; a nil industrySystems fails as an unfaked call.
type fakeIndustrySystemsESI struct {
	industrySystems func(ctx context.Context) ([]esiapi.IndustrySystemsGetInner, error)
}

func (f fakeIndustrySystemsESI) IndustrySystems(ctx context.Context) ([]esiapi.IndustrySystemsGetInner, error) {
	if f.industrySystems == nil {
		return nil, errNotFaked
	}
	return f.industrySystems(ctx)
}

// fakeCharacterBlueprintsESI fakes characterBlueprintsESI; a nil characterBlueprints fails as an unfaked call.
type fakeCharacterBlueprintsESI struct {
	characterBlueprints func(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error)
}

func (f fakeCharacterBlueprintsESI) CharacterBlueprints(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
	if f.characterBlueprints == nil {
		return nil, 0, errNotFaked
	}
	return f.characterBlueprints(ctx, page)
}

// fakeCorporationBlueprintsESI fakes corporationBlueprintsESI; a nil corporationBlueprints fails as an unfaked call.
type fakeCorporationBlueprintsESI struct {
	corporationBlueprints func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

func (f fakeCorporationBlueprintsESI) CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	if f.corporationBlueprints == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationBlueprints(ctx, corporationID, page)
}

// openNarrow opens c for every character, standing in for the opener
// commands passes a tool's Add function.
func openNarrow[C any](c C) func(context.Context, int32) (C, error) {
	return func(context.Context, int32) (C, error) { return c, nil }
}

// failNarrow is a narrow opener whose clients can't be built.
func failNarrow[C any](err error) func(context.Context, int32) (C, error) {
	return func(context.Context, int32) (C, error) {
		var zero C
		return zero, err
	}
}

// noNarrow is a narrow opener a test expects never to be called, such as
// for a character that isn't logged in.
func noNarrow[C any](t interface{ Fatal(...any) }) func(context.Context, int32) (C, error) {
	return func(context.Context, int32) (C, error) {
		t.Fatal("no ESI client should be opened")
		var zero C
		return zero, nil
	}
}

// publicNarrow opens c for public calls.
func publicNarrow[C any](c C) func() C {
	return func() C { return c }
}

// addESILayer makes p's characters' clients go through layer too: each
// opened client is the one before with layer's edits, so tests can stub
// skills, locations and clones apart. p's opener must open fakeESI values.
func addESILayer(p *planner, layer func(characterID int32, f *fakeESI)) {
	prev := p.openESI
	p.openESI = func(ctx context.Context, characterID int32) (plannerClient, error) {
		c, err := prev(ctx, characterID)
		if err != nil {
			return nil, err
		}
		f := c.(fakeESI)
		layer(characterID, &f)
		return f, nil
	}
}

// stubClones answers each character's clones with clones(characterID),
// written the way get_character_clones reports them.
func stubClones(p *planner, clones func(characterID int32) (clone.ListOutput, error)) {
	addESILayer(p, func(id int32, f *fakeESI) {
		f.characterClones = func(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
			c, err := clones(id)
			if err != nil {
				return nil, err
			}
			out := &esiapi.CharactersCharacterIdClonesGet{LastCloneJumpDate: c.LastCloneJumpDate, LastStationChangeDate: c.LastStationChangeDate, JumpClones: []esiapi.CharactersCharacterIdClonesGetJumpClonesInner{}}
			if c.HomeLocationID != nil || c.HomeLocationType != nil {
				out.HomeLocation = &esiapi.CharactersCharacterIdClonesGetHomeLocation{LocationId: c.HomeLocationID, LocationType: c.HomeLocationType}
			}
			for _, jc := range c.JumpClones {
				out.JumpClones = append(out.JumpClones, esiapi.CharactersCharacterIdClonesGetJumpClonesInner{JumpCloneId: jc.JumpCloneID, LocationId: jc.LocationID, LocationType: jc.LocationType, Name: jc.Name, Implants: jc.Implants})
			}
			return out, nil
		}
	})
}

// stubImplants answers each character's current implants with
// implants(characterID).
func stubImplants(p *planner, implants func(characterID int32) ([]int64, error)) {
	addESILayer(p, func(id int32, f *fakeESI) {
		f.characterImplants = func(context.Context) ([]int64, error) { return implants(id) }
	})
}

// stubAssets answers each character's assets, one page, with
// assets(characterID), written the way list_assets reports them.
func stubAssets(p *planner, assets func(characterID int32) ([]asset.AssetItem, error)) {
	addESILayer(p, func(id int32, f *fakeESI) {
		f.assets = func(context.Context, int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
			items, err := assets(id)
			if err != nil {
				return nil, 0, err
			}
			return toESIAssets(items), 1, nil
		}
	})
}

// toESIAssets writes assets the way ESI sends a character's.
func toESIAssets(items []asset.AssetItem) []esiapi.CharactersCharacterIdAssetsGetInner {
	if items == nil {
		return nil
	}
	out := make([]esiapi.CharactersCharacterIdAssetsGetInner, len(items))
	for i, a := range items {
		out[i] = esiapi.CharactersCharacterIdAssetsGetInner{ItemId: a.ItemID, TypeId: a.TypeID, LocationId: a.LocationID, LocationType: a.LocationType,
			LocationFlag: a.LocationFlag, Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy}
	}
	return out
}

// stubCorporationAssets answers a corporation's assets, one page, read
// through any character.
func stubCorporationAssets(p *planner, assets func(corporationID int64) ([]asset.AssetItem, error)) {
	addESILayer(p, func(_ int32, f *fakeESI) {
		f.corporationAssets = func(_ context.Context, corporationID int64, _ int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
			items, err := assets(corporationID)
			if err != nil {
				return nil, 0, err
			}
			out := make([]esiapi.CorporationsCorporationIdAssetsGetInner, len(items))
			for i, a := range items {
				out[i] = esiapi.CorporationsCorporationIdAssetsGetInner{ItemId: a.ItemID, TypeId: a.TypeID, LocationId: a.LocationID, LocationType: a.LocationType,
					LocationFlag: a.LocationFlag, Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy}
			}
			return out, 1, nil
		}
	})
}

// stubAssetNames answers each character's item names with
// names(characterID, itemIDs).
func stubAssetNames(p *planner, names func(characterID int32, itemIDs []int64) ([]asset.AssetName, error)) {
	addESILayer(p, func(id int32, f *fakeESI) {
		f.assetNames = func(_ context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
			got, err := names(id, itemIDs)
			if err != nil {
				return nil, err
			}
			out := make([]esiapi.CharactersCharacterIdAssetsNamesPostInner, len(got))
			for i, n := range got {
				out[i] = esiapi.CharactersCharacterIdAssetsNamesPostInner{ItemId: n.ItemID, Name: n.Name}
			}
			return out, nil
		}
	})
}

// noESI is the openers for a test that makes no ESI call that succeeds:
// every client opens, and every call fails with errNotFaked.
func noESI() (plannerOpen, func() plannerPublicClient) {
	return openFakeESI(fakeESI{}), openFakePublicESI(fakeESI{})
}

// Every planner read through a character's client reports a client that
// can't be opened, with what it was reading.
func TestPlannerReads_ReportUnopenableClients(t *testing.T) {
	_, p := industryTestEnv(t)
	wantErr := errors.New("no refresh token")
	p.openESI = failOpenESI(wantErr)
	ctx := context.Background()
	structureHub := config.HubProfile{StationID: 1049345291823, Kind: config.HubStructure, ReadVia: &config.NamedID{ID: int64(testPilot)}}
	for name, tt := range map[string]struct {
		read func() error
		want string
	}{
		"skills":                 {func() error { _, err := p.skills(ctx, testPilot); return err }, "read skills"},
		"character blueprints":   {func() error { _, err := p.loadOwnership(ctx, testPilot, 0, false); return err }, "character blueprints"},
		"corporation blueprints": {func() error { _, err := p.loadOwnership(ctx, testPilot, testCorp, false); return err }, "corporation blueprints"},
		"character jobs":         {func() error { _, err := p.findJob(ctx, testPilot, 0, 1); return err }, "character jobs"},
		"corporation jobs":       {func() error { _, err := p.findJob(ctx, testPilot, testCorp, 1); return err }, "corporation jobs"},
		"implants":               {func() error { _, _, err := p.implantRefiningBonus(ctx, testPilot); return err }, "implants"},
		"contacts":               {func() error { _, err := p.badStandingAlliances(ctx, testPilot); return err }, "character contacts"},
		"structure market":       {func() error { _, err := p.prices.HubBooks(ctx, structureHub, []int64{34}); return err }, "read structure 1049345291823's market through character"},
	} {
		err := tt.read()
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want %q wrapping %v", name, err, tt.want, wantErr)
		}
	}
}

// The planners read a structure hub's market through the character the call
// names for another job (refiner, builder), unless the hub remembers its own.
func TestPlanners_ReadStructureHubsThroughTheirCharacterOrReadVia(t *testing.T) {
	const remembered = testPilot + 1
	store, p := industryTestEnv(t)
	var asked []int32
	p.openPublicESI = openFakePublicESI(fakeIndustryESI())
	p.openESI = openFakeESIFor(func(id int32) fakeESI {
		f := fakeIndustryESI()
		f.structureMarketOrders = func(context.Context, int64, int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
			asked = append(asked, id)
			return nil, 0, errors.New("403 Forbidden")
		}
		return f
	})
	if _, err := store.Update(func(cfg *config.Config) error {
		cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "Home Sotiyo", Kind: industry.KindUpwell, StructureType: 35827, SystemID: 30001324, Services: []string{"manufacturing", "capital_shipyard"}})
		cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "Home Tatara", Kind: industry.KindUpwell, StructureType: 35836, SystemID: 30001324, Services: []string{"reprocessing"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"solve_ore_mix": func() error {
			_, _, err := solveOreMixHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil,
				SolveOreMixInput{Minerals: []trade.ItemInput{{TypeID: 34, Quantity: 1}}, RefinerID: testPilot, Facility: "Home Tatara", Hub: "Amamake"})
			return err
		},
		"plan_build": func() error {
			_, _, err := planBuildHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil,
				PlanBuildInput{CharacterID: testPilot, CorporationID: testCorp, Product: "Capital Siege Array", Facility: "Home Sotiyo", IgnoreStock: true, Hub: "Amamake"})
			return err
		},
	}
	check := func(want int32) {
		t.Helper()
		for name, call := range calls {
			asked = nil
			if err := call(); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("market through character %d ", want)) || !slices.Equal(asked, []int32{want}) {
				t.Errorf("%s: err = %v, asked %v, want one refused read through %d", name, err, asked, want)
			}
		}
	}
	check(testPilot)
	if _, err := store.Update(func(cfg *config.Config) error {
		hub, _ := cfg.HubProfile("Amamake")
		hub.ReadVia = &config.NamedID{ID: int64(remembered), Name: "Remembered"}
		cfg.UpsertHubProfile(hub)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check(remembered)
}

// A contact list that can't be read leaves the hostile alliances of the
// others in place and is reported, so a route never silently ignores one.
func TestBadStandingAlliances_ReportsUnreadLists(t *testing.T) {
	_, p := industryTestEnv(t)
	errRead := errors.New("no scope")
	allianceID := int64(500)
	affiliated := func(context.Context, []int64) ([]esiapi.CharactersAffiliationPostInner, error) {
		return []esiapi.CharactersAffiliationPostInner{{CharacterId: int64(testPilot), CorporationId: 98, AllianceId: &allianceID}}, nil
	}
	mine := func(context.Context, int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
		return []esiapi.CharactersCharacterIdContactsGetInner{{ContactId: 1, ContactType: "alliance", Standing: -5}}, 1, nil
	}
	corp := func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdContactsGetInner{{ContactId: 2, ContactType: "alliance", Standing: -10}}, 1, nil
	}
	alliance := func(context.Context, int64, int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
		return []esiapi.AlliancesAllianceIdContactsGetInner{{ContactId: 3, ContactType: "alliance", Standing: -10}}, 1, nil
	}
	for name, tt := range map[string]struct {
		edit    func(f *fakeESI)
		want    []int64
		wantErr string
	}{
		"all read": {func(*fakeESI) {}, []int64{1, 2, 3}, ""},
		"corporation unread": {func(f *fakeESI) {
			f.corporationContacts = func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
				return nil, 0, errRead
			}
		}, []int64{1, 3}, "corporation contacts: "},
		"alliance unread": {func(f *fakeESI) {
			f.allianceContacts = func(context.Context, int64, int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
				return nil, 0, errRead
			}
		}, []int64{1, 2}, "alliance contacts: "},
		"affiliation unread": {func(f *fakeESI) {
			f.characterAffiliations = func(context.Context, []int64) ([]esiapi.CharactersAffiliationPostInner, error) { return nil, errRead }
		}, []int64{1}, "corporation and alliance contacts: "},
		"no affiliation": {func(f *fakeESI) {
			f.characterAffiliations = func(context.Context, []int64) ([]esiapi.CharactersAffiliationPostInner, error) { return nil, nil }
		}, []int64{1}, "no affiliation for character"},
	} {
		t.Run(name, func(t *testing.T) {
			var f fakeESI
			f.characterAffiliations, f.characterContacts, f.corporationContacts, f.allianceContacts = affiliated, mine, corp, alliance
			f.sovereigntySystems = func(context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error) { return nil, nil }
			tt.edit(&f)
			p.openESI, p.openPublicESI = openFakeESI(f), openFakePublicESI(f)
			got, err := p.badStandingAlliances(context.Background(), testPilot)
			if ids := slices.Sorted(maps.Keys(got)); !slices.Equal(ids, tt.want) {
				t.Errorf("hostile alliances = %v, want %v", ids, tt.want)
			}
			_, notes, prefsErr := p.routePrefs(context.Background(), testPilot, config.RoutePrefs{AvoidBadStanding: true})
			if prefsErr != nil {
				t.Fatalf("routePrefs: %v", prefsErr)
			}
			noted := slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "couldn't read every contact list") })
			if tt.wantErr == "" {
				if err != nil || noted {
					t.Errorf("err = %v, notes = %v, want neither", err, notes)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !noted {
				t.Errorf("err = %v, notes = %v, want %q and a note", err, notes, tt.wantErr)
			}
		})
	}
}

// list_jump_clones names a character whose client can't be opened in its
// warnings instead of failing.
func TestListJumpClones_UnopenableClientIsAWarning(t *testing.T) {
	store, p := readinessEnv(t)
	p.openESI = failOpenESI(errors.New("no refresh token"))
	_, out, err := listJumpClonesHandler("test", fakeOpener(p), p.openPublicESI, store, p.sde)(context.Background(), nil, ListJumpClonesInput{CharacterIDs: []int32{reconPilot}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Characters) != 0 || len(out.Warnings) != 2 || !strings.Contains(out.Warnings[0], "couldn't read Recon Pilot's clones: no refresh token") {
		t.Errorf("out = %+v, want both characters' clones unread with the open error", out)
	}
}

// fakeCharacterAffiliationsESI fakes the call character.Affiliations makes; a
// nil characterAffiliations fails as an unfaked call.
type fakeCharacterAffiliationsESI struct {
	characterAffiliations func(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
}

func (f fakeCharacterAffiliationsESI) CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error) {
	if f.characterAffiliations == nil {
		return nil, errNotFaked
	}
	return f.characterAffiliations(ctx, characterIDs)
}

// fakeSovereigntySystemsESI fakes the sovereignty map call route planning
// reads; a nil sovereigntySystems fails as an unfaked call.
type fakeSovereigntySystemsESI struct {
	sovereigntySystems func(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
}

func (f fakeSovereigntySystemsESI) SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error) {
	if f.sovereigntySystems == nil {
		return nil, errNotFaked
	}
	return f.sovereigntySystems(ctx)
}

// fakeIncursionsESI fakes the incursion list call route planning reads; a nil
// incursions fails as an unfaked call.
type fakeIncursionsESI struct {
	incursions func(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
}

func (f fakeIncursionsESI) Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error) {
	if f.incursions == nil {
		return nil, errNotFaked
	}
	return f.incursions(ctx)
}

// fakeCharacterContactsESI fakes the character contacts call; a nil characterContacts fails as an unfaked call.
type fakeCharacterContactsESI struct {
	characterContacts func(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
}

func (f fakeCharacterContactsESI) CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	if f.characterContacts == nil {
		return nil, 0, errNotFaked
	}
	return f.characterContacts(ctx, page)
}

// fakeCorporationContactsESI fakes the corporation contacts call; a nil corporationContacts fails as an unfaked call.
type fakeCorporationContactsESI struct {
	corporationContacts func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
}

func (f fakeCorporationContactsESI) CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	if f.corporationContacts == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationContacts(ctx, corporationID, page)
}

// fakeAllianceContactsESI fakes the alliance contacts call; a nil allianceContacts fails as an unfaked call.
type fakeAllianceContactsESI struct {
	allianceContacts func(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
}

func (f fakeAllianceContactsESI) AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
	if f.allianceContacts == nil {
		return nil, 0, errNotFaked
	}
	return f.allianceContacts(ctx, allianceID, page)
}

// fakeCharacterSkillsESI fakes characterSkillsESI; a nil characterSkills fails as an unfaked call.
type fakeCharacterSkillsESI struct {
	characterSkills func(ctx context.Context) (*esiapi.CharactersSkills, error)
}

func (f fakeCharacterSkillsESI) CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error) {
	if f.characterSkills == nil {
		return nil, errNotFaked
	}
	return f.characterSkills(ctx)
}

// fakeCharacterClonesESI fakes characterClonesESI; a nil characterClones fails as an unfaked call.
type fakeCharacterClonesESI struct {
	characterClones func(ctx context.Context) (*esiapi.CharactersCharacterIdClonesGet, error)
}

func (f fakeCharacterClonesESI) CharacterClones(ctx context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	if f.characterClones == nil {
		return nil, errNotFaked
	}
	return f.characterClones(ctx)
}

// fakeCharacterImplantsESI fakes characterImplantsESI; a nil characterImplants fails as an unfaked call.
type fakeCharacterImplantsESI struct {
	characterImplants func(ctx context.Context) ([]int64, error)
}

func (f fakeCharacterImplantsESI) CharacterImplants(ctx context.Context) ([]int64, error) {
	if f.characterImplants == nil {
		return nil, errNotFaked
	}
	return f.characterImplants(ctx)
}

// fakeCharacterLocationESI fakes characterLocationESI; a nil characterLocation fails as an unfaked call.
type fakeCharacterLocationESI struct {
	characterLocation func(ctx context.Context) (*esiapi.CharactersLocation, error)
}

func (f fakeCharacterLocationESI) CharacterLocation(ctx context.Context) (*esiapi.CharactersLocation, error) {
	if f.characterLocation == nil {
		return nil, errNotFaked
	}
	return f.characterLocation(ctx)
}

// fakeCharacterOnlineESI fakes characterOnlineESI; a nil characterOnline fails as an unfaked call.
type fakeCharacterOnlineESI struct {
	characterOnline func(ctx context.Context) (*esi.CharacterOnlineStatus, error)
}

func (f fakeCharacterOnlineESI) CharacterOnline(ctx context.Context) (*esi.CharacterOnlineStatus, error) {
	if f.characterOnline == nil {
		return nil, errNotFaked
	}
	return f.characterOnline(ctx)
}

// fakeCharacterShipESI fakes characterShipESI; a nil characterShip fails as an unfaked call.
type fakeCharacterShipESI struct {
	characterShip func(ctx context.Context) (*esiapi.CharactersShip, error)
}

func (f fakeCharacterShipESI) CharacterShip(ctx context.Context) (*esiapi.CharactersShip, error) {
	if f.characterShip == nil {
		return nil, errNotFaked
	}
	return f.characterShip(ctx)
}

// fakeCharacterFatigueESI fakes characterFatigueESI; a nil characterFatigue fails as an unfaked call.
type fakeCharacterFatigueESI struct {
	characterFatigue func(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error)
}

func (f fakeCharacterFatigueESI) CharacterFatigue(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
	if f.characterFatigue == nil {
		return nil, errNotFaked
	}
	return f.characterFatigue(ctx)
}

// fakeAssetNamesESI fakes assetNamesESI; a nil assetNames fails as an unfaked call.
type fakeAssetNamesESI struct {
	assetNames func(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

func (f fakeAssetNamesESI) AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	if f.assetNames == nil {
		return nil, errNotFaked
	}
	return f.assetNames(ctx, itemIDs)
}

// fakeCorporationAssetNamesESI fakes corporationAssetNamesESI; a nil corporationAssetNames fails as an unfaked call.
type fakeCorporationAssetNamesESI struct {
	corporationAssetNames func(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

func (f fakeCorporationAssetNamesESI) CorporationAssetNames(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	if f.corporationAssetNames == nil {
		return nil, errNotFaked
	}
	return f.corporationAssetNames(ctx, corporationID, itemIDs)
}

// fakeUniverseSystemKillsESI fakes the UniverseSystemKills call universe.ListSystemKills makes; a nil universeSystemKills fails as an unfaked call.
type fakeUniverseSystemKillsESI struct {
	universeSystemKills func(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
}

func (f fakeUniverseSystemKillsESI) UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	if f.universeSystemKills == nil {
		return nil, errNotFaked
	}
	return f.universeSystemKills(ctx)
}

// fakeUniverseNamesESI fakes the UniverseNamesByID call universe.ResolveNames makes; a nil universeNamesByID fails as an unfaked call.
type fakeUniverseNamesESI struct {
	universeNamesByID func(ctx context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error)
}

func (f fakeUniverseNamesESI) UniverseNamesByID(ctx context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error) {
	if f.universeNamesByID == nil {
		return nil, errNotFaked
	}
	return f.universeNamesByID(ctx, ids)
}

// fakeMarketPricesESI fakes plannerPricesESI; a nil marketPrices fails as an unfaked call.
type fakeMarketPricesESI struct {
	marketPrices func(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
}

func (f fakeMarketPricesESI) MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error) {
	if f.marketPrices == nil {
		return nil, errNotFaked
	}
	return f.marketPrices(ctx)
}

// fakeMarketOrdersESI fakes plannerOrdersESI; a nil marketOrders fails as an unfaked call.
type fakeMarketOrdersESI struct {
	marketOrders func(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

func (f fakeMarketOrdersESI) MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	if f.marketOrders == nil {
		return nil, 0, errNotFaked
	}
	return f.marketOrders(ctx, regionID, orderType, typeID, page)
}

// fakeStructureMarketOrdersESI fakes plannerStructureOrdersESI; a nil structureMarketOrders fails as an unfaked call.
type fakeStructureMarketOrdersESI struct {
	structureMarketOrders func(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
}

func (f fakeStructureMarketOrdersESI) StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	if f.structureMarketOrders == nil {
		return nil, 0, errNotFaked
	}
	return f.structureMarketOrders(ctx, structureID, page)
}
