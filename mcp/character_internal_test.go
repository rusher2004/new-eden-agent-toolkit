package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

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

func TestGetCharacterFatigueHandler_ReturnsFatigue(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	expires := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	fake := fakeCharacterFatigueESI{characterFatigue: func(context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
		return &esiapi.CharactersCharacterIdFatigueGet{JumpFatigueExpireDate: &expires}, nil
	}}

	handler := getCharacterFatigueHandler(openNarrow[characterFatigueESI](fake), store)
	_, out, err := handler(context.Background(), nil, GetCharacterFatigueInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.JumpFatigueExpireDate == nil || !out.JumpFatigueExpireDate.Equal(expires) {
		t.Errorf("out = %+v, want CharacterID=7 with the fatigue expiry", out)
	}
}

func TestGetCharacterFatigueHandler_PropagatesErrors(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	wantErr := errors.New("upstream failure")
	failing := fakeCharacterFatigueESI{characterFatigue: func(context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) { return nil, wantErr }}

	for name, open := range map[string]func(context.Context, int32) (characterFatigueESI, error){
		"ESI call": openNarrow[characterFatigueESI](failing),
		"open":     failNarrow[characterFatigueESI](wantErr),
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := getCharacterFatigueHandler(open, store)(context.Background(), nil, GetCharacterFatigueInput{CharacterID: 7})
			if !errors.Is(err, wantErr) {
				t.Errorf("err = %v, want wrapping %v", err, wantErr)
			}
		})
	}
}

func TestGetCharacterFatigueHandler_UnknownCharacter_ReturnsErrCharacterNotFound(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	handler := getCharacterFatigueHandler(noNarrow[characterFatigueESI](t), store)
	_, _, err := handler(context.Background(), nil, GetCharacterFatigueInput{CharacterID: 999})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestGetCharacterCSPACostHandler_ReturnsCost(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := fakeCharacterCSPACostESI{characterCSPACost: func(ctx context.Context, targetCharacterIDs []int64) (float64, error) {
		return 1000000.0, nil
	}}

	handler := getCharacterCSPACostHandler(openNarrow[characterCSPACostESI](fake), store)
	_, out, err := handler(context.Background(), nil, GetCharacterCSPACostInput{CharacterID: 7, TargetCharacterIDs: []int64{998878}})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Cost != 1000000.0 {
		t.Errorf("out = %+v, want Cost=1000000.0", out)
	}
}

func TestGetCharacterCSPACostHandler_UnknownCharacter_ReturnsErrCharacterNotFound(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	handler := getCharacterCSPACostHandler(noNarrow[characterCSPACostESI](t), store)
	_, _, err := handler(context.Background(), nil, GetCharacterCSPACostInput{CharacterID: 999, TargetCharacterIDs: []int64{998878}})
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

// fakeCharacterFatigueESI fakes characterFatigueESI; a nil characterFatigue fails as an unfaked call.
type fakeCharacterFatigueESI struct {
	characterFatigue func(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error)
}

func (f fakeCharacterFatigueESI) CharacterFatigue(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
	if f.characterFatigue == nil {
		return nil, errNotFaked
	}
	return f.characterFatigue(ctx)
}

// fakeCharacterCSPACostESI fakes characterCSPACostESI; a nil characterCSPACost fails as an unfaked call.
type fakeCharacterCSPACostESI struct {
	characterCSPACost func(ctx context.Context, targetCharacterIDs []int64) (float64, error)
}

func (f fakeCharacterCSPACostESI) CharacterCSPACost(ctx context.Context, targetCharacterIDs []int64) (float64, error) {
	if f.characterCSPACost == nil {
		return 0, errNotFaked
	}
	return f.characterCSPACost(ctx, targetCharacterIDs)
}

// openOrESIFailure calls a handler once with an opener that fails and once with
// a client whose ESI call is unfaked, returning both errors.
type openOrESIFailure func(failOpen bool) error

// Each private character handler reports a client that can't be opened, and an
// ESI call that fails, wrapping the cause.
func TestCharacterHandlers_PropagateOpenAndESIErrors(t *testing.T) {
	store := characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
	ctx := context.Background()
	openErr := errors.New("no refresh token")
	for name, call := range map[string]openOrESIFailure{
		"get_character_cspa_cost": func(failOpen bool) error {
			open := openNarrow[characterCSPACostESI](fakeCharacterCSPACostESI{})
			if failOpen {
				open = failNarrow[characterCSPACostESI](openErr)
			}
			_, _, err := getCharacterCSPACostHandler(open, store)(ctx, nil, GetCharacterCSPACostInput{CharacterID: 7})
			return err
		},
	} {
		if err := call(true); !errors.Is(err, openErr) {
			t.Errorf("%s: open err = %v, want wrapping %v", name, err, openErr)
		}
		if err := call(false); !errors.Is(err, errNotFaked) {
			t.Errorf("%s: ESI err = %v, want wrapping errNotFaked", name, err)
		}
	}
}

// get_character_cspa_cost passes the target characters to ESI.
func TestGetCharacterCSPACostHandler_PassesTargets(t *testing.T) {
	store := characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
	var got []int64
	fake := fakeCharacterCSPACostESI{characterCSPACost: func(_ context.Context, targets []int64) (float64, error) {
		got = targets
		return 1, nil
	}}
	_, _, err := getCharacterCSPACostHandler(openNarrow[characterCSPACostESI](fake), store)(context.Background(), nil, GetCharacterCSPACostInput{CharacterID: 7, TargetCharacterIDs: []int64{1, 2}})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("ESI got targets = %v, want [1 2]", got)
	}
}
