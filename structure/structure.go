// Package structure answers questions about a corporation's structures: its
// Upwell structures, starbases, skyhooks and sovereignty hubs, and the
// skyhooks open to raiding. Its operations are exposed by the MCP server and
// the CLI through operation.Operation.
package structure

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	CorporationStructures(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error)
	CorporationStarbases(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error)
	CorporationStarbaseDetail(ctx context.Context, corporationID int64, starbaseID int64, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error)
	CorporationSkyhooks(ctx context.Context, corporationID int64) ([]esiapi.CorporationsStructuresSkyhooksListingSkyhook, error)
	CorporationSkyhookDetail(ctx context.Context, corporationID, skyhookID int64) (*esiapi.CorporationsStructuresSkyhooksDetail, error)
	CorporationSovereigntyHubs(ctx context.Context, corporationID int64) ([]esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub, error)
	CorporationSovereigntyHubDetail(ctx context.Context, corporationID, sovereigntyHubID int64) (*esiapi.CorporationsStructuresSovereigntyHubsDetail, error)
	UniverseStructureDetail(ctx context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
	CharacterClones(ctx context.Context) (*esiapi.CharactersCharacterIdClonesGet, error)
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	RaidableSkyhooks(ctx context.Context) ([]esiapi.SkyhooksRaidableVulnerableskyhook, error)
	UniverseStructures(ctx context.Context, filter string) ([]int64, error)
	// UniverseNamesByID is what universe.ResolveNames calls.
	UniverseNamesByID(ctx context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error)
}

// structureESI is the one ESI call Get makes. The trade hub and saved
// structure tools read a structure through it too.
type structureESI interface {
	UniverseStructureDetail(ctx context.Context, structureID int64) (*esiapi.UniverseStructuresStructureIdGet, error)
}

// store is the config calls Service makes: the logged-in check and the
// saved structures. *config.Store satisfies it.
type store interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// staticSDE is the SDE calls save_structure makes. *sde.Store satisfies it.
type staticSDE interface {
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
	RoutingSystems(ctx context.Context, userAgent string) ([]sde.RoutingSystem, error)
}

// typeNames resolves type IDs to names for the additive *Name fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system, planet and moon IDs to names for the additive
// *Name fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	PlanetNames(ctx context.Context, ids []int64) map[int64]string
	MoonNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the structure operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	store         store
	types         typeNames
	places        placeNames
	static        staticSDE
	userAgent     string
	now           func() time.Time
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, store is the logged-in character registry and the
// saved structures, and types and places resolve names. static and userAgent
// read the SDE for save_structure, and now is the clock that dates a clone bay
// record. It is generic so callers outside the package can pass concrete
// values without naming the unexported interfaces.
func New[C characterESI, P publicESI, L store, T typeNames, N placeNames, S staticSDE](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T, places N, static S, userAgent string, now func() time.Time,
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
		openPublic: func() publicESI { return openPublic() },
		store:      store,
		types:      types,
		places:     places,
		static:     static,
		userAgent:  userAgent,
		now:        now,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_corporation_structures",
			"List a corporation's structures, using a logged-in character's roles to authorize.",
			operation.Read, s.List),
		operation.New("list_corporation_starbases",
			"List a corporation's starbases (POSes), using a logged-in character's roles to authorize.",
			operation.Read, s.Starbases),
		operation.New("get_corporation_starbase",
			"Get detail for one of a corporation's starbases (POSes), using a logged-in character's roles to authorize.",
			operation.Read, s.Starbase),
		operation.New("list_corporation_skyhooks",
			"List the given corporation's skyhooks (includes resolved planet name).",
			operation.Read, s.Skyhooks),
		operation.New("get_corporation_skyhook",
			"Get full detail on one of the given corporation's skyhooks: workforce, reagent stock, active/reinforcement state, and theft vulnerability window.",
			operation.Read, s.Skyhook),
		operation.New("list_raidable_skyhooks",
			"List upcoming raidable skyhooks (public data, no character scope required).",
			operation.Read, s.RaidableSkyhooks),
		operation.New("list_corporation_sovereignty_hubs",
			"List the given corporation's sovereignty hubs (includes resolved solar system name).",
			operation.Read, s.SovereigntyHubs),
		operation.New("get_corporation_sovereignty_hub",
			"Get full detail on one of the given corporation's sovereignty hubs: reagent bay, power/workforce resources, upgrades, vulnerability window, and workforce transport configuration/state.",
			operation.Read, s.SovereigntyHub),
		operation.New("list_universe_structures",
			"List every publicly-listed player structure ID (public data, no character required).",
			operation.Read, s.Public),
		operation.New("get_universe_structure",
			"Get a player structure's name, owner, solar system, type, and position. The given character must have docking access to the structure.",
			operation.Read, s.UniverseStructure),
		operation.New("list_structures", listStructuresDescription, operation.Write, s.ListSaved),
		operation.New("save_structure",
			"Save an NPC station or Upwell structure the user works from, or update one. Its name, type, system and owner are filled in from the game (an Upwell structure needs a character with docking access the first time). Record what the user tells you: what they use it for, its facility profile, a clone bay they checked in game ({{in save_structure.cloneBay}} yes or no), and notes. Offer to save a location whenever a plan uses one that isn't saved yet. Returns every value it changed, old and new, so you can tell the user what was recorded. Writes to ~/.neat/structures.yaml only.",
			operation.Write, s.Save),
		operation.New("delete_structure",
			"Delete a saved station or structure from ~/.neat/structures.yaml.",
			operation.Write, s.Delete),
	}
}

// pageOrOne reports the page a paginated read answered: the one asked for, or
// 1 when none was.
func pageOrOne(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}

// --- list_corporation_structures ---

// StructureService is one service fitted to a structure and its state.
type StructureService struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Structure is one of a corporation's structures.
type Structure struct {
	CorporationID      int64              `json:"corporationId"`
	FuelExpires        *time.Time         `json:"fuelExpires,omitempty"`
	Name               *string            `json:"name,omitempty"`
	NextReinforceApply *time.Time         `json:"nextReinforceApply,omitempty"`
	NextReinforceHour  *int64             `json:"nextReinforceHour,omitempty"`
	ProfileID          int64              `json:"profileId"`
	ReinforceHour      *int64             `json:"reinforceHour,omitempty"`
	Services           []StructureService `json:"services,omitempty"`
	State              string             `json:"state"`
	StateTimerEnd      *time.Time         `json:"stateTimerEnd,omitempty"`
	StateTimerStart    *time.Time         `json:"stateTimerStart,omitempty"`
	StructureID        int64              `json:"structureId"`
	SystemID           int64              `json:"systemId"`
	SystemName         string             `json:"systemName,omitempty"`
	TypeID             int64              `json:"typeId"`
	TypeName           string             `json:"typeName,omitempty"`
	UnanchorsAt        *time.Time         `json:"unanchorsAt,omitempty"`
}

