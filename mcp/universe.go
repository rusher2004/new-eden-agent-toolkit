package mcp

import (
	"context"
	"fmt"
	"log/slog"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// Position is a shared 3D coordinate, reused by every celestial/geography detail tool below.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// --- list_universe_regions (public, no input) ---

type regionCache interface {
	Region(ctx context.Context, userAgent string, id int64) (sde.Region, bool, error)
	PutRegion(sde.Region) error
	RegionIDs(ctx context.Context, userAgent string) ([]int64, error)
}

// universeRegionsESI is the ESI calls list_universe_regions and get_universe_region make on an SDE cache miss.
type universeRegionsESI interface {
	UniverseRegions(ctx context.Context) ([]int64, error)
	UniverseRegionDetail(ctx context.Context, regionID int64) (*esiapi.UniverseRegionsRegionIdGet, error)
}

func listUniverseRegions(ctx context.Context, sdeStore regionCache, client universeRegionsESI, userAgent string) ([]int64, error) {
	ids, err := sdeStore.RegionIDs(ctx, userAgent)
	if err != nil {
		return nil, fmt.Errorf("read sde cache: %w", err)
	}
	if len(ids) > 0 {
		return ids, nil
	}
	return client.UniverseRegions(ctx)
}

type ListUniverseRegionsInput struct{}
type ListUniverseRegionsOutput struct {
	IDs []int64 `json:"ids"`
}

// AddListUniverseRegions registers list_universe_regions. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListUniverseRegions[C universeRegionsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore regionCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_universe_regions",
		Description: "List every region ID (public data, no character required).",
	}, listUniverseRegionsHandler(userAgent, open, sdeStore))
}

func listUniverseRegionsHandler[C universeRegionsESI](userAgent string, open func() C, sdeStore regionCache) mcpsdk.ToolHandlerFor[ListUniverseRegionsInput, ListUniverseRegionsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListUniverseRegionsInput) (*mcpsdk.CallToolResult, ListUniverseRegionsOutput, error) {
		ids, err := listUniverseRegions(ctx, sdeStore, open(), userAgent)
		if err != nil {
			return nil, ListUniverseRegionsOutput{}, fmt.Errorf("list universe regions: %w", err)
		}
		return nil, ListUniverseRegionsOutput{IDs: ids}, nil
	}
}

// --- get_universe_region (public) ---

type UniverseRegion struct {
	RegionID         int64   `json:"regionId"`
	Name             string  `json:"name"`
	Description      *string `json:"description,omitempty"`
	ConstellationIDs []int64 `json:"constellationIds"`
}

func getUniverseRegion(ctx context.Context, sdeStore regionCache, client universeRegionsESI, userAgent string, regionID int64) (UniverseRegion, error) {
	r, ok, err := sdeStore.Region(ctx, userAgent, regionID)
	if err != nil {
		return UniverseRegion{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseRegionDetail(ctx, regionID)
		if err != nil {
			return UniverseRegion{}, err
		}
		r = sde.Region{ID: detail.RegionId, Name: detail.Name, Description: detail.Description, ConstellationIDs: detail.Constellations}
		if err := sdeStore.PutRegion(r); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through region into cache", "regionId", r.ID, "error", err)
		}
	}
	return UniverseRegion{RegionID: r.ID, Name: r.Name, Description: r.Description, ConstellationIDs: r.ConstellationIDs}, nil
}

type GetUniverseRegionInput struct {
	RegionID int64 `json:"regionId" jsonschema:"the region ID to look up"`
}

// AddGetUniverseRegion registers get_universe_region. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseRegion[C universeRegionsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore regionCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_region",
		Description: "Get a region's name, description, and member constellation IDs (public data, no character required).",
	}, getUniverseRegionHandler(userAgent, open, sdeStore))
}

func getUniverseRegionHandler[C universeRegionsESI](userAgent string, open func() C, sdeStore regionCache) mcpsdk.ToolHandlerFor[GetUniverseRegionInput, UniverseRegion] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseRegionInput) (*mcpsdk.CallToolResult, UniverseRegion, error) {
		out, err := getUniverseRegion(ctx, sdeStore, open(), userAgent, in.RegionID)
		if err != nil {
			return nil, UniverseRegion{}, fmt.Errorf("get universe region: %w", err)
		}
		return nil, out, nil
	}
}

// --- list_universe_constellations (public, no input) ---

type constellationCache interface {
	Constellation(ctx context.Context, userAgent string, id int64) (sde.Constellation, bool, error)
	PutConstellation(sde.Constellation) error
	ConstellationIDs(ctx context.Context, userAgent string) ([]int64, error)
}

