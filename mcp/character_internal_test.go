package mcp

import (
	"context"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// characterStore returns a config store in a temporary directory holding
// chars. Tests of every tool file use it.
func characterStore(t *testing.T, chars ...config.Character) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: chars}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func TestListCharacterBlueprintsHandler_ReturnsBlueprints(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	var gotPage int32
	fake := fakeCharacterBlueprintsESI{characterBlueprints: func(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
		gotPage = page
		return []esiapi.CharactersCharacterIdBlueprintsGetInner{{ItemId: 1, TypeId: 950, LocationId: 60003760, LocationFlag: "Hangar", Quantity: -2, Runs: 10, MaterialEfficiency: 10, TimeEfficiency: 20}}, 2, nil
	}}

	handler := listCharacterBlueprintsHandler("v1", openNarrow[characterBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCharacterBlueprintsInput{CharacterID: 7, Page: 1})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if gotPage != 1 {
		t.Errorf("ESI got page %d, want 1", gotPage)
	}
	if len(out.Blueprints) != 1 || out.Blueprints[0].TypeID != 950 || out.Page != 1 || out.TotalPages != 2 {
		t.Fatalf("out = %+v, want one blueprint with TypeID=950 Page=1 TotalPages=2", out)
	}
	if b := out.Blueprints[0]; b.ItemID != 1 || b.LocationID != 60003760 || b.LocationFlag != "Hangar" || b.Quantity != -2 || b.Runs != 10 || b.MaterialEfficiency != 10 || b.TimeEfficiency != 20 {
		t.Errorf("Blueprints[0] = %+v, want every field mapped", b)
	}
}

func TestListCharacterBlueprintsHandler_PropagatesOpenError(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	wantErr := errors.New("no token")
	handler := listCharacterBlueprintsHandler("v1", failNarrow[characterBlueprintsESI](wantErr), store, nil)
	_, _, err := handler(context.Background(), nil, ListCharacterBlueprintsInput{CharacterID: 7})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestListCharacterBlueprintsHandler_PropagatesError(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	wantErr := errors.New("upstream failure")
	fake := fakeCharacterBlueprintsESI{characterBlueprints: func(context.Context, int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCharacterBlueprintsHandler("v1", openNarrow[characterBlueprintsESI](fake), store, nil)
	_, _, err := handler(context.Background(), nil, ListCharacterBlueprintsInput{CharacterID: 7})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

func TestListCharacterBlueprintsHandler_UnknownCharacter_ReturnsErrCharacterNotFound(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	handler := listCharacterBlueprintsHandler("v1", noNarrow[characterBlueprintsESI](t), store, nil)
	_, _, err := handler(context.Background(), nil, ListCharacterBlueprintsInput{CharacterID: 999})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCharacterBlueprintsHandler_ResolvesTypeName(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := fakeCharacterBlueprintsESI{characterBlueprints: func(context.Context, int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
		return []esiapi.CharactersCharacterIdBlueprintsGetInner{{ItemId: 1, TypeId: 587}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	var gotIDs []int64
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		gotIDs = ids
		return map[int64]string{587: "Rifter Blueprint"}
	}

	handler := listCharacterBlueprintsHandler("v1", openNarrow[characterBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCharacterBlueprintsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(gotIDs) != 1 || gotIDs[0] != 587 {
		t.Errorf("resolveTypeNames got ids = %v, want [587]", gotIDs)
	}
	if out.Blueprints[0].TypeName != "Rifter Blueprint" {
		t.Errorf("TypeName = %q, want %q", out.Blueprints[0].TypeName, "Rifter Blueprint")
	}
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
