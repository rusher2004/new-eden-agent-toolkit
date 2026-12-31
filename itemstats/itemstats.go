// Package itemstats answers questions about the game's dogma data: the
// attributes and effects that define what items do, and the stats of one
// mutated ("abyssal") item. All of it is public data, so no operation needs a
// logged-in character. Its operations are exposed by the MCP server and the
// CLI through operation.Operation.
package itemstats

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	DogmaAttributes(ctx context.Context) ([]int64, error)
	DogmaAttributeDetail(ctx context.Context, attributeID int64) (*esiapi.DogmaAttributesAttributeIdGet, error)
	DogmaDynamicItemDetail(ctx context.Context, typeID int64, itemID int64) (*esiapi.DogmaDynamicItemsTypeIdItemIdGet, error)
	DogmaEffects(ctx context.Context) ([]int64, error)
	DogmaEffectDetail(ctx context.Context, effectID int64) (*esiapi.DogmaEffectsEffectIdGet, error)
}

// typeNames resolves type IDs to names for the additive TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the itemstats operations.
type Service struct {
	openPublic func() publicESI
	types      typeNames
}

// New returns a Service. openPublic builds a public ESI client and types
// resolves type names. It is generic so callers outside the package can pass
// concrete values without naming the unexported interfaces.
func New[P publicESI, T typeNames](openPublic func() P, types T) *Service {
	return &Service{
		openPublic: func() publicESI { return openPublic() },
		types:      types,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_dogma_attributes",
			"List every dogma attribute ID currently defined (public data, no character required).",
			operation.Read, s.ListAttributes),
		operation.New("get_dogma_attribute",
			"Get detail for one dogma attribute (public data, no character required).",
			operation.Read, s.GetAttribute),
		operation.New("get_dogma_dynamic_item",
			"Get detail for one mutated (\"abyssal\") item, identified by its source type and item ID (public data, no character required).",
			operation.Read, s.GetDynamicItem),
		operation.New("list_dogma_effects",
			"List every dogma effect ID currently defined (public data, no character required).",
			operation.Read, s.ListEffects),
		operation.New("get_dogma_effect",
			"Get detail for one dogma effect (public data, no character required).",
			operation.Read, s.GetEffect),
	}
}

// --- list_dogma_attributes (public, no input) ---

type ListAttributesInput struct{}
type ListAttributesOutput struct {
	AttributeIDs []int64 `json:"attributeIds"`
}

// ListAttributes lists every dogma attribute ID.
func (s *Service) ListAttributes(ctx context.Context, _ ListAttributesInput) (ListAttributesOutput, error) {
	ids, err := s.openPublic().DogmaAttributes(ctx)
	if err != nil {
		return ListAttributesOutput{}, fmt.Errorf("list dogma attributes: %w", err)
	}
	return ListAttributesOutput{AttributeIDs: ids}, nil
}

// --- get_dogma_attribute (public) ---

type GetAttributeInput struct {
	AttributeID int64 `json:"attributeId" jsonschema:"the dogma attribute ID to look up"`
}
type GetAttributeOutput struct {
	AttributeID  int64    `json:"attributeId"`
	DefaultValue *float64 `json:"defaultValue,omitempty"`
	Description  *string  `json:"description,omitempty"`
	DisplayName  *string  `json:"displayName,omitempty"`
	HighIsGood   *bool    `json:"highIsGood,omitempty"`
	IconID       *int64   `json:"iconId,omitempty"`
	Name         *string  `json:"name,omitempty"`
	Published    *bool    `json:"published,omitempty"`
	Stackable    *bool    `json:"stackable,omitempty"`
	UnitID       *int64   `json:"unitId,omitempty"`
}