// universeConstellationsESI is the ESI calls list_universe_constellations and get_universe_constellation make on an SDE cache miss.
type universeConstellationsESI interface {
	UniverseConstellations(ctx context.Context) ([]int64, error)
	UniverseConstellationDetail(ctx context.Context, constellationID int64) (*esiapi.UniverseConstellationsConstellationIdGet, error)
}

func listUniverseConstellations(ctx context.Context, sdeStore constellationCache, client universeConstellationsESI, userAgent string) ([]int64, error) {
	ids, err := sdeStore.ConstellationIDs(ctx, userAgent)
	if err != nil {
		return nil, fmt.Errorf("read sde cache: %w", err)
	}
	if len(ids) > 0 {
		return ids, nil
	}
	return client.UniverseConstellations(ctx)
}

type ListUniverseConstellationsInput struct{}
type ListUniverseConstellationsOutput struct {
	IDs []int64 `json:"ids"`
}

// AddListUniverseConstellations registers list_universe_constellations. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListUniverseConstellations[C universeConstellationsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore constellationCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_universe_constellations",
		Description: "List every constellation ID (public data, no character required).",
	}, listUniverseConstellationsHandler(userAgent, open, sdeStore))
}

func listUniverseConstellationsHandler[C universeConstellationsESI](userAgent string, open func() C, sdeStore constellationCache) mcpsdk.ToolHandlerFor[ListUniverseConstellationsInput, ListUniverseConstellationsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListUniverseConstellationsInput) (*mcpsdk.CallToolResult, ListUniverseConstellationsOutput, error) {
		ids, err := listUniverseConstellations(ctx, sdeStore, open(), userAgent)
		if err != nil {
			return nil, ListUniverseConstellationsOutput{}, fmt.Errorf("list universe constellations: %w", err)
		}
		return nil, ListUniverseConstellationsOutput{IDs: ids}, nil
	}
}

// --- get_universe_constellation (public) ---

type UniverseConstellation struct {
	ConstellationID int64    `json:"constellationId"`
	RegionID        int64    `json:"regionId"`
	Name            string   `json:"name"`
	Position        Position `json:"position"`
	SystemIDs       []int64  `json:"systemIds"`
}

func getUniverseConstellation(ctx context.Context, sdeStore constellationCache, client universeConstellationsESI, userAgent string, constellationID int64) (UniverseConstellation, error) {
	c, ok, err := sdeStore.Constellation(ctx, userAgent, constellationID)
	if err != nil {
		return UniverseConstellation{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseConstellationDetail(ctx, constellationID)
		if err != nil {
			return UniverseConstellation{}, err
		}
		c = sde.Constellation{
			ID: detail.ConstellationId, RegionID: detail.RegionId, Name: detail.Name,
			Position:  sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			SystemIDs: detail.Systems,
		}
		if err := sdeStore.PutConstellation(c); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through constellation into cache", "constellationId", c.ID, "error", err)
		}
	}
	return UniverseConstellation{
		ConstellationID: c.ID, RegionID: c.RegionID, Name: c.Name,
		Position:  Position{X: c.Position.X, Y: c.Position.Y, Z: c.Position.Z},
		SystemIDs: c.SystemIDs,
	}, nil
}

type GetUniverseConstellationInput struct {
	ConstellationID int64 `json:"constellationId" jsonschema:"the constellation ID to look up"`
}

// AddGetUniverseConstellation registers get_universe_constellation. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseConstellation[C universeConstellationsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore constellationCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_constellation",
		Description: "Get a constellation's name, region, position, and member system IDs (public data, no character required).",
	}, getUniverseConstellationHandler(userAgent, open, sdeStore))
}

func getUniverseConstellationHandler[C universeConstellationsESI](userAgent string, open func() C, sdeStore constellationCache) mcpsdk.ToolHandlerFor[GetUniverseConstellationInput, UniverseConstellation] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseConstellationInput) (*mcpsdk.CallToolResult, UniverseConstellation, error) {
		out, err := getUniverseConstellation(ctx, sdeStore, open(), userAgent, in.ConstellationID)
		if err != nil {
			return nil, UniverseConstellation{}, fmt.Errorf("get universe constellation: %w", err)
		}
		return nil, out, nil
	}
}

// --- list_universe_systems (public, no input) ---

type systemCache interface {
	System(ctx context.Context, userAgent string, id int64) (sde.System, bool, error)
	PutSystem(sde.System) error
	SystemIDs(ctx context.Context, userAgent string) ([]int64, error)
}

// universeSystemsESI is the ESI calls list_universe_systems and get_universe_system make on an SDE cache miss.
type universeSystemsESI interface {
	UniverseSystems(ctx context.Context) ([]int64, error)
	UniverseSystemDetail(ctx context.Context, systemID int64) (*esiapi.UniverseSystemsSystemIdGet, error)
}

