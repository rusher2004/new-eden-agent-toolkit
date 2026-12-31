package trade

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contract"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/structure"
)

// staleValidationDays is how old a hub's validation can be before tools say
// to measure it again.
const staleValidationDays = 30

// priciestContractsToOpen caps how many of a hub's priciest contracts
// validate_trade_hub opens to see which ships are on offer (one ESI request
// each).
const priciestContractsToOpen = 15

// shipCategoryID is the SDE category of ships.
const shipCategoryID = 6

// --- pricing: what the hub operations and the planners share ---

// itemSDE is the SDE calls Pricer makes. *sde.Store satisfies it.
type itemSDE interface {
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
}

// loader is the config call Pricer makes, to look up a saved hub.
// *config.Store satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Pricer prices items at trade hubs. It is made for one call: it keeps the
// type data it has read, and which character reads structure markets. It is
// not safe for concurrent use.
type Pricer struct {
	userAgent     string
	openCharacter func(ctx context.Context, characterID int32) (structureOrdersESI, error)
	openPublic    func() ordersESI
	hubs          loader
	sde           itemSDE

	basics map[int64]sde.TypeBasic
	// marketCharacter reads a structure hub's market when set; otherwise
	// the hub's saved read_via character does.
	marketCharacter int32
	// fallbackMarketCharacter reads a structure hub's market only when
	// neither marketCharacter nor the hub's read_via is set: a character
	// the call names for another job (builder, refiner), who may lack
	// docking access where read_via has it.
	fallbackMarketCharacter int32
}

// NewPricer returns a Pricer. openCharacter builds a character's ESI client
// (for structure markets), openPublic a public one, and hubs holds the saved
// hub profiles. It is generic so callers outside the package can pass concrete
// values without naming the unexported interfaces.
func NewPricer[C structureOrdersESI, P ordersESI, L loader, S itemSDE](
	userAgent string, openCharacter func(ctx context.Context, characterID int32) (C, error), openPublic func() P, hubs L, static S,
) *Pricer {
	return &Pricer{
		userAgent: userAgent,
		openCharacter: func(ctx context.Context, characterID int32) (structureOrdersESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside the interface would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() ordersESI { return openPublic() },
		hubs:       hubs,
		sde:        static,
		basics:     map[int64]sde.TypeBasic{},
	}
}

// SetMarketCharacter names the character that reads structure markets, over
// the one a hub remembers. Zero names none.
func (p *Pricer) SetMarketCharacter(characterID int32) { p.marketCharacter = characterID }

// SetFallbackMarketCharacter names a character to read a structure market when
// SetMarketCharacter named none and the hub remembers none.
func (p *Pricer) SetFallbackMarketCharacter(characterID int32) {
	p.fallbackMarketCharacter = characterID
}

// typeBasics loads basic type data for ids into the cache and returns the
// cache, which can hold more types than ids.
func (p *Pricer) typeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	var missing []int64
	seen := make(map[int64]bool)
	for _, id := range ids {
		if _, ok := p.basics[id]; !ok && !seen[id] {
			seen[id] = true
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		got, err := p.sde.TypeBasics(ctx, p.userAgent, missing)
		if err != nil {
			return nil, err
		}
		maps.Copy(p.basics, got)
	}
	return p.basics, nil
}

// ItemInput names an item by name or type ID, with a quantity.
type ItemInput struct {
	Name     string `json:"name,omitempty" jsonschema:"item name, e.g. Tritanium"`
	TypeID   int64  `json:"typeId,omitempty" jsonschema:"item type ID; used when name is empty"`
	Quantity int64  `json:"quantity"`
}

// Item is a quantity of one item type.
type Item struct {
	TypeID   int64
	Quantity int64
}

// ResolveItems looks up the type IDs of items given by name.
func (p *Pricer) ResolveItems(ctx context.Context, items []ItemInput) ([]Item, error) {
	var names []string
	for _, it := range items {
		if it.TypeID == 0 {
			names = append(names, it.Name)
		}
	}
	ids, err := p.sde.TypesByName(ctx, p.userAgent, names)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(items))
	for _, it := range items {
		id := it.TypeID
		if id == 0 {
			if id = ids[it.Name]; id == 0 {
				return nil, operation.BadInput(fmt.Errorf("unknown item %q", it.Name))
			}
		}
		out = append(out, Item{TypeID: id, Quantity: it.Quantity})
	}
	return out, nil
}

