// Package game drives a logged-in character's live EVE client: setting an
// autopilot waypoint and opening contract, information, market details and
// new mail windows. Every operation changes state on EVE's server, so each is
// a write. Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package game

import (
	"context"
	"fmt"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character; each
// changes state in the character's live EVE client.
type characterESI interface {
	SetAutopilotWaypoint(ctx context.Context, destinationID int64, addToBeginning, clearOtherWaypoints bool) error
	OpenContractWindow(ctx context.Context, contractID int64) error
	OpenInformationWindow(ctx context.Context, targetID int64) error
	OpenMarketDetailsWindow(ctx context.Context, typeID int64) error
	OpenNewMailWindow(ctx context.Context, recipients []int64, subject, body string, toCorpOrAllianceID, toMailingListID *int64) error
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the in-game user interface operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
}

// New returns a Service. openCharacter builds a character's ESI client and
// store is the logged-in character registry. It is generic so callers outside
// the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, L loader](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("set_autopilot_waypoint",
			"Set an autopilot waypoint on the given character's live EVE client — this changes the character's active autopilot route.",
			operation.Write, s.Waypoint),
		operation.New("open_contract_window",
			"Open a contract window on the given character's live EVE client — this changes what's displayed on the character's screen.",
			operation.Write, s.OpenContract),
		operation.New("open_information_window",
			"Open an information window on the given character's live EVE client — this changes what's displayed on the character's screen.",
			operation.Write, s.OpenInformation),
		operation.New("open_market_details_window",
			"Open a market details window on the given character's live EVE client — this changes what's displayed on the character's screen.",
			operation.Write, s.OpenMarketDetails),
		operation.New("open_new_mail_window",
			"Open a pre-filled new mail window on the given character's live EVE client — this changes what's displayed on the character's screen.",
			operation.Write, s.OpenNewMail),
	}
}

// --- set_autopilot_waypoint ---

// WaypointInput is set_autopilot_waypoint's input. Both booleans are required.
type WaypointInput struct {
	CharacterID         int32 `json:"characterId" jsonschema:"the character ID to set the waypoint for"`
	DestinationID       int64 `json:"destinationId" jsonschema:"the item/station/structure/system ID to set as an autopilot waypoint"`
	AddToBeginning      bool  `json:"addToBeginning" jsonschema:"whether to add this waypoint to the beginning of the autopilot route"`
	ClearOtherWaypoints bool  `json:"clearOtherWaypoints" jsonschema:"whether to clear all other waypoints before adding this one"`
}

// WaypointOutput is set_autopilot_waypoint's result.
type WaypointOutput struct {
	CharacterID         int32 `json:"characterId"`
	DestinationID       int64 `json:"destinationId"`
	AddToBeginning      bool  `json:"addToBeginning"`
	ClearOtherWaypoints bool  `json:"clearOtherWaypoints"`
}

// Waypoint sets an autopilot waypoint on the character's live client.
func (s *Service) Waypoint(ctx context.Context, in WaypointInput) (WaypointOutput, error) {
	const what = "set autopilot waypoint"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return WaypointOutput{}, err
	}
	if err := client.SetAutopilotWaypoint(ctx, in.DestinationID, in.AddToBeginning, in.ClearOtherWaypoints); err != nil {
		return WaypointOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return WaypointOutput{
		CharacterID: in.CharacterID, DestinationID: in.DestinationID,
		AddToBeginning: in.AddToBeginning, ClearOtherWaypoints: in.ClearOtherWaypoints,
	}, nil
}

// --- open_contract_window ---

// OpenContractInput is open_contract_window's input.
type OpenContractInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID whose client should open the window"`
	ContractID  int64 `json:"contractId" jsonschema:"the contract ID to open"`
}

// OpenContractOutput is open_contract_window's result.
type OpenContractOutput struct {
	CharacterID int32 `json:"characterId"`
	ContractID  int64 `json:"contractId"`
}

// OpenContract opens a contract window on the character's live client.
func (s *Service) OpenContract(ctx context.Context, in OpenContractInput) (OpenContractOutput, error) {
	const what = "open contract window"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return OpenContractOutput{}, err
	}
	if err := client.OpenContractWindow(ctx, in.ContractID); err != nil {
		return OpenContractOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return OpenContractOutput{CharacterID: in.CharacterID, ContractID: in.ContractID}, nil
}

// --- open_information_window ---