func listUniverseSystems(ctx context.Context, sdeStore systemCache, client universeSystemsESI, userAgent string) ([]int64, error) {
	ids, err := sdeStore.SystemIDs(ctx, userAgent)
	if err != nil {
		return nil, fmt.Errorf("read sde cache: %w", err)
	}
	if len(ids) > 0 {
		return ids, nil
	}
	return client.UniverseSystems(ctx)
}

type ListUniverseSystemsInput struct{}
type ListUniverseSystemsOutput struct {
	IDs []int64 `json:"ids"`
}

// AddListUniverseSystems registers list_universe_systems. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListUniverseSystems[C universeSystemsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore systemCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_universe_systems",
		Description: "List every solar system ID (public data, no character required).",
	}, listUniverseSystemsHandler(userAgent, open, sdeStore))
}

func listUniverseSystemsHandler[C universeSystemsESI](userAgent string, open func() C, sdeStore systemCache) mcpsdk.ToolHandlerFor[ListUniverseSystemsInput, ListUniverseSystemsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListUniverseSystemsInput) (*mcpsdk.CallToolResult, ListUniverseSystemsOutput, error) {
		ids, err := listUniverseSystems(ctx, sdeStore, open(), userAgent)
		if err != nil {
			return nil, ListUniverseSystemsOutput{}, fmt.Errorf("list universe systems: %w", err)
		}
		return nil, ListUniverseSystemsOutput{IDs: ids}, nil
	}
}

// --- get_universe_system (public) ---

type UniverseSystemPlanet struct {
	PlanetID        int64   `json:"planetId"`
	AsteroidBeltIDs []int64 `json:"asteroidBeltIds,omitempty"`
	MoonIDs         []int64 `json:"moonIds,omitempty"`
}

type UniverseSystem struct {
	SystemID        int64                  `json:"systemId"`
	ConstellationID int64                  `json:"constellationId"`
	Name            string                 `json:"name"`
	Position        Position               `json:"position"`
	SecurityStatus  float64                `json:"securityStatus"`
	SecurityDisplay string                 `json:"securityDisplay" jsonschema:"the security value the game shows, rounded to one decimal; quote this one to the user, e.g. Aunenen 0.4"`
	SecurityColor   string                 `json:"securityColor" jsonschema:"the in-game color for the displayed security, as #RRGGBB, for formatted output"`
	SecurityClass   *string                `json:"securityClass,omitempty"`
	StarID          *int64                 `json:"starId,omitempty"`
	StargateIDs     []int64                `json:"stargateIds,omitempty"`
	StationIDs      []int64                `json:"stationIds,omitempty"`
	Planets         []UniverseSystemPlanet `json:"planets,omitempty"`
}

func getUniverseSystem(ctx context.Context, sdeStore systemCache, client universeSystemsESI, userAgent string, systemID int64) (UniverseSystem, error) {
	sys, ok, err := sdeStore.System(ctx, userAgent, systemID)
	if err != nil {
		return UniverseSystem{}, fmt.Errorf("read sde cache: %w", err)
	}

	if !ok {
		detail, err := client.UniverseSystemDetail(ctx, systemID)
		if err != nil {
			return UniverseSystem{}, err
		}
		sys = sde.System{
			ID: detail.SystemId, ConstellationID: detail.ConstellationId, Name: detail.Name,
			Position:       sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			SecurityStatus: detail.SecurityStatus, SecurityClass: detail.SecurityClass, StarID: detail.StarId,
			StargateIDs: detail.Stargates, StationIDs: detail.Stations,
		}
		if len(detail.Planets) > 0 {
			sys.Planets = make([]sde.SystemPlanet, len(detail.Planets))
			for i, p := range detail.Planets {
				sys.Planets[i] = sde.SystemPlanet{PlanetID: p.PlanetId, AsteroidBeltIDs: p.AsteroidBelts, MoonIDs: p.Moons}
			}
		}
		if err := sdeStore.PutSystem(sys); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through system into cache", "systemId", sys.ID, "error", err)
		}
	}

	var planets []UniverseSystemPlanet
	if len(sys.Planets) > 0 {
		planets = make([]UniverseSystemPlanet, len(sys.Planets))
		for i, p := range sys.Planets {
			planets[i] = UniverseSystemPlanet{PlanetID: p.PlanetID, AsteroidBeltIDs: p.AsteroidBeltIDs, MoonIDs: p.MoonIDs}
		}
	}
	return UniverseSystem{
		SystemID: sys.ID, ConstellationID: sys.ConstellationID, Name: sys.Name,
		Position:       Position{X: sys.Position.X, Y: sys.Position.Y, Z: sys.Position.Z},
		SecurityStatus: sys.SecurityStatus, SecurityClass: sys.SecurityClass, StarID: sys.StarID,
		SecurityDisplay: nav.SecurityLabel(sys.SecurityStatus), SecurityColor: nav.SecurityColor(sys.SecurityStatus),
		StargateIDs: sys.StargateIDs, StationIDs: sys.StationIDs, Planets: planets,
	}, nil
}