// Hub looks up a saved hub by name or ID; an empty name is the first one.
func (p *Pricer) Hub(name string) (config.HubProfile, error) {
	cfg, err := p.hubs.Load()
	if err != nil {
		return config.HubProfile{}, err
	}
	h, ok := cfg.HubProfile(name)
	if !ok {
		return config.HubProfile{}, operation.BadInput(fmt.Errorf("no hub profile named %q", name))
	}
	return h, nil
}

// hubCharacter picks the character that reads a structure hub's market: the
// one the caller named for the market, else the one that last read it, else
// a character the call named for another job. It never guesses,
// since each refused lookup counts against ESI's error limit.
func (p *Pricer) hubCharacter(hub config.HubProfile) (int32, error) {
	if p.marketCharacter != 0 {
		return p.marketCharacter, nil
	}
	if hub.ReadVia != nil && hub.ReadVia.ID != 0 {
		return int32(hub.ReadVia.ID), nil
	}
	if p.fallbackMarketCharacter != 0 {
		return p.fallbackMarketCharacter, nil
	}
	return 0, operation.BadInput(operation.NewWorded(func(n operation.Names) string {
		return fmt.Sprintf("%s is a player structure, so its market can only be read through a character with docking access: pass %s, or run %s with one so neat remembers it",
			hub.Name, operation.InputAnyForm(n, "validate_trade_hub", "characterId"), n.Op("validate_trade_hub"))
	}))
}

// structureOrders reads every order in a structure's market.
func (p *Pricer) structureOrders(ctx context.Context, characterID int32, structureID int64) ([]MarketOrderBookEntry, error) {
	client, err := p.openCharacter(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("read structure %d's market through character %d (it needs docking access and the market scope group): %w", structureID, characterID, err)
	}
	orders, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]MarketOrderBookEntry, int32, error) {
		return StructureOrders(ctx, client, structureID, page)
	})
	if err != nil {
		return nil, fmt.Errorf("read structure %d's market through character %d (it needs docking access and the market scope group): %w", structureID, characterID, err)
	}
	return orders, nil
}

// HubBooks reads the sell orders for typeIDs at a hub: from its region's
// public order book for an NPC station, or from the structure's own market
// for a player structure.
func (p *Pricer) HubBooks(ctx context.Context, hub config.HubProfile, typeIDs []int64) (map[int64][]market.Order, error) {
	if !hub.IsStructure() {
		return p.sellBooks(ctx, hub.RegionID(), typeIDs)
	}
	char, err := p.hubCharacter(hub)
	if err != nil {
		return nil, err
	}
	orders, err := p.structureOrders(ctx, char, hub.StationID)
	if err != nil {
		return nil, err
	}
	want := map[int64]bool{}
	for _, id := range typeIDs {
		want[id] = true
	}
	out := make(map[int64][]market.Order, len(typeIDs))
	for _, o := range orders {
		if !o.IsBuyOrder && want[o.TypeID] {
			out[o.TypeID] = append(out[o.TypeID], market.Order{Price: o.Price, Volume: o.VolumeRemain, LocationID: o.LocationID})
		}
	}
	return out, nil
}

// fetchSellOrders returns every sell order for a type in a region.
func fetchSellOrders(ctx context.Context, client ordersESI, regionID, typeID int64) ([]market.Order, error) {
	raw, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]MarketOrderBookEntry, int32, error) {
		return Orders(ctx, client, regionID, "sell", typeID, page)
	})
	if err != nil {
		return nil, fmt.Errorf("sell orders for type %d: %w", typeID, err)
	}
	out := make([]market.Order, 0, len(raw))
	for _, o := range raw {
		out = append(out, market.Order{Price: o.Price, Volume: o.VolumeRemain, LocationID: o.LocationID})
	}
	return out, nil
}

