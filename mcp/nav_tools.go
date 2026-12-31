package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contact"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// cargoFuelBayAttr is a hull's fuel bay capacity (specialFuelBayCapacity).
const cargoFuelBayAttr int64 = 1549

// Jump skill type IDs (verified against the SDE 2026-11-18).
const (
	skillJumpDriveCalibration int64 = 21611
	skillJumpFuelConservation int64 = 21610
	skillJumpFreighters       int64 = 29029
)

// jumpDrive reads a hull's jump drive from SDE dogma.
func (p *planner) jumpDrive(ctx context.Context, shipTypeID int64) (nav.JumpDrive, error) {
	attrs, err := p.sde.TypeAttributes(ctx, p.ua(), shipTypeID)
	if err != nil {
		return nav.JumpDrive{}, err
	}
	return nav.JumpDrive{
		ShipTypeID: shipTypeID, ShipName: p.typeName(ctx, shipTypeID),
		BaseRangeLY: attrs[sde.AttrJumpDriveRange], FuelPerLY: attrs[sde.AttrJumpDriveConsumption],
		FuelTypeID: int64(attrs[sde.AttrJumpDriveConsumptionType]), SkillBonusPerLevel: attrs[sde.AttrJumpFreighterFuelBonus],
		FatigueMultiplier: attrs[sde.AttrJumpFatigueMultiplier],
	}, nil
}

func (p *planner) routeGraph(ctx context.Context) (*nav.RouteGraph, error) {
	if p.graph != nil {
		return p.graph, nil
	}
	sys, err := p.sde.RoutingSystems(ctx, p.ua())
	if err != nil {
		return nil, err
	}
	gates, err := p.sde.StargateConnections(ctx, p.ua())
	if err != nil {
		return nil, err
	}
	rs := make([]nav.RouteSystem, len(sys))
	for i, s := range sys {
		rs[i] = nav.RouteSystem{ID: s.ID, Name: s.Name, ConstellationID: s.ConstellationID, RegionID: s.RegionID, RegionName: s.RegionName,
			Security: s.Security, Pos: nav.Position{X: s.X, Y: s.Y, Z: s.Z}, HasNPCStation: s.HasNPCStation}
	}
	p.graph = nav.NewRouteGraph(rs, gates)
	return p.graph, nil
}

