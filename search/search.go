// Package search finds EVE entities (characters, corporations, systems, items
// and more) by name, as a logged-in character is allowed to see them. Its
// operation is exposed by the MCP server and the CLI through
// operation.Operation.
package search

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI call Service makes as a logged-in character.
type characterESI interface {
	CharacterSearch(ctx context.Context, categories []string, search string, strict bool) (*esiapi.CharactersCharacterIdSearchGet, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive inventory type names.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the search operation.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
}

// New returns a Service. openCharacter builds a character's ESI client, store
// is the logged-in character registry, and types resolves type names. It is
// generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func New[C characterESI, L loader, T typeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L, types T,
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
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("search_character",
			"Search for entities (characters, corporations, systems, etc.) matching a string, scoped to a logged-in character's search permissions.",
			operation.Read, s.Find),
	}
}

type SearchResults struct {
	Agent              []int64  `json:"agent,omitempty"`
	Alliance           []int64  `json:"alliance,omitempty"`
	Character          []int64  `json:"character,omitempty"`
	Constellation      []int64  `json:"constellation,omitempty"`
	Corporation        []int64  `json:"corporation,omitempty"`
	Faction            []int64  `json:"faction,omitempty"`
	InventoryType      []int64  `json:"inventoryType,omitempty"`
	InventoryTypeNames []string `json:"inventoryTypeNames,omitempty"`
	Region             []int64  `json:"region,omitempty"`
	SolarSystem        []int64  `json:"solarSystem,omitempty"`
	Station            []int64  `json:"station,omitempty"`
	Structure          []int64  `json:"structure,omitempty"`
}

type FindInput struct {
	CharacterID int32    `json:"characterId" jsonschema:"the character ID to check"`
	Categories  []string `json:"categories" jsonschema:"1-11 of: agent, alliance, character, constellation, corporation, faction, inventory_type, region, solar_system, station, structure"`
	Search      string   `json:"search" jsonschema:"the search string, at least 3 characters"`
	Strict      bool     `json:"strict,omitempty" jsonschema:"require an exact match instead of a substring match; omit for false"`
}

type FindOutput struct {
	CharacterID int32         `json:"characterId"`
	Results     SearchResults `json:"results"`
}

// Find searches for entities matching a string in the given categories, as
// the character is allowed to see them. An omitted Strict means a substring
// match.
func (s *Service) Find(ctx context.Context, in FindInput) (FindOutput, error) {
	const what = "search character"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return FindOutput{}, err
	}
	results, err := client.CharacterSearch(ctx, in.Categories, in.Search, in.Strict)
	if err != nil {
		return FindOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	nameMap := s.types.TypeNames(ctx, results.InventoryType)
	inventoryTypeNames := make([]string, len(results.InventoryType))
	for i, id := range results.InventoryType {
		inventoryTypeNames[i] = nameMap[id]
	}
	return FindOutput{CharacterID: in.CharacterID, Results: SearchResults{
		Agent: results.Agent, Alliance: results.Alliance, Character: results.Character,
		Constellation: results.Constellation, Corporation: results.Corporation, Faction: results.Faction,
		InventoryType: results.InventoryType, InventoryTypeNames: inventoryTypeNames, Region: results.Region, SolarSystem: results.SolarSystem,
		Station: results.Station, Structure: results.Structure,
	}}, nil
}
