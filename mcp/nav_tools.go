package mcp

import (
	"context"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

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
	OutboundRoute string                `json:"outboundRoute,omitempty" jsonschema:"pin a route already saved with save_route, by name, instead of giving outbound"`
	ReturnRoute   string                `json:"returnRoute,omitempty" jsonschema:"pin a saved route by name for the return trip, instead of giving return"`
	Prefs         route.RoutePrefsInput `json:"prefs"`
	Notes         *string               `json:"notes,omitempty" jsonschema:"what the user says about this profile; omit to keep the notes it has"`
}

// AddSaveHaulProfile registers save_haul_profile. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddSaveHaulProfile[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "save_haul_profile",
		Description: "Save (or replace) a named hauling profile: hull, pilot, fitted hold (worked out from the ship's real fit when given shipItemId), optional pinned routes (saved in routes.yaml, or saved routes by name), and routing preferences (avoid lists, sovereignty and standings, midpoints, optimise for fuel, jumps or fatigue). Omit notes to keep the notes it has. Writes to ~/.neat/haul_profiles.yaml and routes.yaml only.",
	}, saveHaulProfileHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func saveHaulProfileHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[SaveHaulProfileInput, config.HaulProfile] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in SaveHaulProfileInput) (*mcpsdk.CallToolResult, config.HaulProfile, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		if strings.TrimSpace(in.Name) == "" {
			return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: name is required")
		}
		if in.ShipItemID != 0 {
			resolved, err := p.ships().Resolve(ctx, ship.Spec{ShipItemID: in.ShipItemID, OwnerID: in.ShipOwnerID}, int32(in.PilotID))
			if err != nil {
				return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
			}
			if in.Ship == "" {
				in.Ship = resolved.HullName
			} else if !strings.EqualFold(strings.TrimSpace(in.Ship), resolved.HullName) {
				return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: ship %q doesn't match shipItemId %d, which is a %s", in.Ship, in.ShipItemID, resolved.HullName)
			}
			if in.HoldM3 <= 0 {
				_, f, err := p.ships().Hold(ctx, resolved, int32(in.PilotID))
				if err != nil {
					return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
				}
				in.HoldM3 = f.ShipAttr(sde.AttrCapacity)
			}
		}
		if in.HoldM3 <= 0 || in.Ship == "" {
			return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: give ship and holdM3, or shipItemId for neat to work them out")
		}
		ids, err := sdeStore.TypesByName(ctx, p.ua(), []string{in.Ship})
		if err != nil {
			return nil, config.HaulProfile{}, err
		}
		ship, ok := ids[in.Ship]
		if !ok {
			return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: unknown ship %q", in.Ship)
		}
		prefs, err := p.ResolvePrefs(ctx, in.Prefs)
		if err != nil {
			return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
		}
		prof := config.HaulProfile{Name: strings.TrimSpace(in.Name), ShipTypeID: ship, ShipName: p.typeName(ctx, ship), PilotID: in.PilotID, HoldM3: in.HoldM3, Prefs: prefs}
		if _, err := store.Update(func(cfg *config.Config) error {
			if c, ok := cfg.Character(int32(in.PilotID)); ok {
				prof.PilotName = c.Name
			}
			if old, ok := cfg.HaulProfile(prof.Name); ok {
				prof.Name, prof.Notes = old.Name, old.Notes
			}
			if in.Notes != nil {
				prof.Notes = strings.TrimSpace(*in.Notes)
			}
			pin := func(systems []string, named, suffix string) (string, error) {
				if len(systems) > 0 && named != "" {
					return "", fmt.Errorf("give %s systems or a saved %s route by name, not both", suffix, suffix)
				}
				if len(systems) > 0 {
					r, err := p.NamedRoute(ctx, prof.Name+" "+suffix, systems)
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
					return "", fmt.Errorf("no saved route named %q; save it with save_route first", named)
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
			return nil, config.HaulProfile{}, err
		}
		return nil, prof, nil
	}
}

type ListHaulProfilesOutput struct {
	Profiles []config.HaulProfile `json:"profiles"`
}

// AddListHaulProfiles registers list_haul_profiles.
func AddListHaulProfiles(s *mcpsdk.Server, store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_haul_profiles",
		Description: "List saved haul profiles.",
	}, listHaulProfilesHandler(store))
}

