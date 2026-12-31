// Package project answers questions about a corporation's projects: listing
// them, one project's details, its contributors and one character's
// contribution. Its operations are exposed by the MCP server and the CLI
// through operation.Operation.
//
// The corporation and an acting logged-in character are given for every call;
// get_corporation_project_contribution also takes TargetCharacterID, whose
// contribution to look up, which need not be the acting character.
//
// list_corporation_project_contributors and list_corporation_projects use
// ESI's cursor-based pagination (after/before/limit, mutually exclusive
// after/before) instead of page numbers. After, Before and Limit are optional
// (the zero value omits the query parameter); NextAfter and NextBefore carry
// the response cursor so a caller can walk forward or backward.
package project

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	CorporationProjectContribution(ctx context.Context, corporationID int64, projectID string, targetCharacterID int64) (*esiapi.CorporationsProjectsContribution, error)
	CorporationProjectContributors(ctx context.Context, corporationID int64, projectID string, after, before string, limit int64) ([]esiapi.CorporationsProjectsContributorsContributor, *esiapi.Cursor, error)
	CorporationProjectDetail(ctx context.Context, corporationID int64, projectID string) (*esiapi.CorporationsProjectsDetail, error)
	CorporationProjectListing(ctx context.Context, corporationID int64, after, before string, limit int64, state string) ([]esiapi.CorporationsProjectsDetailProject, *esiapi.Cursor, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive *Name fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system, region, constellation, station, group and
// faction IDs to names for the additive *Name fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	RegionNames(ctx context.Context, ids []int64) map[int64]string
	ConstellationNames(ctx context.Context, ids []int64) map[int64]string
	StationNames(ctx context.Context, ids []int64) map[int64]string
	GroupNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the project operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	types         typeNames
	places        placeNames
}

// New returns a Service. openCharacter builds a character's ESI client, store
// is the logged-in character registry, and types and places resolve names. It
// is generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func New[C characterESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L, types T, places N,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
		types:      types,
		places:     places,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_corporation_projects",
			"List a corporation's projects, using a logged-in character's roles to authorize.",
			operation.Read, s.List),
		operation.New("get_corporation_project_detail",
			"Get the full details (configuration, progress, reward) of a corporation project, using a logged-in character's roles to authorize.",
			operation.Read, s.Detail),
		operation.New("list_corporation_project_contributors",
			"List the contributors to a corporation project, using a logged-in character's roles to authorize.",
			operation.Read, s.Contributors),
		operation.New("get_corporation_project_contribution",
			"Get a character's contribution to a corporation project, using a logged-in character's roles to authorize.",
			operation.Read, s.Contribution),
	}
}

// --- shared Configuration matcher types ---
//
// ESI's CorporationsProjectsDetailConfiguration is a 17-variant oneOf. Two variants (Manual,
// Unknown) are themselves free-form per ESI's own spec -- represented below as generic JSON-ish
// values since there is no further typed structure to map. The other 15 variants are built from a
// small set of reusable primitive matcher shapes; each is defined once here and reused by every
// variant that needs it, mirroring (and flattening) the generated package's own reuse of e.g.
// CorporationsProjectsDetailConfigurationcapturefwcomplexLocationsInner across CaptureFwComplex,
// DamageShip, DefendFwComplex, DestroyNpc, DestroyShip, LostShip, MineMaterial, RemoteBoostShield,
// RemoteRepairArmor, SalvageWreck, ScanSignature, and ShipInsurance.

// LocationMatcher is a oneOf{constellation, region, solar system} location filter -- at most one
// field is set, mirroring ESI's own oneOf. Shared by 12 of the 17 Configuration variants.
type LocationMatcher struct {
	ConstellationID   *int64 `json:"constellationId,omitempty"`
	ConstellationName string `json:"constellationName,omitempty"`
	RegionID          *int64 `json:"regionId,omitempty"`
	RegionName        string `json:"regionName,omitempty"`
	SolarSystemID     *int64 `json:"solarSystemId,omitempty"`
	SolarSystemName   string `json:"solarSystemName,omitempty"`
}

