// Package contract answers questions about EVE contracts: which ones a
// logged-in character, a corporation or a region's public listing holds, what
// is in them and who has bid on them. Its operations are exposed by the MCP
// server and the CLI through operation.Operation.
package contract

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
	CharacterContracts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContractsGetInner, int32, error)
	CharacterContractBids(ctx context.Context, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, error)
	CharacterContractItems(ctx context.Context, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error)
	CorporationContracts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContractsGetInner, int32, error)
	CorporationContractBids(ctx context.Context, corporationID int64, contractID int64, page int32) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, int32, error)
	CorporationContractItems(ctx context.Context, corporationID int64, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error)
}

// publicListESI is the public ESI call ListPublic makes.
type publicListESI interface {
	PublicContracts(ctx context.Context, regionID int64, page int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error)
}

// publicItemsESI is the public ESI call PublicItems makes.
type publicItemsESI interface {
	PublicContractItems(ctx context.Context, contractID int64, page int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error)
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	publicListESI
	publicItemsESI
	PublicContractBids(ctx context.Context, contractID int64, page int32) ([]esiapi.ContractsPublicBidsContractIdGetInner, int32, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive TypeName field.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the contract operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, store is the logged-in character registry, and
// types resolves type names. It is generic so callers outside the package can
// pass concrete values without naming the unexported interfaces.
func New[C characterESI, P publicESI, L loader, T typeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T,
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
		openPublic: func() publicESI { return openPublic() },
		characters: store,
		types:      types,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_contracts",
			"List a logged-in EVE Online character's contracts.",
			operation.Read, s.CharacterContracts),
		operation.New("list_character_contract_bids",
			"List the bids on one of a logged-in character's contracts.",
			operation.Read, s.CharacterBids),
		operation.New("list_character_contract_items",
			"List the items on one of a logged-in character's contracts.",
			operation.Read, s.CharacterItems),
		operation.New("list_corporation_contracts",
			"List a corporation's contracts, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationContracts),
		operation.New("list_corporation_contract_bids",
			"List the bids on one of a corporation's contracts, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationBids),
		operation.New("list_corporation_contract_items",
			"List the items on one of a corporation's contracts, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationItems),
		operation.New("list_public_contracts",
			"List public contracts in a region (public data, no character required).",
			operation.Read, s.PublicContracts),
		operation.New("list_public_contract_bids",
			"List the bids on a public contract (public data, no character required).",
			operation.Read, s.PublicBids),
		operation.New("list_public_contract_items",
			"List the items on a public contract (public data, no character required).",
			operation.Read, s.PublicItems),
	}
}

// open returns the ESI client of the logged-in character a lookup acts as. An
// unknown character fails with character.ErrNotFound before any client is
// opened. what names the lookup in errors ("list character contracts"); a
// config load error is returned as character.Known words it, which already
// says what failed.
func (s *Service) open(ctx context.Context, characterID int32, what string) (characterESI, error) {
	found, err := character.Known(s.characters, characterID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%s for character %d: %w", what, characterID, character.ErrNotFound)
	}
	client, err := s.openCharacter(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return client, nil
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// Contract is one contract entry, shared by character/corporation/public listings. Status is
// empty ("") when populated from a public-region listing, which has no status field at all
// (public listings are implicitly outstanding).
type Contract struct {
	ContractID          int64      `json:"contractId"`
	AcceptorID          int64      `json:"acceptorId,omitempty"`
	AssigneeID          int64      `json:"assigneeId,omitempty"`
	IssuerID            int64      `json:"issuerId"`
	IssuerCorporationID int64      `json:"issuerCorporationId"`
	Availability        string     `json:"availability,omitempty"`
	Status              string     `json:"status,omitempty"`
	Type                string     `json:"type"`
	ForCorporation      bool       `json:"forCorporation"`
	DateIssued          time.Time  `json:"dateIssued"`
	DateExpired         time.Time  `json:"dateExpired"`
	DateAccepted        *time.Time `json:"dateAccepted,omitempty"`
	DateCompleted       *time.Time `json:"dateCompleted,omitempty"`
	DaysToComplete      *int64     `json:"daysToComplete,omitempty"`
	EndLocationID       *int64     `json:"endLocationId,omitempty"`
	StartLocationID     *int64     `json:"startLocationId,omitempty"`
	Buyout              *float64   `json:"buyout,omitempty"`
	Collateral          *float64   `json:"collateral,omitempty"`
	Price               *float64   `json:"price,omitempty"`
	Reward              *float64   `json:"reward,omitempty"`
	Volume              *float64   `json:"volume,omitempty"`
	Title               *string    `json:"title,omitempty"`
}

// Bid is one bid, shared by character/corporation/public listings. BidderID is populated for
// character-scoped and corporation-scoped bids (both use the same generated model with a required
// bidder_id field), but is genuinely absent for public bids (whose model has no such field).
type Bid struct {
	BidID    int64     `json:"bidId"`
	BidderID *int64    `json:"bidderId,omitempty"`
	Amount   float64   `json:"amount"`
	DateBid  time.Time `json:"dateBid"`
}

// Item is one item, shared by character/corporation/public listings. Field availability differs
// slightly by scope (see esi/contracts.go's model documentation).
type Item struct {
	RecordID           int64  `json:"recordId"`
	TypeID             int64  `json:"typeId"`
	TypeName           string `json:"typeName,omitempty"`
	Quantity           int64  `json:"quantity"`
	IsIncluded         bool   `json:"isIncluded"`
	IsSingleton        bool   `json:"isSingleton,omitempty"`
	RawQuantity        *int64 `json:"rawQuantity,omitempty"`
	ItemID             *int64 `json:"itemId,omitempty"`
	MaterialEfficiency *int64 `json:"materialEfficiency,omitempty"`
	Runs               *int64 `json:"runs,omitempty"`
	TimeEfficiency     *int64 `json:"timeEfficiency,omitempty"`
	IsBlueprintCopy    *bool  `json:"isBlueprintCopy,omitempty"`
}

// ownedBids maps the bids on a character's or corporation's contract, which
// ESI returns as the same model.
func ownedBids(raw []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner) []Bid {
	out := make([]Bid, len(raw))
	for i, b := range raw {
		out[i] = Bid{BidID: b.BidId, BidderID: &b.BidderId, Amount: b.Amount, DateBid: b.DateBid}
	}
	return out
}

// ownedItems maps the items on a character's or corporation's contract, which
// ESI returns as the same model.
func ownedItems(raw []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner) []Item {
	out := make([]Item, len(raw))
	for i, it := range raw {
		out[i] = Item{RecordID: it.RecordId, TypeID: it.TypeId, Quantity: it.Quantity, IsIncluded: it.IsIncluded, IsSingleton: it.IsSingleton, RawQuantity: it.RawQuantity}
	}
	return out
}

// nameItems fills in each item's TypeName, leaving it empty for a type the
// SDE lacks.
func (s *Service) nameItems(ctx context.Context, items []Item) {
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range items {
		items[i].TypeName = names[items[i].TypeID]
	}
}

// --- list_character_contracts ---

type CharacterContractsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CharacterContractsOutput struct {
	CharacterID int32      `json:"characterId"`
	Page        int32      `json:"page"`
	TotalPages  int32      `json:"totalPages"`
	Contracts   []Contract `json:"contracts"`
}

// CharacterContracts lists one page of a character's contracts.
func (s *Service) CharacterContracts(ctx context.Context, in CharacterContractsInput) (CharacterContractsOutput, error) {
	const what = "list character contracts"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CharacterContractsOutput{}, err
	}
	raw, totalPages, err := client.CharacterContracts(ctx, in.Page)
	if err != nil {
		return CharacterContractsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	contracts := make([]Contract, len(raw))
	for i, c := range raw {
		contracts[i] = Contract{
			ContractID: c.ContractId, AcceptorID: c.AcceptorId, AssigneeID: c.AssigneeId,
			IssuerID: c.IssuerId, IssuerCorporationID: c.IssuerCorporationId, Availability: c.Availability,
			Status: c.Status, Type: c.Type, ForCorporation: c.ForCorporation,
			DateIssued: c.DateIssued, DateExpired: c.DateExpired, DateAccepted: c.DateAccepted,
			DateCompleted: c.DateCompleted, DaysToComplete: c.DaysToComplete, EndLocationID: c.EndLocationId,
			StartLocationID: c.StartLocationId, Buyout: c.Buyout, Collateral: c.Collateral,
			Price: c.Price, Reward: c.Reward, Volume: c.Volume, Title: c.Title,
		}
	}
	return CharacterContractsOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Contracts: contracts}, nil
}

// --- list_character_contract_bids ---

type CharacterBidsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	ContractID  int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_character_contracts}}"`
}

type CharacterBidsOutput struct {
	CharacterID int32 `json:"characterId"`
	ContractID  int64 `json:"contractId"`
	Bids        []Bid `json:"bids"`
}

// CharacterBids lists the bids on one of a character's contracts.
func (s *Service) CharacterBids(ctx context.Context, in CharacterBidsInput) (CharacterBidsOutput, error) {
	const what = "list character contract bids"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CharacterBidsOutput{}, err
	}
	raw, err := client.CharacterContractBids(ctx, in.ContractID)
	if err != nil {
		return CharacterBidsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CharacterBidsOutput{CharacterID: in.CharacterID, ContractID: in.ContractID, Bids: ownedBids(raw)}, nil
}

// --- list_character_contract_items ---

type CharacterItemsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	ContractID  int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_character_contracts}}"`
}