type GetUniverseSystemInput struct {
	SystemID int64 `json:"systemId" jsonschema:"the solar system ID to look up"`
}

// AddGetUniverseSystem registers get_universe_system. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseSystem[C universeSystemsESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore systemCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_system",
		Description: "Get a solar system's name, constellation, position, security status/class, star, stargates, stations, and planets (public data, no character required).",
	}, getUniverseSystemHandler(userAgent, open, sdeStore))
}

func getUniverseSystemHandler[C universeSystemsESI](userAgent string, open func() C, sdeStore systemCache) mcpsdk.ToolHandlerFor[GetUniverseSystemInput, UniverseSystem] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseSystemInput) (*mcpsdk.CallToolResult, UniverseSystem, error) {
		out, err := getUniverseSystem(ctx, sdeStore, open(), userAgent, in.SystemID)
		if err != nil {
			return nil, UniverseSystem{}, fmt.Errorf("get universe system: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_asteroid_belt (public) ---

type UniverseAsteroidBelt struct {
	Name     string   `json:"name"`
	Position Position `json:"position"`
	SystemID int64    `json:"systemId"`
}

type asteroidBeltCache interface {
	AsteroidBelt(ctx context.Context, userAgent string, id int64) (sde.AsteroidBelt, bool, error)
	PutAsteroidBelt(sde.AsteroidBelt) error
}

// universeAsteroidBeltESI is the ESI call get_universe_asteroid_belt makes on an SDE cache miss.
type universeAsteroidBeltESI interface {
	UniverseAsteroidBeltDetail(ctx context.Context, asteroidBeltID int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error)
}

func getUniverseAsteroidBelt(ctx context.Context, sdeStore asteroidBeltCache, client universeAsteroidBeltESI, userAgent string, asteroidBeltID int64) (UniverseAsteroidBelt, error) {
	b, ok, err := sdeStore.AsteroidBelt(ctx, userAgent, asteroidBeltID)
	if err != nil {
		return UniverseAsteroidBelt{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseAsteroidBeltDetail(ctx, asteroidBeltID)
		if err != nil {
			return UniverseAsteroidBelt{}, err
		}
		b = sde.AsteroidBelt{
			ID: asteroidBeltID, Name: detail.Name, SystemID: detail.SystemId,
			Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
		}
		if err := sdeStore.PutAsteroidBelt(b); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through asteroid belt into cache", "asteroidBeltId", b.ID, "error", err)
		}
	}
	return UniverseAsteroidBelt{Name: b.Name, Position: Position{X: b.Position.X, Y: b.Position.Y, Z: b.Position.Z}, SystemID: b.SystemID}, nil
}

type GetUniverseAsteroidBeltInput struct {
	AsteroidBeltID int64 `json:"asteroidBeltId" jsonschema:"the asteroid belt ID to look up"`
}

// AddGetUniverseAsteroidBelt registers get_universe_asteroid_belt. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseAsteroidBelt[C universeAsteroidBeltESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore asteroidBeltCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_asteroid_belt",
		Description: "Get an asteroid belt's name, position, and solar system (public data, no character required).",
	}, getUniverseAsteroidBeltHandler(userAgent, open, sdeStore))
}