// sellBooks fetches sell order books for many types with bounded concurrency.
func (p *Pricer) sellBooks(ctx context.Context, regionID int64, typeIDs []int64) (map[int64][]market.Order, error) {
	ids := slices.Clone(typeIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	out := make(map[int64][]market.Order, len(ids))
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	public := p.openPublic() // one client for every request this call makes
	for _, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func(id int64) {
			defer wg.Done()
			defer func() { <-sem }()
			orders, err := fetchSellOrders(ctx, public, regionID, id)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			out[id] = orders
		}(id)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// QuoteLine is one item priced against the hub's order book.
type QuoteLine struct {
	TypeID    int64   `json:"typeId"`
	Name      string  `json:"name"`
	Quantity  int64   `json:"quantity"`
	Average   float64 `json:"averagePrice"`
	Lowest    float64 `json:"lowestPrice"`
	Total     float64 `json:"total"`
	Shortfall int64   `json:"shortfall,omitempty"`
	Depth     int64   `json:"depthAtHub"`
	M3        float64 `json:"m3"`
}

// Quote prices items at a hub, walking each one's order book for the full
// quantity. books are the hub's books when the caller has already read them;
// nil reads them.
func (p *Pricer) Quote(ctx context.Context, hub config.HubProfile, items []Item, books map[int64][]market.Order) ([]QuoteLine, error) {
	var ids []int64
	for _, it := range items {
		ids = append(ids, it.TypeID)
	}
	if books == nil {
		var err error
		if books, err = p.HubBooks(ctx, hub, ids); err != nil {
			return nil, err
		}
	}
	basics, err := p.typeBasics(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]QuoteLine, 0, len(items))
	for _, it := range items {
		q := market.WalkBook(it.TypeID, books[it.TypeID], it.Quantity, hub.StationID)
		b := basics[it.TypeID]
		out = append(out, QuoteLine{TypeID: it.TypeID, Name: b.Name, Quantity: it.Quantity, Average: q.Average, Lowest: q.Lowest, Total: q.Total,
			Shortfall: q.Shortfall, Depth: q.Depth, M3: b.Volume * float64(it.Quantity)})
	}
	return out, nil
}

// allOrders reads both sides of the market at a hub for typeIDs.
func (p *Pricer) allOrders(ctx context.Context, hub config.HubProfile, typeIDs []int64) ([]market.BookOrder, error) {
	var out []market.BookOrder
	if hub.IsStructure() {
		char, err := p.hubCharacter(hub)
		if err != nil {
			return nil, err
		}
		orders, err := p.structureOrders(ctx, char, hub.StationID)
		if err != nil {
			return nil, err
		}
		for _, o := range orders {
			out = append(out, market.BookOrder{TypeID: o.TypeID, Price: o.Price, Volume: o.VolumeRemain, LocationID: o.LocationID, IsBuy: o.IsBuyOrder})
		}
		return out, nil
	}
	public := p.openPublic()
	for _, id := range typeIDs {
		orders, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]MarketOrderBookEntry, int32, error) {
			return Orders(ctx, public, hub.RegionID(), "all", id, page)
		})
		if err != nil {
			return nil, fmt.Errorf("orders for type %d: %w", id, err)
		}
		for _, o := range orders {
			out = append(out, market.BookOrder{TypeID: id, Price: o.Price, Volume: o.VolumeRemain, LocationID: o.LocationID, IsBuy: o.IsBuyOrder})
		}
	}
	return out, nil
}

// --- what the hub operations need besides ---

// systemLookup finds a solar system by ID.
type systemLookup interface {
	System(ctx context.Context, id int64) (sde.RoutingSystem, error)
}

// gateJumps counts the stargate jumps between two systems, -1 when no gates
// join them. *nav.RouteGraph satisfies it.
type gateJumps interface {
	GateJumps(from, to int64) int
}

// pricer returns the Pricer for one call.
func (s *Service) pricer() *Pricer {
	return NewPricer(s.userAgent, s.openCharacter, s.openPublic, s.store, s.static)
}

