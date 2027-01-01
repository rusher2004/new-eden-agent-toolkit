// Package fleet answers questions about a logged-in character's fleet and
// changes it: the character's current fleet, a fleet's settings and members,
// and inviting, moving and kicking members. Every operation is private: it
// acts as a specific character, and ESI itself enforces the fleet role each
// one needs with a 403, which this package passes up as an ordinary error
// rather than re-deriving the rule. Its operations are exposed by the MCP
// server and the CLI through operation.Operation.
package fleet

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
// UpdateFleet, InviteFleetMember, MoveFleetMember, KickFleetMember and the
// wing and squad creates, renames and deletes change state on EVE's server.
type characterESI interface {
	CharacterFleet(ctx context.Context) (*esiapi.CharactersCharacterIdFleetGet, error)
	FleetInfo(ctx context.Context, fleetID int64) (*esiapi.FleetsFleetIdGet, error)
	UpdateFleet(ctx context.Context, fleetID int64, isFreeMove *bool, motd *string) error
	FleetMembers(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdMembersGetInner, error)
	InviteFleetMember(ctx context.Context, fleetID, characterID int64, role string, wingID, squadID *int64) error
	MoveFleetMember(ctx context.Context, fleetID, memberID int64, role string, wingID, squadID *int64) error
	KickFleetMember(ctx context.Context, fleetID, memberID int64) error
	FleetWings(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error)
	CreateFleetWing(ctx context.Context, fleetID int64) (int64, error)
	RenameFleetWing(ctx context.Context, fleetID, wingID int64, name string) error
	DeleteFleetWing(ctx context.Context, fleetID, wingID int64) error
	CreateFleetSquad(ctx context.Context, fleetID, wingID int64) (int64, error)
	RenameFleetSquad(ctx context.Context, fleetID, squadID int64, name string) error
	DeleteFleetSquad(ctx context.Context, fleetID, squadID int64) error
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive ShipTypeName field.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system and station IDs to names for the additive *Name
// fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the fleet operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// store is the logged-in character registry, types resolves ship type names
// and names resolves system and station names. It is generic so callers
// outside the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L, types T, names N,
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
		types:      types,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_character_fleet",
			"Get a logged-in EVE Online character's current fleet membership.",
			operation.Read, s.CharacterFleet),
		operation.New("get_fleet",
			"Get a fleet's settings, using a logged-in character's fleet membership to authorize.",
			operation.Read, s.Get),
		operation.New("update_fleet",
			"Update a fleet's settings — this changes state on EVE's server.",
			operation.Write, s.Update),
		operation.New("list_fleet_members",
			"List a fleet's members, using a logged-in character's fleet membership to authorize.",
			operation.Read, s.Members),
		operation.New("invite_fleet_member",
			"Invite a character into a fleet — this changes state on EVE's server.",
			operation.Write, s.Invite),
		operation.New("kick_fleet_member",
			"Remove a member from a fleet — this changes state on EVE's server.",
			operation.Write, s.Kick),
		operation.New("move_fleet_member",
			"Move a fleet member to a new role, wing, or squad — this changes state on EVE's server.",
			operation.Write, s.Move),
		operation.New("list_fleet_wings",
			"List a fleet's wings and their nested squads, using a logged-in character's fleet membership to authorize.",
			operation.Read, s.Wings),
		operation.New("create_fleet_wing",
			"Create a new wing in a fleet — this changes state on EVE's server.",
			operation.Write, s.CreateWing),
		operation.New("rename_fleet_wing",
			"Rename a fleet wing — this changes state on EVE's server.",
			operation.Write, s.RenameWing),
		operation.New("delete_fleet_wing",
			"Delete a fleet wing — this changes state on EVE's server.",
			operation.Write, s.DeleteWing),
		operation.New("create_fleet_squad",
			"Create a new squad within a fleet wing — this changes state on EVE's server.",
			operation.Write, s.CreateSquad),
		operation.New("rename_fleet_squad",
			"Rename a fleet squad — this changes state on EVE's server.",
			operation.Write, s.RenameSquad),
		operation.New("delete_fleet_squad",
			"Delete a fleet squad — this changes state on EVE's server.",
			operation.Write, s.DeleteSquad),
	}
}

