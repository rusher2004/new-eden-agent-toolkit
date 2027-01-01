// Package mining answers questions about mining: a character's mining
// ledger, a corporation's moon mining extractions and the mining observers a
// corporation runs, with what each observer recorded. Its operations are
// exposed by the MCP server and the CLI through operation.Operation.
package mining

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
	CharacterMining(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdMiningGetInner, int32, error)
	CorporationMiningExtractions(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningExtractionsGetInner, int32, error)
	CorporationMiningObservers(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversGetInner, int32, error)
	CorporationMiningObserverDetail(ctx context.Context, corporationID, observerID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner, int32, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive *TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system and moon IDs to names for the additive *Name
// fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	MoonNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the mining operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// characters is the logged-in character registry, types resolves type names
// and names system and moon names. It is generic so callers outside the
// package can pass concrete values without naming the unexported interfaces.
func New[C characterESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	characters L, types T, names N,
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
		characters: characters,
		types:      types,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_mining",
			"List a logged-in EVE Online character's mining ledger.",
			operation.Read, s.Ledger),
		operation.New("list_corporation_mining_extractions",
			"List a corporation's moon mining extractions, using a logged-in character's roles to authorize.",
			operation.Read, s.Extractions),
		operation.New("list_corporation_mining_observers",
			"List a corporation's mining observers, using a logged-in character's roles to authorize.",
			operation.Read, s.Observers),
		operation.New("get_corporation_mining_observer_detail",
			"Get the mining ledger recorded by one of a corporation's mining observers, using a logged-in character's roles to authorize.",
			operation.Read, s.ObserverDetail),
	}
}

// pageOrFirst is the page an output reports: page 1 when none was asked for.
func pageOrFirst(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}

// --- list_character_mining (private, paginated) ---

type MiningLedgerEntry struct {
	Date            string `json:"date"`
	Quantity        int64  `json:"quantity"`
	SolarSystemID   int64  `json:"solarSystemId"`
	SolarSystemName string `json:"solarSystemName,omitempty"`
	TypeID          int64  `json:"typeId"`
	TypeName        string `json:"typeName,omitempty"`
}

type LedgerInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type LedgerOutput struct {
	CharacterID int32               `json:"characterId"`
	Page        int32               `json:"page"`
	TotalPages  int32               `json:"totalPages"`
	Ledger      []MiningLedgerEntry `json:"ledger"`
}

// Ledger returns one page of a character's mining ledger, naming each entry's
// type and system. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) Ledger(ctx context.Context, in LedgerInput) (LedgerOutput, error) {
	const what = "list character mining"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return LedgerOutput{}, err
	}
	ledger, totalPages, err := client.CharacterMining(ctx, in.Page)
	if err != nil {
		return LedgerOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MiningLedgerEntry, len(ledger))
	typeIDs := make([]int64, len(ledger))
	systemIDs := make([]int64, len(ledger))
	for i, e := range ledger {
		out[i] = MiningLedgerEntry{Date: e.Date, Quantity: e.Quantity, SolarSystemID: e.SolarSystemId, TypeID: e.TypeId}
		typeIDs[i] = e.TypeId
		systemIDs[i] = e.SolarSystemId
	}
	typeNames := s.types.TypeNames(ctx, typeIDs)
	for i := range out {
		out[i].TypeName = typeNames[out[i].TypeID]
	}
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].SolarSystemName = systemNames[out[i].SolarSystemID]
	}
	return LedgerOutput{CharacterID: in.CharacterID, Page: pageOrFirst(in.Page), TotalPages: totalPages, Ledger: out}, nil
}

// --- list_corporation_mining_extractions (private, paginated) ---

type MiningExtraction struct {
	MoonID              int64     `json:"moonId"`
	MoonName            string    `json:"moonName,omitempty"`
	StructureID         int64     `json:"structureId"`
	ChunkArrivalTime    time.Time `json:"chunkArrivalTime"`
	ExtractionStartTime time.Time `json:"extractionStartTime"`
	NaturalDecayTime    time.Time `json:"naturalDecayTime"`
}

type ExtractionsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ExtractionsOutput struct {
	CharacterID   int32              `json:"characterId"`
	CorporationID int64              `json:"corporationId"`
	Page          int32              `json:"page"`
	TotalPages    int32              `json:"totalPages"`
	Extractions   []MiningExtraction `json:"extractions"`
}

