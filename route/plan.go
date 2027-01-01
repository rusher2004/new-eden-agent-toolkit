package route

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// PlanJumpRouteInput is plan_jump_route's input.
type PlanJumpRouteInput struct {
	HaulProfile string           `json:"haulProfile" jsonschema:"haul profile name (ship, pilot and saved preferences)"`
	From        string           `json:"from" jsonschema:"origin system name"`
	To          string           `json:"to" jsonschema:"destination system name"`
	Waypoints   []string         `json:"waypoints,omitempty" jsonschema:"validate and cost this exact route instead of searching (system names, origin to destination)"`
	Route       string           `json:"route,omitempty" jsonschema:"validate and cost a route saved with {{op save_route}}, by name, instead of giving waypoints"`
	Prefs       *RoutePrefsInput `json:"prefs,omitempty" jsonschema:"override the profile's saved preferences for this call"`
}

// PlanJumpRouteOutput is the routes found, or the one costed, and what each
// means for the ship.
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

// PlanJump plans routes for a haul profile, or checks and costs the one given
// as waypoints or by a saved route's name, and prices the first route's fuel
// at the default trade hub.
func (s *Service) PlanJump(ctx context.Context, in PlanJumpRouteInput) (PlanJumpRouteOutput, error) {
	routing := NewRouting(s.userAgent, s.sde)
	cfg, err := s.store.Load()
	if err != nil {
		return PlanJumpRouteOutput{}, err
	}
	prof, ok := cfg.HaulProfile(in.HaulProfile)
	if !ok {
		return PlanJumpRouteOutput{}, operation.BadInput(fmt.Errorf("no haul profile named %q", in.HaulProfile))
	}
	ends, err := routing.SystemIDs(ctx, []string{in.From, in.To})
	if err != nil {
		return PlanJumpRouteOutput{}, err
	}
	pinned, err := routing.SystemIDs(ctx, in.Waypoints)
	if err != nil {
		return PlanJumpRouteOutput{}, err
	}
	if in.Route != "" {
		if len(in.Waypoints) > 0 {
			return PlanJumpRouteOutput{}, operation.BadInput(fmt.Errorf("plan jump route: give waypoints or route, not both"))
		}
		r, ok := cfg.Route(in.Route)
		if !ok {
			return PlanJumpRouteOutput{}, operation.BadInput(fmt.Errorf("no saved route named %q", in.Route))
		}
		pinned = r.SystemIDs()
	}
	var override *config.RoutePrefs
	if in.Prefs != nil {
		rp, err := routing.ResolvePrefs(ctx, *in.Prefs)
		if err != nil {
			return PlanJumpRouteOutput{}, err
		}
		override = &rp
	}
	out, _, req, err := PlanRoute(ctx, s.sources(routing), prof, ends[0], ends[1], pinned, override)
	if err != nil {
		return out, err
	}
	pricer := trade.NewPricer(s.userAgent, s.open, s.openPublic, s.store, s.sde)
	hub, err := pricer.Hub("")
	if err != nil {
		return out, err
	}
	lines, err := pricer.Quote(ctx, hub, []trade.Item{{TypeID: req.Drive.FuelTypeID, Quantity: max(out.Routes[0].Fuel, 1)}}, nil)
	if err != nil {
		out.Notes = append(out.Notes, "fuel price unavailable: "+err.Error())
	} else if len(lines) == 1 {
		out.FuelPrice = lines[0].Average
	}
	return out, nil
}

// StructurePlaces lists the saved structures as places a hull might dock.
func StructurePlaces(cfg config.Config) []nav.Place {
	var out []nav.Place
	for _, s := range cfg.Structures {
		if s.System == nil || s.Type == nil {
			continue
		}
		out = append(out, nav.Place{SystemID: s.System.ID, Name: s.Name, TypeName: s.Type.Name})
	}
	return out
}

// Sources is what PlanRoute reads through. The caller makes it for one call
// of its own and fills the functions from that call's memos, so planning
// several routes (a haul's ships and both its directions) reads each pilot's
// skills once.
type Sources struct {
	UserAgent string
	Routing   *Routing
	SDE       hullSDE
	Public    conditionsESI
	// Config holds the saved structures a hull might dock at.
	Config loader
	// Skills returns a logged-in character's active skill levels.
	Skills func(ctx context.Context, characterID int32) (map[int64]int, error)
	// TypeBasics returns basic type data by type ID.
	TypeBasics func(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error)
	// BadStanding returns the alliances a pilot avoids for bad standing, with
	// those it could read even when it returns an error
	// (BadStandingAlliances).
	BadStanding func(ctx context.Context, pilotID int32) (map[int64]bool, error)
}

