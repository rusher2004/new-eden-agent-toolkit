package build

import (
	"context"
	"fmt"
	"maps"
	"strings"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// Skill type IDs used by the planning tools (verified against the SDE
// 2026-11-18).
const (
	skillIndustry               int64 = 3380
	skillAdvancedIndustry       int64 = 3388
	skillMassProduction         int64 = 3387
	skillAdvancedMassProduction int64 = 24625
	skillReactions              int64 = 45746
	skillMassReactions          int64 = 45748
	skillAdvancedMassReactions  int64 = 45749
	skillLaboratoryOperation    int64 = 3406
	skillAdvancedLabOperation   int64 = 24624
	skillReprocessing           int64 = 3385
	skillReprocessingEfficiency int64 = 3389
	attrImplantRefiningBonus    int64 = 379 // refiningYieldMutator, percent
)

// ESI cost index activity names → industry activity names.
var esiActivity = map[string]string{
	"manufacturing":                   industry.ActManufacturing,
	"reaction":                        industry.ActReaction,
	"copying":                         industry.ActCopying,
	"invention":                       industry.ActInvention,
	"researching_material_efficiency": industry.ActResearchMaterial,
	"researching_time_efficiency":     industry.ActResearchTime,
}

// plannerESI is the ESI calls a Planner makes as a logged-in character: skills
// and implants, and a player structure's market.
type plannerESI interface {
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
	CharacterImplants(ctx context.Context) ([]int64, error)
	StructureMarketOrders(ctx context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error)
}

// plannerPublicESI is the public ESI calls a Planner makes: adjusted prices,
// cost indices and order books.
type plannerPublicESI interface {
	industrySystemsESI
	MarketPrices(ctx context.Context) ([]esiapi.MarketsPricesGetInner, error)
	MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error)
}