func getUniverseAsteroidBeltHandler[C universeAsteroidBeltESI](userAgent string, open func() C, sdeStore asteroidBeltCache) mcpsdk.ToolHandlerFor[GetUniverseAsteroidBeltInput, UniverseAsteroidBelt] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseAsteroidBeltInput) (*mcpsdk.CallToolResult, UniverseAsteroidBelt, error) {
		out, err := getUniverseAsteroidBelt(ctx, sdeStore, open(), userAgent, in.AsteroidBeltID)
		if err != nil {
			return nil, UniverseAsteroidBelt{}, fmt.Errorf("get universe asteroid belt: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_moon (public) ---

type UniverseMoon struct {
	MoonID   int64    `json:"moonId"`
	SystemID int64    `json:"systemId"`
	Name     string   `json:"name"`
	Position Position `json:"position"`
}

type moonCache interface {
	Moon(ctx context.Context, userAgent string, id int64) (sde.Moon, bool, error)
	PutMoon(sde.Moon) error
}

// universeMoonESI is the ESI call get_universe_moon makes on an SDE cache miss.
type universeMoonESI interface {
	UniverseMoonDetail(ctx context.Context, moonID int64) (*esiapi.UniverseMoonsMoonIdGet, error)
}

func getUniverseMoon(ctx context.Context, sdeStore moonCache, client universeMoonESI, userAgent string, moonID int64) (UniverseMoon, error) {
	m, ok, err := sdeStore.Moon(ctx, userAgent, moonID)
	if err != nil {
		return UniverseMoon{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseMoonDetail(ctx, moonID)
		if err != nil {
			return UniverseMoon{}, err
		}
		m = sde.Moon{
			ID: detail.MoonId, Name: detail.Name, SystemID: detail.SystemId,
			Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
		}
		if err := sdeStore.PutMoon(m); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through moon into cache", "moonId", m.ID, "error", err)
		}
	}
	return UniverseMoon{MoonID: m.ID, SystemID: m.SystemID, Name: m.Name, Position: Position{X: m.Position.X, Y: m.Position.Y, Z: m.Position.Z}}, nil
}

type GetUniverseMoonInput struct {
	MoonID int64 `json:"moonId" jsonschema:"the moon ID to look up"`
}

// AddGetUniverseMoon registers get_universe_moon. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseMoon[C universeMoonESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore moonCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_moon",
		Description: "Get a moon's name, position, and solar system (public data, no character required).",
	}, getUniverseMoonHandler(userAgent, open, sdeStore))
}

func getUniverseMoonHandler[C universeMoonESI](userAgent string, open func() C, sdeStore moonCache) mcpsdk.ToolHandlerFor[GetUniverseMoonInput, UniverseMoon] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseMoonInput) (*mcpsdk.CallToolResult, UniverseMoon, error) {
		out, err := getUniverseMoon(ctx, sdeStore, open(), userAgent, in.MoonID)
		if err != nil {
			return nil, UniverseMoon{}, fmt.Errorf("get universe moon: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_planet (public) ---

type UniversePlanet struct {
	PlanetID int64    `json:"planetId"`
	SystemID int64    `json:"systemId"`
	TypeID   int64    `json:"typeId"`
	Name     string   `json:"name"`
	Position Position `json:"position"`
}

type planetCache interface {
	Planet(ctx context.Context, userAgent string, id int64) (sde.Planet, bool, error)
	PutPlanet(sde.Planet) error
}

// universePlanetESI is the ESI call get_universe_planet makes on an SDE cache miss.
type universePlanetESI interface {
	UniversePlanetDetail(ctx context.Context, planetID int64) (*esiapi.UniversePlanetsPlanetIdGet, error)
}

func getUniversePlanet(ctx context.Context, sdeStore planetCache, client universePlanetESI, userAgent string, planetID int64) (UniversePlanet, error) {
	p, ok, err := sdeStore.Planet(ctx, userAgent, planetID)
	if err != nil {
		return UniversePlanet{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniversePlanetDetail(ctx, planetID)
		if err != nil {
			return UniversePlanet{}, err
		}
		p = sde.Planet{
			ID: detail.PlanetId, Name: detail.Name, TypeID: detail.TypeId, SystemID: detail.SystemId,
			Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
		}
		if err := sdeStore.PutPlanet(p); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through planet into cache", "planetId", p.ID, "error", err)
		}
	}
	return UniversePlanet{
		PlanetID: p.ID, SystemID: p.SystemID, TypeID: p.TypeID, Name: p.Name,
		Position: Position{X: p.Position.X, Y: p.Position.Y, Z: p.Position.Z},
	}, nil
}

type GetUniversePlanetInput struct {
	PlanetID int64 `json:"planetId" jsonschema:"the planet ID to look up"`
}

// AddGetUniversePlanet registers get_universe_planet. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniversePlanet[C universePlanetESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore planetCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_planet",
		Description: "Get a planet's name, type, position, and solar system (public data, no character required).",
	}, getUniversePlanetHandler(userAgent, open, sdeStore))
}

