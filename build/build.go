// Package build answers industry questions: a character's or corporation's
// industry jobs and blueprints, every industry facility and system cost index,
// the facility profiles saved in neat's config with the bonuses they resolve
// to, who can build what, what jobs, research, invention and reprocessing cost
// and yield, what blueprints and materials are owned, the cheapest ore for a
// mineral need, and a whole build planned from hub to product. The calculations
// themselves are in the industry package; this one gathers their inputs. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package build

import (
	"context"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// characterESI is the ESI calls Service makes as a logged-in character: jobs
// and blueprints, skills and implants, a player structure's market, the assets
// stock and containers are found in, and the contacts a route avoids bad
// standings by.
type characterESI interface {
	characterJobsESI
	corporationJobsESI
	characterBlueprintsESI
	corporationBlueprintsESI
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
	CharacterImplants(ctx context.Context) ([]int64, error)
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
	AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
	CorporationAssetNames(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
	CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
	CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
	AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
}

// publicESI is the public ESI calls Service makes: facilities, cost indices,
// adjusted prices and order books, and the state of space a haul is routed
// through.
type publicESI interface {
	industrySystemsESI
	IndustryFacilities(ctx context.Context) ([]esiapi.IndustryFacilitiesGetInner, error)
	MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
	CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
	SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
	Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
	UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
}

// configStore is the config calls Service makes: Load for the logged-in check
// and the saved profiles, Update to change a profile under the store's lock.
// *config.Store satisfies it.
type configStore interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// typeNames resolves type IDs to names for the additive *TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves region, system and station IDs to names for the
// additive *Name fields.
type placeNames interface {
	RegionNames(ctx context.Context, ids []int64) map[int64]string
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// staticSDE is the SDE calls Service makes. *sde.Store satisfies it.
type staticSDE interface {
	Blueprint(ctx context.Context, userAgent string, blueprintTypeID int64) (sde.Blueprint, bool, error)
	BlueprintsForProduct(ctx context.Context, userAgent string, productTypeID int64) ([]sde.BlueprintSource, error)
	BlueprintSourcesForActivity(ctx context.Context, userAgent string, productTypeID, activityID int64) ([]sde.BlueprintSource, error)
	CompressedOres(ctx context.Context, userAgent string) ([]sde.Ore, error)
	IndustryModifiers(ctx context.Context, userAgent string, typeID int64) ([]sde.IndustryModifierSource, error)
	NPCStationIndustryData(ctx context.Context, userAgent string, stationID int64) (sde.NPCStationIndustry, bool, error)
	RigInfo(ctx context.Context, userAgent string, typeID int64) (sde.Rig, bool, error)
	// RoutingSystems and StargateConnections are what route.Routing calls.
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
	StargateConnections(ctx context.Context, userAgent string) ([][2]int64, error)
	TargetFilters(ctx context.Context, userAgent string) (map[int64]sde.TargetFilter, error)
	TypeAttributes(ctx context.Context, userAgent string, typeID int64) (map[int64]float64, error)
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
}

// planFiles is where plan_build saves full plans: SavePlan writes one under a
// file name and returns its path. *config.Store satisfies it.
type planFiles interface {
	SavePlan(name string, data []byte) (string, error)
}

// Service holds the build operations. It keeps no state between calls: what a
// call reads is remembered by a planner made for it.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	store         configStore
	types         typeNames
	names         placeNames
	sde           staticSDE
	plans         planFiles
	userAgent     string
	now           func() time.Time
}

// Option changes how a Service is built.
type Option func(*Service)

// WithClock replaces time.Now as the clock a calibration is dated and a saved
// plan named by.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// New returns a Service. openCharacter builds a character's ESI client and
// openPublic the public one, store is the config store (the logged-in
// character registry and the saved facility profiles), types resolves type
// names, names region, system and station names, static is the SDE, and plans
// is where plan_build saves. It is generic so callers outside the package can
// pass concrete values without naming the unexported interfaces.
func New[C characterESI, P publicESI, L configStore, T typeNames, N placeNames, S staticSDE, F planFiles](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P,
	store L, types T, names N, static S, plans F, userAgent string, opts ...Option,
) *Service {
	s := &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() publicESI { return openPublic() },
		store:      store,
		types:      types,
		names:      names,
		sde:        static,
		plans:      plans,
		userAgent:  userAgent,
		now:        time.Now,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_industry_jobs",
			"List a logged-in EVE Online character's industry jobs.",
			operation.Read, s.CharacterJobs),
		operation.New("list_corporation_industry_jobs",
			"List a corporation's industry jobs, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationJobs),
		operation.New("list_character_blueprints",
			"List a logged-in EVE Online character's blueprints.",
			operation.Read, s.CharacterBlueprints),
		operation.New("list_corporation_blueprints",
			"List a corporation's blueprints, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationBlueprints),
		operation.New("list_industry_facilities",
			"List every industry facility in the game (public data, no character required).",
			operation.Read, s.Facilities),
		operation.New("list_industry_systems",
			"List industry cost indices for every solar system (public data, no character required).",
			operation.Read, s.Systems),
		operation.New("list_facility_profiles",
			"List saved facility profiles.",
			operation.Read, s.ListProfiles),
		operation.New("delete_facility_profile",
			"Delete a saved facility profile from neat's local config.",
			operation.Write, s.DeleteProfile),
		operation.New("save_facility_profile",
			"Save (or replace) a named industry or reprocessing facility profile in neat's local config: NPC station, Upwell structure or starbase, its system, fitted rigs and services, and owner-set taxes. Rig and structure bonuses are read from the SDE; the response shows every resolved multiplier. Writes to ~/.neat/facilities.yaml only; omit notes to keep the notes it has.",
			operation.Write, s.SaveProfile),
		operation.New("describe_facility",
			"Show a facility profile's security band and every material, time and cost multiplier with its source, and optionally, for a product, the combined multipliers and whether each activity can run there.",
			operation.Read, s.DescribeProfile),
		operation.New("calibrate_facility_profile",
			"Read a real industry job's charged fee, back out the effective fee rate, and save it on a facility profile so later estimates use it. Writes to ~/.neat/facilities.yaml only.",
			operation.Write, s.CalibrateProfile),
		operation.New("check_build_skills",
			"For each character, show manufacturing, reaction and science slots, skill time multipliers, and which items in a product's build tree they can build or which skills they lack.",
			operation.Read, s.CheckSkills),
		operation.New("estimate_job_cost",
			"Estimate a manufacturing or reaction job's installation fee at a facility profile: estimated item value, cost index, structure bonus, taxes, or the profile's calibrated rate.",
			operation.Read, s.JobCost),
		operation.New("estimate_research",
			"Estimate ME research, TE research or copying time and fee for a blueprint at a facility profile with a character's skills.",
			operation.Read, s.Research),
		operation.New("estimate_invention",
			"For a T2 item, estimate invention chance, output copy (runs, ME, TE) and expected cost per success and per run for no decryptor and each decryptor, with a character's skills and hub prices.",
			operation.Read, s.Invention),
		operation.New("estimate_reprocessing_yield",
			"Reprocessing yield per ore category for a character at a facility profile (NPC station or Upwell), counting skills, structure, rigs, security and the character's implant, plus the tax.",
			operation.Read, s.ReprocessingYield),
		operation.New("find_owned_blueprints",
			"Find a character's or corporation's blueprints by product or name, with ME, TE, runs, whether each is tied up in an active job, the station or structure it's in and any named container, plus per-blueprint totals.",
			operation.Read, s.FindBlueprints),
		operation.New("check_material_stock",
			"Net a list of materials against what a character or corporation holds at a station or structure (optionally one hangar division), with the volume of stock used.",
			operation.Read, s.CheckStock),
		operation.New("solve_ore_mix",
			"Find the cheapest mix of compressed ore and refined minerals at a hub to cover a mineral need, counting the refiner's yield, freight per m³ and live order-book depth; returns purchases, refined output, surplus, byproducts and a Multibuy list.",
			operation.Read, s.OreMix),
		operation.New("plan_build",
			"Plan building owned blueprints end to end: expand the build tree with your copies' ME and the facility's bonuses, net stock, price purchases on live order books, optionally buy compressed ore and refine it, compare building against buying every intermediate, price job fees, pack haul loads with fuel and dotlan route links, and estimate job time across builders. Returns cost, decisions, shopping and Multibuy lists, loads, jobs and assumptions, and saves the full plan under ~/.neat/plans/.",
			operation.Write, s.PlanBuild),
	}
}

// pageOrFirst is the page an output reports: page 1 when none was asked for.
func pageOrFirst(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}
