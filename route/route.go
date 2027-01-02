// Package route answers questions about getting around New Eden: the route
// between two solar systems that ESI computes, jump and gate routes for a haul
// profile's ship and pilot, and the jump routes the user saved. It also holds
// what the haul and industry planners plan their trips with: Routing, PlanRoute
// and the routing preferences. Its operations are exposed by the MCP server and
// the CLI through operation.Operation.
package route

import (
	"context"
	"fmt"
	"strings"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// characterESI is the ESI calls Service makes as a logged-in character: the
// pilot's skills, the contacts bad standings come from, and a player
// structure's market when that is where fuel is priced.
type characterESI interface {
	contactsESI
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	affiliationsESI
	conditionsESI
	Route(ctx context.Context, originSystemID, destinationSystemID int64, avoidSystems []int64, connections []esiapi.RouteConnection, preference *string, securityPenalty *int64) ([]int64, error)
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

// loader is the config call the saved structures are read with.
type loader interface {
	Load() (config.Config, error)
}

// configStore is the config calls Service makes: reading haul profiles, saved
// routes, structures, hubs and the logged-in characters, and changing saved
// routes under the store's lock.
type configStore interface {
	loader
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// systemNames resolves system IDs to names for the additive *Name fields.
type systemNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
}

// staticSDE is the SDE calls Service makes.
type staticSDE interface {
	routingSDE
	hullSDE
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
}

// Service holds the route operations.
type Service struct {
	open       func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic func() publicESI
	store      configStore
	names      systemNames
	sde        staticSDE
	userAgent  string
}

// New returns a Service. open builds a character's ESI client and openPublic a
// public one, store holds the saved profiles and routes and the logged-in
// characters, names resolves system names and static is the SDE. It is generic
// so callers outside the package can pass concrete values without naming the
// unexported interfaces.
func New[C characterESI, P publicESI, L configStore, N systemNames, S staticSDE](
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
		operation.New("get_route",
			"Compute a route between two solar systems, optionally avoiding systems or adding extra connections (public data, no character required).",
			operation.Read, s.Get),
		operation.New("plan_jump_route",
			"Plan jump and gate routes between two systems for a haul profile's ship and pilot, applying their routing preferences, or validate and cost a given route; per leg light years, fuel and fatigue, and dotlan links that display each route. Each route also comes with checks worked out for the hull: the cyno types it can jump to, where it can dock at each landing (NPC stations it may use and saved structures it fits, flagging landings with nowhere to dock), how many gates a single cyno lighter travels between landings, and whether the route's fuel fits the fuel bay. Highsec entry comes from the hull's own data.",
			operation.Read, s.PlanJump),
		operation.New("list_routes",
			"List saved jump routes with their systems, ship class and the user's notes. Check it before planning a route between the same places.",
			operation.Read, s.ListSaved),
		operation.New("save_route",
			"Save (or replace) a named jump route: its systems in order, the kind of ship it's for, and the user's notes on why it goes that way. Check {{op list_routes}} before planning a route between the same places, since a saved route usually reflects choices the user made on purpose. {{op plan_jump_route}} costs a saved route by name, and haul profiles pin saved routes for their regular runs. Returns every value it changed. Writes to ~/.neat/routes.yaml only.",
			operation.Write, s.Save),
		operation.New("delete_route",
			"Delete a saved jump route from ~/.neat/routes.yaml.",
			operation.Write, s.Delete),
	}
}

// --- get_route (public) ---

// RouteConnectionInput is one extra one-way connection between two systems.
type RouteConnectionInput struct {
	From int64 `json:"from" jsonschema:"the origin system ID of this one-way connection"`
	To   int64 `json:"to" jsonschema:"the destination system ID of this one-way connection"`
}

// GetRouteInput is get_route's input.
type GetRouteInput struct {
	OriginSystemID      int64                  `json:"originSystemId" jsonschema:"the origin solar system ID"`
	DestinationSystemID int64                  `json:"destinationSystemId" jsonschema:"the destination solar system ID"`
	AvoidSystems        []int64                `json:"avoidSystems,omitempty" jsonschema:"solar system IDs to avoid; omit for no restriction"`
	Connections         []RouteConnectionInput `json:"connections,omitempty" jsonschema:"additional one-way connections (e.g. jump bridges) between systems; omit for none"`
	Preference          *string                `json:"preference,omitempty" jsonschema:"route preference: Shorter, Safer or LessSecure, spelled exactly so; omit for ESI's default (Shorter)"`
	SecurityPenalty     *int64                 `json:"securityPenalty,omitempty" jsonschema:"strictness of the security preference; omit for ESI's default"`
}

// GetRouteOutput is get_route's result.
type GetRouteOutput struct {
	OriginSystemID        int64    `json:"originSystemId"`
	OriginSystemName      string   `json:"originSystemName,omitempty"`
	DestinationSystemID   int64    `json:"destinationSystemId"`
	DestinationSystemName string   `json:"destinationSystemName,omitempty"`
	Route                 []int64  `json:"route"`
	RouteNames            []string `json:"routeNames,omitempty"`
}

// Get computes the route between two systems through ESI and names each system
// on it.
func (s *Service) Get(ctx context.Context, in GetRouteInput) (GetRouteOutput, error) {
	esiConnections := make([]esiapi.RouteConnection, len(in.Connections))
	for i, c := range in.Connections {
		esiConnections[i] = esiapi.RouteConnection{From: c.From, To: c.To}
	}
	route, err := s.openPublic().Route(ctx, in.OriginSystemID, in.DestinationSystemID, in.AvoidSystems, esiConnections, in.Preference, in.SecurityPenalty)
	if err != nil {
		return GetRouteOutput{}, fmt.Errorf("get route: %w", err)
	}

	// ESI's route response always includes origin/destination as its first/last elements, so
	// names already covers both -- no second lookup needed.
	names := s.names.SystemNames(ctx, route)
	routeNames := make([]string, len(route))
	var resolved bool
	for i, id := range route {
		if name, ok := names[id]; ok {
			routeNames[i] = name
			resolved = true
		}
	}
	if !resolved {
		routeNames = nil
	}

	return GetRouteOutput{
		OriginSystemID: in.OriginSystemID, OriginSystemName: names[in.OriginSystemID],
		DestinationSystemID: in.DestinationSystemID, DestinationSystemName: names[in.DestinationSystemID],
		Route: route, RouteNames: routeNames,
	}, nil
}

// --- solar systems and the stargate graph ---

// routingSDE is the SDE calls Routing makes.
type routingSDE interface {
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
	StargateConnections(ctx context.Context, userAgent string) ([][2]int64, error)
}

// Routing looks up solar systems and builds the stargate graph routes are
// planned on, reading each from the SDE once. It is made for one call; the
// trade hub operations and the haul and industry planners use it too, so
// everyone measures jumps on the same graph.
type Routing struct {
	userAgent string
	sde       routingSDE
	systems   map[int64]sde.RoutingSystem
	graph     *nav.RouteGraph
}

// NewRouting returns a Routing for one call.
func NewRouting[S routingSDE](userAgent string, sdeStore S) *Routing {
	return &Routing{userAgent: userAgent, sde: sdeStore}
}

// System returns the solar system with this ID.
func (r *Routing) System(ctx context.Context, id int64) (sde.RoutingSystem, error) {
	if r.systems == nil {
		all, err := r.sde.RoutingSystems(ctx, r.userAgent)
		if err != nil {
			return sde.RoutingSystem{}, err
		}
		r.systems = make(map[int64]sde.RoutingSystem, len(all))
		for _, s := range all {
			r.systems[s.ID] = s
		}
	}
	s, ok := r.systems[id]
	if !ok {
		return sde.RoutingSystem{}, fmt.Errorf("unknown solar system %d", id)
	}
	return s, nil
}

// SystemIDs resolves system names to IDs via the routing system list.
func (r *Routing) SystemIDs(ctx context.Context, names []string) ([]int64, error) {
	if _, err := r.System(ctx, 30000142); err != nil && r.systems == nil {
		return nil, err
	}
	byName := map[string]int64{}
	for id, s := range r.systems {
		byName[strings.ToLower(s.Name)] = id
	}
	out := make([]int64, 0, len(names))
	for _, n := range names {
		id, ok := byName[strings.ToLower(strings.TrimSpace(n))]
		if !ok {
			return nil, operation.BadInput(fmt.Errorf("unknown system %q", n))
		}
		out = append(out, id)
	}
	return out, nil
}

// RouteGraph returns the graph of every system and stargate.
func (r *Routing) RouteGraph(ctx context.Context) (*nav.RouteGraph, error) {
	if r.graph != nil {
		return r.graph, nil
	}
	sys, err := r.sde.RoutingSystems(ctx, r.userAgent)
	if err != nil {
		return nil, err
	}
	gates, err := r.sde.StargateConnections(ctx, r.userAgent)
	if err != nil {
		return nil, err
	}
	rs := make([]nav.RouteSystem, len(sys))
	for i, s := range sys {
		rs[i] = nav.RouteSystem{ID: s.ID, Name: s.Name, ConstellationID: s.ConstellationID, RegionID: s.RegionID, RegionName: s.RegionName,
			Security: s.Security, Pos: nav.Position{X: s.X, Y: s.Y, Z: s.Z}, HasNPCStation: s.HasNPCStation}
	}
	r.graph = nav.NewRouteGraph(rs, gates)
	return r.graph, nil
}

// NamedRoute builds a saved route from system names, in order.
func (r *Routing) NamedRoute(ctx context.Context, name string, systems []string) (config.Route, error) {
	ids, err := r.SystemIDs(ctx, systems)
	if err != nil {
		return config.Route{}, err
	}
	if len(ids) < 2 {
		return config.Route{}, operation.BadInput(fmt.Errorf("route %q needs at least two systems", name))
	}
	out := config.Route{Name: strings.TrimSpace(name)}
	for _, id := range ids {
		out.Waypoints = append(out.Waypoints, config.RouteWaypoint{ID: id, Name: r.systems[id].Name})
	}
	return out, nil
}

// --- saved routes ---

// ListRoutesInput is list_routes' input: none.
type ListRoutesInput struct{}

// ListRoutesOutput is the saved routes, in file order.
type ListRoutesOutput struct {
	Routes []config.Route `json:"routes"`
}

// ListSaved returns the saved routes.
func (s *Service) ListSaved(_ context.Context, _ ListRoutesInput) (ListRoutesOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ListRoutesOutput{}, err
	}
	out := ListRoutesOutput{Routes: cfg.Routes}
	if out.Routes == nil {
		out.Routes = []config.Route{}
	}
	return out, nil
}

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