// IdentityMatcher is a oneOf{alliance, character, corporation, faction} identity filter. Shared by
// every Configuration variant with an "identities" field (DamageShip, DestroyShip, LostShip,
// RemoteBoostShield, RemoteRepairArmor, ShipInsurance).
type IdentityMatcher struct {
	AllianceID    *int64 `json:"allianceId,omitempty"`
	CharacterID   *int64 `json:"characterId,omitempty"`
	CorporationID *int64 `json:"corporationId,omitempty"`
	FactionID     *int64 `json:"factionId,omitempty"`
	FactionName   string `json:"factionName,omitempty"`
}

// ShipTypeMatcher is a oneOf{ship-tree group, type} filter. ESI's generated package produces two
// distinct Go types for this identical shape purely as a codegen artifact of the same oneOf
// appearing in two different parent contexts: GroupId on "ships" fields (DamageShip, DestroyShip,
// LostShip, RemoteBoostShield, RemoteRepairArmor, ShipInsurance) vs. GroupId1 on "items"/
// "materials" fields (DeliverItem, ManufactureItem, MineMaterial) -- verified from source, not
// assumed. This package flattens both to the same ShipTypeMatcher shape since the distinction
// carries no semantic meaning.
type ShipTypeMatcher struct {
	GroupID   *int64 `json:"groupId,omitempty"`
	GroupName string `json:"groupName,omitempty"`
	TypeID    *int64 `json:"typeId,omitempty"`
	TypeName  string `json:"typeName,omitempty"`
}

// DockingLocationMatcher is a oneOf{station, structure} docking-location filter. Shared by
// DeliverItem and ManufactureItem. StructureID gets no *Name sibling -- player structures aren't
// SDE data, out of scope per the design's explicit exclusion.
type DockingLocationMatcher struct {
	StationID   *int64 `json:"stationId,omitempty"`
	StationName string `json:"stationName,omitempty"`
	StructureID *int64 `json:"structureId,omitempty"`
}

// ArchetypeMatcher, FactionMatcher, CorporationMatcher, and SignatureMatcher are single-field
// matchers -- no oneOf, just one optional ID each -- reused across the variants below.
type ArchetypeMatcher struct {
	ArchetypeID *int64 `json:"archetypeId,omitempty"`
}
type FactionMatcher struct {
	FactionID   *int64 `json:"factionId,omitempty"`
	FactionName string `json:"factionName,omitempty"`
}
type CorporationMatcher struct {
	CorporationID *int64 `json:"corporationId,omitempty"`
}
type SignatureMatcher struct {
	SignatureTypeID *int64 `json:"signatureTypeId,omitempty"`
}

// ProjectConfiguration is the flattened form of CorporationsProjectsDetailConfiguration, ESI's
// 17-variant oneOf. Kind names the active variant using ESI's own snake_case discriminator (e.g.
// "capture_fw_complex", "damage_ship", ..., "manual", "unknown"); only the fields relevant to that
// Kind are populated below, every other field left zero. See toProjectConfiguration for the full
// variant-by-variant mapping.
type ProjectConfiguration struct {
	Kind string `json:"kind"`

	// capture_fw_complex, defend_fw_complex
	Archetypes []ArchetypeMatcher `json:"archetypes,omitempty"`
	Factions   []FactionMatcher   `json:"factions,omitempty"`

	// capture_fw_complex, damage_ship, defend_fw_complex, destroy_npc, destroy_ship, lost_ship,
	// mine_material, remote_boost_shield, remote_repair_armor, salvage_wreck, scan_signature,
	// ship_insurance
	Locations []LocationMatcher `json:"locations,omitempty"`

	// damage_ship, destroy_ship, lost_ship, remote_boost_shield, remote_repair_armor,
	// ship_insurance
	Identities []IdentityMatcher `json:"identities,omitempty"`
	Ships      []ShipTypeMatcher `json:"ships,omitempty"`

	// deliver_item, manufacture_item
	DockingLocations []DockingLocationMatcher `json:"dockingLocations,omitempty"`
	Items            []ShipTypeMatcher        `json:"items,omitempty"`
	OfficeID         *int64                   `json:"officeId,omitempty"`
	Owner            string                   `json:"owner,omitempty"`

	// mine_material
	Materials []ShipTypeMatcher `json:"materials,omitempty"`

	// earn_loyalty_point
	Corporations []CorporationMatcher `json:"corporations,omitempty"`

	// scan_signature
	Signatures []SignatureMatcher `json:"signatures,omitempty"`

	// ship_insurance
	ConflictType      string `json:"conflictType,omitempty"`
	ReimburseImplants bool   `json:"reimburseImplants,omitempty"`

	// manual -- free-form per ESI's own spec, no further typed structure to map
	Manual map[string]any `json:"manual,omitempty"`

	// unknown -- free-form per ESI's own spec
	UnknownType string `json:"unknownType,omitempty"`
	UnknownData any    `json:"unknownData,omitempty"`
}