// hubFacts reads a hub's name, kind, system and region from the game, for the
// operation op.
func (s *Service) hubFacts(ctx context.Context, systems systemLookup, op string, id int64, characterID int32) (config.HubProfile, error) {
	h := config.HubProfile{StationID: id}
	var systemID int64
	if st, ok, err := s.static.Station(ctx, s.userAgent, id); err != nil {
		return h, fmt.Errorf("look up station %d: %w", id, err)
	} else if ok {
		h.Name, h.Kind, systemID = st.Name, config.HubNPCStation, st.SystemID
	} else {
		if characterID == 0 {
			return h, operation.BadInput(operation.NewWorded(func(n operation.Names) string {
				return fmt.Sprintf("%d isn't an NPC station, so it's read as a player structure, which needs %s: a logged-in character with docking access", id, operation.InputAnyForm(n, op, "characterId"))
			}))
		}
		client, err := s.openCharacter(ctx, characterID)
		if err != nil {
			return h, fmt.Errorf("read structure %d through character %d (it needs docking access and the structures scope group): %w", id, characterID, err)
		}
		us, err := structure.Get(ctx, client, id)
		if err != nil {
			return h, fmt.Errorf("read structure %d through character %d (it needs docking access and the structures scope group): %w", id, characterID, err)
		}
		h.Name, h.Kind, systemID = us.Name, config.HubStructure, us.SolarSystemID
	}
	sys, err := systems.System(ctx, systemID)
	if err != nil {
		return h, err
	}
	h.System = &config.NamedID{ID: sys.ID, Name: sys.Name}
	h.Region = config.NamedID{ID: sys.RegionID, Name: sys.RegionName}
	return h, nil
}

// --- hub profiles ---

// HubView is a saved hub with whether its validation needs measuring again.
type HubView struct {
	config.HubProfile
	ValidationStale bool `json:"validationStale,omitempty" jsonschema:"true when the hub has never been validated, or not in the last 30 days; run {{op validate_trade_hub}} before relying on it"`
}

func hubView(h config.HubProfile, now time.Time) HubView {
	v := HubView{HubProfile: h, ValidationStale: true}
	if h.Validation != nil {
		if d, err := time.Parse("2006-01-02", h.Validation.Date); err == nil && now.Sub(d) <= staleValidationDays*24*time.Hour {
			v.ValidationStale = false
		}
	}
	return v
}

type ListHubsInput struct{}

// ListHubsOutput is list_hub_profiles' result.
type ListHubsOutput struct {
	Hubs []HubView `json:"hubs" jsonschema:"saved hubs; the first is the default"`
}

// ListHubs lists the saved trade hubs.
func (s *Service) ListHubs(_ context.Context, _ ListHubsInput) (ListHubsOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ListHubsOutput{}, err
	}
	out := ListHubsOutput{Hubs: []HubView{}}
	for _, h := range cfg.HubProfiles {
		out.Hubs = append(out.Hubs, hubView(h, s.now()))
	}
	return out, nil
}

// SaveHubInput is save_hub_profile's input.
type SaveHubInput struct {
	ID          int64    `json:"id" jsonschema:"the NPC station or player structure ID"`
	Name        string   `json:"name,omitempty" jsonschema:"a name to call it by; defaults to the station's or structure's name"`
	CharacterID int32    `json:"characterId,omitempty" jsonschema:"for a player structure: a logged-in character with docking access, to read its name, system and market"`
	Tier        string   `json:"tier,omitempty" jsonschema:"major, secondary or lowsec"`
	Traits      []string `json:"traits,omitempty" jsonschema:"what the hub is good for, in the user's words; replaces the saved list, and omitting it keeps the list"`
	Notes       *string  `json:"notes,omitempty" jsonschema:"what the user says about the hub; omit to keep the notes it has"`
}

// SaveHubOutput is the saved hub and every value the save changed.
type SaveHubOutput struct {
	Hub      config.HubProfile `json:"hub"`
	Changes  []config.Change   `json:"changes"`
	Warnings []string          `json:"warnings,omitempty"`
}

