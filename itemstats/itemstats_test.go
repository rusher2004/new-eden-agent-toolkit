package itemstats_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/itemstats"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

// fakeESI fakes the public dogma calls; err is returned by every call.
type fakeESI struct {
	attributeIDs []int64
	attribute    *esiapi.DogmaAttributesAttributeIdGet
	dynamicItem  *esiapi.DogmaDynamicItemsTypeIdItemIdGet
	effectIDs    []int64
	effect       *esiapi.DogmaEffectsEffectIdGet
	err          error
}

func (f fakeESI) DogmaAttributes(context.Context) ([]int64, error) { return f.attributeIDs, f.err }
func (f fakeESI) DogmaAttributeDetail(context.Context, int64) (*esiapi.DogmaAttributesAttributeIdGet, error) {
	return f.attribute, f.err
}
func (f fakeESI) DogmaDynamicItemDetail(context.Context, int64, int64) (*esiapi.DogmaDynamicItemsTypeIdItemIdGet, error) {
	return f.dynamicItem, f.err
}
func (f fakeESI) DogmaEffects(context.Context) ([]int64, error) { return f.effectIDs, f.err }
func (f fakeESI) DogmaEffectDetail(context.Context, int64) (*esiapi.DogmaEffectsEffectIdGet, error) {
	return f.effect, f.err
}

// fakeNames names types from a fixed map; a miss is dropped, as the real
// resolver does.
type fakeNames struct{ types map[int64]string }

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.types[id]; ok {
			out[id] = n
		}
	}
	return out
}

func service(c fakeESI, names fakeNames) *itemstats.Service {
	return itemstats.New(func() fakeESI { return c }, names)
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func wantWrapped(t *testing.T, err error, want string) {
	t.Helper()
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestListAttributes_MapsFields(t *testing.T) {
	out, err := service(fakeESI{attributeIDs: []int64{1, 2, 3}}, fakeNames{}).ListAttributes(context.Background(), itemstats.ListAttributesInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"attributeIds":[1,2,3]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestListAttributes_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}, fakeNames{}).ListAttributes(context.Background(), itemstats.ListAttributesInput{})
	wantWrapped(t, err, "list dogma attributes: boom")
}

func TestGetAttribute_MapsFields(t *testing.T) {
	c := fakeESI{attribute: &esiapi.DogmaAttributesAttributeIdGet{
		AttributeId:  42,
		DefaultValue: new(1.5),
		Description:  new("Test description"),
		DisplayName:  new("Test Display"),
		HighIsGood:   new(true),
		IconId:       new(int64(123)),
		Name:         new("TestAttr"),
		Published:    new(true),
		Stackable:    new(false),
		UnitId:       new(int64(456)),
	}}

	out, err := service(c, fakeNames{}).GetAttribute(context.Background(), itemstats.GetAttributeInput{AttributeID: 42})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"attributeId":42,"defaultValue":1.5,"description":"Test description","displayName":"Test Display",` +
		`"highIsGood":true,"iconId":123,"name":"TestAttr","published":true,"stackable":false,"unitId":456}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

// An attribute ESI leaves most fields off keeps them off.
func TestGetAttribute_OmitsAbsentFields(t *testing.T) {
	c := fakeESI{attribute: &esiapi.DogmaAttributesAttributeIdGet{AttributeId: 9}}
	out, err := service(c, fakeNames{}).GetAttribute(context.Background(), itemstats.GetAttributeInput{AttributeID: 9})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"attributeId":9}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestGetAttribute_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}, fakeNames{}).GetAttribute(context.Background(), itemstats.GetAttributeInput{AttributeID: 42})
	wantWrapped(t, err, "get dogma attribute: boom")
}

func dynamicItem() fakeESI {
	return fakeESI{dynamicItem: &esiapi.DogmaDynamicItemsTypeIdItemIdGet{
		CreatedBy:     100,
		MutatorTypeId: 588,
		SourceTypeId:  587,
		DogmaAttributes: []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaAttributesInner{
			{AttributeId: 1, Value: 10.5},
			{AttributeId: 2, Value: 20.3},
		},
		DogmaEffects: []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaEffectsInner{
			{EffectId: 5, IsDefault: true},
			{EffectId: 6, IsDefault: false},
		},
	}}
}

func TestGetDynamicItem_MapsFields(t *testing.T) {
	out, err := service(dynamicItem(), fakeNames{}).GetDynamicItem(context.Background(), itemstats.GetDynamicItemInput{TypeID: 1001, ItemID: 2002})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"typeId":1001,"itemId":2002,"createdBy":100,"mutatorTypeId":588,"sourceTypeId":587,` +
		`"dogmaAttributes":[{"attributeId":1,"value":10.5},{"attributeId":2,"value":20.3}],` +
		`"dogmaEffects":[{"effectId":5,"isDefault":true},{"effectId":6,"isDefault":false}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

// No attributes or effects are empty arrays, never null.
func TestGetDynamicItem_EmptyListsAreArrays(t *testing.T) {
	c := fakeESI{dynamicItem: &esiapi.DogmaDynamicItemsTypeIdItemIdGet{CreatedBy: 1, MutatorTypeId: 2, SourceTypeId: 3}}
	out, err := service(c, fakeNames{}).GetDynamicItem(context.Background(), itemstats.GetDynamicItemInput{TypeID: 4, ItemID: 5})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"typeId":4,"itemId":5,"createdBy":1,"mutatorTypeId":2,"sourceTypeId":3,"dogmaAttributes":[],"dogmaEffects":[]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

func TestGetDynamicItem_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}, fakeNames{}).GetDynamicItem(context.Background(), itemstats.GetDynamicItemInput{TypeID: 1001, ItemID: 2002})
	wantWrapped(t, err, "get dogma dynamic item: boom")
}