// plannerSDE is the SDE calls a Planner makes. *sde.Store satisfies it.
type plannerSDE interface {
	Blueprint(ctx context.Context, userAgent string, blueprintTypeID int64) (sde.Blueprint, bool, error)
	BlueprintsForProduct(ctx context.Context, userAgent string, productTypeID int64) ([]sde.BlueprintSource, error)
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

// configLoader is the config call a Planner makes: reading the saved facility
// and hub profiles and the logged-in characters.
type configLoader interface {
	Load() (config.Config, error)
}

// Planner gathers what industry calculations need from the SDE, ESI and the
// saved profiles: recipes, facilities with their bonuses, cost indices,
// adjusted prices and builders. It is made for one call and remembers what it
// has read, so a second call reads afresh. It is not safe for concurrent use.
type Planner struct {
	// Routing looks up solar systems.
	*route.Routing
	// Prices reads hubs, order books and quotes.
	Prices *trade.Pricer

	userAgent  string
	open       func(ctx context.Context, characterID int32) (plannerESI, error)
	openPublic func() plannerPublicESI
	store      configLoader
	sde        plannerSDE

	recipes  map[int64]*industry.Recipe // nil value = not buildable
	basics   map[int64]sde.TypeBasic
	filters  map[int64]industry.TargetFilter
	adjusted map[int64]float64
	indices  map[int64]map[string]float64
	skillsBy map[int32]map[int64]int
}

// NewPlanner returns a Planner for one call. open builds a character's ESI
// client and openPublic a public one, store holds the saved profiles and the
// logged-in characters, and static is the SDE. It is generic so callers outside
// the package can pass concrete values without naming the unexported
// interfaces.
func NewPlanner[C plannerESI, P plannerPublicESI, L configLoader, S plannerSDE](
	userAgent string, open func(ctx context.Context, characterID int32) (C, error), openPublic func() P, store L, static S,
) *Planner {
	return &Planner{
		Routing:   route.NewRouting(userAgent, static),
		Prices:    trade.NewPricer(userAgent, open, openPublic, store, static),
		userAgent: userAgent,
		open: func(ctx context.Context, characterID int32) (plannerESI, error) {
			c, err := open(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside plannerESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() plannerPublicESI { return openPublic() },
		store:      store,
		sde:        static,
		recipes:    map[int64]*industry.Recipe{},
		basics:     map[int64]sde.TypeBasic{},
		skillsBy:   map[int32]map[int64]int{},
	}
}

// ResolveType looks up one item's type ID by name.
func (p *Planner) ResolveType(ctx context.Context, name string) (int64, error) {
	ids, err := p.sde.TypesByName(ctx, p.userAgent, []string{name})
	if err != nil {
		return 0, err
	}
	if ids[name] == 0 {
		return 0, operation.BadInput(fmt.Errorf("unknown item %q", name))
	}
	return ids[name], nil
}

// RequireCharacter fails unless the character is logged in to neat.
func (p *Planner) RequireCharacter(id int32) error {
	found, err := character.Known(p.store, id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("character %d: %w", id, character.ErrNotFound)
	}
	return nil
}

// TypeBasics loads and remembers basic type data.
func (p *Planner) TypeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	// A set, not slices.Contains: a caller may pass one ID per asset, tens of
	// thousands with many repeats.
	var missing []int64
	seen := make(map[int64]bool)
	for _, id := range ids {
		if _, ok := p.basics[id]; !ok && !seen[id] {
			seen[id] = true
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		got, err := p.sde.TypeBasics(ctx, p.userAgent, missing)
		if err != nil {
			return nil, err
		}
		maps.Copy(p.basics, got)
	}
	out := make(map[int64]sde.TypeBasic, len(ids))
	for _, id := range ids {
		if b, ok := p.basics[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

// TypeName names a type, or "type N" when the SDE can't.
func (p *Planner) TypeName(ctx context.Context, id int64) string {
	b, err := p.TypeBasics(ctx, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	return b[id].Name
}

// Skills reads and remembers a character's active skill levels.
func (p *Planner) Skills(ctx context.Context, characterID int32) (map[int64]int, error) {
	if s, ok := p.skillsBy[characterID]; ok {
		return s, nil
	}
	levels, err := skill.ActiveLevels(ctx, p.store, p.open, characterID)
	if err != nil {
		return nil, err
	}
	p.skillsBy[characterID] = levels
	return levels, nil
}

// Quote prices items at a hub, on books when the caller has read them.
func (p *Planner) Quote(ctx context.Context, hub config.HubProfile, items []industry.TypeQty, books map[int64][]market.Order) ([]trade.QuoteLine, error) {
	list := make([]trade.Item, len(items))
	for i, it := range items {
		list[i] = trade.Item{TypeID: it.TypeID, Quantity: it.Quantity}
	}
	return p.Prices.Quote(ctx, hub, list, books)
}

// Recipe returns how a type is made (manufacturing preferred, else reaction),
// and whether it is made at all.
func (p *Planner) Recipe(ctx context.Context, typeID int64) (industry.Recipe, bool, error) {
	if r, ok := p.recipes[typeID]; ok {
		if r == nil {
			return industry.Recipe{}, false, nil
		}
		return *r, true, nil
	}
	srcs, err := p.sde.BlueprintsForProduct(ctx, p.userAgent, typeID)
	if err != nil {
		return industry.Recipe{}, false, err
	}
	var rec *industry.Recipe
	for _, s := range srcs {
		bp, ok, err := p.sde.Blueprint(ctx, p.userAgent, s.BlueprintTypeID)
		if err != nil {
			return industry.Recipe{}, false, err
		}
		if !ok {
			continue
		}
		act, ok := bp.Activity(s.ActivityID)
		if !ok {
			continue
		}
		r := industry.Recipe{BlueprintTypeID: s.BlueprintTypeID, Activity: industry.ActManufacturing, BaseSeconds: float64(act.TimeSeconds), OutputPerRun: s.Quantity}
		if s.ActivityID == sde.ActivityReactions {
			r.Activity = industry.ActReaction
		}
		for _, m := range act.Materials {
			r.Materials = append(r.Materials, industry.TypeQty{TypeID: m.TypeID, Quantity: m.Quantity})
		}
		for _, sk := range act.Skills {
			r.Skills = append(r.Skills, industry.TypeQty{TypeID: sk.SkillID, Quantity: sk.Level})
		}
		rec = &r
		if r.Activity == industry.ActManufacturing {
			break
		}
	}
	p.recipes[typeID] = rec
	if rec == nil {
		return industry.Recipe{}, false, nil
	}
	return *rec, true, nil
}

func (p *Planner) targetFilters(ctx context.Context) (map[int64]industry.TargetFilter, error) {
	if p.filters != nil {
		return p.filters, nil
	}
	raw, err := p.sde.TargetFilters(ctx, p.userAgent)
	if err != nil {
		return nil, err
	}
	p.filters = map[int64]industry.TargetFilter{}
	for id, f := range raw {
		p.filters[id] = industry.TargetFilter{ID: f.ID, Name: f.Name, Categories: f.Categories, Groups: f.Groups}
	}
	return p.filters, nil
}

func modifierSources(raw []sde.IndustryModifierSource) []industry.ModifierSource {
	out := make([]industry.ModifierSource, len(raw))
	for i, m := range raw {
		out[i] = industry.ModifierSource{Activity: m.Activity, Kind: m.Kind, AttributeID: m.AttributeID, FilterID: m.FilterID}
	}
	return out
}

// FacilityProfile returns the saved facility profile of this name.
func (p *Planner) FacilityProfile(name string) (config.FacilityProfile, error) {
	cfg, err := p.store.Load()
	if err != nil {
		return config.FacilityProfile{}, err
	}
	prof, ok := cfg.FacilityProfile(name)
	if !ok {
		var names []string
		for _, f := range cfg.FacilityProfiles {
			names = append(names, f.Name)
		}
		return config.FacilityProfile{}, operation.BadInput(fmt.Errorf("no facility profile named %q (saved: %s)", name, strings.Join(names, ", ")))
	}
	return prof, nil
}

// Facility resolves a saved profile into an industry.Facility. Structure and
// rig bonuses are the SDE's, read here and never saved with the profile.
func (p *Planner) Facility(ctx context.Context, prof config.FacilityProfile) (industry.Facility, error) {
	sys, err := p.System(ctx, prof.SystemID)
	if err != nil {
		return industry.Facility{}, fmt.Errorf("facility %q: %w", prof.Name, err)
	}
	filters, err := p.targetFilters(ctx)
	if err != nil {
		return industry.Facility{}, err
	}
	in := industry.ResolveFacilityInput{Name: prof.Name, Kind: prof.Kind, Filters: filters, SystemID: sys.ID, RegionID: sys.RegionID,
		Security: sys.Security, Services: prof.Services, SupercapUpgrade: prof.SupercapUpgrade, FacilityTax: prof.FacilityTax}
	switch prof.Kind {
	case industry.KindUpwell:
		attrs, err := p.sde.TypeAttributes(ctx, p.userAgent, prof.StructureType)
		if err != nil {
			return industry.Facility{}, err
		}
		mods, err := p.sde.IndustryModifiers(ctx, p.userAgent, prof.StructureType)
		if err != nil {
			return industry.Facility{}, err
		}
		in.Structure = &industry.StructureInput{TypeID: prof.StructureType, Name: p.TypeName(ctx, prof.StructureType), Attributes: attrs, Sources: modifierSources(mods)}
		for _, rid := range prof.RigTypeIDs {
			rig, ok, err := p.sde.RigInfo(ctx, p.userAgent, rid)
			if err != nil {
				return industry.Facility{}, err
			}
			mods, err := p.sde.IndustryModifiers(ctx, p.userAgent, rid)
			if err != nil {
				return industry.Facility{}, err
			}
			if !ok && len(mods) == 0 {
				continue
			}
			t2s := map[int64]int64{}
			for _, m := range rig.Modifiers {
				t2s[m.TargetAttributeID] = m.SourceAttributeID
			}
			in.Rigs = append(in.Rigs, industry.RigInput{TypeID: rid, Name: rig.Name, Attributes: rig.Attributes, Sources: modifierSources(mods), TargetToSource: t2s})
		}
	case industry.KindStarbase:
		if prof.StructureType != 0 {
			attrs, err := p.sde.TypeAttributes(ctx, p.userAgent, prof.StructureType)
			if err != nil {
				return industry.Facility{}, err
			}
			in.StarbaseSecurityMax = attrs[sde.AttrAnchoringSecurityMax]
		}
	}
	f := industry.ResolveFacility(in)
	if f.Name == "" {
		f.Name = prof.Name
	}
	return f, nil
}

// MultipliersFor returns a function giving facility multipliers per activity
// and product type, choosing the reaction facility for reactions.
func (p *Planner) MultipliersFor(ctx context.Context, mfg, rx *industry.Facility) func(activity string, product int64) industry.Multipliers {
	return func(activity string, product int64) industry.Multipliers {
		f := mfg
		if activity == industry.ActReaction && rx != nil {
			f = rx
		}
		if f == nil {
			return industry.Multipliers{Material: 1, Time: 1, Cost: 1}
		}
		// The function returned has no error to give, so a product the SDE
		// can't describe gets only the bonuses that apply to everything.
		b, _ := p.TypeBasics(ctx, []int64{product})
		return f.Multipliers(activity, b[product].CategoryID, b[product].GroupID)
	}
}

// AdjustedPrices returns ESI's adjusted price of every type that has one.
func (p *Planner) AdjustedPrices(ctx context.Context) (map[int64]float64, error) {
	if p.adjusted != nil {
		return p.adjusted, nil
	}
	raw, err := trade.Prices(ctx, p.openPublic())
	if err != nil {
		return nil, fmt.Errorf("adjusted prices: %w", err)
	}
	p.adjusted = make(map[int64]float64, len(raw))
	for _, r := range raw {
		if r.AdjustedPrice != nil {
			p.adjusted[r.TypeID] = *r.AdjustedPrice
		}
	}
	return p.adjusted, nil
}

// CostIndex returns a system's cost index for an activity.
func (p *Planner) CostIndex(ctx context.Context, systemID int64, activity string) (float64, error) {
	if p.indices == nil {
		raw, err := ListIndustrySystems(ctx, p.openPublic())
		if err != nil {
			return 0, fmt.Errorf("cost indices: %w", err)
		}
		p.indices = make(map[int64]map[string]float64, len(raw))
		for _, s := range raw {
			m := map[string]float64{}
			for _, ci := range s.CostIndices {
				if a, ok := esiActivity[ci.Activity]; ok {
					m[a] = ci.CostIndex
				}
			}
			p.indices[s.SolarSystemID] = m
		}
	}
	return p.indices[systemID][activity], nil
}

// Builders turns characters into industry.Builders, in the order given: their
// job slots, time multipliers and skills.
func (p *Planner) Builders(ctx context.Context, characterIDs []int32) ([]industry.Builder, error) {
	var out []industry.Builder
	for _, id := range characterIDs {
		b, err := p.builder(ctx, id, p.characterName(id))
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (p *Planner) builder(ctx context.Context, characterID int32, name string) (industry.Builder, error) {
	s, err := p.Skills(ctx, characterID)
	if err != nil {
		return industry.Builder{}, err
	}
	return industry.Builder{
		CharacterID: int64(characterID), Name: name,
		Slots: map[string]int{
			industry.ActManufacturing: 1 + s[skillMassProduction] + s[skillAdvancedMassProduction],
			industry.ActReaction:      boolInt(s[skillReactions] > 0) * (1 + s[skillMassReactions] + s[skillAdvancedMassReactions]),
			"science":                 1 + s[skillLaboratoryOperation] + s[skillAdvancedLabOperation],
		},
		TimeMult: map[string]float64{
			industry.ActManufacturing: industry.ManufacturingSkillMultiplier(s[skillIndustry], s[skillAdvancedIndustry]),
			industry.ActReaction:      industry.ReactionSkillMultiplier(s[skillReactions]),
		},
		Skills: s,
	}, nil
}

func (p *Planner) characterName(id int32) string {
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

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
