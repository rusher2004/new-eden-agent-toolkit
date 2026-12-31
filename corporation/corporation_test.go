package corporation_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/corporation"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

const (
	pilot = int32(7)
	corp  = int64(98000001)
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the ESI calls made as a logged-in character,
// recording the corporation and page it was asked for. Every call fails with
// err when it is set.
type fakeCharacterESI struct {
	members      []int64
	membersLimit int64
	memberTitles []esiapi.CorporationsCorporationIdMembersTitlesGetInner
	tracking     []esiapi.CorporationsCorporationIdMembertrackingGetInner
	roles        []esiapi.CorporationsCorporationIdRolesGetInner
	rolesHistory []esiapi.CorporationsCorporationIdRolesHistoryGetInner
	titles       []esiapi.CorporationsCorporationIdTitlesGetInner
	divisions    *esiapi.CorporationsCorporationIdDivisionsGet
	shareholders []esiapi.CorporationsCorporationIdShareholdersGetInner
	standings    []esiapi.CharactersCharacterIdStandingsGetInner
	facilities   []esiapi.CorporationsCorporationIdFacilitiesGetInner
	medals       []esiapi.CorporationsCorporationIdMedalsGetInner
	medalsIssued []esiapi.CorporationsCorporationIdMedalsIssuedGetInner
	totalPages   int32
	err          error

	gotCorporation int64
	gotPage        int32
}

func (f *fakeCharacterESI) CorporationMembers(_ context.Context, id int64) ([]int64, error) {
	f.gotCorporation = id
	return f.members, f.err
}

func (f *fakeCharacterESI) CorporationMembersLimit(_ context.Context, id int64) (int64, error) {
	f.gotCorporation = id
	return f.membersLimit, f.err
}

func (f *fakeCharacterESI) CorporationMemberTitles(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdMembersTitlesGetInner, error) {
	f.gotCorporation = id
	return f.memberTitles, f.err
}

func (f *fakeCharacterESI) CorporationMemberTracking(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdMembertrackingGetInner, error) {
	f.gotCorporation = id
	return f.tracking, f.err
}

func (f *fakeCharacterESI) CorporationRoles(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdRolesGetInner, error) {
	f.gotCorporation = id
	return f.roles, f.err
}

func (f *fakeCharacterESI) CorporationRolesHistory(_ context.Context, id int64, page int32) ([]esiapi.CorporationsCorporationIdRolesHistoryGetInner, int32, error) {
	f.gotCorporation, f.gotPage = id, page
	return f.rolesHistory, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationTitles(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdTitlesGetInner, error) {
	f.gotCorporation = id
	return f.titles, f.err
}

func (f *fakeCharacterESI) CorporationDivisions(_ context.Context, id int64) (*esiapi.CorporationsCorporationIdDivisionsGet, error) {
	f.gotCorporation = id
	return f.divisions, f.err
}

func (f *fakeCharacterESI) CorporationShareholders(_ context.Context, id int64, page int32) ([]esiapi.CorporationsCorporationIdShareholdersGetInner, int32, error) {
	f.gotCorporation, f.gotPage = id, page
	return f.shareholders, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationStandings(_ context.Context, id int64, page int32) ([]esiapi.CharactersCharacterIdStandingsGetInner, int32, error) {
	f.gotCorporation, f.gotPage = id, page
	return f.standings, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationFacilities(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdFacilitiesGetInner, error) {
	f.gotCorporation = id
	return f.facilities, f.err
}

func (f *fakeCharacterESI) CorporationMedals(_ context.Context, id int64, page int32) ([]esiapi.CorporationsCorporationIdMedalsGetInner, int32, error) {
	f.gotCorporation, f.gotPage = id, page
	return f.medals, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationMedalsIssued(_ context.Context, id int64, page int32) ([]esiapi.CorporationsCorporationIdMedalsIssuedGetInner, int32, error) {
	f.gotCorporation, f.gotPage = id, page
	return f.medalsIssued, f.totalPages, f.err
}

// fakePublicESI fakes the public ESI calls, recording the corporation it was
// asked for. Every call fails with err when it is set.
type fakePublicESI struct {
	detail  *esiapi.CorporationsDetail
	history []esiapi.CorporationsCorporationIdAlliancehistoryGetInner
	icons   *esiapi.CorporationsCorporationIdIconsGet
	npc     []int64
	err     error

	gotCorporation int64
}

func (f *fakePublicESI) CorporationDetail(_ context.Context, id int64) (*esiapi.CorporationsDetail, error) {
	f.gotCorporation = id
	return f.detail, f.err
}

func (f *fakePublicESI) CorporationAllianceHistory(_ context.Context, id int64) ([]esiapi.CorporationsCorporationIdAlliancehistoryGetInner, error) {
	f.gotCorporation = id
	return f.history, f.err
}

func (f *fakePublicESI) CorporationIcons(_ context.Context, id int64) (*esiapi.CorporationsCorporationIdIconsGet, error) {
	f.gotCorporation = id
	return f.icons, f.err
}

func (f *fakePublicESI) NPCCorporations(context.Context) ([]int64, error) {
	return f.npc, f.err
}

// fakeNames resolves names from fixed maps, recording the type IDs asked for.
type fakeNames struct {
	types, systems, stations, factions map[int64]string
	gotTypeIDs                         []int64
}

func (f *fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	f.gotTypeIDs = ids
	return pick(f.types, ids)
}

func (f *fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}

func (f *fakeNames) StationNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.stations, ids)
}

func (f *fakeNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.factions, ids)
}

func pick(names map[int64]string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := names[id]; ok {
			out[id] = n
		}
	}
	return out
}

// fakeLoader is a registry of logged-in characters that fails with err when
// it is set.
type fakeLoader struct {
	cfg config.Config
	err error
}

func (f fakeLoader) Load() (config.Config, error) { return f.cfg, f.err }

// onePilot is a registry with one logged-in character, pilot.
var onePilot = fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: pilot, Name: "Test Pilot"}}}}

