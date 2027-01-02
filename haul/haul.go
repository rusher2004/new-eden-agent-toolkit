// Package haul plans moving cargo with the user's ships: round trips for the
// haul profiles they saved, which of their ships can haul, jump or light cynos
// and where each is, and how hulls compare for the job. Plan is also what the
// industry planner moves its materials with. Its operations are exposed by the
// MCP server and the CLI through operation.Operation.
package haul

import (
	"context"
	"fmt"
	"maps"
	"strings"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// characterESI is the ESI calls Service makes as a logged-in character: a
// pilot's skills and the contacts bad standings come from, a player
// structure's market, and the assets ships are found in.
type characterESI interface {
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
	CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
	CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
	AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
	AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

// publicESI is the public ESI calls Service makes: the state of space routes
// are planned through, and order books.
type publicESI interface {
	CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
	SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
	Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
	UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

// configStore is the config calls Service makes: reading profiles, routes,
// hubs, structures and the logged-in characters, and changing haul profiles
// and the routes they pin under the store's lock.
type configStore interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// stationNames resolves station IDs to names for where a ship is.
type stationNames interface {
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// staticSDE is the SDE calls Service makes.
type staticSDE interface {
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
	StargateConnections(ctx context.Context, userAgent string) ([][2]int64, error)
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	Type(ctx context.Context, userAgent string, id int64) (sde.Type, bool, error)
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
	TypeAttributes(ctx context.Context, userAgent string, typeID int64) (map[int64]float64, error)
	PublishedTypesInGroups(ctx context.Context, userAgent string, groupIDs []int64) ([]sde.TypeBasic, error)
	DogmaTypes(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.DogmaType, error)
	AttributeInfos(ctx context.Context, userAgent string) (map[int64]sde.AttributeInfo, error)
}

// Service holds the haul operations. It keeps no state between calls: what a
// call reads (type data, skills) is remembered for that call only.
type Service struct {
	open       func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic func() publicESI
	store      configStore
	names      stationNames
	sde        staticSDE
	userAgent  string
}

// New returns a Service. open builds a character's ESI client and openPublic a
// public one, store holds the saved profiles and the logged-in characters,
// names resolves station names and static is the SDE. It is generic so callers
// outside the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, P publicESI, L configStore, N stationNames, S staticSDE](
	open func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, names N, static S, userAgent string,
) *Service {
	return &Service{
		open: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := open(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() publicESI { return openPublic() },
		store:      store,
		names:      names,
		sde:        static,
		userAgent:  userAgent,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("plan_haul",
			"Pack a cargo list into loads for a haul profile's hold, each an even slice with volume by drop-off, plus round-trip route, fuel per trip, and a Multibuy list per load including fuel. With more haul profiles in with, several ships fly the trip together: their holds add up, each load is divided between them, each must manage the same route (or the call says which can't), and the result gives the cyno types they can all share.",
			operation.Read, s.PlanHaul),
		operation.New("list_haul_ships",
			"Find where the user's hauling, jump-capable and capital ships are: every assembled hauler, jump freighter, freighter, transport, blockade runner, industrial command ship, Rorqual, Black Ops, carrier, dreadnought, force auxiliary, supercarrier and titan the logged-in characters own (and a corporation's, through a character with the roles), plus any other ship with a cyno generator fitted. Each comes with its owner, item ID, class, name, the station, structure or system it's in with its displayed security, the ship it's carried in if any, and its fitted cyno generator. Use it instead of reading full asset lists to find haulers and cyno ships; pass its itemId as {{in estimate_ship_hold.shipItemId}} and its ownerId as {{in estimate_ship_hold.ownerId}} to {{op estimate_ship_hold}} or {{op estimate_cyno}}, or as shipOwnerId to {{op save_haul_profile}}.",
			operation.Read, s.ListShips),
		operation.New("compare_haul_hulls",
			"Compare hulls for moving cargo or ships, from the game's static data: every hold by base capacity (cargo, ship maintenance bay, fleet hangar, fuel bay and special holds), warp speed, align time, warp core strength, whether it can fit a covert ops cloak or has or can fit interdiction nullification, whether it can travel into highsec, where it can dock, its jump drive (range, fuel, fatigue and the cyno types it can use), and which bridges and conduits it can ride. Give classes (such as Jump Freighter or Deep Space Transport) or hulls; with {{in compare_haul_hulls.pilotId}}, also which the pilot can fly and their jump range and fuel with their skills. Values are before modules and rigs.",
			operation.Read, s.CompareHulls),
		operation.New("save_haul_profile",
			"Save (or replace) a named hauling profile: hull, pilot, fitted hold (worked out from the ship's real fit when given shipItemId), optional pinned routes (saved in routes.yaml, or saved routes by name), and routing preferences (avoid lists, sovereignty and standings, midpoints, optimise for fuel, jumps or fatigue). Omit notes to keep the notes it has. Writes to ~/.neat/haul_profiles.yaml and routes.yaml only.",
			operation.Write, s.SaveProfile),
		operation.New("list_haul_profiles",
			"List saved haul profiles.",
			operation.Read, s.ListProfiles),
		operation.New("delete_haul_profile",
			"Delete a saved haul profile from neat's local config.",
			operation.Write, s.DeleteProfile),
	}
}

// call is what one operation run reads, remembered for that run only.
type call struct {
	*Service
	routing *route.Routing
	basics  map[int64]sde.TypeBasic
	skills  map[int32]map[int64]int
}

func (s *Service) newCall() *call {
	return &call{Service: s, routing: route.NewRouting(s.userAgent, s.sde), basics: map[int64]sde.TypeBasic{}, skills: map[int32]map[int64]int{}}
}

// typeBasics loads and remembers basic type data.
func (c *call) typeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	// A set, not slices.Contains: list_haul_ships passes one ID per asset, tens
	// of thousands with many repeats.
	var missing []int64
	seen := make(map[int64]bool)
	for _, id := range ids {
		if _, ok := c.basics[id]; !ok && !seen[id] {
			seen[id] = true
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		got, err := c.sde.TypeBasics(ctx, c.userAgent, missing)
		if err != nil {
			return nil, err
		}
		maps.Copy(c.basics, got)
	}
	out := make(map[int64]sde.TypeBasic, len(ids))
	for _, id := range ids {
		if b, ok := c.basics[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

// typeName names a type, or "type N" when the SDE can't.
func (c *call) typeName(ctx context.Context, id int64) string {
	b, err := c.typeBasics(ctx, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	return b[id].Name
}

// pilotSkills reads and remembers a character's active skill levels.
func (c *call) pilotSkills(ctx context.Context, characterID int32) (map[int64]int, error) {
	if s, ok := c.skills[characterID]; ok {
		return s, nil
	}
	levels, err := skill.ActiveLevels(ctx, c.store, c.open, characterID)
	if err != nil {
		return nil, err
	}
	c.skills[characterID] = levels
	return levels, nil
}

// routeSources is what route.PlanRoute reads through, on the call's own memos.
func (c *call) routeSources() route.Sources {
	public := c.openPublic()
	return route.Sources{
		UserAgent: c.userAgent, Routing: c.routing, SDE: c.sde, Public: public, Config: c.store,
		Skills: c.pilotSkills, TypeBasics: c.typeBasics,
		BadStanding: func(ctx context.Context, pilotID int32) (map[int64]bool, error) {
			return route.BadStandingAlliances(ctx, c.open, public, pilotID)
		},
	}
}

// --- plan_haul ---

// HaulItemInput is one cargo item by name.
type HaulItemInput struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Dest     string `json:"dest,omitempty" jsonschema:"drop-off label, e.g. the facility profile name; default destination"`
}

// PlanHaulInput is plan_haul's input.
type PlanHaulInput struct {
	HaulProfile string          `json:"haulProfile"`
	With        []string        `json:"with,omitempty" jsonschema:"more haul profiles flying the same trip together; their holds add up, each hull must manage the same route, and the result says which cyno types they can share"`
	From        string          `json:"from" jsonschema:"pickup system, e.g. Jita"`
	To          string          `json:"to" jsonschema:"delivery system"`
	Items       []HaulItemInput `json:"items"`
	Hub         string          `json:"hub,omitempty" jsonschema:"hub profile for pricing the cargo and fuel"`
}

// HullShare is one hull's part of a load shared between several ships.
type HullShare struct {
	HaulProfile string     `json:"haulProfile"`
	Load        cargo.Load `json:"load"`
}

// HaulHullTrip is one hull flying the trip.
type HaulHullTrip struct {
	HaulProfile string  `json:"haulProfile"`
	Ship        string  `json:"ship"`
	HoldM3      float64 `json:"holdM3"`
	FuelName    string  `json:"fuelName"`
	FuelPerTrip int64   `json:"fuelPerTrip"`
}

// LoadView is one load of the trip: its cargo, what it is worth and what to buy
// for it.
type LoadView struct {
	cargo.Load
	ByHull     []HullShare `json:"byHull,omitempty" jsonschema:"how this load divides between the ships flying together"`
	CargoValue float64     `json:"cargoValue"`
	Multibuy   string      `json:"multibuy" jsonschema:"this load's cargo plus round-trip fuel, for the in-game Multibuy"`
}

// PlanHaulOutput is a cargo packed into loads and the round trip that carries
// them. plan_build returns it too, so its text names no operation.
type PlanHaulOutput struct {
	Loads           []LoadView     `json:"loads"`
	Route           nav.Route      `json:"outboundRoute"`
	ReturnRoute     *nav.Route     `json:"returnRoute,omitempty"`
	FuelName        string         `json:"fuelName"`
	FuelPerTrip     int64          `json:"fuelPerTrip" jsonschema:"the first ship's fuel for a round trip; with several ships, hulls gives each one's"`
	FuelM3PerTrip   float64        `json:"fuelM3PerTrip" jsonschema:"volume of every ship's round-trip fuel together"`
	FuelCostTrip    float64        `json:"fuelCostPerTrip" jsonschema:"cost of every ship's round-trip fuel together"`
	TotalM3         float64        `json:"totalM3"`
	FreightPerM3    float64        `json:"freightPerM3" jsonschema:"fuel cost of one full round trip divided by the hold"`
	Hulls           []HaulHullTrip `json:"hulls,omitempty" jsonschema:"every ship flying the trip, when there's more than one"`
	SharedCynoTypes []string       `json:"sharedCynoTypes,omitempty" jsonschema:"cyno types every ship flying together can use, so one cyno serves them all"`
	Notes           []string       `json:"notes,omitempty"`
}

// prefixNotes labels another ship's notes with its haul profile's name.
func prefixNotes(profile string, notes []string) []string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		out = append(out, profile+": "+n)
	}
	return out
}

// quoter prices items at a trade hub. *trade.Pricer satisfies it.
type quoter interface {
	Quote(ctx context.Context, hub config.HubProfile, items []trade.Item, books map[int64][]market.Order) ([]trade.QuoteLine, error)
}

// Sources is what Plan reads through. The caller makes it for one call of its
// own, so what the caller and the trip both need is read once.
type Sources struct {
	Route  route.Sources
	Prices quoter
}

// Plan routes a round trip for the first profile's ship, checks every other
// ship can fly the same route, and packs cargo into loads that fill all their
// holds together. prices are the cargo's unit prices by type ID, for what each
// load is worth; fuel is priced at hub.
func Plan(ctx context.Context, src Sources, profs []config.HaulProfile, hub config.HubProfile, from, to int64, items []cargo.Cargo, prices map[int64]float64) (PlanHaulOutput, error) {
	var out PlanHaulOutput
	prof := profs[0]
	cfg, err := src.Route.Config.Load()
	if err != nil {
		return out, err
	}
	var missing []string
	savedRoute := func(name string) []int64 {
		if name == "" {
			return nil
		}
		r, ok := cfg.Route(name)
		if !ok {
			// Deleted with delete_route, or renamed in routes.yaml.
			missing = append(missing, fmt.Sprintf("haul profile %q pins the route %q, which isn't saved any more, so a route was searched instead", prof.Name, name))
			return nil
		}
		return r.SystemIDs()
	}
	pinnedOut := savedRoute(prof.OutboundRoute)
	pinnedBack := savedRoute(prof.ReturnRoute)
	outbound := route.PinnedRoute(pinnedOut, from, to)
	outR, g, req, err := route.PlanRoute(ctx, src.Route, prof, from, to, outbound, nil)
	if err != nil {
		return out, fmt.Errorf("outbound route: %w", err)
	}
	out.Route, out.Notes = outR.Routes[0], append(outR.Notes, missing...)
	if len(pinnedOut) > 0 && outbound == nil {
		out.Notes = append(out.Notes, fmt.Sprintf("haul profile %q's pinned outbound route doesn't run from %s to %s, so a route was searched instead", prof.Name, g.Systems[from].Name, g.Systems[to].Name))
	}
	back := req
	back.From, back.To = to, from
	var ret nav.Route
	pinnedReturn := route.PinnedRoute(pinnedBack, to, from)
	if len(pinnedBack) > 0 && pinnedReturn == nil {
		out.Notes = append(out.Notes, fmt.Sprintf("haul profile %q's pinned return route doesn't run from %s to %s, so a route was searched instead", prof.Name, g.Systems[to].Name, g.Systems[from].Name))
	}
	if len(pinnedReturn) > 0 {
		ret, err = g.ValidateRoute(back, pinnedReturn)
	} else {
		var rs []nav.Route
		rs, err = g.PlanRoutes(back)
		if err == nil {
			ret = rs[0]
		}
	}
	if err != nil {
		out.Notes = append(out.Notes, "no return route found: "+err.Error())
	} else {
		out.ReturnRoute = &ret
	}
	out.FuelPerTrip = out.Route.Fuel
	if out.ReturnRoute != nil {
		out.FuelPerTrip += out.ReturnRoute.Fuel
	}
	fb, err := src.Route.TypeBasics(ctx, []int64{req.Drive.FuelTypeID})
	if err != nil {
		return out, err
	}
	out.FuelName = fb[req.Drive.FuelTypeID].Name
	out.FuelM3PerTrip = float64(out.FuelPerTrip) * fb[req.Drive.FuelTypeID].Volume
	lines, err := src.Prices.Quote(ctx, hub, []trade.Item{{TypeID: req.Drive.FuelTypeID, Quantity: max(out.FuelPerTrip, 1)}}, nil)
	if err != nil {
		out.Notes = append(out.Notes, "fuel price unavailable, so fuel cost and freight are 0: "+operation.ErrorText(err, operation.NamesFrom(ctx)))
	} else if len(lines) == 1 {
		out.FuelCostTrip = lines[0].Average * float64(out.FuelPerTrip)
	}
	fuelLines := []market.MultibuyLine{{Name: out.FuelName, Quantity: out.FuelPerTrip}}
	hold := prof.HoldM3
	holds := []float64{prof.HoldM3}
	var groups []int64
	if len(profs) > 1 {
		ships := []int64{}
		for _, pr := range profs {
			ships = append(ships, pr.ShipTypeID)
		}
		sb, err := src.Route.TypeBasics(ctx, ships)
		if err != nil {
			return out, err
		}
		out.Hulls = append(out.Hulls, HaulHullTrip{HaulProfile: prof.Name, Ship: sb[prof.ShipTypeID].Name, HoldM3: prof.HoldM3, FuelName: out.FuelName, FuelPerTrip: out.FuelPerTrip})
		groups = append(groups, sb[prof.ShipTypeID].GroupID)
		for _, other := range profs[1:] {
			o, _, oreq, err := route.PlanRoute(ctx, src.Route, other, from, to, out.Route.Systems, nil)
			if err != nil {
				return out, fmt.Errorf("%s can't fly the same outbound route: %w", other.Name, err)
			}
			fuel := o.Routes[0].Fuel
			if out.ReturnRoute != nil {
				back := oreq
				back.From, back.To = to, from
				og, err := src.Route.Routing.RouteGraph(ctx)
				if err != nil {
					return out, err
				}
				r, err := og.ValidateRoute(back, out.ReturnRoute.Systems)
				if err != nil {
					return out, fmt.Errorf("%s can't fly the same return route: %w", other.Name, err)
				}
				fuel += r.Fuel
			}
			ob, err := src.Route.TypeBasics(ctx, []int64{oreq.Drive.FuelTypeID})
			if err != nil {
				return out, err
			}
			fname := ob[oreq.Drive.FuelTypeID].Name
			out.Hulls = append(out.Hulls, HaulHullTrip{HaulProfile: other.Name, Ship: sb[other.ShipTypeID].Name, HoldM3: other.HoldM3, FuelName: fname, FuelPerTrip: fuel})
			out.FuelM3PerTrip += float64(fuel) * ob[oreq.Drive.FuelTypeID].Volume
			out.Notes = append(out.Notes, prefixNotes(other.Name, o.Notes)...)
			if l, err := src.Prices.Quote(ctx, hub, []trade.Item{{TypeID: oreq.Drive.FuelTypeID, Quantity: max(fuel, 1)}}, nil); err != nil {
				out.Notes = append(out.Notes, fmt.Sprintf("%s's fuel price unavailable, so its fuel is left out of fuel cost and freight: %s", other.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			} else if len(l) == 1 {
				out.FuelCostTrip += l[0].Average * float64(fuel)
			}
			fuelLines = append(fuelLines, market.MultibuyLine{Name: fname, Quantity: fuel})
			hold += other.HoldM3
			holds = append(holds, other.HoldM3)
			groups = append(groups, sb[other.ShipTypeID].GroupID)
		}
		out.SharedCynoTypes = nav.SharedCynoTypes(groups)
		if len(out.SharedCynoTypes) == 0 {
			out.Notes = append(out.Notes, "these ships share no cyno type, so each needs its own cyno")
		}
	}
	out.FreightPerM3 = out.FuelCostTrip / hold
	portions := map[int64]int64{}
	for _, it := range items {
		portions[it.TypeID] = it.Portion
	}
	loads, err := cargo.PackLoads(items, hold)
	if err != nil {
		return out, err
	}
	for _, l := range loads {
		cargo.SortLoadItems(&l)
		lv := LoadView{Load: l}
		var ml []market.MultibuyLine
		for _, it := range l.Items {
			lv.CargoValue += prices[it.TypeID] * float64(it.Quantity)
			ml = append(ml, market.MultibuyLine{Name: it.Name, Quantity: it.Quantity})
		}
		ml = append(ml, fuelLines...)
		lv.Multibuy = market.Multibuy(ml)
		if len(holds) > 1 {
			shares, err := cargo.SplitLoad(l, holds, portions)
			if err != nil {
				return out, fmt.Errorf("load %d: %w", l.Number, err)
			}
			for i, sh := range shares {
				lv.ByHull = append(lv.ByHull, HullShare{HaulProfile: profs[i].Name, Load: sh})
			}
		}
		out.TotalM3 += l.M3
		out.Loads = append(out.Loads, lv)
	}
	// A cancelled read isn't one the game refused: fail rather than return the rest
	// as if it were everything.
	if err := ctx.Err(); err != nil {
		return PlanHaulOutput{}, fmt.Errorf("plan haul: %w", err)
	}
	return out, nil
}

// PlanHaul packs a cargo list into loads for the profiles' ships and plans the
// trip.
func (s *Service) PlanHaul(ctx context.Context, in PlanHaulInput) (PlanHaulOutput, error) {
	c := s.newCall()
	cfg, err := s.store.Load()
	if err != nil {
		return PlanHaulOutput{}, err
	}
	prof, ok := cfg.HaulProfile(in.HaulProfile)
	if !ok {
		return PlanHaulOutput{}, operation.BadInput(fmt.Errorf("no haul profile named %q", in.HaulProfile))
	}
	profs := []config.HaulProfile{prof}
	pilots := map[int64]string{prof.PilotID: prof.Name}
	for _, n := range in.With {
		o, ok := cfg.HaulProfile(n)
		if !ok {
			return PlanHaulOutput{}, operation.BadInput(fmt.Errorf("no haul profile named %q", n))
		}
		if other, dup := pilots[o.PilotID]; dup {
			return PlanHaulOutput{}, operation.BadInput(fmt.Errorf("haul profiles %q and %q have the same pilot, who can't fly two ships at once", other, o.Name))
		}
		pilots[o.PilotID] = o.Name
		profs = append(profs, o)
	}
	pricer := trade.NewPricer(s.userAgent, s.open, s.openPublic, s.store, s.sde)
	hub, err := pricer.Hub(in.Hub)
	if err != nil {
		return PlanHaulOutput{}, err
	}
	ends, err := c.routing.SystemIDs(ctx, []string{in.From, in.To})
	if err != nil {
		return PlanHaulOutput{}, err
	}
	var items []trade.ItemInput
	for _, it := range in.Items {
		items = append(items, trade.ItemInput{Name: it.Name, Quantity: it.Quantity})
	}
	wanted, err := pricer.ResolveItems(ctx, items)
	if err != nil {
		return PlanHaulOutput{}, err
	}
	lines, err := pricer.Quote(ctx, hub, wanted, nil)
	if err != nil {
		return PlanHaulOutput{}, err
	}
	prices := map[int64]float64{}
	var loadItems []cargo.Cargo
	for i, l := range lines {
		prices[l.TypeID] = l.Average
		b, err := c.typeBasics(ctx, []int64{l.TypeID})
		if err != nil {
			return PlanHaulOutput{}, err
		}
		dest := in.Items[i].Dest
		if dest == "" {
			dest = in.To
		}
		loadItems = append(loadItems, cargo.Cargo{TypeID: l.TypeID, Name: l.Name, Quantity: l.Quantity, UnitM3: b[l.TypeID].Volume, Portion: PortionFor(b[l.TypeID]), Dest: dest})
	}
	return Plan(ctx, Sources{Route: c.routeSources(), Prices: pricer}, profs, hub, ends[0], ends[1], loadItems, prices)
}

// PortionFor keeps ore in whole reprocessing portions.
func PortionFor(b sde.TypeBasic) int64 {
	if b.CategoryID == 25 && b.PortionSize > 1 {
		return b.PortionSize
	}
	return 1
}

// --- haul profiles ---

// SaveHaulProfileInput is save_haul_profile's input.
type SaveHaulProfileInput struct {
	Name    string  `json:"name"`
	Ship    string  `json:"ship" jsonschema:"hull type name, e.g. Nomad"`
	PilotID int64   `json:"pilotId" jsonschema:"the pilot's character ID (skills and contacts are read from ESI)"`
	HoldM3  float64 `json:"holdM3,omitempty" jsonschema:"the fitted cargo hold in m³; omit it and give shipItemId to have neat work it out from the ship's real fit and the pilot's skills"`
	// ShipItemID names the actual ship, whose fitted hold neat works out.
	ShipItemID  int64    `json:"shipItemId,omitempty" jsonschema:"the actual ship, by item ID, whose fitted cargo hold neat works out (and whose hull it takes when ship is omitted)"`
	ShipOwnerID int32    `json:"shipOwnerId,omitempty" jsonschema:"the logged-in character who owns shipItemId; defaults to the pilot"`
	Outbound    []string `json:"outbound,omitempty" jsonschema:"optional pinned route, hub to destination, as system names; saved in routes.yaml as '<name> outbound'"`
	Return      []string `json:"return,omitempty" jsonschema:"optional pinned return route as system names; saved in routes.yaml as '<name> return'"`
	// OutboundRoute and ReturnRoute pin routes already saved by name.
	OutboundRoute string                `json:"outboundRoute,omitempty" jsonschema:"pin a route already saved with {{op save_route}}, by name, instead of giving outbound"`
	ReturnRoute   string                `json:"returnRoute,omitempty" jsonschema:"pin a saved route by name for the return trip, instead of giving return"`
	Prefs         route.RoutePrefsInput `json:"prefs"`
	Notes         *string               `json:"notes,omitempty" jsonschema:"what the user says about this profile; omit to keep the notes it has"`
}

// SaveProfile saves a haul profile, or replaces the one with its name, which
// keeps its capitalization and, when the input leaves them out, its notes. The
// routes it pins are looked up and saved in the same change, so one that can't
// be leaves everything as it was.
func (s *Service) SaveProfile(ctx context.Context, in SaveHaulProfileInput) (config.HaulProfile, error) {
	c := s.newCall()
	if strings.TrimSpace(in.Name) == "" {
		return config.HaulProfile{}, operation.BadInput(fmt.Errorf("save haul profile: name is required"))
	}
	if in.ShipItemID != 0 {
		ships := ship.New(s.open, s.store, s.sde, s.userAgent)
		resolved, err := ships.Resolve(ctx, ship.Spec{ShipItemID: in.ShipItemID, OwnerID: in.ShipOwnerID}, int32(in.PilotID))
		if err != nil {
			return config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
		}
		if in.Ship == "" {
			in.Ship = resolved.HullName
		} else if !strings.EqualFold(strings.TrimSpace(in.Ship), resolved.HullName) {
			return config.HaulProfile{}, operation.BadInput(fmt.Errorf("save haul profile: ship %q doesn't match shipItemId %d, which is a %s", in.Ship, in.ShipItemID, resolved.HullName))
		}
		if in.HoldM3 <= 0 {
			_, f, err := ships.Hold(ctx, resolved, int32(in.PilotID))
			if err != nil {
				return config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
			}
			in.HoldM3 = f.ShipAttr(sde.AttrCapacity)
		}
	}
	if in.HoldM3 <= 0 || in.Ship == "" {
		return config.HaulProfile{}, operation.BadInput(fmt.Errorf("save haul profile: give ship and holdM3, or shipItemId for neat to work them out"))
	}
	ids, err := s.sde.TypesByName(ctx, s.userAgent, []string{in.Ship})
	if err != nil {
		return config.HaulProfile{}, err
	}
	hull, ok := ids[in.Ship]
	if !ok {
		return config.HaulProfile{}, operation.BadInput(fmt.Errorf("save haul profile: unknown ship %q", in.Ship))
	}
	prefs, err := c.routing.ResolvePrefs(ctx, in.Prefs)
	if err != nil {
		return config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
	}
	prof := config.HaulProfile{Name: strings.TrimSpace(in.Name), ShipTypeID: hull, ShipName: c.typeName(ctx, hull), PilotID: in.PilotID, HoldM3: in.HoldM3, Prefs: prefs}
	// pin reads the SDE inside the store's lock. That never waits for an SDE
	// sync, which a Store runs once, on its first read: TypesByName above.
	if _, err := s.store.Update(func(cfg *config.Config) error {
		if pilot, ok := cfg.Character(int32(in.PilotID)); ok {
			prof.PilotName = pilot.Name
		}
		if old, ok := cfg.HaulProfile(prof.Name); ok {
			prof.Name, prof.Notes = old.Name, old.Notes
		}
		if in.Notes != nil {
			prof.Notes = strings.TrimSpace(*in.Notes)
		}
		pin := func(systems []string, named, suffix string) (string, error) {
			if len(systems) > 0 && named != "" {
				return "", operation.BadInput(fmt.Errorf("give %s systems or a saved %s route by name, not both", suffix, suffix))
			}
			if len(systems) > 0 {
				r, err := c.routing.NamedRoute(ctx, prof.Name+" "+suffix, systems)
				if err != nil {
					return "", err
				}
				if old, ok := cfg.Route(r.Name); ok {
					r.ShipClass, r.Notes = old.ShipClass, old.Notes
				}
				cfg.UpsertRoute(r)
				return r.Name, nil
			}
			if named == "" {
				return "", nil
			}
			r, ok := cfg.Route(named)
			if !ok {
				return "", operation.BadInput(operation.NewWorded(func(n operation.Names) string {
					return fmt.Sprintf("no saved route named %q; save it with %s first", named, n.Op("save_route"))
				}))
			}
			return r.Name, nil
		}
		var err error
		if prof.OutboundRoute, err = pin(in.Outbound, in.OutboundRoute, "outbound"); err != nil {
			return fmt.Errorf("save haul profile: %w", err)
		}
		if prof.ReturnRoute, err = pin(in.Return, in.ReturnRoute, "return"); err != nil {
			return fmt.Errorf("save haul profile: %w", err)
		}
		cfg.UpsertHaulProfile(prof)
		return nil
	}); err != nil {
		return config.HaulProfile{}, err
	}
	return prof, nil
}

// ListHaulProfilesInput is list_haul_profiles' input: none.
type ListHaulProfilesInput struct{}

// ListHaulProfilesOutput is the saved haul profiles, in file order.
type ListHaulProfilesOutput struct {
	Profiles []config.HaulProfile `json:"profiles"`
}

// ListProfiles returns the saved haul profiles.
func (s *Service) ListProfiles(_ context.Context, _ ListHaulProfilesInput) (ListHaulProfilesOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ListHaulProfilesOutput{}, err
	}
	return ListHaulProfilesOutput{Profiles: cfg.HaulProfiles}, nil
}

// DeleteHaulProfileInput is delete_haul_profile's input.
type DeleteHaulProfileInput struct {
	Name string `json:"name" jsonschema:"the profile's name"`
}

// DeletedOutput names what was deleted.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// DeleteProfile deletes a haul profile. It finds out whether the name exists
// inside the store's lock, so a missing one changes nothing.
func (s *Service) DeleteProfile(_ context.Context, in DeleteHaulProfileInput) (DeletedOutput, error) {
	if _, err := s.store.Update(func(cfg *config.Config) error {
		return operation.BadInput(cfg.DeleteHaulProfile(in.Name))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: in.Name}, nil
}
