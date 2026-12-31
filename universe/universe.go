package universe

import (
	"context"
	"fmt"
	"log/slog"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// staticSDE is the SDE the lookups read first and write ESI results back to.
// *sde.Store satisfies it, and a nil *sde.Store does too: its methods are
// nil-safe, so a lookup then reads through to ESI.
type staticSDE interface {
	Ancestries(ctx context.Context, userAgent string) ([]sde.Ancestry, error)
	Bloodlines(ctx context.Context, userAgent string) ([]sde.Bloodline, error)
	Races(ctx context.Context, userAgent string) ([]sde.Race, error)
	Factions(ctx context.Context, userAgent string) ([]sde.Faction, error)
	Category(ctx context.Context, userAgent string, id int64) (sde.Category, bool, error)
	PutCategory(sde.Category) error
	CategoryIDs(ctx context.Context, userAgent string) ([]int64, error)
	Group(ctx context.Context, userAgent string, id int64) (sde.Group, bool, error)
	PutGroup(sde.Group) error
	GroupIDs(ctx context.Context, userAgent string) ([]int64, error)
	Type(ctx context.Context, userAgent string, id int64) (sde.Type, bool, error)
	PutType(sde.Type) error
	TypeIDs(ctx context.Context, userAgent string) ([]int64, error)
	Graphic(ctx context.Context, userAgent string, id int64) (sde.Graphic, bool, error)
	PutGraphic(sde.Graphic) error
	GraphicIDs(ctx context.Context, userAgent string) ([]int64, error)
	Region(ctx context.Context, userAgent string, id int64) (sde.Region, bool, error)
	PutRegion(sde.Region) error
	RegionIDs(ctx context.Context, userAgent string) ([]int64, error)
	Constellation(ctx context.Context, userAgent string, id int64) (sde.Constellation, bool, error)
	PutConstellation(sde.Constellation) error
	ConstellationIDs(ctx context.Context, userAgent string) ([]int64, error)
	System(ctx context.Context, userAgent string, id int64) (sde.System, bool, error)
	PutSystem(sde.System) error
	SystemIDs(ctx context.Context, userAgent string) ([]int64, error)
	AsteroidBelt(ctx context.Context, userAgent string, id int64) (sde.AsteroidBelt, bool, error)
	PutAsteroidBelt(sde.AsteroidBelt) error
	Moon(ctx context.Context, userAgent string, id int64) (sde.Moon, bool, error)
	PutMoon(sde.Moon) error
	Planet(ctx context.Context, userAgent string, id int64) (sde.Planet, bool, error)
	PutPlanet(sde.Planet) error
	Stargate(ctx context.Context, userAgent string, id int64) (sde.Stargate, bool, error)
	PutStargate(sde.Stargate) error
	Star(ctx context.Context, userAgent string, id int64) (sde.Star, bool, error)
	PutStar(sde.Star) error
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	PutStation(sde.Station) error
}

// publicESI is the public ESI calls the lookups make: the fallbacks on an SDE
// miss and the live tools, which never read the SDE.
type publicESI interface {
	UniverseAncestries(ctx context.Context) ([]esiapi.UniverseAncestriesGetInner, error)
	UniverseBloodlines(ctx context.Context) ([]esiapi.UniverseBloodlinesGetInner, error)
	UniverseRaces(ctx context.Context) ([]esiapi.UniverseRacesGetInner, error)
	UniverseFactions(ctx context.Context) ([]esiapi.UniverseFactionsGetInner, error)
	UniverseCategories(ctx context.Context) ([]int64, error)
	UniverseCategoryDetail(ctx context.Context, categoryID int64) (*esiapi.UniverseCategoriesCategoryIdGet, error)
	UniverseGroups(ctx context.Context, page int32) ([]int64, int32, error)
	UniverseGroupDetail(ctx context.Context, groupID int64) (*esiapi.UniverseGroupsGroupIdGet, error)
	UniverseTypes(ctx context.Context, page int32) ([]int64, int32, error)
	UniverseTypeDetail(ctx context.Context, typeID int64) (*esiapi.UniverseTypesTypeIdGet, error)
	UniverseGraphics(ctx context.Context) ([]int64, error)
	UniverseGraphicDetail(ctx context.Context, graphicID int64) (*esiapi.UniverseGraphicsGraphicIdGet, error)
	UniverseRegions(ctx context.Context) ([]int64, error)
	UniverseRegionDetail(ctx context.Context, regionID int64) (*esiapi.UniverseRegionsRegionIdGet, error)
	UniverseConstellations(ctx context.Context) ([]int64, error)
	UniverseConstellationDetail(ctx context.Context, constellationID int64) (*esiapi.UniverseConstellationsConstellationIdGet, error)
	UniverseSystems(ctx context.Context) ([]int64, error)
	UniverseSystemDetail(ctx context.Context, systemID int64) (*esiapi.UniverseSystemsSystemIdGet, error)
	UniverseAsteroidBeltDetail(ctx context.Context, asteroidBeltID int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error)
	UniverseMoonDetail(ctx context.Context, moonID int64) (*esiapi.UniverseMoonsMoonIdGet, error)
	UniversePlanetDetail(ctx context.Context, planetID int64) (*esiapi.UniversePlanetsPlanetIdGet, error)
	UniverseStargateDetail(ctx context.Context, stargateID int64) (*esiapi.UniverseStargatesStargateIdGet, error)
	UniverseStarDetail(ctx context.Context, starID int64) (*esiapi.UniverseStarsStarIdGet, error)
	UniverseStationDetail(ctx context.Context, stationID int64) (*esiapi.UniverseStationsStationIdGet, error)
	UniverseSystemJumps(ctx context.Context) ([]esiapi.UniverseSystemJumpsGetInner, error)
	systemKillsESI
	UniverseIDsByName(ctx context.Context, names []string) (*esiapi.UniverseIdsPost, error)
	namesESI
}

// Service holds the universe operations. The static ones (ancestries,
// bloodlines, races, factions, categories, groups, types and graphics) read the
// SDE first and fall back to a live ESI call on a miss, writing the result
// back; jumps, kills and the two resolvers are always live.
type Service struct {
	sde       staticSDE
	open      func() publicESI
	userAgent string
}

// New returns a Service. cache is the SDE, open builds the public ESI client
// and userAgent is the one every SDE call carries. It is generic so callers
// outside the package can pass concrete values without naming the unexported
// interfaces.
func New[S staticSDE, P publicESI](cache S, open func() P, userAgent string) *Service {
	return &Service{
		sde:       cache,
		open:      func() publicESI { return open() },
		userAgent: userAgent,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	const public = " (public data, no character required)."
	return []operation.Operation{
		operation.New("list_universe_ancestries", "List every character ancestry"+public, operation.Read, s.ListAncestries),
		operation.New("list_universe_bloodlines", "List every character bloodline"+public, operation.Read, s.ListBloodlines),
		operation.New("list_universe_races", "List every character race"+public, operation.Read, s.ListRaces),
		operation.New("list_universe_factions", "List every NPC faction"+public, operation.Read, s.ListFactions),
		operation.New("list_universe_categories", "List every item category ID"+public, operation.Read, s.ListCategories),
		operation.New("get_universe_category", "Get an item category's name, published state, and member group IDs"+public, operation.Read, s.GetCategory),
		operation.New("list_universe_groups", "List every item group ID, paginated"+public, operation.Read, s.ListGroups),
		operation.New("get_universe_group", "Get an item group's name, category, published state, and member type IDs"+public, operation.Read, s.GetGroup),
		operation.New("list_universe_types", "List every item type ID, paginated"+public, operation.Read, s.ListTypes),
		operation.New("get_universe_type", "Get an item type's full detail: name, group, dogma attributes/effects, and physical stats"+public, operation.Read, s.GetType),
		operation.New("list_universe_graphics", "List every graphic ID"+public, operation.Read, s.ListGraphics),
		operation.New("get_universe_graphic", "Get a graphic's collision/graphic files, icon folder, and Space Object Factory (SOF) DNA/hull/race/faction names"+public, operation.Read, s.GetGraphic),
		operation.New("list_universe_regions", "List every region ID"+public, operation.Read, s.ListRegions),
		operation.New("get_universe_region", "Get a region's name, description, and member constellation IDs"+public, operation.Read, s.GetRegion),
		operation.New("list_universe_constellations", "List every constellation ID"+public, operation.Read, s.ListConstellations),
		operation.New("get_universe_constellation", "Get a constellation's name, region, position, and member system IDs"+public, operation.Read, s.GetConstellation),
		operation.New("list_universe_systems", "List every solar system ID"+public, operation.Read, s.ListSystems),
		operation.New("get_universe_system", "Get a solar system's name, constellation, position, security status/class, star, stargates, stations, and planets"+public, operation.Read, s.GetSystem),
		operation.New("get_universe_asteroid_belt", "Get an asteroid belt's name, position, and solar system"+public, operation.Read, s.GetAsteroidBelt),
		operation.New("get_universe_moon", "Get a moon's name, position, and solar system"+public, operation.Read, s.GetMoon),
		operation.New("get_universe_planet", "Get a planet's name, type, position, and solar system"+public, operation.Read, s.GetPlanet),
		operation.New("get_universe_stargate", "Get a stargate's name, type, position, solar system, and destination"+public, operation.Read, s.GetStargate),
		operation.New("get_universe_star", "Get a star's age, luminosity, name, radius, solar system, spectral class, temperature, and type"+public, operation.Read, s.GetStar),
		operation.New("get_universe_station", "Get a station's name, type, position, solar system, owner, services, and docking/reprocessing stats"+public, operation.Read, s.GetStation),
		operation.New("list_universe_system_jumps", "List ship jump activity per solar system over the last hour"+public, operation.Read, s.SystemJumps),
		operation.New("list_universe_system_kills", "List NPC/pod/ship kill activity per solar system over the last hour"+public, operation.Read, s.SystemKills),
		operation.New("resolve_universe_ids", "Resolve a list of names to IDs, grouped by category: agents, alliances, characters, constellations, corporations, factions, inventory types, regions, stations, and systems. Names ESI can't match are simply omitted from the response, not reported as errors. Accepts 1-500 names per call"+public, operation.Read, s.ResolveIDs),
		operation.New("resolve_universe_names", "Resolve a list of IDs to their names and categories. Accepts 1-1000 IDs per call"+public, operation.Read, s.ResolveNames),
	}
}

// --- the read-through helpers ---

// readThrough reads one record from the SDE and, on a miss, from ESI, writing
// the ESI record back. An SDE error is returned and never falls back to ESI.
// A failed write-back is logged as a warning and the record still returned:
// the cache is an optimisation, and ESI already answered. what and idKey word
// that warning, and id is the record's ID.
//
// Best-effort exception (CLAUDE.md, the read-through ESI fallback on an sde/
// miss): the write-back error is logged and dropped.
func readThrough[R any](
	ctx context.Context, what, idKey string, id func(R) int64,
	get func() (R, bool, error), fetch func() (R, error), put func(R) error,
) (R, error) {
	var zero R
	rec, ok, err := get()
	if err != nil {
		return zero, fmt.Errorf("read sde cache: %w", err)
	}
	if ok {
		return rec, nil
	}
	rec, err = fetch()
	if err != nil {
		return zero, err
	}
	if err := put(rec); err != nil {
		slog.Default().WarnContext(ctx, "sde: failed to write read-through "+what+" into cache", idKey, id(rec), "error", err)
	}
	return rec, nil
}

// listRecords lists whole records from the SDE, or from ESI when the SDE has
// none. Nothing is written back: there is no per-record tool for these, and
// no Put. An SDE error never falls back to ESI.
func listRecords[S, E, O any](
	cached func() ([]S, error), fetch func() ([]E, error),
	fromSDE func(S) O, fromESI func(*E) O,
) ([]O, error) {
	rows, err := cached()
	if err != nil {
		return nil, fmt.Errorf("read sde cache: %w", err)
	}
	if len(rows) == 0 {
		fetched, err := fetch()
		if err != nil {
			return nil, err
		}
		out := make([]O, len(fetched))
		for i := range fetched {
			out[i] = fromESI(&fetched[i])
		}
		return out, nil
	}
	out := make([]O, len(rows))
	for i, r := range rows {
		out[i] = fromSDE(r)
	}
	return out, nil
}

// listIDs lists every ID at once from the SDE, or from ESI when the SDE has
// none. It does not page: ESI's own unpaged list endpoints (categories,
// graphics, regions, ...) return everything, and so does this.
func listIDs(cached func() ([]int64, error), fetch func() ([]int64, error)) ([]int64, error) {
	ids, err := cached()
	if err != nil {
		return nil, fmt.Errorf("read sde cache: %w", err)
	}
	if len(ids) > 0 {
		return ids, nil
	}
	return fetch()
}

// listPageSize is ESI's own page size for its large universe list endpoints
// (verified live against /universe/groups/?page=1: x-pages 2 for about 1,700
// groups, 1,000 IDs on page 1). An SDE hit serves every ID unpaginated, so
// this lets the read-through replicate ESI's pagination instead of changing
// the tool's contract.
const listPageSize = 1000

// listIDPage lists one page of IDs, listPageSize to a page, from the SDE, or
// from ESI (its page and total passed through) when the SDE has none. A page
// of 0 or less is page 1; a page past the end is empty.
func listIDPage(page int32, cached func() ([]int64, error), fetch func(page int32) ([]int64, int32, error)) ([]int64, int32, error) {
	ids, err := cached()
	if err != nil {
		return nil, 0, fmt.Errorf("read sde cache: %w", err)
	}
	if len(ids) == 0 {
		return fetch(page)
	}
	pageIDs, totalPages := paginateIDs(ids, page)
	return pageIDs, totalPages, nil
}

// paginateIDs slices a full ID list the way ESI's own paginated list endpoints
// would. page <= 0 means page 1.
func paginateIDs(ids []int64, page int32) ([]int64, int32) {
	if page <= 0 {
		page = 1
	}
	totalPages := int32((len(ids) + listPageSize - 1) / listPageSize)
	if totalPages == 0 {
		totalPages = 1
	}
	start := int(page-1) * listPageSize
	if start >= len(ids) {
		return []int64{}, totalPages
	}
	end := min(start+listPageSize, len(ids))
	return ids[start:end], totalPages
}

// pageOrOne is the page a paged list reports: 1 when none was asked for.
func pageOrOne(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}

// --- list_universe_ancestries ---

type Ancestry struct {
	ID               int64   `json:"id"`
	BloodlineID      int64   `json:"bloodlineId"`
	Description      string  `json:"description"`
	Name             string  `json:"name"`
	IconID           *int64  `json:"iconId,omitempty"`
	ShortDescription *string `json:"shortDescription,omitempty"`
}

type ListAncestriesInput struct{}
type ListAncestriesOutput struct {
	Ancestries []Ancestry `json:"ancestries"`
}

// ListAncestries lists every character ancestry.
func (s *Service) ListAncestries(ctx context.Context, _ ListAncestriesInput) (ListAncestriesOutput, error) {
	client := s.open()
	ancestries, err := listRecords(
		func() ([]sde.Ancestry, error) { return s.sde.Ancestries(ctx, s.userAgent) },
		func() ([]esiapi.UniverseAncestriesGetInner, error) { return client.UniverseAncestries(ctx) },
		func(a sde.Ancestry) Ancestry {
			return Ancestry{ID: a.ID, BloodlineID: a.BloodlineID, Description: a.Description, Name: a.Name, IconID: a.IconID, ShortDescription: a.ShortDescription}
		},
		func(a *esiapi.UniverseAncestriesGetInner) Ancestry {
			return Ancestry{ID: a.Id, BloodlineID: a.BloodlineId, Description: a.Description, Name: a.Name, IconID: a.IconId, ShortDescription: a.ShortDescription}
		},
	)
	if err != nil {
		return ListAncestriesOutput{}, fmt.Errorf("list universe ancestries: %w", err)
	}
	return ListAncestriesOutput{Ancestries: ancestries}, nil
}

// --- list_universe_bloodlines ---

type Bloodline struct {
	ID            int64  `json:"id"`
	Charisma      int64  `json:"charisma"`
	CorporationID int64  `json:"corporationId"`
	Description   string `json:"description"`
	Intelligence  int64  `json:"intelligence"`
	Memory        int64  `json:"memory"`
	Name          string `json:"name"`
	Perception    int64  `json:"perception"`
	RaceID        int64  `json:"raceId"`
	ShipTypeID    int64  `json:"shipTypeId"`
	Willpower     int64  `json:"willpower"`
}

type ListBloodlinesInput struct{}
type ListBloodlinesOutput struct {
	Bloodlines []Bloodline `json:"bloodlines"`
}

// ListBloodlines lists every character bloodline.
func (s *Service) ListBloodlines(ctx context.Context, _ ListBloodlinesInput) (ListBloodlinesOutput, error) {
	client := s.open()
	bloodlines, err := listRecords(
		func() ([]sde.Bloodline, error) { return s.sde.Bloodlines(ctx, s.userAgent) },
		func() ([]esiapi.UniverseBloodlinesGetInner, error) { return client.UniverseBloodlines(ctx) },
		func(b sde.Bloodline) Bloodline {
			var shipTypeID int64
			if b.ShipTypeID != nil {
				shipTypeID = *b.ShipTypeID
			}
			return Bloodline{
				ID: b.ID, Charisma: b.Charisma, CorporationID: b.CorporationID, Description: b.Description,
				Intelligence: b.Intelligence, Memory: b.Memory, Name: b.Name, Perception: b.Perception,
				RaceID: b.RaceID, ShipTypeID: shipTypeID, Willpower: b.Willpower,
			}
		},
		func(b *esiapi.UniverseBloodlinesGetInner) Bloodline {
			return Bloodline{
				ID: b.BloodlineId, Charisma: b.Charisma, CorporationID: b.CorporationId, Description: b.Description,
				Intelligence: b.Intelligence, Memory: b.Memory, Name: b.Name, Perception: b.Perception,
				RaceID: b.RaceId, ShipTypeID: b.ShipTypeId, Willpower: b.Willpower,
			}
		},
	)
	if err != nil {
		return ListBloodlinesOutput{}, fmt.Errorf("list universe bloodlines: %w", err)
	}
	return ListBloodlinesOutput{Bloodlines: bloodlines}, nil
}

// --- list_universe_races ---

type Race struct {
	RaceID      int64  `json:"raceId"`
	AllianceID  *int64 `json:"allianceId,omitempty"`
	Description string `json:"description"`
	Name        string `json:"name"`
}

type ListRacesInput struct{}
type ListRacesOutput struct {
	Races []Race `json:"races"`
}

// ListRaces lists every character race.
func (s *Service) ListRaces(ctx context.Context, _ ListRacesInput) (ListRacesOutput, error) {
	client := s.open()
	races, err := listRecords(
		func() ([]sde.Race, error) { return s.sde.Races(ctx, s.userAgent) },
		func() ([]esiapi.UniverseRacesGetInner, error) { return client.UniverseRaces(ctx) },
		func(r sde.Race) Race {
			return Race{RaceID: r.ID, AllianceID: r.AllianceID, Description: r.Description, Name: r.Name}
		},
		func(r *esiapi.UniverseRacesGetInner) Race {
			// ESI's own schema documents alliance_id as always-present for a
			// race (a plain int64, never omitted), so the cache-miss path
			// always has a real value here.
			allianceID := r.AllianceId
			return Race{RaceID: r.RaceId, AllianceID: &allianceID, Description: r.Description, Name: r.Name}
		},
	)
	if err != nil {
		return ListRacesOutput{}, fmt.Errorf("list universe races: %w", err)
	}
	return ListRacesOutput{Races: races}, nil
}

// --- list_universe_factions ---

type Faction struct {
	FactionID            int64   `json:"factionId"`
	Description          string  `json:"description"`
	Name                 string  `json:"name"`
	IsUnique             *bool   `json:"isUnique,omitempty"`
	SizeFactor           float64 `json:"sizeFactor"`
	StationCount         int64   `json:"stationCount"`
	StationSystemCount   int64   `json:"stationSystemCount"`
	CorporationID        *int64  `json:"corporationId,omitempty"`
	MilitiaCorporationID *int64  `json:"militiaCorporationId,omitempty"`
	SolarSystemID        *int64  `json:"solarSystemId,omitempty"`
}

type ListFactionsInput struct{}
type ListFactionsOutput struct {
	Factions []Faction `json:"factions"`
}

// ListFactions lists every NPC faction. IsUnique is set only when ESI
// answered: the SDE has no source for it.
func (s *Service) ListFactions(ctx context.Context, _ ListFactionsInput) (ListFactionsOutput, error) {
	client := s.open()
	factions, err := listRecords(
		func() ([]sde.Faction, error) { return s.sde.Factions(ctx, s.userAgent) },
		func() ([]esiapi.UniverseFactionsGetInner, error) { return client.UniverseFactions(ctx) },
		func(f sde.Faction) Faction {
			return Faction{
				FactionID: f.ID, Description: f.Description, Name: f.Name, IsUnique: f.IsUnique,
				SizeFactor: f.SizeFactor, StationCount: f.StationCount, StationSystemCount: f.StationSystemCount,
				CorporationID: f.CorporationID, MilitiaCorporationID: f.MilitiaCorporationID, SolarSystemID: f.SolarSystemID,
			}
		},
		func(f *esiapi.UniverseFactionsGetInner) Faction {
			// ESI's UniverseFactions response always carries a real
			// isUnique value (goesi-openapi's generated model has it as a
			// plain, always-present bool) -- unlike a sqlite-served
			// Faction, this branch genuinely knows it.
			return Faction{
				FactionID: f.FactionId, Description: f.Description, Name: f.Name, IsUnique: &f.IsUnique,
				SizeFactor: f.SizeFactor, StationCount: f.StationCount, StationSystemCount: f.StationSystemCount,
				CorporationID: f.CorporationId, MilitiaCorporationID: f.MilitiaCorporationId, SolarSystemID: f.SolarSystemId,
			}
		},
	)
	if err != nil {
		return ListFactionsOutput{}, fmt.Errorf("list universe factions: %w", err)
	}
	return ListFactionsOutput{Factions: factions}, nil
}

// --- list_universe_categories / get_universe_category ---

type ListCategoriesInput struct{}
type ListCategoriesOutput struct {
	IDs []int64 `json:"ids"`
}

// ListCategories lists every item category ID, all at once.
func (s *Service) ListCategories(ctx context.Context, _ ListCategoriesInput) (ListCategoriesOutput, error) {
	client := s.open()
	ids, err := listIDs(
		func() ([]int64, error) { return s.sde.CategoryIDs(ctx, s.userAgent) },
		func() ([]int64, error) { return client.UniverseCategories(ctx) },
	)
	if err != nil {
		return ListCategoriesOutput{}, fmt.Errorf("list universe categories: %w", err)
	}
	return ListCategoriesOutput{IDs: ids}, nil
}

type Category struct {
	CategoryID int64   `json:"categoryId"`
	Name       string  `json:"name"`
	Published  bool    `json:"published"`
	GroupIDs   []int64 `json:"groupIds"`
}

type GetCategoryInput struct {
	CategoryID int64 `json:"categoryId" jsonschema:"the category ID to look up"`
}

// GetCategory returns one item category.
func (s *Service) GetCategory(ctx context.Context, in GetCategoryInput) (Category, error) {
	client := s.open()
	c, err := readThrough(ctx, "category", "categoryId", func(c sde.Category) int64 { return c.ID },
		func() (sde.Category, bool, error) { return s.sde.Category(ctx, s.userAgent, in.CategoryID) },
		func() (sde.Category, error) {
			detail, err := client.UniverseCategoryDetail(ctx, in.CategoryID)
			if err != nil {
				return sde.Category{}, err
			}
			return sde.Category{ID: detail.CategoryId, Name: detail.Name, Published: detail.Published, GroupIDs: detail.Groups}, nil
		},
		s.sde.PutCategory,
	)
	if err != nil {
		return Category{}, fmt.Errorf("get universe category: %w", err)
	}
	return Category{CategoryID: c.ID, Name: c.Name, Published: c.Published, GroupIDs: c.GroupIDs}, nil
}

// --- list_universe_groups / get_universe_group ---

type ListGroupsInput struct {
	Page int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListGroupsOutput struct {
	IDs        []int64 `json:"ids"`
	Page       int32   `json:"page"`
	TotalPages int32   `json:"totalPages"`
}

// ListGroups lists item group IDs, 1,000 to a page.
func (s *Service) ListGroups(ctx context.Context, in ListGroupsInput) (ListGroupsOutput, error) {
	client := s.open()
	ids, totalPages, err := listIDPage(in.Page,
		func() ([]int64, error) { return s.sde.GroupIDs(ctx, s.userAgent) },
		func(page int32) ([]int64, int32, error) { return client.UniverseGroups(ctx, page) },
	)
	if err != nil {
		return ListGroupsOutput{}, fmt.Errorf("list universe groups: %w", err)
	}
	return ListGroupsOutput{IDs: ids, Page: pageOrOne(in.Page), TotalPages: totalPages}, nil
}

type Group struct {
	GroupID    int64   `json:"groupId"`
	CategoryID int64   `json:"categoryId"`
	Name       string  `json:"name"`
	Published  bool    `json:"published"`
	TypeIDs    []int64 `json:"typeIds"`
}

type GetGroupInput struct {
	GroupID int64 `json:"groupId" jsonschema:"the group ID to look up"`
}

// GetGroup returns one item group.
func (s *Service) GetGroup(ctx context.Context, in GetGroupInput) (Group, error) {
	client := s.open()
	g, err := readThrough(ctx, "group", "groupId", func(g sde.Group) int64 { return g.ID },
		func() (sde.Group, bool, error) { return s.sde.Group(ctx, s.userAgent, in.GroupID) },
		func() (sde.Group, error) {
			detail, err := client.UniverseGroupDetail(ctx, in.GroupID)
			if err != nil {
				return sde.Group{}, err
			}
			return sde.Group{ID: detail.GroupId, CategoryID: detail.CategoryId, Name: detail.Name, Published: detail.Published, TypeIDs: detail.Types}, nil
		},
		s.sde.PutGroup,
	)
	if err != nil {
		return Group{}, fmt.Errorf("get universe group: %w", err)
	}
	return Group{GroupID: g.ID, CategoryID: g.CategoryID, Name: g.Name, Published: g.Published, TypeIDs: g.TypeIDs}, nil
}

// --- list_universe_types / get_universe_type ---

type ListTypesInput struct {
	Page int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListTypesOutput struct {
	IDs        []int64 `json:"ids"`
	Page       int32   `json:"page"`
	TotalPages int32   `json:"totalPages"`
}

// ListTypes lists item type IDs, 1,000 to a page.
func (s *Service) ListTypes(ctx context.Context, in ListTypesInput) (ListTypesOutput, error) {
	client := s.open()
	ids, totalPages, err := listIDPage(in.Page,
		func() ([]int64, error) { return s.sde.TypeIDs(ctx, s.userAgent) },
		func(page int32) ([]int64, int32, error) { return client.UniverseTypes(ctx, page) },
	)
	if err != nil {
		return ListTypesOutput{}, fmt.Errorf("list universe types: %w", err)
	}
	return ListTypesOutput{IDs: ids, Page: pageOrOne(in.Page), TotalPages: totalPages}, nil
}

// DynamicItemAttribute and DynamicItemEffect are a type's dogma attribute and
// effect, worded as the dogma tools word theirs.
type DynamicItemAttribute struct {
	AttributeID int64   `json:"attributeId"`
	Value       float64 `json:"value"`
}
type DynamicItemEffect struct {
	EffectID  int64 `json:"effectId"`
	IsDefault bool  `json:"isDefault"`
}

type Type struct {
	TypeID          int64                  `json:"typeId"`
	Name            string                 `json:"name"`
	Description     string                 `json:"description"`
	GroupID         int64                  `json:"groupId"`
	Published       bool                   `json:"published"`
	Capacity        *float64               `json:"capacity,omitempty"`
	GraphicID       *int64                 `json:"graphicId,omitempty"`
	IconID          *int64                 `json:"iconId,omitempty"`
	MarketGroupID   *int64                 `json:"marketGroupId,omitempty"`
	Mass            *float64               `json:"mass,omitempty"`
	PackagedVolume  *float64               `json:"packagedVolume,omitempty"`
	PortionSize     *int64                 `json:"portionSize,omitempty"`
	Radius          *float64               `json:"radius,omitempty"`
	Volume          *float64               `json:"volume,omitempty"`
	DogmaAttributes []DynamicItemAttribute `json:"dogmaAttributes,omitempty"`
	DogmaEffects    []DynamicItemEffect    `json:"dogmaEffects,omitempty"`
}

type GetTypeInput struct {
	TypeID int64 `json:"typeId" jsonschema:"the type ID to look up"`
}

// GetType returns one item type in full.
func (s *Service) GetType(ctx context.Context, in GetTypeInput) (Type, error) {
	client := s.open()
	t, err := readThrough(ctx, "type", "typeId", func(t sde.Type) int64 { return t.ID },
		func() (sde.Type, bool, error) { return s.sde.Type(ctx, s.userAgent, in.TypeID) },
		func() (sde.Type, error) {
			detail, err := client.UniverseTypeDetail(ctx, in.TypeID)
			if err != nil {
				return sde.Type{}, err
			}
			t := sde.Type{
				ID: detail.TypeId, GroupID: detail.GroupId, Name: detail.Name,
				Description: detail.Description, Published: detail.Published,
				Capacity: detail.Capacity, GraphicID: detail.GraphicId, IconID: detail.IconId, MarketGroupID: detail.MarketGroupId,
				Mass: detail.Mass, PackagedVolume: detail.PackagedVolume, PortionSize: detail.PortionSize, Radius: detail.Radius, Volume: detail.Volume,
			}
			if len(detail.DogmaAttributes) > 0 {
				t.DogmaAttributes = make([]sde.TypeDogmaAttribute, len(detail.DogmaAttributes))
				for i, a := range detail.DogmaAttributes {
					t.DogmaAttributes[i] = sde.TypeDogmaAttribute{AttributeID: a.AttributeId, Value: a.Value}
				}
			}
			if len(detail.DogmaEffects) > 0 {
				t.DogmaEffects = make([]sde.TypeDogmaEffect, len(detail.DogmaEffects))
				for i, e := range detail.DogmaEffects {
					t.DogmaEffects[i] = sde.TypeDogmaEffect{EffectID: e.EffectId, IsDefault: e.IsDefault}
				}
			}
			return t, nil
		},
		s.sde.PutType,
	)
	if err != nil {
		return Type{}, fmt.Errorf("get universe type: %w", err)
	}
	out := Type{
		TypeID: t.ID, Name: t.Name, Description: t.Description, GroupID: t.GroupID, Published: t.Published,
		Capacity: t.Capacity, GraphicID: t.GraphicID, IconID: t.IconID, MarketGroupID: t.MarketGroupID,
		Mass: t.Mass, PackagedVolume: t.PackagedVolume, PortionSize: t.PortionSize, Radius: t.Radius, Volume: t.Volume,
	}
	if len(t.DogmaAttributes) > 0 {
		out.DogmaAttributes = make([]DynamicItemAttribute, len(t.DogmaAttributes))
		for i, a := range t.DogmaAttributes {
			out.DogmaAttributes[i] = DynamicItemAttribute{AttributeID: a.AttributeID, Value: a.Value}
		}
	}
	if len(t.DogmaEffects) > 0 {
		out.DogmaEffects = make([]DynamicItemEffect, len(t.DogmaEffects))
		for i, e := range t.DogmaEffects {
			out.DogmaEffects[i] = DynamicItemEffect{EffectID: e.EffectID, IsDefault: e.IsDefault}
		}
	}
	return out, nil
}

// --- list_universe_graphics / get_universe_graphic ---

type ListGraphicsInput struct{}
type ListGraphicsOutput struct {
	IDs []int64 `json:"ids"`
}

// ListGraphics lists every graphic ID, all at once.
func (s *Service) ListGraphics(ctx context.Context, _ ListGraphicsInput) (ListGraphicsOutput, error) {
	client := s.open()
	ids, err := listIDs(
		func() ([]int64, error) { return s.sde.GraphicIDs(ctx, s.userAgent) },
		func() ([]int64, error) { return client.UniverseGraphics(ctx) },
	)
	if err != nil {
		return ListGraphicsOutput{}, fmt.Errorf("list universe graphics: %w", err)
	}
	return ListGraphicsOutput{IDs: ids}, nil
}

type Graphic struct {
	GraphicID      int64   `json:"graphicId"`
	CollisionFile  *string `json:"collisionFile,omitempty"`
	GraphicFile    *string `json:"graphicFile,omitempty"`
	IconFolder     *string `json:"iconFolder,omitempty"`
	SofDNA         *string `json:"sofDna,omitempty"`
	SofFactionName *string `json:"sofFactionName,omitempty"`
	SofHullName    *string `json:"sofHullName,omitempty"`
	SofRaceName    *string `json:"sofRaceName,omitempty"`
}

type GetGraphicInput struct {
	GraphicID int64 `json:"graphicId" jsonschema:"the graphic ID to look up"`
}

// GetGraphic returns one graphic.
func (s *Service) GetGraphic(ctx context.Context, in GetGraphicInput) (Graphic, error) {
	client := s.open()
	// CollisionFile has no SDE source and no esi-scrape source either --
	// confirmed absent from all 6051 graphics.jsonl records AND from every
	// record in the esi-scrape mirror of ESI's own live responses, so it is
	// not a sourcing gap this migration can close: it's only available
	// fresh off a cache-miss ESI call, and is the one permanent
	// field drop left in the design spec's field-drop table. It is
	// therefore filled on a miss and never written back.
	var collisionFile *string
	g, err := readThrough(ctx, "graphic", "graphicId", func(g sde.Graphic) int64 { return g.ID },
		func() (sde.Graphic, bool, error) { return s.sde.Graphic(ctx, s.userAgent, in.GraphicID) },
		func() (sde.Graphic, error) {
			detail, err := client.UniverseGraphicDetail(ctx, in.GraphicID)
			if err != nil {
				return sde.Graphic{}, err
			}
			collisionFile = detail.CollisionFile
			return sde.Graphic{
				ID: detail.GraphicId, GraphicFile: detail.GraphicFile, IconFolder: detail.IconFolder, SofDNA: detail.SofDna,
				SofFactionName: detail.SofFationName, SofHullName: detail.SofHullName, SofRaceName: detail.SofRaceName,
			}, nil
		},
		s.sde.PutGraphic,
	)
	if err != nil {
		return Graphic{}, fmt.Errorf("get universe graphic: %w", err)
	}
	return Graphic{
		GraphicID: g.ID, CollisionFile: collisionFile, GraphicFile: g.GraphicFile, IconFolder: g.IconFolder,
		SofDNA: g.SofDNA, SofFactionName: g.SofFactionName, SofHullName: g.SofHullName, SofRaceName: g.SofRaceName,
	}, nil
}
