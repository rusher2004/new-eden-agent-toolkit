package war_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/war"
)

var errBoom = errors.New("boom")

// fakeESI fakes the public war calls and records what it was asked.
type fakeESI struct {
	wars       []int64
	detail     *esiapi.WarsWarIdGet
	killmails  []esiapi.CharactersCharacterIdKillmailsRecentGetInner
	totalPages int32
	err        error

	gotMaxWarID int64
	gotWarID    int64
	gotPage     int32
}

func (f *fakeESI) Wars(_ context.Context, maxWarID int64) ([]int64, error) {
	f.gotMaxWarID = maxWarID
	return f.wars, f.err
}

func (f *fakeESI) WarDetail(_ context.Context, warID int64) (*esiapi.WarsWarIdGet, error) {
	f.gotWarID = warID
	return f.detail, f.err
}

func (f *fakeESI) WarKillmails(_ context.Context, warID int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	f.gotWarID, f.gotPage = warID, page
	return f.killmails, f.totalPages, f.err
}

func service(c *fakeESI) *war.Service { return war.New(func() *fakeESI { return c }) }

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestList_MapsFields(t *testing.T) {
	c := &fakeESI{wars: []int64{5000, 5001}}
	out, err := service(c).List(context.Background(), war.ListInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"warIds":[5000,5001]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

// An omitted maxWarId reaches ESI as 0 (its "no limit"), and one given is
// passed through.
func TestList_PassesMaxWarID(t *testing.T) {
	c := &fakeESI{}
	if _, err := service(c).List(context.Background(), war.ListInput{}); err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if c.gotMaxWarID != 0 {
		t.Errorf("max war ID = %d, want 0 when omitted", c.gotMaxWarID)
	}
	if _, err := service(c).List(context.Background(), war.ListInput{MaxWarID: 4000}); err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if c.gotMaxWarID != 4000 {
		t.Errorf("max war ID = %d, want 4000", c.gotMaxWarID)
	}
}

func TestList_PropagatesError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}).List(context.Background(), war.ListInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "list wars: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestGet_MapsFields_AllianceAndCorporationParties(t *testing.T) {
	aggressorAlliance := int64(99000001)
	defenderCorp := int64(98000001)
	allyAlliance := int64(99000002)
	allyCorp := int64(98000002)
	declared := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	started := time.Date(2026, 7, 2, 10, 0, 0, 0, time.UTC)
	c := &fakeESI{detail: &esiapi.WarsWarIdGet{
		Id:        5000,
		Aggressor: esiapi.WarsWarIdGetAggressor{AllianceId: &aggressorAlliance, IskDestroyed: 1000000, ShipsKilled: 5},
		Defender:  esiapi.WarsWarIdGetDefender{CorporationId: &defenderCorp, IskDestroyed: 500000, ShipsKilled: 2},
		Allies: []esiapi.WarsWarIdGetAlliesInner{
			{AllianceId: &allyAlliance},
			{CorporationId: &allyCorp},
		},
		Declared: declared, Started: &started, OpenForAllies: true,
	}}

	out, err := service(c).Get(context.Background(), war.GetInput{WarID: 5000})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"warId":5000,` +
		`"aggressor":{"allianceId":99000001,"iskDestroyed":1000000,"shipsKilled":5},` +
		`"defender":{"corporationId":98000001,"iskDestroyed":500000,"shipsKilled":2},` +
		`"allies":[{"allianceId":99000002},{"corporationId":98000002}],` +
		`"declared":"2026-07-01T10:00:00Z","mutual":false,"openForAllies":true,"started":"2026-07-02T10:00:00Z"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
	if c.gotWarID != 5000 {
		t.Errorf("asked for war %d, want 5000", c.gotWarID)
	}
}

