package mining_test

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
	"github.com/rusher2004/new-eden-agent-toolkit/mining"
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
type fakeNames struct{ types, systems, moons map[int64]string }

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
func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}
func (f fakeNames) MoonNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.moons, ids)
}

// fakeESI fakes every ESI call the operations make and records the
// arguments.
type fakeESI struct {
	ledger      []esiapi.CharactersCharacterIdMiningGetInner
	extractions []esiapi.CorporationCorporationIdMiningExtractionsGetInner
	observers   []esiapi.CorporationCorporationIdMiningObserversGetInner
	detail      []esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner
	totalPages  int32
	err         error

	openedFor []int32
	calls     []string
}

func (f *fakeESI) CharacterMining(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdMiningGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CharacterMining page=%d", page))
	return f.ledger, f.totalPages, f.err
}
func (f *fakeESI) CorporationMiningExtractions(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningExtractionsGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CorporationMiningExtractions corp=%d page=%d", corporationID, page))
	return f.extractions, f.totalPages, f.err
}
func (f *fakeESI) CorporationMiningObservers(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CorporationMiningObservers corp=%d page=%d", corporationID, page))
	return f.observers, f.totalPages, f.err
}
func (f *fakeESI) CorporationMiningObserverDetail(_ context.Context, corporationID, observerID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner, int32, error) {
	f.calls = append(f.calls, fmt.Sprintf("CorporationMiningObserverDetail corp=%d observer=%d page=%d", corporationID, observerID, page))
	return f.detail, f.totalPages, f.err
}

// newService builds a Service whose only logged-in character is 7; the opener
// records which character it was asked for.
func newService(fake *fakeESI, names fakeNames) *mining.Service {
	return mining.New(func(_ context.Context, id int32) (*fakeESI, error) {
		fake.openedFor = append(fake.openedFor, id)
		return fake, nil
	}, registry{ids: []int32{7}}, names, names)
}

// run calls the named operation the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *mining.Service, tool, input string) (string, error) {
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
	want := []string{
		"get_corporation_mining_observer_detail", "list_character_mining",
		"list_corporation_mining_extractions", "list_corporation_mining_observers",
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The observerId field names the observer listing through a placeholder the
// adapters fill in.
func TestObserverDetail_InputSchemaNamesTheListingByPlaceholder(t *testing.T) {
	for _, op := range newService(&fakeESI{}, fakeNames{}).Operations() {
		if op.Name != "get_corporation_mining_observer_detail" {
			continue
		}
		props := op.InputSchema().Properties["observerId"]
		if props == nil || props.Description != "the observer ID, from {{op list_corporation_mining_observers}}" {
			t.Errorf("observerId schema = %+v, want the {{op list_corporation_mining_observers}} placeholder", props)
		}
		return
	}
	t.Error("service has no get_corporation_mining_observer_detail operation")
}

func TestLedger_PinsFullOutputWithNamesAndDefaultsPageTo1(t *testing.T) {
	fake := &fakeESI{totalPages: 5, ledger: []esiapi.CharactersCharacterIdMiningGetInner{
		{Date: "2023-01-01", Quantity: 100, SolarSystemId: 30000142, TypeId: 1230},
		{Date: "2023-01-02", Quantity: 7, SolarSystemId: 30000144, TypeId: 34},
	}}
	names := fakeNames{types: map[int64]string{1230: "Veldspar"}, systems: map[int64]string{30000142: "Jita"}}
	got, err := run(t, newService(fake, names), "list_character_mining", `{"characterId":7}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"ledger":[` +
		`{"date":"2023-01-01","quantity":100,"solarSystemId":30000142,"solarSystemName":"Jita","typeId":1230,"typeName":"Veldspar"},` +
		`{"date":"2023-01-02","quantity":7,"solarSystemId":30000144,"typeId":34}],"page":1,"totalPages":5}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.calls, []string{"CharacterMining page=0"}) {
		t.Errorf("opened for %v and called %v, want [7] and one CharacterMining with the page as given (0)", fake.openedFor, fake.calls)
	}
}

func TestLedger_GivenPageIsPassedAndReported(t *testing.T) {
	fake := &fakeESI{totalPages: 9}
	got, err := run(t, newService(fake, fakeNames{}), "list_character_mining", `{"characterId":7,"page":3}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"characterId":7,"ledger":[],"page":3,"totalPages":9}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CharacterMining page=3"}) {
		t.Errorf("calls = %v, want page 3", fake.calls)
	}
}