// GetAttribute returns one dogma attribute's detail.
func (s *Service) GetAttribute(ctx context.Context, in GetAttributeInput) (GetAttributeOutput, error) {
	attr, err := s.openPublic().DogmaAttributeDetail(ctx, in.AttributeID)
	if err != nil {
		return GetAttributeOutput{}, fmt.Errorf("get dogma attribute: %w", err)
	}
	return GetAttributeOutput{
		AttributeID: attr.AttributeId, DefaultValue: attr.DefaultValue, Description: attr.Description,
		DisplayName: attr.DisplayName, HighIsGood: attr.HighIsGood, IconID: attr.IconId,
		Name: attr.Name, Published: attr.Published, Stackable: attr.Stackable, UnitID: attr.UnitId,
	}, nil
}

// --- get_dogma_dynamic_item (public) ---

// DynamicItemAttribute and DynamicItemEffect are one dogma attribute value and
// one effect of a mutated item. universe carries its own copies for
// get_universe_type; they are plain data, written twice rather than coupling
// the two packages.
type DynamicItemAttribute struct {
	AttributeID int64   `json:"attributeId"`
	Value       float64 `json:"value"`
}
type DynamicItemEffect struct {
	EffectID  int64 `json:"effectId"`
	IsDefault bool  `json:"isDefault"`
}

type GetDynamicItemInput struct {
	TypeID int64 `json:"typeId" jsonschema:"the mutated item's type ID"`
	ItemID int64 `json:"itemId" jsonschema:"the mutated item's item ID"`
}
type GetDynamicItemOutput struct {
	TypeID          int64                  `json:"typeId"`
	TypeName        string                 `json:"typeName,omitempty"`
	ItemID          int64                  `json:"itemId"`
	CreatedBy       int64                  `json:"createdBy"`
	MutatorTypeID   int64                  `json:"mutatorTypeId"`
	MutatorTypeName string                 `json:"mutatorTypeName,omitempty"`
	SourceTypeID    int64                  `json:"sourceTypeId"`
	SourceTypeName  string                 `json:"sourceTypeName,omitempty"`
	DogmaAttributes []DynamicItemAttribute `json:"dogmaAttributes"`
	DogmaEffects    []DynamicItemEffect    `json:"dogmaEffects"`
}

// GetDynamicItem returns one mutated item's attributes and effects, naming
// its type, mutator and source. A name the SDE lacks stays empty rather than
// failing the call.
func (s *Service) GetDynamicItem(ctx context.Context, in GetDynamicItemInput) (GetDynamicItemOutput, error) {
	item, err := s.openPublic().DogmaDynamicItemDetail(ctx, in.TypeID, in.ItemID)
	if err != nil {
		return GetDynamicItemOutput{}, fmt.Errorf("get dogma dynamic item: %w", err)
	}
	attrs := make([]DynamicItemAttribute, len(item.DogmaAttributes))
	for i, a := range item.DogmaAttributes {
		attrs[i] = DynamicItemAttribute{AttributeID: a.AttributeId, Value: a.Value}
	}
	effects := make([]DynamicItemEffect, len(item.DogmaEffects))
	for i, e := range item.DogmaEffects {
		effects[i] = DynamicItemEffect{EffectID: e.EffectId, IsDefault: e.IsDefault}
	}
	out := GetDynamicItemOutput{
		TypeID: in.TypeID, ItemID: in.ItemID, CreatedBy: item.CreatedBy, MutatorTypeID: item.MutatorTypeId,
		SourceTypeID: item.SourceTypeId, DogmaAttributes: attrs, DogmaEffects: effects,
	}
	names := s.types.TypeNames(ctx, []int64{out.TypeID, out.MutatorTypeID, out.SourceTypeID})
	out.TypeName = names[out.TypeID]
	out.MutatorTypeName = names[out.MutatorTypeID]
	out.SourceTypeName = names[out.SourceTypeID]
	return out, nil
}

// --- list_dogma_effects (public, no input) ---

type ListEffectsInput struct{}
type ListEffectsOutput struct {
	EffectIDs []int64 `json:"effectIds"`
}

// ListEffects lists every dogma effect ID.
func (s *Service) ListEffects(ctx context.Context, _ ListEffectsInput) (ListEffectsOutput, error) {
	ids, err := s.openPublic().DogmaEffects(ctx)
	if err != nil {
		return ListEffectsOutput{}, fmt.Errorf("list dogma effects: %w", err)
	}
	return ListEffectsOutput{EffectIDs: ids}, nil
}