func getUniversePlanetHandler[C universePlanetESI](userAgent string, open func() C, sdeStore planetCache) mcpsdk.ToolHandlerFor[GetUniversePlanetInput, UniversePlanet] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniversePlanetInput) (*mcpsdk.CallToolResult, UniversePlanet, error) {
		out, err := getUniversePlanet(ctx, sdeStore, open(), userAgent, in.PlanetID)
		if err != nil {
			return nil, UniversePlanet{}, fmt.Errorf("get universe planet: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_stargate (public) ---

type UniverseStargate struct {
	StargateID            int64    `json:"stargateId"`
	SystemID              int64    `json:"systemId"`
	TypeID                int64    `json:"typeId"`
	Name                  string   `json:"name"`
	Position              Position `json:"position"`
	DestinationStargateID int64    `json:"destinationStargateId"`
	DestinationSystemID   int64    `json:"destinationSystemId"`
}

type stargateCache interface {
	Stargate(ctx context.Context, userAgent string, id int64) (sde.Stargate, bool, error)
	PutStargate(sde.Stargate) error
}

// universeStargateESI is the ESI call get_universe_stargate makes on an SDE cache miss.
type universeStargateESI interface {
	UniverseStargateDetail(ctx context.Context, stargateID int64) (*esiapi.UniverseStargatesStargateIdGet, error)
}

func getUniverseStargate(ctx context.Context, sdeStore stargateCache, client universeStargateESI, userAgent string, stargateID int64) (UniverseStargate, error) {
	g, ok, err := sdeStore.Stargate(ctx, userAgent, stargateID)
	if err != nil {
		return UniverseStargate{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseStargateDetail(ctx, stargateID)
		if err != nil {
			return UniverseStargate{}, err
		}
		g = sde.Stargate{
			ID: detail.StargateId, Name: detail.Name, TypeID: detail.TypeId, SystemID: detail.SystemId,
			Position:              sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			DestinationStargateID: detail.Destination.StargateId, DestinationSystemID: detail.Destination.SystemId,
		}
		if err := sdeStore.PutStargate(g); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through stargate into cache", "stargateId", g.ID, "error", err)
		}
	}
	return UniverseStargate{
		StargateID: g.ID, SystemID: g.SystemID, TypeID: g.TypeID, Name: g.Name,
		Position:              Position{X: g.Position.X, Y: g.Position.Y, Z: g.Position.Z},
		DestinationStargateID: g.DestinationStargateID, DestinationSystemID: g.DestinationSystemID,
	}, nil
}

type GetUniverseStargateInput struct {
	StargateID int64 `json:"stargateId" jsonschema:"the stargate ID to look up"`
}

// AddGetUniverseStargate registers get_universe_stargate. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseStargate[C universeStargateESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore stargateCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_stargate",
		Description: "Get a stargate's name, type, position, solar system, and destination (public data, no character required).",
	}, getUniverseStargateHandler(userAgent, open, sdeStore))
}

func getUniverseStargateHandler[C universeStargateESI](userAgent string, open func() C, sdeStore stargateCache) mcpsdk.ToolHandlerFor[GetUniverseStargateInput, UniverseStargate] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseStargateInput) (*mcpsdk.CallToolResult, UniverseStargate, error) {
		out, err := getUniverseStargate(ctx, sdeStore, open(), userAgent, in.StargateID)
		if err != nil {
			return nil, UniverseStargate{}, fmt.Errorf("get universe stargate: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_star (public) ---

type UniverseStar struct {
	StarID        int64   `json:"starId"`
	Age           int64   `json:"age"`
	Luminosity    float64 `json:"luminosity"`
	Name          string  `json:"name"`
	Radius        int64   `json:"radius"`
	SolarSystemID int64   `json:"solarSystemId"`
	SpectralClass string  `json:"spectralClass"`
	Temperature   int64   `json:"temperature"`
	TypeID        int64   `json:"typeId"`
}

type starCache interface {
	Star(ctx context.Context, userAgent string, id int64) (sde.Star, bool, error)
	PutStar(sde.Star) error
}

// universeStarESI is the ESI call get_universe_star makes on an SDE cache miss.
type universeStarESI interface {
	UniverseStarDetail(ctx context.Context, starID int64) (*esiapi.UniverseStarsStarIdGet, error)
}

func getUniverseStar(ctx context.Context, sdeStore starCache, client universeStarESI, userAgent string, starID int64) (UniverseStar, error) {
	s, ok, err := sdeStore.Star(ctx, userAgent, starID)
	if err != nil {
		return UniverseStar{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseStarDetail(ctx, starID)
		if err != nil {
			return UniverseStar{}, err
		}
		s = sde.Star{
			ID: starID, Age: detail.Age, Luminosity: detail.Luminosity, Name: detail.Name, Radius: detail.Radius,
			SolarSystemID: detail.SolarSystemId, SpectralClass: detail.SpectralClass, Temperature: detail.Temperature, TypeID: detail.TypeId,
		}
		if err := sdeStore.PutStar(s); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through star into cache", "starId", s.ID, "error", err)
		}
	}
	return UniverseStar{
		StarID: s.ID, Age: s.Age, Luminosity: s.Luminosity, Name: s.Name, Radius: s.Radius,
		SolarSystemID: s.SolarSystemID, SpectralClass: s.SpectralClass, Temperature: s.Temperature, TypeID: s.TypeID,
	}, nil
}

type GetUniverseStarInput struct {
	StarID int64 `json:"starId" jsonschema:"the star ID to look up"`
}

// AddGetUniverseStar registers get_universe_star. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseStar[C universeStarESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore starCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_star",
		Description: "Get a star's age, luminosity, name, radius, solar system, spectral class, temperature, and type (public data, no character required).",
	}, getUniverseStarHandler(userAgent, open, sdeStore))
}

