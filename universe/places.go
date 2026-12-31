package universe

import (
	"context"
	"fmt"

	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// Position is a 3D coordinate, shared by every place the lookups describe.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

func positionOf(p sde.Position) Position { return Position{X: p.X, Y: p.Y, Z: p.Z} }

// --- list_universe_regions / get_universe_region ---

type ListRegionsInput struct{}
type ListRegionsOutput struct {
	IDs []int64 `json:"ids"`
}

// ListRegions lists every region ID, all at once.
func (s *Service) ListRegions(ctx context.Context, _ ListRegionsInput) (ListRegionsOutput, error) {
	client := s.open()
	ids, err := listIDs(
		func() ([]int64, error) { return s.sde.RegionIDs(ctx, s.userAgent) },
		func() ([]int64, error) { return client.UniverseRegions(ctx) },
	)
	if err != nil {
		return ListRegionsOutput{}, fmt.Errorf("list universe regions: %w", err)
	}
	return ListRegionsOutput{IDs: ids}, nil
}

type Region struct {
	RegionID         int64   `json:"regionId"`
	Name             string  `json:"name"`
	Description      *string `json:"description,omitempty"`
	ConstellationIDs []int64 `json:"constellationIds"`
}

type GetRegionInput struct {
	RegionID int64 `json:"regionId" jsonschema:"the region ID to look up"`
}

// GetRegion returns one region. Description is set only when ESI answered:
// the SDE has no source for it.
func (s *Service) GetRegion(ctx context.Context, in GetRegionInput) (Region, error) {
	client := s.open()
	r, err := readThrough(ctx, "region", "regionId", func(r sde.Region) int64 { return r.ID },
		func() (sde.Region, bool, error) { return s.sde.Region(ctx, s.userAgent, in.RegionID) },
		func() (sde.Region, error) {
			detail, err := client.UniverseRegionDetail(ctx, in.RegionID)
			if err != nil {
				return sde.Region{}, err
			}
			return sde.Region{ID: detail.RegionId, Name: detail.Name, Description: detail.Description, ConstellationIDs: detail.Constellations}, nil
		},
		s.sde.PutRegion,
	)
	if err != nil {
		return Region{}, fmt.Errorf("get universe region: %w", err)
	}
	return Region{RegionID: r.ID, Name: r.Name, Description: r.Description, ConstellationIDs: r.ConstellationIDs}, nil
}

// --- list_universe_constellations / get_universe_constellation ---

type ListConstellationsInput struct{}
type ListConstellationsOutput struct {
	IDs []int64 `json:"ids"`
}

// ListConstellations lists every constellation ID, all at once.
func (s *Service) ListConstellations(ctx context.Context, _ ListConstellationsInput) (ListConstellationsOutput, error) {
	client := s.open()
	ids, err := listIDs(
		func() ([]int64, error) { return s.sde.ConstellationIDs(ctx, s.userAgent) },
		func() ([]int64, error) { return client.UniverseConstellations(ctx) },
	)
	if err != nil {
		return ListConstellationsOutput{}, fmt.Errorf("list universe constellations: %w", err)
	}
	return ListConstellationsOutput{IDs: ids}, nil
}

type Constellation struct {
	ConstellationID int64    `json:"constellationId"`
	RegionID        int64    `json:"regionId"`
	Name            string   `json:"name"`
	Position        Position `json:"position"`
	SystemIDs       []int64  `json:"systemIds"`
}

type GetConstellationInput struct {
	ConstellationID int64 `json:"constellationId" jsonschema:"the constellation ID to look up"`
}

// GetConstellation returns one constellation.
func (s *Service) GetConstellation(ctx context.Context, in GetConstellationInput) (Constellation, error) {
	client := s.open()
	c, err := readThrough(ctx, "constellation", "constellationId", func(c sde.Constellation) int64 { return c.ID },
		func() (sde.Constellation, bool, error) {
			return s.sde.Constellation(ctx, s.userAgent, in.ConstellationID)
		},
		func() (sde.Constellation, error) {
			detail, err := client.UniverseConstellationDetail(ctx, in.ConstellationID)
			if err != nil {
				return sde.Constellation{}, err
			}
			return sde.Constellation{
				ID: detail.ConstellationId, RegionID: detail.RegionId, Name: detail.Name,
				Position:  sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
				SystemIDs: detail.Systems,
			}, nil
		},
		s.sde.PutConstellation,
	)
	if err != nil {
		return Constellation{}, fmt.Errorf("get universe constellation: %w", err)
	}
	return Constellation{
		ConstellationID: c.ID, RegionID: c.RegionID, Name: c.Name,
		Position: positionOf(c.Position), SystemIDs: c.SystemIDs,
	}, nil
}

// --- list_universe_systems / get_universe_system ---

type ListSystemsInput struct{}
type ListSystemsOutput struct {
	IDs []int64 `json:"ids"`
}

// ListSystems lists every solar system ID, all at once.
func (s *Service) ListSystems(ctx context.Context, _ ListSystemsInput) (ListSystemsOutput, error) {
	client := s.open()
	ids, err := listIDs(
		func() ([]int64, error) { return s.sde.SystemIDs(ctx, s.userAgent) },
		func() ([]int64, error) { return client.UniverseSystems(ctx) },
	)
	if err != nil {
		return ListSystemsOutput{}, fmt.Errorf("list universe systems: %w", err)
	}
	return ListSystemsOutput{IDs: ids}, nil
}

type SystemPlanet struct {
	PlanetID        int64   `json:"planetId"`
	AsteroidBeltIDs []int64 `json:"asteroidBeltIds,omitempty"`
	MoonIDs         []int64 `json:"moonIds,omitempty"`
}

type System struct {
	SystemID        int64          `json:"systemId"`
	ConstellationID int64          `json:"constellationId"`
	Name            string         `json:"name"`
	Position        Position       `json:"position"`
	SecurityStatus  float64        `json:"securityStatus"`
	SecurityDisplay string         `json:"securityDisplay" jsonschema:"the security value the game shows, rounded to one decimal; quote this one to the user, e.g. Aunenen 0.4"`
	SecurityColor   string         `json:"securityColor" jsonschema:"the in-game color for the displayed security, as #RRGGBB, for formatted output"`
	SecurityClass   *string        `json:"securityClass,omitempty"`
	StarID          *int64         `json:"starId,omitempty"`
	StargateIDs     []int64        `json:"stargateIds,omitempty"`
	StationIDs      []int64        `json:"stationIds,omitempty"`
	Planets         []SystemPlanet `json:"planets,omitempty"`
}

type GetSystemInput struct {
	SystemID int64 `json:"systemId" jsonschema:"the solar system ID to look up"`
}

// GetSystem returns one solar system with its planets.
func (s *Service) GetSystem(ctx context.Context, in GetSystemInput) (System, error) {
	client := s.open()
	sys, err := readThrough(ctx, "system", "systemId", func(v sde.System) int64 { return v.ID },
		func() (sde.System, bool, error) { return s.sde.System(ctx, s.userAgent, in.SystemID) },
		func() (sde.System, error) {
			detail, err := client.UniverseSystemDetail(ctx, in.SystemID)
			if err != nil {
				return sde.System{}, err
			}
			sys := sde.System{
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
			return sys, nil
		},
		s.sde.PutSystem,
	)
	if err != nil {
		return System{}, fmt.Errorf("get universe system: %w", err)
	}
	var planets []SystemPlanet
	if len(sys.Planets) > 0 {
		planets = make([]SystemPlanet, len(sys.Planets))
		for i, p := range sys.Planets {
			planets[i] = SystemPlanet{PlanetID: p.PlanetID, AsteroidBeltIDs: p.AsteroidBeltIDs, MoonIDs: p.MoonIDs}
		}
	}
	return System{
		SystemID: sys.ID, ConstellationID: sys.ConstellationID, Name: sys.Name,
		Position:       positionOf(sys.Position),
		SecurityStatus: sys.SecurityStatus, SecurityClass: sys.SecurityClass, StarID: sys.StarID,
		SecurityDisplay: nav.SecurityLabel(sys.SecurityStatus), SecurityColor: nav.SecurityColor(sys.SecurityStatus),
		StargateIDs: sys.StargateIDs, StationIDs: sys.StationIDs, Planets: planets,
	}, nil
}

// --- get_universe_asteroid_belt ---

type AsteroidBelt struct {
	Name     string   `json:"name"`
	Position Position `json:"position"`
	SystemID int64    `json:"systemId"`
}

type GetAsteroidBeltInput struct {
	AsteroidBeltID int64 `json:"asteroidBeltId" jsonschema:"the asteroid belt ID to look up"`
}

// GetAsteroidBelt returns one asteroid belt.
func (s *Service) GetAsteroidBelt(ctx context.Context, in GetAsteroidBeltInput) (AsteroidBelt, error) {
	client := s.open()
	b, err := readThrough(ctx, "asteroid belt", "asteroidBeltId", func(b sde.AsteroidBelt) int64 { return b.ID },
		func() (sde.AsteroidBelt, bool, error) { return s.sde.AsteroidBelt(ctx, s.userAgent, in.AsteroidBeltID) },
		func() (sde.AsteroidBelt, error) {
			detail, err := client.UniverseAsteroidBeltDetail(ctx, in.AsteroidBeltID)
			if err != nil {
				return sde.AsteroidBelt{}, err
			}
			return sde.AsteroidBelt{
				ID: in.AsteroidBeltID, Name: detail.Name, SystemID: detail.SystemId,
				Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			}, nil
		},
		s.sde.PutAsteroidBelt,
	)
	if err != nil {
		return AsteroidBelt{}, fmt.Errorf("get universe asteroid belt: %w", err)
	}
	return AsteroidBelt{Name: b.Name, Position: positionOf(b.Position), SystemID: b.SystemID}, nil
}

// --- get_universe_moon ---

type Moon struct {
	MoonID   int64    `json:"moonId"`
	SystemID int64    `json:"systemId"`
	Name     string   `json:"name"`
	Position Position `json:"position"`
}

type GetMoonInput struct {
	MoonID int64 `json:"moonId" jsonschema:"the moon ID to look up"`
}

// GetMoon returns one moon.
func (s *Service) GetMoon(ctx context.Context, in GetMoonInput) (Moon, error) {
	client := s.open()
	m, err := readThrough(ctx, "moon", "moonId", func(m sde.Moon) int64 { return m.ID },
		func() (sde.Moon, bool, error) { return s.sde.Moon(ctx, s.userAgent, in.MoonID) },
		func() (sde.Moon, error) {
			detail, err := client.UniverseMoonDetail(ctx, in.MoonID)
			if err != nil {
				return sde.Moon{}, err
			}
			return sde.Moon{
				ID: detail.MoonId, Name: detail.Name, SystemID: detail.SystemId,
				Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			}, nil
		},
		s.sde.PutMoon,
	)
	if err != nil {
		return Moon{}, fmt.Errorf("get universe moon: %w", err)
	}
	return Moon{MoonID: m.ID, SystemID: m.SystemID, Name: m.Name, Position: positionOf(m.Position)}, nil
}

// --- get_universe_planet ---

type Planet struct {
	PlanetID int64    `json:"planetId"`
	SystemID int64    `json:"systemId"`
	TypeID   int64    `json:"typeId"`
	Name     string   `json:"name"`
	Position Position `json:"position"`
}

type GetPlanetInput struct {
	PlanetID int64 `json:"planetId" jsonschema:"the planet ID to look up"`
}

// GetPlanet returns one planet.
func (s *Service) GetPlanet(ctx context.Context, in GetPlanetInput) (Planet, error) {
	client := s.open()
	p, err := readThrough(ctx, "planet", "planetId", func(p sde.Planet) int64 { return p.ID },
		func() (sde.Planet, bool, error) { return s.sde.Planet(ctx, s.userAgent, in.PlanetID) },
		func() (sde.Planet, error) {
			detail, err := client.UniversePlanetDetail(ctx, in.PlanetID)
			if err != nil {
				return sde.Planet{}, err
			}
			return sde.Planet{
				ID: detail.PlanetId, Name: detail.Name, TypeID: detail.TypeId, SystemID: detail.SystemId,
				Position: sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
			}, nil
		},
		s.sde.PutPlanet,
	)
	if err != nil {
		return Planet{}, fmt.Errorf("get universe planet: %w", err)
	}
	return Planet{PlanetID: p.ID, SystemID: p.SystemID, TypeID: p.TypeID, Name: p.Name, Position: positionOf(p.Position)}, nil
}

// --- get_universe_stargate ---

type Stargate struct {
	StargateID            int64    `json:"stargateId"`
	SystemID              int64    `json:"systemId"`
	TypeID                int64    `json:"typeId"`
	Name                  string   `json:"name"`
	Position              Position `json:"position"`
	DestinationStargateID int64    `json:"destinationStargateId"`
	DestinationSystemID   int64    `json:"destinationSystemId"`
}

type GetStargateInput struct {
	StargateID int64 `json:"stargateId" jsonschema:"the stargate ID to look up"`
}

// GetStargate returns one stargate.
func (s *Service) GetStargate(ctx context.Context, in GetStargateInput) (Stargate, error) {
	client := s.open()
	g, err := readThrough(ctx, "stargate", "stargateId", func(g sde.Stargate) int64 { return g.ID },
		func() (sde.Stargate, bool, error) { return s.sde.Stargate(ctx, s.userAgent, in.StargateID) },
		func() (sde.Stargate, error) {
			detail, err := client.UniverseStargateDetail(ctx, in.StargateID)
			if err != nil {
				return sde.Stargate{}, err
			}
			return sde.Stargate{
				ID: detail.StargateId, Name: detail.Name, TypeID: detail.TypeId, SystemID: detail.SystemId,
				Position:              sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
				DestinationStargateID: detail.Destination.StargateId, DestinationSystemID: detail.Destination.SystemId,
			}, nil
		},
		s.sde.PutStargate,
	)
	if err != nil {
		return Stargate{}, fmt.Errorf("get universe stargate: %w", err)
	}
	return Stargate{
		StargateID: g.ID, SystemID: g.SystemID, TypeID: g.TypeID, Name: g.Name,
		Position:              positionOf(g.Position),
		DestinationStargateID: g.DestinationStargateID, DestinationSystemID: g.DestinationSystemID,
	}, nil
}

// --- get_universe_star ---

type Star struct {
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

type GetStarInput struct {
	StarID int64 `json:"starId" jsonschema:"the star ID to look up"`
}

// GetStar returns one star.
func (s *Service) GetStar(ctx context.Context, in GetStarInput) (Star, error) {
	client := s.open()
	st, err := readThrough(ctx, "star", "starId", func(st sde.Star) int64 { return st.ID },
		func() (sde.Star, bool, error) { return s.sde.Star(ctx, s.userAgent, in.StarID) },
		func() (sde.Star, error) {
			detail, err := client.UniverseStarDetail(ctx, in.StarID)
			if err != nil {
				return sde.Star{}, err
			}
			return sde.Star{
				ID: in.StarID, Age: detail.Age, Luminosity: detail.Luminosity, Name: detail.Name, Radius: detail.Radius,
				SolarSystemID: detail.SolarSystemId, SpectralClass: detail.SpectralClass, Temperature: detail.Temperature, TypeID: detail.TypeId,
			}, nil
		},
		s.sde.PutStar,
	)
	if err != nil {
		return Star{}, fmt.Errorf("get universe star: %w", err)
	}
	return Star{
		StarID: st.ID, Age: st.Age, Luminosity: st.Luminosity, Name: st.Name, Radius: st.Radius,
		SolarSystemID: st.SolarSystemID, SpectralClass: st.SpectralClass, Temperature: st.Temperature, TypeID: st.TypeID,
	}, nil
}

// --- get_universe_station ---

type Station struct {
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

type GetStationInput struct {
	StationID int64 `json:"stationId" jsonschema:"the station ID to look up"`
}

// GetStation returns one NPC station. Services is set only when ESI answered:
// the SDE has no source for it.
func (s *Service) GetStation(ctx context.Context, in GetStationInput) (Station, error) {
	client := s.open()
	st, err := readThrough(ctx, "station", "stationId", func(st sde.Station) int64 { return st.ID },
		func() (sde.Station, bool, error) { return s.sde.Station(ctx, s.userAgent, in.StationID) },
		func() (sde.Station, error) {
			detail, err := client.UniverseStationDetail(ctx, in.StationID)
			if err != nil {
				return sde.Station{}, err
			}
			return sde.Station{
				ID: detail.StationId, Name: detail.Name, SystemID: detail.SystemId, TypeID: detail.TypeId,
				Position:              sde.Position{X: detail.Position.X, Y: detail.Position.Y, Z: detail.Position.Z},
				MaxDockableShipVolume: detail.MaxDockableShipVolume, OfficeRentalCost: detail.OfficeRentalCost,
				Owner: detail.Owner, RaceID: detail.RaceId, ReprocessingEfficiency: detail.ReprocessingEfficiency,
				ReprocessingStationsTake: detail.ReprocessingStationsTake, Services: &detail.Services,
			}, nil
		},
		s.sde.PutStation,
	)
	if err != nil {
		return Station{}, fmt.Errorf("get universe station: %w", err)
	}
	return Station{
		StationID: st.ID, SystemID: st.SystemID, TypeID: st.TypeID, Name: st.Name,
		Position:              positionOf(st.Position),
		MaxDockableShipVolume: st.MaxDockableShipVolume, OfficeRentalCost: st.OfficeRentalCost,
		Owner: st.Owner, RaceID: st.RaceID, ReprocessingEfficiency: st.ReprocessingEfficiency,
		ReprocessingStationsTake: st.ReprocessingStationsTake, Services: st.Services,
	}, nil
}