func toLocationMatcher(v esiapi.CorporationsProjectsDetailConfigurationcapturefwcomplexLocationsInner) LocationMatcher {
	m := LocationMatcher{}
	if v.ConstellationId != nil {
		m.ConstellationID = v.ConstellationId.ConstellationId
	}
	if v.RegionId != nil {
		m.RegionID = v.RegionId.RegionId
	}
	if v.SolarSystemId != nil {
		m.SolarSystemID = v.SolarSystemId.SolarSystemId
	}
	return m
}

func toLocationMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationcapturefwcomplexLocationsInner) []LocationMatcher {
	out := make([]LocationMatcher, len(vs))
	for i, v := range vs {
		out[i] = toLocationMatcher(v)
	}
	return out
}

func toIdentityMatcher(v esiapi.CorporationsProjectsDetailConfigurationdamageshipIdentitiesInner) IdentityMatcher {
	m := IdentityMatcher{}
	if v.AllianceId != nil {
		m.AllianceID = v.AllianceId.AllianceId
	}
	if v.CharacterId != nil {
		m.CharacterID = v.CharacterId.CharacterId
	}
	if v.CorporationId != nil {
		m.CorporationID = v.CorporationId.CorporationId
	}
	if v.FactionId != nil {
		m.FactionID = v.FactionId.FactionId
	}
	return m
}

func toIdentityMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationdamageshipIdentitiesInner) []IdentityMatcher {
	out := make([]IdentityMatcher, len(vs))
	for i, v := range vs {
		out[i] = toIdentityMatcher(v)
	}
	return out
}

// toShipTypeMatchersShips maps the "ships"-field oneOf (GroupId/TypeId) shared by DamageShip,
// DestroyShip, LostShip, RemoteBoostShield, RemoteRepairArmor, and ShipInsurance.
func toShipTypeMatchersShips(vs []esiapi.CorporationsProjectsDetailConfigurationdamageshipShipsInner) []ShipTypeMatcher {
	out := make([]ShipTypeMatcher, len(vs))
	for i, v := range vs {
		m := ShipTypeMatcher{}
		if v.GroupId != nil {
			m.GroupID = v.GroupId.GroupId
		}
		if v.TypeId != nil {
			m.TypeID = v.TypeId.TypeId
		}
		out[i] = m
	}
	return out
}

// toShipTypeMatchersItems maps the "items"/"materials"-field oneOf (GroupId1/TypeId) shared by
// DeliverItem, ManufactureItem, and MineMaterial. See ShipTypeMatcher's doc comment for why this
// is a distinct generated Go type from the "ships"-field oneOf despite the identical shape.
func toShipTypeMatchersItems(vs []esiapi.CorporationsProjectsDetailConfigurationdeliveritemItemsInner) []ShipTypeMatcher {
	out := make([]ShipTypeMatcher, len(vs))
	for i, v := range vs {
		m := ShipTypeMatcher{}
		if v.GroupId1 != nil {
			m.GroupID = v.GroupId1.GroupId
		}
		if v.TypeId != nil {
			m.TypeID = v.TypeId.TypeId
		}
		out[i] = m
	}
	return out
}

func toDockingLocationMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationdeliveritemDockingLocationsInner) []DockingLocationMatcher {
	out := make([]DockingLocationMatcher, len(vs))
	for i, v := range vs {
		m := DockingLocationMatcher{}
		if v.StationId != nil {
			m.StationID = v.StationId.StationId
		}
		if v.StructureId != nil {
			m.StructureID = v.StructureId.StructureId
		}
		out[i] = m
	}
	return out
}

func toArchetypeMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationmatcherarchetype) []ArchetypeMatcher {
	out := make([]ArchetypeMatcher, len(vs))
	for i, v := range vs {
		out[i] = ArchetypeMatcher{ArchetypeID: v.ArchetypeId}
	}
	return out
}

func toFactionMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationmatcherfaction) []FactionMatcher {
	out := make([]FactionMatcher, len(vs))
	for i, v := range vs {
		out[i] = FactionMatcher{FactionID: v.FactionId}
	}
	return out
}

func toCorporationMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationmatchercorporation) []CorporationMatcher {
	out := make([]CorporationMatcher, len(vs))
	for i, v := range vs {
		out[i] = CorporationMatcher{CorporationID: v.CorporationId}
	}
	return out
}

func toSignatureMatchers(vs []esiapi.CorporationsProjectsDetailConfigurationmatchersignature) []SignatureMatcher {
	out := make([]SignatureMatcher, len(vs))
	for i, v := range vs {
		out[i] = SignatureMatcher{SignatureTypeID: v.SignatureTypeId}
	}
	return out
}

// toProjectConfiguration flattens ESI's 17-variant Configuration oneOf into ProjectConfiguration.
// Exactly one of cfg's pointer fields is expected non-nil per ESI's own oneOf contract; if somehow
// none are set, Kind is left "" and every other field zero.
func toProjectConfiguration(cfg esiapi.CorporationsProjectsDetailConfiguration) ProjectConfiguration {
	switch {
	case cfg.CaptureFwComplex != nil && cfg.CaptureFwComplex.CaptureFwComplex != nil:
		v := cfg.CaptureFwComplex.CaptureFwComplex
		return ProjectConfiguration{
			Kind:       "capture_fw_complex",
			Archetypes: toArchetypeMatchers(v.Archetypes),
			Factions:   toFactionMatchers(v.Factions),
			Locations:  toLocationMatchers(v.Locations),
		}
	case cfg.DamageShip != nil && cfg.DamageShip.DamageShip != nil:
		v := cfg.DamageShip.DamageShip
		return ProjectConfiguration{
			Kind:       "damage_ship",
			Identities: toIdentityMatchers(v.Identities),
			Locations:  toLocationMatchers(v.Locations),
			Ships:      toShipTypeMatchersShips(v.Ships),
		}
	case cfg.DefendFwComplex != nil && cfg.DefendFwComplex.DefendFwComplex != nil:
		v := cfg.DefendFwComplex.DefendFwComplex
		return ProjectConfiguration{
			Kind:       "defend_fw_complex",
			Archetypes: toArchetypeMatchers(v.Archetypes),
			Factions:   toFactionMatchers(v.Factions),
			Locations:  toLocationMatchers(v.Locations),
		}
	case cfg.DeliverItem != nil && cfg.DeliverItem.DeliverItem != nil:
		v := cfg.DeliverItem.DeliverItem
		return ProjectConfiguration{
			Kind:             "deliver_item",
			DockingLocations: toDockingLocationMatchers(v.DockingLocations),
			Items:            toShipTypeMatchersItems(v.Items),
			OfficeID:         v.OfficeId,
		}
	case cfg.DestroyNpc != nil && cfg.DestroyNpc.DestroyNpc != nil:
		v := cfg.DestroyNpc.DestroyNpc
		return ProjectConfiguration{
			Kind:      "destroy_npc",
			Locations: toLocationMatchers(v.Locations),
		}
	case cfg.DestroyShip != nil && cfg.DestroyShip.DestroyShip != nil:
		v := cfg.DestroyShip.DestroyShip
		return ProjectConfiguration{
			Kind:       "destroy_ship",
			Identities: toIdentityMatchers(v.Identities),
			Locations:  toLocationMatchers(v.Locations),
			Ships:      toShipTypeMatchersShips(v.Ships),
		}
	case cfg.EarnLoyaltyPoint != nil && cfg.EarnLoyaltyPoint.EarnLoyaltyPoint != nil:
		v := cfg.EarnLoyaltyPoint.EarnLoyaltyPoint
		return ProjectConfiguration{
			Kind:         "earn_loyalty_point",
			Corporations: toCorporationMatchers(v.Corporations),
		}
	case cfg.LostShip != nil && cfg.LostShip.LostShip != nil:
		v := cfg.LostShip.LostShip
		return ProjectConfiguration{
			Kind:       "lost_ship",
			Identities: toIdentityMatchers(v.Identities),
			Locations:  toLocationMatchers(v.Locations),
			Ships:      toShipTypeMatchersShips(v.Ships),
		}
	case cfg.Manual != nil:
		// Manual is itself free-form per ESI's own spec (map[string]interface{}) -- there is no
		// further typed structure to map, so it's passed through as-is.
		return ProjectConfiguration{
			Kind:   "manual",
			Manual: cfg.Manual.Manual,
		}
	case cfg.ManufactureItem != nil && cfg.ManufactureItem.ManufactureItem != nil:
		v := cfg.ManufactureItem.ManufactureItem
		return ProjectConfiguration{
			Kind:             "manufacture_item",
			DockingLocations: toDockingLocationMatchers(v.DockingLocations),
			Items:            toShipTypeMatchersItems(v.Items),
			Owner:            v.Owner,
		}
	case cfg.MineMaterial != nil && cfg.MineMaterial.MineMaterial != nil:
		v := cfg.MineMaterial.MineMaterial
		return ProjectConfiguration{
			Kind:      "mine_material",
			Locations: toLocationMatchers(v.Locations),
			Materials: toShipTypeMatchersItems(v.Materials),
		}
	case cfg.RemoteBoostShield != nil && cfg.RemoteBoostShield.RemoteBoostShield != nil:
		v := cfg.RemoteBoostShield.RemoteBoostShield
		return ProjectConfiguration{
			Kind:       "remote_boost_shield",
			Identities: toIdentityMatchers(v.Identities),
			Locations:  toLocationMatchers(v.Locations),
			Ships:      toShipTypeMatchersShips(v.Ships),
		}
	case cfg.RemoteRepairArmor != nil && cfg.RemoteRepairArmor.RemoteRepairArmor != nil:
		v := cfg.RemoteRepairArmor.RemoteRepairArmor
		return ProjectConfiguration{
			Kind:       "remote_repair_armor",
			Identities: toIdentityMatchers(v.Identities),
			Locations:  toLocationMatchers(v.Locations),
			Ships:      toShipTypeMatchersShips(v.Ships),
		}
	case cfg.SalvageWreck != nil && cfg.SalvageWreck.SalvageWreck != nil:
		v := cfg.SalvageWreck.SalvageWreck
		return ProjectConfiguration{
			Kind:      "salvage_wreck",
			Locations: toLocationMatchers(v.Locations),
		}
	case cfg.ScanSignature != nil && cfg.ScanSignature.ScanSignature != nil:
		v := cfg.ScanSignature.ScanSignature
		return ProjectConfiguration{
			Kind:       "scan_signature",
			Locations:  toLocationMatchers(v.Locations),
			Signatures: toSignatureMatchers(v.Signatures),
		}
	case cfg.ShipInsurance != nil && cfg.ShipInsurance.ShipInsurance != nil:
		v := cfg.ShipInsurance.ShipInsurance
		return ProjectConfiguration{
			Kind:              "ship_insurance",
			ConflictType:      v.ConflictType,
			Identities:        toIdentityMatchers(v.Identities),
			Locations:         toLocationMatchers(v.Locations),
			ReimburseImplants: v.ReimburseImplants,
			Ships:             toShipTypeMatchersShips(v.Ships),
		}
	case cfg.Unknown != nil && cfg.Unknown.Unknown != nil:
		v := cfg.Unknown.Unknown
		// Unknown is itself free-form per ESI's own spec (Data is interface{}) -- there is no
		// further typed structure to map, so it's passed through as-is alongside ESI's own Type
		// discriminator string.
		return ProjectConfiguration{
			Kind:        "unknown",
			UnknownType: v.Type,
			UnknownData: v.Data,
		}
	default:
		return ProjectConfiguration{}
	}
}