// routePrefs resolves saved preferences into system sets, fetching
// sovereignty, contacts, incursions and recent kills only when needed.
func (p *planner) routePrefs(ctx context.Context, pilotID int32, prefs config.RoutePrefs) (nav.RoutePrefs, []string, error) {
	set := func(ids []int64) map[int64]bool {
		m := map[int64]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	out := nav.RoutePrefs{
		AvoidSystems: set(prefs.AvoidSystems), AvoidConstellations: set(prefs.AvoidConstellations), AvoidRegions: set(prefs.AvoidRegions),
		Midpoints: set(prefs.Midpoints), MidpointsRequired: prefs.MidpointsRequired, PreferStationSystems: prefs.PreferStationSystems,
		AvoidIncursions: prefs.AvoidIncursions, Optimize: prefs.Optimize, MaxGates: prefs.MaxGates, MaxRecentKills: prefs.MaxRecentKills,
		AvoidSovSystems: map[int64]bool{}, PreferSovSystems: map[int64]bool{},
	}
	var notes []string
	avoidAlliances := set(prefs.AvoidAlliances)
	preferAlliances := set(prefs.PreferAlliances)
	if prefs.AvoidBadStanding {
		hostile, err := p.badStandingAlliances(ctx, pilotID)
		if err != nil {
			notes = append(notes, "couldn't read every contact list, so some bad-standing sovereignty may not be avoided: "+err.Error())
		}
		for id := range hostile {
			avoidAlliances[id] = true
		}
	}
	if len(avoidAlliances) > 0 || len(preferAlliances) > 0 {
		sov, err := p.openPublicESI().SovereigntySystems(ctx)
		if err != nil {
			return out, notes, fmt.Errorf("sovereignty map: %w", err)
		}
		for _, s := range sov {
			if s.Claim.Alliance == nil || s.Claim.Alliance.Alliance == nil {
				continue
			}
			a := s.Claim.Alliance.Alliance.AllianceId
			if avoidAlliances[a] {
				out.AvoidSovSystems[s.SolarSystemId] = true
			}
			if preferAlliances[a] {
				out.PreferSovSystems[s.SolarSystemId] = true
			}
		}
	}
	if prefs.AvoidIncursions {
		inc, err := p.openPublicESI().Incursions(ctx)
		if err != nil {
			return out, notes, fmt.Errorf("incursions: %w", err)
		}
		out.IncursionSystems = map[int64]bool{}
		for _, i := range inc {
			for _, s := range i.InfestedSolarSystems {
				out.IncursionSystems[s] = true
			}
		}
	}
	kills, err := universe.ListSystemKills(ctx, p.openPublicESI())
	if err != nil {
		notes = append(notes, "recent kills unavailable: "+err.Error())
	} else {
		out.RecentKills = map[int64]int{}
		for _, k := range kills {
			out.RecentKills[k.SystemID] = int(k.ShipKills + k.PodKills)
		}
	}
	return out, notes, nil
}

// badStandingAlliances returns alliances the pilot, their corporation or
// their alliance have set below zero standing. With an error it still returns
// those from the lists it could read.
func (p *planner) badStandingAlliances(ctx context.Context, pilotID int32) (map[int64]bool, error) {
	out := map[int64]bool{}
	add := func(cs []contact.Contact) {
		for _, c := range cs {
			if c.ContactType == "alliance" && c.Standing < 0 {
				out[c.ContactID] = true
			}
		}
	}
	client, err := p.esi(ctx, pilotID)
	if err != nil {
		return out, fmt.Errorf("character contacts: %w", err)
	}
	mine, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
		return contact.ListCharacter(ctx, client, page)
	})
	if err != nil {
		return out, fmt.Errorf("character contacts: %w", err)
	}
	add(mine)
	aff, err := character.Affiliations(ctx, p.openPublicESI(), []int64{int64(pilotID)})
	if err != nil {
		return out, fmt.Errorf("corporation and alliance contacts: %w", err)
	}
	if len(aff) == 0 {
		return out, fmt.Errorf("corporation and alliance contacts: ESI returned no affiliation for character %d", pilotID)
	}
	var errs []error
	corp, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
		return contact.ListCorporation(ctx, client, aff[0].CorporationID, page)
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("corporation contacts: %w", err))
	}
	add(corp)
	if aff[0].AllianceID != nil {
		al, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
			return contact.ListAlliance(ctx, client, *aff[0].AllianceID, page)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("alliance contacts: %w", err))
		}
		add(al)
	}
	return out, errors.Join(errs...)
}

type RoutePrefsInput struct {
	AvoidSystems         []string `json:"avoidSystems,omitempty" jsonschema:"system names to never stop in or pass through"`
	AvoidConstellations  []string `json:"avoidConstellations,omitempty"`
	AvoidRegions         []string `json:"avoidRegions,omitempty"`
	AvoidAlliances       []int64  `json:"avoidAlliances,omitempty" jsonschema:"alliance IDs whose sovereignty to avoid"`
	AvoidBadStanding     bool     `json:"avoidBadStanding,omitempty" jsonschema:"avoid sovereignty of alliances the pilot, corp or alliance set below zero"`
	PreferAlliances      []int64  `json:"preferAlliances,omitempty" jsonschema:"alliance IDs whose sovereignty to prefer"`
	Midpoints            []string `json:"midpoints,omitempty" jsonschema:"systems where the pilot has docking, a cyno alt or a friendly POS"`
	MidpointsRequired    bool     `json:"midpointsRequired,omitempty" jsonschema:"only land on these midpoints"`
	PreferStationSystems bool     `json:"preferStationSystems,omitempty"`
	AvoidIncursions      bool     `json:"avoidIncursions,omitempty"`
	Optimize             string   `json:"optimize,omitempty" jsonschema:"fuel (default), jumps or fatigue"`
	MaxGates             *int     `json:"maxGates,omitempty" jsonschema:"the most gates the route may take: 0 means no gates at all; omit for no limit"`
	MaxRecentKills       int      `json:"maxRecentKills,omitempty" jsonschema:"skip gate systems with more ship and pod kills than this in the last hour"`
}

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
	OutboundRoute string          `json:"outboundRoute,omitempty" jsonschema:"pin a route already saved with save_route, by name, instead of giving outbound"`
	ReturnRoute   string          `json:"returnRoute,omitempty" jsonschema:"pin a saved route by name for the return trip, instead of giving return"`
	Prefs         RoutePrefsInput `json:"prefs"`
	Notes         *string         `json:"notes,omitempty" jsonschema:"what the user says about this profile; omit to keep the notes it has"`
}