// SaveHub saves a trade hub, or updates one.
func (s *Service) SaveHub(ctx context.Context, in SaveHubInput) (SaveHubOutput, error) {
	if in.ID == 0 {
		return SaveHubOutput{}, operation.BadInput(errors.New("save hub profile: id is required"))
	}
	cfg, err := s.store.Load()
	if err != nil {
		return SaveHubOutput{}, err
	}
	if in.CharacterID != 0 {
		if _, ok := cfg.Character(in.CharacterID); !ok {
			return SaveHubOutput{}, fmt.Errorf("save hub profile through character %d: %w", in.CharacterID, character.ErrNotFound)
		}
	}
	facts, factsErr := s.hubFacts(ctx, s.openRouting(), "save_hub_profile", in.ID, in.CharacterID)
	// A cancelled call saves nothing: its failed lookup says nothing about
	// the hub, so it is no reason to keep the saved facts.
	if err := ctx.Err(); err != nil {
		return SaveHubOutput{}, fmt.Errorf("save hub profile %d: %w", in.ID, err)
	}
	// The lookup above goes over the network, so the hub is merged into
	// whatever is saved now, under Update's lock, rather than saved over
	// anything written meanwhile.
	var h config.HubProfile
	var warnings []string
	changes, err := s.store.Update(func(cfg *config.Config) error {
		var saved bool
		h, saved = cfg.HubProfile(fmt.Sprint(in.ID))
		switch {
		case factsErr == nil:
			name := h.Name
			h.StationID, h.Kind, h.System, h.Region = facts.StationID, facts.Kind, facts.System, facts.Region
			h.Name = name
			if h.Name == "" {
				h.Name = facts.Name
			}
			if facts.Kind == config.HubStructure {
				c, _ := cfg.Character(in.CharacterID)
				h.ReadVia = &config.NamedID{ID: int64(c.ID), Name: c.Name}
			}
		case !saved:
			return fmt.Errorf("save hub profile: %w", factsErr)
		default:
			warnings = append(warnings, "kept the saved name, system and region, since they couldn't be read from the game: "+operation.ErrorText(factsErr, operation.NamesFrom(ctx)))
		}
		if n := strings.TrimSpace(in.Name); n != "" {
			h.Name = n
		}
		if in.Tier != "" {
			h.Tier = in.Tier
		}
		if in.Traits != nil {
			h.Traits = in.Traits
		}
		if in.Notes != nil {
			h.Notes = strings.TrimSpace(*in.Notes)
		}
		cfg.UpsertHubProfile(h)
		return nil
	})
	if err != nil {
		return SaveHubOutput{}, err
	}
	if changes == nil {
		changes = []config.Change{}
	}
	return SaveHubOutput{Hub: h, Changes: changes, Warnings: warnings}, nil
}

// DeleteHubInput is delete_hub_profile's input.
type DeleteHubInput struct {
	Hub string `json:"hub" jsonschema:"the hub's name or ID"`
}