// --- get_dogma_effect (public) ---

type EffectModifier struct {
	Func                 string  `json:"func"`
	Domain               *string `json:"domain,omitempty"`
	EffectID             *int64  `json:"effectId,omitempty"`
	ModifiedAttributeID  *int64  `json:"modifiedAttributeId,omitempty"`
	ModifyingAttributeID *int64  `json:"modifyingAttributeId,omitempty"`
	Operator             *int64  `json:"operator,omitempty"`
}

type GetEffectInput struct {
	EffectID int64 `json:"effectId" jsonschema:"the dogma effect ID to look up"`
}
type GetEffectOutput struct {
	EffectID                 int64            `json:"effectId"`
	Description              *string          `json:"description,omitempty"`
	DisplayName              *string          `json:"displayName,omitempty"`
	Name                     *string          `json:"name,omitempty"`
	DisallowAutoRepeat       *bool            `json:"disallowAutoRepeat,omitempty"`
	ElectronicChance         *bool            `json:"electronicChance,omitempty"`
	IsAssistance             *bool            `json:"isAssistance,omitempty"`
	IsOffensive              *bool            `json:"isOffensive,omitempty"`
	IsWarpSafe               *bool            `json:"isWarpSafe,omitempty"`
	Published                *bool            `json:"published,omitempty"`
	RangeChance              *bool            `json:"rangeChance,omitempty"`
	DischargeAttributeID     *int64           `json:"dischargeAttributeId,omitempty"`
	DurationAttributeID      *int64           `json:"durationAttributeId,omitempty"`
	EffectCategory           *int64           `json:"effectCategory,omitempty"`
	FalloffAttributeID       *int64           `json:"falloffAttributeId,omitempty"`
	IconID                   *int64           `json:"iconId,omitempty"`
	PostExpression           *int64           `json:"postExpression,omitempty"`
	PreExpression            *int64           `json:"preExpression,omitempty"`
	RangeAttributeID         *int64           `json:"rangeAttributeId,omitempty"`
	TrackingSpeedAttributeID *int64           `json:"trackingSpeedAttributeId,omitempty"`
	Modifiers                []EffectModifier `json:"modifiers,omitempty"`
}

// GetEffect returns one dogma effect's detail.
func (s *Service) GetEffect(ctx context.Context, in GetEffectInput) (GetEffectOutput, error) {
	effect, err := s.openPublic().DogmaEffectDetail(ctx, in.EffectID)
	if err != nil {
		return GetEffectOutput{}, fmt.Errorf("get dogma effect: %w", err)
	}
	modifiers := make([]EffectModifier, len(effect.Modifiers))
	for i, m := range effect.Modifiers {
		modifiers[i] = EffectModifier{
			Func: m.Func, Domain: m.Domain, EffectID: m.EffectId,
			ModifiedAttributeID: m.ModifiedAttributeId, ModifyingAttributeID: m.ModifyingAttributeId, Operator: m.Operator,
		}
	}
	return GetEffectOutput{
		EffectID: effect.EffectId, Description: effect.Description, DisplayName: effect.DisplayName, Name: effect.Name,
		DisallowAutoRepeat: effect.DisallowAutoRepeat, ElectronicChance: effect.ElectronicChance,
		IsAssistance: effect.IsAssistance, IsOffensive: effect.IsOffensive, IsWarpSafe: effect.IsWarpSafe,
		Published: effect.Published, RangeChance: effect.RangeChance, DischargeAttributeID: effect.DischargeAttributeId,
		DurationAttributeID: effect.DurationAttributeId, EffectCategory: effect.EffectCategory,
		FalloffAttributeID: effect.FalloffAttributeId, IconID: effect.IconId, PostExpression: effect.PostExpression,
		PreExpression: effect.PreExpression, RangeAttributeID: effect.RangeAttributeId,
		TrackingSpeedAttributeID: effect.TrackingSpeedAttributeId, Modifiers: modifiers,
	}, nil
}
