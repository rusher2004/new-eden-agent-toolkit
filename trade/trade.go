// Package trade answers questions about the markets: a character's or a
// corporation's own orders, the live order books of a region or a player
// structure, ESI's price list, daily price history and the market group tree. It
// also keeps the trade hubs the user buys and sells at, and prices shopping
// lists at them (hubs.go), for its own operations and for the planners.
// Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package trade

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	CharacterMarketOrders(ctx context.Context) ([]esiapi.CharactersCharacterIdOrdersGetInner, error)
	CharacterMarketOrderHistory(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdOrdersHistoryGetInner, int32, error)
	CorporationMarketOrders(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersGetInner, int32, error)
	CorporationMarketOrderHistory(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersHistoryGetInner, int32, error)
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
	// UniverseStructureDetail is what structure.Get calls.
	UniverseStructureDetail(ctx context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	MarketGroups(ctx context.Context) ([]int64, error)
	MarketGroup(ctx context.Context, marketGroupID int64) (*esiapi.MarketsGroupsMarketGroupIdGet, error)
	MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
	MarketHistory(ctx context.Context, regionID, typeID int64) ([]esiapi.MarketsRegionIdHistoryGetInner, error)
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
	MarketTypes(ctx context.Context, regionID int64, page int32) ([]int64, int32, error)
	// PublicContracts is what contract.ListPublic calls.
	PublicContracts(ctx context.Context, regionID int64, page int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error)
	// PublicContractItems is what contract.PublicItems calls.
	PublicContractItems(ctx context.Context, contractID int64, page int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error)
}

// store is the config calls Service makes: the logged-in check and the saved
// trade hubs. *config.Store satisfies it.
type store interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// staticSDE is the SDE calls the hub operations make. *sde.Store satisfies it.
type staticSDE interface {
	itemSDE
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
}

// routing is the system lookups and stargate graph of one call. The route
// planners' own satisfies it, so hubs are measured on the same map routes are
// planned on.
type routing interface {
	systemLookup
	SystemIDs(ctx context.Context, names []string) ([]int64, error)
	RouteGraph(ctx context.Context) (*nav.RouteGraph, error)
}

