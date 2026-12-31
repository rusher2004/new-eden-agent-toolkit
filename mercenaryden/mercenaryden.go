// Package mercenaryden answers questions about a character's mercenary dens
// and their tactical operations: the dens a character has, one den's details,
// and the tactical operations a character can run. Its operations are exposed
// by the MCP server and the CLI through operation.Operation.
package mercenaryden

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
type characterESI interface {
	CharacterMercenaryDens(ctx context.Context) ([]esiapi.CharactersStructuresMercenaryDensListingMercenaryden, error)
	CharacterMercenaryDenDetail(ctx context.Context, mercenaryDenID int64) (*esiapi.CharactersStructuresMercenaryDensDetail, error)
	MercenaryTacticalOperations(ctx context.Context) ([]esiapi.CharactersMercenaryTacticalOperationsListingOperation, error)
	MercenaryTacticalOperationDetail(ctx context.Context, operationID string) (*esiapi.CharactersMercenaryTacticalOperationsDetail, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive *Name fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// planetNames resolves planet IDs to names for the additive *Name fields.
type planetNames interface {
	PlanetNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the mercenary den operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
	planets       planetNames
}

// New returns a Service. openCharacter builds a character's ESI client, store
// is the logged-in character registry, and types and planets resolve names. It
// is generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func New[C characterESI, L loader, T typeNames, P planetNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L, types T, planets P,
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
		planets:    planets,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_mercenary_dens",
			"List the given character's mercenary dens (includes resolved planet name).",
			operation.Read, s.List),
		operation.New("get_character_mercenary_den",
			"Get full detail on one of the given character's mercenary dens: evolution stats, infomorph count, reinforcement timer, and attached skyhook.",
			operation.Read, s.Get),
		operation.New("list_mercenary_tactical_operations",
			"List a logged-in EVE Online character's mercenary tactical operations.",
			operation.Read, s.OperationList),
		operation.New("get_mercenary_tactical_operation",
			"Get detail (dungeon type, mercenary den, state, expiry) for one mercenary tactical operation.",
			operation.Read, s.Operation),
	}
}

// --- list_character_mercenary_dens ---

// MercenaryDen is one of a character's mercenary dens.
type MercenaryDen struct {
	ID         int64  `json:"id"`
	PlanetID   int64  `json:"planetId"`
	PlanetName string `json:"planetName,omitempty"`
}

// ListInput is list_character_mercenary_dens's tool input.
type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// ListOutput is list_character_mercenary_dens's tool result.
type ListOutput struct {
	CharacterID int32          `json:"characterId"`
	Dens        []MercenaryDen `json:"dens"`
}

// List returns a character's mercenary dens, naming each den's planet.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character mercenary dens")
	if err != nil {
		return ListOutput{}, err
	}
	raw, err := client.CharacterMercenaryDens(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list character mercenary dens: read mercenary dens: %w", err)
	}
	dens := make([]MercenaryDen, len(raw))
	ids := make([]int64, len(raw))
	for i, d := range raw {
		dens[i] = MercenaryDen{ID: d.Id, PlanetID: d.PlanetId}
		ids[i] = d.PlanetId
	}
	names := s.planets.PlanetNames(ctx, ids)
	for i := range dens {
		dens[i].PlanetName = names[dens[i].PlanetID]
	}
	return ListOutput{CharacterID: in.CharacterID, Dens: dens}, nil
}

// --- get_character_mercenary_den ---

// EvolutionStat is one evolution track's amount and level.
type EvolutionStat struct {
	Amount int64  `json:"amount"`
	Level  string `json:"level"`
}

// Evolution is a mercenary den's two evolution tracks.
type Evolution struct {
	Anarchy     EvolutionStat `json:"anarchy"`
	Development EvolutionStat `json:"development"`
}

// SkyhookRef is the skyhook a mercenary den is attached to.
type SkyhookRef struct {
	CorporationID int64  `json:"corporationId"`
	ID            int64  `json:"id"`
	PlanetID      int64  `json:"planetId"`
	PlanetName    string `json:"planetName,omitempty"`
}

// MercenaryDenDetail is get_character_mercenary_den's tool result.
type MercenaryDenDetail struct {
	ID               int64      `json:"id"`
	TypeID           int64      `json:"typeId"`
	TypeName         string     `json:"typeName,omitempty"`
	State            string     `json:"state"`
	Evolution        Evolution  `json:"evolution"`
	InfomorphsAmount int64      `json:"infomorphsAmount"`
	ReinforcementEnd *time.Time `json:"reinforcementEnd,omitempty"`
	Skyhook          SkyhookRef `json:"skyhook"`
}

