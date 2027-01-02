package build

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
)

// Blueprint is a blueprint a character owns.
type Blueprint struct {
	ItemID             int64  `json:"itemId"`
	TypeID             int64  `json:"typeId"`
	TypeName           string `json:"typeName,omitempty"`
	LocationID         int64  `json:"locationId"`
	LocationFlag       string `json:"locationFlag"`
	Quantity           int64  `json:"quantity"`
	Runs               int64  `json:"runs"`
	MaterialEfficiency int64  `json:"materialEfficiency"`
	TimeEfficiency     int64  `json:"timeEfficiency"`
}

// CorporationBlueprint is a blueprint a corporation owns.
type CorporationBlueprint struct {
	ItemID             int64  `json:"itemId"`
	LocationFlag       string `json:"locationFlag"`
	LocationID         int64  `json:"locationId"`
	MaterialEfficiency int64  `json:"materialEfficiency"`
	Quantity           int64  `json:"quantity"`
	Runs               int64  `json:"runs"`
	TimeEfficiency     int64  `json:"timeEfficiency"`
	TypeID             int64  `json:"typeId"`
	TypeName           string `json:"typeName,omitempty"`
}

// characterBlueprintsESI is the ESI call list_character_blueprints makes.
type characterBlueprintsESI interface {
	CharacterBlueprints(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error)
}

// corporationBlueprintsESI is the ESI call list_corporation_blueprints makes.
type corporationBlueprintsESI interface {
	CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

// ListCharacterBlueprints reads one page of a character's blueprints, without
// names. The industry planning tools read blueprints through it too.
func ListCharacterBlueprints[C characterBlueprintsESI](ctx context.Context, client C, page int32) ([]Blueprint, int32, error) {
	bps, totalPages, err := client.CharacterBlueprints(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Blueprint, len(bps))
	for i, b := range bps {
		out[i] = Blueprint{ItemID: b.ItemId, TypeID: b.TypeId, LocationID: b.LocationId, LocationFlag: b.LocationFlag, Quantity: b.Quantity, Runs: b.Runs, MaterialEfficiency: b.MaterialEfficiency, TimeEfficiency: b.TimeEfficiency}
	}
	return out, totalPages, nil
}

// ListCorporationBlueprints reads one page of a corporation's blueprints,
// without names. The industry planning tools read blueprints through it too.
func ListCorporationBlueprints[C corporationBlueprintsESI](ctx context.Context, client C, corporationID int64, page int32) ([]CorporationBlueprint, int32, error) {
	bps, totalPages, err := client.CorporationBlueprints(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]CorporationBlueprint, len(bps))
	for i, b := range bps {
		out[i] = CorporationBlueprint{
			ItemID: b.ItemId, LocationFlag: b.LocationFlag, LocationID: b.LocationId,
			MaterialEfficiency: b.MaterialEfficiency, Quantity: b.Quantity, Runs: b.Runs,
			TimeEfficiency: b.TimeEfficiency, TypeID: b.TypeId,
		}
	}
	return out, totalPages, nil
}

// CharacterBlueprintsInput is list_character_blueprints' input.
type CharacterBlueprintsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// CharacterBlueprintsOutput is one page of a character's blueprints.
type CharacterBlueprintsOutput struct {
	CharacterID int32       `json:"characterId"`
	Page        int32       `json:"page"`
	TotalPages  int32       `json:"totalPages"`
	Blueprints  []Blueprint `json:"blueprints"`
}

// CharacterBlueprints returns one page of a character's blueprints, naming
// each type. A name the SDE lacks stays empty rather than failing the call.
func (s *Service) CharacterBlueprints(ctx context.Context, in CharacterBlueprintsInput) (CharacterBlueprintsOutput, error) {
	const what = "list character blueprints"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterBlueprintsOutput{}, err
	}
	bps, totalPages, err := ListCharacterBlueprints(ctx, client, in.Page)
	if err != nil {
		return CharacterBlueprintsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	ids := make([]int64, len(bps))
	for i, b := range bps {
		ids[i] = b.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range bps {
		bps[i].TypeName = names[bps[i].TypeID]
	}
	return CharacterBlueprintsOutput{CharacterID: in.CharacterID, Page: pageOrFirst(in.Page), TotalPages: totalPages, Blueprints: bps}, nil
}

// CorporationBlueprintsInput is list_corporation_blueprints' input.
type CorporationBlueprintsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// CorporationBlueprintsOutput is one page of a corporation's blueprints.
type CorporationBlueprintsOutput struct {
	CharacterID   int32                  `json:"characterId"`
	CorporationID int64                  `json:"corporationId"`
	Page          int32                  `json:"page"`
	TotalPages    int32                  `json:"totalPages"`
	Blueprints    []CorporationBlueprint `json:"blueprints"`
}

// CorporationBlueprints returns one page of a corporation's blueprints,
// naming each type. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) CorporationBlueprints(ctx context.Context, in CorporationBlueprintsInput) (CorporationBlueprintsOutput, error) {
	const what = "list corporation blueprints"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationBlueprintsOutput{}, err
	}
	bps, totalPages, err := ListCorporationBlueprints(ctx, client, in.CorporationID, in.Page)
	if err != nil {
		return CorporationBlueprintsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	ids := make([]int64, len(bps))
	for i := range bps {
		ids[i] = bps[i].TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range bps {
		bps[i].TypeName = names[bps[i].TypeID]
	}
	return CorporationBlueprintsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageOrFirst(in.Page), TotalPages: totalPages, Blueprints: bps}, nil
}
