package mcp

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// --- list_corporation_blueprints (private, paginated) ---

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

// corporationBlueprintsESI is the ESI call list_corporation_blueprints
// makes; the planner family reads blueprints through it too.
type corporationBlueprintsESI interface {
	CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

func listCorporationBlueprints(ctx context.Context, client corporationBlueprintsESI, corporationID int64, page int32) ([]CorporationBlueprint, int32, error) {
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

type ListCorporationBlueprintsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCorporationBlueprintsOutput struct {
	CharacterID   int32                  `json:"characterId"`
	CorporationID int64                  `json:"corporationId"`
	Page          int32                  `json:"page"`
	TotalPages    int32                  `json:"totalPages"`
	Blueprints    []CorporationBlueprint `json:"blueprints"`
}

// AddListCorporationBlueprints registers list_corporation_blueprints. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCorporationBlueprints[C corporationBlueprintsESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_corporation_blueprints",
		Description: "List a corporation's blueprints, using a logged-in character's roles to authorize.",
	}, listCorporationBlueprintsHandler(userAgent, open, store, sdeStore))
}

func listCorporationBlueprintsHandler[C corporationBlueprintsESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) mcpsdk.ToolHandlerFor[ListCorporationBlueprintsInput, ListCorporationBlueprintsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCorporationBlueprintsInput) (*mcpsdk.CallToolResult, ListCorporationBlueprintsOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, err
		}
		if !found {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints: %w", err)
		}
		bps, totalPages, err := listCorporationBlueprints(ctx, client, in.CorporationID, in.Page)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints: %w", err)
		}
		ids := make([]int64, len(bps))
		for i := range bps {
			ids[i] = bps[i].TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range bps {
			bps[i].TypeName = names[bps[i].TypeID]
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCorporationBlueprintsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: page, TotalPages: totalPages, Blueprints: bps}, nil
	}
}