// ListInput is list_corporation_structures's tool input.
type ListInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// ListOutput is list_corporation_structures's tool result.
type ListOutput struct {
	CharacterID   int32       `json:"characterId"`
	CorporationID int64       `json:"corporationId"`
	Page          int32       `json:"page"`
	TotalPages    int32       `json:"totalPages"`
	Structures    []Structure `json:"structures"`
}

// List returns one page of a corporation's structures, naming each one's type
// and system.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "list corporation structures")
	if err != nil {
		return ListOutput{}, err
	}
	raw, totalPages, err := client.CorporationStructures(ctx, in.CorporationID, in.Page)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list corporation structures: %w", err)
	}
	structures := make([]Structure, len(raw))
	for i, st := range raw {
		services := make([]StructureService, len(st.Services))
		for j, svc := range st.Services {
			services[j] = StructureService{Name: svc.Name, State: svc.State}
		}
		structures[i] = Structure{
			CorporationID: st.CorporationId, FuelExpires: st.FuelExpires, Name: st.Name,
			NextReinforceApply: st.NextReinforceApply, NextReinforceHour: st.NextReinforceHour, ProfileID: st.ProfileId,
			ReinforceHour: st.ReinforceHour, Services: services, State: st.State,
			StateTimerEnd: st.StateTimerEnd, StateTimerStart: st.StateTimerStart, StructureID: st.StructureId,
			SystemID: st.SystemId, TypeID: st.TypeId, UnanchorsAt: st.UnanchorsAt,
		}
	}
	typeIDs := make([]int64, len(structures))
	systemIDs := make([]int64, len(structures))
	for i := range structures {
		typeIDs[i] = structures[i].TypeID
		systemIDs[i] = structures[i].SystemID
	}
	typeNames := s.types.TypeNames(ctx, typeIDs)
	systemNames := s.places.SystemNames(ctx, systemIDs)
	for i := range structures {
		structures[i].TypeName = typeNames[structures[i].TypeID]
		structures[i].SystemName = systemNames[structures[i].SystemID]
	}
	return ListOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageOrOne(in.Page), TotalPages: totalPages, Structures: structures}, nil
}

// --- list_corporation_starbases ---

// Starbase is one of a corporation's starbases (POSes).
type Starbase struct {
	MoonID          *int64     `json:"moonId,omitempty"`
	MoonName        string     `json:"moonName,omitempty"`
	OnlinedSince    *time.Time `json:"onlinedSince,omitempty"`
	ReinforcedUntil *time.Time `json:"reinforcedUntil,omitempty"`
	StarbaseID      int64      `json:"starbaseId"`
	State           *string    `json:"state,omitempty"`
	SystemID        int64      `json:"systemId"`
	SystemName      string     `json:"systemName,omitempty"`
	TypeID          int64      `json:"typeId"`
	TypeName        string     `json:"typeName,omitempty"`
	UnanchorAt      *time.Time `json:"unanchorAt,omitempty"`
}

// StarbasesInput is list_corporation_starbases's tool input.
type StarbasesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// StarbasesOutput is list_corporation_starbases's tool result.
type StarbasesOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Page          int32      `json:"page"`
	TotalPages    int32      `json:"totalPages"`
	Starbases     []Starbase `json:"starbases"`
}

// Starbases returns one page of a corporation's starbases, naming each one's
// type, system and moon.
func (s *Service) Starbases(ctx context.Context, in StarbasesInput) (StarbasesOutput, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "list corporation starbases")
	if err != nil {
		return StarbasesOutput{}, err
	}
	raw, totalPages, err := client.CorporationStarbases(ctx, in.CorporationID, in.Page)
	if err != nil {
		return StarbasesOutput{}, fmt.Errorf("list corporation starbases: %w", err)
	}
	starbases := make([]Starbase, len(raw))
	for i, sb := range raw {
		starbases[i] = Starbase{
			MoonID: sb.MoonId, OnlinedSince: sb.OnlinedSince, ReinforcedUntil: sb.ReinforcedUntil,
			StarbaseID: sb.StarbaseId, State: sb.State, SystemID: sb.SystemId, TypeID: sb.TypeId, UnanchorAt: sb.UnanchorAt,
		}
	}
	typeIDs := make([]int64, len(starbases))
	systemIDs := make([]int64, len(starbases))
	var moonIDs []int64
	for i, sb := range starbases {
		typeIDs[i] = sb.TypeID
		systemIDs[i] = sb.SystemID
		if sb.MoonID != nil {
			moonIDs = append(moonIDs, *sb.MoonID)
		}
	}
	typeNames := s.types.TypeNames(ctx, typeIDs)
	systemNames := s.places.SystemNames(ctx, systemIDs)
	moonNames := s.places.MoonNames(ctx, moonIDs)
	for i := range starbases {
		starbases[i].TypeName = typeNames[starbases[i].TypeID]
		starbases[i].SystemName = systemNames[starbases[i].SystemID]
		if starbases[i].MoonID != nil {
			starbases[i].MoonName = moonNames[*starbases[i].MoonID]
		}
	}
	return StarbasesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageOrOne(in.Page), TotalPages: totalPages, Starbases: starbases}, nil
}

// --- get_corporation_starbase ---

// StarbaseFuel is one fuel in a starbase's fuel bay.
type StarbaseFuel struct {
	Quantity int64  `json:"quantity"`
	TypeID   int64  `json:"typeId"`
	TypeName string `json:"typeName,omitempty"`
}

// StarbaseDetail is a starbase's configuration and fuel.
type StarbaseDetail struct {
	AllowAllianceMembers                bool           `json:"allowAllianceMembers"`
	AllowCorporationMembers             bool           `json:"allowCorporationMembers"`
	Anchor                              string         `json:"anchor"`
	AttackIfAtWar                       bool           `json:"attackIfAtWar"`
	AttackIfOtherSecurityStatusDropping bool           `json:"attackIfOtherSecurityStatusDropping"`
	AttackSecurityStatusThreshold       *float64       `json:"attackSecurityStatusThreshold,omitempty"`
	AttackStandingThreshold             *float64       `json:"attackStandingThreshold,omitempty"`
	FuelBayTake                         string         `json:"fuelBayTake"`
	FuelBayView                         string         `json:"fuelBayView"`
	Fuels                               []StarbaseFuel `json:"fuels,omitempty"`
	Offline                             string         `json:"offline"`
	Online                              string         `json:"online"`
	Unanchor                            string         `json:"unanchor"`
	UseAllianceStandings                bool           `json:"useAllianceStandings"`
}

// StarbaseInput is get_corporation_starbase's tool input.
type StarbaseInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	StarbaseID    int64 `json:"starbaseId" jsonschema:"the starbase (POS) ID to look up"`
	SystemID      int64 `json:"systemId" jsonschema:"the solar system ID the starbase is in"`
}

// StarbaseOutput is get_corporation_starbase's tool result.
type StarbaseOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	StarbaseID    int64          `json:"starbaseId"`
	Detail        StarbaseDetail `json:"detail"`
}

