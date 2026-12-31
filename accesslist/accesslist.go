// Package accesslist answers questions about a character's access lists: the
// lists that grant characters, corporations and alliances access to the
// character's structures and fleets, and who each one lets in. Its operations
// are exposed by the MCP server and the CLI through operation.Operation.
package accesslist

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	AccessLists(ctx context.Context) ([]esiapi.CharactersAccessListsListingAccesslist, error)
	AccessListDetail(ctx context.Context, accessListID int64) (*esiapi.CharactersAccessListsDetail, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the access list operations.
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
		operation.New("list_access_lists",
			"List a logged-in EVE Online character's structure/fleet access list IDs.",
			operation.Read, s.List),
		operation.New("get_access_list",
			"Get the name, description, and membership detail of one of a character's access lists.",
			operation.Read, s.Get),
	}
}

// ListInput is list_access_lists's tool input.
type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// ListOutput is list_access_lists's tool result.
type ListOutput struct {
	CharacterID   int32   `json:"characterId"`
	AccessListIDs []int64 `json:"accessListIds"`
}

// List returns the IDs of a character's access lists.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list access lists"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	lists, err := client.AccessLists(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	ids := make([]int64, len(lists))
	for i, l := range lists {
		ids[i] = l.Id
	}
	return ListOutput{CharacterID: in.CharacterID, AccessListIDs: ids}, nil
}

// AccessListEntry is one access-grant entry (a character, corporation, or alliance) within an
// access list's membership, mapped from ESI's three separate but identically-shaped entry types.
type AccessListEntry struct {
	EntityID int64  `json:"entityId"`
	Access   string `json:"access"`
}

// GetInput is get_access_list's tool input.
type GetInput struct {
	CharacterID  int32 `json:"characterId" jsonschema:"the character ID to check"`
	AccessListID int64 `json:"accessListId" jsonschema:"the access list ID, from {{op list_access_lists}}"`
}

// GetOutput is get_access_list's tool result.
type GetOutput struct {
	CharacterID   int32             `json:"characterId"`
	AccessListID  int64             `json:"accessListId"`
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	AllowEveryone bool              `json:"allowEveryone"`
	Characters    []AccessListEntry `json:"characters"`
	Corporations  []AccessListEntry `json:"corporations"`
	Alliances     []AccessListEntry `json:"alliances"`
}

// Get returns one access list's name, description and membership.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get access list")
	if err != nil {
		return GetOutput{}, err
	}
	detail, err := client.AccessListDetail(ctx, in.AccessListID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get access list detail: %w", err)
	}

	characters := make([]AccessListEntry, len(detail.Membership.Characters))
	for i, e := range detail.Membership.Characters {
		characters[i] = AccessListEntry{EntityID: e.CharacterId, Access: e.Access}
	}
	corporations := make([]AccessListEntry, len(detail.Membership.Corporations))
	for i, e := range detail.Membership.Corporations {
		corporations[i] = AccessListEntry{EntityID: e.CorporationId, Access: e.Access}
	}
	alliances := make([]AccessListEntry, len(detail.Membership.Alliances))
	for i, e := range detail.Membership.Alliances {
		alliances[i] = AccessListEntry{EntityID: e.AllianceId, Access: e.Access}
	}

	return GetOutput{
		CharacterID:   in.CharacterID,
		AccessListID:  in.AccessListID,
		Name:          detail.Name,
		Description:   detail.Description,
		AllowEveryone: detail.Membership.AllowEveryone,
		Characters:    characters,
		Corporations:  corporations,
		Alliances:     alliances,
	}, nil
}
