package mcp

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// plannerContactsESI is the contact calls route planning reads standings
// through; contact.ListCharacter, ListCorporation and ListAlliance take them.
type plannerContactsESI interface {
	CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
	CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
	AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
}

// characterSkillsESI is the ESI call the planner reads a character's skills
// with; skill.ListCharacter takes it.
type characterSkillsESI interface {
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
}

// characterImplantsESI is the ESI call the planner reads a character's
// implants with; clone.ReadImplants takes it.
type characterImplantsESI interface {
	CharacterImplants(ctx context.Context) ([]int64, error)
}

// assetNamesESI is the ESI call that reads the custom names of a character's
// items; the planner family names a character's ships and containers through
// it.
type assetNamesESI interface {
	AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

// corporationAssetNamesESI is the ESI call that reads the custom names of a
// corporation's items; the planner family names its containers through it.
type corporationAssetNamesESI interface {
	CorporationAssetNames(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

// characterIndustryJobsESI, corporationIndustryJobsESI, characterBlueprintsESI
// and corporationBlueprintsESI are the ESI calls the planner reads industry
// jobs and blueprints through; build.ListCharacterIndustryJobs and its
// siblings make them.
type characterIndustryJobsESI interface {
	CharacterIndustryJobs(ctx context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error)
}

type corporationIndustryJobsESI interface {
	CorporationIndustryJobs(ctx context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error)
}

type characterBlueprintsESI interface {
	CharacterBlueprints(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error)
}

type corporationBlueprintsESI interface {
	CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

// industrySystemsESI is the public ESI call the planner reads cost indices
// through; build.ListIndustrySystems makes it.
type industrySystemsESI interface {
	IndustrySystems(ctx context.Context) ([]esiapi.IndustrySystemsGetInner, error)
}

// assetsESI is the ESI call that reads a character's assets; the planner
// family reads them through asset.ListAssets.
type assetsESI interface {
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
}

// corporationAssetsESI is the ESI call that reads a corporation's assets; the
// planner family reads them through asset.ListCorporationAssets.
type corporationAssetsESI interface {
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
}

// plannerClient is the authenticated ESI calls the planner's reads make:
// skills, contacts for standings, structure markets, implants,
// industry jobs, blueprints and assets, each interface declared beside the
// function that uses it. A handler whose own reads need more declares an
// interface that embeds it.
type plannerClient interface {
	characterSkillsESI
	plannerContactsESI
	plannerStructureOrdersESI
	characterImplantsESI
	characterIndustryJobsESI
	corporationIndustryJobsESI
	characterBlueprintsESI
	corporationBlueprintsESI
	assetsESI
	corporationAssetsESI
	assetNamesESI
	corporationAssetNamesESI
}

// plannerPublicClient is the public ESI calls the planner's reads make:
// sovereignty, incursions, kills, affiliations, prices, indices, order books
// and name lookups.
type plannerPublicClient interface {
	// SovereigntySystems is the sovereignty map route planning reads.
	SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
	// Incursions is the incursion list route planning reads.
	Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
	// UniverseSystemKills is what universe.ListSystemKills calls.
	UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
	plannerPricesESI
	industrySystemsESI
	plannerOrdersESI
	// UniverseNamesByID is what universe.ResolveNames calls.
	UniverseNamesByID(ctx context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error)
	// CharacterAffiliations is what character.Affiliations calls.
	CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
}

// plannerConfig is the config calls the planner family makes.
type plannerConfig interface {
	Load() (config.Config, error)
	Path() string
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// plannerSDE is the SDE calls the planner family makes.
type plannerSDE interface {
	AttributeInfos(ctx context.Context, userAgent string) (map[int64]sde.AttributeInfo, error)
	Blueprint(ctx context.Context, userAgent string, blueprintTypeID int64) (sde.Blueprint, bool, error)
	BlueprintSourcesForActivity(ctx context.Context, userAgent string, productTypeID, activityID int64) ([]sde.BlueprintSource, error)
	BlueprintsForProduct(ctx context.Context, userAgent string, productTypeID int64) ([]sde.BlueprintSource, error)
	CompressedOres(ctx context.Context, userAgent string) ([]sde.Ore, error)
	DogmaTypes(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.DogmaType, error)
	IndustryModifiers(ctx context.Context, userAgent string, typeID int64) ([]sde.IndustryModifierSource, error)
	NPCStationIndustryData(ctx context.Context, userAgent string, stationID int64) (sde.NPCStationIndustry, bool, error)
	PublishedTypesInGroups(ctx context.Context, userAgent string, groupIDs []int64) ([]sde.TypeBasic, error)
	PublishedTypesWithEffect(ctx context.Context, userAgent, effectName string) ([]sde.TypeBasic, error)
	RigInfo(ctx context.Context, userAgent string, typeID int64) (sde.Rig, bool, error)
	routingSDE
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	TargetFilters(ctx context.Context, userAgent string) (map[int64]sde.TargetFilter, error)
	Type(ctx context.Context, userAgent string, id int64) (sde.Type, bool, error)
	TypeAttributes(ctx context.Context, userAgent string, typeID int64) (map[int64]float64, error)
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
}

// plannerOpener makes the planner's non-generic opener from a handler's
// generic one: C is constrained to satisfy plannerClient, so the compiler
// checks that the client a caller supplies has the calls the planner makes.
func plannerOpener[C plannerClient](open func(ctx context.Context, characterID int32) (C, error)) func(ctx context.Context, characterID int32) (plannerClient, error) {
	return func(ctx context.Context, characterID int32) (plannerClient, error) {
		c, err := open(ctx, characterID)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
}

// plannerPublicOpener is plannerOpener for public clients.
func plannerPublicOpener[C plannerPublicClient](open func() C) func() plannerPublicClient {
	return func() plannerPublicClient { return open() }
}

// plannerPricesESI is the public ESI call the planner reads adjusted prices
// through; trade.Prices makes it.
type plannerPricesESI interface {
	MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
}

// plannerOrdersESI is the public ESI call the planner reads region order
// books through; trade.Pricer makes it.
type plannerOrdersESI interface {
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

// plannerStructureOrdersESI is the ESI call the planner reads structure
// markets through; trade.Pricer makes it.
type plannerStructureOrdersESI interface {
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
}

// routingSDE is the SDE calls Routing makes.
type routingSDE interface {
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
	StargateConnections(ctx context.Context, userAgent string) ([][2]int64, error)
}

// Routing looks up solar systems and builds the stargate graph routes are
// planned on, reading each from the SDE once. Every planner has one; it is
// exported so the trade hub operations measure jumps on the same graph.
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

// planner gathers SDE, ESI and config inputs for the industry tools and
// caches them for the life of one tool call.
type planner struct {
	userAgent     string
	openESI       func(ctx context.Context, characterID int32) (plannerClient, error)
	openPublicESI func() plannerPublicClient
	store         plannerConfig
	sde           plannerSDE

	// Routing looks up solar systems and holds the stargate graph.
	*Routing
	// prices reads hubs, order books and quotes.
	prices *trade.Pricer

	mu       sync.Mutex
	recipes  map[int64]*industry.Recipe // nil value = not buildable
	basics   map[int64]sde.TypeBasic
	filters  map[int64]industry.TargetFilter
	adjusted map[int64]float64
	indices  map[int64]map[string]float64
	skillsBy map[int32]map[int64]int
}

func newPlanner(userAgent string, openESI func(ctx context.Context, characterID int32) (plannerClient, error), openPublicESI func() plannerPublicClient, store plannerConfig, sdeStore plannerSDE) *planner {
	p := &planner{userAgent: userAgent, openESI: openESI, openPublicESI: openPublicESI, store: store, sde: sdeStore,
		Routing: NewRouting(userAgent, sdeStore),
		recipes: map[int64]*industry.Recipe{}, basics: map[int64]sde.TypeBasic{}, skillsBy: map[int32]map[int64]int{}}
	// The openers are read through p on each call, so tests that replace them
	// reach the Pricer too.
	p.prices = trade.NewPricer(userAgent, p.esi, func() plannerPublicClient { return p.openPublicESI() }, store, sdeStore)
	return p
}

// hub looks up a saved trade hub; an empty name is the first one.
func (p *planner) hub(name string) (config.HubProfile, error) { return p.prices.Hub(name) }

// quote prices items at a hub, on books when the caller has read them.
func (p *planner) quote(ctx context.Context, hub config.HubProfile, items []industry.TypeQty, books map[int64][]market.Order) ([]trade.QuoteLine, error) {
	list := make([]trade.Item, len(items))
	for i, it := range items {
		list[i] = trade.Item{TypeID: it.TypeID, Quantity: it.Quantity}
	}
	return p.prices.Quote(ctx, hub, list, books)
}

// resolveItems looks up the type IDs of items given by name.
func (p *planner) resolveItems(ctx context.Context, items []trade.ItemInput) ([]industry.TypeQty, error) {
	list, err := p.prices.ResolveItems(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]industry.TypeQty, len(list))
	for i, it := range list {
		out[i] = industry.TypeQty{TypeID: it.TypeID, Quantity: it.Quantity}
	}
	return out, nil
}

// resolveType looks up one item's type ID by name.
func (p *planner) resolveType(ctx context.Context, name string) (int64, error) {
	ids, err := p.sde.TypesByName(ctx, p.ua(), []string{name})
	if err != nil {
		return 0, err
	}
	if ids[name] == 0 {
		return 0, fmt.Errorf("unknown item %q", name)
	}
	return ids[name], nil
}

func (p *planner) ua() string { return p.userAgent }

// ships returns the ship service over the planner's sources, for the
// planners that read an owned ship or work out a hold.
func (p *planner) ships() *ship.Service { return ship.New(p.esi, p.store, p.sde, p.userAgent) }

// esi opens a character's authenticated ESI client. The opener's error
// already says which character, so it is returned as is.
func (p *planner) esi(ctx context.Context, characterID int32) (plannerClient, error) {
	return p.openESI(ctx, characterID)
}

// requireCharacter fails unless the character is logged in to neat.
func (p *planner) requireCharacter(id int32) error {
	found, err := characterExists(p.store, id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("character %d: %w", id, ErrCharacterNotFound)
	}
	return nil
}

// typeBasics loads and caches basic type data.
func (p *planner) typeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	p.mu.Lock()
	// A set, not slices.Contains: callers such as list_haul_ships pass one
	// ID per asset, tens of thousands with many repeats.
	var missing []int64
	seen := make(map[int64]bool)
	for _, id := range ids {
		if _, ok := p.basics[id]; !ok && !seen[id] {
			seen[id] = true
			missing = append(missing, id)
		}
	}
	p.mu.Unlock()
	if len(missing) > 0 {
		got, err := p.sde.TypeBasics(ctx, p.ua(), missing)
		if err != nil {
			return nil, err
		}
		p.mu.Lock()
		maps.Copy(p.basics, got)
		p.mu.Unlock()
	}
	out := make(map[int64]sde.TypeBasic, len(ids))
	p.mu.Lock()
	for _, id := range ids {
		if b, ok := p.basics[id]; ok {
			out[id] = b
		}
	}
	p.mu.Unlock()
	return out, nil
}

func (p *planner) typeName(ctx context.Context, id int64) string {
	b, err := p.typeBasics(ctx, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	return b[id].Name
}

// skills returns a character's active skill levels.
func (p *planner) skills(ctx context.Context, characterID int32) (map[int64]int, error) {
	if s, ok := p.skillsBy[characterID]; ok {
		return s, nil
	}
	if err := p.requireCharacter(characterID); err != nil {
		return nil, err
	}
	client, err := p.esi(ctx, characterID)
	if err != nil {
		// The opener's error already names the character.
		return nil, fmt.Errorf("read skills: %w", err)
	}
	raw, _, _, err := skill.ListCharacter(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("skills of %d: %w", characterID, err)
	}
	m := make(map[int64]int, len(raw))
	for _, s := range raw {
		m[s.SkillID] = int(s.ActiveSkillLevel)
	}
	p.skillsBy[characterID] = m
	return m, nil
}

func (p *planner) characterName(id int32) string {
	cfg, err := p.store.Load()
	if err == nil {
		for _, c := range cfg.Characters {
			if c.ID == id {
				return c.Name
			}
		}
	}
	return fmt.Sprintf("character %d", id)
}

func sortedKeys[V any](m map[int64]V) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// configUpdater is the config call the delete tools make: change saved
// state under the store's lock.
type configUpdater interface {
	Update(change func(*config.Config) error) ([]config.Change, error)
}

type ProfileNameInput struct {
	Name string `json:"name" jsonschema:"the profile's name"`
}

type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

func deleteProfileHandler(store configUpdater, del func(*config.Config, string) error) mcpsdk.ToolHandlerFor[ProfileNameInput, DeletedOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ProfileNameInput) (*mcpsdk.CallToolResult, DeletedOutput, error) {
		if _, err := store.Update(func(cfg *config.Config) error { return del(cfg, in.Name) }); err != nil {
			return nil, DeletedOutput{}, err
		}
		return nil, DeletedOutput{Deleted: in.Name}, nil
	}
}
