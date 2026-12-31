// Package fitting answers questions about a logged-in character's saved ship
// fittings and changes them: listing them, saving a new one and deleting one.
// Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package fitting

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character. Create
// and Delete change state on EVE's server.
type characterESI interface {
	CharacterFittings(ctx context.Context) ([]esiapi.CharactersCharacterIdFittingsGetInner, error)
	CreateCharacterFitting(ctx context.Context, description string, items []esiapi.PostCharactersCharacterIdFittingsRequestItemsInner, name string, shipTypeID int64) (int64, error)
	DeleteCharacterFitting(ctx context.Context, fittingID int64) error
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

// Service holds the fitting operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
}

// New returns a Service. openCharacter builds a character's ESI client, store
// is the logged-in character registry and types resolves type names. It is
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
		operation.New("list_character_fittings",
			"List a logged-in EVE Online character's saved ship fittings.",
			operation.Read, s.List),
		operation.New("create_character_fitting",
			"Save a new ship fitting for a logged-in character — this creates a new fitting on EVE's server.",
			operation.Write, s.Create),
		operation.New("delete_character_fitting",
			"Delete one of a logged-in character's saved ship fittings — this deletes the fitting on EVE's server.",
			operation.Write, s.Delete),
	}
}

// --- list_character_fittings ---

type Item struct {
	Flag     string `json:"flag"`
	Quantity int64  `json:"quantity"`
	TypeID   int64  `json:"typeId"`
	TypeName string `json:"typeName,omitempty"`
}

type Fitting struct {
	FittingID    int64  `json:"fittingId"`
	ShipTypeID   int64  `json:"shipTypeId"`
	ShipTypeName string `json:"shipTypeName,omitempty"`
	Description  string `json:"description"`
	Name         string `json:"name"`
	Items        []Item `json:"items"`
}

type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type ListOutput struct {
	CharacterID int32     `json:"characterId"`
	Fittings    []Fitting `json:"fittings"`
}

// List lists a character's saved fittings.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list character fittings"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	found, err := client.CharacterFittings(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	fittings := make([]Fitting, len(found))
	for i, f := range found {
		items := make([]Item, len(f.Items))
		for j, it := range f.Items {
			items[j] = Item{Flag: it.Flag, Quantity: it.Quantity, TypeID: it.TypeId}
		}
		fittings[i] = Fitting{FittingID: f.FittingId, ShipTypeID: f.ShipTypeId, Description: f.Description, Name: f.Name, Items: items}
	}
	// Collect type IDs from both levels for enrichment.
	ids := make([]int64, 0, len(fittings))
	for _, f := range fittings {
		ids = append(ids, f.ShipTypeID)
		for _, it := range f.Items {
			ids = append(ids, it.TypeID)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range fittings {
		fittings[i].ShipTypeName = names[fittings[i].ShipTypeID]
		for j := range fittings[i].Items {
			fittings[i].Items[j].TypeName = names[fittings[i].Items[j].TypeID]
		}
	}
	return ListOutput{CharacterID: in.CharacterID, Fittings: fittings}, nil
}

// --- create_character_fitting (write) ---

type ItemInput struct {
	Flag     string `json:"flag" jsonschema:"fitting location for the item, e.g. HiSlot0, LoSlot0, Cargo"`
	Quantity int64  `json:"quantity" jsonschema:"how many of this item to fit"`
	TypeID   int64  `json:"typeId" jsonschema:"the item's type ID"`
}

type CreateInput struct {
	CharacterID int32       `json:"characterId" jsonschema:"the character ID to check"`
	Description string      `json:"description" jsonschema:"the fitting's description"`
	Name        string      `json:"name" jsonschema:"the fitting's name"`
	ShipTypeID  int64       `json:"shipTypeId" jsonschema:"the ship type ID this fitting is for"`
	Items       []ItemInput `json:"items" jsonschema:"the modules/items in this fitting"`
}

type CreateOutput struct {
	CharacterID int32 `json:"characterId"`
	FittingID   int64 `json:"fittingId"`
}

// Create saves a new fitting. It creates a fitting on EVE's server.
func (s *Service) Create(ctx context.Context, in CreateInput) (CreateOutput, error) {
	const what = "create character fitting"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CreateOutput{}, err
	}
	items := make([]esiapi.PostCharactersCharacterIdFittingsRequestItemsInner, len(in.Items))
	for i, it := range in.Items {
		items[i] = esiapi.PostCharactersCharacterIdFittingsRequestItemsInner{Flag: it.Flag, Quantity: it.Quantity, TypeId: it.TypeID}
	}
	fittingID, err := client.CreateCharacterFitting(ctx, in.Description, items, in.Name, in.ShipTypeID)
	if err != nil {
		return CreateOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CreateOutput{CharacterID: in.CharacterID, FittingID: fittingID}, nil
}

// --- delete_character_fitting (write) ---

type DeleteInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	FittingID   int64 `json:"fittingId" jsonschema:"the fitting ID to delete"`
}

type DeleteOutput struct {
	CharacterID int32 `json:"characterId"`
	FittingID   int64 `json:"fittingId"`
}

// Delete deletes a saved fitting. It deletes the fitting on EVE's server.
func (s *Service) Delete(ctx context.Context, in DeleteInput) (DeleteOutput, error) {
	const what = "delete character fitting"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DeleteOutput{}, err
	}
	if err := client.DeleteCharacterFitting(ctx, in.FittingID); err != nil {
		return DeleteOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return DeleteOutput{CharacterID: in.CharacterID, FittingID: in.FittingID}, nil
}