// AddDeleteHaulProfile registers delete_haul_profile.
func AddDeleteHaulProfile(s *mcpsdk.Server, store configUpdater) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "delete_haul_profile",
		Description: "Delete a saved haul profile from neat's local config.",
	}, deleteProfileHandler(store, (*config.Config).DeleteHaulProfile))
}

func listHaulProfilesHandler(store configLoader) mcpsdk.ToolHandlerFor[struct{}, ListHaulProfilesOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, ListHaulProfilesOutput, error) {
		cfg, err := store.Load()
		if err != nil {
			return nil, ListHaulProfilesOutput{}, err
		}
		return nil, ListHaulProfilesOutput{Profiles: cfg.HaulProfiles}, nil
	}
}

// --- hauling ---

type HaulItemInput struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Dest     string `json:"dest,omitempty" jsonschema:"drop-off label, e.g. the facility profile name; default destination"`
}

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

type LoadView struct {
	cargo.Load
	ByHull     []HullShare `json:"byHull,omitempty" jsonschema:"how this load divides between the ships flying together"`
	CargoValue float64     `json:"cargoValue"`
	Multibuy   string      `json:"multibuy" jsonschema:"this load's cargo plus round-trip fuel, for the in-game Multibuy"`
}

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

// haulPlan routes a round trip and packs cargo for one ship.
func (p *planner) haulPlan(ctx context.Context, prof config.HaulProfile, hub config.HubProfile, from, to int64, items []cargo.Cargo, prices map[int64]float64) (PlanHaulOutput, error) {
	return p.haulPlanWith(ctx, []config.HaulProfile{prof}, hub, from, to, items, prices)
}

