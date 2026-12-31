package mcp

import (
	"context"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// corpPilotStore is a config with the one character (7) these tests act as.
func corpPilotStore(t *testing.T) *config.Store {
	t.Helper()
	return characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
}

// --- list_corporation_blueprints ---

func TestListCorporationBlueprintsHandler_MapsFields(t *testing.T) {
	store := corpPilotStore(t)

	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdBlueprintsGetInner{{
			ItemId: 1001, LocationFlag: "Hangar", LocationId: 60003760,
			MaterialEfficiency: 10, Quantity: -1, Runs: -1, TimeEfficiency: 20, TypeId: 950,
		}}, 2, nil
	}}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 2 || len(out.Blueprints) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=2 with one blueprint", out)
	}
	bp := out.Blueprints[0]
	if bp.ItemID != 1001 || bp.LocationFlag != "Hangar" || bp.LocationID != 60003760 || bp.MaterialEfficiency != 10 ||
		bp.Quantity != -1 || bp.Runs != -1 || bp.TimeEfficiency != 20 || bp.TypeID != 950 {
		t.Errorf("blueprint = %+v, want ItemID=1001 LocationFlag=Hangar LocationID=60003760 MaterialEfficiency=10 Quantity=-1 Runs=-1 TimeEfficiency=20 TypeID=950", bp)
	}
}

func TestListCorporationBlueprintsHandler_ResolvesTypeName(t *testing.T) {
	store := corpPilotStore(t)

	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdBlueprintsGetInner{{ItemId: 1, TypeId: 587}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter"}
	}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Blueprints) != 1 || out.Blueprints[0].TypeName != "Rifter" {
		t.Errorf("Blueprints[0].TypeName = %q, want %q", out.Blueprints[0].TypeName, "Rifter")
	}
}

func TestListCorporationBlueprintsHandler_UnknownCharacter(t *testing.T) {
	handler := listCorporationBlueprintsHandler("v1", noNarrow[corporationBlueprintsESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCorporationBlueprintsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// fakeCorporationBlueprintsESI fakes corporationBlueprintsESI; a nil corporationBlueprints fails as an unfaked call.
type fakeCorporationBlueprintsESI struct {
	corporationBlueprints func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

func (f fakeCorporationBlueprintsESI) CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	if f.corporationBlueprints == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationBlueprints(ctx, corporationID, page)
}

// The blueprints handler reports a client that can't be opened, wrapping the cause.
func TestCorporationHandlers_PropagateOpenError(t *testing.T) {
	wantErr := errors.New("no refresh token")
	_, _, err := listCorporationBlueprintsHandler("v1", failNarrow[corporationBlueprintsESI](wantErr), corpPilotStore(t), nil)(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("list_corporation_blueprints: err = %v, want wrapping %v", err, wantErr)
	}
}
