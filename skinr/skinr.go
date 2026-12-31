// Package skinr answers questions about SKINRs, ship skins: the licenses a
// character owns, one SKINR's full design, and the SKINR listings on the
// Paragon Hub. Its operations are exposed by the MCP server and the CLI
// through operation.Operation.
package skinr

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// characterESI is the ESI calls the private operations make.
type characterESI interface {
	CharacterSkinrLicenses(ctx context.Context) ([]esiapi.CharactersCosmeticsSkinrItem, error)
	CharacterSkinrComponentLicenses(ctx context.Context) ([]esiapi.CharactersCosmeticsSkinrComponentsItem, error)
	CharacterParagonHubSkinrListings(ctx context.Context, after, before string, limit int64) ([]esiapi.CharactersParagonHubSkinrItem, *esiapi.Cursor, error)
	ParagonHubSkinrListingsForAlliance(ctx context.Context, allianceID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error)
	ParagonHubSkinrListingsForCorporation(ctx context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error)
	ParagonHubSkinrListingsForCharacter(ctx context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error)
}

// publicESI is the public ESI calls the other operations make.
type publicESI interface {
	SkinrDetail(ctx context.Context, skinrID string) (*esiapi.CosmeticsSkinr, error)
	ParagonHubSkinrListings(ctx context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names. *universe.TypeNamer satisfies it.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// skinrSDE is the two SDE-only lookups behind the component and slot names:
// SKINR components and cosmetic slots exist in no ESI resource. *sde.Store
// satisfies it.
type skinrSDE interface {
	SkinrComponent(ctx context.Context, userAgent string, id int64) (sde.SkinrComponent, bool, error)
	SkinrSlot(ctx context.Context, userAgent string, id int64) (sde.SkinrSlot, bool, error)
}

// Service holds the SKINR operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
	sde           skinrSDE
	userAgent     string
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, characters is the logged-in character registry,
// types names ships and static is the SDE's SKINR component and slot
// lookups, called with userAgent. It is generic so callers outside the
// package can pass concrete values without naming the unexported interfaces.
// A nil static, or a nil *sde.Store, names nothing.
func New[C characterESI, P publicESI, L loader, T typeNames, S skinrSDE](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, characters L, types T, static S, userAgent string,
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
		characters: characters,
		types:      types,
		userAgent:  userAgent,
	}
	if any(static) != nil {
		s.sde = static
	}
	return s
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_skinr_licenses",
			"List the SKINR (ship skin) licenses a logged-in character owns, with activated/unactivated counts.",
			operation.Read, s.Licenses),
		operation.New("list_character_skinr_component_licenses",
			"List the SKINR component licenses (nanocoatings, patterns) a logged-in character owns, with names and remaining runs.",
			operation.Read, s.ComponentLicenses),
		operation.New("get_skinr",
			"Get a SKINR's full design: ship type, tier, and each cosmetic slot's nanocoating or pattern, with names (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_paragon_hub_skinr_listings",
			"Browse the SKINR listings publicly available on the Paragon Hub, with ISK or PLEX prices, cursor-paginated (public data, no character required).",
			operation.Read, s.PublicListings),
		operation.New("list_character_paragon_hub_skinr_listings",
			"List the SKINR listings a logged-in character has posted on the Paragon Hub, including who each targets, cursor-paginated.",
			operation.Read, s.PostedListings),
		operation.New("list_paragon_hub_skinr_listings_for_character",
			"Browse the Paragon Hub SKINR listings visible to a logged-in character (listings other sellers targeted at it), cursor-paginated.",
			operation.Read, s.ListingsForCharacter),
		operation.New("list_paragon_hub_skinr_listings_for_corporation",
			"Browse the Paragon Hub SKINR listings visible to a corporation, using a logged-in character to authorize, cursor-paginated.",
			operation.Read, s.ListingsForCorporation),
		operation.New("list_paragon_hub_skinr_listings_for_alliance",
			"Browse the Paragon Hub SKINR listings visible to an alliance, using a logged-in character to authorize, cursor-paginated.",
			operation.Read, s.ListingsForAlliance),
	}
}

// componentNames looks up SKINR component (nanocoating/pattern) names for a
// set of IDs.
//
// Best-effort exception (CLAUDE.md, additive enrichment): a miss or a lookup
// error is dropped, never returned, because enrichment is additive. Unlike the
// other resolvers there is no ESI resource to fall back to even in principle:
// SKINR components exist only in the SDE. It returns nil for no IDs or no SDE.
func (s *Service) componentNames(ctx context.Context, ids []int64) map[int64]string {
	if s.sde == nil {
		return nil
	}
	return universe.NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.SkinrComponent, bool, error) {
		return s.sde.SkinrComponent(ctx, s.userAgent, id)
	}, func(v sde.SkinrComponent) string { return v.Name })
}

