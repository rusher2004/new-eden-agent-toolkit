package build

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// ProfilesInput is list_facility_profiles' input: none.
type ProfilesInput struct{}

// ProfilesOutput is the saved facility profiles, in file order.
type ProfilesOutput struct {
	Profiles []config.FacilityProfile `json:"profiles"`
}

// ListProfiles returns the saved facility profiles.
func (s *Service) ListProfiles(_ context.Context, _ ProfilesInput) (ProfilesOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ProfilesOutput{}, err
	}
	return ProfilesOutput{Profiles: cfg.FacilityProfiles}, nil
}

// ProfileNameInput is delete_facility_profile's input.
type ProfileNameInput struct {
	Name string `json:"name" jsonschema:"the profile's name"`
}

// DeletedOutput names what was deleted.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// DeleteProfile deletes a saved facility profile. It finds out whether the
// name exists inside the store's lock, so a missing one changes nothing.
func (s *Service) DeleteProfile(_ context.Context, in ProfileNameInput) (DeletedOutput, error) {
	if _, err := s.store.Update(func(cfg *config.Config) error {
		return operation.BadInput(cfg.DeleteFacilityProfile(in.Name))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: in.Name}, nil
}

// --- save_facility_profile ---

// SaveFacilityProfileInput is save_facility_profile's input. Notes is nil when
// the caller leaves them out, which keeps the saved ones. ReprocessingRigTier is
// int64 because the CLI makes flags for int32 and int64 only.
type SaveFacilityProfileInput struct {
	Name                string   `json:"name" jsonschema:"a short name to refer to this facility by, e.g. Home Sotiyo"`
	Kind                string   `json:"kind" jsonschema:"npc_station, upwell or starbase"`
	StationID           int64    `json:"stationId,omitempty" jsonschema:"NPC station ID, or the Upwell structure's ID (optional for Upwell)"`
	StructureType       string   `json:"structureType,omitempty" jsonschema:"Upwell structure type name (e.g. Sotiyo, Tatara) or starbase array type name"`
	System              string   `json:"system,omitempty" jsonschema:"solar system name; not needed for NPC stations"`
	Rigs                []string `json:"rigs,omitempty" jsonschema:"fitted rig type names, e.g. Standup XL-Set Ship Manufacturing Efficiency I"`
	Services            []string `json:"services,omitempty" jsonschema:"fitted services: manufacturing, capital_shipyard, supercapital_shipyard, research, invention, reprocessing, biochemical_reactor, composite_reactor, hybrid_reactor"`
	SupercapUpgrade     bool     `json:"supercapUpgrade,omitempty" jsonschema:"the system has the Supercapital Construction Facilities sovereignty upgrade"`
	FacilityTax         float64  `json:"facilityTax,omitempty" jsonschema:"owner-set industry tax as a fraction, e.g. 0.01 for 1%"`
	ReprocessingTax     float64  `json:"reprocessingTax,omitempty" jsonschema:"owner-set reprocessing tax as a fraction"`
	ReprocessingRigTier int64    `json:"reprocessingRigTier,omitempty" jsonschema:"reprocessing rig: 0 none, 1 T1 (e.g. Reprocessing Monitor I), 2 T2"`
	Standing            float64  `json:"standing,omitempty" jsonschema:"NPC stations only: the higher of personal and corporation standing with the station owner"`
	Notes               *string  `json:"notes,omitempty" jsonschema:"what the user says about this facility, such as how a tax was measured; omit to keep the notes it has"`
}

// FacilityModifierView is one bonus and where it comes from.
type FacilityModifierView struct {
	Activity string  `json:"activity"`
	Kind     string  `json:"kind"`
	Value    float64 `json:"multiplier"`
	Applies  string  `json:"appliesTo"`
	Source   string  `json:"source"`
}

// FacilityView is a facility profile with every bonus it resolves to.
type FacilityView struct {
	Profile       config.FacilityProfile `json:"profile"`
	SystemName    string                 `json:"systemName"`
	Band          string                 `json:"securityBand"`
	Security      float64                `json:"displaySecurity"`
	SecurityColor string                 `json:"securityColor"`
	Modifiers     []FacilityModifierView `json:"modifiers"`
	Warnings      []string               `json:"warnings,omitempty"`
	// Product-specific view, when a product was given.
	Product     string                `json:"product,omitempty"`
	Multipliers *industry.Multipliers `json:"multipliers,omitempty"`
	CanRun      map[string]string     `json:"canRun,omitempty"` // activity → "yes" or the reason it can't
}

// describeFacility resolves prof, and what it means for a product when
// productTypeID isn't 0.
func (p *planner) describeFacility(ctx context.Context, prof config.FacilityProfile, productTypeID int64) (FacilityView, error) {
	f, err := p.facility(ctx, prof)
	if err != nil {
		return FacilityView{}, err
	}
	sys, err := p.routing.System(ctx, prof.SystemID)
	if err != nil {
		return FacilityView{}, err
	}
	v := FacilityView{Profile: prof, SystemName: sys.Name, Band: f.Band.String(), Security: nav.DisplaySecurity(sys.Security), SecurityColor: nav.SecurityColor(sys.Security), Warnings: f.Warnings}
	for _, m := range f.Modifiers {
		applies := "everything"
		if m.FilterID != 0 {
			applies = f.Filters[m.FilterID].Name
		}
		v.Modifiers = append(v.Modifiers, FacilityModifierView{Activity: m.Activity, Kind: m.Kind, Value: m.Value, Applies: applies, Source: m.Source})
	}
	if productTypeID != 0 {
		b, err := p.typeBasics(ctx, []int64{productTypeID})
		if err != nil {
			return FacilityView{}, err
		}
		pb := b[productTypeID]
		v.Product = pb.Name
		r, ok, err := p.recipe(ctx, productTypeID)
		if err != nil {
			return FacilityView{}, err
		}
		act := industry.ActManufacturing
		if ok {
			act = r.Activity
		}
		m := f.Multipliers(act, pb.CategoryID, pb.GroupID)
		v.Multipliers = &m
		v.CanRun = map[string]string{}
		for _, a := range []string{industry.ActManufacturing, industry.ActReaction, industry.ActCopying, industry.ActInvention, industry.ActResearchMaterial} {
			if err := f.CanRun(a, industry.Product{Name: pb.Name, CategoryID: pb.CategoryID, GroupID: pb.GroupID}); err != nil {
				v.CanRun[a] = err.Error()
			} else {
				v.CanRun[a] = "yes"
			}
		}
	}
	return v, nil
}

// SaveProfile saves or replaces a facility profile. Everything that can be wrong
// with the input is found before the config is touched.
func (s *Service) SaveProfile(ctx context.Context, in SaveFacilityProfileInput) (FacilityView, error) {
	p := s.planner()
	prof := config.FacilityProfile{Name: strings.TrimSpace(in.Name), Kind: in.Kind, StationID: in.StationID, Services: in.Services,
		SupercapUpgrade: in.SupercapUpgrade, FacilityTax: in.FacilityTax, ReprocessingTax: in.ReprocessingTax,
		ReprocessingRigTier: int(in.ReprocessingRigTier), Standing: in.Standing}
	if prof.Name == "" {
		return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: name is required"))
	}
	switch in.Kind {
	case industry.KindNPCStation, industry.KindUpwell, industry.KindStarbase:
	default:
		return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: kind must be npc_station, upwell or starbase, not %q", in.Kind))
	}
	for _, s := range in.Services {
		if !slices.Contains(industry.KnownServices, s) {
			return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: unknown service %q; known: %s", s, strings.Join(industry.KnownServices, ", ")))
		}
	}
	if in.ReprocessingRigTier < 0 || in.ReprocessingRigTier > 2 {
		return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: reprocessingRigTier must be 0, 1 or 2"))
	}
	if in.Kind == industry.KindNPCStation {
		st, ok, err := s.sde.NPCStationIndustryData(ctx, s.userAgent, in.StationID)
		if err != nil {
			return FacilityView{}, err
		}
		if !ok {
			return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: %d isn't an NPC station", in.StationID))
		}
		prof.SystemID = st.SystemID
	} else {
		ids, err := p.routing.SystemIDs(ctx, []string{in.System})
		if err != nil {
			return FacilityView{}, fmt.Errorf("save facility profile: %w", err)
		}
		prof.SystemID = ids[0]
	}
	var names []string
	if in.StructureType != "" {
		names = append(names, in.StructureType)
	}
	names = append(names, in.Rigs...)
	resolved, err := s.sde.TypesByName(ctx, s.userAgent, names)
	if err != nil {
		return FacilityView{}, err
	}
	if in.StructureType != "" {
		id, ok := resolved[in.StructureType]
		if !ok {
			return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: unknown structure type %q", in.StructureType))
		}
		prof.StructureType = id
	} else if in.Kind == industry.KindUpwell {
		return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: structureType is required for Upwell structures"))
	}
	for _, r := range in.Rigs {
		id, ok := resolved[r]
		if !ok {
			return FacilityView{}, operation.BadInput(fmt.Errorf("save facility profile: unknown rig %q", r))
		}
		prof.RigTypeIDs = append(prof.RigTypeIDs, id)
	}
	view, err := p.describeFacility(ctx, prof, 0)
	if err != nil {
		return FacilityView{}, err
	}
	if sys, err := p.routing.System(ctx, prof.SystemID); err == nil {
		prof.SystemName = sys.Name
	}
	if _, err := s.store.Update(func(cfg *config.Config) error {
		if old, ok := cfg.FacilityProfile(prof.Name); ok {
			prof.Name, prof.Notes = old.Name, old.Notes
		}
		if in.Notes != nil {
			prof.Notes = strings.TrimSpace(*in.Notes)
		}
		cfg.UpsertFacilityProfile(prof)
		return nil
	}); err != nil {
		return FacilityView{}, err
	}
	return view, nil
}

// --- describe_facility ---

// DescribeFacilityInput is describe_facility's input.
type DescribeFacilityInput struct {
	Name        string `json:"name" jsonschema:"facility profile name"`
	ProductName string `json:"productName,omitempty" jsonschema:"optional product to show multipliers and whether each activity can run for it"`
}

// DescribeProfile returns a saved facility profile with its bonuses, and what
// they come to for a product if one is given.
func (s *Service) DescribeProfile(ctx context.Context, in DescribeFacilityInput) (FacilityView, error) {
	p := s.planner()
	prof, err := p.facilityProfile(in.Name)
	if err != nil {
		return FacilityView{}, err
	}
	var pid int64
	if in.ProductName != "" {
		ids, err := s.sde.TypesByName(ctx, s.userAgent, []string{in.ProductName})
		if err != nil {
			return FacilityView{}, err
		}
		if pid = ids[in.ProductName]; pid == 0 {
			return FacilityView{}, operation.BadInput(fmt.Errorf("describe facility: unknown product %q", in.ProductName))
		}
	}
	return p.describeFacility(ctx, prof, pid)
}

// --- calibrate_facility_profile ---

// CalibrateFacilityProfileInput is calibrate_facility_profile's input.
type CalibrateFacilityProfileInput struct {
	Name          string `json:"name" jsonschema:"facility profile name"`
	CharacterID   int32  `json:"characterId" jsonschema:"a logged-in character that can read the job"`
	CorporationID int64  `json:"corporationId,omitempty" jsonschema:"set to read a corporation job; omit for the character's own jobs"`
	JobID         int64  `json:"jobId" jsonschema:"a manufacturing or reaction job installed at this facility"`
}

// CalibrateFacilityProfileOutput is the calibrated profile and the numbers the
// rate came from.
type CalibrateFacilityProfileOutput struct {
	Profile        config.FacilityProfile `json:"profile"`
	EstimatedValue float64                `json:"estimatedItemValue"`
	ChargedFee     float64                `json:"chargedFee"`
	FeeRate        float64                `json:"feeRate"`
	EstimatedRate  float64                `json:"estimatedRateFromCostIndex"`
}

// CalibrateProfile backs the effective fee rate out of a real job's charged fee
// and saves it on the named profile.
func (s *Service) CalibrateProfile(ctx context.Context, in CalibrateFacilityProfileInput) (CalibrateFacilityProfileOutput, error) {
	p := s.planner()
	if err := p.requireCharacter(in.CharacterID); err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	prof, err := p.facilityProfile(in.Name)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	job, err := s.findJob(ctx, in.CharacterID, in.CorporationID, in.JobID)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	if job.Cost == nil || *job.Cost == 0 {
		return CalibrateFacilityProfileOutput{}, fmt.Errorf("calibrate: job %d has no recorded cost", in.JobID)
	}
	bp, ok, err := s.sde.Blueprint(ctx, s.userAgent, job.BlueprintTypeID)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, fmt.Errorf("calibrate: read blueprint %d: %w", job.BlueprintTypeID, err)
	}
	if !ok {
		return CalibrateFacilityProfileOutput{}, fmt.Errorf("calibrate: blueprint %d not in the SDE", job.BlueprintTypeID)
	}
	act, ok := bp.Activity(job.ActivityID)
	if !ok {
		return CalibrateFacilityProfileOutput{}, fmt.Errorf("calibrate: blueprint %d has no activity %d", job.BlueprintTypeID, job.ActivityID)
	}
	prices, err := p.adjustedPrices(ctx)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	mats := map[int64]int64{}
	for _, m := range act.Materials {
		mats[m.TypeID] = m.Quantity
	}
	eiv := industry.EstimatedItemValue(mats, prices, job.Runs)
	rate := industry.CalibrateFeeRate(eiv, *job.Cost)
	out := CalibrateFacilityProfileOutput{EstimatedValue: eiv, ChargedFee: *job.Cost, FeeRate: rate}
	f, err := p.facility(ctx, prof)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	activity := industry.ActManufacturing
	if job.ActivityID == sde.ActivityReactions {
		activity = industry.ActReaction
	}
	ci, err := p.costIndex(ctx, prof.SystemID, activity)
	if err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	m := f.Multipliers(activity, 0, 0)
	out.EstimatedRate = industry.JobFee(industry.FeeInput{BaseValue: 1, CostIndex: ci, StructureCostBonus: m.Cost, FacilityTax: f.FacilityTax})
	prof.Calibration = &config.Calibration{FeeRate: rate, FromJobID: in.JobID, ObservedAt: s.now().UTC().Format(time.RFC3339)}
	// Set only the calibration on the profile as it is now, so an edit
	// saved while the job was being looked up isn't undone.
	if _, err := s.store.Update(func(cfg *config.Config) error {
		cur, ok := cfg.FacilityProfile(prof.Name)
		if !ok {
			return fmt.Errorf("no facility profile named %q", prof.Name)
		}
		cur.Calibration = prof.Calibration
		prof = cur
		cfg.UpsertFacilityProfile(cur)
		return nil
	}); err != nil {
		return CalibrateFacilityProfileOutput{}, err
	}
	out.Profile = prof
	return out, nil
}

// findJob looks a job up in a character's or corporation's job list,
// including completed jobs.
func (s *Service) findJob(ctx context.Context, characterID int32, corporationID, jobID int64) (IndustryJob, error) {
	client, err := s.openCharacter(ctx, characterID)
	if corporationID != 0 {
		if err != nil {
			return IndustryJob{}, fmt.Errorf("corporation jobs: %w", err)
		}
		raw, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]IndustryJob, int32, error) {
			return ListCorporationIndustryJobs(ctx, client, corporationID, true, page)
		})
		if err != nil {
			return IndustryJob{}, fmt.Errorf("corporation jobs: %w", err)
		}
		for _, j := range raw {
			if j.JobID == jobID {
				return j, nil
			}
		}
	} else {
		if err != nil {
			return IndustryJob{}, fmt.Errorf("character jobs: %w", err)
		}
		jobs, err := ListCharacterIndustryJobs(ctx, client, true)
		if err != nil {
			return IndustryJob{}, fmt.Errorf("character jobs: %w", err)
		}
		for _, j := range jobs {
			if j.JobID == jobID {
				return j, nil
			}
		}
	}
	return IndustryJob{}, fmt.Errorf("job %d not found", jobID)
}