// Extractions returns one page of a corporation's moon mining extractions,
// naming each moon. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) Extractions(ctx context.Context, in ExtractionsInput) (ExtractionsOutput, error) {
	const what = "list corporation mining extractions"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ExtractionsOutput{}, err
	}
	extractions, totalPages, err := client.CorporationMiningExtractions(ctx, in.CorporationID, in.Page)
	if err != nil {
		return ExtractionsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MiningExtraction, len(extractions))
	moonIDs := make([]int64, len(extractions))
	for i, e := range extractions {
		out[i] = MiningExtraction{
			MoonID: e.MoonId, StructureID: e.StructureId, ChunkArrivalTime: e.ChunkArrivalTime,
			ExtractionStartTime: e.ExtractionStartTime, NaturalDecayTime: e.NaturalDecayTime,
		}
		moonIDs[i] = e.MoonId
	}
	moonNames := s.names.MoonNames(ctx, moonIDs)
	for i := range out {
		out[i].MoonName = moonNames[out[i].MoonID]
	}
	return ExtractionsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageOrFirst(in.Page), TotalPages: totalPages, Extractions: out}, nil
}

// --- list_corporation_mining_observers (private, paginated) ---

type MiningObserver struct {
	ObserverID   int64  `json:"observerId"`
	LastUpdated  string `json:"lastUpdated"`
	ObserverType string `json:"observerType"`
}

type ObserversInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ObserversOutput struct {
	CharacterID   int32            `json:"characterId"`
	CorporationID int64            `json:"corporationId"`
	Page          int32            `json:"page"`
	TotalPages    int32            `json:"totalPages"`
	Observers     []MiningObserver `json:"observers"`
}

// Observers returns one page of a corporation's mining observers.
func (s *Service) Observers(ctx context.Context, in ObserversInput) (ObserversOutput, error) {
	const what = "list corporation mining observers"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ObserversOutput{}, err
	}
	observers, totalPages, err := client.CorporationMiningObservers(ctx, in.CorporationID, in.Page)
	if err != nil {
		return ObserversOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MiningObserver, len(observers))
	for i, o := range observers {
		out[i] = MiningObserver{ObserverID: o.ObserverId, LastUpdated: o.LastUpdated, ObserverType: o.ObserverType}
	}
	return ObserversOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageOrFirst(in.Page), TotalPages: totalPages, Observers: out}, nil
}

// --- get_corporation_mining_observer_detail (private, paginated) ---

type MiningObserverEntry struct {
	CharacterID           int64  `json:"characterId"`
	LastUpdated           string `json:"lastUpdated"`
	Quantity              int64  `json:"quantity"`
	RecordedCorporationID int64  `json:"recordedCorporationId"`
	TypeID                int64  `json:"typeId"`
	TypeName              string `json:"typeName,omitempty"`
}

type ObserverDetailInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	ObserverID    int64 `json:"observerId" jsonschema:"the observer ID, from {{op list_corporation_mining_observers}}"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ObserverDetailOutput struct {
	CharacterID   int32                 `json:"characterId"`
	CorporationID int64                 `json:"corporationId"`
	ObserverID    int64                 `json:"observerId"`
	Page          int32                 `json:"page"`
	TotalPages    int32                 `json:"totalPages"`
	Entries       []MiningObserverEntry `json:"entries"`
}

// ObserverDetail returns one page of what a mining observer recorded, naming
// each entry's type. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) ObserverDetail(ctx context.Context, in ObserverDetailInput) (ObserverDetailOutput, error) {
	const what = "get corporation mining observer detail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ObserverDetailOutput{}, err
	}
	entries, totalPages, err := client.CorporationMiningObserverDetail(ctx, in.CorporationID, in.ObserverID, in.Page)
	if err != nil {
		return ObserverDetailOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MiningObserverEntry, len(entries))
	ids := make([]int64, len(entries))
	for i, e := range entries {
		out[i] = MiningObserverEntry{
			CharacterID: e.CharacterId, LastUpdated: e.LastUpdated, Quantity: e.Quantity,
			RecordedCorporationID: e.RecordedCorporationId, TypeID: e.TypeId,
		}
		ids[i] = e.TypeId
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range out {
		out[i].TypeName = names[out[i].TypeID]
	}
	return ObserverDetailOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, ObserverID: in.ObserverID,
		Page: pageOrFirst(in.Page), TotalPages: totalPages, Entries: out,
	}, nil
}