func getUniverseStarHandler[C universeStarESI](userAgent string, open func() C, sdeStore starCache) mcpsdk.ToolHandlerFor[GetUniverseStarInput, UniverseStar] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseStarInput) (*mcpsdk.CallToolResult, UniverseStar, error) {
		out, err := getUniverseStar(ctx, sdeStore, open(), userAgent, in.StarID)
		if err != nil {
			return nil, UniverseStar{}, fmt.Errorf("get universe star: %w", err)
		}
		return nil, out, nil
	}
}

// --- get_universe_station (public) ---

type UniverseStation struct {
	StationID                int64     `json:"stationId"`
	SystemID                 int64     `json:"systemId"`
	TypeID                   int64     `json:"typeId"`
	Name                     string    `json:"name"`
	Position                 Position  `json:"position"`
	MaxDockableShipVolume    float64   `json:"maxDockableShipVolume"`
	OfficeRentalCost         float64   `json:"officeRentalCost"`
	Owner                    *int64    `json:"owner,omitempty"`
	RaceID                   *int64    `json:"raceId,omitempty"`
	ReprocessingEfficiency   float64   `json:"reprocessingEfficiency"`
	ReprocessingStationsTake float64   `json:"reprocessingStationsTake"`
	Services                 *[]string `json:"services,omitempty"`
}

type stationCache interface {
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	PutStation(sde.Station) error
}

// universeStationESI is the ESI call get_universe_station makes on an SDE cache miss.
type universeStationESI interface {
	UniverseStationDetail(ctx context.Context, stationID int64) (*esiapi.UniverseStationsStationIdGet, error)
}

func getUniverseStation(ctx context.Context, sdeStore stationCache, client universeStationESI, userAgent string, stationID int64) (UniverseStation, error) {
	s, ok, err := sdeStore.Station(ctx, userAgent, stationID)
	if err != nil {
		return UniverseStation{}, fmt.Errorf("read sde cache: %w", err)
	}
	if !ok {
		detail, err := client.UniverseStationDetail(ctx, stationID)
		if err != nil {
			return UniverseStation{}, err
		}
		s = sde.Station{
			ID: detail.StationId, Name: detail.Name, SystemID: detail.SystemId, TypeID: detail.TypeId,
			Position:              sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			MaxDockableShipVolume: detail.MaxDockableShipVolume, OfficeRentalCost: detail.OfficeRentalCost,
			Owner: detail.Owner, RaceID: detail.RaceId, ReprocessingEfficiency: detail.ReprocessingEfficiency,
			ReprocessingStationsTake: detail.ReprocessingStationsTake, Services: &detail.Services,
		}
		if err := sdeStore.PutStation(s); err != nil {
			slog.Default().WarnContext(ctx, "sde: failed to write read-through station into cache", "stationId", s.ID, "error", err)
		}
	}
	return UniverseStation{
		StationID: s.ID, SystemID: s.SystemID, TypeID: s.TypeID, Name: s.Name,
		Position:              Position{X: s.Position.X, Y: s.Position.Y, Z: s.Position.Z},
		MaxDockableShipVolume: s.MaxDockableShipVolume, OfficeRentalCost: s.OfficeRentalCost,
		Owner: s.Owner, RaceID: s.RaceID, ReprocessingEfficiency: s.ReprocessingEfficiency,
		ReprocessingStationsTake: s.ReprocessingStationsTake, Services: s.Services,
	}, nil
}

type GetUniverseStationInput struct {
	StationID int64 `json:"stationId" jsonschema:"the station ID to look up"`
}

// AddGetUniverseStation registers get_universe_station. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseStation[C universeStationESI](s *mcpsdk.Server, userAgent string, open func() C, sdeStore stationCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_station",
		Description: "Get a station's name, type, position, solar system, owner, services, and docking/reprocessing stats (public data, no character required).",
	}, getUniverseStationHandler(userAgent, open, sdeStore))
}

func getUniverseStationHandler[C universeStationESI](userAgent string, open func() C, sdeStore stationCache) mcpsdk.ToolHandlerFor[GetUniverseStationInput, UniverseStation] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseStationInput) (*mcpsdk.CallToolResult, UniverseStation, error) {
		out, err := getUniverseStation(ctx, sdeStore, open(), userAgent, in.StationID)
		if err != nil {
			return nil, UniverseStation{}, fmt.Errorf("get universe station: %w", err)
		}
		return nil, out, nil
	}
}

