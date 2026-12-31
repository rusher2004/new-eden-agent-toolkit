package mercenaryden_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/mercenaryden"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// fakeNames resolves the IDs it has a name for and drops the rest, as the SDE
// namers do.
type fakeNames struct{ types, planets map[int64]string }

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
func (f fakeNames) PlanetNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.planets, ids)
}

// fakeESI fakes every ESI call the operations make.
type fakeESI struct {
	dens      []esiapi.CharactersStructuresMercenaryDensListingMercenaryden
	den       *esiapi.CharactersStructuresMercenaryDensDetail
	ops       []esiapi.CharactersMercenaryTacticalOperationsListingOperation
	op        *esiapi.CharactersMercenaryTacticalOperationsDetail
	err       error
	openedFor []int32
	gotDenID  int64
	gotOpID   string
}

func (f *fakeESI) CharacterMercenaryDens(context.Context) ([]esiapi.CharactersStructuresMercenaryDensListingMercenaryden, error) {
	return f.dens, f.err
}
func (f *fakeESI) CharacterMercenaryDenDetail(_ context.Context, id int64) (*esiapi.CharactersStructuresMercenaryDensDetail, error) {
	f.gotDenID = id
	return f.den, f.err
}
func (f *fakeESI) MercenaryTacticalOperations(context.Context) ([]esiapi.CharactersMercenaryTacticalOperationsListingOperation, error) {
	return f.ops, f.err
}
func (f *fakeESI) MercenaryTacticalOperationDetail(_ context.Context, id string) (*esiapi.CharactersMercenaryTacticalOperationsDetail, error) {
	f.gotOpID = id
	return f.op, f.err
}

// newService builds a Service whose only logged-in character is 7; the opener
// records which character it was asked for.
func newService(fake *fakeESI, names fakeNames) *mercenaryden.Service {
	return mercenaryden.New(func(_ context.Context, id int32) (*fakeESI, error) {
		fake.openedFor = append(fake.openedFor, id)
		return fake, nil
	}, registry{ids: []int32{7}}, names, names)
}