func (p *planner) resolvePrefs(ctx context.Context, in RoutePrefsInput) (config.RoutePrefs, error) {
	out := config.RoutePrefs{AvoidAlliances: in.AvoidAlliances, AvoidBadStanding: in.AvoidBadStanding, PreferAlliances: in.PreferAlliances,
		MidpointsRequired: in.MidpointsRequired, PreferStationSystems: in.PreferStationSystems, AvoidIncursions: in.AvoidIncursions,
		Optimize: in.Optimize, MaxGates: in.MaxGates, MaxRecentKills: in.MaxRecentKills}
	switch in.Optimize {
	case "", nav.OptimizeFuel, nav.OptimizeJumps, nav.OptimizeFatigue:
	default:
		return out, fmt.Errorf("optimize must be fuel, jumps or fatigue, not %q", in.Optimize)
	}
	if in.MaxGates != nil && *in.MaxGates < 0 {
		return out, fmt.Errorf("maxGates must be 0 (no gates) or more, or omitted for no limit, not %d", *in.MaxGates)
	}
	var err error
	if out.AvoidSystems, err = p.systemIDs(ctx, in.AvoidSystems); err != nil {
		return out, err
	}
	if out.Midpoints, err = p.systemIDs(ctx, in.Midpoints); err != nil {
		return out, err
	}
	cons, regs := map[string]int64{}, map[string]int64{}
	for _, s := range p.systems {
		cons[strings.ToLower(s.ConstellationName)] = s.ConstellationID
		regs[strings.ToLower(s.RegionName)] = s.RegionID
	}
	for _, n := range in.AvoidConstellations {
		id, ok := cons[strings.ToLower(n)]
		if !ok {
			return out, fmt.Errorf("unknown constellation %q", n)
		}
		out.AvoidConstellations = append(out.AvoidConstellations, id)
	}
	for _, n := range in.AvoidRegions {
		id, ok := regs[strings.ToLower(n)]
		if !ok {
			return out, fmt.Errorf("unknown region %q", n)
		}
		out.AvoidRegions = append(out.AvoidRegions, id)
	}
	return out, nil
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
			resolved, err := p.resolveShip(ctx, ShipSpec{ShipItemID: in.ShipItemID, OwnerID: in.ShipOwnerID}, int32(in.PilotID))
			if err != nil {
				return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: %w", err)
			}
			if in.Ship == "" {
				in.Ship = resolved.hullName
			} else if !strings.EqualFold(strings.TrimSpace(in.Ship), resolved.hullName) {
				return nil, config.HaulProfile{}, fmt.Errorf("save haul profile: ship %q doesn't match shipItemId %d, which is a %s", in.Ship, in.ShipItemID, resolved.hullName)
			}
			if in.HoldM3 <= 0 {
				_, f, err := p.shipHold(ctx, resolved, int32(in.PilotID))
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
		prefs, err := p.resolvePrefs(ctx, in.Prefs)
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
					r, err := p.namedRoute(ctx, prof.Name+" "+suffix, systems)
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

// --- routing ---

type PlanJumpRouteInput struct {
	HaulProfile string           `json:"haulProfile" jsonschema:"haul profile name (ship, pilot and saved preferences)"`
	From        string           `json:"from" jsonschema:"origin system name"`
	To          string           `json:"to" jsonschema:"destination system name"`
	Waypoints   []string         `json:"waypoints,omitempty" jsonschema:"validate and cost this exact route instead of searching (system names, origin to destination)"`
	Route       string           `json:"route,omitempty" jsonschema:"validate and cost a route saved with save_route, by name, instead of giving waypoints"`
	Prefs       *RoutePrefsInput `json:"prefs,omitempty" jsonschema:"override the profile's saved preferences for this call"`
}

type PlanJumpRouteOutput struct {
	Ship      string      `json:"ship"`
	RangeLY   float64     `json:"rangeLy"`
	FuelPerLY float64     `json:"fuelPerLy"`
	FuelName  string      `json:"fuelName"`
	FuelPrice float64     `json:"fuelPrice"`
	Routes    []nav.Route `json:"routes"`
	// Checks lines up with Routes: what each route's landings mean for this
	// hull and its cyno lighter, and whether its fuel fits the fuel bay.
	Checks     []RouteChecks  `json:"checks"`
	CynoTypes  []string       `json:"cynoTypes" jsonschema:"cyno types this hull can jump to"`
	Suggestion nav.DotlanLink `json:"dotlanSuggestion"`
	Notes      []string       `json:"notes,omitempty"`
}

// RouteChecks is what one route means for the hull and its lighter.
type RouteChecks struct {
	Landings []nav.LandingCheck `json:"landings"`
	Fuel     nav.FuelCheck      `json:"fuel"`
}

// structurePlaces lists the saved structures as places a hull might dock.
func structurePlaces(cfg config.Config) []nav.Place {
	var out []nav.Place
	for _, s := range cfg.Structures {
		if s.System == nil || s.Type == nil {
			continue
		}
		out = append(out, nav.Place{SystemID: s.System.ID, Name: s.Name, TypeName: s.Type.Name})
	}
	return out
}

func (p *planner) planRoute(ctx context.Context, prof config.HaulProfile, from, to int64, pinned []int64, prefOverride *config.RoutePrefs) (PlanJumpRouteOutput, *nav.RouteGraph, nav.RouteRequest, error) {
	drive, err := p.jumpDrive(ctx, prof.ShipTypeID)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	s, err := p.skills(ctx, int32(prof.PilotID))
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	saved := prof.Prefs
	if prefOverride != nil {
		saved = *prefOverride
	}
	prefs, notes, err := p.routePrefs(ctx, int32(prof.PilotID), saved)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	g, err := p.routeGraph(ctx)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	b, err := p.typeBasics(ctx, []int64{prof.ShipTypeID, drive.FuelTypeID})
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	attrs, err := p.sde.TypeAttributes(ctx, p.ua(), prof.ShipTypeID)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	req := nav.RouteRequest{From: from, To: to, Drive: drive, Prefs: prefs, CanUseHighsec: attrs[nav.AttrDisallowInHighSec] == 0,
		Skills: nav.JumpSkills{JumpDriveCalibration: s[skillJumpDriveCalibration], JumpFuelConservation: s[skillJumpFuelConservation], JumpFreighters: s[skillJumpFreighters]}}
	out := PlanJumpRouteOutput{Ship: drive.ShipName, RangeLY: nav.JumpRange(drive, req.Skills), FuelPerLY: nav.FuelPerLY(drive, req.Skills), FuelName: b[drive.FuelTypeID].Name, Notes: notes}
	if len(pinned) > 0 {
		rt, err := g.ValidateRoute(req, pinned)
		if err != nil {
			return out, g, req, err
		}
		out.Routes = []nav.Route{rt}
	} else {
		if out.Routes, err = g.PlanRoutes(req); err != nil {
			return out, g, req, err
		}
	}
	// With required midpoints, dotlan gets the midpoints the best route
	// actually lands on, in order; it has no "only land here" option.
	wps := []int64{from}
	if prefs.MidpointsRequired && len(out.Routes) > 0 {
		for _, l := range out.Routes[0].Legs {
			if l.Kind == "jump" && l.To != to && prefs.Midpoints[l.To] {
				wps = append(wps, l.To)
			}
		}
	}
	out.Suggestion = g.Suggestion(req, append(wps, to))
	cfg, err := p.store.Load()
	if err != nil {
		return out, g, req, err
	}
	group := b[prof.ShipTypeID].GroupID
	out.CynoTypes = nav.CynoTypesFor(group)
	places := structurePlaces(cfg)
	for _, rt := range out.Routes {
		out.Checks = append(out.Checks, RouteChecks{
			Landings: nav.CheckLandings(g, rt, group, places),
			Fuel:     nav.FuelFit(rt.Fuel, attrs[cargoFuelBayAttr], b[drive.FuelTypeID].Volume),
		})
	}
	return out, g, req, nil
}

// AddPlanJumpRoute registers plan_jump_route. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddPlanJumpRoute[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "plan_jump_route",
		Description: "Plan jump and gate routes between two systems for a haul profile's ship and pilot, applying their routing preferences, or validate and cost a given route; per leg light years, fuel and fatigue, and dotlan links that display each route. Each route also comes with checks worked out for the hull: the cyno types it can jump to, where it can dock at each landing (NPC stations it may use and saved structures it fits, flagging landings with nowhere to dock), how many gates a single cyno lighter travels between landings, and whether the route's fuel fits the fuel bay. Highsec entry comes from the hull's own data.",
	}, planJumpRouteHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func planJumpRouteHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[PlanJumpRouteInput, PlanJumpRouteOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in PlanJumpRouteInput) (*mcpsdk.CallToolResult, PlanJumpRouteOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		cfg, err := store.Load()
		if err != nil {
			return nil, PlanJumpRouteOutput{}, err
		}
		prof, ok := cfg.HaulProfile(in.HaulProfile)
		if !ok {
			return nil, PlanJumpRouteOutput{}, fmt.Errorf("no haul profile named %q", in.HaulProfile)
		}
		ends, err := p.systemIDs(ctx, []string{in.From, in.To})
		if err != nil {
			return nil, PlanJumpRouteOutput{}, err
		}
		pinned, err := p.systemIDs(ctx, in.Waypoints)
		if err != nil {
			return nil, PlanJumpRouteOutput{}, err
		}
		if in.Route != "" {
			if len(in.Waypoints) > 0 {
				return nil, PlanJumpRouteOutput{}, fmt.Errorf("plan jump route: give waypoints or route, not both")
			}
			r, ok := cfg.Route(in.Route)
			if !ok {
				return nil, PlanJumpRouteOutput{}, fmt.Errorf("no saved route named %q", in.Route)
			}
			pinned = r.SystemIDs()
		}
		var override *config.RoutePrefs
		if in.Prefs != nil {
			rp, err := p.resolvePrefs(ctx, *in.Prefs)
			if err != nil {
				return nil, PlanJumpRouteOutput{}, err
			}
			override = &rp
		}
		out, _, req, err := p.planRoute(ctx, prof, ends[0], ends[1], pinned, override)
		if err != nil {
			return nil, out, err
		}
		hub, err := p.hub("")
		if err != nil {
			return nil, out, err
		}
		lines, err := p.quote(ctx, hub, []industry.TypeQty{{TypeID: req.Drive.FuelTypeID, Quantity: max(out.Routes[0].Fuel, 1)}}, nil)
		if err != nil {
			out.Notes = append(out.Notes, "fuel price unavailable: "+err.Error())
		} else if len(lines) == 1 {
			out.FuelPrice = lines[0].Average
		}
		return nil, out, nil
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
	outbound := pinnedRoute(pinnedOut, from, to)
	outR, g, req, err := p.planRoute(ctx, prof, from, to, outbound, nil)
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
	pinnedReturn := pinnedRoute(pinnedBack, to, from)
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
			o, _, oreq, err := p.planRoute(ctx, other, from, to, out.Route.Systems, nil)
			if err != nil {
				return out, fmt.Errorf("%s can't fly the same outbound route: %w", other.Name, err)
			}
			fuel := o.Routes[0].Fuel
			if out.ReturnRoute != nil {
				back := oreq
				back.From, back.To = to, from
				og, err := p.routeGraph(ctx)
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
		ends, err := p.systemIDs(ctx, []string{in.From, in.To})
		if err != nil {
			return nil, PlanHaulOutput{}, err
		}
		var items []ItemInput
		for _, it := range in.Items {
			items = append(items, ItemInput{Name: it.Name, Quantity: it.Quantity})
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

// pinnedRoute returns a saved pinned route when it runs from → to, or nil so
// the caller searches for one instead.
func pinnedRoute(route []int64, from, to int64) []int64 {
	if len(route) >= 2 && route[0] == from && route[len(route)-1] == to {
		return route
	}
	return nil
}

// portionFor keeps ore in whole reprocessing portions.
func portionFor(b sde.TypeBasic) int64 {
	if b.CategoryID == 25 && b.PortionSize > 1 {
		return b.PortionSize
	}
	return 1
}

// namedRoute builds a saved route from system names, in order.
func (p *planner) namedRoute(ctx context.Context, name string, systems []string) (config.Route, error) {
	ids, err := p.systemIDs(ctx, systems)
	if err != nil {
		return config.Route{}, err
	}
	if len(ids) < 2 {
		return config.Route{}, fmt.Errorf("route %q needs at least two systems", name)
	}
	r := config.Route{Name: strings.TrimSpace(name)}
	for _, id := range ids {
		r.Waypoints = append(r.Waypoints, config.RouteWaypoint{ID: id, Name: p.systems[id].Name})
	}
	return r, nil
}

// --- saved routes ---

// SaveRouteInput is save_route's input.
type SaveRouteInput struct {
	Name      string   `json:"name" jsonschema:"a name for the route, such as '6RCQ-V to Jita'"`
	Systems   []string `json:"systems" jsonschema:"the route's systems in order, origin to destination, as system names: every system a jump lands in, plus any gate path"`
	ShipClass string   `json:"shipClass,omitempty" jsonschema:"the kind of ship it's planned for, such as jump_freighter"`
	Notes     *string  `json:"notes,omitempty" jsonschema:"why the route goes this way, in the user's words; omit to keep the notes it has"`
}

// SaveRouteOutput is the saved route and every value the save changed.
type SaveRouteOutput struct {
	Route   config.Route    `json:"route"`
	Changes []config.Change `json:"changes"`
}

// AddSaveRoute registers save_route. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddSaveRoute[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "save_route",
		Description: "Save (or replace) a named jump route: its systems in order, the kind of ship it's for, and the user's notes on why it goes that way. Check list_routes before planning a route between the same places, since a saved route usually reflects choices the user made on purpose. plan_jump_route costs a saved route by name, and haul profiles pin saved routes for their regular runs. Returns every value it changed. Writes to ~/.neat/routes.yaml only.",
	}, saveRouteHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func saveRouteHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[SaveRouteInput, SaveRouteOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in SaveRouteInput) (*mcpsdk.CallToolResult, SaveRouteOutput, error) {
		if strings.TrimSpace(in.Name) == "" {
			return nil, SaveRouteOutput{}, fmt.Errorf("save route: name is required")
		}
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		r, err := p.namedRoute(ctx, in.Name, in.Systems)
		if err != nil {
			return nil, SaveRouteOutput{}, fmt.Errorf("save route: %w", err)
		}
		r.ShipClass = strings.TrimSpace(in.ShipClass)
		changes, err := store.Update(func(cfg *config.Config) error {
			if old, ok := cfg.Route(r.Name); ok {
				r.Name, r.Notes = old.Name, old.Notes
				if r.ShipClass == "" {
					r.ShipClass = old.ShipClass
				}
			}
			if in.Notes != nil {
				r.Notes = strings.TrimSpace(*in.Notes)
			}
			cfg.UpsertRoute(r)
			return nil
		})
		if err != nil {
			return nil, SaveRouteOutput{}, err
		}
		if changes == nil {
			changes = []config.Change{}
		}
		return nil, SaveRouteOutput{Route: r, Changes: changes}, nil
	}
}

// ListRoutesOutput is list_routes' result.
type ListRoutesOutput struct {
	Routes []config.Route `json:"routes"`
}

// AddListRoutes registers list_routes.
func AddListRoutes(s *mcpsdk.Server, store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_routes",
		Description: "List saved jump routes with their systems, ship class and the user's notes. Check it before planning a route between the same places.",
	}, listRoutesHandler(store))
}

// AddDeleteRoute registers delete_route.
func AddDeleteRoute(s *mcpsdk.Server, store configUpdater) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "delete_route",
		Description: "Delete a saved jump route from ~/.neat/routes.yaml.",
	}, deleteProfileHandler(store, (*config.Config).DeleteRoute))
}

func listRoutesHandler(store configLoader) mcpsdk.ToolHandlerFor[struct{}, ListRoutesOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, ListRoutesOutput, error) {
		cfg, err := store.Load()
		if err != nil {
			return nil, ListRoutesOutput{}, err
		}
		out := ListRoutesOutput{Routes: cfg.Routes}
		if out.Routes == nil {
			out.Routes = []config.Route{}
		}
		return nil, out, nil
	}
}
