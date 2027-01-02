package build

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// --- check_build_skills ---

// CheckBuildSkillsInput is check_build_skills' input.
type CheckBuildSkillsInput struct {
	CharacterIDs []int32 `json:"characterIds"`
	Product      string  `json:"product" jsonschema:"item to build, e.g. Minokawa"`
}

// BuilderView is what one character can build, and how fast.
type BuilderView struct {
	CharacterID int32              `json:"characterId"`
	Name        string             `json:"name"`
	Slots       map[string]int     `json:"slots"`
	TimeMult    map[string]float64 `json:"timeMultipliers"`
	CanBuild    map[string]string  `json:"canBuild" jsonschema:"item name → yes, or the missing skills"`
}

// CheckBuildSkillsOutput is every character asked about, in the order given.
type CheckBuildSkillsOutput struct {
	Builders []BuilderView `json:"builders"`
}

// CheckSkills returns each character's job slots and skill time multipliers, and
// which items in a product's build tree it can build or what it lacks.
func (s *Service) CheckSkills(ctx context.Context, in CheckBuildSkillsInput) (CheckBuildSkillsOutput, error) {
	p := s.planner()
	pid, err := p.resolveType(ctx, in.Product)
	if err != nil {
		return CheckBuildSkillsOutput{}, err
	}
	// Every buildable type in the product's tree, one level of recipes each.
	recipes := map[int64]industry.Recipe{}
	var walk func(t int64, depth int) error
	walk = func(t int64, depth int) error {
		if _, seen := recipes[t]; seen || depth > 8 {
			return nil
		}
		r, ok, err := p.recipe(ctx, t)
		if err != nil || !ok {
			return err
		}
		recipes[t] = r
		for _, m := range r.Materials {
			if err := walk(m.TypeID, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(pid, 0); err != nil {
		return CheckBuildSkillsOutput{}, err
	}
	var allIDs []int64
	for t, r := range recipes {
		allIDs = append(allIDs, t)
		for _, s := range r.Skills {
			allIDs = append(allIDs, s.TypeID)
		}
	}
	basics, err := p.typeBasics(ctx, allIDs)
	if err != nil {
		return CheckBuildSkillsOutput{}, err
	}
	builders, err := p.builders(ctx, in.CharacterIDs)
	if err != nil {
		return CheckBuildSkillsOutput{}, err
	}
	var out CheckBuildSkillsOutput
	for i, b := range builders {
		v := BuilderView{CharacterID: in.CharacterIDs[i], Name: b.Name, Slots: b.Slots, TimeMult: b.TimeMult, CanBuild: map[string]string{}}
		for t, r := range recipes {
			var missing []string
			for _, s := range r.Skills {
				if int64(b.Skills[s.TypeID]) < s.Quantity {
					missing = append(missing, fmt.Sprintf("%s %d (has %d)", basics[s.TypeID].Name, s.Quantity, b.Skills[s.TypeID]))
				}
			}
			if len(missing) == 0 {
				v.CanBuild[basics[t].Name] = "yes"
			} else {
				v.CanBuild[basics[t].Name] = "needs " + strings.Join(missing, ", ")
			}
		}
		out.Builders = append(out.Builders, v)
	}
	return out, nil
}

// --- estimate_job_cost ---

// EstimateJobCostInput is estimate_job_cost's input.
type EstimateJobCostInput struct {
	Product  string `json:"product" jsonschema:"item the job makes"`
	Runs     int64  `json:"runs"`
	Facility string `json:"facility" jsonschema:"facility profile name"`
	Alpha    bool   `json:"alpha,omitempty"`
}

// EstimateJobCostOutput is a job's fee and what it is made of.
type EstimateJobCostOutput struct {
	EstimatedItemValue float64 `json:"estimatedItemValue"`
	CostIndex          float64 `json:"costIndex"`
	StructureCostBonus float64 `json:"structureCostBonus"`
	FacilityTax        float64 `json:"facilityTax"`
	Fee                float64 `json:"fee"`
	FeeRate            float64 `json:"feeRate"`
	Calibrated         bool    `json:"calibrated" jsonschema:"true when the profile's observed fee rate was used"`
}

// jobFee prices installing a job whose inputs are worth eiv: at the rate
// calibrated on the profile if it has one, else from the system's cost index,
// the structure's bonus and the taxes.
func (p *planner) jobFee(ctx context.Context, f industry.Facility, prof config.FacilityProfile, activity string, product int64, eiv float64, alpha bool) (EstimateJobCostOutput, error) {
	out := EstimateJobCostOutput{EstimatedItemValue: eiv, FacilityTax: f.FacilityTax}
	if prof.Calibration != nil && prof.Calibration.FeeRate > 0 {
		out.FeeRate, out.Calibrated = prof.Calibration.FeeRate, true
		out.Fee = eiv * out.FeeRate
		return out, nil
	}
	ci, err := p.costIndex(ctx, prof.SystemID, activity)
	if err != nil {
		return out, err
	}
	b, err := p.typeBasics(ctx, []int64{product})
	if err != nil {
		return out, err
	}
	m := f.Multipliers(activity, b[product].CategoryID, b[product].GroupID)
	out.CostIndex, out.StructureCostBonus = ci, m.Cost
	out.Fee = industry.JobFee(industry.FeeInput{BaseValue: eiv, CostIndex: ci, StructureCostBonus: m.Cost, FacilityTax: f.FacilityTax, Alpha: alpha})
	if eiv > 0 {
		out.FeeRate = out.Fee / eiv
	}
	return out, nil
}

// JobCost estimates what installing a manufacturing or reaction job costs at a
// facility profile.
func (s *Service) JobCost(ctx context.Context, in EstimateJobCostInput) (EstimateJobCostOutput, error) {
	p := s.planner()
	pid, err := p.resolveType(ctx, in.Product)
	if err != nil {
		return EstimateJobCostOutput{}, err
	}
	r, ok, err := p.recipe(ctx, pid)
	if err != nil {
		return EstimateJobCostOutput{}, err
	}
	if !ok {
		return EstimateJobCostOutput{}, operation.BadInput(fmt.Errorf("%s isn't manufactured or reacted", in.Product))
	}
	prof, err := p.facilityProfile(in.Facility)
	if err != nil {
		return EstimateJobCostOutput{}, err
	}
	f, err := p.facility(ctx, prof)
	if err != nil {
		return EstimateJobCostOutput{}, err
	}
	prices, err := p.adjustedPrices(ctx)
	if err != nil {
		return EstimateJobCostOutput{}, err
	}
	mats := map[int64]int64{}
	for _, m := range r.Materials {
		mats[m.TypeID] = m.Quantity
	}
	return p.jobFee(ctx, f, prof, r.Activity, pid, industry.EstimatedItemValue(mats, prices, in.Runs), in.Alpha)
}

// noIndustry is the error for a lookup that gave nothing: msg as bad input when
// the lookup itself worked (cause is nil), since the caller named something
// without that data, and otherwise msg wrapping cause.
func noIndustry(cause error, msg string) error {
	if cause == nil {
		return operation.BadInput(errors.New(msg))
	}
	return fmt.Errorf("%s: %w", msg, cause)
}

// --- estimate_research ---

// EstimateResearchInput is estimate_research's input. The levels are int64
// because the CLI makes flags for int32 and int64 only.
type EstimateResearchInput struct {
	Blueprint   string `json:"blueprint" jsonschema:"blueprint name"`
	Kind        string `json:"kind" jsonschema:"me, te or copy"`
	FromLevel   int64  `json:"fromLevel,omitempty" jsonschema:"research level 0-10 to start from; for TE a level is the blueprint's TE percent divided by 2 (TE 14 is level 7)"`
	ToLevel     int64  `json:"toLevel,omitempty" jsonschema:"research level 1-10 to reach; for TE a level is the TE percent divided by 2 (TE 20 is level 10)"`
	Copies      int64  `json:"copies,omitempty"`
	RunsPerCopy int64  `json:"runsPerCopy,omitempty"`
	CharacterID int32  `json:"characterId"`
	Facility    string `json:"facility"`
}

// EstimateResearchOutput is how long research or copying takes and what it costs.
type EstimateResearchOutput struct {
	Seconds float64 `json:"seconds"`
	Hours   float64 `json:"hours"`
	Fee     float64 `json:"fee"`
	FeeNote string  `json:"feeNote,omitempty"`
}

// Research estimates the time and fee of ME research, TE research or copying a
// blueprint at a facility profile with a character's skills.
func (s *Service) Research(ctx context.Context, in EstimateResearchInput) (EstimateResearchOutput, error) {
	p := s.planner()
	from, to := int(in.FromLevel), int(in.ToLevel)
	if (in.Kind == "me" || in.Kind == "te") && (in.FromLevel < 0 || in.ToLevel > 10 || in.ToLevel <= in.FromLevel) {
		return EstimateResearchOutput{}, operation.BadInput(fmt.Errorf("fromLevel and toLevel must be research levels 0-10 with fromLevel below toLevel, got %d and %d; for TE a level is the TE percent divided by 2 (TE 14 is level 7)", in.FromLevel, in.ToLevel))
	}
	bid, err := p.resolveType(ctx, in.Blueprint)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	bp, ok, err := s.sde.Blueprint(ctx, s.userAgent, bid)
	if err != nil || !ok {
		return EstimateResearchOutput{}, noIndustry(err, fmt.Sprintf("%s has no industry data", in.Blueprint))
	}
	prof, err := p.facilityProfile(in.Facility)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	f, err := p.facility(ctx, prof)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	skills, err := p.skills(ctx, in.CharacterID)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	prices, err := p.adjustedPrices(ctx)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	mfg, _ := bp.Activity(sde.ActivityManufacturing)
	if len(mfg.Materials) == 0 {
		mfg, _ = bp.Activity(sde.ActivityReactions)
	}
	mats := map[int64]int64{}
	for _, m := range mfg.Materials {
		mats[m.TypeID] = m.Quantity
	}
	eiv := industry.EstimatedItemValue(mats, prices, 1)
	var activity string
	var out EstimateResearchOutput
	var base float64
	switch in.Kind {
	case "me":
		activity = industry.ActResearchMaterial
		a, _ := bp.Activity(sde.ActivityResearchME)
		m := f.Multipliers(activity, 0, 0)
		out.Seconds = industry.ResearchSeconds(float64(a.TimeSeconds)/105, from, to, industry.ResearchSkillMultiplier(skills[3409], skills[skillAdvancedIndustry]), m.Time)
		base = industry.ResearchBaseValue(eiv, from, to)
		out.FeeNote = "research fees use EVE University's formula, which is unverified against the game; calibrate against a real research job before relying on it"
	case "te":
		activity = industry.ActResearchTime
		a, _ := bp.Activity(sde.ActivityResearchTE)
		m := f.Multipliers(activity, 0, 0)
		out.Seconds = industry.ResearchSeconds(float64(a.TimeSeconds)/105, from, to, industry.ResearchSkillMultiplier(skills[3403], skills[skillAdvancedIndustry]), m.Time)
		base = industry.ResearchBaseValue(eiv, from, to)
		out.FeeNote = "research fees use EVE University's formula, which is unverified against the game; calibrate against a real research job before relying on it"
	case "copy":
		activity = industry.ActCopying
		a, _ := bp.Activity(sde.ActivityCopying)
		m := f.Multipliers(activity, 0, 0)
		out.Seconds = industry.CopySeconds(float64(a.TimeSeconds), max(in.Copies, 1), max(in.RunsPerCopy, 1), industry.ResearchSkillMultiplier(skills[3402], skills[skillAdvancedIndustry]), m.Time)
		base = industry.CopyBaseValue(eiv, max(in.Copies, 1), max(in.RunsPerCopy, 1))
	default:
		return EstimateResearchOutput{}, operation.BadInput(fmt.Errorf("kind must be me, te or copy"))
	}
	fee, err := p.jobFee(ctx, f, config.FacilityProfile{SystemID: prof.SystemID}, activity, bid, base, false)
	if err != nil {
		return EstimateResearchOutput{}, err
	}
	out.Fee, out.Hours = fee.Fee, out.Seconds/3600
	return out, nil
}

// --- estimate_invention ---

// EstimateInventionInput is estimate_invention's input.
type EstimateInventionInput struct {
	Product     string `json:"product" jsonschema:"the T2 item to invent a blueprint for, e.g. Sabre"`
	CharacterID int32  `json:"characterId"`
	Facility    string `json:"facility"`
	Hub         string `json:"hub,omitempty"`
}

// InventionOption is inventing with one decryptor, or none.
type InventionOption struct {
	Decryptor      string  `json:"decryptor"`
	Chance         float64 `json:"chance"`
	Runs           int     `json:"runs"`
	ME             int     `json:"me"`
	TE             int     `json:"te"`
	AttemptCost    float64 `json:"attemptCost" jsonschema:"datacores, decryptor and job fee for one attempt"`
	CostPerSuccess float64 `json:"costPerSuccess"`
	CostPerRun     float64 `json:"costPerRun" jsonschema:"expected cost per run of the invented copy"`
}

// EstimateInventionOutput is every option, cheapest per run first.
type EstimateInventionOutput struct {
	T1Blueprint string            `json:"t1Blueprint"`
	Options     []InventionOption `json:"options"`
	Notes       []string          `json:"notes,omitempty"`
}

// Invention estimates the chance, result and expected cost of inventing a T2
// item's blueprint without a decryptor and with each one the hub sells.
func (s *Service) Invention(ctx context.Context, in EstimateInventionInput) (EstimateInventionOutput, error) {
	p := s.planner()
	pid, err := p.resolveType(ctx, in.Product)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	t2, ok, err := p.recipe(ctx, pid)
	if err != nil || !ok {
		return EstimateInventionOutput{}, noIndustry(err, fmt.Sprintf("%s isn't manufactured", in.Product))
	}
	srcs, err := s.sde.BlueprintSourcesForActivity(ctx, s.userAgent, t2.BlueprintTypeID, sde.ActivityInvention)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	if len(srcs) == 0 {
		return EstimateInventionOutput{}, operation.BadInput(fmt.Errorf("nothing invents the %s blueprint", in.Product))
	}
	t1, _, err := s.sde.Blueprint(ctx, s.userAgent, srcs[0].BlueprintTypeID)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	inv, _ := t1.Activity(sde.ActivityInvention)
	var prob float64
	for _, pr := range inv.Products {
		if pr.TypeID == t2.BlueprintTypeID {
			prob = pr.Probability
		}
	}
	if prob <= 0 {
		return EstimateInventionOutput{}, fmt.Errorf("the SDE has no invention chance for the %s blueprint from blueprint %d", in.Product, srcs[0].BlueprintTypeID)
	}
	skills, err := p.skills(ctx, in.CharacterID)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	var skillIDs []int64
	for _, s := range inv.Skills {
		skillIDs = append(skillIDs, s.SkillID)
	}
	basics, err := p.typeBasics(ctx, append(skillIDs, srcs[0].BlueprintTypeID))
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	ii := industry.InventionInput{BaseChance: prob, BaseRuns: int(srcs[0].Quantity)}
	var sciences []int
	for _, s := range inv.Skills {
		if strings.Contains(basics[s.SkillID].Name, "Encryption Methods") {
			ii.Encryption = skills[s.SkillID]
		} else {
			sciences = append(sciences, skills[s.SkillID])
		}
	}
	if len(sciences) > 0 {
		ii.Science1 = sciences[0]
	}
	if len(sciences) > 1 {
		ii.Science2 = sciences[1]
	}
	hub, err := p.prices.Hub(in.Hub)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	var buy []industry.TypeQty
	for _, m := range inv.Materials {
		buy = append(buy, industry.TypeQty{TypeID: m.TypeID, Quantity: m.Quantity})
	}
	decIDs, err := s.sde.TypesByName(ctx, s.userAgent, decryptorNames())
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	for _, id := range decIDs {
		buy = append(buy, industry.TypeQty{TypeID: id, Quantity: 1})
	}
	lines, err := p.quote(ctx, hub, buy, nil)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	// A zero average means nothing is for sale at the hub; such items are
	// left unpriced rather than counted as free.
	price := map[int64]float64{}
	for _, l := range lines {
		if l.Quantity > 0 && l.Average > 0 {
			price[l.TypeID] = l.Average
		}
	}
	var notes []string
	datacores := 0.0
	for _, m := range inv.Materials {
		pr, ok := price[m.TypeID]
		if !ok {
			notes = append(notes, fmt.Sprintf("%s has no sell orders at %s; attempt costs leave it out", p.typeName(ctx, m.TypeID), hub.Name))
		}
		datacores += pr * float64(m.Quantity)
	}
	prof, err := p.facilityProfile(in.Facility)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	f, err := p.facility(ctx, prof)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	prices, err := p.adjustedPrices(ctx)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	mats := map[int64]int64{}
	for _, m := range t2.Materials {
		mats[m.TypeID] = m.Quantity
	}
	fee, err := p.jobFee(ctx, f, config.FacilityProfile{SystemID: prof.SystemID}, industry.ActInvention, pid, industry.CopyBaseValue(industry.EstimatedItemValue(mats, prices, 1), 1, 1), false)
	if err != nil {
		return EstimateInventionOutput{}, err
	}
	out := EstimateInventionOutput{T1Blueprint: basics[srcs[0].BlueprintTypeID].Name,
		Notes: append([]string{"the invention job fee is charged on 2% of the T2 item's estimated value per attempt, by analogy with copying; calibrate against a real invention job"}, notes...)}
	addOption := func(name string, d *industry.Decryptor, decPrice float64) {
		r := industry.Invent(industry.InventionInput{BaseChance: ii.BaseChance, Science1: ii.Science1, Science2: ii.Science2, Encryption: ii.Encryption, Decryptor: d, BaseRuns: ii.BaseRuns})
		attempt := datacores + decPrice + fee.Fee
		per := industry.ExpectedCostPerSuccess(attempt, r.Chance)
		out.Options = append(out.Options, InventionOption{Decryptor: name, Chance: r.Chance, Runs: r.Runs, ME: r.ME, TE: r.TE, AttemptCost: attempt, CostPerSuccess: per, CostPerRun: per / float64(max(r.Runs, 1))})
	}
	addOption("none", nil, 0)
	for i := range industry.Decryptors {
		d := industry.Decryptors[i]
		pr, ok := price[decIDs[d.Name]]
		if !ok {
			out.Notes = append(out.Notes, fmt.Sprintf("%s skipped: no sell orders at %s", d.Name, hub.Name))
			continue
		}
		addOption(d.Name, &d, pr)
	}
	sort.Slice(out.Options, func(i, j int) bool { return out.Options[i].CostPerRun < out.Options[j].CostPerRun })
	return out, nil
}

func decryptorNames() []string {
	out := make([]string, len(industry.Decryptors))
	for i, d := range industry.Decryptors {
		out[i] = d.Name
	}
	return out
}

// --- estimate_reprocessing_yield ---

// EstimateReprocessingYieldInput is estimate_reprocessing_yield's input.
// UseImplant is nil when the caller says nothing, which counts it.
type EstimateReprocessingYieldInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character who will reprocess"`
	Facility    string `json:"facility" jsonschema:"facility profile name of the refinery or station"`
	UseImplant  *bool  `json:"useImplant,omitempty" jsonschema:"count the character's reprocessing implant (default true); set false if it isn't plugged in"`
}

// YieldLine is the yield of the ores one processing skill covers.
type YieldLine struct {
	Skill string  `json:"oreProcessingSkill"`
	Level int     `json:"level"`
	Yield float64 `json:"yield"`
}

// EstimateReprocessingYieldOutput is a character's yields at a facility.
type EstimateReprocessingYieldOutput struct {
	Implant string      `json:"implant,omitempty"`
	Tax     float64     `json:"tax"`
	Yields  []YieldLine `json:"yields"`
	Basis   string      `json:"basis"`
}

// implantRefiningBonus is the character's reprocessing implant bonus (0–1).
func (p *planner) implantRefiningBonus(ctx context.Context, characterID int32) (float64, string, error) {
	client, err := p.openCharacter(ctx, characterID)
	if err != nil {
		return 0, "", fmt.Errorf("implants: %w", err)
	}
	ids, err := clone.ReadImplants(ctx, client)
	if err != nil {
		return 0, "", fmt.Errorf("implants of %d: %w", characterID, err)
	}
	best, name := 0.0, ""
	for _, id := range ids {
		attrs, err := p.sde.TypeAttributes(ctx, p.userAgent, id)
		if err != nil {
			return 0, "", err
		}
		if v := attrs[attrImplantRefiningBonus] / 100; v > best {
			best, name = v, p.typeName(ctx, id)
		}
	}
	return best, name, nil
}

// reprocessYield returns a function giving a character's yield for an ore
// processing skill at a facility, plus the implant used and the tax.
func (p *planner) reprocessYield(ctx context.Context, characterID int32, prof config.FacilityProfile, useImplant bool) (func(skillID int64) float64, string, float64, error) {
	skills, err := p.skills(ctx, characterID)
	if err != nil {
		return nil, "", 0, err
	}
	rs := industry.ReprocessSkills{Reprocessing: skills[skillReprocessing], ReprocessingEfficiency: skills[skillReprocessingEfficiency]}
	implant := ""
	if useImplant {
		if rs.Implant, implant, err = p.implantRefiningBonus(ctx, characterID); err != nil {
			return nil, "", 0, err
		}
	}
	switch prof.Kind {
	case industry.KindNPCStation:
		st, ok, err := p.sde.NPCStationIndustryData(ctx, p.userAgent, prof.StationID)
		if err != nil {
			return nil, "", 0, fmt.Errorf("reprocessing at %q: read station %d: %w", prof.Name, prof.StationID, err)
		}
		if !ok {
			return nil, "", 0, fmt.Errorf("reprocessing at %q: station %d not found", prof.Name, prof.StationID)
		}
		return func(skill int64) float64 { return industry.NPCYield(st.ReprocessingEfficiency, rs, skills[skill]) }, implant, industry.NPCReprocessingTax(prof.Standing), nil
	default:
		sys, err := p.routing.System(ctx, prof.SystemID)
		if err != nil {
			return nil, "", 0, err
		}
		attrs, err := p.sde.TypeAttributes(ctx, p.userAgent, prof.StructureType)
		if err != nil {
			return nil, "", 0, err
		}
		in := industry.UpwellYieldInput{RigTier: prof.ReprocessingRigTier, Band: nav.BandOf(sys.Security, sys.RegionID), StructureBonusPct: attrs[sde.AttrStrRefiningYieldBonus]}
		return func(skill int64) float64 { return industry.UpwellYield(in, rs, skills[skill]) }, implant, prof.ReprocessingTax, nil
	}
}

// ReprocessingYield estimates a character's yield per ore category at a facility
// profile, before tax.
func (s *Service) ReprocessingYield(ctx context.Context, in EstimateReprocessingYieldInput) (EstimateReprocessingYieldOutput, error) {
	p := s.planner()
	prof, err := p.facilityProfile(in.Facility)
	if err != nil {
		return EstimateReprocessingYieldOutput{}, err
	}
	use := in.UseImplant == nil || *in.UseImplant
	yield, implant, tax, err := p.reprocessYield(ctx, in.CharacterID, prof, use)
	if err != nil {
		return EstimateReprocessingYieldOutput{}, err
	}
	ores, err := s.sde.CompressedOres(ctx, s.userAgent)
	if err != nil {
		return EstimateReprocessingYieldOutput{}, err
	}
	skillSet := map[int64]bool{}
	for _, o := range ores {
		if o.SkillID != 0 {
			skillSet[o.SkillID] = true
		}
	}
	ids := slices.Sorted(maps.Keys(skillSet))
	basics, err := p.typeBasics(ctx, ids)
	if err != nil {
		return EstimateReprocessingYieldOutput{}, err
	}
	skills, err := p.skills(ctx, in.CharacterID)
	if err != nil {
		return EstimateReprocessingYieldOutput{}, err
	}
	out := EstimateReprocessingYieldOutput{Implant: implant, Tax: tax, Basis: "EVE University reprocessing formula; yields are before tax"}
	for _, id := range ids {
		out.Yields = append(out.Yields, YieldLine{Skill: basics[id].Name, Level: skills[id], Yield: yield(id)})
	}
	return out, nil
}
