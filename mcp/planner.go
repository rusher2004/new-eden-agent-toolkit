package mcp

import (
	"context"
	"slices"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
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
// with; skill.ActiveLevels takes it.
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
	Blueprint(ctx context.Context, userAgent string, blueprintTypeID int64) (sde.Blueprint, bool, error)
	BlueprintsForProduct(ctx context.Context, userAgent string, productTypeID int64) ([]sde.BlueprintSource, error)
	CompressedOres(ctx context.Context, userAgent string) ([]sde.Ore, error)
	IndustryModifiers(ctx context.Context, userAgent string, typeID int64) ([]sde.IndustryModifierSource, error)
	NPCStationIndustryData(ctx context.Context, userAgent string, stationID int64) (sde.NPCStationIndustry, bool, error)
	RigInfo(ctx context.Context, userAgent string, typeID int64) (sde.Rig, bool, error)
	// RoutingSystems and StargateConnections are what route.Routing calls.
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
	StargateConnections(ctx context.Context, userAgent string) ([][2]int64, error)
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	TargetFilters(ctx context.Context, userAgent string) (map[int64]sde.TargetFilter, error)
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

// planner gathers SDE, ESI and config inputs for the industry tools still in
// this package. The reads the build package's own operations share are its
// Planner's, which remembers them for the life of one tool call.
type planner struct {
	*build.Planner

	userAgent     string
	openESI       func(ctx context.Context, characterID int32) (plannerClient, error)
	openPublicESI func() plannerPublicClient
	store         plannerConfig
	sde           plannerSDE
}

func newPlanner(userAgent string, openESI func(ctx context.Context, characterID int32) (plannerClient, error), openPublicESI func() plannerPublicClient, store plannerConfig, sdeStore plannerSDE) *planner {
	p := &planner{userAgent: userAgent, openESI: openESI, openPublicESI: openPublicESI, store: store, sde: sdeStore}
	// The openers are read through p on each call, so tests that replace them
	// reach the build package's reads too.
	p.Planner = build.NewPlanner(userAgent, p.esi, func() plannerPublicClient { return p.openPublicESI() }, store, sdeStore)
	return p
}

// resolveItems looks up the type IDs of items given by name.
func (p *planner) resolveItems(ctx context.Context, items []trade.ItemInput) ([]industry.TypeQty, error) {
	list, err := p.Prices.ResolveItems(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]industry.TypeQty, len(list))
	for i, it := range list {
		out[i] = industry.TypeQty{TypeID: it.TypeID, Quantity: it.Quantity}
	}
	return out, nil
}

// routeSources is what route.PlanRoute reads through, on the planner's own
// per-call memos.
func (p *planner) routeSources() route.Sources {
	public := p.openPublicESI()
	return route.Sources{
		UserAgent: p.userAgent, Routing: p.Routing, SDE: p.sde, Public: public, Config: p.store,
		Skills: p.Skills, TypeBasics: p.TypeBasics,
		BadStanding: func(ctx context.Context, pilotID int32) (map[int64]bool, error) {
			return route.BadStandingAlliances(ctx, p.esi, public, pilotID)
		},
	}
}

// haulSources is what haul.Plan reads through, on the planner's own per-call
// memos.
func (p *planner) haulSources() haul.Sources {
	return haul.Sources{Route: p.routeSources(), Prices: p.Prices}
}

// esi opens a character's authenticated ESI client. The opener's error
// already says which character, so it is returned as is.
func (p *planner) esi(ctx context.Context, characterID int32) (plannerClient, error) {
	return p.openESI(ctx, characterID)
}

func sortedKeys[V any](m map[int64]V) []int64 {
	out := make([]int64, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