// slotNames looks up SKINR cosmetic slot names for a set of slot IDs, under
// componentNames's additive-enrichment exception.
func (s *Service) slotNames(ctx context.Context, ids []int64) map[int64]string {
	if s.sde == nil {
		return nil
	}
	return universe.NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.SkinrSlot, bool, error) {
		return s.sde.SkinrSlot(ctx, s.userAgent, id)
	}, func(v sde.SkinrSlot) string { return v.Name })
}

// --- list_character_skinr_licenses (private) ---

type SkinrLicense struct {
	SkinrID     string `json:"skinrId"`
	Activated   bool   `json:"activated"`
	Unactivated int64  `json:"unactivated"`
}

type LicensesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type LicensesOutput struct {
	CharacterID int32          `json:"characterId"`
	Licenses    []SkinrLicense `json:"licenses"`
}

// Licenses lists the SKINR licenses a logged-in character owns. An unknown
// character fails with character.ErrNotFound before any ESI client is opened.
func (s *Service) Licenses(ctx context.Context, in LicensesInput) (LicensesOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character skinr licenses")
	if err != nil {
		return LicensesOutput{}, err
	}
	licenses, err := client.CharacterSkinrLicenses(ctx)
	if err != nil {
		return LicensesOutput{}, fmt.Errorf("list character skinr licenses: %w", err)
	}
	out := make([]SkinrLicense, len(licenses))
	for i, l := range licenses {
		out[i] = SkinrLicense{SkinrID: l.SkinrId, Activated: l.Activated, Unactivated: l.Unactivated}
	}
	return LicensesOutput{CharacterID: in.CharacterID, Licenses: out}, nil
}

// --- list_character_skinr_component_licenses (private, SDE-enriched) ---

// SkinrComponentLicense flattens CharactersCosmeticsSkinrComponentsItem. Its Runs field is a
// 2-variant oneOf in ESI ({"remaining": n} or {"unlimited": true}); Unlimited and RunsRemaining
// carry whichever variant ESI returned.
type SkinrComponentLicense struct {
	ComponentID   int64  `json:"componentId"`
	ComponentName string `json:"componentName,omitempty"`
	Type          string `json:"type"`
	Unlimited     bool   `json:"unlimited"`
	RunsRemaining *int64 `json:"runsRemaining,omitempty"`
}

type ComponentLicensesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type ComponentLicensesOutput struct {
	CharacterID int32                   `json:"characterId"`
	Licenses    []SkinrComponentLicense `json:"licenses"`
}

// ComponentLicenses lists the SKINR component licenses a logged-in character
// owns, naming each component. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) ComponentLicenses(ctx context.Context, in ComponentLicensesInput) (ComponentLicensesOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character skinr component licenses")
	if err != nil {
		return ComponentLicensesOutput{}, err
	}
	licenses, err := client.CharacterSkinrComponentLicenses(ctx)
	if err != nil {
		return ComponentLicensesOutput{}, fmt.Errorf("list character skinr component licenses: %w", err)
	}
	ids := make([]int64, len(licenses))
	for i, l := range licenses {
		ids[i] = l.ComponentId
	}
	names := s.componentNames(ctx, ids)
	out := make([]SkinrComponentLicense, len(licenses))
	for i, l := range licenses {
		out[i] = SkinrComponentLicense{ComponentID: l.ComponentId, ComponentName: names[l.ComponentId], Type: l.Type}
		if l.Runs.Unlimited != nil && l.Runs.Unlimited.Unlimited != nil {
			out[i].Unlimited = *l.Runs.Unlimited.Unlimited
		}
		if l.Runs.Remaining != nil {
			out[i].RunsRemaining = l.Runs.Remaining.Remaining
		}
	}
	return ComponentLicensesOutput{CharacterID: in.CharacterID, Licenses: out}, nil
}

// --- get_skinr (public, SDE-enriched) ---

type Vector3 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type Vector4 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
	W float64 `json:"w"`
}

type SkinrPatternProjection struct {
	Slot1 bool `json:"slot1"`
	Slot2 bool `json:"slot2"`
	Slot3 bool `json:"slot3"`
	Slot4 bool `json:"slot4"`
}

type SkinrPatternConfiguration struct {
	Mirrored   bool                   `json:"mirrored"`
	Projection SkinrPatternProjection `json:"projection"`
	Position   Vector3                `json:"position"`
	Rotation   Vector4                `json:"rotation"`
	Scaling    Vector3                `json:"scaling"`
}