// typeNames resolves type IDs to names for the additive TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system and region IDs to names for the additive
// SystemName and RegionName fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	RegionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the market operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	store         store
	types         typeNames
	places        placeNames
	static        staticSDE
	openRouting   func() routing
	userAgent     string
	now           func() time.Time
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, store holds the logged-in characters and the saved
// hubs, types and places resolve names, static is the SDE and openRouting
// builds one call's system lookups and stargate graph. now is the clock that
// dates a hub's validation. It is generic so callers outside the package can
// pass concrete values without naming the unexported interfaces.
func New[C characterESI, P publicESI, L store, T typeNames, N placeNames, S staticSDE, R routing](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T, places N, static S, openRouting func() R, userAgent string, now func() time.Time,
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
		openPublic:  func() publicESI { return openPublic() },
		store:       store,
		types:       types,
		places:      places,
		static:      static,
		openRouting: func() routing { return openRouting() },
		userAgent:   userAgent,
		now:         now,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_market_orders",
			"List a logged-in EVE Online character's open market orders.",
			operation.Read, s.CharacterOrders),
		operation.New("list_character_market_order_history",
			"List a logged-in EVE Online character's cancelled/expired market orders from the last 90 days.",
			operation.Read, s.CharacterHistory),
		operation.New("list_corporation_market_orders",
			"List a corporation's open market orders, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationOrders),
		operation.New("list_corporation_market_order_history",
			"List a corporation's cancelled/expired market orders from the last 90 days, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationHistory),
		operation.New("list_market_groups",
			"List every market group ID in the game (public data, no character required).",
			operation.Read, s.Groups),
		operation.New("get_market_group",
			"Get detail for one market group, including its item types (public data, no character required).",
			operation.Read, s.Group),
		operation.New("list_market_prices",
			"List ESI's adjusted/average price for every priced item type in the game (public data, no character required).",
			operation.Read, s.Prices),
		operation.New("get_market_history",
			"Get daily historical market statistics for one item type in one region (public data, no character required).",
			operation.Read, s.History),
		operation.New("list_market_orders",
			"List live market orders in a region, optionally filtered to one item type (public data, no character required).",
			operation.Read, s.RegionOrders),
		operation.New("list_market_types",
			"List the item type IDs with at least one active market order in a region (public data, no character required).",
			operation.Read, s.Types),
		operation.New("list_structure_market_orders",
			"List live market orders in a player structure, using a logged-in character's docking access to authorize.",
			operation.Read, s.StructureBook),
		operation.New("list_hub_profiles",
			"List the trade hubs to buy and sell at (~/.neat/hubs.yaml): the five NPC hubs, the player markets near Jita and the Amamake Keepstar to start with, plus any the user saved. Each has its kind (NPC station or player structure), tier, system and region, what it's good for, its latest validation, and whether that validation is stale. The first hub is the default for pricing.",
			operation.Read, s.ListHubs),
		operation.New("save_hub_profile",
			"Save a trade hub, or update one: its name, system and region are read from the game (a player structure needs a character with docking access, which neat then uses to read its market). Records the user's tier, traits and notes. Returns every value it changed. Writes to ~/.neat/hubs.yaml only.",
			operation.Write, s.SaveHub),
		operation.New("delete_hub_profile",
			"Delete a trade hub from ~/.neat/hubs.yaml. A built-in hub the user deletes stays deleted.",
			operation.Write, s.DeleteHub),
		operation.New("validate_trade_hub",
			"Measure how good a trade hub is on live ESI data and record the dated result on it: how many of a basket of 24 everyday goods it has for sale (or a basket you give), with its sell and buy order counts, and optionally its public contracts by value with the capital ship groups on offer (the check for a capital market). Works for a saved hub or a new station or structure ID, which it then saves. Run it before relying on a hub whose validation is stale. Writes to ~/.neat/hubs.yaml only.",
			operation.Write, s.ValidateHub),
		operation.New("compare_trade_hubs",
			"Rank trade hubs for a shopping list: how many items each supplies in full, the total walking each hub's live order book, and, with from, the gate jumps from a system such as the staging system. Use it to find the nearest hub that actually stocks what a plan needs.",
			operation.Read, s.CompareHubs),
		operation.New("quote_market_purchase",
			"Price a shopping list against a trade hub's live sell order book, walking depth for the full quantity; returns average and total per item, shortfalls, volume, and an in-game Multibuy list.",
			operation.Read, s.QuotePurchase),
	}
}

// pageShown is the page a result reports: ESI's first page when none was asked.
func pageShown(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}

// --- the exported plain functions the planners call ---

// MarketOrderBookEntry is one order of a region's or a structure's order book.
// Structure orders carry no SystemID, since a structure pins its own system.
type MarketOrderBookEntry struct {
	Duration     int64     `json:"duration"`
	IsBuyOrder   bool      `json:"isBuyOrder"`
	Issued       time.Time `json:"issued"`
	LocationID   int64     `json:"locationId"`
	MinVolume    int64     `json:"minVolume"`
	OrderID      int64     `json:"orderId"`
	Price        float64   `json:"price"`
	Range        string    `json:"range"`
	SystemID     int64     `json:"systemId,omitempty"`
	SystemName   string    `json:"systemName,omitempty"`
	TypeID       int64     `json:"typeId"`
	TypeName     string    `json:"typeName,omitempty"`
	VolumeRemain int64     `json:"volumeRemain"`
	VolumeTotal  int64     `json:"volumeTotal"`
}

// MarketPrice is ESI's adjusted and average price of one item type.
type MarketPrice struct {
	TypeID        int64    `json:"typeId"`
	TypeName      string   `json:"typeName,omitempty"`
	AdjustedPrice *float64 `json:"adjustedPrice,omitempty"`
	AveragePrice  *float64 `json:"averagePrice,omitempty"`
}

