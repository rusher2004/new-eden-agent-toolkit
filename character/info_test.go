package character_test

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
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes a logged-in character's ESI calls. Every call fails
// with err when it is set.
type fakeCharacterESI struct {
	agents        []esiapi.CharactersCharacterIdAgentsResearchGetInner
	medals        []esiapi.CharactersCharacterIdMedalsGetInner
	notifications []esiapi.CharactersCharacterIdNotificationsGetInner
	contacts      []esiapi.CharactersCharacterIdNotificationsContactsGetInner
	roles         *esiapi.CharactersCharacterIdRolesGet
	standings     []esiapi.CharactersCharacterIdStandingsGetInner
	titles        []esiapi.CharactersCharacterIdTitlesGetInner
	err           error
}

func (f fakeCharacterESI) CharacterAgentsResearch(context.Context) ([]esiapi.CharactersCharacterIdAgentsResearchGetInner, error) {
	return f.agents, f.err
}

func (f fakeCharacterESI) CharacterMedals(context.Context) ([]esiapi.CharactersCharacterIdMedalsGetInner, error) {
	return f.medals, f.err
}

func (f fakeCharacterESI) CharacterNotifications(context.Context) ([]esiapi.CharactersCharacterIdNotificationsGetInner, error) {
	return f.notifications, f.err
}

func (f fakeCharacterESI) CharacterNotificationContacts(context.Context) ([]esiapi.CharactersCharacterIdNotificationsContactsGetInner, error) {
	return f.contacts, f.err
}

func (f fakeCharacterESI) CharacterRoles(context.Context) (*esiapi.CharactersCharacterIdRolesGet, error) {
	return f.roles, f.err
}

func (f fakeCharacterESI) CharacterStandings(context.Context) ([]esiapi.CharactersCharacterIdStandingsGetInner, error) {
	return f.standings, f.err
}

func (f fakeCharacterESI) CharacterTitles(context.Context) ([]esiapi.CharactersCharacterIdTitlesGetInner, error) {
	return f.titles, f.err
}

// fakePublicESI fakes the public ESI calls, recording the IDs it was asked
// for. Every call fails with err when it is set.
type fakePublicESI struct {
	detail       *esiapi.CharactersDetail
	affiliations []esiapi.CharactersAffiliationPostInner
	history      []esiapi.CharactersCharacterIdCorporationhistoryGetInner
	portrait     *esiapi.CharactersCharacterIdPortraitGet
	err          error
	gotIDs       []int64
}

func (f *fakePublicESI) CharacterDetail(_ context.Context, id int64) (*esiapi.CharactersDetail, error) {
	f.gotIDs = []int64{id}
	return f.detail, f.err
}

func (f *fakePublicESI) CharacterAffiliations(_ context.Context, ids []int64) ([]esiapi.CharactersAffiliationPostInner, error) {
	f.gotIDs = ids
	return f.affiliations, f.err
}

func (f *fakePublicESI) CharacterCorporationHistory(_ context.Context, id int64) ([]esiapi.CharactersCharacterIdCorporationhistoryGetInner, error) {
	f.gotIDs = []int64{id}
	return f.history, f.err
}

func (f *fakePublicESI) CharacterPortrait(_ context.Context, id int64) (*esiapi.CharactersCharacterIdPortraitGet, error) {
	f.gotIDs = []int64{id}
	return f.portrait, f.err
}

// fakeNames resolves names from fixed maps, recording the type IDs asked for.
type fakeNames struct {
	types, races, bloodlines, factions map[int64]string
	gotTypeIDs                         []int64
}

func (f *fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	f.gotTypeIDs = ids
	return pick(f.types, ids)
}

func (f *fakeNames) RaceNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.races, ids)
}

func (f *fakeNames) BloodlineNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.bloodlines, ids)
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

// onePilot is a registry with one logged-in character, 7.
var onePilot = fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}}

// privateInfo returns an Info whose logged-in character's client is client,
// and which fails the test if the client is opened for any character but 7.
func privateInfo(t *testing.T, client fakeCharacterESI, names *fakeNames) *character.Info {
	t.Helper()
	open := func(_ context.Context, id int32) (fakeCharacterESI, error) {
		if id != 7 {
			t.Errorf("client opened for character %d, want 7", id)
		}
		return client, nil
	}
	return character.NewInfo(open, func() *fakePublicESI { return &fakePublicESI{} }, onePilot, names, names)
}

// publicInfo returns an Info whose public client is client, and which fails
// the test if a public lookup opens a character's client.
func publicInfo(t *testing.T, client *fakePublicESI, names *fakeNames) *character.Info {
	t.Helper()
	return character.NewInfo(neverOpen(t), func() *fakePublicESI { return client }, fakeLoader{}, names, names)
}