// A war with no allies, no start and no end leaves those fields out.
func TestGet_OmitsAbsentFields(t *testing.T) {
	declared := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	c := &fakeESI{detail: &esiapi.WarsWarIdGet{Id: 7, Declared: declared, Mutual: true}}

	out, err := service(c).Get(context.Background(), war.GetInput{WarID: 7})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"warId":7,"aggressor":{"iskDestroyed":0,"shipsKilled":0},"defender":{"iskDestroyed":0,"shipsKilled":0},` +
		`"declared":"2026-07-01T10:00:00Z","mutual":true,"openForAllies":false}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

func TestGet_FinishedAndRetracted(t *testing.T) {
	declared := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	finished := time.Date(2026, 7, 9, 10, 0, 0, 0, time.UTC)
	retracted := time.Date(2026, 7, 8, 10, 0, 0, 0, time.UTC)
	c := &fakeESI{detail: &esiapi.WarsWarIdGet{Id: 8, Declared: declared, Finished: &finished, Retracted: &retracted}}

	out, err := service(c).Get(context.Background(), war.GetInput{WarID: 8})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"warId":8,"aggressor":{"iskDestroyed":0,"shipsKilled":0},"defender":{"iskDestroyed":0,"shipsKilled":0},` +
		`"declared":"2026-07-01T10:00:00Z","finished":"2026-07-09T10:00:00Z","mutual":false,"openForAllies":false,"retracted":"2026-07-08T10:00:00Z"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

func TestGet_PropagatesError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}).Get(context.Background(), war.GetInput{WarID: 5000})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "get war: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func oneKillmail() *fakeESI {
	return &fakeESI{
		killmails:  []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: 90000001, KillmailHash: "abc123"}},
		totalPages: 2,
	}
}

func TestKillmails_MapsFields(t *testing.T) {
	c := oneKillmail()
	out, err := service(c).Killmails(context.Background(), war.KillmailsInput{WarID: 5000, Page: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"killmails":[{"killmailId":90000001,"killmailHash":"abc123"}],"page":1,"totalPages":2}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotWarID != 5000 || c.gotPage != 1 {
		t.Errorf("asked for war %d page %d, want 5000 page 1", c.gotWarID, c.gotPage)
	}
}

func TestKillmails_PassesPageAndShowsIt(t *testing.T) {
	c := oneKillmail()
	out, err := service(c).Killmails(context.Background(), war.KillmailsInput{WarID: 5000, Page: 2})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Page != 2 || out.TotalPages != 2 || c.gotPage != 2 {
		t.Errorf("page shown %d (asked %d), totalPages %d, want 2, 2, 2", out.Page, c.gotPage, out.TotalPages)
	}
}

func TestKillmails_DefaultsPageToOne(t *testing.T) {
	out, err := service(oneKillmail()).Killmails(context.Background(), war.KillmailsInput{WarID: 5000})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Page != 1 {
		t.Errorf("Page = %d, want 1", out.Page)
	}
}

// The page shown used to guard only against 0, echoing a negative page back.
func TestKillmails_NormalizesNegativePageToOne(t *testing.T) {
	out, err := service(oneKillmail()).Killmails(context.Background(), war.KillmailsInput{WarID: 5000, Page: -5})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Page != 1 {
		t.Errorf("Page = %d, want 1 (negative page normalized)", out.Page)
	}
}

func TestKillmails_EmptyListIsAnEmptyArray(t *testing.T) {
	out, err := service(&fakeESI{totalPages: 1}).Killmails(context.Background(), war.KillmailsInput{WarID: 5000})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"killmails":[],"page":1,"totalPages":1}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestKillmails_PropagatesError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}).Killmails(context.Background(), war.KillmailsInput{WarID: 5000})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "list war killmails: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestOperations_AreReadsOnThePublicClient(t *testing.T) {
	ops := service(&fakeESI{}).Operations()
	var names []string
	for _, op := range ops {
		names = append(names, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
	}
	want := []string{"list_wars", "get_war", "list_war_killmails"}
	if len(names) != len(want) {
		t.Fatalf("operations = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("operation %d = %s, want %s", i, names[i], want[i])
		}
	}
}