func TestExtractions_PinsFullOutputWithMoonNameAndPassesTheActingCharacter(t *testing.T) {
	chunk := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	start := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	decay := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	fake := &fakeESI{totalPages: 2, extractions: []esiapi.CorporationCorporationIdMiningExtractionsGetInner{
		{MoonId: 40009087, StructureId: 1000000000001, ChunkArrivalTime: chunk, ExtractionStartTime: start, NaturalDecayTime: decay},
		{MoonId: 40009088, StructureId: 1000000000002, ChunkArrivalTime: chunk, ExtractionStartTime: start, NaturalDecayTime: decay},
	}}
	names := fakeNames{moons: map[int64]string{40009087: "Jita IV - Moon 4"}}
	got, err := run(t, newService(fake, names), "list_corporation_mining_extractions", `{"characterId":7,"corporationId":98000001,"page":2}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"extractions":[` +
		`{"chunkArrivalTime":"2026-08-01T12:00:00Z","extractionStartTime":"2026-07-28T12:00:00Z","moonId":40009087,"moonName":"Jita IV - Moon 4","naturalDecayTime":"2026-08-04T12:00:00Z","structureId":1000000000001},` +
		`{"chunkArrivalTime":"2026-08-01T12:00:00Z","extractionStartTime":"2026-07-28T12:00:00Z","moonId":40009088,"naturalDecayTime":"2026-08-04T12:00:00Z","structureId":1000000000002}],"page":2,"totalPages":2}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.openedFor, []int32{7}) || !slices.Equal(fake.calls, []string{"CorporationMiningExtractions corp=98000001 page=2"}) {
		t.Errorf("opened for %v and called %v, want the acting character 7 and corporation 98000001 page 2", fake.openedFor, fake.calls)
	}
}

func TestObservers_PinsFullOutputAndDefaultsPageTo1(t *testing.T) {
	fake := &fakeESI{totalPages: 1, observers: []esiapi.CorporationCorporationIdMiningObserversGetInner{
		{ObserverId: 900, LastUpdated: "2023-01-01", ObserverType: "structure"},
	}}
	got, err := run(t, newService(fake, fakeNames{}), "list_corporation_mining_observers", `{"characterId":7,"corporationId":98000001}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"observers":[{"lastUpdated":"2023-01-01","observerId":900,"observerType":"structure"}],"page":1,"totalPages":1}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CorporationMiningObservers corp=98000001 page=0"}) {
		t.Errorf("calls = %v, want page as given (0)", fake.calls)
	}
}

func TestObserverDetail_PinsFullOutputWithTypeName(t *testing.T) {
	fake := &fakeESI{totalPages: 3, detail: []esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner{
		{CharacterId: 101, LastUpdated: "2023-01-01", Quantity: 50, RecordedCorporationId: 98000001, TypeId: 1230},
		{CharacterId: 102, LastUpdated: "2023-01-02", Quantity: 5, RecordedCorporationId: 98000002, TypeId: 34},
	}}
	names := fakeNames{types: map[int64]string{1230: "Veldspar"}}
	got, err := run(t, newService(fake, names), "get_corporation_mining_observer_detail", `{"characterId":7,"corporationId":98000001,"observerId":900,"page":2}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"entries":[` +
		`{"characterId":101,"lastUpdated":"2023-01-01","quantity":50,"recordedCorporationId":98000001,"typeId":1230,"typeName":"Veldspar"},` +
		`{"characterId":102,"lastUpdated":"2023-01-02","quantity":5,"recordedCorporationId":98000002,"typeId":34}],"observerId":900,"page":2,"totalPages":3}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if !slices.Equal(fake.calls, []string{"CorporationMiningObserverDetail corp=98000001 observer=900 page=2"}) {
		t.Errorf("calls = %v, want corporation 98000001 observer 900 page 2", fake.calls)
	}
}

func TestObserverDetail_PageDefaultsTo1InTheOutput(t *testing.T) {
	got, err := run(t, newService(&fakeESI{}, fakeNames{}), "get_corporation_mining_observer_detail", `{"characterId":7,"corporationId":98000001,"observerId":900}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := `{"characterId":7,"corporationId":98000001,"entries":[],"observerId":900,"page":1,"totalPages":0}`; got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

var errorCases = []struct {
	tool, input, what, esiText string
}{
	{"list_character_mining", `{"characterId":%d}`, "list character mining", "list character mining: upstream failure"},
	{"list_corporation_mining_extractions", `{"characterId":%d,"corporationId":98000001}`, "list corporation mining extractions", "list corporation mining extractions: upstream failure"},
	{"list_corporation_mining_observers", `{"characterId":%d,"corporationId":98000001}`, "list corporation mining observers", "list corporation mining observers: upstream failure"},
	{"get_corporation_mining_observer_detail", `{"characterId":%d,"corporationId":98000001,"observerId":900}`, "get corporation mining observer detail", "get corporation mining observer detail: upstream failure"},
}

func TestOperations_UnknownCharacterOpensNothing(t *testing.T) {
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			fake := &fakeESI{}
			_, err := run(t, newService(fake, fakeNames{}), tc.tool, fmt.Sprintf(tc.input, 999))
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
	for _, tc := range errorCases {
		t.Run(tc.tool, func(t *testing.T) {
			_, err := run(t, newService(&fakeESI{err: wantErr}, fakeNames{}), tc.tool, fmt.Sprintf(tc.input, 7))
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
	wantErr := errors.New("no refresh token")
	svc := mining.New(func(context.Context, int32) (*fakeESI, error) { return nil, wantErr },
		registry{ids: []int32{7}}, fakeNames{}, fakeNames{})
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
