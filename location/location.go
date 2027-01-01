// Package location answers questions about where a logged-in character is and
// what state it is in: its solar system, station or structure, its online
// status, its current ship and its jump fatigue. Its operations are exposed by
// the MCP server and the CLI through operation.Operation.
package location

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	characterLocationESI
	characterOnlineESI
	characterShipESI
	characterFatigueESI
}

// characterLocationESI is the ESI call Get and ReadLocation make.
type characterLocationESI interface {
	CharacterLocation(ctx context.Context) (*esiapi.CharactersLocation, error)
}

// characterOnlineESI is the ESI call Online and ReadOnline make.
type characterOnlineESI interface {
	CharacterOnline(ctx context.Context) (*esi.CharacterOnlineStatus, error)
}

// characterShipESI is the ESI call Ship and ReadShip make.
type characterShipESI interface {
	CharacterShip(ctx context.Context) (*esiapi.CharactersShip, error)
}

// characterFatigueESI is the ESI call Fatigue and ReadFatigue make.
type characterFatigueESI interface {
	CharacterFatigue(ctx context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error)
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

// Service holds the location operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// store is the logged-in character registry, types resolves type names and
// names system and station names. It is generic so callers outside the
// package can pass concrete values without naming the unexported interfaces.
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
		operation.New("get_character_location",
			"Get a logged-in EVE Online character's current solar system, and station or structure ID if docked/boarded.",
			operation.Read, s.Get),
		operation.New("get_character_online",
			"Get a logged-in EVE Online character's online status and login history.",
			operation.Read, s.Online),
		operation.New("get_character_ship",
			"Get a logged-in EVE Online character's current ship.",
			operation.Read, s.Ship),
		operation.New("get_character_fatigue",
			"Get a logged-in EVE Online character's jump fatigue state.",
			operation.Read, s.Fatigue),
	}
}

// --- get_character_location ---

// ReadLocation reads a character's solar system, and the station or structure
// it is in if docked or boarded. The planners read locations through it too.
func ReadLocation(ctx context.Context, client characterLocationESI) (int64, *int64, *int64, error) {
	loc, err := client.CharacterLocation(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	return loc.SolarSystemId, loc.StationId, loc.StructureId, nil
}

type GetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type GetOutput struct {
	CharacterID     int32  `json:"characterId"`
	SolarSystemID   int64  `json:"solarSystemId"`
	SolarSystemName string `json:"solarSystemName,omitempty"`
	StationID       *int64 `json:"stationId,omitempty"`
	StationName     string `json:"stationName,omitempty"`
	StructureID     *int64 `json:"structureId,omitempty"`
}

// Get returns a character's current location.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	const what = "get character location"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetOutput{}, err
	}
	solarSystemID, stationID, structureID, err := ReadLocation(ctx, client)
	if err != nil {
		return GetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	systemNames := s.names.SystemNames(ctx, []int64{solarSystemID})
	var stationName string
	if stationID != nil {
		stationName = s.names.StationNames(ctx, []int64{*stationID})[*stationID]
	}
	return GetOutput{CharacterID: in.CharacterID, SolarSystemID: solarSystemID, SolarSystemName: systemNames[solarSystemID], StationID: stationID, StationName: stationName, StructureID: structureID}, nil
}

// --- get_character_online ---

// ReadOnline reads a character's online status and login history. The
// logistics overview reads online status through it too.
func ReadOnline(ctx context.Context, client characterOnlineESI) (*esi.CharacterOnlineStatus, error) {
	return client.CharacterOnline(ctx)
}

type OnlineInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type OnlineOutput struct {
	CharacterID int32      `json:"characterId"`
	Online      bool       `json:"online"`
	LastLogin   *time.Time `json:"lastLogin,omitempty"`
	LastLogout  *time.Time `json:"lastLogout,omitempty"`
	Logins      *int64     `json:"logins,omitempty"`
}