// DeletedOutput names what was deleted.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// DeleteHub deletes a saved trade hub.
func (s *Service) DeleteHub(_ context.Context, in DeleteHubInput) (DeletedOutput, error) {
	if strings.TrimSpace(in.Hub) == "" {
		return DeletedOutput{}, operation.BadInput(fmt.Errorf("no hub named %q", in.Hub))
	}
	var name string
	if _, err := s.store.Update(func(cfg *config.Config) error {
		h, ok := cfg.HubProfile(in.Hub)
		if !ok {
			// Says whether the name matched nothing or several hubs.
			return operation.BadInput(cfg.DeleteHubProfile(in.Hub))
		}
		name = h.Name
		// Fails only for a default hub named after it was deleted.
		return operation.BadInput(cfg.DeleteHubProfile(fmt.Sprint(h.StationID)))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: name}, nil
}

// --- validate_trade_hub ---

// ValidateHubInput is validate_trade_hub's input.
type ValidateHubInput struct {
	Hub         string      `json:"hub" jsonschema:"a saved hub's name or ID, or a new station or structure ID to measure and save"`
	CharacterID int32       `json:"characterId,omitempty" jsonschema:"for a player structure: a logged-in character with docking access; defaults to the one that last read it"`
	Basket      []ItemInput `json:"basket,omitempty" jsonschema:"items to check for sale instead of the default basket of 24 everyday goods; quantities are ignored"`
	Contracts   bool        `json:"contracts,omitempty" jsonschema:"also count public contracts starting there by value, and list the capital ship groups on offer; the check for a capital market"`
}

// ValidateHubOutput is the measured hub and what changed.
type ValidateHubOutput struct {
	Hub     config.HubProfile `json:"hub"`
	Changes []config.Change   `json:"changes"`
}

// ValidateHub measures a hub on live ESI data and records the dated result.
func (s *Service) ValidateHub(ctx context.Context, in ValidateHubInput) (ValidateHubOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ValidateHubOutput{}, err
	}
	if in.CharacterID != 0 {
		if _, ok := cfg.Character(in.CharacterID); !ok {
			return ValidateHubOutput{}, fmt.Errorf("validate trade hub through character %d: %w", in.CharacterID, character.ErrNotFound)
		}
	}
	p := s.pricer()
	p.SetMarketCharacter(in.CharacterID)
	hub, ok := cfg.HubProfile(in.Hub)
	if !ok || strings.TrimSpace(in.Hub) == "" {
		var id int64
		if _, err := fmt.Sscan(strings.TrimSpace(in.Hub), &id); err != nil || id == 0 {
			return ValidateHubOutput{}, operation.BadInput(fmt.Errorf("no hub named %q; give a saved hub's name or a station or structure ID", in.Hub))
		}
		if hub, err = s.hubFacts(ctx, s.openRouting(), "validate_trade_hub", id, in.CharacterID); err != nil {
			return ValidateHubOutput{}, fmt.Errorf("validate trade hub: %w", err)
		}
	}

	basket := market.DefaultBasket
	if len(in.Basket) > 0 {
		items, err := p.ResolveItems(ctx, in.Basket)
		if err != nil {
			return ValidateHubOutput{}, err
		}
		basket = nil
		for _, it := range items {
			basket = append(basket, it.TypeID)
		}
	}
	orders, err := p.allOrders(ctx, hub, basket)
	if err != nil {
		return ValidateHubOutput{}, err
	}
	score := market.ScoreBasket(orders, hub.StationID, basket)
	v := &config.HubValidation{Date: s.now().UTC().Format("2006-01-02"), Basket: &config.BasketCheck{Stocked: score.Stocked, Of: score.Of, SellOrders: score.SellOrders, BuyOrders: score.BuyOrders}}
	if len(score.Missing) > 0 {
		basics, err := p.typeBasics(ctx, score.Missing)
		if err != nil {
			return ValidateHubOutput{}, fmt.Errorf("name the missing basket items: %w", err)
		}
		for _, id := range score.Missing {
			name := basics[id].Name
			if name == "" {
				name = fmt.Sprintf("type %d", id)
			}
			v.Basket.Missing = append(v.Basket.Missing, name)
		}
	}
	if in.Contracts {
		if v.Contracts, err = s.contractCheck(ctx, p, hub); err != nil {
			return ValidateHubOutput{}, err
		}
	}
	var readVia *config.NamedID
	if hub.IsStructure() {
		char, err := p.hubCharacter(hub)
		if err != nil {
			return ValidateHubOutput{}, err
		}
		rv := config.NamedID{ID: int64(char)}
		if c, ok := cfg.Character(char); ok {
			rv.Name = c.Name
		} else if hub.ReadVia != nil && hub.ReadVia.ID == int64(char) {
			rv.Name = hub.ReadVia.Name
		}
		readVia = &rv
	}
	// The measuring above goes over the network, so the result is
	// recorded on the hub as saved now, under Update's lock, rather than
	// saved over anything written meanwhile.
	changes, err := s.store.Update(func(c *config.Config) error {
		if latest, ok := c.HubProfile(fmt.Sprint(hub.StationID)); ok {
			hub = latest
		}
		hub.Validation = v
		if readVia != nil {
			hub.ReadVia = readVia
		}
		c.UpsertHubProfile(hub)
		return nil
	})
	if err != nil {
		return ValidateHubOutput{}, err
	}
	if changes == nil {
		changes = []config.Change{}
	}
	return ValidateHubOutput{Hub: hub, Changes: changes}, nil
}

