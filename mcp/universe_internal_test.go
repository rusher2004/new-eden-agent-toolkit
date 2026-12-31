package mcp

import (
	"context"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// --- get_universe_structure (private -- the only private tool in this batch) ---

func TestGetUniverseStructureHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := fakeUniverseStructureESI{universeStructureDetail: func(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		return &esiapi.UniverseStructuresStructureIdGet{Name: "Test Citadel", OwnerId: 98000001, SolarSystemId: 30000142, Position: &esiapi.UniverseStructuresStructureIdGetPosition{X: 1, Y: 2, Z: 3}}, nil
	}}

	handler := getUniverseStructureHandler(openNarrow[universeStructureESI](fake), store)
	_, out, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Name != "Test Citadel" || out.OwnerID != 98000001 || out.SolarSystemID != 30000142 {
		t.Errorf("out = %+v, want Name=Test Citadel OwnerID=98000001 SolarSystemID=30000142", out)
	}
	if out.Position == nil || out.Position.X != 1 {
		t.Errorf("Position = %v, want X=1", out.Position)
	}
}

func TestGetUniverseStructureHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	handler := getUniverseStructureHandler(noNarrow[universeStructureESI](t), store)
	_, _, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 999, StructureID: 1000000000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestGetUniverseStructureHandler_PropagatesError(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	wantErr := errors.New("upstream failure")
	fake := fakeUniverseStructureESI{universeStructureDetail: func(_ context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
		return &esiapi.UniverseStructuresStructureIdGet{}, wantErr
	}}

	handler := getUniverseStructureHandler(openNarrow[universeStructureESI](fake), store)
	_, _, err := handler(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// Each handler reports a client that can't be opened, wrapping the cause.
func TestUniverseStructureHandlers_PropagateOpenError(t *testing.T) {
	store := characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
	wantErr := errors.New("no refresh token")
	for name, call := range map[string]func() error{
		"get_universe_structure": func() error {
			_, _, err := getUniverseStructureHandler(failNarrow[universeStructureESI](wantErr), store)(context.Background(), nil, GetUniverseStructureInput{CharacterID: 7, StructureID: 1000000000001})
			return err
		},
	} {
		if err := call(); !errors.Is(err, wantErr) {
			t.Errorf("%s: err = %v, want wrapping %v", name, err, wantErr)
		}
	}
}

// fakeUniverseReadESI fakes the public universe ESI call list_universe_structures makes; a nil func field fails as an unfaked call.
type fakeUniverseReadESI struct {
	structures func(ctx context.Context, filter string) ([]int64, error)
}

func (f fakeUniverseReadESI) UniverseStructures(ctx context.Context, filter string) ([]int64, error) {
	if f.structures == nil {
		return nil, errNotFaked
	}
	return f.structures(ctx, filter)
}

// --- list_universe_structures ---

func TestListUniverseStructuresHandler_MapsFields(t *testing.T) {
	var gotFilter string
	fake := fakeUniverseReadESI{structures: func(_ context.Context, filter string) ([]int64, error) {
		gotFilter = filter
		return []int64{1000000000001}, nil
	}}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, out, err := handler(context.Background(), nil, ListUniverseStructuresInput{Filter: "market"})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if gotFilter != "market" {
		t.Errorf("captured filter = %q, want market", gotFilter)
	}
	if len(out.IDs) != 1 || out.IDs[0] != 1000000000001 {
		t.Errorf("out = %+v, want IDs=[1000000000001]", out)
	}
}

func TestListUniverseStructuresHandler_RejectsInvalidFilter(t *testing.T) {
	fake := fakeUniverseReadESI{structures: func(context.Context, string) ([]int64, error) {
		t.Fatal("list structures should not be called with an invalid filter")
		return nil, nil
	}}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, _, err := handler(context.Background(), nil, ListUniverseStructuresInput{Filter: "bogus"})
	if err == nil {
		t.Fatal("expected error for invalid filter")
	}
}

func TestListUniverseStructuresHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeUniverseReadESI{structures: func(context.Context, string) ([]int64, error) { return nil, wantErr }}

	handler := listUniverseStructuresHandler(publicNarrow[universeStructuresESI](fake))
	_, _, err := handler(context.Background(), nil, ListUniverseStructuresInput{})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}