// hullSDE is the SDE calls PlanRoute reads a hull with.
type hullSDE interface {
	TypeAttributes(ctx context.Context, userAgent string, typeID int64) (map[int64]float64, error)
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
}

// conditionsESI is the public ESI calls PlanRoute reads the state of space
// with: sovereignty, incursions and recent kills.
type conditionsESI interface {
	SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
	Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
	UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
}

// PlanRoute plans routes for a haul profile's ship and pilot, or checks and
// costs the pinned one when it is given, and works out what each route means
// for the hull. prefOverride replaces the profile's saved preferences. It also
// returns the graph and the request, for planning the way back.
func PlanRoute(ctx context.Context, src Sources, prof config.HaulProfile, from, to int64, pinned []int64, prefOverride *config.RoutePrefs) (PlanJumpRouteOutput, *nav.RouteGraph, nav.RouteRequest, error) {
	drive, err := ship.JumpDrive(ctx, src.SDE, src.UserAgent, prof.ShipTypeID)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	s, err := src.Skills(ctx, int32(prof.PilotID))
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	saved := prof.Prefs
	if prefOverride != nil {
		saved = *prefOverride
	}
	prefs, notes, err := routePrefs(ctx, src, int32(prof.PilotID), saved)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	g, err := src.Routing.RouteGraph(ctx)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	b, err := src.TypeBasics(ctx, []int64{prof.ShipTypeID, drive.FuelTypeID})
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	attrs, err := src.SDE.TypeAttributes(ctx, src.UserAgent, prof.ShipTypeID)
	if err != nil {
		return PlanJumpRouteOutput{}, nil, nav.RouteRequest{}, err
	}
	req := nav.RouteRequest{From: from, To: to, Drive: drive, Prefs: prefs, CanUseHighsec: attrs[nav.AttrDisallowInHighSec] == 0,
		Skills: nav.JumpSkills{JumpDriveCalibration: s[ship.SkillJumpDriveCalibration], JumpFuelConservation: s[ship.SkillJumpFuelConservation], JumpFreighters: s[ship.SkillJumpFreighters]}}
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
	cfg, err := src.Config.Load()
	if err != nil {
		return out, g, req, err
	}
	group := b[prof.ShipTypeID].GroupID
	out.CynoTypes = nav.CynoTypesFor(group)
	places := StructurePlaces(cfg)
	for _, rt := range out.Routes {
		out.Checks = append(out.Checks, RouteChecks{
			Landings: nav.CheckLandings(g, rt, group, places),
			Fuel:     nav.FuelFit(rt.Fuel, attrs[ship.CargoFuelBayAttr], b[drive.FuelTypeID].Volume),
		})
	}
	return out, g, req, nil
}

// PinnedRoute returns a saved pinned route when it runs from → to, or nil so
// the caller searches for one instead.
func PinnedRoute(route []int64, from, to int64) []int64 {
	if len(route) >= 2 && route[0] == from && route[len(route)-1] == to {
		return route
	}
	return nil
}

// sources is what PlanRoute reads through for one plan_jump_route run, which
// plans once, so nothing needs remembering between reads.
func (s *Service) sources(routing *Routing) Sources {
	public := s.openPublic()
	return Sources{
		UserAgent: s.userAgent, Routing: routing, SDE: s.sde, Public: public, Config: s.store,
		Skills: s.characterSkills,
		TypeBasics: func(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
			return s.sde.TypeBasics(ctx, s.userAgent, ids)
		},
		BadStanding: func(ctx context.Context, pilotID int32) (map[int64]bool, error) {
			return BadStandingAlliances(ctx, s.open, public, pilotID)
		},
	}
}

// characterSkills returns a logged-in character's active skill levels.
func (s *Service) characterSkills(ctx context.Context, characterID int32) (map[int64]int, error) {
	found, err := character.Known(s.store, characterID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("character %d: %w", characterID, character.ErrNotFound)
	}
	client, err := s.open(ctx, characterID)
	if err != nil {
		// The opener's error already names the character.
		return nil, fmt.Errorf("read skills: %w", err)
	}
	raw, _, _, err := skill.ListCharacter(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("skills of %d: %w", characterID, err)
	}
	levels := make(map[int64]int, len(raw))
	for _, sk := range raw {
		levels[sk.SkillID] = int(sk.ActiveSkillLevel)
	}
	return levels, nil
}