// validFleetRoles are ESI's own accepted values for a fleet member's role,
// used by invite_fleet_member and move_fleet_member.
var validFleetRoles = map[string]bool{
	"fleet_commander": true,
	"wing_commander":  true,
	"squad_commander": true,
	"squad_member":    true,
}

// --- get_character_fleet ---

// CharacterFleetInput is get_character_fleet's input.
type CharacterFleetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// GetCharacterFleetOutput is get_character_fleet's result: the calling
// character's current fleet membership.
type GetCharacterFleetOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	FleetBossID int64  `json:"fleetBossId"`
	Role        string `json:"role"`
	SquadID     int64  `json:"squadId"`
	WingID      int64  `json:"wingId"`
}

// CharacterFleet returns the character's current fleet membership.
func (s *Service) CharacterFleet(ctx context.Context, in CharacterFleetInput) (GetCharacterFleetOutput, error) {
	const what = "get character fleet"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetCharacterFleetOutput{}, err
	}
	fleet, err := client.CharacterFleet(ctx)
	if err != nil {
		return GetCharacterFleetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return GetCharacterFleetOutput{
		CharacterID: in.CharacterID, FleetID: fleet.FleetId, FleetBossID: fleet.FleetBossId,
		Role: fleet.Role, SquadID: fleet.SquadId, WingID: fleet.WingId,
	}, nil
}

// --- get_fleet ---

// GetFleetInput is get_fleet's input.
type GetFleetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must be a member of the fleet"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
}

// GetFleetOutput is get_fleet's result: fleet-wide settings.
type GetFleetOutput struct {
	CharacterID    int32  `json:"characterId"`
	FleetID        int64  `json:"fleetId"`
	IsFreeMove     bool   `json:"isFreeMove"`
	IsRegistered   bool   `json:"isRegistered"`
	IsVoiceEnabled bool   `json:"isVoiceEnabled"`
	Motd           string `json:"motd"`
}

// Get returns a fleet's settings.
func (s *Service) Get(ctx context.Context, in GetFleetInput) (GetFleetOutput, error) {
	const what = "get fleet"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetFleetOutput{}, err
	}
	fleet, err := client.FleetInfo(ctx, in.FleetID)
	if err != nil {
		return GetFleetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return GetFleetOutput{
		CharacterID: in.CharacterID, FleetID: in.FleetID, IsFreeMove: fleet.IsFreeMove,
		IsRegistered: fleet.IsRegistered, IsVoiceEnabled: fleet.IsVoiceEnabled, Motd: fleet.Motd,
	}, nil
}

// --- update_fleet ---

