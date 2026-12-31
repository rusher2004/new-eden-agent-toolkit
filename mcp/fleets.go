// fleets.go covers the 7 wing and squad "Fleets" tools; the other 7 are in package fleet.
// Every tool is private -- it authenticates as a specific characterId -- and takes the fleetId
// (and a wingId or squadId) of a fleet the calling character happens to be in right now, with
// sufficient fleet role. ESI itself enforces role requirements via 403; this file does not
// re-derive or check them client-side.
package mcp

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// fleetsESI is the ESI calls the wing and squad tools make (the others are in
// package fleet).
type fleetsESI interface {
	FleetWings(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error)
	CreateFleetWing(ctx context.Context, fleetID int64) (int64, error)
	RenameFleetWing(ctx context.Context, fleetID, wingID int64, name string) error
	DeleteFleetWing(ctx context.Context, fleetID, wingID int64) error
	CreateFleetSquad(ctx context.Context, fleetID, wingID int64) (int64, error)
	RenameFleetSquad(ctx context.Context, fleetID, squadID int64, name string) error
	DeleteFleetSquad(ctx context.Context, fleetID, squadID int64) error
}

// --- list_fleet_wings (private) ---

// FleetSquad is one squad nested within a fleet wing.
type FleetSquad struct {
	SquadID int64  `json:"squadId"`
	Name    string `json:"name"`
}

// FleetWing is one fleet wing, with its nested squads.
type FleetWing struct {
	WingID int64        `json:"wingId"`
	Name   string       `json:"name"`
	Squads []FleetSquad `json:"squads"`
}

func listFleetWings(ctx context.Context, client fleetsESI, fleetID int64) ([]FleetWing, error) {
	wings, err := client.FleetWings(ctx, fleetID)
	if err != nil {
		return nil, err
	}
	out := make([]FleetWing, len(wings))
	for i, w := range wings {
		squads := make([]FleetSquad, len(w.Squads))
		for j, s := range w.Squads {
			squads[j] = FleetSquad{SquadID: s.Id, Name: s.Name}
		}
		out[i] = FleetWing{WingID: w.Id, Name: w.Name, Squads: squads}
	}
	return out, nil
}

type ListFleetWingsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must be a member of the fleet"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
}
type ListFleetWingsOutput struct {
	CharacterID int32       `json:"characterId"`
	FleetID     int64       `json:"fleetId"`
	Wings       []FleetWing `json:"wings"`
}

// AddListFleetWings registers list_fleet_wings. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddListFleetWings[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_fleet_wings",
		Description: "List a fleet's wings and their nested squads, using a logged-in character's fleet membership to authorize.",
	}, listFleetWingsHandler(open, store))
}

func listFleetWingsHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[ListFleetWingsInput, ListFleetWingsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListFleetWingsInput) (*mcpsdk.CallToolResult, ListFleetWingsOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListFleetWingsOutput{}, err
		}
		if !found {
			return nil, ListFleetWingsOutput{}, fmt.Errorf("list fleet wings for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListFleetWingsOutput{}, fmt.Errorf("list fleet wings: %w", err)
		}
		wings, err := listFleetWings(ctx, client, in.FleetID)
		if err != nil {
			return nil, ListFleetWingsOutput{}, fmt.Errorf("list fleet wings: %w", err)
		}
		return nil, ListFleetWingsOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, Wings: wings}, nil
	}
}

// --- create_fleet_wing (private, write) ---

func createFleetWing(ctx context.Context, client fleetsESI, fleetID int64) (int64, error) {
	return client.CreateFleetWing(ctx, fleetID)
}

type CreateFleetWingInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
}
type CreateFleetWingOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
}

// AddCreateFleetWing registers create_fleet_wing. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddCreateFleetWing[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "create_fleet_wing",
		Description: "Create a new wing in a fleet — this changes state on EVE's server.",
	}, createFleetWingHandler(open, store))
}

func createFleetWingHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[CreateFleetWingInput, CreateFleetWingOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in CreateFleetWingInput) (*mcpsdk.CallToolResult, CreateFleetWingOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, CreateFleetWingOutput{}, err
		}
		if !found {
			return nil, CreateFleetWingOutput{}, fmt.Errorf("create fleet wing for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, CreateFleetWingOutput{}, fmt.Errorf("create fleet wing: %w", err)
		}
		wingID, err := createFleetWing(ctx, client, in.FleetID)
		if err != nil {
			return nil, CreateFleetWingOutput{}, fmt.Errorf("create fleet wing: %w", err)
		}
		return nil, CreateFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: wingID}, nil
	}
}

// --- rename_fleet_wing (private, write) ---

func renameFleetWing(ctx context.Context, client fleetsESI, fleetID, wingID int64, name string) error {
	return client.RenameFleetWing(ctx, fleetID, wingID, name)
}

type RenameFleetWingInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64  `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
	WingID      int64  `json:"wingId" jsonschema:"the wing ID to rename, from list_fleet_wings"`
	Name        string `json:"name" jsonschema:"the wing's new name"`
}
type RenameFleetWingOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	WingID      int64  `json:"wingId"`
	Name        string `json:"name"`
}

// AddRenameFleetWing registers rename_fleet_wing. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddRenameFleetWing[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "rename_fleet_wing",
		Description: "Rename a fleet wing — this changes state on EVE's server.",
	}, renameFleetWingHandler(open, store))
}

func renameFleetWingHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[RenameFleetWingInput, RenameFleetWingOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in RenameFleetWingInput) (*mcpsdk.CallToolResult, RenameFleetWingOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, RenameFleetWingOutput{}, err
		}
		if !found {
			return nil, RenameFleetWingOutput{}, fmt.Errorf("rename fleet wing for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, RenameFleetWingOutput{}, fmt.Errorf("rename fleet wing: %w", err)
		}
		if err := renameFleetWing(ctx, client, in.FleetID, in.WingID, in.Name); err != nil {
			return nil, RenameFleetWingOutput{}, fmt.Errorf("rename fleet wing: %w", err)
		}
		return nil, RenameFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID, Name: in.Name}, nil
	}
}

// --- delete_fleet_wing (private, write) ---

func deleteFleetWing(ctx context.Context, client fleetsESI, fleetID, wingID int64) error {
	return client.DeleteFleetWing(ctx, fleetID, wingID)
}

type DeleteFleetWingInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
	WingID      int64 `json:"wingId" jsonschema:"the wing ID to delete, from list_fleet_wings -- the wing and any squads within it must be empty"`
}
type DeleteFleetWingOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
}

// AddDeleteFleetWing registers delete_fleet_wing. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddDeleteFleetWing[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "delete_fleet_wing",
		Description: "Delete a fleet wing — this changes state on EVE's server.",
	}, deleteFleetWingHandler(open, store))
}

func deleteFleetWingHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[DeleteFleetWingInput, DeleteFleetWingOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in DeleteFleetWingInput) (*mcpsdk.CallToolResult, DeleteFleetWingOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, DeleteFleetWingOutput{}, err
		}
		if !found {
			return nil, DeleteFleetWingOutput{}, fmt.Errorf("delete fleet wing for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, DeleteFleetWingOutput{}, fmt.Errorf("delete fleet wing: %w", err)
		}
		if err := deleteFleetWing(ctx, client, in.FleetID, in.WingID); err != nil {
			return nil, DeleteFleetWingOutput{}, fmt.Errorf("delete fleet wing: %w", err)
		}
		return nil, DeleteFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID}, nil
	}
}

// --- create_fleet_squad (private, write) ---

func createFleetSquad(ctx context.Context, client fleetsESI, fleetID, wingID int64) (int64, error) {
	return client.CreateFleetSquad(ctx, fleetID, wingID)
}

type CreateFleetSquadInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
	WingID      int64 `json:"wingId" jsonschema:"the wing ID to create the squad in, from list_fleet_wings"`
}
type CreateFleetSquadOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
	SquadID     int64 `json:"squadId"`
}

// AddCreateFleetSquad registers create_fleet_squad. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddCreateFleetSquad[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "create_fleet_squad",
		Description: "Create a new squad within a fleet wing — this changes state on EVE's server.",
	}, createFleetSquadHandler(open, store))
}

func createFleetSquadHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[CreateFleetSquadInput, CreateFleetSquadOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in CreateFleetSquadInput) (*mcpsdk.CallToolResult, CreateFleetSquadOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, CreateFleetSquadOutput{}, err
		}
		if !found {
			return nil, CreateFleetSquadOutput{}, fmt.Errorf("create fleet squad for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, CreateFleetSquadOutput{}, fmt.Errorf("create fleet squad: %w", err)
		}
		squadID, err := createFleetSquad(ctx, client, in.FleetID, in.WingID)
		if err != nil {
			return nil, CreateFleetSquadOutput{}, fmt.Errorf("create fleet squad: %w", err)
		}
		return nil, CreateFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID, SquadID: squadID}, nil
	}
}

// --- rename_fleet_squad (private, write) ---

func renameFleetSquad(ctx context.Context, client fleetsESI, fleetID, squadID int64, name string) error {
	return client.RenameFleetSquad(ctx, fleetID, squadID, name)
}

type RenameFleetSquadInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64  `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
	SquadID     int64  `json:"squadId" jsonschema:"the squad ID to rename, from list_fleet_wings"`
	Name        string `json:"name" jsonschema:"the squad's new name"`
}
type RenameFleetSquadOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	SquadID     int64  `json:"squadId"`
	Name        string `json:"name"`
}

