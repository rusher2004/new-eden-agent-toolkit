package mcp

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// --- shared existence-check helper for the private tools below ---

// configLoader is the one config call most tools make: read the saved config,
// usually to check that a character is logged in. The tool files share it;
// ones that write declare their own interface.
type configLoader interface {
	Load() (config.Config, error)
}

// ErrCharacterNotFound is returned (wrapped) when a tool is called with a
// character ID that isn't in the local config.
var ErrCharacterNotFound = character.ErrNotFound

// characterExists reports whether characterID is a logged-in character in store. It delegates to
// character.Known, the one implementation shared with the domain packages.
func characterExists(store configLoader, characterID int32) (bool, error) {
	return character.Known(store, characterID)
}

// --- Private: list_character_blueprints ---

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

// characterBlueprintsESI is the ESI call list_character_blueprints makes;
// the planner family reads blueprints through it too.
type characterBlueprintsESI interface {
	CharacterBlueprints(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error)
}

func listCharacterBlueprints(ctx context.Context, client characterBlueprintsESI, page int32) ([]Blueprint, int32, error) {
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

type ListCharacterBlueprintsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCharacterBlueprintsOutput struct {
	CharacterID int32       `json:"characterId"`
	Page        int32       `json:"page"`
	TotalPages  int32       `json:"totalPages"`
	Blueprints  []Blueprint `json:"blueprints"`
}

// AddListCharacterBlueprints registers list_character_blueprints. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCharacterBlueprints[C characterBlueprintsESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_character_blueprints",
		Description: "List a logged-in EVE Online character's blueprints.",
	}, listCharacterBlueprintsHandler(userAgent, open, store, sdeStore))
}

func listCharacterBlueprintsHandler[C characterBlueprintsESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) mcpsdk.ToolHandlerFor[ListCharacterBlueprintsInput, ListCharacterBlueprintsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCharacterBlueprintsInput) (*mcpsdk.CallToolResult, ListCharacterBlueprintsOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCharacterBlueprintsOutput{}, err
		}
		if !found {
			return nil, ListCharacterBlueprintsOutput{}, fmt.Errorf("list character blueprints for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCharacterBlueprintsOutput{}, fmt.Errorf("list character blueprints: %w", err)
		}
		bps, totalPages, err := listCharacterBlueprints(ctx, client, in.Page)
		if err != nil {
			return nil, ListCharacterBlueprintsOutput{}, fmt.Errorf("list character blueprints: %w", err)
		}
		ids := make([]int64, len(bps))
		for i, b := range bps {
			ids[i] = b.TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range bps {
			bps[i].TypeName = names[bps[i].TypeID]
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCharacterBlueprintsOutput{CharacterID: in.CharacterID, Page: page, TotalPages: totalPages, Blueprints: bps}, nil
	}
}

// --- Private: get_character_fatigue ---

type GetCharacterFatigueOutput struct {
	CharacterID           int32      `json:"characterId"`
	JumpFatigueExpireDate *time.Time `json:"jumpFatigueExpireDate,omitempty"`
	LastJumpDate          *time.Time `json:"lastJumpDate,omitempty"`
	LastUpdateDate        *time.Time `json:"lastUpdateDate,omitempty"`
}

// characterFatigueESI is the ESI call get_character_fatigue makes; the
// planner family reads fatigue through it too.
type characterFatigueESI interface {
	CharacterFatigue(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error)
}

func getCharacterFatigue(ctx context.Context, client characterFatigueESI, characterID int32) (GetCharacterFatigueOutput, error) {
	fatigue, err := client.CharacterFatigue(ctx)
	if err != nil {
		return GetCharacterFatigueOutput{}, err
	}
	return GetCharacterFatigueOutput{CharacterID: characterID, JumpFatigueExpireDate: fatigue.JumpFatigueExpireDate, LastJumpDate: fatigue.LastJumpDate, LastUpdateDate: fatigue.LastUpdateDate}, nil
}

type GetCharacterFatigueInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// AddGetCharacterFatigue registers get_character_fatigue. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetCharacterFatigue[C characterFatigueESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_character_fatigue",
		Description: "Get a logged-in EVE Online character's jump fatigue state.",
	}, getCharacterFatigueHandler(open, store))
}

func getCharacterFatigueHandler[C characterFatigueESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[GetCharacterFatigueInput, GetCharacterFatigueOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetCharacterFatigueInput) (*mcpsdk.CallToolResult, GetCharacterFatigueOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, GetCharacterFatigueOutput{}, err
		}
		if !found {
			return nil, GetCharacterFatigueOutput{}, fmt.Errorf("get character fatigue for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, GetCharacterFatigueOutput{}, fmt.Errorf("get character fatigue: %w", err)
		}
		out, err := getCharacterFatigue(ctx, client, in.CharacterID)
		if err != nil {
			return nil, GetCharacterFatigueOutput{}, fmt.Errorf("get character fatigue: %w", err)
		}
		return nil, out, nil
	}
}

// --- Private: get_character_cspa_cost ---

// characterCSPACostESI is the ESI call get_character_cspa_cost makes.
type characterCSPACostESI interface {
	CharacterCSPACost(ctx context.Context, targetCharacterIDs []int64) (float64, error)
}

func getCharacterCSPACost(ctx context.Context, client characterCSPACostESI, targetCharacterIDs []int64) (float64, error) {
	return client.CharacterCSPACost(ctx, targetCharacterIDs)
}

type GetCharacterCSPACostInput struct {
	CharacterID        int32   `json:"characterId" jsonschema:"the character ID to check"`
	TargetCharacterIDs []int64 `json:"targetCharacterIds" jsonschema:"target character IDs to calculate CSPA cost for"`
}
type GetCharacterCSPACostOutput struct {
	CharacterID int32   `json:"characterId"`
	Cost        float64 `json:"cost"`
}

// AddGetCharacterCSPACost registers get_character_cspa_cost. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetCharacterCSPACost[C characterCSPACostESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_character_cspa_cost",
		Description: "Calculate the CSPA charge cost for a logged-in character to contact a set of target characters.",
	}, getCharacterCSPACostHandler(open, store))
}

func getCharacterCSPACostHandler[C characterCSPACostESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[GetCharacterCSPACostInput, GetCharacterCSPACostOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetCharacterCSPACostInput) (*mcpsdk.CallToolResult, GetCharacterCSPACostOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, GetCharacterCSPACostOutput{}, err
		}
		if !found {
			return nil, GetCharacterCSPACostOutput{}, fmt.Errorf("get character cspa cost for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, GetCharacterCSPACostOutput{}, fmt.Errorf("get character cspa cost: %w", err)
		}
		cost, err := getCharacterCSPACost(ctx, client, in.TargetCharacterIDs)
		if err != nil {
			return nil, GetCharacterCSPACostOutput{}, fmt.Errorf("get character cspa cost: %w", err)
		}
		return nil, GetCharacterCSPACostOutput{CharacterID: in.CharacterID, Cost: cost}, nil
	}
}