type CharacterItemsOutput struct {
	CharacterID int32  `json:"characterId"`
	ContractID  int64  `json:"contractId"`
	Items       []Item `json:"items"`
}

// CharacterItems lists the items on one of a character's contracts, naming
// their types.
func (s *Service) CharacterItems(ctx context.Context, in CharacterItemsInput) (CharacterItemsOutput, error) {
	const what = "list character contract items"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CharacterItemsOutput{}, err
	}
	raw, err := client.CharacterContractItems(ctx, in.ContractID)
	if err != nil {
		return CharacterItemsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	items := ownedItems(raw)
	s.nameItems(ctx, items)
	return CharacterItemsOutput{CharacterID: in.CharacterID, ContractID: in.ContractID, Items: items}, nil
}

// --- list_corporation_contracts ---

type CorporationContractsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CorporationContractsOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Page          int32      `json:"page"`
	TotalPages    int32      `json:"totalPages"`
	Contracts     []Contract `json:"contracts"`
}

// CorporationContracts lists one page of a corporation's contracts.
func (s *Service) CorporationContracts(ctx context.Context, in CorporationContractsInput) (CorporationContractsOutput, error) {
	const what = "list corporation contracts"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CorporationContractsOutput{}, err
	}
	raw, totalPages, err := client.CorporationContracts(ctx, in.CorporationID, in.Page)
	if err != nil {
		return CorporationContractsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	contracts := make([]Contract, len(raw))
	for i, c := range raw {
		contracts[i] = Contract{
			ContractID: c.ContractId, AcceptorID: c.AcceptorId, AssigneeID: c.AssigneeId,
			IssuerID: c.IssuerId, IssuerCorporationID: c.IssuerCorporationId, Availability: c.Availability,
			Status: c.Status, Type: c.Type, ForCorporation: c.ForCorporation,
			DateIssued: c.DateIssued, DateExpired: c.DateExpired, DateAccepted: c.DateAccepted,
			DateCompleted: c.DateCompleted, DaysToComplete: c.DaysToComplete, EndLocationID: c.EndLocationId,
			StartLocationID: c.StartLocationId, Buyout: c.Buyout, Collateral: c.Collateral,
			Price: c.Price, Reward: c.Reward, Volume: c.Volume, Title: c.Title,
		}
	}
	return CorporationContractsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Contracts: contracts}, nil
}