// --- shared project summary/detail types ---

type ProjectProgress struct {
	Current int64 `json:"current"`
	Desired int64 `json:"desired"`
}

func toProjectProgress(p esiapi.CorporationsProjectsDetailProgress) ProjectProgress {
	return ProjectProgress{Current: p.Current, Desired: p.Desired}
}

type ProjectReward struct {
	Initial   float64 `json:"initial"`
	Remaining float64 `json:"remaining"`
}

func toProjectReward(r *esiapi.CorporationsProjectsDetailReward) *ProjectReward {
	if r == nil {
		return nil
	}
	return &ProjectReward{Initial: r.Initial, Remaining: r.Remaining}
}

// ProjectSummary is one entry from list_corporation_projects (CorporationsProjectsDetailProject).
type ProjectSummary struct {
	ProjectID    string          `json:"projectId"`
	Name         string          `json:"name"`
	State        string          `json:"state"`
	LastModified time.Time       `json:"lastModified"`
	Progress     ProjectProgress `json:"progress"`
	Reward       *ProjectReward  `json:"reward,omitempty"`
}

func toProjectSummary(p esiapi.CorporationsProjectsDetailProject) ProjectSummary {
	return ProjectSummary{
		ProjectID:    p.Id,
		Name:         p.Name,
		State:        p.State,
		LastModified: p.LastModified,
		Progress:     toProjectProgress(p.Progress),
		Reward:       toProjectReward(p.Reward),
	}
}