// Online returns a character's online status and login history.
func (s *Service) Online(ctx context.Context, in OnlineInput) (OnlineOutput, error) {
	const what = "get character online status"
	// The opener's error says the client couldn't be opened, as it always has here.
	open := func(ctx context.Context, characterID int32) (characterESI, error) {
		c, err := s.openCharacter(ctx, characterID)
		if err != nil {
			return nil, fmt.Errorf("open ESI client: %w", err)
		}
		return c, nil
	}
	client, err := character.Open(ctx, s.characters, open, in.CharacterID, what)
	if err != nil {
		return OnlineOutput{}, err
	}
	status, err := ReadOnline(ctx, client)
	if err != nil {
		return OnlineOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return OnlineOutput{CharacterID: in.CharacterID, Online: status.Online, LastLogin: status.LastLogin, LastLogout: status.LastLogout, Logins: status.Logins}, nil
}

// --- get_character_ship ---

// ReadShip reads a character's current ship: its item ID, name and type ID.
// The logistics overview reads ships through it too.
func ReadShip(ctx context.Context, client characterShipESI) (int64, string, int64, error) {
	ship, err := client.CharacterShip(ctx)
	if err != nil {
		return 0, "", 0, err
	}
	return ship.ShipItemId, ship.ShipName, ship.ShipTypeId, nil
}

type ShipInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type ShipOutput struct {
	CharacterID  int32  `json:"characterId"`
	ShipItemID   int64  `json:"shipItemId"`
	ShipName     string `json:"shipName"`
	ShipTypeID   int64  `json:"shipTypeId"`
	ShipTypeName string `json:"shipTypeName,omitempty"`
}

// Ship returns a character's current ship.
func (s *Service) Ship(ctx context.Context, in ShipInput) (ShipOutput, error) {
	const what = "get character ship"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ShipOutput{}, err
	}
	shipItemID, shipName, shipTypeID, err := ReadShip(ctx, client)
	if err != nil {
		return ShipOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	names := s.types.TypeNames(ctx, []int64{shipTypeID})
	return ShipOutput{CharacterID: in.CharacterID, ShipItemID: shipItemID, ShipName: shipName, ShipTypeID: shipTypeID, ShipTypeName: names[shipTypeID]}, nil
}

// --- get_character_fatigue ---

type FatigueInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type FatigueOutput struct {
	CharacterID           int32      `json:"characterId"`
	JumpFatigueExpireDate *time.Time `json:"jumpFatigueExpireDate,omitempty"`
	LastJumpDate          *time.Time `json:"lastJumpDate,omitempty"`
	LastUpdateDate        *time.Time `json:"lastUpdateDate,omitempty"`
}

// ReadFatigue reads a character's jump fatigue. The logistics overview reads
// fatigue through it too.
func ReadFatigue(ctx context.Context, client characterFatigueESI, characterID int32) (FatigueOutput, error) {
	fatigue, err := client.CharacterFatigue(ctx)
	if err != nil {
		return FatigueOutput{}, err
	}
	return FatigueOutput{CharacterID: characterID, JumpFatigueExpireDate: fatigue.JumpFatigueExpireDate, LastJumpDate: fatigue.LastJumpDate, LastUpdateDate: fatigue.LastUpdateDate}, nil
}

// Fatigue returns a character's jump fatigue state.
func (s *Service) Fatigue(ctx context.Context, in FatigueInput) (FatigueOutput, error) {
	const what = "get character fatigue"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return FatigueOutput{}, err
	}
	out, err := ReadFatigue(ctx, client, in.CharacterID)
	if err != nil {
		return FatigueOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// --- naming a place ---

// stationNames resolves station IDs to names for PlaceName.
type stationNames interface {
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// PlaceName names a station from the SDE, or a structure from the saved
// structures, falling back to its ID.
func PlaceName(ctx context.Context, names stationNames, cfg config.Config, id int64) string {
	if s, ok := cfg.Structure(id); ok {
		return s.Name
	}
	if got := names.StationNames(ctx, []int64{id}); got[id] != "" {
		return got[id]
	}
	return fmt.Sprintf("structure %d", id)
}