// Starbase returns one of a corporation's starbases, naming its fuels' types.
func (s *Service) Starbase(ctx context.Context, in StarbaseInput) (StarbaseOutput, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "get corporation starbase")
	if err != nil {
		return StarbaseOutput{}, err
	}
	d, err := client.CorporationStarbaseDetail(ctx, in.CorporationID, in.StarbaseID, in.SystemID)
	if err != nil {
		return StarbaseOutput{}, fmt.Errorf("get corporation starbase: %w", err)
	}
	fuels := make([]StarbaseFuel, len(d.Fuels))
	ids := make([]int64, len(d.Fuels))
	for i, f := range d.Fuels {
		fuels[i] = StarbaseFuel{Quantity: f.Quantity, TypeID: f.TypeId}
		ids[i] = f.TypeId
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range fuels {
		fuels[i].TypeName = names[fuels[i].TypeID]
	}
	return StarbaseOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, StarbaseID: in.StarbaseID,
		Detail: StarbaseDetail{
			AllowAllianceMembers: d.AllowAllianceMembers, AllowCorporationMembers: d.AllowCorporationMembers,
			Anchor: d.Anchor, AttackIfAtWar: d.AttackIfAtWar, AttackIfOtherSecurityStatusDropping: d.AttackIfOtherSecurityStatusDropping,
			AttackSecurityStatusThreshold: d.AttackSecurityStatusThreshold, AttackStandingThreshold: d.AttackStandingThreshold,
			FuelBayTake: d.FuelBayTake, FuelBayView: d.FuelBayView, Fuels: fuels,
			Offline: d.Offline, Online: d.Online, Unanchor: d.Unanchor, UseAllianceStandings: d.UseAllianceStandings,
		},
	}, nil
}

// --- list_corporation_skyhooks ---

// Skyhook is one of a corporation's skyhooks.
type Skyhook struct {
	ID         int64  `json:"id"`
	PlanetID   int64  `json:"planetId"`
	PlanetName string `json:"planetName,omitempty"`
}

// SkyhooksInput is list_corporation_skyhooks's tool input.
type SkyhooksInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

// SkyhooksOutput is list_corporation_skyhooks's tool result.
type SkyhooksOutput struct {
	CharacterID   int32     `json:"characterId"`
	CorporationID int64     `json:"corporationId"`
	Skyhooks      []Skyhook `json:"skyhooks"`
}

// Skyhooks returns a corporation's skyhooks, naming each one's planet.
func (s *Service) Skyhooks(ctx context.Context, in SkyhooksInput) (SkyhooksOutput, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "list corporation skyhooks")
	if err != nil {
		return SkyhooksOutput{}, err
	}
	raw, err := client.CorporationSkyhooks(ctx, in.CorporationID)
	if err != nil {
		return SkyhooksOutput{}, fmt.Errorf("list corporation skyhooks: read skyhooks of corporation %d: %w", in.CorporationID, err)
	}
	hooks := make([]Skyhook, len(raw))
	ids := make([]int64, len(raw))
	for i, h := range raw {
		hooks[i] = Skyhook{ID: h.Id, PlanetID: h.PlanetId}
		ids[i] = h.PlanetId
	}
	names := s.places.PlanetNames(ctx, ids)
	for i := range hooks {
		hooks[i].PlanetName = names[hooks[i].PlanetID]
	}
	return SkyhooksOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Skyhooks: hooks}, nil
}

// --- get_corporation_skyhook ---

// SkyhookReagent is one reagent in a skyhook's stock.
type SkyhookReagent struct {
	LastCycle      time.Time `json:"lastCycle"`
	SecuredStock   int64     `json:"securedStock"`
	TypeID         int64     `json:"typeId"`
	TypeName       string    `json:"typeName,omitempty"`
	UnsecuredStock int64     `json:"unsecuredStock"`
}

// SkyhookDetail is get_corporation_skyhook's tool result.
type SkyhookDetail struct {
	EffectiveWorkforce      *int64           `json:"effectiveWorkforce,omitempty"`
	ID                      int64            `json:"id"`
	PlanetID                int64            `json:"planetId"`
	PlanetName              string           `json:"planetName,omitempty"`
	IsActive                bool             `json:"isActive"`
	Reagents                []SkyhookReagent `json:"reagents,omitempty"`
	ReinforcementEnd        *time.Time       `json:"reinforcementEnd,omitempty"`
	State                   string           `json:"state"`
	TheftVulnerabilityStart *time.Time       `json:"theftVulnerabilityStart,omitempty"`
	TheftVulnerabilityEnd   *time.Time       `json:"theftVulnerabilityEnd,omitempty"`
}

// SkyhookInput is get_corporation_skyhook's tool input.
type SkyhookInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	SkyhookID     int64 `json:"skyhookId" jsonschema:"the skyhook ID to look up"`
}

// Skyhook returns one of a corporation's skyhooks, naming its reagents' types
// and its planet.
func (s *Service) Skyhook(ctx context.Context, in SkyhookInput) (SkyhookDetail, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "get corporation skyhook")
	if err != nil {
		return SkyhookDetail{}, err
	}
	d, err := client.CorporationSkyhookDetail(ctx, in.CorporationID, in.SkyhookID)
	if err != nil {
		return SkyhookDetail{}, fmt.Errorf("get corporation skyhook: read skyhook %d of corporation %d: %w", in.SkyhookID, in.CorporationID, err)
	}
	out := SkyhookDetail{
		EffectiveWorkforce: d.EffectiveWorkforce,
		ID:                 d.Id,
		PlanetID:           d.PlanetId,
		IsActive:           d.IsActive,
		State:              d.State,
	}
	if len(d.Reagents) > 0 {
		out.Reagents = make([]SkyhookReagent, len(d.Reagents))
		for i, r := range d.Reagents {
			out.Reagents[i] = SkyhookReagent{
				LastCycle: r.LastCycle, SecuredStock: r.SecuredStock, TypeID: r.TypeId, UnsecuredStock: r.UnsecuredStock,
			}
		}
	}
	if d.ReinforcementTimer != nil {
		out.ReinforcementEnd = &d.ReinforcementTimer.End
	}
	if d.TheftVulnerability != nil {
		out.TheftVulnerabilityStart = &d.TheftVulnerability.Start
		out.TheftVulnerabilityEnd = &d.TheftVulnerability.End
	}
	ids := make([]int64, len(out.Reagents))
	for i, r := range out.Reagents {
		ids[i] = r.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range out.Reagents {
		out.Reagents[i].TypeName = names[out.Reagents[i].TypeID]
	}
	out.PlanetName = s.places.PlanetNames(ctx, []int64{out.PlanetID})[out.PlanetID]
	return out, nil
}

// --- list_raidable_skyhooks ---

// SkyhookSummary is one upcoming raidable skyhook.
type SkyhookSummary struct {
	PlanetID                int64     `json:"planetId"`
	PlanetName              string    `json:"planetName,omitempty"`
	SolarSystemID           int64     `json:"solarSystemId"`
	SolarSystemName         string    `json:"solarSystemName,omitempty"`
	TheftVulnerabilityStart time.Time `json:"theftVulnerabilityStart"`
	TheftVulnerabilityEnd   time.Time `json:"theftVulnerabilityEnd"`
}