// ProjectContributionLimits mirrors CorporationsProjectsDetailContribution -- the project's
// configured contribution limits/rates, not any one contributor's progress.
type ProjectContributionLimits struct {
	ParticipationLimit    *int64   `json:"participationLimit,omitempty"`
	RewardPerContribution *float64 `json:"rewardPerContribution,omitempty"`
	SubmissionLimit       *int64   `json:"submissionLimit,omitempty"`
	SubmissionMultiplier  *float64 `json:"submissionMultiplier,omitempty"`
}

func toProjectContributionLimits(c *esiapi.CorporationsProjectsDetailContribution) *ProjectContributionLimits {
	if c == nil {
		return nil
	}
	return &ProjectContributionLimits{
		ParticipationLimit:    c.ParticipationLimit,
		RewardPerContribution: c.RewardPerContribution,
		SubmissionLimit:       c.SubmissionLimit,
		SubmissionMultiplier:  c.SubmissionMultiplier,
	}
}

type ProjectCreator struct {
	CreatorID int64  `json:"creatorId"`
	Name      string `json:"name"`
}

type ProjectDetails struct {
	Career      string     `json:"career"`
	Created     time.Time  `json:"created"`
	Description string     `json:"description"`
	Expires     *time.Time `json:"expires,omitempty"`
	Finished    *time.Time `json:"finished,omitempty"`
}

// --- get_corporation_project_contribution ---

type ContributionInput struct {
	CharacterID       int32  `json:"characterId" jsonschema:"the character ID to check (whose stored auth token authenticates this call)"`
	CorporationID     int64  `json:"corporationId" jsonschema:"the corporation ID the project belongs to"`
	ProjectID         string `json:"projectId" jsonschema:"the project ID, from {{op list_corporation_projects}}"`
	TargetCharacterID int64  `json:"targetCharacterId" jsonschema:"the character ID whose contribution to look up -- may differ from {{in get_corporation_project_contribution.characterId}}"`
}

type ContributionOutput struct {
	CharacterID       int32      `json:"characterId"`
	CorporationID     int64      `json:"corporationId"`
	ProjectID         string     `json:"projectId"`
	TargetCharacterID int64      `json:"targetCharacterId"`
	Contributed       int64      `json:"contributed"`
	LastModified      *time.Time `json:"lastModified,omitempty"`
}

// Contribution gets one character's contribution to a project.
func (s *Service) Contribution(ctx context.Context, in ContributionInput) (ContributionOutput, error) {
	const what = "get corporation project contribution"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ContributionOutput{}, err
	}
	contribution, err := client.CorporationProjectContribution(ctx, in.CorporationID, in.ProjectID, in.TargetCharacterID)
	if err != nil {
		return ContributionOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return ContributionOutput{
		CharacterID:       in.CharacterID,
		CorporationID:     in.CorporationID,
		ProjectID:         in.ProjectID,
		TargetCharacterID: in.TargetCharacterID,
		Contributed:       contribution.Contributed,
		LastModified:      contribution.LastModified,
	}, nil
}