// contractCheck counts a hub's public contracts by value and lists the
// capital ship groups in the priciest ones.
func (s *Service) contractCheck(ctx context.Context, p *Pricer, hub config.HubProfile) (*config.ContractCheck, error) {
	public := s.openPublic()
	all, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contract.Contract, int32, error) {
		return contract.ListPublic(ctx, public, hub.RegionID(), page)
	})
	if err != nil {
		return nil, fmt.Errorf("public contracts in %s: %w", hub.Region.Name, err)
	}
	var cs []market.PublicContract
	for _, c := range all {
		pc := market.PublicContract{ID: c.ContractID, Type: c.Type}
		if c.Price != nil {
			pc.Price = *c.Price
		}
		if c.StartLocationID != nil {
			pc.StartLocationID = *c.StartLocationID
		}
		cs = append(cs, pc)
	}
	bands := market.BandContracts(cs, hub.StationID, priciestContractsToOpen)
	check := &config.ContractCheck{Public: bands.Public, Over1B: bands.Over1B, Over10B: bands.Over10B}
	var typeIDs []int64
	for _, id := range bands.Priciest {
		items, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contract.Item, int32, error) {
			return contract.PublicItems(ctx, public, id, page)
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("items of contract %d: %w", id, ctx.Err())
			}
			continue // a contract can expire between the listing and this read
		}
		for _, it := range items {
			if it.IsIncluded {
				typeIDs = append(typeIDs, it.TypeID)
			}
		}
	}
	basics, err := p.typeBasics(ctx, typeIDs)
	if err != nil {
		return nil, err
	}
	for _, id := range typeIDs {
		if b := basics[id]; b.CategoryID == shipCategoryID && !slices.Contains(check.ShipGroups, b.GroupName) {
			check.ShipGroups = append(check.ShipGroups, b.GroupName)
		}
	}
	slices.Sort(check.ShipGroups)
	return check, nil
}

// --- compare_trade_hubs ---

// CompareHubsInput is compare_trade_hubs' input.
type CompareHubsInput struct {
	Items       []ItemInput `json:"items" jsonschema:"the shopping list"`
	From        string      `json:"from,omitempty" jsonschema:"a system to measure gate jumps from, such as the staging system"`
	Hubs        []string    `json:"hubs,omitempty" jsonschema:"hub names or IDs to compare; omit for every saved hub"`
	CharacterID int32       `json:"characterId,omitempty" jsonschema:"a character with docking access, for structure hubs that haven't been read before"`
}

// HubComparison is one hub's result.
type HubComparison struct {
	market.HubRank
	HubID           int64  `json:"hubId"`
	System          string `json:"system,omitempty"`
	SecurityDisplay string `json:"securityDisplay,omitempty"`
	SecurityColor   string `json:"securityColor,omitempty"`
	ValidationStale bool   `json:"validationStale,omitempty"`
}

// CompareHubsOutput ranks the hubs.
type CompareHubsOutput struct {
	Hubs     []HubComparison `json:"hubs" jsonschema:"best first: most items supplied in full, then cheapest among hubs covering the same items, then fewest jumps"`
	Warnings []string        `json:"warnings,omitempty"`
}