// --- list_universe_structures (public, bare structure IDs, optionally filtered by service) ---

// validUniverseStructureFilters are ESI's own accepted values for the filter param.
var validUniverseStructureFilters = map[string]bool{"": true, "market": true, "manufacturing_basic": true}

// universeStructuresESI is the public ESI call list_universe_structures makes.
type universeStructuresESI interface {
	UniverseStructures(ctx context.Context, filter string) ([]int64, error)
}

func listUniverseStructures(ctx context.Context, client universeStructuresESI, filter string) ([]int64, error) {
	return client.UniverseStructures(ctx, filter)
}

type ListUniverseStructuresInput struct {
	Filter string `json:"filter,omitempty" jsonschema:"only list public structures with this service online: market or manufacturing_basic; omit for no filter"`
}
type ListUniverseStructuresOutput struct {
	IDs []int64 `json:"ids"`
}

// AddListUniverseStructures registers list_universe_structures. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListUniverseStructures[C universeStructuresESI](s *mcpsdk.Server, open func() C) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_universe_structures",
		Description: "List every publicly-listed player structure ID (public data, no character required).",
	}, listUniverseStructuresHandler(open))
}

func listUniverseStructuresHandler[C universeStructuresESI](open func() C) mcpsdk.ToolHandlerFor[ListUniverseStructuresInput, ListUniverseStructuresOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListUniverseStructuresInput) (*mcpsdk.CallToolResult, ListUniverseStructuresOutput, error) {
		if !validUniverseStructureFilters[in.Filter] {
			return nil, ListUniverseStructuresOutput{}, fmt.Errorf("list universe structures: invalid filter %q, must be empty, market, or manufacturing_basic", in.Filter)
		}
		ids, err := listUniverseStructures(ctx, open(), in.Filter)
		if err != nil {
			return nil, ListUniverseStructuresOutput{}, fmt.Errorf("list universe structures: %w", err)
		}
		return nil, ListUniverseStructuresOutput{IDs: ids}, nil
	}
}

// --- get_universe_structure (private) ---
//
// The only private tool in this file (every other Universe tool is public): ESI requires OAuth2
// scope esi-universe.read_structures.v1 for GetUniverseStructuresStructureId (verified in
// esi/api/openapi.yaml), meaning the querying character must have docking access to the
// structure. There's no separate ownerId/corporationId input -- the structure itself is the
// resource, and ESI's own 403 is the sole authorization gate, same as list_structure_market_orders
// in mcp/market.go.

type UniverseStructure struct {
	Name          string    `json:"name"`
	OwnerID       int64     `json:"ownerId"`
	SolarSystemID int64     `json:"solarSystemId"`
	TypeID        *int64    `json:"typeId,omitempty"`
	Position      *Position `json:"position,omitempty"`
}

// universeStructureESI is the ESI call get_universe_structure makes; the
// trade hub and saved structure tools read structures through it too.
type universeStructureESI interface {
	UniverseStructureDetail(ctx context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
}

func getUniverseStructure(ctx context.Context, client universeStructureESI, structureID int64) (UniverseStructure, error) {
	s, err := client.UniverseStructureDetail(ctx, structureID)
	if err != nil {
		return UniverseStructure{}, err
	}
	out := UniverseStructure{Name: s.Name, OwnerID: s.OwnerId, SolarSystemID: s.SolarSystemId, TypeID: s.TypeId}
	if s.Position != nil {
		out.Position = &Position{X: s.Position.X, Y: s.Position.Y, Z: s.Position.Z}
	}
	return out, nil
}

type GetUniverseStructureInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check -- must have docking access to the structure"`
	StructureID int64 `json:"structureId" jsonschema:"the structure ID to look up"`
}

// AddGetUniverseStructure registers get_universe_structure. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetUniverseStructure[C universeStructureESI](s *mcpsdk.Server, open func(ctx context.Context, characterID int32) (C, error), store configLoader) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_universe_structure",
		Description: "Get a player structure's name, owner, solar system, type, and position. The given character must have docking access to the structure.",
	}, getUniverseStructureHandler(open, store))
}

func getUniverseStructureHandler[C universeStructureESI](open func(ctx context.Context, characterID int32) (C, error), store configLoader) mcpsdk.ToolHandlerFor[GetUniverseStructureInput, UniverseStructure] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetUniverseStructureInput) (*mcpsdk.CallToolResult, UniverseStructure, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, UniverseStructure{}, err
		}
		if !found {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure: %w", err)
		}
		out, err := getUniverseStructure(ctx, client, in.StructureID)
		if err != nil {
			return nil, UniverseStructure{}, fmt.Errorf("get universe structure: %w", err)
		}
		return nil, out, nil
	}
}