// --- list_corporation_project_contributors (cursor-paginated) ---

type Contributor struct {
	ContributorID int64  `json:"contributorId"`
	Name          string `json:"name"`
	Contributed   int64  `json:"contributed"`
}

type ContributorsInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation ID the project belongs to"`
	ProjectID     string `json:"projectId" jsonschema:"the project ID, from {{op list_corporation_projects}}"`
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"max records to return; omit for ESI's default"`
}

type ContributorsOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	ProjectID     string        `json:"projectId"`
	Contributors  []Contributor `json:"contributors"`
	NextAfter     *string       `json:"nextAfter,omitempty"`
	NextBefore    *string       `json:"nextBefore,omitempty"`
}

// Contributors lists the contributors to a project.
func (s *Service) Contributors(ctx context.Context, in ContributorsInput) (ContributorsOutput, error) {
	const what = "list corporation project contributors"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ContributorsOutput{}, err
	}
	contributors, cursor, err := client.CorporationProjectContributors(ctx, in.CorporationID, in.ProjectID, in.After, in.Before, in.Limit)
	if err != nil {
		return ContributorsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]Contributor, len(contributors))
	for i, c := range contributors {
		out[i] = Contributor{ContributorID: c.Id, Name: c.Name, Contributed: c.Contributed}
	}
	result := ContributorsOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, ProjectID: in.ProjectID, Contributors: out,
	}
	if cursor != nil {
		result.NextAfter = cursor.After
		result.NextBefore = cursor.Before
	}
	return result, nil
}

// --- get_corporation_project_detail ---

type DetailInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation ID the project belongs to"`
	ProjectID     string `json:"projectId" jsonschema:"the project ID, from {{op list_corporation_projects}}"`
}

type DetailOutput struct {
	CharacterID   int32                      `json:"characterId"`
	CorporationID int64                      `json:"corporationId"`
	ProjectID     string                     `json:"projectId"`
	Configuration ProjectConfiguration       `json:"configuration"`
	Contribution  *ProjectContributionLimits `json:"contribution,omitempty"`
	Creator       ProjectCreator             `json:"creator"`
	Details       ProjectDetails             `json:"details"`
	LastModified  time.Time                  `json:"lastModified"`
	Name          string                     `json:"name"`
	Progress      ProjectProgress            `json:"progress"`
	Reward        *ProjectReward             `json:"reward,omitempty"`
	State         string                     `json:"state"`
}