// OpenInformationInput is open_information_window's input.
type OpenInformationInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID whose client should open the window"`
	TargetID    int64 `json:"targetId" jsonschema:"the character/corporation/alliance/item/system ID to show an info window for"`
}

// OpenInformationOutput is open_information_window's result.
type OpenInformationOutput struct {
	CharacterID int32 `json:"characterId"`
	TargetID    int64 `json:"targetId"`
}

// OpenInformation opens an information window on the character's live client.
func (s *Service) OpenInformation(ctx context.Context, in OpenInformationInput) (OpenInformationOutput, error) {
	const what = "open information window"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return OpenInformationOutput{}, err
	}
	if err := client.OpenInformationWindow(ctx, in.TargetID); err != nil {
		return OpenInformationOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return OpenInformationOutput{CharacterID: in.CharacterID, TargetID: in.TargetID}, nil
}

// --- open_market_details_window ---

// OpenMarketDetailsInput is open_market_details_window's input.
type OpenMarketDetailsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID whose client should open the window"`
	TypeID      int64 `json:"typeId" jsonschema:"the item type ID to show market details for"`
}

// OpenMarketDetailsOutput is open_market_details_window's result.
type OpenMarketDetailsOutput struct {
	CharacterID int32 `json:"characterId"`
	TypeID      int64 `json:"typeId"`
}

// OpenMarketDetails opens a market details window on the character's live client.
func (s *Service) OpenMarketDetails(ctx context.Context, in OpenMarketDetailsInput) (OpenMarketDetailsOutput, error) {
	const what = "open market details window"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return OpenMarketDetailsOutput{}, err
	}
	if err := client.OpenMarketDetailsWindow(ctx, in.TypeID); err != nil {
		return OpenMarketDetailsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return OpenMarketDetailsOutput{CharacterID: in.CharacterID, TypeID: in.TypeID}, nil
}

// --- open_new_mail_window ---

// OpenNewMailInput is open_new_mail_window's input.
type OpenNewMailInput struct {
	CharacterID        int32   `json:"characterId" jsonschema:"the character ID whose client should open the window"`
	Recipients         []int64 `json:"recipients" jsonschema:"character/corporation/alliance/mailing-list IDs to pre-fill as recipients"`
	Subject            string  `json:"subject" jsonschema:"the pre-filled mail subject"`
	Body               string  `json:"body" jsonschema:"the pre-filled mail body"`
	ToCorpOrAllianceID *int64  `json:"toCorpOrAllianceId,omitempty" jsonschema:"an extra corporation/alliance mailing-group recipient -- mutually exclusive with toMailingListId"`
	ToMailingListID    *int64  `json:"toMailingListId,omitempty" jsonschema:"an extra mailing-list recipient -- mutually exclusive with toCorpOrAllianceId"`
}

// OpenNewMailOutput is open_new_mail_window's result.
type OpenNewMailOutput struct {
	CharacterID        int32   `json:"characterId"`
	Recipients         []int64 `json:"recipients"`
	Subject            string  `json:"subject"`
	Body               string  `json:"body"`
	ToCorpOrAllianceID *int64  `json:"toCorpOrAllianceId,omitempty"`
	ToMailingListID    *int64  `json:"toMailingListId,omitempty"`
}

// OpenNewMail opens a pre-filled new mail window on the character's live client.
func (s *Service) OpenNewMail(ctx context.Context, in OpenNewMailInput) (OpenNewMailOutput, error) {
	const (
		op   = "open_new_mail_window"
		what = "open new mail window"
	)
	if in.ToCorpOrAllianceID != nil && in.ToMailingListID != nil {
		// The message names two inputs, so it is worded for the adapter reporting it.
		return OpenNewMailOutput{}, operation.BadInput(fmt.Errorf("%s: %w", what, operation.NewWorded(func(n operation.Names) string {
			return fmt.Sprintf("%s and %s are mutually exclusive, set at most one",
				n.Input(op, "toCorpOrAllianceId"), n.Input(op, "toMailingListId"))
		})))
	}
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return OpenNewMailOutput{}, err
	}
	if err := client.OpenNewMailWindow(ctx, in.Recipients, in.Subject, in.Body, in.ToCorpOrAllianceID, in.ToMailingListID); err != nil {
		return OpenNewMailOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return OpenNewMailOutput{
		CharacterID: in.CharacterID, Recipients: in.Recipients, Subject: in.Subject, Body: in.Body,
		ToCorpOrAllianceID: in.ToCorpOrAllianceID, ToMailingListID: in.ToMailingListID,
	}, nil
}