// AddRenameFleetSquad registers rename_fleet_squad. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddRenameFleetSquad[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "rename_fleet_squad",
		Description: "Rename a fleet squad — this changes state on EVE's server.",
	}, renameFleetSquadHandler(open, store))
}

func renameFleetSquadHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[RenameFleetSquadInput, RenameFleetSquadOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in RenameFleetSquadInput) (*mcpsdk.CallToolResult, RenameFleetSquadOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, RenameFleetSquadOutput{}, err
		}
		if !found {
			return nil, RenameFleetSquadOutput{}, fmt.Errorf("rename fleet squad for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, RenameFleetSquadOutput{}, fmt.Errorf("rename fleet squad: %w", err)
		}
		if err := renameFleetSquad(ctx, client, in.FleetID, in.SquadID, in.Name); err != nil {
			return nil, RenameFleetSquadOutput{}, fmt.Errorf("rename fleet squad: %w", err)
		}
		return nil, RenameFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, SquadID: in.SquadID, Name: in.Name}, nil
	}
}

// --- delete_fleet_squad (private, write) ---

func deleteFleetSquad(ctx context.Context, client fleetsESI, fleetID, squadID int64) error {
	return client.DeleteFleetSquad(ctx, fleetID, squadID)
}

type DeleteFleetSquadInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from get_character_fleet"`
	SquadID     int64 `json:"squadId" jsonschema:"the squad ID to delete, from list_fleet_wings -- the squad must be empty"`
}
type DeleteFleetSquadOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	SquadID     int64 `json:"squadId"`
}

// AddDeleteFleetSquad registers delete_fleet_squad. open builds the character's ESI
// client; any client with the fleetsESI methods will do.
func AddDeleteFleetSquad[C fleetsESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "delete_fleet_squad",
		Description: "Delete a fleet squad — this changes state on EVE's server.",
	}, deleteFleetSquadHandler(open, store))
}

func deleteFleetSquadHandler[C fleetsESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[DeleteFleetSquadInput, DeleteFleetSquadOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in DeleteFleetSquadInput) (*mcpsdk.CallToolResult, DeleteFleetSquadOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, DeleteFleetSquadOutput{}, err
		}
		if !found {
			return nil, DeleteFleetSquadOutput{}, fmt.Errorf("delete fleet squad for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, DeleteFleetSquadOutput{}, fmt.Errorf("delete fleet squad: %w", err)
		}
		if err := deleteFleetSquad(ctx, client, in.FleetID, in.SquadID); err != nil {
			return nil, DeleteFleetSquadOutput{}, fmt.Errorf("delete fleet squad: %w", err)
		}
		return nil, DeleteFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, SquadID: in.SquadID}, nil
	}
}
