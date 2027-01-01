package skinr_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/skinr"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the private calls and records what it was asked.
type fakeCharacterESI struct {
	licenses   []esiapi.CharactersCosmeticsSkinrItem
	components []esiapi.CharactersCosmeticsSkinrComponentsItem
	posted     []esiapi.CharactersParagonHubSkinrItem
	listings   []esiapi.ParagonHubSkinrInternalItem
	cursor     *esiapi.Cursor
	err        error

	gotAlliance         int64
	gotCorporation      int64
	gotAfter, gotBefore string
	gotLimit            int64
	forAllianceCalls    int
	forCorporationCalls int
	forCharacterCalls   int
}

func (f *fakeCharacterESI) CharacterSkinrLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrItem, error) {
	return f.licenses, f.err
}

func (f *fakeCharacterESI) CharacterSkinrComponentLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrComponentsItem, error) {
	return f.components, f.err
}

func (f *fakeCharacterESI) CharacterParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersParagonHubSkinrItem, *esiapi.Cursor, error) {
	f.gotAfter, f.gotBefore, f.gotLimit = after, before, limit
	return f.posted, f.cursor, f.err
}

func (f *fakeCharacterESI) ParagonHubSkinrListingsForAlliance(_ context.Context, allianceID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	f.forAllianceCalls++
	f.gotAlliance, f.gotAfter, f.gotBefore, f.gotLimit = allianceID, after, before, limit
	return f.listings, f.cursor, f.err
}

func (f *fakeCharacterESI) ParagonHubSkinrListingsForCorporation(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	f.forCorporationCalls++
	f.gotCorporation, f.gotAfter, f.gotBefore, f.gotLimit = corporationID, after, before, limit
	return f.listings, f.cursor, f.err
}

func (f *fakeCharacterESI) ParagonHubSkinrListingsForCharacter(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	f.forCharacterCalls++
	f.gotAfter, f.gotBefore, f.gotLimit = after, before, limit
	return f.listings, f.cursor, f.err
}

// fakePublicESI fakes the public calls and records what it was asked.
type fakePublicESI struct {
	detail   *esiapi.CosmeticsSkinr
	listings []esiapi.ParagonHubSkinrInternalItem
	cursor   *esiapi.Cursor
	err      error

	gotSkinrID          string
	gotAfter, gotBefore string
	gotLimit            int64
}

func (f *fakePublicESI) SkinrDetail(_ context.Context, skinrID string) (*esiapi.CosmeticsSkinr, error) {
	f.gotSkinrID = skinrID
	return f.detail, f.err
}

func (f *fakePublicESI) ParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	f.gotAfter, f.gotBefore, f.gotLimit = after, before, limit
	return f.listings, f.cursor, f.err
}

// fakeTypes names ship types from a map.
type fakeTypes map[int64]string

func (f fakeTypes) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if name, ok := f[id]; ok {
			out[id] = name
		}
	}
	return out
}

// fakeSDE is the SKINR component and slot lookups; it counts each lookup.
type fakeSDE struct {
	components map[int64]sde.SkinrComponent
	slots      map[int64]sde.SkinrSlot
	errs       map[int64]error
	calls      map[int64]int // component lookups by ID
	slotCalls  map[int64]int // slot lookups by ID
}

func (f *fakeSDE) record(id int64) error {
	if f.calls == nil {
		f.calls = map[int64]int{}
	}
	f.calls[id]++
	return f.errs[id]
}

func (f *fakeSDE) recordSlot(id int64) error {
	if f.slotCalls == nil {
		f.slotCalls = map[int64]int{}
	}
	f.slotCalls[id]++
	return f.errs[id]
}

func (f *fakeSDE) SkinrComponent(_ context.Context, _ string, id int64) (sde.SkinrComponent, bool, error) {
	if err := f.record(id); err != nil {
		return sde.SkinrComponent{}, false, err
	}
	c, ok := f.components[id]
	return c, ok, nil
}

