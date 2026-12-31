package incursion_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/incursion"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

// fakeESI fakes the public incursions call. It fails with err when it is set.
type fakeESI struct {
	incursions []esiapi.IncursionsGetInner
	err        error
}

func (f *fakeESI) Incursions(context.Context) ([]esiapi.IncursionsGetInner, error) {
	return f.incursions, f.err
}

// fakeNames resolves names from fixed maps.
type fakeNames struct {
	constellations, factions, systems map[int64]string
}

func (f fakeNames) ConstellationNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.constellations, ids)
}

func (f fakeNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.factions, ids)
}

func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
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

func service(client *fakeESI, names fakeNames) *incursion.Service {
	return incursion.New(func() *fakeESI { return client }, names)
}

func list(t *testing.T, client *fakeESI, names fakeNames) incursion.ListOutput {
	t.Helper()
	out, err := service(client, names).List(context.Background(), incursion.ListInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	return out
}

func TestList_MapsFields(t *testing.T) {
	client := &fakeESI{incursions: []esiapi.IncursionsGetInner{{
		ConstellationId:      30000001,
		FactionId:            500001,
		HasBoss:              true,
		InfestedSolarSystems: []int64{30000002, 30000003},
		Influence:            0.8,
		StagingSolarSystemId: 30000004,
		State:                "mobilizing",
		Type:                 "minor",
	}}}

	want := incursion.ListOutput{Incursions: []incursion.Incursion{{
		ConstellationID: 30000001, FactionID: 500001, HasBoss: true,
		InfestedSolarSystemIDs: []int64{30000002, 30000003}, Influence: 0.8,
		StagingSolarSystemID: 30000004, State: "mobilizing", Type: "minor",
	}}}
	if got := list(t, client, fakeNames{}); !reflect.DeepEqual(got, want) {
		t.Errorf("out = %+v, want %+v", got, want)
	}
}

func TestList_PropagatesESIError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}, fakeNames{}).List(context.Background(), incursion.ListInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "list incursions: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestList_ResolvesLocationNames(t *testing.T) {
	client := &fakeESI{incursions: []esiapi.IncursionsGetInner{{
		ConstellationId: 20000020, StagingSolarSystemId: 30000142,
		InfestedSolarSystems: []int64{30000142, 30000144},
	}}}
	names := fakeNames{
		constellations: map[int64]string{20000020: "Kimotoro"},
		systems:        map[int64]string{30000142: "Jita", 30000144: "Perimeter"},
	}

	got := list(t, client, names).Incursions[0]
	if got.ConstellationName != "Kimotoro" {
		t.Errorf("ConstellationName = %q, want %q", got.ConstellationName, "Kimotoro")
	}
	if got.StagingSolarSystemName != "Jita" {
		t.Errorf("StagingSolarSystemName = %q, want %q", got.StagingSolarSystemName, "Jita")
	}
	if want := []string{"Jita", "Perimeter"}; !slices.Equal(got.InfestedSolarSystemNames, want) {
		t.Errorf("InfestedSolarSystemNames = %v, want %v", got.InfestedSolarSystemNames, want)
	}
}

func TestList_InfestedSolarSystemNamesSurvivesPartialMiss(t *testing.T) {
	client := &fakeESI{incursions: []esiapi.IncursionsGetInner{{InfestedSolarSystems: []int64{30000142, 999999999, 30000144}}}}
	// 999999999 is deliberately missing: a miss must not shift its neighbors.
	names := fakeNames{systems: map[int64]string{30000142: "Jita", 30000144: "Perimeter"}}

	got := list(t, client, names).Incursions[0].InfestedSolarSystemNames
	if want := []string{"Jita", "", "Perimeter"}; !slices.Equal(got, want) {
		t.Errorf("InfestedSolarSystemNames = %v, want %v", got, want)
	}
}

// Nothing resolving must leave InfestedSolarSystemNames nil, so omitempty drops
// it, rather than serializing an all-empty-string slice a consumer could
// misread as "confirmed unnamed".
func TestList_InfestedSolarSystemNamesNilOnTotalMiss(t *testing.T) {
	client := &fakeESI{incursions: []esiapi.IncursionsGetInner{{InfestedSolarSystems: []int64{999999997, 999999998, 999999999}}}}

	if got := list(t, client, fakeNames{}).Incursions[0].InfestedSolarSystemNames; got != nil {
		t.Errorf("InfestedSolarSystemNames = %v, want nil on a total miss", got)
	}
}

func TestList_ResolvesFactionName(t *testing.T) {
	client := &fakeESI{incursions: []esiapi.IncursionsGetInner{{FactionId: 500001}}}

	out := list(t, client, fakeNames{factions: map[int64]string{500001: "Sansha's Nation"}})
	if len(out.Incursions) != 1 || out.Incursions[0].FactionName != "Sansha's Nation" {
		t.Errorf("Incursions = %+v, want one entry FactionName=%q", out.Incursions, "Sansha's Nation")
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{"list_incursions"}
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
