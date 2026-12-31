package fleet

import (
	"context"
	"fmt"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
)

// --- list_fleet_wings ---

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

// ListFleetWingsInput is list_fleet_wings' input.
type ListFleetWingsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must be a member of the fleet"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
}

// ListFleetWingsOutput is list_fleet_wings' result.
type ListFleetWingsOutput struct {
	CharacterID int32       `json:"characterId"`
	FleetID     int64       `json:"fleetId"`
	Wings       []FleetWing `json:"wings"`
}

// Wings lists a fleet's wings with their squads nested.
func (s *Service) Wings(ctx context.Context, in ListFleetWingsInput) (ListFleetWingsOutput, error) {
	const what = "list fleet wings"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListFleetWingsOutput{}, err
	}
	raw, err := client.FleetWings(ctx, in.FleetID)
	if err != nil {
		return ListFleetWingsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	wings := make([]FleetWing, len(raw))
	for i, w := range raw {
		squads := make([]FleetSquad, len(w.Squads))
		for j, sq := range w.Squads {
			squads[j] = FleetSquad{SquadID: sq.Id, Name: sq.Name}
		}
		wings[i] = FleetWing{WingID: w.Id, Name: w.Name, Squads: squads}
	}
	return ListFleetWingsOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, Wings: wings}, nil
}

// --- create_fleet_wing ---

// CreateFleetWingInput is create_fleet_wing's input.
type CreateFleetWingInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
}

// CreateFleetWingOutput is create_fleet_wing's result.
type CreateFleetWingOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
}

// CreateWing creates a wing in a fleet on EVE's server.
func (s *Service) CreateWing(ctx context.Context, in CreateFleetWingInput) (CreateFleetWingOutput, error) {
	const what = "create fleet wing"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CreateFleetWingOutput{}, err
	}
	wingID, err := client.CreateFleetWing(ctx, in.FleetID)
	if err != nil {
		return CreateFleetWingOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CreateFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: wingID}, nil
}

// --- rename_fleet_wing ---

// RenameFleetWingInput is rename_fleet_wing's input.
type RenameFleetWingInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64  `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	WingID      int64  `json:"wingId" jsonschema:"the wing ID to rename, from {{op list_fleet_wings}}"`
	Name        string `json:"name" jsonschema:"the wing's new name"`
}

// RenameFleetWingOutput is rename_fleet_wing's result.
type RenameFleetWingOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	WingID      int64  `json:"wingId"`
	Name        string `json:"name"`
}

// RenameWing renames a fleet wing on EVE's server.
func (s *Service) RenameWing(ctx context.Context, in RenameFleetWingInput) (RenameFleetWingOutput, error) {
	const what = "rename fleet wing"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return RenameFleetWingOutput{}, err
	}
	if err := client.RenameFleetWing(ctx, in.FleetID, in.WingID, in.Name); err != nil {
		return RenameFleetWingOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return RenameFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID, Name: in.Name}, nil
}

// --- delete_fleet_wing ---

// DeleteFleetWingInput is delete_fleet_wing's input.
type DeleteFleetWingInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	WingID      int64 `json:"wingId" jsonschema:"the wing ID to delete, from {{op list_fleet_wings}} -- the wing and any squads within it must be empty"`
}

// DeleteFleetWingOutput is delete_fleet_wing's result.
type DeleteFleetWingOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
}

// DeleteWing deletes a fleet wing on EVE's server. A wing that isn't empty is
// ESI's to refuse; its error is passed up.
func (s *Service) DeleteWing(ctx context.Context, in DeleteFleetWingInput) (DeleteFleetWingOutput, error) {
	const what = "delete fleet wing"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DeleteFleetWingOutput{}, err
	}
	if err := client.DeleteFleetWing(ctx, in.FleetID, in.WingID); err != nil {
		return DeleteFleetWingOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return DeleteFleetWingOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID}, nil
}

// --- create_fleet_squad ---

// CreateFleetSquadInput is create_fleet_squad's input.
type CreateFleetSquadInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	WingID      int64 `json:"wingId" jsonschema:"the wing ID to create the squad in, from {{op list_fleet_wings}}"`
}

// CreateFleetSquadOutput is create_fleet_squad's result.
type CreateFleetSquadOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	WingID      int64 `json:"wingId"`
	SquadID     int64 `json:"squadId"`
}

// CreateSquad creates a squad in a fleet wing on EVE's server.
func (s *Service) CreateSquad(ctx context.Context, in CreateFleetSquadInput) (CreateFleetSquadOutput, error) {
	const what = "create fleet squad"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CreateFleetSquadOutput{}, err
	}
	squadID, err := client.CreateFleetSquad(ctx, in.FleetID, in.WingID)
	if err != nil {
		return CreateFleetSquadOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CreateFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, WingID: in.WingID, SquadID: squadID}, nil
}

// --- rename_fleet_squad ---

// RenameFleetSquadInput is rename_fleet_squad's input.
type RenameFleetSquadInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64  `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	SquadID     int64  `json:"squadId" jsonschema:"the squad ID to rename, from {{op list_fleet_wings}}"`
	Name        string `json:"name" jsonschema:"the squad's new name"`
}

// RenameFleetSquadOutput is rename_fleet_squad's result.
type RenameFleetSquadOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	SquadID     int64  `json:"squadId"`
	Name        string `json:"name"`
}

// RenameSquad renames a fleet squad on EVE's server.
func (s *Service) RenameSquad(ctx context.Context, in RenameFleetSquadInput) (RenameFleetSquadOutput, error) {
	const what = "rename fleet squad"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return RenameFleetSquadOutput{}, err
	}
	if err := client.RenameFleetSquad(ctx, in.FleetID, in.SquadID, in.Name); err != nil {
		return RenameFleetSquadOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return RenameFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, SquadID: in.SquadID, Name: in.Name}, nil
}

// --- delete_fleet_squad ---

// DeleteFleetSquadInput is delete_fleet_squad's input.
type DeleteFleetSquadInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander or wing_commander role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	SquadID     int64 `json:"squadId" jsonschema:"the squad ID to delete, from {{op list_fleet_wings}} -- the squad must be empty"`
}

// DeleteFleetSquadOutput is delete_fleet_squad's result.
type DeleteFleetSquadOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	SquadID     int64 `json:"squadId"`
}

// DeleteSquad deletes a fleet squad on EVE's server. A squad that isn't empty
// is ESI's to refuse; its error is passed up.
func (s *Service) DeleteSquad(ctx context.Context, in DeleteFleetSquadInput) (DeleteFleetSquadOutput, error) {
	const what = "delete fleet squad"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DeleteFleetSquadOutput{}, err
	}
	if err := client.DeleteFleetSquad(ctx, in.FleetID, in.SquadID); err != nil {
		return DeleteFleetSquadOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return DeleteFleetSquadOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, SquadID: in.SquadID}, nil
}