// GetInput is get_character_mercenary_den's tool input.
type GetInput struct {
	CharacterID    int32 `json:"characterId" jsonschema:"the character ID to check"`
	MercenaryDenID int64 `json:"mercenaryDenId" jsonschema:"the mercenary den ID to look up"`
}

// Get returns one of a character's mercenary dens, naming its type and its
// skyhook's planet.
func (s *Service) Get(ctx context.Context, in GetInput) (MercenaryDenDetail, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get character mercenary den")
	if err != nil {
		return MercenaryDenDetail{}, err
	}
	d, err := client.CharacterMercenaryDenDetail(ctx, in.MercenaryDenID)
	if err != nil {
		return MercenaryDenDetail{}, fmt.Errorf("get character mercenary den: read mercenary den %d: %w", in.MercenaryDenID, err)
	}
	out := MercenaryDenDetail{
		ID:     d.Id,
		TypeID: d.TypeId,
		State:  d.State,
		Evolution: Evolution{
			Anarchy:     EvolutionStat{Amount: d.Evolution.Anarchy.Amount, Level: d.Evolution.Anarchy.Level},
			Development: EvolutionStat{Amount: d.Evolution.Development.Amount, Level: d.Evolution.Development.Level},
		},
		InfomorphsAmount: d.Infomorphs.Amount,
		Skyhook: SkyhookRef{
			CorporationID: d.Skyhook.CorporationId,
			ID:            d.Skyhook.Id,
			PlanetID:      d.Skyhook.PlanetId,
		},
	}
	if d.ReinforcementTimer != nil {
		out.ReinforcementEnd = &d.ReinforcementTimer.End
	}
	out.TypeName = s.types.TypeNames(ctx, []int64{out.TypeID})[out.TypeID]
	out.Skyhook.PlanetName = s.planets.PlanetNames(ctx, []int64{out.Skyhook.PlanetID})[out.Skyhook.PlanetID]
	return out, nil
}

// --- list_mercenary_tactical_operations ---

// OperationSummary is one mercenary tactical operation's bare-ID summary.
type OperationSummary struct {
	ID             string `json:"id"`
	MercenaryDenID int64  `json:"mercenaryDenId"`
}

// OperationsInput is list_mercenary_tactical_operations's tool input.
type OperationsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// OperationsOutput is list_mercenary_tactical_operations's tool result.
type OperationsOutput struct {
	CharacterID int32              `json:"characterId"`
	Operations  []OperationSummary `json:"operations"`
}

// OperationList returns a character's mercenary tactical operations.
func (s *Service) OperationList(ctx context.Context, in OperationsInput) (OperationsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list mercenary tactical operations")
	if err != nil {
		return OperationsOutput{}, err
	}
	ops, err := client.MercenaryTacticalOperations(ctx)
	if err != nil {
		return OperationsOutput{}, fmt.Errorf("list mercenary tactical operations: %w", err)
	}
	out := make([]OperationSummary, len(ops))
	for i, o := range ops {
		out[i] = OperationSummary{ID: o.Id, MercenaryDenID: o.MercenaryDenId}
	}
	return OperationsOutput{CharacterID: in.CharacterID, Operations: out}, nil
}

// --- get_mercenary_tactical_operation ---

// OperationInput is get_mercenary_tactical_operation's tool input.
type OperationInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check"`
	OperationID string `json:"operationId" jsonschema:"the operation ID, from {{op list_mercenary_tactical_operations}}"`
}

// OperationOutput is get_mercenary_tactical_operation's tool result.
type OperationOutput struct {
	CharacterID     int32     `json:"characterId"`
	OperationID     string    `json:"operationId"`
	DungeonTypeID   int64     `json:"dungeonTypeId"`
	DungeonTypeName string    `json:"dungeonTypeName,omitempty"`
	MercenaryDenID  int64     `json:"mercenaryDenId"`
	State           string    `json:"state"`
	Expires         time.Time `json:"expires"`
}

// Operation returns one mercenary tactical operation, naming its dungeon type.
func (s *Service) Operation(ctx context.Context, in OperationInput) (OperationOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get mercenary tactical operation")
	if err != nil {
		return OperationOutput{}, err
	}
	d, err := client.MercenaryTacticalOperationDetail(ctx, in.OperationID)
	if err != nil {
		return OperationOutput{}, fmt.Errorf("get mercenary tactical operation detail: %w", err)
	}
	names := s.types.TypeNames(ctx, []int64{d.DungeonTypeId})
	return OperationOutput{
		CharacterID:     in.CharacterID,
		OperationID:     in.OperationID,
		DungeonTypeID:   d.DungeonTypeId,
		DungeonTypeName: names[d.DungeonTypeId],
		MercenaryDenID:  d.MercenaryDenId,
		State:           d.State,
		Expires:         d.Expires,
	}, nil
}