// CompareHubs ranks hubs for a shopping list. A hub that can't be read is
// skipped with a warning.
func (s *Service) CompareHubs(ctx context.Context, in CompareHubsInput) (CompareHubsOutput, error) {
	if len(in.Items) == 0 {
		return CompareHubsOutput{}, operation.BadInput(errors.New("compare trade hubs: give at least one item"))
	}
	cfg, err := s.store.Load()
	if err != nil {
		return CompareHubsOutput{}, err
	}
	p, systems := s.pricer(), s.openRouting()
	// characterId is for structure hubs no character has read yet; a
	// hub's own read_via still wins.
	p.SetFallbackMarketCharacter(in.CharacterID)
	hubs := cfg.HubProfiles
	if len(in.Hubs) > 0 {
		hubs = nil
		for _, n := range in.Hubs {
			h, ok := cfg.HubProfile(n)
			if !ok {
				return CompareHubsOutput{}, operation.BadInput(fmt.Errorf("no hub named %q", n))
			}
			hubs = append(hubs, h)
		}
	}
	items, err := p.ResolveItems(ctx, in.Items)
	if err != nil {
		return CompareHubsOutput{}, err
	}
	var from int64
	var gates gateJumps
	if in.From != "" {
		ids, err := systems.SystemIDs(ctx, []string{in.From})
		if err != nil {
			return CompareHubsOutput{}, err
		}
		from = ids[0]
		g, err := systems.RouteGraph(ctx)
		if err != nil {
			return CompareHubsOutput{}, err
		}
		gates = g
	}
	var ids []int64
	for _, it := range items {
		ids = append(ids, it.TypeID)
	}
	var out CompareHubsOutput
	var quotes []market.HubQuote
	byID := map[int64]config.HubProfile{}
	for _, h := range hubs {
		books, err := p.HubBooks(ctx, h, ids)
		if err != nil {
			// A cancelled call stops instead of skipping every hub left.
			if ctx.Err() != nil {
				return CompareHubsOutput{}, fmt.Errorf("compare trade hubs: read %s: %w", h.Name, ctx.Err())
			}
			out.Warnings = append(out.Warnings, "skipped "+h.Name+": "+operation.ErrorText(err, operation.NamesFrom(ctx)))
			continue
		}
		hq := market.HubQuote{Hub: h.Name, ID: h.StationID, Jumps: -1}
		for _, it := range items {
			hq.Quotes = append(hq.Quotes, market.WalkBook(it.TypeID, books[it.TypeID], it.Quantity, h.StationID))
		}
		if gates != nil && h.System != nil {
			hq.Jumps = gates.GateJumps(from, h.System.ID)
		}
		quotes = append(quotes, hq)
		byID[h.StationID] = h
	}
	out.Hubs = []HubComparison{}
	for _, r := range market.RankHubs(quotes) {
		h := byID[r.ID]
		c := HubComparison{HubRank: r, HubID: h.StationID, ValidationStale: hubView(h, s.now()).ValidationStale}
		if h.System != nil {
			c.System = h.System.Name
			if sys, err := systems.System(ctx, h.System.ID); err == nil {
				c.SecurityDisplay, c.SecurityColor = nav.SecurityLabel(sys.Security), nav.SecurityColor(sys.Security)
			}
		}
		out.Hubs = append(out.Hubs, c)
	}
	return out, nil
}

// --- quote_market_purchase ---

// QuotePurchaseInput is quote_market_purchase's input.
type QuotePurchaseInput struct {
	Items       []ItemInput `json:"items"`
	Hub         string      `json:"hub,omitempty" jsonschema:"hub name or ID from {{op list_hub_profiles}}; default the first hub, normally Jita 4-4"`
	CharacterID int32       `json:"characterId,omitempty" jsonschema:"for a structure hub: a logged-in character with docking access to read its market; defaults to the character that last read it"`
}

// QuotePurchaseOutput is the priced shopping list.
type QuotePurchaseOutput struct {
	Hub      string      `json:"hub"`
	Lines    []QuoteLine `json:"lines"`
	Total    float64     `json:"total"`
	M3       float64     `json:"m3"`
	Multibuy string      `json:"multibuy" jsonschema:"paste into the in-game Multibuy window's import"`
}

// QuotePurchase prices a shopping list at a hub.
func (s *Service) QuotePurchase(ctx context.Context, in QuotePurchaseInput) (QuotePurchaseOutput, error) {
	p := s.pricer()
	p.SetMarketCharacter(in.CharacterID)
	hub, err := p.Hub(in.Hub)
	if err != nil {
		return QuotePurchaseOutput{}, err
	}
	items, err := p.ResolveItems(ctx, in.Items)
	if err != nil {
		return QuotePurchaseOutput{}, err
	}
	lines, err := p.Quote(ctx, hub, items, nil)
	if err != nil {
		return QuotePurchaseOutput{}, err
	}
	out := QuotePurchaseOutput{Hub: hub.Name, Lines: lines}
	buy := make([]market.MultibuyLine, 0, len(lines))
	for _, l := range lines {
		buy = append(buy, market.MultibuyLine{Name: l.Name, Quantity: l.Quantity})
		out.Total += l.Total
		out.M3 += l.M3
	}
	out.Multibuy = market.Multibuy(buy)
	return out, nil
}