func (f *fakeSDE) SkinrSlot(_ context.Context, _ string, id int64) (sde.SkinrSlot, bool, error) {
	if err := f.recordSlot(id); err != nil {
		return sde.SkinrSlot{}, false, err
	}
	s, ok := f.slots[id]
	return s, ok, nil
}

func storeWithPilot(t *testing.T) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func service(t *testing.T, c *fakeCharacterESI, p *fakePublicESI, names *fakeSDE) *skinr.Service {
	t.Helper()
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return c, nil }
	return skinr.New(open, func() *fakePublicESI { return p }, storeWithPilot(t), fakeTypes{78576: "Some Ship"}, names, "test-agent")
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestLicenses_MapsFields(t *testing.T) {
	c := &fakeCharacterESI{licenses: []esiapi.CharactersCosmeticsSkinrItem{{SkinrId: "abc", Activated: true, Unactivated: 2}}}

	out, err := service(t, c, &fakePublicESI{}, nil).Licenses(context.Background(), skinr.LicensesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Licenses returned error: %v", err)
	}
	want := `{"characterId":7,"licenses":[{"skinrId":"abc","activated":true,"unactivated":2}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestComponentLicenses_FlattensRunsAndEnrichesNames(t *testing.T) {
	c := &fakeCharacterESI{components: []esiapi.CharactersCosmeticsSkinrComponentsItem{
		{ComponentId: 1254, Type: "material", Runs: esiapi.CharactersCosmeticsSkinrComponentsItemRuns{Remaining: &esiapi.Remaining{Remaining: new(int64(3))}}},
		{ComponentId: 1328, Type: "pattern", Runs: esiapi.CharactersCosmeticsSkinrComponentsItemRuns{Unlimited: &esiapi.Unlimited{Unlimited: new(true)}}},
	}}
	// 1328 is deliberately unresolved: a miss drops the name, it never fails the call.
	names := &fakeSDE{components: map[int64]sde.SkinrComponent{1254: {ID: 1254, Name: "Charcoal Covenant Satin"}}}

	out, err := service(t, c, &fakePublicESI{}, names).ComponentLicenses(context.Background(), skinr.ComponentLicensesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("ComponentLicenses returned error: %v", err)
	}
	want := `{"characterId":7,"licenses":[` +
		`{"componentId":1254,"componentName":"Charcoal Covenant Satin","type":"material","unlimited":false,"runsRemaining":3},` +
		`{"componentId":1328,"type":"pattern","unlimited":true}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestComponentLicenses_NamesDeduplicateAndDropMissesAndErrors(t *testing.T) {
	c := &fakeCharacterESI{components: []esiapi.CharactersCosmeticsSkinrComponentsItem{
		{ComponentId: 1254, Type: "material"}, {ComponentId: 1254, Type: "material"},
		{ComponentId: 999, Type: "material"}, {ComponentId: 7, Type: "material"},
	}}
	names := &fakeSDE{
		components: map[int64]sde.SkinrComponent{1254: {ID: 1254, Name: "Charcoal Covenant Satin"}},
		errs:       map[int64]error{7: context.DeadlineExceeded},
	}

	out, err := service(t, c, &fakePublicESI{}, names).ComponentLicenses(context.Background(), skinr.ComponentLicensesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("ComponentLicenses returned error: %v", err)
	}
	if names.calls[1254] != 1 {
		t.Errorf("lookups of 1254 = %d, want 1 (the repeated ID is looked up once)", names.calls[1254])
	}
	want := `{"characterId":7,"licenses":[` +
		`{"componentId":1254,"componentName":"Charcoal Covenant Satin","type":"material","unlimited":false},` +
		`{"componentId":1254,"componentName":"Charcoal Covenant Satin","type":"material","unlimited":false},` +
		`{"componentId":999,"type":"material","unlimited":false},` +
		`{"componentId":7,"type":"material","unlimited":false}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestComponentLicenses_NoLicensesLooksUpNothing(t *testing.T) {
	names := &fakeSDE{}

	out, err := service(t, &fakeCharacterESI{}, &fakePublicESI{}, names).ComponentLicenses(context.Background(), skinr.ComponentLicensesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("ComponentLicenses returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"characterId":7,"licenses":[]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if len(names.calls) != 0 {
		t.Errorf("lookups = %v, want none for an empty ID list", names.calls)
	}
}

func TestComponentLicenses_NoSDENamesNothing(t *testing.T) {
	c := &fakeCharacterESI{components: []esiapi.CharactersCosmeticsSkinrComponentsItem{{ComponentId: 1254, Type: "material"}}}
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return c, nil }
	// A nil *sde.Store is what a failed SDE open leaves; its lookups all miss.
	var noStore *sde.Store
	svc := skinr.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t), fakeTypes{}, noStore, "test-agent")
	out, err := svc.ComponentLicenses(context.Background(), skinr.ComponentLicensesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("ComponentLicenses returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"characterId":7,"licenses":[{"componentId":1254,"type":"material","unlimited":false}]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func sampleSkinr() *esiapi.CosmeticsSkinr {
	return &esiapi.CosmeticsSkinr{
		Id: "381156f5", Name: "Semper Fi", Line: new("Combat"), CreatorId: 2119410889, ShipTypeId: 78576,
		Tier: esiapi.CosmeticsSkinrTier{Level: 13},
		Layout: esiapi.CosmeticsSkinrLayout{PatternBlendMode: "normal", Slots: []esiapi.CosmeticsSkinrLayoutslot{
			{Id: 1, Configuration: esiapi.CosmeticsSkinrLayoutslotConfiguration{Nanocoating: &esiapi.Nanocoating{Nanocoating: &esiapi.CosmeticsSkinrSlotnanocoating{Id: 1254}}}},
			{Id: 5, Configuration: esiapi.CosmeticsSkinrLayoutslotConfiguration{Pattern: &esiapi.Pattern{Pattern: &esiapi.CosmeticsSkinrSlotpattern{
				Id: 1328,
				Configuration: esiapi.CosmeticsSkinrPatternconfiguration{
					Mirrored:   true,
					Projection: esiapi.CosmeticsSkinrPatternprojection{Slot2: true, Slot4: true},
					Transform: esiapi.CosmeticsSkinrPatterntransform{
						Position: esiapi.CosmeticsSkinrVector3{X: 1, Y: 2, Z: 3},
						Rotation: esiapi.CosmeticsSkinrVector4{X: 0.1, Y: 0.2, Z: 0.3, W: 0.4},
						Scaling:  esiapi.CosmeticsSkinrVector3{X: 9, Y: 9, Z: 9},
					},
				},
			}}}},
			{Id: 9}, // neither variant set: no kind, no component to name
		}},
	}
}

func TestGet_FlattensSlotsAndEnriches(t *testing.T) {
	p := &fakePublicESI{detail: sampleSkinr()}
	names := &fakeSDE{
		components: map[int64]sde.SkinrComponent{1254: {ID: 1254, Name: "Charcoal Covenant Satin"}, 1328: {ID: 1328, Name: "Lines of Convergence"}},
		slots:      map[int64]sde.SkinrSlot{1: {ID: 1, Name: "Primary Slot"}, 5: {ID: 5, Name: "Primary Pattern Slot"}},
	}

	out, err := service(t, &fakeCharacterESI{}, p, names).Get(context.Background(), skinr.GetInput{SkinrID: "381156f5"})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	want := `{"skinrId":"381156f5","name":"Semper Fi","line":"Combat","creatorId":2119410889,"shipTypeId":78576,"shipTypeName":"Some Ship",` +
		`"tierLevel":13,"patternBlendMode":"normal","slots":[` +
		`{"slotId":1,"slotName":"Primary Slot","kind":"nanocoating","componentId":1254,"componentName":"Charcoal Covenant Satin"},` +
		`{"slotId":5,"slotName":"Primary Pattern Slot","kind":"pattern","componentId":1328,"componentName":"Lines of Convergence",` +
		`"pattern":{"mirrored":true,"projection":{"slot1":false,"slot2":true,"slot3":false,"slot4":true},` +
		`"position":{"x":1,"y":2,"z":3},"rotation":{"x":0.1,"y":0.2,"z":0.3,"w":0.4},"scaling":{"x":9,"y":9,"z":9}}},` +
		`{"slotId":9,"kind":"","componentId":0}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotSkinrID != "381156f5" {
		t.Errorf("asked about SKINR %q, want 381156f5", p.gotSkinrID)
	}
	if names.calls[0] != 0 {
		t.Errorf("looked up component 0 %d times, want never (a slot with no kind has no component)", names.calls[0])
	}
}

func TestGet_RepeatedSlotsAndComponentsAreLookedUpOnce(t *testing.T) {
	p := &fakePublicESI{detail: sampleSkinr()}
	// Slot 1 repeats (with the same component) and slot 5 repeats; slot 6 is
	// in no SDE table.
	p.detail.Layout.Slots = append(p.detail.Layout.Slots, sampleSkinr().Layout.Slots[0], sampleSkinr().Layout.Slots[1], esiapi.CosmeticsSkinrLayoutslot{Id: 6})
	names := &fakeSDE{
		components: map[int64]sde.SkinrComponent{1254: {ID: 1254, Name: "Charcoal Covenant Satin"}, 1328: {ID: 1328, Name: "Lines of Convergence"}},
		slots:      map[int64]sde.SkinrSlot{1: {ID: 1, Name: "Primary Slot"}, 5: {ID: 5, Name: "Primary Pattern Slot"}},
	}

	out, err := service(t, &fakeCharacterESI{}, p, names).Get(context.Background(), skinr.GetInput{SkinrID: "381156f5"})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	if len(out.Slots) != 6 || out.Slots[3].SlotName != "Primary Slot" || out.Slots[4].SlotName != "Primary Pattern Slot" || out.Slots[5].SlotName != "" {
		t.Errorf("slots = %s, want repeats named alike and slot 6 unnamed", jsonOf(t, out.Slots))
	}
	if got, want := jsonOf(t, names.slotCalls), `{"1":1,"5":1,"6":1,"9":1}`; got != want {
		t.Errorf("slot lookups = %s, want %s (each ID once, a miss included)", got, want)
	}
	if got, want := jsonOf(t, names.calls), `{"1254":1,"1328":1}`; got != want {
		t.Errorf("component lookups = %s, want %s (each ID once)", got, want)
	}
}

func TestGet_UnresolvedNamesAreDroppedNotErrors(t *testing.T) {
	p := &fakePublicESI{detail: sampleSkinr()}
	p.detail.ShipTypeId = 1 // fakeTypes has no name for it
	names := &fakeSDE{
		components: map[int64]sde.SkinrComponent{1328: {ID: 1328, Name: "Lines of Convergence"}},
		errs:       map[int64]error{1: context.DeadlineExceeded},
	}

	out, err := service(t, &fakeCharacterESI{}, p, names).Get(context.Background(), skinr.GetInput{SkinrID: "381156f5"})
	if err != nil {
		t.Fatalf("Get returned error: %v, want the unresolved names dropped", err)
	}
	if out.ShipTypeName != "" || out.Slots[0].SlotName != "" || out.Slots[0].ComponentName != "" || out.Slots[1].ComponentName != "Lines of Convergence" {
		t.Errorf("out = %+v, want only component 1328 named", out)
	}
}

func TestGet_PropagatesError(t *testing.T) {
	p := &fakePublicESI{err: errBoom}

	if _, err := service(t, &fakeCharacterESI{}, p, nil).Get(context.Background(), skinr.GetInput{SkinrID: "x"}); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want wrapping errBoom", err)
	}
}

func TestPrivateOperationsRefuseAnUnknownCharacterBeforeAnyCall(t *testing.T) {
	c := &fakeCharacterESI{}
	opened := 0
	open := func(context.Context, int32) (*fakeCharacterESI, error) { opened++; return c, nil }
	svc := skinr.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t), fakeTypes{}, &fakeSDE{}, "test-agent")
	ctx := context.Background()

	for name, call := range map[string]func() error{
		"licenses": func() error { _, err := svc.Licenses(ctx, skinr.LicensesInput{CharacterID: 999}); return err },
		"component licenses": func() error {
			_, err := svc.ComponentLicenses(ctx, skinr.ComponentLicensesInput{CharacterID: 999})
			return err
		},
		"posted listings": func() error {
			_, err := svc.PostedListings(ctx, skinr.PostedListingsInput{CharacterID: 999})
			return err
		},
		"for character": func() error {
			_, err := svc.ListingsForCharacter(ctx, skinr.ListingsForCharacterInput{CharacterID: 999})
			return err
		},
		"for corporation": func() error {
			_, err := svc.ListingsForCorporation(ctx, skinr.ListingsForCorporationInput{CharacterID: 999, CorporationID: 1})
			return err
		},
		"for alliance": func() error {
			_, err := svc.ListingsForAlliance(ctx, skinr.ListingsForAllianceInput{CharacterID: 999, AllianceID: 1})
			return err
		},
	} {
		if err := call(); !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want wrapping character.ErrNotFound", name, err)
		}
	}
	if opened != 0 {
		t.Errorf("opened %d clients for an unknown character, want none", opened)
	}
}

func TestPrivateOperationsPropagateOpenAndESIErrors(t *testing.T) {
	ctx := context.Background()
	failingOpen := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	failingESI := func(context.Context, int32) (*fakeCharacterESI, error) { return &fakeCharacterESI{err: errBoom}, nil }
	call := map[string]func(*skinr.Service) error{
		"licenses": func(s *skinr.Service) error {
			_, err := s.Licenses(ctx, skinr.LicensesInput{CharacterID: 7})
			return err
		},
		"component licenses": func(s *skinr.Service) error {
			_, err := s.ComponentLicenses(ctx, skinr.ComponentLicensesInput{CharacterID: 7})
			return err
		},
		"posted listings": func(s *skinr.Service) error {
			_, err := s.PostedListings(ctx, skinr.PostedListingsInput{CharacterID: 7})
			return err
		},
		"for character": func(s *skinr.Service) error {
			_, err := s.ListingsForCharacter(ctx, skinr.ListingsForCharacterInput{CharacterID: 7})
			return err
		},
		"for corporation": func(s *skinr.Service) error {
			_, err := s.ListingsForCorporation(ctx, skinr.ListingsForCorporationInput{CharacterID: 7, CorporationID: 1})
			return err
		},
		"for alliance": func(s *skinr.Service) error {
			_, err := s.ListingsForAlliance(ctx, skinr.ListingsForAllianceInput{CharacterID: 7, AllianceID: 1})
			return err
		},
	}
	for name, run := range call {
		for label, open := range map[string]func(context.Context, int32) (*fakeCharacterESI, error){"open fails": failingOpen, "ESI fails": failingESI} {
			svc := skinr.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t), fakeTypes{}, &fakeSDE{}, "test-agent")
			if err := run(svc); !errors.Is(err, errBoom) {
				t.Errorf("%s, %s: err = %v, want wrapping errBoom", name, label, err)
			}
		}
	}
}