func neverOpen(t *testing.T) func(context.Context, int32) (fakeCharacterESI, error) {
	return func(context.Context, int32) (fakeCharacterESI, error) {
		t.Error("no character ESI client should be opened")
		return fakeCharacterESI{}, errBoom
	}
}

func TestGet_ReturnsDetail(t *testing.T) {
	alliance, security := int64(99000001), 4.5
	description, title := "Bio", "CEO"
	birthday := time.Date(2015, 3, 24, 11, 37, 0, 0, time.UTC)
	client := &fakePublicESI{detail: &esiapi.CharactersDetail{
		Name: "Test Character", CorporationId: 98000001, AllianceId: &alliance, Birthday: birthday,
		BloodlineId: 3, RaceId: 2, Gender: "male", SecurityStatus: &security, Description: &description,
		CorporationTitle: &title, AchievementScore: 12,
	}}

	out, err := publicInfo(t, client, &fakeNames{}).Get(context.Background(), character.GetInput{CharacterID: 998877})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	want := character.GetOutput{
		CharacterID: 998877, Name: "Test Character", CorporationID: 98000001, AllianceID: &alliance, Birthday: birthday,
		BloodlineID: 3, RaceID: 2, Gender: "male", SecurityStatus: &security, Description: &description,
		Title: &title, AchievementScore: 12,
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
	if !slices.Equal(client.gotIDs, []int64{998877}) {
		t.Errorf("ESI got ids = %v, want [998877]", client.gotIDs)
	}
}

func TestGet_ResolvesFactionRaceBloodlineNames(t *testing.T) {
	factionID := int64(500001)
	client := &fakePublicESI{detail: &esiapi.CharactersDetail{FactionId: &factionID, BloodlineId: 1, RaceId: 1}}
	names := &fakeNames{
		factions:   map[int64]string{500001: "Caldari State"},
		races:      map[int64]string{1: "Caldari"},
		bloodlines: map[int64]string{1: "Deteis"},
	}

	out, err := publicInfo(t, client, names).Get(context.Background(), character.GetInput{CharacterID: 998877})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if out.FactionName != "Caldari State" {
		t.Errorf("FactionName = %q, want %q", out.FactionName, "Caldari State")
	}
	if out.RaceName != "Caldari" {
		t.Errorf("RaceName = %q, want %q", out.RaceName, "Caldari")
	}
	if out.BloodlineName != "Deteis" {
		t.Errorf("BloodlineName = %q, want %q", out.BloodlineName, "Deteis")
	}
}

func TestGet_FactionNameEmptyWhenFactionIDNil(t *testing.T) {
	client := &fakePublicESI{detail: &esiapi.CharactersDetail{BloodlineId: 1, RaceId: 1}}
	names := &fakeNames{factions: map[int64]string{0: "Nobody", 1: "Nobody"}}

	out, err := publicInfo(t, client, names).Get(context.Background(), character.GetInput{CharacterID: 998877})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if out.FactionName != "" {
		t.Errorf("FactionName = %q, want empty when FactionID is nil", out.FactionName)
	}
}

func TestInfoAffiliations_ReturnsAffiliations(t *testing.T) {
	client := &fakePublicESI{affiliations: []esiapi.CharactersAffiliationPostInner{{CharacterId: 998877, CorporationId: 98000001}}}

	out, err := publicInfo(t, client, &fakeNames{}).Affiliations(context.Background(), character.AffiliationsInput{CharacterIDs: []int64{998877}})
	if err != nil {
		t.Fatalf("Affiliations returned error: %v", err)
	}
	if !slices.Equal(client.gotIDs, []int64{998877}) {
		t.Errorf("ESI got ids = %v, want [998877]", client.gotIDs)
	}
	if len(out.Affiliations) != 1 || out.Affiliations[0].CharacterID != 998877 || out.Affiliations[0].CorporationID != 98000001 {
		t.Errorf("out = %+v, want one affiliation with CharacterID=998877 CorporationID=98000001", out)
	}
}

// Only the characters in a faction get a faction name.
func TestInfoAffiliations_ResolvesFactionName(t *testing.T) {
	factionID := int64(500001)
	client := &fakePublicESI{affiliations: []esiapi.CharactersAffiliationPostInner{
		{CharacterId: 998877, CorporationId: 98000001, FactionId: &factionID},
		{CharacterId: 998878, CorporationId: 98000001},
	}}
	names := &fakeNames{factions: map[int64]string{500001: "Caldari State"}}

	out, err := publicInfo(t, client, names).Affiliations(context.Background(), character.AffiliationsInput{CharacterIDs: []int64{998877, 998878}})
	if err != nil {
		t.Fatalf("Affiliations returned error: %v", err)
	}
	if len(out.Affiliations) != 2 || out.Affiliations[0].FactionName != "Caldari State" || out.Affiliations[1].FactionName != "" {
		t.Errorf("Affiliations = %+v, want FactionName=%q on the first only", out.Affiliations, "Caldari State")
	}
}

// The package function is what the planners call: affiliations without names.
func TestAffiliations(t *testing.T) {
	alliance, faction := int64(99000001), int64(500001)
	client := &fakePublicESI{affiliations: []esiapi.CharactersAffiliationPostInner{
		{CharacterId: 7, CorporationId: 98000001, AllianceId: &alliance, FactionId: &faction},
	}}

	got, err := character.Affiliations(context.Background(), client, []int64{7})
	if err != nil {
		t.Fatalf("Affiliations returned error: %v", err)
	}
	want := []character.Affiliation{{CharacterID: 7, CorporationID: 98000001, AllianceID: &alliance, FactionID: &faction}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if _, err := character.Affiliations(context.Background(), &fakePublicESI{err: errBoom}, []int64{7}); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want wrapping errBoom", err)
	}
}

func TestCorporationHistory_ReturnsHistory(t *testing.T) {
	deleted := true
	start := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakePublicESI{history: []esiapi.CharactersCharacterIdCorporationhistoryGetInner{
		{CorporationId: 98000001, RecordId: 1, StartDate: start, IsDeleted: &deleted},
	}}

	out, err := publicInfo(t, client, &fakeNames{}).CorporationHistory(context.Background(), character.CorporationHistoryInput{CharacterID: 998877})
	if err != nil {
		t.Fatalf("CorporationHistory returned error: %v", err)
	}
	if !slices.Equal(client.gotIDs, []int64{998877}) {
		t.Errorf("ESI was asked for characters %v, want [998877]", client.gotIDs)
	}
	want := character.CorporationHistoryOutput{CharacterID: 998877, History: []character.CorporationHistoryEntry{
		{CorporationID: 98000001, RecordID: 1, StartDate: start, IsDeleted: &deleted},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestPortrait_ReturnsPortrait(t *testing.T) {
	a, b, c, d := "https://images.evetech.net/64", "https://images.evetech.net/128", "https://images.evetech.net/256", "https://images.evetech.net/512"
	client := &fakePublicESI{portrait: &esiapi.CharactersCharacterIdPortraitGet{Px64x64: &a, Px128x128: &b, Px256x256: &c, Px512x512: &d}}

	out, err := publicInfo(t, client, &fakeNames{}).Portrait(context.Background(), character.PortraitInput{CharacterID: 998877})
	if err != nil {
		t.Fatalf("Portrait returned error: %v", err)
	}
	if !slices.Equal(client.gotIDs, []int64{998877}) {
		t.Errorf("ESI was asked for characters %v, want [998877]", client.gotIDs)
	}
	want := character.PortraitOutput{CharacterID: 998877, Px64x64: &a, Px128x128: &b, Px256x256: &c, Px512x512: &d}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestAgentsResearch_ReturnsAgents(t *testing.T) {
	started := time.Date(2021, 1, 2, 3, 4, 5, 0, time.UTC)
	client := fakeCharacterESI{agents: []esiapi.CharactersCharacterIdAgentsResearchGetInner{
		{AgentId: 1, SkillTypeId: 3403, PointsPerDay: 2.5, RemainderPoints: 10.25, StartedAt: started},
	}}

	out, err := privateInfo(t, client, &fakeNames{}).AgentsResearch(context.Background(), character.AgentsResearchInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("AgentsResearch returned error: %v", err)
	}
	want := character.AgentsResearchOutput{CharacterID: 7, Agents: []character.AgentResearch{
		{AgentID: 1, SkillTypeID: 3403, PointsPerDay: 2.5, RemainderPoints: 10.25, StartedAt: started},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestAgentsResearch_ResolvesSkillTypeName(t *testing.T) {
	client := fakeCharacterESI{agents: []esiapi.CharactersCharacterIdAgentsResearchGetInner{{AgentId: 1, SkillTypeId: 3403}}}
	names := &fakeNames{types: map[int64]string{3403: "Mining"}}

	out, err := privateInfo(t, client, names).AgentsResearch(context.Background(), character.AgentsResearchInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("AgentsResearch returned error: %v", err)
	}
	if !slices.Equal(names.gotTypeIDs, []int64{3403}) {
		t.Errorf("TypeNames got ids = %v, want [3403]", names.gotTypeIDs)
	}
	if out.Agents[0].SkillTypeName != "Mining" {
		t.Errorf("SkillTypeName = %q, want %q", out.Agents[0].SkillTypeName, "Mining")
	}
}

func TestMedals_ReturnsMedals(t *testing.T) {
	color := int64(-1)
	date := time.Date(2022, 1, 2, 3, 4, 5, 0, time.UTC)
	client := fakeCharacterESI{medals: []esiapi.CharactersCharacterIdMedalsGetInner{{
		MedalId: 1, CorporationId: 98000001, IssuerId: 5, Date: date, Description: "For valor", Reason: "Brave",
		Status: "public", Title: "Title",
		Graphics: []esiapi.CharactersCharacterIdMedalsGetInnerGraphicsInner{{Graphic: "caldari.1_1", Layer: 2, Part: 1, Color: &color}},
	}}}

	out, err := privateInfo(t, client, &fakeNames{}).Medals(context.Background(), character.MedalsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Medals returned error: %v", err)
	}
	want := character.MedalsOutput{CharacterID: 7, Medals: []character.Medal{{
		MedalID: 1, CorporationID: 98000001, IssuerID: 5, Date: date, Description: "For valor", Reason: "Brave",
		Status: "public", Title: "Title",
		Graphics: []character.MedalGraphic{{Graphic: "caldari.1_1", Layer: 2, Part: 1, Color: &color}},
	}}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestNotifications_ReturnsNotifications(t *testing.T) {
	read, text := true, "body"
	at := time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)
	client := fakeCharacterESI{notifications: []esiapi.CharactersCharacterIdNotificationsGetInner{
		{NotificationId: 1, SenderId: 2, SenderType: "corporation", Type: "CorpAllBillMsg", Timestamp: at, IsRead: &read, Text: &text},
	}}

	out, err := privateInfo(t, client, &fakeNames{}).Notifications(context.Background(), character.NotificationsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Notifications returned error: %v", err)
	}
	want := character.NotificationsOutput{CharacterID: 7, Notifications: []character.Notification{
		{NotificationID: 1, SenderID: 2, SenderType: "corporation", Type: "CorpAllBillMsg", Timestamp: at, IsRead: &read, Text: &text},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestNotificationContacts_ReturnsNotifications(t *testing.T) {
	at := time.Date(2023, 1, 2, 3, 4, 5, 0, time.UTC)
	client := fakeCharacterESI{contacts: []esiapi.CharactersCharacterIdNotificationsContactsGetInner{
		{NotificationId: 1, SenderCharacterId: 2, SendDate: at, StandingLevel: 5, Message: "hi"},
	}}

	out, err := privateInfo(t, client, &fakeNames{}).NotificationContacts(context.Background(), character.NotificationContactsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("NotificationContacts returned error: %v", err)
	}
	want := character.NotificationContactsOutput{CharacterID: 7, Notifications: []character.ContactNotification{
		{NotificationID: 1, SenderCharacterID: 2, SendDate: at, StandingLevel: 5, Message: "hi"},
	}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestRoles_ReturnsRoles(t *testing.T) {
	client := fakeCharacterESI{roles: &esiapi.CharactersCharacterIdRolesGet{
		Roles: []string{"Director"}, RolesAtBase: []string{"Hangar_Take_1"}, RolesAtHq: []string{"Hangar_Take_2"}, RolesAtOther: []string{"Hangar_Take_3"},
	}}

	out, err := privateInfo(t, client, &fakeNames{}).Roles(context.Background(), character.RolesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Roles returned error: %v", err)
	}
	want := character.RolesOutput{
		CharacterID: 7, Roles: []string{"Director"}, RolesAtBase: []string{"Hangar_Take_1"}, RolesAtHq: []string{"Hangar_Take_2"}, RolesAtOther: []string{"Hangar_Take_3"},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestStandings_ReturnsStandings(t *testing.T) {
	client := fakeCharacterESI{standings: []esiapi.CharactersCharacterIdStandingsGetInner{{FromId: 500001, FromType: "faction", Standing: 5.5}}}

	out, err := privateInfo(t, client, &fakeNames{}).Standings(context.Background(), character.StandingsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Standings returned error: %v", err)
	}
	want := character.StandingsOutput{CharacterID: 7, Standings: []character.Standing{{FromID: 500001, FromType: "faction", Standing: 5.5}}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestTitles_ReturnsTitles(t *testing.T) {
	id, name := int64(1), "CEO"
	client := fakeCharacterESI{titles: []esiapi.CharactersCharacterIdTitlesGetInner{{TitleId: &id, Name: &name}}}

	out, err := privateInfo(t, client, &fakeNames{}).Titles(context.Background(), character.TitlesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Titles returned error: %v", err)
	}
	want := character.TitlesOutput{CharacterID: 7, Titles: []character.Title{{TitleID: &id, Name: &name}}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

// privateCall runs one logged-in character's lookup, returning only its error.
// label is the text its errors start with.
type privateCall struct {
	name, label string
	call        func(i *character.Info, characterID int32) error
}

func privateCalls() []privateCall {
	ctx := context.Background()
	return []privateCall{
		{"list_character_agents_research", "list character agents research", func(i *character.Info, id int32) error {
			_, err := i.AgentsResearch(ctx, character.AgentsResearchInput{CharacterID: id})
			return err
		}},
		{"list_character_medals", "list character medals", func(i *character.Info, id int32) error {
			_, err := i.Medals(ctx, character.MedalsInput{CharacterID: id})
			return err
		}},
		{"list_character_notifications", "list character notifications", func(i *character.Info, id int32) error {
			_, err := i.Notifications(ctx, character.NotificationsInput{CharacterID: id})
			return err
		}},
		{"list_character_notification_contacts", "list character notification contacts", func(i *character.Info, id int32) error {
			_, err := i.NotificationContacts(ctx, character.NotificationContactsInput{CharacterID: id})
			return err
		}},
		{"get_character_roles", "get character roles", func(i *character.Info, id int32) error {
			_, err := i.Roles(ctx, character.RolesInput{CharacterID: id})
			return err
		}},
		{"list_character_standings", "list character standings", func(i *character.Info, id int32) error {
			_, err := i.Standings(ctx, character.StandingsInput{CharacterID: id})
			return err
		}},
		{"list_character_titles", "list character titles", func(i *character.Info, id int32) error {
			_, err := i.Titles(ctx, character.TitlesInput{CharacterID: id})
			return err
		}},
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

func TestPrivateLookups_UnknownCharacterOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			info := character.NewInfo(neverOpen(t), func() *fakePublicESI { return &fakePublicESI{} }, onePilot, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(info, 999), character.ErrNotFound, tc.label+" for character 999: character not found")
		})
	}
}

func TestPrivateLookups_LoadErrorOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			info := character.NewInfo(neverOpen(t), func() *fakePublicESI { return &fakePublicESI{} }, fakeLoader{err: errBoom}, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(info, 7), errBoom, "load config: boom")
		})
	}
}

func TestPrivateLookups_PropagateOpenAndESIErrors(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name+"/open", func(t *testing.T) {
			open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
			info := character.NewInfo(open, func() *fakePublicESI { return &fakePublicESI{} }, onePilot, &fakeNames{}, &fakeNames{})
			checkErr(t, tc.call(info, 7), errBoom, tc.label+": boom")
		})
		t.Run(tc.name+"/esi", func(t *testing.T) {
			checkErr(t, tc.call(privateInfo(t, fakeCharacterESI{err: errBoom}, &fakeNames{}), 7), errBoom, tc.label+": boom")
		})
	}
}

func TestPublicLookups_PropagateESIErrors(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, label string
		call        func(*character.Info) error
	}{
		{"get_character", "get character", func(i *character.Info) error {
			_, err := i.Get(ctx, character.GetInput{CharacterID: 998877})
			return err
		}},
		{"get_character_affiliations", "get character affiliations", func(i *character.Info) error {
			_, err := i.Affiliations(ctx, character.AffiliationsInput{CharacterIDs: []int64{998877}})
			return err
		}},
		{"list_character_corporation_history", "list character corporation history", func(i *character.Info) error {
			_, err := i.CorporationHistory(ctx, character.CorporationHistoryInput{CharacterID: 998877})
			return err
		}},
		{"get_character_portrait", "get character portrait", func(i *character.Info) error {
			_, err := i.Portrait(ctx, character.PortraitInput{CharacterID: 998877})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkErr(t, tc.call(publicInfo(t, &fakePublicESI{err: errBoom}, &fakeNames{})), errBoom, tc.label+": boom")
		})
	}
}

func TestInfoOperations_NamesAndKinds(t *testing.T) {
	want := []string{
		"get_character", "get_character_affiliations", "list_character_corporation_history", "get_character_portrait",
		"list_character_agents_research", "list_character_medals", "list_character_notifications",
		"list_character_notification_contacts", "get_character_roles", "list_character_standings", "list_character_titles",
	}
	var got []string
	for _, op := range privateInfo(t, fakeCharacterESI{}, &fakeNames{}).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}