// RaidableSkyhooksInput is list_raidable_skyhooks's tool input. It still takes
// a characterId, purely for the logged-in check: the ESI call is public and
// needs no character scope at all.
type RaidableSkyhooksInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// RaidableSkyhooksOutput is list_raidable_skyhooks's tool result.
type RaidableSkyhooksOutput struct {
	Skyhooks []SkyhookSummary `json:"skyhooks"`
}

// RaidableSkyhooks returns the upcoming raidable skyhooks, naming each one's
// system and planet. It reads through the public client: the character is only
// checked to be logged in.
func (s *Service) RaidableSkyhooks(ctx context.Context, in RaidableSkyhooksInput) (RaidableSkyhooksOutput, error) {
	found, err := character.Known(s.store, in.CharacterID)
	if err != nil {
		return RaidableSkyhooksOutput{}, err
	}
	if !found {
		return RaidableSkyhooksOutput{}, fmt.Errorf("list raidable skyhooks for character %d: %w", in.CharacterID, character.ErrNotFound)
	}
	raw, err := s.openPublic().RaidableSkyhooks(ctx)
	if err != nil {
		return RaidableSkyhooksOutput{}, fmt.Errorf("list raidable skyhooks: %w", err)
	}
	skyhooks := make([]SkyhookSummary, len(raw))
	systemIDs := make([]int64, len(raw))
	planetIDs := make([]int64, len(raw))
	for i, h := range raw {
		skyhooks[i] = SkyhookSummary{
			PlanetID:                h.PlanetId,
			SolarSystemID:           h.SolarSystemId,
			TheftVulnerabilityStart: h.TheftVulnerability.Start,
			TheftVulnerabilityEnd:   h.TheftVulnerability.End,
		}
		systemIDs[i] = h.SolarSystemId
		planetIDs[i] = h.PlanetId
	}
	systemNames := s.places.SystemNames(ctx, systemIDs)
	planetNames := s.places.PlanetNames(ctx, planetIDs)
	for i := range skyhooks {
		skyhooks[i].SolarSystemName = systemNames[skyhooks[i].SolarSystemID]
		skyhooks[i].PlanetName = planetNames[skyhooks[i].PlanetID]
	}
	return RaidableSkyhooksOutput{Skyhooks: skyhooks}, nil
}

// --- list_corporation_sovereignty_hubs ---

// StructureSovereigntyHub is one of a corporation's sovereignty hubs.
type StructureSovereigntyHub struct {
	ID              int64  `json:"id"`
	SolarSystemID   int64  `json:"solarSystemId"`
	SolarSystemName string `json:"solarSystemName,omitempty"`
}

// SovereigntyHubsInput is list_corporation_sovereignty_hubs's tool input.
type SovereigntyHubsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

// SovereigntyHubsOutput is list_corporation_sovereignty_hubs's tool result.
type SovereigntyHubsOutput struct {
	CharacterID   int32                     `json:"characterId"`
	CorporationID int64                     `json:"corporationId"`
	Hubs          []StructureSovereigntyHub `json:"hubs"`
}

// SovereigntyHubs returns a corporation's sovereignty hubs, naming each one's
// solar system.
func (s *Service) SovereigntyHubs(ctx context.Context, in SovereigntyHubsInput) (SovereigntyHubsOutput, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "list corporation sovereignty hubs")
	if err != nil {
		return SovereigntyHubsOutput{}, err
	}
	raw, err := client.CorporationSovereigntyHubs(ctx, in.CorporationID)
	if err != nil {
		return SovereigntyHubsOutput{}, fmt.Errorf("list corporation sovereignty hubs: read sovereignty hubs of corporation %d: %w", in.CorporationID, err)
	}
	hubs := make([]StructureSovereigntyHub, len(raw))
	ids := make([]int64, len(raw))
	for i, h := range raw {
		hubs[i] = StructureSovereigntyHub{ID: h.Id, SolarSystemID: h.SolarSystemId}
		ids[i] = h.SolarSystemId
	}
	names := s.places.SystemNames(ctx, ids)
	for i := range hubs {
		hubs[i].SolarSystemName = names[hubs[i].SolarSystemID]
	}
	return SovereigntyHubsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Hubs: hubs}, nil
}

// --- get_corporation_sovereignty_hub ---

// StructureSovereigntyHubReagent is one reagent in a sovereignty hub's bay.
type StructureSovereigntyHubReagent struct {
	Amount         int64  `json:"amount"`
	BurningPerHour int64  `json:"burningPerHour"`
	TypeID         int64  `json:"typeId"`
	TypeName       string `json:"typeName,omitempty"`
}

// StructureSovereigntyHubReagentBay is a sovereignty hub's reagent bay.
type StructureSovereigntyHubReagentBay struct {
	LastUpdated time.Time                        `json:"lastUpdated"`
	Reagents    []StructureSovereigntyHubReagent `json:"reagents"`
}

// StructureSovereigntyHubResourceLevel is how much of one resource is
// allocated and available.
type StructureSovereigntyHubResourceLevel struct {
	Allocated int64 `json:"allocated"`
	Available int64 `json:"available"`
}

// StructureSovereigntyHubResources is a sovereignty hub's power and workforce.
type StructureSovereigntyHubResources struct {
	Power     StructureSovereigntyHubResourceLevel `json:"power"`
	Workforce StructureSovereigntyHubResourceLevel `json:"workforce"`
}

// StructureSovereigntyHubUpgrade is one upgrade installed in a sovereignty hub.
type StructureSovereigntyHubUpgrade struct {
	PowerState string `json:"powerState"`
	TypeID     int64  `json:"typeId"`
	TypeName   string `json:"typeName,omitempty"`
}

// StructureSovereigntyHubTransportConfig flattens ESI's 3-way oneOf (export/import/transit) for the
// requested workforce transport configuration. Kind is one of "export", "import", "transit".
type StructureSovereigntyHubTransportConfig struct {
	Kind                   string   `json:"kind"`
	ExportAmount           *int64   `json:"exportAmount,omitempty"`
	ExportSolarSystemID    *int64   `json:"exportSolarSystemId,omitempty"`
	ExportSolarSystemName  string   `json:"exportSolarSystemName,omitempty"`
	ImportSolarSystemIDs   []int64  `json:"importSolarSystemIds,omitempty"`
	ImportSolarSystemNames []string `json:"importSolarSystemNames,omitempty"`
	Transit                *bool    `json:"transit,omitempty"`
}

// StructureSovereigntyHubTransportImportSource is one system a hub imports
// workforce from, and how much.
type StructureSovereigntyHubTransportImportSource struct {
	Amount          int64  `json:"amount"`
	SolarSystemID   int64  `json:"solarSystemId"`
	SolarSystemName string `json:"solarSystemName,omitempty"`
}

