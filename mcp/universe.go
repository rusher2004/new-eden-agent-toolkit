package mcp

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Position is a 3D coordinate; get_universe_structure reports its position with it.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// --- list_universe_structures (public, bare structure IDs, optionally filtered by service) ---

// validUniverseStructureFilters are ESI's own accepted values for the filter param.
var validUniverseStructureFilters = map[string]bool{"": true, "market": true, "manufacturing_basic": true}

// universeStructuresESI is the public ESI call list_universe_structures makes.
type universeStructuresESI interface {
	UniverseStructures(ctx context.Context, filter string) ([]int64, error)
}

func listUniverseStructures(ctx context.Context, client universeStructuresESI, filter string) ([]int64, error) {
	return client.UniverseStructures(ctx, filter)
}

type ListUniverseStructuresInput struct {
	Filter string `json:"filter,omitempty" jsonschema:"only list public structures with this service online: market or manufacturing_basic; omit for no filter"`
}
type ListUniverseStructuresOutput struct {
	IDs []int64 `json:"ids"`
}

// AddListUniverseStructures registers list_universe_structures. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListUniverseStructures[C universeStructuresESI](s *mcpsdk.Server, open func() C) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_universe_structures",
		Description: "List every publicly-listed player structure ID (public data, no character required).",
	}, listUniverseStructuresHandler(open))
}

func listUniverseStructuresHandler[C universeStructuresESI](open func() C) mcpsdk.ToolHandlerFor[ListUniverseStructuresInput, ListUniverseStructuresOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListUniverseStructuresInput) (*mcpsdk.CallToolResult, ListUniverseStructuresOutput, error) {
		if !validUniverseStructureFilters[in.Filter] {
			return nil, ListUniverseStructuresOutput{}, fmt.Errorf("list universe structures: invalid filter %q, must be empty, market, or manufacturing_basic", in.Filter)
		}
		ids, err := listUniverseStructures(ctx, open(), in.Filter)
		if err != nil {
			return nil, ListUniverseStructuresOutput{}, fmt.Errorf("list universe structures: %w", err)
		}
		return nil, ListUniverseStructuresOutput{IDs: ids}, nil
	}
}

// --- get_universe_structure (private) ---
//
// The only private tool in this file (every other Universe tool is public): ESI requires OAuth2
// scope esi-universe.read_structures.v1 for GetUniverseStructuresStructureId (verified in
// esi/api/openapi.yaml), meaning the querying character must have docking access to the
// structure. There's no separate ownerId/corporationId input -- the structure itself is the
// resource, and ESI's own 403 is the sole authorization gate, same as list_structure_market_orders
// in mcp/market.go.

type UniverseStructure struct {
	Name          string    `json:"name"`
	OwnerID       int64     `json:"ownerId"`
	SolarSystemID int64     `json:"solarSystemId"`
	TypeID        *int64    `json:"typeId,omitempty"`
	Position      *Position `json:"position,omitempty"`
}

// universeStructureESI is the ESI call get_universe_structure makes; the
// trade hub and saved structure tools read structures through it too.
type universeStructureESI interface {
	UniverseStructureDetail(ctx context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
}

func getUniverseStructure(ctx context.Context, client universeStructureESI, structureID int64) (UniverseStructure, error) {
	s, err := client.UniverseStructureDetail(ctx, structureID)
	if err != nil {
		return UniverseStructure{}, err
	}
	out := UniverseStructure{Name: s.Name, OwnerID: s.OwnerId, SolarSystemID: s.SolarSystemId, TypeID: s.TypeId}
	if s.Position != nil {
		out.Position = &Position{X: s.Position.X, Y: s.Position.Y, Z: s.Position.Z}
	}
	return out, nil
}

type GetUniverseStructureInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check -- must have docking access to the structure"`
	StructureID int64 `json:"structureId" jsonschema:"the structure ID to look up"`
}

// AddGetUniverseStructure registers get_universe_structure. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseStructure[C universeStructureESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_structure",
		Description: "Get a player structure's name, owner, solar system, type, and position. The given character must have docking access to the structure.",
	}, getUniverseStructureHandler(open, store))
}

func getUniverseStructureHandler[C universeStructureESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[GetUniverseStructureInput, UniverseStructure] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseStructureInput) (*mcpsdk.CallToolResult, UniverseStructure, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, UniverseStructure{}, err
		}
		if !found {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure: %w", err)
		}
		out, err := getUniverseStructure(ctx, client, in.StructureID)
		if err != nil {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure: %w", err)
		}
		return nil, out, nil
	}
}
