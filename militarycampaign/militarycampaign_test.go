package militarycampaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/militarycampaign"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the private calls and records what it was asked.
type fakeCharacterESI struct {
	objectives    []esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective
	cursor        *esiapi.Cursor
	participation *esiapi.CharactersMilitaryCampaignsObjectivesParticipation
	err           error

	gotAfter, gotBefore string
	gotLimit            int64
	gotObjectiveID      string
}

func (f *fakeCharacterESI) CharacterMilitaryCampaignObjectives(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective, *esiapi.Cursor, error) {
	f.gotAfter, f.gotBefore, f.gotLimit = after, before, limit
	return f.objectives, f.cursor, f.err
}

func (f *fakeCharacterESI) CharacterMilitaryCampaignObjectiveParticipation(_ context.Context, objectiveID string) (*esiapi.CharactersMilitaryCampaignsObjectivesParticipation, error) {
	f.gotObjectiveID = objectiveID
	return f.participation, f.err
}

// fakePublicESI fakes the public calls and records what it was asked.
type fakePublicESI struct {
	campaigns  []esiapi.MilitaryCampaignsDetailCampaign
	detail     *esiapi.MilitaryCampaignsDetail
	objectives []esiapi.MilitaryCampaignsObjectivesDetailObjective
	cursor     *esiapi.Cursor
	objective  *esiapi.MilitaryCampaignsObjectivesDetail
	err        error

	gotCampaignID, gotObjectiveID string
	gotAfter, gotBefore           string
	gotLimit                      int64
}

func (f *fakePublicESI) MilitaryCampaigns(context.Context) ([]esiapi.MilitaryCampaignsDetailCampaign, error) {
	return f.campaigns, f.err
}

func (f *fakePublicESI) MilitaryCampaignDetail(_ context.Context, campaignID string) (*esiapi.MilitaryCampaignsDetail, error) {
	f.gotCampaignID = campaignID
	return f.detail, f.err
}

func (f *fakePublicESI) MilitaryCampaignObjectives(_ context.Context, campaignID, after, before string, limit int64) ([]esiapi.MilitaryCampaignsObjectivesDetailObjective, *esiapi.Cursor, error) {
	f.gotCampaignID, f.gotAfter, f.gotBefore, f.gotLimit = campaignID, after, before, limit
	return f.objectives, f.cursor, f.err
}

func (f *fakePublicESI) MilitaryCampaignObjectiveDetail(_ context.Context, campaignID, objectiveID string) (*esiapi.MilitaryCampaignsObjectivesDetail, error) {
	f.gotCampaignID, f.gotObjectiveID = campaignID, objectiveID
	return f.objective, f.err
}