// StructureSovereigntyHubTransportState flattens ESI's 3-way oneOf (export/import/transit) for the actual
// in-progress workforce transport state. Kind is one of "export", "import", "transit". Note this
// is NOT the same shape as StructureSovereigntyHubTransportConfig's import case: state's import sources
// carry an amount, configuration's do not (verified from the generated model source).
type StructureSovereigntyHubTransportState struct {
	Kind                  string                                         `json:"kind"`
	ExportAmount          *int64                                         `json:"exportAmount,omitempty"`
	ExportSolarSystemID   *int64                                         `json:"exportSolarSystemId,omitempty"`
	ExportSolarSystemName string                                         `json:"exportSolarSystemName,omitempty"`
	ImportSources         []StructureSovereigntyHubTransportImportSource `json:"importSources,omitempty"`
	Transit               *bool                                          `json:"transit,omitempty"`
}

// StructureSovereigntyHubTransport is a sovereignty hub's workforce transport,
// configured and actual.
type StructureSovereigntyHubTransport struct {
	Configuration StructureSovereigntyHubTransportConfig `json:"configuration"`
	State         StructureSovereigntyHubTransportState  `json:"state"`
}

// StructureSovereigntyHubDetail is get_corporation_sovereignty_hub's tool
// result.
type StructureSovereigntyHubDetail struct {
	FuelAccessListID         *int64                            `json:"fuelAccessListId,omitempty"`
	ID                       int64                             `json:"id"`
	SolarSystemID            int64                             `json:"solarSystemId"`
	SolarSystemName          string                            `json:"solarSystemName,omitempty"`
	ReagentBay               StructureSovereigntyHubReagentBay `json:"reagentBay"`
	Resources                StructureSovereigntyHubResources  `json:"resources"`
	Upgrades                 []StructureSovereigntyHubUpgrade  `json:"upgrades"`
	VulnerabilityWindowStart *time.Time                        `json:"vulnerabilityWindowStart,omitempty"`
	VulnerabilityWindowEnd   *time.Time                        `json:"vulnerabilityWindowEnd,omitempty"`
	WorkforceTransport       StructureSovereigntyHubTransport  `json:"workforceTransport"`
}

// SovereigntyHubInput is get_corporation_sovereignty_hub's tool input.
type SovereigntyHubInput struct {
	CharacterID      int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID    int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	SovereigntyHubID int64 `json:"sovereigntyHubId" jsonschema:"the sovereignty hub ID to look up"`
}

// SovereigntyHub returns one of a corporation's sovereignty hubs, naming its
// reagents' and upgrades' types and every system it mentions.
func (s *Service) SovereigntyHub(ctx context.Context, in SovereigntyHubInput) (StructureSovereigntyHubDetail, error) {
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, "get corporation sovereignty hub")
	if err != nil {
		return StructureSovereigntyHubDetail{}, err
	}
	d, err := client.CorporationSovereigntyHubDetail(ctx, in.CorporationID, in.SovereigntyHubID)
	if err != nil {
		return StructureSovereigntyHubDetail{}, fmt.Errorf("get corporation sovereignty hub: read sovereignty hub %d of corporation %d: %w", in.SovereigntyHubID, in.CorporationID, err)
	}
	detail := mapSovereigntyHub(d)

	ids := make([]int64, 0, len(detail.ReagentBay.Reagents)+len(detail.Upgrades))
	for _, r := range detail.ReagentBay.Reagents {
		ids = append(ids, r.TypeID)
	}
	for _, u := range detail.Upgrades {
		ids = append(ids, u.TypeID)
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range detail.ReagentBay.Reagents {
		detail.ReagentBay.Reagents[i].TypeName = names[detail.ReagentBay.Reagents[i].TypeID]
	}
	for i := range detail.Upgrades {
		detail.Upgrades[i].TypeName = names[detail.Upgrades[i].TypeID]
	}

	cfg := &detail.WorkforceTransport.Configuration
	st := &detail.WorkforceTransport.State
	systemIDs := []int64{detail.SolarSystemID}
	if cfg.ExportSolarSystemID != nil {
		systemIDs = append(systemIDs, *cfg.ExportSolarSystemID)
	}
	systemIDs = append(systemIDs, cfg.ImportSolarSystemIDs...)
	if st.ExportSolarSystemID != nil {
		systemIDs = append(systemIDs, *st.ExportSolarSystemID)
	}
	for _, src := range st.ImportSources {
		systemIDs = append(systemIDs, src.SolarSystemID)
	}
	systemNames := s.places.SystemNames(ctx, systemIDs)
	detail.SolarSystemName = systemNames[detail.SolarSystemID]
	if cfg.ExportSolarSystemID != nil {
		cfg.ExportSolarSystemName = systemNames[*cfg.ExportSolarSystemID]
	}
	if len(cfg.ImportSolarSystemIDs) > 0 {
		importNames := make([]string, len(cfg.ImportSolarSystemIDs))
		var resolved bool
		for i, id := range cfg.ImportSolarSystemIDs {
			if name, ok := systemNames[id]; ok {
				importNames[i] = name
				resolved = true
			}
		}
		if resolved {
			cfg.ImportSolarSystemNames = importNames
		}
	}
	if st.ExportSolarSystemID != nil {
		st.ExportSolarSystemName = systemNames[*st.ExportSolarSystemID]
	}
	for i := range st.ImportSources {
		st.ImportSources[i].SolarSystemName = systemNames[st.ImportSources[i].SolarSystemID]
	}
	return detail, nil
}