// UpdateFleetInput is update_fleet's input. IsFreeMove and Motd are pointers:
// an absent one is left unchanged on EVE's server.
type UpdateFleetInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check as -- must have fleet_commander role"`
	FleetID     int64   `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	IsFreeMove  *bool   `json:"isFreeMove,omitempty" jsonschema:"whether free-move is enabled; omit to leave unchanged"`
	Motd        *string `json:"motd,omitempty" jsonschema:"new fleet MOTD in FC-flavoured HTML; omit to leave unchanged"`
}

// UpdateFleetOutput is update_fleet's result.
type UpdateFleetOutput struct {
	CharacterID int32   `json:"characterId"`
	FleetID     int64   `json:"fleetId"`
	IsFreeMove  *bool   `json:"isFreeMove,omitempty"`
	Motd        *string `json:"motd,omitempty"`
}

// Update changes a fleet's settings on EVE's server.
func (s *Service) Update(ctx context.Context, in UpdateFleetInput) (UpdateFleetOutput, error) {
	const what = "update fleet"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return UpdateFleetOutput{}, err
	}
	if err := client.UpdateFleet(ctx, in.FleetID, in.IsFreeMove, in.Motd); err != nil {
		return UpdateFleetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return UpdateFleetOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, IsFreeMove: in.IsFreeMove, Motd: in.Motd}, nil
}

// --- list_fleet_members ---

// FleetMember is one fleet member's role, ship, and location.
type FleetMember struct {
	CharacterID     int64     `json:"characterId"`
	JoinTime        time.Time `json:"joinTime"`
	Role            string    `json:"role"`
	RoleName        string    `json:"roleName"`
	ShipTypeID      int64     `json:"shipTypeId"`
	ShipTypeName    string    `json:"shipTypeName,omitempty"`
	SolarSystemID   int64     `json:"solarSystemId"`
	SolarSystemName string    `json:"solarSystemName,omitempty"`
	SquadID         int64     `json:"squadId"`
	StationID       *int64    `json:"stationId,omitempty"`
	StationName     string    `json:"stationName,omitempty"`
	TakesFleetWarp  bool      `json:"takesFleetWarp"`
	WingID          int64     `json:"wingId"`
}

// ListFleetMembersInput is list_fleet_members' input.
type ListFleetMembersInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must be a member of the fleet"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
}

// ListFleetMembersOutput is list_fleet_members' result.
type ListFleetMembersOutput struct {
	CharacterID int32         `json:"characterId"`
	FleetID     int64         `json:"fleetId"`
	Members     []FleetMember `json:"members"`
}

// Members lists a fleet's members, naming their ships, systems and stations
// where the SDE knows them; a miss leaves the name out rather than failing.
func (s *Service) Members(ctx context.Context, in ListFleetMembersInput) (ListFleetMembersOutput, error) {
	const what = "list fleet members"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListFleetMembersOutput{}, err
	}
	raw, err := client.FleetMembers(ctx, in.FleetID)
	if err != nil {
		return ListFleetMembersOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	members := make([]FleetMember, len(raw))
	for i, m := range raw {
		members[i] = FleetMember{
			CharacterID: m.CharacterId, JoinTime: m.JoinTime, Role: m.Role, RoleName: m.RoleName,
			ShipTypeID: m.ShipTypeId, SolarSystemID: m.SolarSystemId, SquadID: m.SquadId,
			StationID: m.StationId, TakesFleetWarp: m.TakesFleetWarp, WingID: m.WingId,
		}
	}
	shipIDs := make([]int64, len(members))
	systemIDs := make([]int64, len(members))
	var stationIDs []int64
	for i, m := range members {
		shipIDs[i] = m.ShipTypeID
		systemIDs[i] = m.SolarSystemID
		if m.StationID != nil {
			stationIDs = append(stationIDs, *m.StationID)
		}
	}
	shipNames := s.types.TypeNames(ctx, shipIDs)
	systemNames := s.names.SystemNames(ctx, systemIDs)
	stationNames := s.names.StationNames(ctx, stationIDs)
	for i := range members {
		members[i].ShipTypeName = shipNames[members[i].ShipTypeID]
		members[i].SolarSystemName = systemNames[members[i].SolarSystemID]
		if members[i].StationID != nil {
			members[i].StationName = stationNames[*members[i].StationID]
		}
	}
	return ListFleetMembersOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, Members: members}, nil
}

// --- invite_fleet_member ---

// InviteFleetMemberInput is invite_fleet_member's input. WingID and SquadID
// are pointers: an absent one reaches ESI absent, since a zero ID would name a
// wing or squad that doesn't exist.
type InviteFleetMemberInput struct {
	CharacterID       int32  `json:"characterId" jsonschema:"the character ID to check as -- must have appropriate fleet role"`
	FleetID           int64  `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	InviteCharacterID int64  `json:"inviteCharacterId" jsonschema:"the character ID to invite into the fleet"`
	Role              string `json:"role" jsonschema:"one of fleet_commander, wing_commander, squad_commander, squad_member"`
	WingID            *int64 `json:"wingId,omitempty" jsonschema:"required for wing_commander and squad_commander roles"`
	SquadID           *int64 `json:"squadId,omitempty" jsonschema:"required for squad_commander role"`
}

// InviteFleetMemberOutput is invite_fleet_member's result.
type InviteFleetMemberOutput struct {
	CharacterID       int32  `json:"characterId"`
	FleetID           int64  `json:"fleetId"`
	InviteCharacterID int64  `json:"inviteCharacterId"`
	Role              string `json:"role"`
}