// ordersESI is the public ESI call Orders makes.
type ordersESI interface {
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

// structureOrdersESI is the ESI call StructureOrders makes.
type structureOrdersESI interface {
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
}

// pricesESI is the public ESI call Prices makes.
type pricesESI interface {
	MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
}

// Orders reads one page of a region's order book (orderType is buy, sell or
// all; typeID 0 means every type) and returns it with the number of pages. The
// error is the client's own, for the caller to wrap. It is generic so callers
// outside the package can pass their client without naming the interface.
func Orders[C ordersESI](ctx context.Context, client C, regionID int64, orderType string, typeID int64, page int32) ([]MarketOrderBookEntry, int32, error) {
	raw, totalPages, err := client.MarketOrders(ctx, regionID, orderType, typeID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]MarketOrderBookEntry, len(raw))
	for i, o := range raw {
		out[i] = MarketOrderBookEntry{
			Duration: o.Duration, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued, LocationID: o.LocationId,
			MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price, Range: o.Range,
			SystemID: o.SystemId, TypeID: o.TypeId, VolumeRemain: o.VolumeRemain, VolumeTotal: o.VolumeTotal,
		}
	}
	return out, totalPages, nil
}

// StructureOrders reads one page of a player structure's order book and
// returns it with the number of pages. The error is the client's own.
func StructureOrders[C structureOrdersESI](ctx context.Context, client C, structureID int64, page int32) ([]MarketOrderBookEntry, int32, error) {
	raw, totalPages, err := client.StructureMarketOrders(ctx, structureID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]MarketOrderBookEntry, len(raw))
	for i, o := range raw {
		out[i] = MarketOrderBookEntry{
			Duration: o.Duration, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued, LocationID: o.LocationId,
			MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price, Range: o.Range,
			TypeID: o.TypeId, VolumeRemain: o.VolumeRemain, VolumeTotal: o.VolumeTotal,
		}
	}
	return out, totalPages, nil
}

// Prices reads ESI's price list. The error is the client's own.
func Prices[C pricesESI](ctx context.Context, client C) ([]MarketPrice, error) {
	raw, err := client.MarketPrices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MarketPrice, len(raw))
	for i, p := range raw {
		out[i] = MarketPrice{TypeID: p.TypeId, AdjustedPrice: p.AdjustedPrice, AveragePrice: p.AveragePrice}
	}
	return out, nil
}

// --- the four owner order lists ---

// MarketOrder is one of a character's or corporation's own orders, open or from
// the last 90 days. IsCorporation is set for the character lists, State for the
// two history lists, IssuedBy and WalletDivision for the corporation lists;
// the rest stay unset.
type MarketOrder struct {
	Duration       int64     `json:"duration"`
	Escrow         *float64  `json:"escrow,omitempty"`
	IsBuyOrder     *bool     `json:"isBuyOrder,omitempty"`
	Issued         time.Time `json:"issued"`
	LocationID     int64     `json:"locationId"`
	MinVolume      *int64    `json:"minVolume,omitempty"`
	OrderID        int64     `json:"orderId"`
	Price          float64   `json:"price"`
	Range          string    `json:"range"`
	RegionID       int64     `json:"regionId"`
	RegionName     string    `json:"regionName,omitempty"`
	TypeID         int64     `json:"typeId"`
	TypeName       string    `json:"typeName,omitempty"`
	VolumeRemain   int64     `json:"volumeRemain"`
	VolumeTotal    int64     `json:"volumeTotal"`
	IsCorporation  *bool     `json:"isCorporation,omitempty"`
	State          string    `json:"state,omitempty"`
	IssuedBy       *int64    `json:"issuedBy,omitempty"`
	WalletDivision *int64    `json:"walletDivision,omitempty"`
}

// nameOrders adds each order's type and region names. A name the lookup can't
// give stays empty rather than failing the call.
func (s *Service) nameOrders(ctx context.Context, orders []MarketOrder) {
	typeIDs := make([]int64, len(orders))
	regionIDs := make([]int64, len(orders))
	for i, o := range orders {
		typeIDs[i] = o.TypeID
		regionIDs[i] = o.RegionID
	}
	types := s.types.TypeNames(ctx, typeIDs)
	for i := range orders {
		orders[i].TypeName = types[orders[i].TypeID]
	}
	regions := s.places.RegionNames(ctx, regionIDs)
	for i := range orders {
		orders[i].RegionName = regions[orders[i].RegionID]
	}
}

type CharacterOrdersInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type CharacterOrdersOutput struct {
	CharacterID int32         `json:"characterId"`
	Orders      []MarketOrder `json:"orders"`
}