// SkinrLayoutSlot flattens CosmeticsSkinrLayoutslot, whose Configuration is a 2-variant oneOf
// (nanocoating or pattern). Kind names the active variant; ComponentID is that variant's
// component either way, and Pattern is populated only for Kind "pattern".
type SkinrLayoutSlot struct {
	SlotID        int64                      `json:"slotId"`
	SlotName      string                     `json:"slotName,omitempty"`
	Kind          string                     `json:"kind"`
	ComponentID   int64                      `json:"componentId"`
	ComponentName string                     `json:"componentName,omitempty"`
	Pattern       *SkinrPatternConfiguration `json:"pattern,omitempty"`
}

func toSkinrLayoutSlot(s esiapi.CosmeticsSkinrLayoutslot) SkinrLayoutSlot {
	out := SkinrLayoutSlot{SlotID: s.Id}
	switch cfg := s.Configuration; {
	case cfg.Nanocoating != nil && cfg.Nanocoating.Nanocoating != nil:
		out.Kind, out.ComponentID = "nanocoating", cfg.Nanocoating.Nanocoating.Id
	case cfg.Pattern != nil && cfg.Pattern.Pattern != nil:
		p := cfg.Pattern.Pattern
		c := p.Configuration
		out.Kind, out.ComponentID = "pattern", p.Id
		out.Pattern = &SkinrPatternConfiguration{
			Mirrored:   c.Mirrored,
			Projection: SkinrPatternProjection{Slot1: c.Projection.Slot1, Slot2: c.Projection.Slot2, Slot3: c.Projection.Slot3, Slot4: c.Projection.Slot4},
			Position:   Vector3{X: c.Transform.Position.X, Y: c.Transform.Position.Y, Z: c.Transform.Position.Z},
			Rotation:   Vector4{X: c.Transform.Rotation.X, Y: c.Transform.Rotation.Y, Z: c.Transform.Rotation.Z, W: c.Transform.Rotation.W},
			Scaling:    Vector3{X: c.Transform.Scaling.X, Y: c.Transform.Scaling.Y, Z: c.Transform.Scaling.Z},
		}
	}
	return out
}

type GetInput struct {
	SkinrID string `json:"skinrId" jsonschema:"the SKINR ID (a hex string, from {{op list_character_skinr_licenses}} or a Paragon Hub listing)"`
}
type GetOutput struct {
	SkinrID          string            `json:"skinrId"`
	Name             string            `json:"name"`
	Line             *string           `json:"line,omitempty"`
	CreatorID        int64             `json:"creatorId"`
	ShipTypeID       int64             `json:"shipTypeId"`
	ShipTypeName     string            `json:"shipTypeName,omitempty"`
	TierLevel        int64             `json:"tierLevel"`
	PatternBlendMode string            `json:"patternBlendMode"`
	Slots            []SkinrLayoutSlot `json:"slots"`
}

// Get returns one SKINR's full design, naming the ship, each slot and each
// component. A name ESI or the SDE can't resolve is left out, not an error.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	skinr, err := s.openPublic().SkinrDetail(ctx, in.SkinrID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get skinr: %w", err)
	}
	slots := make([]SkinrLayoutSlot, len(skinr.Layout.Slots))
	slotIDs := make([]int64, len(slots))
	componentIDs := make([]int64, 0, len(slots))
	for i, raw := range skinr.Layout.Slots {
		slots[i] = toSkinrLayoutSlot(raw)
		slotIDs[i] = slots[i].SlotID
		if slots[i].Kind != "" {
			componentIDs = append(componentIDs, slots[i].ComponentID)
		}
	}
	slotNames := s.slotNames(ctx, slotIDs)
	componentNames := s.componentNames(ctx, componentIDs)
	for i := range slots {
		slots[i].SlotName = slotNames[slots[i].SlotID]
		if slots[i].Kind != "" {
			slots[i].ComponentName = componentNames[slots[i].ComponentID]
		}
	}
	typeNames := s.types.TypeNames(ctx, []int64{skinr.ShipTypeId})
	return GetOutput{
		SkinrID: skinr.Id, Name: skinr.Name, Line: skinr.Line, CreatorID: skinr.CreatorId,
		ShipTypeID: skinr.ShipTypeId, ShipTypeName: typeNames[skinr.ShipTypeId], TierLevel: skinr.Tier.Level,
		PatternBlendMode: skinr.Layout.PatternBlendMode, Slots: slots,
	}, nil
}