// Save saves a route, or replaces the one with its name, which keeps its
// capitalization and whatever of its ship class and notes the input leaves
// out.
func (s *Service) Save(ctx context.Context, in SaveRouteInput) (SaveRouteOutput, error) {
	if strings.TrimSpace(in.Name) == "" {
		return SaveRouteOutput{}, operation.BadInput(fmt.Errorf("save route: name is required"))
	}
	r, err := NewRouting(s.userAgent, s.sde).NamedRoute(ctx, in.Name, in.Systems)
	if err != nil {
		return SaveRouteOutput{}, fmt.Errorf("save route: %w", err)
	}
	r.ShipClass = strings.TrimSpace(in.ShipClass)
	changes, err := s.store.Update(func(cfg *config.Config) error {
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
		return SaveRouteOutput{}, err
	}
	if changes == nil {
		changes = []config.Change{}
	}
	return SaveRouteOutput{Route: r, Changes: changes}, nil
}

// DeleteRouteInput is delete_route's input.
type DeleteRouteInput struct {
	Name string `json:"name" jsonschema:"the profile's name"`
}

// DeletedOutput names what was deleted.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// Delete deletes a saved route. It finds out whether the name exists inside
// the store's lock, so a missing one changes nothing.
func (s *Service) Delete(_ context.Context, in DeleteRouteInput) (DeletedOutput, error) {
	if _, err := s.store.Update(func(cfg *config.Config) error {
		return operation.BadInput(cfg.DeleteRoute(in.Name))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: in.Name}, nil
}