// CharacterOrders lists a logged-in character's open market orders.
func (s *Service) CharacterOrders(ctx context.Context, in CharacterOrdersInput) (CharacterOrdersOutput, error) {
	const what = "list character market orders"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterOrdersOutput{}, err
	}
	raw, err := client.CharacterMarketOrders(ctx)
	if err != nil {
		return CharacterOrdersOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MarketOrder, len(raw))
	for i, o := range raw {
		isCorp := o.IsCorporation
		out[i] = MarketOrder{
			Duration: o.Duration, Escrow: o.Escrow, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued,
			LocationID: o.LocationId, MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price,
			Range: o.Range, RegionID: o.RegionId, TypeID: o.TypeId, VolumeRemain: o.VolumeRemain,
			VolumeTotal: o.VolumeTotal, IsCorporation: &isCorp,
		}
	}
	s.nameOrders(ctx, out)
	return CharacterOrdersOutput{CharacterID: in.CharacterID, Orders: out}, nil
}

type CharacterHistoryInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type CharacterHistoryOutput struct {
	CharacterID int32         `json:"characterId"`
	Page        int32         `json:"page"`
	TotalPages  int32         `json:"totalPages"`
	Orders      []MarketOrder `json:"orders"`
}

// CharacterHistory lists a logged-in character's cancelled and expired orders
// from the last 90 days.
func (s *Service) CharacterHistory(ctx context.Context, in CharacterHistoryInput) (CharacterHistoryOutput, error) {
	const what = "list character market order history"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterHistoryOutput{}, err
	}
	raw, totalPages, err := client.CharacterMarketOrderHistory(ctx, in.Page)
	if err != nil {
		return CharacterHistoryOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MarketOrder, len(raw))
	for i, o := range raw {
		isCorp := o.IsCorporation
		out[i] = MarketOrder{
			Duration: o.Duration, Escrow: o.Escrow, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued,
			LocationID: o.LocationId, MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price,
			Range: o.Range, RegionID: o.RegionId, TypeID: o.TypeId, VolumeRemain: o.VolumeRemain,
			VolumeTotal: o.VolumeTotal, IsCorporation: &isCorp, State: o.State,
		}
	}
	s.nameOrders(ctx, out)
	return CharacterHistoryOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Orders: out}, nil
}

type CorporationOrdersInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type CorporationOrdersOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Page          int32         `json:"page"`
	TotalPages    int32         `json:"totalPages"`
	Orders        []MarketOrder `json:"orders"`
}

// CorporationOrders lists a corporation's open market orders through a
// logged-in character's roles.
func (s *Service) CorporationOrders(ctx context.Context, in CorporationOrdersInput) (CorporationOrdersOutput, error) {
	const what = "list corporation market orders"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationOrdersOutput{}, err
	}
	raw, totalPages, err := client.CorporationMarketOrders(ctx, in.CorporationID, in.Page)
	if err != nil {
		return CorporationOrdersOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MarketOrder, len(raw))
	for i, o := range raw {
		issuedBy := o.IssuedBy
		walletDivision := o.WalletDivision
		out[i] = MarketOrder{
			Duration: o.Duration, Escrow: o.Escrow, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued,
			LocationID: o.LocationId, MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price,
			Range: o.Range, RegionID: o.RegionId, TypeID: o.TypeId, VolumeRemain: o.VolumeRemain,
			VolumeTotal: o.VolumeTotal, IssuedBy: &issuedBy, WalletDivision: &walletDivision,
		}
	}
	s.nameOrders(ctx, out)
	return CorporationOrdersOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Orders: out}, nil
}

type CorporationHistoryInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type CorporationHistoryOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Page          int32         `json:"page"`
	TotalPages    int32         `json:"totalPages"`
	Orders        []MarketOrder `json:"orders"`
}