// haulPlanWith routes a round trip for the first profile's ship, checks
// every other ship can fly the same route, and packs cargo into loads that
// fill all their holds together.
func (p *planner) haulPlanWith(ctx context.Context, profs []config.HaulProfile, hub config.HubProfile, from, to int64, items []cargo.Cargo, prices map[int64]float64) (PlanHaulOutput, error) {
	var out PlanHaulOutput
	prof := profs[0]
	cfg, err := p.store.Load()
	if err != nil {
		return out, err
	}
	var pinnedOut, pinnedBack []int64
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
	pinnedOut = savedRoute(prof.OutboundRoute)
	pinnedBack = savedRoute(prof.ReturnRoute)
	outbound := route.PinnedRoute(pinnedOut, from, to)
	outR, g, req, err := route.PlanRoute(ctx, p.routeSources(), prof, from, to, outbound, nil)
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
	fb, err := p.typeBasics(ctx, []int64{req.Drive.FuelTypeID})
	if err != nil {
		return out, err
	}
	out.FuelName = fb[req.Drive.FuelTypeID].Name
	out.FuelM3PerTrip = float64(out.FuelPerTrip) * fb[req.Drive.FuelTypeID].Volume
	lines, err := p.quote(ctx, hub, []industry.TypeQty{{TypeID: req.Drive.FuelTypeID, Quantity: max(out.FuelPerTrip, 1)}}, nil)
	if err != nil {
		out.Notes = append(out.Notes, "fuel price unavailable, so fuel cost and freight are 0: "+err.Error())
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
		sb, err := p.typeBasics(ctx, ships)
		if err != nil {
			return out, err
		}
		out.Hulls = append(out.Hulls, HaulHullTrip{HaulProfile: prof.Name, Ship: sb[prof.ShipTypeID].Name, HoldM3: prof.HoldM3, FuelName: out.FuelName, FuelPerTrip: out.FuelPerTrip})
		groups = append(groups, sb[prof.ShipTypeID].GroupID)
		for _, other := range profs[1:] {
			o, _, oreq, err := route.PlanRoute(ctx, p.routeSources(), other, from, to, out.Route.Systems, nil)
			if err != nil {
				return out, fmt.Errorf("%s can't fly the same outbound route: %w", other.Name, err)
			}
			fuel := o.Routes[0].Fuel
			if out.ReturnRoute != nil {
				back := oreq
				back.From, back.To = to, from
				og, err := p.RouteGraph(ctx)
				if err != nil {
					return out, err
				}
				r, err := og.ValidateRoute(back, out.ReturnRoute.Systems)
				if err != nil {
					return out, fmt.Errorf("%s can't fly the same return route: %w", other.Name, err)
				}
				fuel += r.Fuel
			}
			ob, err := p.typeBasics(ctx, []int64{oreq.Drive.FuelTypeID})
			if err != nil {
				return out, err
			}
			fname := ob[oreq.Drive.FuelTypeID].Name
			out.Hulls = append(out.Hulls, HaulHullTrip{HaulProfile: other.Name, Ship: sb[other.ShipTypeID].Name, HoldM3: other.HoldM3, FuelName: fname, FuelPerTrip: fuel})
			out.FuelM3PerTrip += float64(fuel) * ob[oreq.Drive.FuelTypeID].Volume
			out.Notes = append(out.Notes, prefixNotes(other.Name, o.Notes)...)
			if l, err := p.quote(ctx, hub, []industry.TypeQty{{TypeID: oreq.Drive.FuelTypeID, Quantity: max(fuel, 1)}}, nil); err != nil {
				out.Notes = append(out.Notes, fmt.Sprintf("%s's fuel price unavailable, so its fuel is left out of fuel cost and freight: %v", other.Name, err))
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
	return out, nil
}

// AddPlanHaul registers plan_haul. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddPlanHaul[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "plan_haul",
		Description: "Pack a cargo list into loads for a haul profile's hold, each an even slice with volume by drop-off, plus round-trip route, fuel per trip, and a Multibuy list per load including fuel. With more haul profiles in with, several ships fly the trip together: their holds add up, each load is divided between them, each must manage the same route (or the call says which can't), and the result gives the cyno types they can all share.",
	}, planHaulHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func planHaulHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[PlanHaulInput, PlanHaulOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in PlanHaulInput) (*mcpsdk.CallToolResult, PlanHaulOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		cfg, err := store.Load()
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		prof, ok := cfg.HaulProfile(in.HaulProfile)
		if !ok {
			return nil, PlanHaulOutput{}, fmt.Errorf("no haul profile named %q", in.HaulProfile)
		}
		profs := []config.HaulProfile{prof}
		pilots := map[int64]string{prof.PilotID: prof.Name}
		for _, n := range in.With {
			o, ok := cfg.HaulProfile(n)
			if !ok {
				return nil, PlanHaulOutput{}, fmt.Errorf("no haul profile named %q", n)
			}
			if other, dup := pilots[o.PilotID]; dup {
				return nil, PlanHaulOutput{}, fmt.Errorf("haul profiles %q and %q have the same pilot, who can't fly two ships at once", other, o.Name)
			}
			pilots[o.PilotID] = o.Name
			profs = append(profs, o)
		}
		hub, err := p.hub(in.Hub)
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		ends, err := p.SystemIDs(ctx, []string{in.From, in.To})
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		var items []trade.ItemInput
		for _, it := range in.Items {
			items = append(items, trade.ItemInput{Name: it.Name, Quantity: it.Quantity})
		}
		tq, err := p.resolveItems(ctx, items)
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		lines, err := p.quote(ctx, hub, tq, nil)
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		prices := map[int64]float64{}
		var loadItems []cargo.Cargo
		for i, l := range lines {
			prices[l.TypeID] = l.Average
			b, err := p.typeBasics(ctx, []int64{l.TypeID})
			if err != nil {
				return nil, PlanHaulOutput{}, err
			}
			dest := in.Items[i].Dest
			if dest == "" {
				dest = in.To
			}
			loadItems = append(loadItems, cargo.Cargo{TypeID: l.TypeID, Name: l.Name, Quantity: l.Quantity, UnitM3: b[l.TypeID].Volume, Portion: portionFor(b[l.TypeID]), Dest: dest})
		}
		out, err := p.haulPlanWith(ctx, profs, hub, ends[0], ends[1], loadItems, prices)
		return nil, out, err
	}
}

// portionFor keeps ore in whole reprocessing portions.
func portionFor(b sde.TypeBasic) int64 {
	if b.CategoryID == 25 && b.PortionSize > 1 {
		return b.PortionSize
	}
	return 1
}