// privateService returns a Service whose logged-in character's client is
// client. It fails the test if another character's client, or a public one,
// is opened.
func privateService(t *testing.T, client *fakeCharacterESI, names *fakeNames) *corporation.Service {
	t.Helper()
	open := func(_ context.Context, id int32) (*fakeCharacterESI, error) {
		if id != pilot {
			t.Errorf("opened character %d's client, want %d", id, pilot)
		}
		return client, nil
	}
	return corporation.New(open, neverPublic(t), onePilot, names, names)
}

// publicService returns a Service whose public client is client, and which
// fails the test if a public lookup opens a character's client.
func publicService(t *testing.T, client *fakePublicESI, names *fakeNames) *corporation.Service {
	t.Helper()
	return corporation.New(neverOpen(t), func() *fakePublicESI { return client }, fakeLoader{err: errBoom}, names, names)
}

func neverOpen(t *testing.T) func(context.Context, int32) (*fakeCharacterESI, error) {
	return func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Error("no character ESI client should be opened")
		return nil, errBoom
	}
}

func neverPublic(t *testing.T) func() *fakePublicESI {
	return func() *fakePublicESI {
		t.Error("no public ESI client should be opened")
		return &fakePublicESI{err: errBoom}
	}
}

// checkOut fails unless the call succeeded and returned want.
func checkOut[T any](t *testing.T, got T, err error, want T) {
	t.Helper()
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("out = %+v, want %+v", got, want)
	}
}

// checkErr fails unless err wraps cause and reads exactly want.
func checkErr(t *testing.T, err, cause error, want string) {
	t.Helper()
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want wrapping %v", err, cause)
	}
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func checkCorporation(t *testing.T, got int64) {
	t.Helper()
	if got != corp {
		t.Errorf("ESI got corporation %d, want %d", got, corp)
	}
}

// --- public lookups ---