// CorporationHistory lists a corporation's cancelled and expired orders from
// the last 90 days through a logged-in character's roles.
func (s *Service) CorporationHistory(ctx context.Context, in CorporationHistoryInput) (CorporationHistoryOutput, error) {
	const what = "list corporation market order history"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationHistoryOutput{}, err
	}
	raw, totalPages, err := client.CorporationMarketOrderHistory(ctx, in.CorporationID, in.Page)
	if err != nil {
		return CorporationHistoryOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MarketOrder, len(raw))
	for i, o := range raw {
		walletDivision := o.WalletDivision
		out[i] = MarketOrder{
			Duration: o.Duration, Escrow: o.Escrow, IsBuyOrder: o.IsBuyOrder, Issued: o.Issued,
			LocationID: o.LocationId, MinVolume: o.MinVolume, OrderID: o.OrderId, Price: o.Price,
			Range: o.Range, RegionID: o.RegionId, TypeID: o.TypeId, VolumeRemain: o.VolumeRemain,
			VolumeTotal: o.VolumeTotal, State: o.State, IssuedBy: o.IssuedBy, WalletDivision: &walletDivision,
		}
	}
	s.nameOrders(ctx, out)
	return CorporationHistoryOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Orders: out}, nil
}

// --- market groups ---

type GroupsInput struct{}
type GroupsOutput struct {
	MarketGroupIDs []int64 `json:"marketGroupIds"`
}

// Groups lists every market group ID.
func (s *Service) Groups(ctx context.Context, _ GroupsInput) (GroupsOutput, error) {
	ids, err := s.openPublic().MarketGroups(ctx)
	if err != nil {
		return GroupsOutput{}, fmt.Errorf("list market groups: %w", err)
	}
	return GroupsOutput{MarketGroupIDs: ids}, nil
}