func storeWithPilot(t *testing.T) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func service(t *testing.T, c *fakeCharacterESI, p *fakePublicESI) *militarycampaign.Service {
	t.Helper()
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return c, nil }
	return militarycampaign.New(open, func() *fakePublicESI { return p }, storeWithPilot(t))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestList_MapsFields(t *testing.T) {
	started := time.Date(2026, 6, 9, 11, 0, 0, 0, time.UTC)
	p := &fakePublicESI{campaigns: []esiapi.MilitaryCampaignsDetailCampaign{
		{Id: "camp-1", State: "Active", Progress: 12, Started: &started},
		{Id: "camp-2", State: "Completed", Progress: 30, Started: &started, Finished: &started},
	}}

	out, err := service(t, &fakeCharacterESI{}, p).List(context.Background(), militarycampaign.ListInput{})
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	want := `{"campaigns":[` +
		`{"campaignId":"camp-1","state":"Active","progress":12,"started":"2026-06-09T11:00:00Z"},` +
		`{"campaignId":"camp-2","state":"Completed","progress":30,"started":"2026-06-09T11:00:00Z","finished":"2026-06-09T11:00:00Z"}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestGet_MapsFields(t *testing.T) {
	p := &fakePublicESI{detail: &esiapi.MilitaryCampaignsDetail{Id: "camp-1", State: "Completed", Progress: 30}}

	out, err := service(t, &fakeCharacterESI{}, p).Get(context.Background(), militarycampaign.GetInput{CampaignID: "camp-1"})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"campaignId":"camp-1","state":"Completed","progress":30}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotCampaignID != "camp-1" {
		t.Errorf("asked about campaign %q, want camp-1", p.gotCampaignID)
	}
}

func TestObjectives_MapsFieldsAndForwardsCursor(t *testing.T) {
	next := "next-cursor"
	p := &fakePublicESI{
		objectives: []esiapi.MilitaryCampaignsObjectivesDetailObjective{{
			Id: "obj-1", State: "Active", Progress: 48700, LastModified: time.Unix(1000, 0).UTC(),
			Participants: esiapi.MilitaryCampaignsObjectivesDetailParticipants{Total: 667, Committed: 585, Contributors: 59},
		}},
		cursor: &esiapi.Cursor{After: &next},
	}

	out, err := service(t, &fakeCharacterESI{}, p).Objectives(context.Background(),
		militarycampaign.ObjectivesInput{CampaignID: "camp-1", After: "a", Limit: 20})
	if err != nil {
		t.Fatalf("Objectives returned error: %v", err)
	}
	want := `{"campaignId":"camp-1","objectives":[{"objectiveId":"obj-1","state":"Active","progress":48700,` +
		`"participants":{"total":667,"committed":585,"contributors":59},"lastModified":"1970-01-01T00:16:40Z"}],"nextAfter":"next-cursor"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotCampaignID != "camp-1" || p.gotAfter != "a" || p.gotBefore != "" || p.gotLimit != 20 {
		t.Errorf("forwarded campaign=%q after=%q before=%q limit=%d, want camp-1/a/\"\"/20", p.gotCampaignID, p.gotAfter, p.gotBefore, p.gotLimit)
	}
}

// With no cursor from ESI neither next cursor is present, and a before cursor
// is forwarded as given.
func TestObjectives_NoCursorStaysAbsent(t *testing.T) {
	p := &fakePublicESI{}

	out, err := service(t, &fakeCharacterESI{}, p).Objectives(context.Background(),
		militarycampaign.ObjectivesInput{CampaignID: "camp-1", Before: "b"})
	if err != nil {
		t.Fatalf("Objectives returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"campaignId":"camp-1","objectives":[]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotBefore != "b" || p.gotAfter != "" || p.gotLimit != 0 {
		t.Errorf("forwarded after=%q before=%q limit=%d, want \"\"/b/0", p.gotAfter, p.gotBefore, p.gotLimit)
	}
}

func TestObjective_MapsFields(t *testing.T) {
	p := &fakePublicESI{objective: &esiapi.MilitaryCampaignsObjectivesDetail{
		Id: "obj-1", State: "Completed", Progress: 100,
		Participants: esiapi.MilitaryCampaignsObjectivesDetailParticipants{Total: 10, Contributors: 8},
	}}

	out, err := service(t, &fakeCharacterESI{}, p).Objective(context.Background(),
		militarycampaign.ObjectiveInput{CampaignID: "camp-1", ObjectiveID: "obj-1"})
	if err != nil {
		t.Fatalf("Objective returned error: %v", err)
	}
	want := `{"campaignId":"camp-1","objectiveId":"obj-1","state":"Completed","progress":100,` +
		`"participants":{"total":10,"committed":0,"contributors":8},"lastModified":"0001-01-01T00:00:00Z"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotCampaignID != "camp-1" || p.gotObjectiveID != "obj-1" {
		t.Errorf("asked about %q/%q, want camp-1/obj-1", p.gotCampaignID, p.gotObjectiveID)
	}
}

func TestCharacterObjectives_MapsFieldsAndForwardsCursor(t *testing.T) {
	before := "prev"
	c := &fakeCharacterESI{
		objectives: []esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective{
			{Id: "obj-1", CampaignId: "camp-1", Contributed: 42, IsCommitted: true, LastModified: time.Unix(1000, 0).UTC()},
		},
		cursor: &esiapi.Cursor{Before: &before},
	}

	out, err := service(t, c, &fakePublicESI{}).CharacterObjectives(context.Background(),
		militarycampaign.CharacterObjectivesInput{CharacterID: 7, After: "a", Before: "b", Limit: 30})
	if err != nil {
		t.Fatalf("CharacterObjectives returned error: %v", err)
	}
	want := `{"characterId":7,"objectives":[{"objectiveId":"obj-1","campaignId":"camp-1","contributed":42,"isCommitted":true,"lastModified":"1970-01-01T00:16:40Z"}],"nextBefore":"prev"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotAfter != "a" || c.gotBefore != "b" || c.gotLimit != 30 {
		t.Errorf("forwarded after=%q before=%q limit=%d, want a/b/30", c.gotAfter, c.gotBefore, c.gotLimit)
	}
}

func TestCharacterObjectives_NoCursorStaysAbsent(t *testing.T) {
	c := &fakeCharacterESI{objectives: []esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective{
		{Id: "obj-1", CampaignId: "camp-1", Contributed: 42, IsCommitted: true},
	}}

	out, err := service(t, c, &fakePublicESI{}).CharacterObjectives(context.Background(),
		militarycampaign.CharacterObjectivesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterObjectives returned error: %v", err)
	}
	want := `{"characterId":7,"objectives":[{"objectiveId":"obj-1","campaignId":"camp-1","contributed":42,"isCommitted":true,"lastModified":"0001-01-01T00:00:00Z"}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestParticipation_MapsFields(t *testing.T) {
	c := &fakeCharacterESI{participation: &esiapi.CharactersMilitaryCampaignsObjectivesParticipation{
		Id: "obj-1", CampaignId: "camp-1", Contributed: 5,
	}}

	out, err := service(t, c, &fakePublicESI{}).Participation(context.Background(),
		militarycampaign.ParticipationInput{CharacterID: 7, ObjectiveID: "obj-1"})
	if err != nil {
		t.Fatalf("Participation returned error: %v", err)
	}
	want := `{"characterId":7,"objectiveId":"obj-1","campaignId":"camp-1","contributed":5,"isCommitted":false,"lastModified":"0001-01-01T00:00:00Z"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotObjectiveID != "obj-1" {
		t.Errorf("asked about objective %q, want obj-1", c.gotObjectiveID)
	}
}

func TestPrivateOperations_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	open := func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Fatal("no ESI client should be opened for an unknown character")
		return nil, nil
	}
	svc := militarycampaign.New(open, func() *fakePublicESI { return &fakePublicESI{} }, store)
	ctx := context.Background()

	_, err := svc.CharacterObjectives(ctx, militarycampaign.CharacterObjectivesInput{CharacterID: 999})
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("CharacterObjectives err = %v, want wrapping character.ErrNotFound", err)
	}
	if want := "list character military campaign objectives for character 999: character not found"; err.Error() != want {
		t.Errorf("CharacterObjectives err = %q, want %q", err, want)
	}
	_, err = svc.Participation(ctx, militarycampaign.ParticipationInput{CharacterID: 999, ObjectiveID: "o"})
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("Participation err = %v, want wrapping character.ErrNotFound", err)
	}
}