func TestGet_MapsFields(t *testing.T) {
	ceo, alliance, creator, faction := int64(1), int64(99000001), int64(2), int64(500001)
	founded := time.Date(2015, 3, 24, 11, 37, 0, 0, time.UTC)
	secondary, tertiary, url := "#222222", "#333333", "https://example.com"
	client := &fakePublicESI{detail: &esiapi.CorporationsDetail{
		Name: "Test Corp", Ticker: "TEST", Description: "About us", CeoId: &ceo, AllianceId: &alliance, CreatorId: &creator,
		DateFounded: &founded, EnlistedFactionId: &faction, HomeStationId: 60003760, MemberCount: 12, Shares: 1000,
		TaxRates: esiapi.CorporationsDetailTaxrates{Isk: 0.1, LoyaltyPoint: 0.2},
		Palette:  &esiapi.CorporationsDetailPalette{MainColor: "#111111", SecondaryColor: &secondary, TertiaryColor: &tertiary},
		Url:      &url, FriendlyFire: "legal", State: "open", Type: "player",
	}}

	out, err := publicService(t, client, &fakeNames{}).Get(context.Background(), corporation.GetInput{CorporationID: corp})
	checkOut(t, out, err, corporation.GetOutput{
		CorporationID: corp, Name: "Test Corp", Ticker: "TEST", Description: "About us", CeoID: &ceo, AllianceID: &alliance, CreatorID: &creator,
		DateFounded: &founded, FactionID: &faction, HomeStationID: 60003760, MemberCount: 12, Shares: 1000,
		TaxRateIsk: 0.1, TaxRateLoyaltyPoint: 0.2,
		MainColor: "#111111", SecondaryColor: &secondary, TertiaryColor: &tertiary,
		URL: &url, FriendlyFire: "legal", State: "open", Type: "player",
	})
	checkCorporation(t, client.gotCorporation)
}

func TestGet_OptionalColorsStayNil(t *testing.T) {
	secondary := "#222222"
	client := &fakePublicESI{detail: &esiapi.CorporationsDetail{
		Palette: &esiapi.CorporationsDetailPalette{MainColor: "#111111", SecondaryColor: &secondary},
	}}

	out, err := publicService(t, client, &fakeNames{}).Get(context.Background(), corporation.GetInput{CorporationID: corp})
	checkOut(t, out, err, corporation.GetOutput{CorporationID: corp, MainColor: "#111111", SecondaryColor: &secondary})
}

func TestGet_ResolvesFactionName(t *testing.T) {
	faction := int64(500001)
	client := &fakePublicESI{detail: &esiapi.CorporationsDetail{EnlistedFactionId: &faction, HomeStationId: 60003760}}
	names := &fakeNames{factions: map[int64]string{500001: "Caldari State"}}

	out, err := publicService(t, client, names).Get(context.Background(), corporation.GetInput{CorporationID: corp})
	checkOut(t, out, err, corporation.GetOutput{CorporationID: corp, FactionID: &faction, FactionName: "Caldari State", HomeStationID: 60003760})
}

func TestGet_FactionNameEmptyWhenFactionIDNil(t *testing.T) {
	client := &fakePublicESI{detail: &esiapi.CorporationsDetail{HomeStationId: 60003760}}
	names := &fakeNames{factions: map[int64]string{0: "Nobody"}}

	out, err := publicService(t, client, names).Get(context.Background(), corporation.GetInput{CorporationID: corp})
	checkOut(t, out, err, corporation.GetOutput{CorporationID: corp, HomeStationID: 60003760})
}

func TestGet_ResolvesHomeStationName(t *testing.T) {
	const jita = "Jita IV - Moon 4 - Caldari Navy Assembly Plant"
	client := &fakePublicESI{detail: &esiapi.CorporationsDetail{HomeStationId: 60003760}}
	names := &fakeNames{stations: map[int64]string{60003760: jita}}

	out, err := publicService(t, client, names).Get(context.Background(), corporation.GetInput{CorporationID: corp})
	checkOut(t, out, err, corporation.GetOutput{CorporationID: corp, HomeStationID: 60003760, HomeStationName: jita})
}