// mapSovereigntyHub maps ESI's detail to the tool's, before any names are
// added.
func mapSovereigntyHub(d *esiapi.CorporationsStructuresSovereigntyHubsDetail) StructureSovereigntyHubDetail {
	out := StructureSovereigntyHubDetail{
		FuelAccessListID: d.FuelAccessListId,
		ID:               d.Id,
		SolarSystemID:    d.SolarSystemId,
		ReagentBay: StructureSovereigntyHubReagentBay{
			LastUpdated: d.ReagentBay.LastUpdated,
		},
		Resources: StructureSovereigntyHubResources{
			Power:     StructureSovereigntyHubResourceLevel{Allocated: d.Resources.Power.Allocated, Available: d.Resources.Power.Available},
			Workforce: StructureSovereigntyHubResourceLevel{Allocated: d.Resources.Workforce.Allocated, Available: d.Resources.Workforce.Available},
		},
	}
	out.ReagentBay.Reagents = make([]StructureSovereigntyHubReagent, len(d.ReagentBay.Reagents))
	for i, r := range d.ReagentBay.Reagents {
		out.ReagentBay.Reagents[i] = StructureSovereigntyHubReagent{Amount: r.Amount, BurningPerHour: r.BurningPerHour, TypeID: r.TypeId}
	}
	out.Upgrades = make([]StructureSovereigntyHubUpgrade, len(d.Upgrades))
	for i, u := range d.Upgrades {
		out.Upgrades[i] = StructureSovereigntyHubUpgrade{PowerState: u.PowerState, TypeID: u.TypeId}
	}
	if d.VulnerabilityWindow != nil {
		out.VulnerabilityWindowStart = &d.VulnerabilityWindow.Start
		out.VulnerabilityWindowEnd = &d.VulnerabilityWindow.End
	}

	cfg := d.WorkforceTransport.Configuration
	switch {
	case cfg.Export != nil && cfg.Export.Export != nil:
		out.WorkforceTransport.Configuration = StructureSovereigntyHubTransportConfig{
			Kind: "export", ExportAmount: &cfg.Export.Export.Amount, ExportSolarSystemID: cfg.Export.Export.SolarSystemId,
		}
	case cfg.ModelImport != nil && cfg.ModelImport.Import != nil:
		ids := make([]int64, len(cfg.ModelImport.Import.Sources))
		for i, s := range cfg.ModelImport.Import.Sources {
			ids[i] = s.SolarSystemId
		}
		out.WorkforceTransport.Configuration = StructureSovereigntyHubTransportConfig{Kind: "import", ImportSolarSystemIDs: ids}
	case cfg.Transit != nil:
		out.WorkforceTransport.Configuration = StructureSovereigntyHubTransportConfig{Kind: "transit", Transit: cfg.Transit.Transit.Get()}
	default:
		// None of the 3 known oneOf variants matched -- an unrecognized ESI variant. Surface this
		// distinctly rather than silently leaving Kind as the zero value.
		out.WorkforceTransport.Configuration = StructureSovereigntyHubTransportConfig{Kind: "unknown"}
	}

	st := d.WorkforceTransport.State
	switch {
	case st.Export1 != nil && st.Export1.Export != nil:
		out.WorkforceTransport.State = StructureSovereigntyHubTransportState{
			Kind: "export", ExportAmount: st.Export1.Export.Amount, ExportSolarSystemID: st.Export1.Export.SolarSystemId,
		}
	case st.Import1 != nil && st.Import1.Import != nil:
		sources := make([]StructureSovereigntyHubTransportImportSource, len(st.Import1.Import.Sources))
		for i, s := range st.Import1.Import.Sources {
			sources[i] = StructureSovereigntyHubTransportImportSource{Amount: s.Amount, SolarSystemID: s.SolarSystemId}
		}
		out.WorkforceTransport.State = StructureSovereigntyHubTransportState{Kind: "import", ImportSources: sources}
	case st.Transit1 != nil:
		out.WorkforceTransport.State = StructureSovereigntyHubTransportState{Kind: "transit", Transit: st.Transit1.Transit.Get()}
	default:
		// None of the 3 known oneOf variants matched -- an unrecognized ESI variant. Surface this
		// distinctly rather than silently leaving Kind as the zero value.
		out.WorkforceTransport.State = StructureSovereigntyHubTransportState{Kind: "unknown"}
	}

	return out
}

// --- list_universe_structures (public, bare structure IDs, optionally filtered by service) ---

// validPublicFilters are ESI's own accepted values for the filter param.
var validPublicFilters = map[string]bool{"": true, "market": true, "manufacturing_basic": true}

// PublicInput is list_universe_structures' input.
type PublicInput struct {
	Filter string `json:"filter,omitempty" jsonschema:"only list public structures with this service online: market or manufacturing_basic; omit for no filter"`
}

// PublicOutput is list_universe_structures' result.
type PublicOutput struct {
	IDs []int64 `json:"ids"`
}

// Public lists every publicly-listed player structure ID.
func (s *Service) Public(ctx context.Context, in PublicInput) (PublicOutput, error) {
	if !validPublicFilters[in.Filter] {
		return PublicOutput{}, operation.BadInput(fmt.Errorf("list universe structures: invalid filter %q, must be empty, market, or manufacturing_basic", in.Filter))
	}
	ids, err := s.openPublic().UniverseStructures(ctx, in.Filter)
	if err != nil {
		return PublicOutput{}, fmt.Errorf("list universe structures: %w", err)
	}
	return PublicOutput{IDs: ids}, nil
}

// --- get_universe_structure (private) ---
//
// The only private tool of the universe structure tools: ESI requires OAuth2
// scope esi-universe.read_structures.v1 for GetUniverseStructuresStructureId,
// meaning the querying character must have docking access to the structure.
// There's no separate ownerId/corporationId input -- the structure itself is
// the resource, and ESI's own 403 is the sole authorization gate.

// UniverseStructure is a player structure as ESI describes it. (Structure is
// one of a corporation's structures.)
type UniverseStructure struct {
	Name          string             `json:"name"`
	OwnerID       int64              `json:"ownerId"`
	SolarSystemID int64              `json:"solarSystemId"`
	TypeID        *int64             `json:"typeId,omitempty"`
	Position      *universe.Position `json:"position,omitempty"`
}

// Get reads a structure through a character's client. The trade hub and saved
// structure tools read structures through it too.
func Get(ctx context.Context, client structureESI, structureID int64) (UniverseStructure, error) {
	s, err := client.UniverseStructureDetail(ctx, structureID)
	if err != nil {
		return UniverseStructure{}, err
	}
	out := UniverseStructure{Name: s.Name, OwnerID: s.OwnerId, SolarSystemID: s.SolarSystemId, TypeID: s.TypeId}
	if s.Position != nil {
		out.Position = &universe.Position{X: s.Position.X, Y: s.Position.Y, Z: s.Position.Z}
	}
	return out, nil
}

// GetInput is get_universe_structure's input.
type GetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check -- must have docking access to the structure"`
	StructureID int64 `json:"structureId" jsonschema:"the structure ID to look up"`
}