func TestGetDynamicItem_ResolvesTypeNames(t *testing.T) {
	names := fakeNames{types: map[int64]string{587: "Rifter", 588: "Abyssal Mutaplasmid"}}
	out, err := service(dynamicItem(), names).GetDynamicItem(context.Background(), itemstats.GetDynamicItemInput{TypeID: 587, ItemID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.TypeName != "Rifter" || out.MutatorTypeName != "Abyssal Mutaplasmid" || out.SourceTypeName != "Rifter" {
		t.Errorf("names = %q, %q, %q, want Rifter, Abyssal Mutaplasmid, Rifter", out.TypeName, out.MutatorTypeName, out.SourceTypeName)
	}
}

// A type the SDE lacks keeps its ID and loses only its name.
func TestGetDynamicItem_MissingNameStaysEmpty(t *testing.T) {
	out, err := service(dynamicItem(), fakeNames{types: map[int64]string{588: "Abyssal Mutaplasmid"}}).
		GetDynamicItem(context.Background(), itemstats.GetDynamicItemInput{TypeID: 1001, ItemID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.TypeName != "" || out.SourceTypeName != "" || out.MutatorTypeName != "Abyssal Mutaplasmid" {
		t.Errorf("names = %q, %q, %q, want only the mutator named", out.TypeName, out.MutatorTypeName, out.SourceTypeName)
	}
	if out.TypeID != 1001 || out.SourceTypeID != 587 {
		t.Errorf("IDs = %d, %d, want 1001, 587", out.TypeID, out.SourceTypeID)
	}
}

func TestListEffects_MapsFields(t *testing.T) {
	out, err := service(fakeESI{effectIDs: []int64{10, 20}}, fakeNames{}).ListEffects(context.Background(), itemstats.ListEffectsInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"effectIds":[10,20]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestListEffects_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}, fakeNames{}).ListEffects(context.Background(), itemstats.ListEffectsInput{})
	wantWrapped(t, err, "list dogma effects: boom")
}

func TestGetEffect_MapsFields(t *testing.T) {
	c := fakeESI{effect: &esiapi.DogmaEffectsEffectIdGet{
		EffectId:                 50,
		Description:              new("Effect description"),
		DisplayName:              new("Effect Display"),
		Name:                     new("TestEffect"),
		DisallowAutoRepeat:       new(true),
		ElectronicChance:         new(false),
		IsAssistance:             new(true),
		IsOffensive:              new(false),
		IsWarpSafe:               new(true),
		Published:                new(true),
		RangeChance:              new(false),
		DischargeAttributeId:     new(int64(111)),
		DurationAttributeId:      new(int64(222)),
		EffectCategory:           new(int64(333)),
		FalloffAttributeId:       new(int64(444)),
		IconId:                   new(int64(555)),
		PostExpression:           new(int64(666)),
		PreExpression:            new(int64(777)),
		RangeAttributeId:         new(int64(888)),
		TrackingSpeedAttributeId: new(int64(999)),
		Modifiers: []esiapi.DogmaEffectsEffectIdGetModifiersInner{
			{Func: "mod1"},
			{Func: "mod2", Domain: new("domain1"), EffectId: new(int64(100)), ModifiedAttributeId: new(int64(200)), ModifyingAttributeId: new(int64(300)), Operator: new(int64(1))},
		},
	}}

	out, err := service(c, fakeNames{}).GetEffect(context.Background(), itemstats.GetEffectInput{EffectID: 50})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"effectId":50,"description":"Effect description","displayName":"Effect Display","name":"TestEffect",` +
		`"disallowAutoRepeat":true,"electronicChance":false,"isAssistance":true,"isOffensive":false,"isWarpSafe":true,` +
		`"published":true,"rangeChance":false,"dischargeAttributeId":111,"durationAttributeId":222,"effectCategory":333,` +
		`"falloffAttributeId":444,"iconId":555,"postExpression":666,"preExpression":777,"rangeAttributeId":888,` +
		`"trackingSpeedAttributeId":999,"modifiers":[{"func":"mod1"},` +
		`{"func":"mod2","domain":"domain1","effectId":100,"modifiedAttributeId":200,"modifyingAttributeId":300,"operator":1}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s\nwant %s", got, want)
	}
}

// An effect without modifiers leaves the field out.
func TestGetEffect_OmitsAbsentFields(t *testing.T) {
	c := fakeESI{effect: &esiapi.DogmaEffectsEffectIdGet{EffectId: 7}}
	out, err := service(c, fakeNames{}).GetEffect(context.Background(), itemstats.GetEffectInput{EffectID: 7})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"effectId":7}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestGetEffect_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}, fakeNames{}).GetEffect(context.Background(), itemstats.GetEffectInput{EffectID: 50})
	wantWrapped(t, err, "get dogma effect: boom")
}

func TestOperations_AreReadsOnThePublicClient(t *testing.T) {
	ops := service(fakeESI{}, fakeNames{}).Operations()
	got := map[string]bool{}
	for _, op := range ops {
		got[op.Name] = true
		if op.Kind != operation.Read {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
	}
	for _, name := range []string{"list_dogma_attributes", "get_dogma_attribute", "get_dogma_dynamic_item", "list_dogma_effects", "get_dogma_effect"} {
		if !got[name] {
			t.Errorf("missing operation %s", name)
		}
	}
	if len(ops) != 5 {
		t.Errorf("%d operations, want 5", len(ops))
	}
}