func TestAllianceHistory_MapsFields(t *testing.T) {
	alliance, deleted := int64(99000001), true
	start := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakePublicESI{history: []esiapi.CorporationsCorporationIdAlliancehistoryGetInner{
		{AllianceId: &alliance, RecordId: 1, StartDate: start, IsDeleted: &deleted},
	}}

	out, err := publicService(t, client, &fakeNames{}).AllianceHistory(context.Background(), corporation.AllianceHistoryInput{CorporationID: corp})
	checkOut(t, out, err, corporation.AllianceHistoryOutput{CorporationID: corp, History: []corporation.AllianceHistoryEntry{
		{AllianceID: &alliance, RecordID: 1, StartDate: start, IsDeleted: &deleted},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestIcons_MapsFields(t *testing.T) {
	a, b, c := "https://images.example.com/64.png", "https://images.example.com/128.png", "https://images.example.com/256.png"
	client := &fakePublicESI{icons: &esiapi.CorporationsCorporationIdIconsGet{Px64x64: &a, Px128x128: &b, Px256x256: &c}}

	out, err := publicService(t, client, &fakeNames{}).Icons(context.Background(), corporation.IconsInput{CorporationID: corp})
	checkOut(t, out, err, corporation.IconsOutput{CorporationID: corp, Px64x64: &a, Px128x128: &b, Px256x256: &c})
	checkCorporation(t, client.gotCorporation)
}

func TestNPCs_ReturnsIDs(t *testing.T) {
	client := &fakePublicESI{npc: []int64{1000001, 1000002}}

	out, err := publicService(t, client, &fakeNames{}).NPCs(context.Background(), corporation.NPCsInput{})
	checkOut(t, out, err, corporation.NPCsOutput{CorporationIDs: []int64{1000001, 1000002}})
}

func TestPublicLookups_PropagateESIErrors(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, label string
		call        func(*corporation.Service) error
	}{
		{"get_corporation", "get corporation", func(s *corporation.Service) error {
			_, err := s.Get(ctx, corporation.GetInput{CorporationID: corp})
			return err
		}},
		{"list_corporation_alliance_history", "list corporation alliance history", func(s *corporation.Service) error {
			_, err := s.AllianceHistory(ctx, corporation.AllianceHistoryInput{CorporationID: corp})
			return err
		}},
		{"get_corporation_icons", "get corporation icons", func(s *corporation.Service) error {
			_, err := s.Icons(ctx, corporation.IconsInput{CorporationID: corp})
			return err
		}},
		{"list_npc_corporations", "list npc corporations", func(s *corporation.Service) error {
			_, err := s.NPCs(ctx, corporation.NPCsInput{})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkErr(t, tc.call(publicService(t, &fakePublicESI{err: errBoom}, &fakeNames{})), errBoom, tc.label+": boom")
		})
	}
}

// --- lookups made as a logged-in character ---

func TestMembers_ReturnsIDs(t *testing.T) {
	client := &fakeCharacterESI{members: []int64{100, 200}}

	out, err := privateService(t, client, &fakeNames{}).Members(context.Background(), corporation.MembersInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MembersOutput{CharacterID: pilot, CorporationID: corp, MemberIDs: []int64{100, 200}})
	checkCorporation(t, client.gotCorporation)
}

func TestMembersLimit_ReturnsLimit(t *testing.T) {
	client := &fakeCharacterESI{membersLimit: 500}

	out, err := privateService(t, client, &fakeNames{}).MembersLimit(context.Background(), corporation.MembersLimitInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MembersLimitOutput{CharacterID: pilot, CorporationID: corp, Limit: 500})
	checkCorporation(t, client.gotCorporation)
}

func TestMemberTitles_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{memberTitles: []esiapi.CorporationsCorporationIdMembersTitlesGetInner{{CharacterId: 100, Titles: []int64{1, 2}}}}

	out, err := privateService(t, client, &fakeNames{}).MemberTitles(context.Background(), corporation.MemberTitlesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MemberTitlesOutput{CharacterID: pilot, CorporationID: corp, MemberTitles: []corporation.MemberTitles{
		{CharacterID: 100, TitleIDs: []int64{1, 2}},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestMemberTracking_MapsFields(t *testing.T) {
	base, location, ship := int64(60000001), int64(60003760), int64(587)
	logon := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	logoff := time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeCharacterESI{tracking: []esiapi.CorporationsCorporationIdMembertrackingGetInner{
		{CharacterId: 100, BaseId: &base, LocationId: &location, ShipTypeId: &ship, LogonDate: &logon, LogoffDate: &logoff, StartDate: &start},
	}}

	out, err := privateService(t, client, &fakeNames{}).MemberTracking(context.Background(), corporation.MemberTrackingInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MemberTrackingOutput{CharacterID: pilot, CorporationID: corp, Members: []corporation.MemberTracking{
		{CharacterID: 100, BaseID: &base, LocationID: &location, ShipTypeID: &ship, LogonDate: &logon, LogoffDate: &logoff, StartDate: &start},
	}})
	checkCorporation(t, client.gotCorporation)
}

// A member with no ship reported gets no ship name, and isn't looked up.
func TestMemberTracking_ResolvesShipTypeName(t *testing.T) {
	ship := int64(587)
	client := &fakeCharacterESI{tracking: []esiapi.CorporationsCorporationIdMembertrackingGetInner{
		{CharacterId: 1, ShipTypeId: &ship}, {CharacterId: 2},
	}}
	names := &fakeNames{types: map[int64]string{0: "Nothing", 587: "Rifter"}}

	out, err := privateService(t, client, names).MemberTracking(context.Background(), corporation.MemberTrackingInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MemberTrackingOutput{CharacterID: pilot, CorporationID: corp, Members: []corporation.MemberTracking{
		{CharacterID: 1, ShipTypeID: &ship, ShipTypeName: "Rifter"}, {CharacterID: 2},
	}})
	if !slices.Equal(names.gotTypeIDs, []int64{587}) {
		t.Errorf("TypeNames got ids = %v, want [587]", names.gotTypeIDs)
	}
}

func TestRoles_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{roles: []esiapi.CorporationsCorporationIdRolesGetInner{{
		CharacterId: 100, Roles: []string{"Director"}, RolesAtBase: []string{"a"}, RolesAtHq: []string{"b"}, RolesAtOther: []string{"c"},
		GrantableRoles: []string{"d"}, GrantableRolesAtBase: []string{"e"}, GrantableRolesAtHq: []string{"f"}, GrantableRolesAtOther: []string{"g"},
	}}}

	out, err := privateService(t, client, &fakeNames{}).Roles(context.Background(), corporation.RolesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.RolesOutput{CharacterID: pilot, CorporationID: corp, Roles: []corporation.MemberRoles{{
		CharacterID: 100, Roles: []string{"Director"}, RolesAtBase: []string{"a"}, RolesAtHq: []string{"b"}, RolesAtOther: []string{"c"},
		GrantableRoles: []string{"d"}, GrantableRolesAtBase: []string{"e"}, GrantableRolesAtHq: []string{"f"}, GrantableRolesAtOther: []string{"g"},
	}}})
	checkCorporation(t, client.gotCorporation)
}

func TestRolesHistory_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	changed := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakeCharacterESI{totalPages: 4, rolesHistory: []esiapi.CorporationsCorporationIdRolesHistoryGetInner{
		{CharacterId: 100, IssuerId: 200, ChangedAt: changed, RoleType: "grantable_roles", OldRoles: []string{"Auditor"}, NewRoles: []string{"Director"}},
	}}

	out, err := privateService(t, client, &fakeNames{}).RolesHistory(context.Background(), corporation.RolesHistoryInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.RolesHistoryOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 4, History: []corporation.RoleChange{
		{CharacterID: 100, IssuerID: 200, ChangedAt: changed, RoleType: "grantable_roles", OldRoles: []string{"Auditor"}, NewRoles: []string{"Director"}},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestTitles_MapsFields(t *testing.T) {
	id, name := int64(1), "Officer"
	client := &fakeCharacterESI{titles: []esiapi.CorporationsCorporationIdTitlesGetInner{{TitleId: &id, Name: &name}}}

	out, err := privateService(t, client, &fakeNames{}).Titles(context.Background(), corporation.TitlesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.TitlesOutput{CharacterID: pilot, CorporationID: corp, Titles: []corporation.Title{{TitleID: &id, Name: &name}}})
	checkCorporation(t, client.gotCorporation)
}

func TestDivisions_MapsFields(t *testing.T) {
	one, two := int64(1), int64(2)
	hangar, wallet := "Hangar 1", "Master Wallet"
	client := &fakeCharacterESI{divisions: &esiapi.CorporationsCorporationIdDivisionsGet{
		Hangar: []esiapi.CorporationsCorporationIdDivisionsGetHangarInner{{Division: &one, Name: &hangar}},
		Wallet: []esiapi.CorporationsCorporationIdDivisionsGetWalletInner{{Division: &two, Name: &wallet}},
	}}

	out, err := privateService(t, client, &fakeNames{}).Divisions(context.Background(), corporation.DivisionsInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.DivisionsOutput{
		CharacterID: pilot, CorporationID: corp,
		Hangars: []corporation.Division{{DivisionNumber: &one, Name: &hangar}},
		Wallets: []corporation.Division{{DivisionNumber: &two, Name: &wallet}},
	})
	checkCorporation(t, client.gotCorporation)
}

func TestShareholders_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 2, shareholders: []esiapi.CorporationsCorporationIdShareholdersGetInner{
		{ShareholderId: 100, ShareholderType: "character", ShareCount: 1000},
	}}

	out, err := privateService(t, client, &fakeNames{}).Shareholders(context.Background(), corporation.ShareholdersInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.ShareholdersOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 2, Shareholders: []corporation.Shareholder{
		{ShareholderID: 100, ShareholderType: "character", ShareCount: 1000},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestStandings_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 3, standings: []esiapi.CharactersCharacterIdStandingsGetInner{{FromId: 500001, FromType: "npc_corp", Standing: 5.0}}}

	out, err := privateService(t, client, &fakeNames{}).Standings(context.Background(), corporation.StandingsInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.StandingsOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 3, Standings: []corporation.Standing{
		{FromID: 500001, FromType: "npc_corp", Standing: 5.0},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestFacilities_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{facilities: []esiapi.CorporationsCorporationIdFacilitiesGetInner{{FacilityId: 500, SystemId: 30000142, TypeId: 2502}}}

	out, err := privateService(t, client, &fakeNames{}).Facilities(context.Background(), corporation.FacilitiesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.FacilitiesOutput{CharacterID: pilot, CorporationID: corp, Facilities: []corporation.Facility{
		{FacilityID: 500, SystemID: 30000142, TypeID: 2502},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestFacilities_ResolvesTypeName(t *testing.T) {
	client := &fakeCharacterESI{facilities: []esiapi.CorporationsCorporationIdFacilitiesGetInner{{FacilityId: 1, TypeId: 587}}}
	names := &fakeNames{types: map[int64]string{587: "Rifter"}}

	out, err := privateService(t, client, names).Facilities(context.Background(), corporation.FacilitiesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.FacilitiesOutput{CharacterID: pilot, CorporationID: corp, Facilities: []corporation.Facility{
		{FacilityID: 1, TypeID: 587, TypeName: "Rifter"},
	}})
}

func TestFacilities_ResolvesSystemName(t *testing.T) {
	client := &fakeCharacterESI{facilities: []esiapi.CorporationsCorporationIdFacilitiesGetInner{{FacilityId: 1, SystemId: 30000142}}}
	names := &fakeNames{systems: map[int64]string{30000142: "Jita"}}

	out, err := privateService(t, client, names).Facilities(context.Background(), corporation.FacilitiesInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.FacilitiesOutput{CharacterID: pilot, CorporationID: corp, Facilities: []corporation.Facility{
		{FacilityID: 1, SystemID: 30000142, SystemName: "Jita"},
	}})
}

func TestMedals_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	created := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakeCharacterESI{totalPages: 2, medals: []esiapi.CorporationsCorporationIdMedalsGetInner{
		{CreatedAt: created, CreatorId: 100, Description: "For valor", MedalId: 1, Title: "Valor"},
	}}

	out, err := privateService(t, client, &fakeNames{}).Medals(context.Background(), corporation.MedalsInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MedalsOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 2, Medals: []corporation.Medal{
		{CreatedAt: created, CreatorID: 100, Description: "For valor", MedalID: 1, Title: "Valor"},
	}})
	checkCorporation(t, client.gotCorporation)
}

func TestMedalsIssued_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	issued := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakeCharacterESI{totalPages: 2, medalsIssued: []esiapi.CorporationsCorporationIdMedalsIssuedGetInner{
		{CharacterId: 100, IssuedAt: issued, IssuerId: 200, MedalId: 1, Reason: "Great work", Status: "private"},
	}}

	out, err := privateService(t, client, &fakeNames{}).MedalsIssued(context.Background(), corporation.MedalsIssuedInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, corporation.MedalsIssuedOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 2, Issued: []corporation.MedalIssued{
		{CharacterID: 100, IssuedAt: issued, IssuerID: 200, MedalID: 1, Reason: "Great work", Status: "private"},
	}})
	checkCorporation(t, client.gotCorporation)
}

// The page asked for reaches ESI as given and is echoed back.
func TestPagedLookups_PassPage(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		call func(s *corporation.Service, page int32) (int32, error)
	}{
		{"list_corporation_roles_history", func(s *corporation.Service, page int32) (int32, error) {
			out, err := s.RolesHistory(ctx, corporation.RolesHistoryInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
		{"list_corporation_shareholders", func(s *corporation.Service, page int32) (int32, error) {
			out, err := s.Shareholders(ctx, corporation.ShareholdersInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
		{"list_corporation_standings", func(s *corporation.Service, page int32) (int32, error) {
			out, err := s.Standings(ctx, corporation.StandingsInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
		{"list_corporation_medals", func(s *corporation.Service, page int32) (int32, error) {
			out, err := s.Medals(ctx, corporation.MedalsInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
		{"list_corporation_medals_issued", func(s *corporation.Service, page int32) (int32, error) {
			out, err := s.MedalsIssued(ctx, corporation.MedalsIssuedInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeCharacterESI{}
			page, err := tc.call(privateService(t, client, &fakeNames{}), 3)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if client.gotPage != 3 || page != 3 {
				t.Errorf("ESI got page %d and output has page %d, want 3 and 3", client.gotPage, page)
			}
		})
	}
}

// privateCall runs one lookup as a logged-in character, returning only its
// error. label is the text its errors start with.
type privateCall struct {
	name, label string
	call        func(s *corporation.Service, characterID int32) error
}

func privateCalls() []privateCall {
	ctx := context.Background()
	return []privateCall{
		{"list_corporation_members", "list corporation members", func(s *corporation.Service, id int32) error {
			_, err := s.Members(ctx, corporation.MembersInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"get_corporation_members_limit", "get corporation members limit", func(s *corporation.Service, id int32) error {
			_, err := s.MembersLimit(ctx, corporation.MembersLimitInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_member_titles", "list corporation member titles", func(s *corporation.Service, id int32) error {
			_, err := s.MemberTitles(ctx, corporation.MemberTitlesInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_member_tracking", "list corporation member tracking", func(s *corporation.Service, id int32) error {
			_, err := s.MemberTracking(ctx, corporation.MemberTrackingInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_roles", "list corporation roles", func(s *corporation.Service, id int32) error {
			_, err := s.Roles(ctx, corporation.RolesInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_roles_history", "list corporation roles history", func(s *corporation.Service, id int32) error {
			_, err := s.RolesHistory(ctx, corporation.RolesHistoryInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_titles", "list corporation titles", func(s *corporation.Service, id int32) error {
			_, err := s.Titles(ctx, corporation.TitlesInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"get_corporation_divisions", "get corporation divisions", func(s *corporation.Service, id int32) error {
			_, err := s.Divisions(ctx, corporation.DivisionsInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_shareholders", "list corporation shareholders", func(s *corporation.Service, id int32) error {
			_, err := s.Shareholders(ctx, corporation.ShareholdersInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_standings", "list corporation standings", func(s *corporation.Service, id int32) error {
			_, err := s.Standings(ctx, corporation.StandingsInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_facilities", "list corporation facilities", func(s *corporation.Service, id int32) error {
			_, err := s.Facilities(ctx, corporation.FacilitiesInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_medals", "list corporation medals", func(s *corporation.Service, id int32) error {
			_, err := s.Medals(ctx, corporation.MedalsInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_medals_issued", "list corporation medals issued", func(s *corporation.Service, id int32) error {
			_, err := s.MedalsIssued(ctx, corporation.MedalsIssuedInput{CharacterID: id, CorporationID: corp})
			return err
		}},
	}
}

func TestPrivateLookups_UnknownCharacterOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := corporation.New(neverOpen(t), neverPublic(t), onePilot, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(s, 999), character.ErrNotFound, tc.label+" for character 999: character not found")
		})
	}
}

func TestPrivateLookups_LoadErrorOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := corporation.New(neverOpen(t), neverPublic(t), fakeLoader{err: errBoom}, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(s, pilot), errBoom, "load config: boom")
		})
	}
}

func TestPrivateLookups_PropagateOpenAndESIErrors(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name+"/open", func(t *testing.T) {
			open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
			s := corporation.New(open, neverPublic(t), onePilot, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(s, pilot), errBoom, tc.label+": boom")
		})
		t.Run(tc.name+"/esi", func(t *testing.T) {
			checkErr(t, tc.call(privateService(t, &fakeCharacterESI{err: errBoom}, &fakeNames{}), pilot), errBoom, tc.label+": boom")
		})
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{
		"get_corporation", "list_corporation_members", "list_corporation_titles", "list_corporation_member_titles",
		"list_corporation_roles", "list_corporation_roles_history", "list_corporation_standings", "get_corporation_divisions",
		"list_corporation_shareholders", "list_corporation_medals", "list_corporation_medals_issued", "get_corporation_icons",
		"list_corporation_facilities", "list_corporation_member_tracking", "list_corporation_alliance_history",
		"list_npc_corporations", "get_corporation_members_limit",
	}
	var got []string
	for _, op := range publicService(t, &fakePublicESI{}, &fakeNames{}).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}