// Invite invites a character into a fleet. It changes state on EVE's server,
// so it validates the role BEFORE loading the config or calling ESI, failing
// fast on bad input without an IO round-trip.
func (s *Service) Invite(ctx context.Context, in InviteFleetMemberInput) (InviteFleetMemberOutput, error) {
	const what = "invite fleet member"
	if !validFleetRoles[in.Role] {
		return InviteFleetMemberOutput{}, operation.BadInput(fmt.Errorf("%s: invalid role %q, must be one of fleet_commander, wing_commander, squad_commander, squad_member", what, in.Role))
	}
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return InviteFleetMemberOutput{}, err
	}
	if err := client.InviteFleetMember(ctx, in.FleetID, in.InviteCharacterID, in.Role, in.WingID, in.SquadID); err != nil {
		return InviteFleetMemberOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return InviteFleetMemberOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, InviteCharacterID: in.InviteCharacterID, Role: in.Role}, nil
}

// --- move_fleet_member ---

// MoveFleetMemberInput is move_fleet_member's input. WingID and SquadID are
// pointers: an absent one reaches ESI absent.
type MoveFleetMemberInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check as -- must have appropriate fleet role"`
	FleetID     int64  `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	MemberID    int64  `json:"memberId" jsonschema:"the fleet member's character ID, from {{op list_fleet_members}}"`
	Role        string `json:"role" jsonschema:"one of fleet_commander, wing_commander, squad_commander, squad_member"`
	WingID      *int64 `json:"wingId,omitempty" jsonschema:"required for wing_commander, squad_commander, and squad_member roles"`
	SquadID     *int64 `json:"squadId,omitempty" jsonschema:"required for squad_commander and squad_member roles"`
}

// MoveFleetMemberOutput is move_fleet_member's result.
type MoveFleetMemberOutput struct {
	CharacterID int32  `json:"characterId"`
	FleetID     int64  `json:"fleetId"`
	MemberID    int64  `json:"memberId"`
	Role        string `json:"role"`
}

// Move moves a fleet member to a new role, wing or squad. Like Invite it
// validates the role before any IO.
func (s *Service) Move(ctx context.Context, in MoveFleetMemberInput) (MoveFleetMemberOutput, error) {
	const what = "move fleet member"
	if !validFleetRoles[in.Role] {
		return MoveFleetMemberOutput{}, operation.BadInput(fmt.Errorf("%s: invalid role %q, must be one of fleet_commander, wing_commander, squad_commander, squad_member", what, in.Role))
	}
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return MoveFleetMemberOutput{}, err
	}
	if err := client.MoveFleetMember(ctx, in.FleetID, in.MemberID, in.Role, in.WingID, in.SquadID); err != nil {
		return MoveFleetMemberOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return MoveFleetMemberOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, MemberID: in.MemberID, Role: in.Role}, nil
}

// --- kick_fleet_member ---

// KickFleetMemberInput is kick_fleet_member's input.
type KickFleetMemberInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check as -- must have appropriate fleet role"`
	FleetID     int64 `json:"fleetId" jsonschema:"the fleet ID, from {{op get_character_fleet}}"`
	MemberID    int64 `json:"memberId" jsonschema:"the fleet member's character ID to kick, from {{op list_fleet_members}}"`
}

// KickFleetMemberOutput is kick_fleet_member's result.
type KickFleetMemberOutput struct {
	CharacterID int32 `json:"characterId"`
	FleetID     int64 `json:"fleetId"`
	MemberID    int64 `json:"memberId"`
}

// Kick removes a member from a fleet.
func (s *Service) Kick(ctx context.Context, in KickFleetMemberInput) (KickFleetMemberOutput, error) {
	const what = "kick fleet member"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return KickFleetMemberOutput{}, err
	}
	if err := client.KickFleetMember(ctx, in.FleetID, in.MemberID); err != nil {
		return KickFleetMemberOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return KickFleetMemberOutput{CharacterID: in.CharacterID, FleetID: in.FleetID, MemberID: in.MemberID}, nil
}
