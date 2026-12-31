package alliance_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/alliance"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

const allianceID = int64(99000001)

var errBoom = errors.New("boom")

// fakeESI fakes the public ESI calls, recording the alliance it was asked
// for. Every call fails with err when it is set.
type fakeESI struct {
	ids          []int64
	detail       *esiapi.AlliancesDetail
	corporations []int64
	icons        *esiapi.AlliancesAllianceIdIconsGet
	err          error

	gotAlliance int64
}

func (f *fakeESI) Alliances(context.Context) ([]int64, error) { return f.ids, f.err }

func (f *fakeESI) AllianceDetail(_ context.Context, id int64) (*esiapi.AlliancesDetail, error) {
	f.gotAlliance = id
	return f.detail, f.err
}

func (f *fakeESI) AllianceCorporations(_ context.Context, id int64) ([]int64, error) {
	f.gotAlliance = id
	return f.corporations, f.err
}

func (f *fakeESI) AllianceIcons(_ context.Context, id int64) (*esiapi.AlliancesAllianceIdIconsGet, error) {
	f.gotAlliance = id
	return f.icons, f.err
}

// fakeNames names factions from a fixed map.
type fakeNames struct{ factions map[int64]string }

func (f fakeNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.factions[id]; ok {
			out[id] = n
		}
	}
	return out
}

func service(client *fakeESI, names fakeNames) *alliance.Service {
	return alliance.New(func() *fakeESI { return client }, names)
}

func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestList_ReturnsIDs(t *testing.T) {
	out, err := service(&fakeESI{ids: []int64{99000001, 99000002}}, fakeNames{}).List(context.Background(), alliance.ListInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !reflect.DeepEqual(out, alliance.ListOutput{AllianceIDs: []int64{99000001, 99000002}}) {
		t.Errorf("out = %+v, want AllianceIDs=[99000001 99000002]", out)
	}
}

func TestGet_MapsFields(t *testing.T) {
	execCorp := int64(3)
	founded := time.Date(2010, 1, 2, 3, 4, 5, 0, time.UTC)
	client := &fakeESI{detail: &esiapi.AlliancesDetail{
		Name: "Test Alliance", Ticker: "TEST", CreatorId: 2, CreatorCorporationId: 1,
		DateFounded: founded, ExecutorCorporationId: &execCorp,
	}}

	out, err := service(client, fakeNames{}).Get(context.Background(), alliance.GetInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := alliance.GetOutput{
		AllianceID: allianceID, Name: "Test Alliance", Ticker: "TEST", CreatorID: 2, CreatorCorporationID: 1,
		DateFounded: founded, ExecutorCorporationID: &execCorp,
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
	if client.gotAlliance != allianceID {
		t.Errorf("ESI got alliance %d, want %d", client.gotAlliance, allianceID)
	}
}

func TestGet_ResolvesFactionName(t *testing.T) {
	factionID := int64(500001)
	client := &fakeESI{detail: &esiapi.AlliancesDetail{Name: "Test Alliance", FactionId: &factionID}}

	out, err := service(client, fakeNames{factions: map[int64]string{500001: "Caldari State"}}).Get(context.Background(), alliance.GetInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.FactionName != "Caldari State" {
		t.Errorf("FactionName = %q, want %q", out.FactionName, "Caldari State")
	}
}

func TestGet_UnnamedFactionStaysEmpty(t *testing.T) {
	factionID := int64(500001)
	client := &fakeESI{detail: &esiapi.AlliancesDetail{Name: "Test Alliance", FactionId: &factionID}}

	out, err := service(client, fakeNames{}).Get(context.Background(), alliance.GetInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.FactionName != "" || out.FactionID == nil || *out.FactionID != factionID {
		t.Errorf("out = %+v, want FactionID kept and FactionName empty", out)
	}
}

func TestGet_FactionNameEmptyWhenFactionIDNil(t *testing.T) {
	client := &fakeESI{detail: &esiapi.AlliancesDetail{Name: "Test Alliance"}}

	out, err := service(client, fakeNames{factions: map[int64]string{0: "Nobody"}}).Get(context.Background(), alliance.GetInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.FactionName != "" || out.FactionID != nil {
		t.Errorf("out = %+v, want no faction", out)
	}
}

func TestCorporations_ReturnsIDs(t *testing.T) {
	client := &fakeESI{corporations: []int64{98000001}}

	out, err := service(client, fakeNames{}).Corporations(context.Background(), alliance.CorporationsInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !reflect.DeepEqual(out, alliance.CorporationsOutput{AllianceID: allianceID, CorporationIDs: []int64{98000001}}) {
		t.Errorf("out = %+v, want AllianceID=%d CorporationIDs=[98000001]", out, allianceID)
	}
	if client.gotAlliance != allianceID {
		t.Errorf("ESI got alliance %d, want %d", client.gotAlliance, allianceID)
	}
}

func TestIcons_ReturnsIcons(t *testing.T) {
	url := "https://images.evetech.net/a.png"
	client := &fakeESI{icons: &esiapi.AlliancesAllianceIdIconsGet{Px128x128: &url}}

	out, err := service(client, fakeNames{}).Icons(context.Background(), alliance.IconsInput{AllianceID: allianceID})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !reflect.DeepEqual(out, alliance.IconsOutput{AllianceID: allianceID, Px128x128: &url}) {
		t.Errorf("out = %+v, want AllianceID=%d Px128x128=%q and no Px64x64", out, allianceID, url)
	}
}

func TestLookups_PropagateESIErrors(t *testing.T) {
	ctx := context.Background()
	s := service(&fakeESI{err: errBoom}, fakeNames{})

	_, err := s.List(ctx, alliance.ListInput{})
	checkErr(t, err, "list alliances: boom")
	_, err = s.Get(ctx, alliance.GetInput{AllianceID: allianceID})
	checkErr(t, err, "get alliance detail: boom")
	_, err = s.Corporations(ctx, alliance.CorporationsInput{AllianceID: allianceID})
	checkErr(t, err, "list alliance corporations: boom")
	_, err = s.Icons(ctx, alliance.IconsInput{AllianceID: allianceID})
	checkErr(t, err, "get alliance icons: boom")
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{"list_alliances", "get_alliance", "list_alliance_corporations", "get_alliance_icons"}
	var got []string
	for _, op := range service(&fakeESI{}, fakeNames{}).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}