// UniverseStructure reads a structure through a logged-in character.
func (s *Service) UniverseStructure(ctx context.Context, in GetInput) (UniverseStructure, error) {
	const what = "get universe structure"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return UniverseStructure{}, err
	}
	out, err := Get(ctx, client, in.StructureID)
	if err != nil {
		return UniverseStructure{}, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// --- saved structures ---

// SaveInput is save_structure's input.
type SaveInput struct {
	ID              int64    `json:"id" jsonschema:"the NPC station or Upwell structure ID"`
	CharacterID     int32    `json:"characterId,omitempty" jsonschema:"a logged-in character with docking access, to read an Upwell structure's name, type, system and owner; needed the first time an Upwell structure is saved"`
	Uses            []string `json:"uses,omitempty" jsonschema:"what the user uses it for, such as manufacturing, reprocessing, reactions, market, staging or headquarters; replaces the saved list, and omitting it keeps the list"`
	FacilityProfile *string  `json:"facilityProfile,omitempty" jsonschema:"the facility profile for industry here; an empty string clears it"`
	CloneBay        string   `json:"cloneBay,omitempty" jsonschema:"what the user found in game: yes, no or unknown. Only set this from the user's own check; neat records clone bays it can prove itself"`
	Notes           *string  `json:"notes,omitempty" jsonschema:"what the user says about this place; omit to keep the notes it has"`
}

// SaveOutput is the saved entry and every value the save changed.
type SaveOutput struct {
	Structure config.Structure `json:"structure"`
	Changes   []config.Change  `json:"changes"`
	Warnings  []string         `json:"warnings,omitempty"`
}

// facts reads what the game says about a station or structure.
func (s *Service) facts(ctx context.Context, id int64, characterID int32) (config.Structure, error) {
	if st, ok, err := s.static.Station(ctx, s.userAgent, id); err != nil {
		return config.Structure{}, fmt.Errorf("look up station %d: %w", id, err)
	} else if ok {
		out := config.Structure{ID: id, Name: st.Name, Kind: config.StructureNPCStation, System: &config.NamedID{ID: st.SystemID}, Type: &config.NamedID{ID: st.TypeID}}
		if st.Owner != nil {
			out.Owner = &config.NamedID{ID: *st.Owner}
		}
		return out, nil
	}
	if characterID == 0 {
		return config.Structure{}, operation.BadInput(operation.NewWorded(func(n operation.Names) string {
			return fmt.Sprintf("%d isn't an NPC station, so it's read as an Upwell structure, which needs %s: a logged-in character with docking access", id, n.Input("save_structure", "characterId"))
		}))
	}
	client, err := s.openCharacter(ctx, characterID)
	if err != nil {
		return config.Structure{}, fmt.Errorf("open ESI client to read structure %d through character %d: %w", id, characterID, err)
	}
	us, err := Get(ctx, client, id)
	if err != nil {
		return config.Structure{}, fmt.Errorf("read structure %d through character %d (it needs docking access and the structures scope group): %w", id, characterID, err)
	}
	out := config.Structure{ID: id, Name: us.Name, Kind: config.StructureUpwell, System: &config.NamedID{ID: us.SolarSystemID}, Owner: &config.NamedID{ID: us.OwnerID}}
	if us.TypeID != nil {
		out.Type = &config.NamedID{ID: *us.TypeID}
	}
	return out, nil
}

// name fills in type, system and owner names. Names are for reading the file,
// so a lookup that fails leaves the name out: this is the additive-enrichment
// exception to "no fallbacks", never a reason to fail a save.
func (s *Service) name(ctx context.Context, st *config.Structure) {
	if st.Type != nil {
		if b, err := s.static.TypeBasics(ctx, s.userAgent, []int64{st.Type.ID}); err == nil {
			st.Type.Name = b[st.Type.ID].Name
		}
	}
	if st.System != nil {
		if systems, err := s.static.RoutingSystems(ctx, s.userAgent); err == nil {
			for _, sys := range systems {
				if sys.ID == st.System.ID {
					st.System.Name = sys.Name
					break
				}
			}
		}
	}
	if st.Owner != nil {
		if names, err := universe.ResolveNames(ctx, s.openPublic(), []int64{st.Owner.ID}); err == nil && len(names) == 1 {
			st.Owner.Name = names[0].Name
		}
	}
}

// keepNames keeps a saved name wherever a fresh lookup of the same ID
// failed, so a transient failure doesn't blank names in the file.
func keepNames(facts *config.Structure, saved config.Structure) {
	keep := func(n, old *config.NamedID) {
		if n != nil && n.Name == "" && old != nil && old.ID == n.ID {
			n.Name = old.Name
		}
	}
	keep(facts.Type, saved.Type)
	keep(facts.System, saved.System)
	keep(facts.Owner, saved.Owner)
}

// date is the clock's UTC date, as a record's checked date is written.
func (s *Service) date() string { return s.now().UTC().Format("2006-01-02") }

// Save saves an NPC station or Upwell structure, or updates a saved one.
func (s *Service) Save(ctx context.Context, in SaveInput) (SaveOutput, error) {
	if in.ID == 0 {
		return SaveOutput{}, operation.BadInput(errors.New("save structure: id is required"))
	}
	if in.CloneBay != "" && !config.ValidCloneBayStatus(in.CloneBay) {
		return SaveOutput{}, operation.BadInput(operation.NewWorded(func(n operation.Names) string {
			return fmt.Sprintf("save structure: %s must be yes, no or unknown, not %q", n.Input("save_structure", "cloneBay"), in.CloneBay)
		}))
	}
	cfg, err := s.store.Load()
	if err != nil {
		return SaveOutput{}, err
	}
	if in.CharacterID != 0 {
		if _, ok := cfg.Character(in.CharacterID); !ok {
			return SaveOutput{}, fmt.Errorf("save structure through character %d: %w", in.CharacterID, character.ErrNotFound)
		}
	}
	if in.FacilityProfile != nil && strings.TrimSpace(*in.FacilityProfile) != "" {
		if _, ok := cfg.FacilityProfile(*in.FacilityProfile); !ok {
			return SaveOutput{}, operation.BadInput(fmt.Errorf("save structure: no facility profile named %q", *in.FacilityProfile))
		}
	}
	var warnings []string
	facts, factsErr := s.facts(ctx, in.ID, in.CharacterID)
	if factsErr == nil {
		s.name(ctx, &facts)
	}
	// A cancelled call saves nothing: its failed lookups say nothing about
	// the structure, so they are no reason to keep the saved facts.
	if err := ctx.Err(); err != nil {
		return SaveOutput{}, fmt.Errorf("save structure %d: %w", in.ID, err)
	}
	// The lookups above go over the network, so the entry is merged into
	// whatever is saved now, under Update's lock, rather than saved over
	// anything written meanwhile.
	var saved config.Structure
	changes, err := s.store.Update(func(cfg *config.Config) error {
		var found bool
		saved, found = cfg.Structure(in.ID)
		switch {
		case factsErr == nil:
			keepNames(&facts, saved)
			saved.ID, saved.Name, saved.Kind, saved.Type, saved.System, saved.Owner = facts.ID, facts.Name, facts.Kind, facts.Type, facts.System, facts.Owner
		case found:
			warnings = append(warnings, "kept the saved name, type, system and owner: "+operation.ErrorText(factsErr, operation.NamesFrom(ctx)))
		default:
			return fmt.Errorf("save structure: %w", factsErr)
		}
		if in.Uses != nil {
			saved.Uses = nil
			for _, u := range in.Uses {
				if u = strings.TrimSpace(u); u != "" {
					saved.Uses = append(saved.Uses, u)
				}
			}
		}
		if in.FacilityProfile != nil {
			saved.FacilityProfile = strings.TrimSpace(*in.FacilityProfile)
			if p, ok := cfg.FacilityProfile(saved.FacilityProfile); ok {
				saved.FacilityProfile = p.Name
			}
		}
		if in.CloneBay != "" {
			saved.CloneBay = &config.CloneBay{Status: in.CloneBay, Source: config.CloneBayFromUser, Checked: s.date()}
			if in.CloneBay == config.CloneBayUnknown {
				saved.CloneBay = nil
			}
		}
		if in.Notes != nil {
			saved.Notes = strings.TrimSpace(*in.Notes)
		}
		cfg.UpsertStructure(saved)
		return nil
	})
	if err != nil {
		return SaveOutput{}, err
	}
	if changes == nil {
		changes = []config.Change{}
	}
	return SaveOutput{Structure: saved, Changes: changes, Warnings: warnings}, nil
}

// ListSavedInput is list_structures' input.
type ListSavedInput struct {
	CharacterIDs []int32 `json:"characterIds,omitempty" jsonschema:"check, live, whether these characters can dock at each Upwell structure; omit to skip the check. Checking stops after 10 refused lookups in one call, so pass only the characters you need"`
}

// maxDockingRefusals is how many refused docking lookups one list_structures
// call makes before it stops asking ESI. list_structures' description uses
// it; its input schema and DockingCheck.Access spell out 10, so change them
// with it.
const maxDockingRefusals = 10

var listStructuresDescription = fmt.Sprintf("List the NPC stations and Upwell structures the user works from (~/.neat/structures.yaml), with what the game won't tell neat: what they use each for, whether it has a working clone bay and how that's known, their corporation offices, and their notes. Each call checks every logged-in character's jump clones and records any clone bay they prove; a clone bay neat can't prove stays unknown, and only the user can check it in game. Pass {{in list_structures.characterIds}} to check, live, which characters have docking access to each Upwell structure: one ESI lookup per Upwell structure and character, and ESI counts every refused lookup (usually no docking access) against its error limit, so after %d refusals in one call the rest are returned as access not_checked with a warning. Pass only the characters you need, and don't call again to fill in not_checked entries for characters that were already refused. Use it before planning a clone jump, a staging move or anything that needs to dock somewhere.", maxDockingRefusals)

// DockingCheck is whether one character can dock at a structure.
type DockingCheck struct {
	CharacterID   int32  `json:"characterId"`
	CharacterName string `json:"characterName"`
	Access        string `json:"access" jsonschema:"yes; unknown when ESI refused the lookup, which usually means no docking access (the detail says why); or not_checked when this call had already had 10 lookups refused and stopped asking ESI"`
	Detail        string `json:"detail,omitempty"`
}

// StructureView is a saved structure with the live checks.
type StructureView struct {
	config.Structure
	Docking []DockingCheck `json:"docking,omitempty"`
}

// ListSavedOutput is list_structures' result.
type ListSavedOutput struct {
	Structures []StructureView `json:"structures"`
	Changes    []config.Change `json:"changes,omitempty" jsonschema:"clone bays this call proved and recorded"`
	Warnings   []string        `json:"warnings,omitempty"`
}

// lookUp reads a structure through a character's client, as a docking check.
func (s *Service) lookUp(ctx context.Context, characterID int32, structureID int64) error {
	client, err := s.openCharacter(ctx, characterID)
	if err != nil {
		return fmt.Errorf("open ESI client to look up structure %d: %w", structureID, err)
	}
	_, err = Get(ctx, client, structureID)
	return err
}

// ListSaved lists the saved stations and structures, recording the clone bays
// any logged-in character's jump clones prove and checking docking access.
func (s *Service) ListSaved(ctx context.Context, in ListSavedInput) (ListSavedOutput, error) {
	names := operation.NamesFrom(ctx)
	cfg, err := s.store.Load()
	if err != nil {
		return ListSavedOutput{}, err
	}
	for _, id := range in.CharacterIDs {
		if _, ok := cfg.Character(id); !ok {
			return ListSavedOutput{}, fmt.Errorf("check docking for character %d: %w", id, character.ErrNotFound)
		}
	}
	out := ListSavedOutput{Structures: []StructureView{}}

	// A jump clone of any logged-in character proves a clone bay.
	proved := map[int64]string{}
	for _, c := range cfg.Characters {
		var clones clone.ListOutput
		client, err := s.openCharacter(ctx, c.ID)
		if err == nil {
			clones, err = clone.Read(ctx, client, c.ID)
		}
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's jump clones, so their clone bays weren't checked: %s", c.Name, operation.ErrorText(err, names)))
			continue
		}
		for _, jc := range clones.JumpClones {
			if _, ok := proved[jc.LocationID]; !ok {
				proved[jc.LocationID] = c.Name
			}
		}
	}
	// A cancelled call records nothing and isn't a result.
	if err := ctx.Err(); err != nil {
		return ListSavedOutput{}, fmt.Errorf("list structures: read jump clones: %w", err)
	}
	// record sets the proved clone bays on c and reports whether any differed.
	record := func(c *config.Config) bool {
		changed := false
		for i, st := range c.Structures {
			if _, ok := proved[st.ID]; ok {
				bay := &config.CloneBay{Status: config.CloneBayYes, Source: config.CloneBayFromJumpClone, Checked: s.date()}
				if st.CloneBay == nil || *st.CloneBay != *bay {
					c.Structures[i].CloneBay = bay
					changed = true
				}
			}
		}
		return changed
	}
	// The clone lookups above go over the network, so what is saved is read
	// again, and proved clone bays are recorded on whatever is saved now,
	// under Update's lock, rather than saved over anything written meanwhile.
	// With nothing to record, listing needs neither the lock nor a writable
	// directory.
	if cfg, err = s.store.Load(); err != nil {
		return ListSavedOutput{}, err
	}
	if record(&cfg) {
		changes, err := s.store.Update(func(c *config.Config) error {
			record(c)
			cfg = *c
			return nil
		})
		if err != nil {
			return ListSavedOutput{}, err
		}
		out.Changes = changes
	}

	// Every refused lookup counts against ESI's error limit, so stop asking
	// after a few rather than one per structure and character.
	refused := 0
	for _, st := range cfg.Structures {
		v := StructureView{Structure: st}
		if st.Kind == config.StructureUpwell {
			for _, id := range in.CharacterIDs {
				c, ok := cfg.Character(id)
				if !ok {
					continue // logged out since the check above
				}
				check := DockingCheck{CharacterID: id, CharacterName: c.Name, Access: "yes"}
				if refused >= maxDockingRefusals {
					check.Access, check.Detail = "not_checked", fmt.Sprintf("not checked: ESI had already refused %d docking lookups in this call", maxDockingRefusals)
				} else if err := s.lookUp(ctx, id, st.ID); err != nil {
					// A cancelled lookup isn't a refusal by ESI.
					if ctx.Err() != nil {
						return ListSavedOutput{}, fmt.Errorf("check docking for character %d at structure %d: %w", id, st.ID, ctx.Err())
					}
					check.Access, check.Detail = "unknown", operation.ErrorText(err, names)
					// A missing scope is the character's, not a refusal by ESI,
					// and a request that was never sent doesn't count against
					// its error limit.
					if _, ok := errors.AsType[*esi.MissingScopeError](err); !ok {
						refused++
					}
				}
				v.Docking = append(v.Docking, check)
			}
		}
		out.Structures = append(out.Structures, v)
	}
	if refused >= maxDockingRefusals {
		out.Warnings = append(out.Warnings, fmt.Sprintf("stopped checking docking after ESI refused %d lookups, since each refusal counts against ESI's error limit; the remaining checks are not_checked. Ask the user which character should have access to the structures that matter rather than checking every character again", refused))
	}
	return out, nil
}

// DeleteInput is delete_structure's input.
type DeleteInput struct {
	ID int64 `json:"id" jsonschema:"the saved station or structure's ID"`
}

// DeletedOutput is delete_structure's result.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// Delete removes a saved station or structure.
func (s *Service) Delete(_ context.Context, in DeleteInput) (DeletedOutput, error) {
	var name string
	if _, err := s.store.Update(func(cfg *config.Config) error {
		st, _ := cfg.Structure(in.ID)
		name = st.Name
		// Fails only for an ID that isn't saved.
		return operation.BadInput(cfg.DeleteStructure(in.ID))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: name}, nil
}