// --- list_corporation_contract_bids ---

type CorporationBidsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	ContractID    int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_corporation_contracts}}"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CorporationBidsOutput struct {
	CharacterID   int32 `json:"characterId"`
	CorporationID int64 `json:"corporationId"`
	ContractID    int64 `json:"contractId"`
	Page          int32 `json:"page"`
	TotalPages    int32 `json:"totalPages"`
	Bids          []Bid `json:"bids"`
}

// CorporationBids lists one page of the bids on one of a corporation's
// contracts.
func (s *Service) CorporationBids(ctx context.Context, in CorporationBidsInput) (CorporationBidsOutput, error) {
	const what = "list corporation contract bids"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CorporationBidsOutput{}, err
	}
	raw, totalPages, err := client.CorporationContractBids(ctx, in.CorporationID, in.ContractID, in.Page)
	if err != nil {
		return CorporationBidsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationBidsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, ContractID: in.ContractID, Page: pageShown(in.Page), TotalPages: totalPages, Bids: ownedBids(raw)}, nil
}

// --- list_corporation_contract_items ---

type CorporationItemsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	ContractID    int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_corporation_contracts}}"`
}

type CorporationItemsOutput struct {
	CharacterID   int32  `json:"characterId"`
	CorporationID int64  `json:"corporationId"`
	ContractID    int64  `json:"contractId"`
	Items         []Item `json:"items"`
}

// CorporationItems lists the items on one of a corporation's contracts,
// naming their types.
func (s *Service) CorporationItems(ctx context.Context, in CorporationItemsInput) (CorporationItemsOutput, error) {
	const what = "list corporation contract items"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return CorporationItemsOutput{}, err
	}
	raw, err := client.CorporationContractItems(ctx, in.CorporationID, in.ContractID)
	if err != nil {
		return CorporationItemsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	items := ownedItems(raw)
	s.nameItems(ctx, items)
	return CorporationItemsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, ContractID: in.ContractID, Items: items}, nil
}

// --- list_public_contracts ---