type GroupInput struct {
	MarketGroupID int64 `json:"marketGroupId" jsonschema:"the market group ID to look up"`
}
type GroupOutput struct {
	MarketGroupID int64   `json:"marketGroupId"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	ParentGroupID *int64  `json:"parentGroupId,omitempty"`
	Types         []int64 `json:"types"`
}

// Group reads one market group with its item types.
func (s *Service) Group(ctx context.Context, in GroupInput) (GroupOutput, error) {
	group, err := s.openPublic().MarketGroup(ctx, in.MarketGroupID)
	if err != nil {
		return GroupOutput{}, fmt.Errorf("get market group: %w", err)
	}
	return GroupOutput{
		MarketGroupID: group.MarketGroupId, Name: group.Name, Description: group.Description,
		ParentGroupID: group.ParentGroupId, Types: group.Types,
	}, nil
}

// --- prices and history ---

type PricesInput struct{}
type PricesOutput struct {
	Prices []MarketPrice `json:"prices"`
}

// Prices lists ESI's adjusted and average price of every priced type.
func (s *Service) Prices(ctx context.Context, _ PricesInput) (PricesOutput, error) {
	prices, err := Prices(ctx, s.openPublic())
	if err != nil {
		return PricesOutput{}, fmt.Errorf("list market prices: %w", err)
	}
	ids := make([]int64, len(prices))
	for i, p := range prices {
		ids[i] = p.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range prices {
		prices[i].TypeName = names[prices[i].TypeID]
	}
	return PricesOutput{Prices: prices}, nil
}

type HistoryEntry struct {
	Average    float64 `json:"average"`
	Date       string  `json:"date"`
	Highest    float64 `json:"highest"`
	Lowest     float64 `json:"lowest"`
	OrderCount int64   `json:"orderCount"`
	Volume     int64   `json:"volume"`
}

type HistoryInput struct {
	RegionID int64 `json:"regionId" jsonschema:"the region ID to look up"`
	TypeID   int64 `json:"typeId" jsonschema:"the item type ID to get historical daily stats for"`
}
type HistoryOutput struct {
	RegionID int64          `json:"regionId"`
	TypeID   int64          `json:"typeId"`
	History  []HistoryEntry `json:"history"`
}

// History reads one type's daily market statistics in a region.
func (s *Service) History(ctx context.Context, in HistoryInput) (HistoryOutput, error) {
	raw, err := s.openPublic().MarketHistory(ctx, in.RegionID, in.TypeID)
	if err != nil {
		return HistoryOutput{}, fmt.Errorf("get market history: %w", err)
	}
	out := make([]HistoryEntry, len(raw))
	for i, h := range raw {
		out[i] = HistoryEntry{Average: h.Average, Date: h.Date, Highest: h.Highest, Lowest: h.Lowest, OrderCount: h.OrderCount, Volume: h.Volume}
	}
	return HistoryOutput{RegionID: in.RegionID, TypeID: in.TypeID, History: out}, nil
}

// --- order books ---

// nameBook adds each order's type and system names. A name the lookup can't
// give stays empty rather than failing the call.
func (s *Service) nameBook(ctx context.Context, orders []MarketOrderBookEntry) {
	typeIDs := make([]int64, len(orders))
	systemIDs := make([]int64, len(orders))
	for i, o := range orders {
		typeIDs[i] = o.TypeID
		systemIDs[i] = o.SystemID
	}
	types := s.types.TypeNames(ctx, typeIDs)
	for i := range orders {
		orders[i].TypeName = types[orders[i].TypeID]
	}
	systems := s.places.SystemNames(ctx, systemIDs)
	for i := range orders {
		orders[i].SystemName = systems[orders[i].SystemID]
	}
}

type RegionOrdersInput struct {
	RegionID  int64  `json:"regionId" jsonschema:"the region ID to look up"`
	OrderType string `json:"orderType" jsonschema:"which order types to return: buy, sell, or all"`
	TypeID    int64  `json:"typeId,omitempty" jsonschema:"optionally filter to just this item type ID"`
	Page      int32  `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type RegionOrdersOutput struct {
	RegionID   int64                  `json:"regionId"`
	OrderType  string                 `json:"orderType"`
	Page       int32                  `json:"page"`
	TotalPages int32                  `json:"totalPages"`
	Orders     []MarketOrderBookEntry `json:"orders"`
}

// RegionOrders lists one page of a region's live order book. The order type is
// ESI's to validate.
func (s *Service) RegionOrders(ctx context.Context, in RegionOrdersInput) (RegionOrdersOutput, error) {
	orders, totalPages, err := Orders(ctx, s.openPublic(), in.RegionID, in.OrderType, in.TypeID, in.Page)
	if err != nil {
		return RegionOrdersOutput{}, fmt.Errorf("list market orders: %w", err)
	}
	s.nameBook(ctx, orders)
	return RegionOrdersOutput{RegionID: in.RegionID, OrderType: in.OrderType, Page: pageShown(in.Page), TotalPages: totalPages, Orders: orders}, nil
}

type TypesInput struct {
	RegionID int64 `json:"regionId" jsonschema:"the region ID to look up"`
	Page     int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type TypesOutput struct {
	RegionID   int64    `json:"regionId"`
	Page       int32    `json:"page"`
	TotalPages int32    `json:"totalPages"`
	TypeIDs    []int64  `json:"typeIds"`
	TypeNames  []string `json:"typeNames,omitempty"`
}

// Types lists the item types with an active order in a region, naming each in
// typeNames, parallel to typeIds and empty where the lookup had no name.
func (s *Service) Types(ctx context.Context, in TypesInput) (TypesOutput, error) {
	ids, totalPages, err := s.openPublic().MarketTypes(ctx, in.RegionID, in.Page)
	if err != nil {
		return TypesOutput{}, fmt.Errorf("list market types: %w", err)
	}
	byID := s.types.TypeNames(ctx, ids)
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = byID[id]
	}
	return TypesOutput{RegionID: in.RegionID, Page: pageShown(in.Page), TotalPages: totalPages, TypeIDs: ids, TypeNames: names}, nil
}

type StructureBookInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check -- must have docking access to the structure"`
	StructureID int64 `json:"structureId" jsonschema:"the structure ID to look up"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type StructureBookOutput struct {
	CharacterID int32                  `json:"characterId"`
	StructureID int64                  `json:"structureId"`
	Page        int32                  `json:"page"`
	TotalPages  int32                  `json:"totalPages"`
	Orders      []MarketOrderBookEntry `json:"orders"`
}

// StructureBook lists one page of a player structure's live order book, using
// a logged-in character's docking access. ESI's own refusal is the only
// authorization check.
func (s *Service) StructureBook(ctx context.Context, in StructureBookInput) (StructureBookOutput, error) {
	const what = "list structure market orders"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return StructureBookOutput{}, err
	}
	orders, totalPages, err := StructureOrders(ctx, client, in.StructureID, in.Page)
	if err != nil {
		return StructureBookOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	s.nameBook(ctx, orders)
	return StructureBookOutput{CharacterID: in.CharacterID, StructureID: in.StructureID, Page: pageShown(in.Page), TotalPages: totalPages, Orders: orders}, nil
}