// A failed ESI client build is reported, wrapped so errors.Is finds the cause.
func TestPrivateOperations_PropagateOpenError(t *testing.T) {
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	svc := militarycampaign.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t))
	ctx := context.Background()

	if _, err := svc.CharacterObjectives(ctx, militarycampaign.CharacterObjectivesInput{CharacterID: 7}); !errors.Is(err, errBoom) {
		t.Errorf("CharacterObjectives err = %v, want wrapping errBoom", err)
	}
	if _, err := svc.Participation(ctx, militarycampaign.ParticipationInput{CharacterID: 7, ObjectiveID: "o"}); !errors.Is(err, errBoom) {
		t.Errorf("Participation err = %v, want wrapping errBoom", err)
	}
}

func TestOperations_PropagateESIErrors(t *testing.T) {
	svc := service(t, &fakeCharacterESI{err: errBoom}, &fakePublicESI{err: errBoom})
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"list_military_campaigns": func() error {
			_, err := svc.List(ctx, militarycampaign.ListInput{})
			return err
		},
		"get_military_campaign": func() error {
			_, err := svc.Get(ctx, militarycampaign.GetInput{CampaignID: "c"})
			return err
		},
		"list_military_campaign_objectives": func() error {
			_, err := svc.Objectives(ctx, militarycampaign.ObjectivesInput{CampaignID: "c"})
			return err
		},
		"get_military_campaign_objective": func() error {
			_, err := svc.Objective(ctx, militarycampaign.ObjectiveInput{CampaignID: "c", ObjectiveID: "o"})
			return err
		},
		"list_character_military_campaign_objectives": func() error {
			_, err := svc.CharacterObjectives(ctx, militarycampaign.CharacterObjectivesInput{CharacterID: 7})
			return err
		},
		"get_character_military_campaign_objective_participation": func() error {
			_, err := svc.Participation(ctx, militarycampaign.ParticipationInput{CharacterID: 7, ObjectiveID: "o"})
			return err
		},
	} {
		if err := call(); !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want wrapping errBoom", name, err)
		}
	}
}