type PublicContractsInput struct {
	RegionID int64 `json:"regionId" jsonschema:"the region ID to look up"`
	Page     int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type PublicContractsOutput struct {
	RegionID   int64      `json:"regionId"`
	Page       int32      `json:"page"`
	TotalPages int32      `json:"totalPages"`
	Contracts  []Contract `json:"contracts"`
}

// ListPublic reads one page of a region's public contracts and returns it with
// the number of pages. The error is the client's own, for the caller to wrap.
// It is generic so callers outside the package can pass their client without
// naming the unexported interface.
func ListPublic[C publicListESI](ctx context.Context, client C, regionID int64, page int32) ([]Contract, int32, error) {
	raw, totalPages, err := client.PublicContracts(ctx, regionID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Contract, len(raw))
	for i, c := range raw {
		var forCorp bool
		if c.ForCorporation != nil {
			forCorp = *c.ForCorporation
		}
		out[i] = Contract{
			ContractID: c.ContractId, IssuerID: c.IssuerId, IssuerCorporationID: c.IssuerCorporationId,
			Type: c.Type, ForCorporation: forCorp, DateIssued: c.DateIssued, DateExpired: c.DateExpired,
			DaysToComplete: c.DaysToComplete, EndLocationID: c.EndLocationId, StartLocationID: c.StartLocationId,
			Buyout: c.Buyout, Collateral: c.Collateral, Price: c.Price, Reward: c.Reward, Volume: c.Volume, Title: c.Title,
		}
	}
	return out, totalPages, nil
}

// PublicContracts lists one page of a region's public contracts.
func (s *Service) PublicContracts(ctx context.Context, in PublicContractsInput) (PublicContractsOutput, error) {
	contracts, totalPages, err := ListPublic(ctx, s.openPublic(), in.RegionID, in.Page)
	if err != nil {
		return PublicContractsOutput{}, fmt.Errorf("list public contracts: %w", err)
	}
	return PublicContractsOutput{RegionID: in.RegionID, Page: pageShown(in.Page), TotalPages: totalPages, Contracts: contracts}, nil
}

// --- list_public_contract_bids ---

type PublicBidsInput struct {
	ContractID int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_public_contracts}}"`
	Page       int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type PublicBidsOutput struct {
	ContractID int64 `json:"contractId"`
	Page       int32 `json:"page"`
	TotalPages int32 `json:"totalPages"`
	Bids       []Bid `json:"bids"`
}

// PublicBids lists one page of the bids on a public contract. ESI doesn't say
// who placed them.
func (s *Service) PublicBids(ctx context.Context, in PublicBidsInput) (PublicBidsOutput, error) {
	raw, totalPages, err := s.openPublic().PublicContractBids(ctx, in.ContractID, in.Page)
	if err != nil {
		return PublicBidsOutput{}, fmt.Errorf("list public contract bids: %w", err)
	}
	bids := make([]Bid, len(raw))
	for i, b := range raw {
		bids[i] = Bid{BidID: b.BidId, Amount: b.Amount, DateBid: b.DateBid}
	}
	return PublicBidsOutput{ContractID: in.ContractID, Page: pageShown(in.Page), TotalPages: totalPages, Bids: bids}, nil
}

// --- list_public_contract_items ---

type PublicItemsInput struct {
	ContractID int64 `json:"contractId" jsonschema:"the contract ID, from {{op list_public_contracts}}"`
	Page       int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type PublicItemsOutput struct {
	ContractID int64  `json:"contractId"`
	Page       int32  `json:"page"`
	TotalPages int32  `json:"totalPages"`
	Items      []Item `json:"items"`
}

// PublicItems reads one page of a public contract's items, leaving TypeName
// empty, and returns it with the number of pages. The error is the client's
// own, for the caller to wrap. Like ListPublic, it is generic over an
// unexported interface.
func PublicItems[C publicItemsESI](ctx context.Context, client C, contractID int64, page int32) ([]Item, int32, error) {
	raw, totalPages, err := client.PublicContractItems(ctx, contractID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Item, len(raw))
	for i, it := range raw {
		out[i] = Item{
			RecordID: it.RecordId, TypeID: it.TypeId, Quantity: it.Quantity, IsIncluded: it.IsIncluded,
			ItemID: it.ItemId, MaterialEfficiency: it.MaterialEfficiency, Runs: it.Runs,
			TimeEfficiency: it.TimeEfficiency, IsBlueprintCopy: it.IsBlueprintCopy,
		}
	}
	return out, totalPages, nil
}

// PublicItems lists one page of the items on a public contract, naming their
// types.
func (s *Service) PublicItems(ctx context.Context, in PublicItemsInput) (PublicItemsOutput, error) {
	items, totalPages, err := PublicItems(ctx, s.openPublic(), in.ContractID, in.Page)
	if err != nil {
		return PublicItemsOutput{}, fmt.Errorf("list public contract items: %w", err)
	}
	s.nameItems(ctx, items)
	return PublicItemsOutput{ContractID: in.ContractID, Page: pageShown(in.Page), TotalPages: totalPages, Items: items}, nil
}