// The private tools' error text is what the MCP tools always said: the
// not-found text names the character, the open and ESI failures do not.
func TestPrivateOperationsErrorTextIsExact(t *testing.T) {
	ctx := context.Background()
	failingOpen := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	failingESI := func(context.Context, int32) (*fakeCharacterESI, error) { return &fakeCharacterESI{err: errBoom}, nil }
	call := map[string]struct {
		run                         func(*skinr.Service, int32) error
		notFound, openFails, esiErr string
	}{
		"licenses": {func(s *skinr.Service, id int32) error {
			_, err := s.Licenses(ctx, skinr.LicensesInput{CharacterID: id})
			return err
		}, "list character skinr licenses for character %d: character not found", "list character skinr licenses: boom", "list character skinr licenses: boom"},
		"component licenses": {func(s *skinr.Service, id int32) error {
			_, err := s.ComponentLicenses(ctx, skinr.ComponentLicensesInput{CharacterID: id})
			return err
		}, "list character skinr component licenses for character %d: character not found", "list character skinr component licenses: boom", "list character skinr component licenses: boom"},
		"posted listings": {func(s *skinr.Service, id int32) error {
			_, err := s.PostedListings(ctx, skinr.PostedListingsInput{CharacterID: id})
			return err
		}, "list character paragon hub skinr listings for character %d: character not found", "list character paragon hub skinr listings: boom", "list character paragon hub skinr listings: boom"},
		"for character": {func(s *skinr.Service, id int32) error {
			_, err := s.ListingsForCharacter(ctx, skinr.ListingsForCharacterInput{CharacterID: id})
			return err
		}, "list paragon hub skinr listings for character %d: character not found", "list paragon hub skinr listings for character: boom", "list paragon hub skinr listings for character: boom"},
		"for corporation": {func(s *skinr.Service, id int32) error {
			_, err := s.ListingsForCorporation(ctx, skinr.ListingsForCorporationInput{CharacterID: id, CorporationID: 1})
			return err
		}, "list paragon hub skinr listings for corporation for character %d: character not found", "list paragon hub skinr listings for corporation: boom", "list paragon hub skinr listings for corporation: boom"},
		"for alliance": {func(s *skinr.Service, id int32) error {
			_, err := s.ListingsForAlliance(ctx, skinr.ListingsForAllianceInput{CharacterID: id, AllianceID: 1})
			return err
		}, "list paragon hub skinr listings for alliance for character %d: character not found", "list paragon hub skinr listings for alliance: boom", "list paragon hub skinr listings for alliance: boom"},
	}
	for name, tc := range call {
		svc := func(open func(context.Context, int32) (*fakeCharacterESI, error)) *skinr.Service {
			return skinr.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t), fakeTypes{}, &fakeSDE{}, "test-agent")
		}
		if got, want := tc.run(svc(failingESI), 1).Error(), fmt.Sprintf(tc.notFound, 1); got != want {
			t.Errorf("%s, unknown character: %q, want %q", name, got, want)
		}
		if got := tc.run(svc(failingOpen), 7).Error(); got != tc.openFails {
			t.Errorf("%s, open fails: %q, want %q", name, got, tc.openFails)
		}
		if got := tc.run(svc(failingESI), 7).Error(); got != tc.esiErr {
			t.Errorf("%s, ESI fails: %q, want %q", name, got, tc.esiErr)
		}
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	ops := service(t, &fakeCharacterESI{}, &fakePublicESI{}, nil).Operations()
	var names []string
	for _, op := range ops {
		names = append(names, op.Name)
	}
	want := []string{
		"list_character_skinr_licenses", "list_character_skinr_component_licenses", "get_skinr",
		"list_paragon_hub_skinr_listings", "list_character_paragon_hub_skinr_listings",
		"list_paragon_hub_skinr_listings_for_character", "list_paragon_hub_skinr_listings_for_corporation",
		"list_paragon_hub_skinr_listings_for_alliance",
	}
	if jsonOf(t, names) != jsonOf(t, want) {
		t.Errorf("operations = %v, want %v", names, want)
	}
}