// Detail gets the full details of a project, with names for the types,
// groups, factions and places its configuration refers to.
func (s *Service) Detail(ctx context.Context, in DetailInput) (DetailOutput, error) {
	const what = "get corporation project detail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DetailOutput{}, err
	}
	detail, err := client.CorporationProjectDetail(ctx, in.CorporationID, in.ProjectID)
	if err != nil {
		return DetailOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	configuration := toProjectConfiguration(detail.Configuration)

	var ids []int64
	for _, group := range [][]ShipTypeMatcher{configuration.Ships, configuration.Items, configuration.Materials} {
		for _, m := range group {
			if m.TypeID != nil {
				ids = append(ids, *m.TypeID)
			}
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for _, group := range [][]ShipTypeMatcher{configuration.Ships, configuration.Items, configuration.Materials} {
		for i := range group {
			if group[i].TypeID != nil {
				group[i].TypeName = names[*group[i].TypeID]
			}
		}
	}

	var systemIDs, regionIDs, constellationIDs, stationIDs []int64
	for _, l := range configuration.Locations {
		if l.SolarSystemID != nil {
			systemIDs = append(systemIDs, *l.SolarSystemID)
		}
		if l.RegionID != nil {
			regionIDs = append(regionIDs, *l.RegionID)
		}
		if l.ConstellationID != nil {
			constellationIDs = append(constellationIDs, *l.ConstellationID)
		}
	}
	for _, d := range configuration.DockingLocations {
		if d.StationID != nil {
			stationIDs = append(stationIDs, *d.StationID)
		}
	}
	systemNames := s.places.SystemNames(ctx, systemIDs)
	regionNames := s.places.RegionNames(ctx, regionIDs)
	constellationNames := s.places.ConstellationNames(ctx, constellationIDs)
	stationNames := s.places.StationNames(ctx, stationIDs)
	for i := range configuration.Locations {
		if configuration.Locations[i].SolarSystemID != nil {
			configuration.Locations[i].SolarSystemName = systemNames[*configuration.Locations[i].SolarSystemID]
		}
		if configuration.Locations[i].RegionID != nil {
			configuration.Locations[i].RegionName = regionNames[*configuration.Locations[i].RegionID]
		}
		if configuration.Locations[i].ConstellationID != nil {
			configuration.Locations[i].ConstellationName = constellationNames[*configuration.Locations[i].ConstellationID]
		}
	}
	for i := range configuration.DockingLocations {
		if configuration.DockingLocations[i].StationID != nil {
			configuration.DockingLocations[i].StationName = stationNames[*configuration.DockingLocations[i].StationID]
		}
	}

	var groupIDs, factionIDs []int64
	for _, group := range [][]ShipTypeMatcher{configuration.Ships, configuration.Items, configuration.Materials} {
		for _, m := range group {
			if m.GroupID != nil {
				groupIDs = append(groupIDs, *m.GroupID)
			}
		}
	}
	for _, ident := range configuration.Identities {
		if ident.FactionID != nil {
			factionIDs = append(factionIDs, *ident.FactionID)
		}
	}
	for _, fm := range configuration.Factions {
		if fm.FactionID != nil {
			factionIDs = append(factionIDs, *fm.FactionID)
		}
	}
	groupNames := s.places.GroupNames(ctx, groupIDs)
	factionNames := s.places.FactionNames(ctx, factionIDs)
	for _, group := range [][]ShipTypeMatcher{configuration.Ships, configuration.Items, configuration.Materials} {
		for i := range group {
			if group[i].GroupID != nil {
				group[i].GroupName = groupNames[*group[i].GroupID]
			}
		}
	}
	for i := range configuration.Identities {
		if configuration.Identities[i].FactionID != nil {
			configuration.Identities[i].FactionName = factionNames[*configuration.Identities[i].FactionID]
		}
	}
	for i := range configuration.Factions {
		if configuration.Factions[i].FactionID != nil {
			configuration.Factions[i].FactionName = factionNames[*configuration.Factions[i].FactionID]
		}
	}

	return DetailOutput{
		CharacterID:   in.CharacterID,
		CorporationID: in.CorporationID,
		ProjectID:     in.ProjectID,
		Configuration: configuration,
		Contribution:  toProjectContributionLimits(detail.Contribution),
		Creator:       ProjectCreator{CreatorID: detail.Creator.Id, Name: detail.Creator.Name},
		Details: ProjectDetails{
			Career: detail.Details.Career, Created: detail.Details.Created, Description: detail.Details.Description,
			Expires: detail.Details.Expires, Finished: detail.Details.Finished,
		},
		LastModified: detail.LastModified,
		Name:         detail.Name,
		Progress:     toProjectProgress(detail.Progress),
		Reward:       toProjectReward(detail.Reward),
		State:        detail.State,
	}, nil
}

// --- list_corporation_projects (cursor-paginated) ---

type ListInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation ID to look up"`
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"max records to return; omit for ESI's default"`
	State         string `json:"state,omitempty" jsonschema:"filter by project state; omit for ESI's default (Active)"`
}

type ListOutput struct {
	CharacterID   int32            `json:"characterId"`
	CorporationID int64            `json:"corporationId"`
	Projects      []ProjectSummary `json:"projects"`
	NextAfter     *string          `json:"nextAfter,omitempty"`
	NextBefore    *string          `json:"nextBefore,omitempty"`
}

// List lists a corporation's projects.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list corporation projects"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	projects, cursor, err := client.CorporationProjectListing(ctx, in.CorporationID, in.After, in.Before, in.Limit, in.State)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]ProjectSummary, len(projects))
	for i, p := range projects {
		out[i] = toProjectSummary(p)
	}
	result := ListOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Projects: out}
	if cursor != nil {
		result.NextAfter = cursor.After
		result.NextBefore = cursor.Before
	}
	return result, nil
}