// run calls the named operation the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *mercenaryden.Service, tool, input string) (string, error) {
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
	var got []string
	for _, op := range newService(&fakeESI{}, fakeNames{}).Operations() {
		if op.Kind != operation.Read {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
		got = append(got, op.Name)
	}
	want := []string{"get_character_mercenary_den", "get_mercenary_tactical_operation", "list_character_mercenary_dens", "list_mercenary_tactical_operations"}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The operationId field names the listing operation through a placeholder the
// adapters fill in.
func TestGetOperation_InputSchemaNamesTheListingByPlaceholder(t *testing.T) {
	for _, op := range newService(&fakeESI{}, fakeNames{}).Operations() {
		if op.Name != "get_mercenary_tactical_operation" {
			continue
		}
		props := op.InputSchema().Properties["operationId"]
		if props == nil || props.Description != "the operation ID, from {{op list_mercenary_tactical_operations}}" {
			t.Errorf("operationId schema = %+v, want the {{op list_mercenary_tactical_operations}} placeholder", props)
		}
		return
	}
	t.Error("service has no get_mercenary_tactical_operation operation")
}

func TestDens_NamesPlanetsAndPinsFullOutput(t *testing.T) {
	fake := &fakeESI{dens: []esiapi.CharactersStructuresMercenaryDensListingMercenaryden{
		{Id: 1001, PlanetId: 40009086}, {Id: 1002, PlanetId: 40009087},
	}}
	got, err := run(t, newService(fake, fakeNames{planets: map[int64]string{40009086: "Jita IV"}}), "list_character_mercenary_dens", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"dens":[{"id":1001,"planetId":40009086,"planetName":"Jita IV"},{"id":1002,"planetId":40009087}]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("opened for %v, want [7]", fake.openedFor)
	}
}

func TestDen_PinsFullOutputWithTimerAndNames(t *testing.T) {
	end := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	fake := &fakeESI{den: &esiapi.CharactersStructuresMercenaryDensDetail{
		Id: 1001, TypeId: 85230, State: "online",
		Evolution: esiapi.CharactersStructuresMercenaryDensDetailEvolution{
			Anarchy:     esiapi.CharactersStructuresMercenaryDensDetailEvolutionanarchy{Amount: 10, Level: "low"},
			Development: esiapi.CharactersStructuresMercenaryDensDetailEvolutiondevelopment{Amount: 20, Level: "medium"},
		},
		Infomorphs:         esiapi.CharactersStructuresMercenaryDensDetailInfomorphs{Amount: 3},
		ReinforcementTimer: &esiapi.CharactersStructuresMercenaryDensDetailReinforcementtimer{End: end},
		Skyhook:            esiapi.CharactersStructuresMercenaryDensDetailSkyhook{CorporationId: 98000001, Id: 2001, PlanetId: 40000001},
	}}
	svc := newService(fake, fakeNames{types: map[int64]string{85230: "Mercenary Den"}, planets: map[int64]string{40000001: "Jita IV"}})
	got, err := run(t, svc, "get_character_mercenary_den", `{"characterId":7,"mercenaryDenId":1001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"evolution":{"anarchy":{"amount":10,"level":"low"},"development":{"amount":20,"level":"medium"}},"id":1001,"infomorphsAmount":3,"reinforcementEnd":"2026-08-01T00:00:00Z","skyhook":{"corporationId":98000001,"id":2001,"planetId":40000001,"planetName":"Jita IV"},"state":"online","typeId":85230,"typeName":"Mercenary Den"}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if fake.gotDenID != 1001 || !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("asked for den %d as %v, want den 1001 as [7]", fake.gotDenID, fake.openedFor)
	}
}

func TestDen_NoTimerAndNoNamesOmitsThem(t *testing.T) {
	fake := &fakeESI{den: &esiapi.CharactersStructuresMercenaryDensDetail{Id: 1001, TypeId: 85230, State: "offline"}}
	got, err := run(t, newService(fake, fakeNames{}), "get_character_mercenary_den", `{"characterId":7,"mercenaryDenId":1001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"evolution":{"anarchy":{"amount":0,"level":""},"development":{"amount":0,"level":""}},"id":1001,"infomorphsAmount":0,"skyhook":{"corporationId":0,"id":0,"planetId":0},"state":"offline","typeId":85230}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestOperationsList_PinsFullOutputWithNoEnrichment(t *testing.T) {
	fake := &fakeESI{ops: []esiapi.CharactersMercenaryTacticalOperationsListingOperation{{Id: "op-1", MercenaryDenId: 1000}, {Id: "op-2", MercenaryDenId: 1001}}}
	got, err := run(t, newService(fake, fakeNames{}), "list_mercenary_tactical_operations", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"operations":[{"id":"op-1","mercenaryDenId":1000},{"id":"op-2","mercenaryDenId":1001}]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("opened for %v, want [7]", fake.openedFor)
	}
}

func TestOperation_PinsFullOutputWithDungeonName(t *testing.T) {
	fake := &fakeESI{op: &esiapi.CharactersMercenaryTacticalOperationsDetail{
		DungeonTypeId: 30000, MercenaryDenId: 1000, State: "active", Expires: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
	}}
	svc := newService(fake, fakeNames{types: map[int64]string{30000: "Some Dungeon"}})
	got, err := run(t, svc, "get_mercenary_tactical_operation", `{"characterId":7,"operationId":"op-1"}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"dungeonTypeId":30000,"dungeonTypeName":"Some Dungeon","expires":"2026-08-01T00:00:00Z","mercenaryDenId":1000,"operationId":"op-1","state":"active"}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if fake.gotOpID != "op-1" || !slices.Equal(fake.openedFor, []int32{7}) {
		t.Errorf("asked for operation %q as %v, want op-1 as [7]", fake.gotOpID, fake.openedFor)
	}
}

func TestOperation_UnnamedDungeonOmitsTheName(t *testing.T) {
	fake := &fakeESI{op: &esiapi.CharactersMercenaryTacticalOperationsDetail{DungeonTypeId: 30000, MercenaryDenId: 1000, State: "active", Expires: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)}}
	got, err := run(t, newService(fake, fakeNames{}), "get_mercenary_tactical_operation", `{"characterId":7,"operationId":"op-1"}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"dungeonTypeId":30000,"expires":"2026-08-01T00:00:00Z","mercenaryDenId":1000,"operationId":"op-1","state":"active"}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

// errorCases is every operation with the text its failures carry.
var errorCases = []struct {
	tool, input, what, esiText string
}{
	{"list_character_mercenary_dens", `{"characterId":%d}`, "list character mercenary dens", "list character mercenary dens: read mercenary dens: upstream failure"},
	{"get_character_mercenary_den", `{"characterId":%d,"mercenaryDenId":1001}`, "get character mercenary den", "get character mercenary den: read mercenary den 1001: upstream failure"},
	{"list_mercenary_tactical_operations", `{"characterId":%d}`, "list mercenary tactical operations", "list mercenary tactical operations: upstream failure"},
	{"get_mercenary_tactical_operation", `{"characterId":%d,"operationId":"op-1"}`, "get mercenary tactical operation", "get mercenary tactical operation detail: upstream failure"},
}

func input(tmpl string, id int) string { return fmt.Sprintf(tmpl, id) }

func TestOperations_UnknownCharacterOpensNothing(t *testing.T) {
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			fake := &fakeESI{}
			_, err := run(t, newService(fake, fakeNames{}), tc.tool, input(tc.input, 999))
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want wrapping character.ErrNotFound", err)
			}
			if want := tc.what + " for character 999: character not found"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if len(fake.openedFor) != 0 {
				t.Errorf("opened for %v, want no client opened", fake.openedFor)
			}
		})
	}
}

func TestOperations_ESIErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("upstream failure")
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, newService(&fakeESI{err: wantErr}, fakeNames{}), tc.tool, input(tc.input, 7))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if err.Error() != tc.esiText {
				t.Errorf("err = %q, want %q", err, tc.esiText)
			}
		})
	}
}

func TestOperations_OpenErrorIsWrapped(t *testing.T) {
	wantErr := errors.New("keychain locked")
	svc := mercenaryden.New(func(context.Context, int32) (*fakeESI, error) { return nil, wantErr },
		registry{ids: []int32{7}}, fakeNames{}, fakeNames{})
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, svc, tc.tool, input(tc.input, 7))
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapping %v", err, wantErr)
			}
			if want := tc.what + ": keychain locked"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}
