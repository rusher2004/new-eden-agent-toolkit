package logistics_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/logistics"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// registry is a character registry with fixed characters.
type registry struct {
	chars []config.Character
	err   error
}

func (r registry) Load() (config.Config, error) { return config.Config{Characters: r.chars}, r.err }

// fakeNames names the types and stations it knows and drops the rest, and
// gives the volumes it knows, as the SDE resolvers do.
type fakeNames struct {
	types    map[int64]string
	volumes  map[int64]universe.TypeVolume
	stations map[int64]string
}

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.types[id]; ok {
			out[id] = n
		}
	}
	return out
}

func (f fakeNames) TypeVolumes(_ context.Context, ids []int64) map[int64]universe.TypeVolume {
	out := map[int64]universe.TypeVolume{}
	for _, id := range ids {
		if v, ok := f.volumes[id]; ok {
			out[id] = v
		}
	}
	return out
}

func (f fakeNames) StationNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.stations[id]; ok {
			out[id] = n
		}
	}
	return out
}

// fakeESI serves asset pages: a character's from characterPages and a
// corporation's from corporationPages, and records what it was asked.
type fakeESI struct {
	*esi.Client     // nil: the inventory makes no other call
	characterID     int32
	characterPages  func(characterID, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
	corporationPage func(characterID int32, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
	calls           *[]string
}

func (f fakeESI) Assets(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	*f.calls = append(*f.calls, fmt.Sprintf("Assets character=%d page=%d", f.characterID, page))
	return f.characterPages(f.characterID, page)
}

func (f fakeESI) CorporationAssets(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	*f.calls = append(*f.calls, fmt.Sprintf("CorporationAssets character=%d corporation=%d page=%d", f.characterID, corporationID, page))
	return f.corporationPage(f.characterID, corporationID, page)
}

// noRouting is the system lookup of a Service that looks up no system.
func noRouting() *route.Routing { return nil }

// env is a Service over fakes, with the record of what it opened and called.
type env struct {
	svc    *logistics.Service
	opened *[]int32
	calls  *[]string
}

func item(id, typeID, locationID int64, flag string, quantity int64, singleton bool) esiapi.CharactersCharacterIdAssetsGetInner {
	return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: locationID, LocationFlag: flag, LocationType: "station", Quantity: quantity, IsSingleton: singleton}
}

func newEnv(chars []config.Character, names fakeNames, pages func(characterID, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)) env {
	opened, calls := new([]int32), new([]string)
	svc := logistics.New(func(_ context.Context, id int32) (fakeESI, error) {
		*opened = append(*opened, id)
		return fakeESI{characterID: id, characterPages: pages, calls: calls}, nil
	}, registry{chars: chars}, names, names, names, (*sde.Store)(nil), noRouting, "test")
	return env{svc, opened, calls}
}

// run calls list_location_assets the way an adapter does: decode the JSON
// input, run, encode the output.
func run(t *testing.T, svc *logistics.Service, input string) (string, error) {
	t.Helper()
	return runWith(t, context.Background(), svc, input)
}

func runWith(t *testing.T, ctx context.Context, svc *logistics.Service, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != "list_location_assets" {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("decoding %s: %v", input, err)
		}
		out, err := op.Run(ctx, in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("encoding output: %v", err)
		}
		return string(raw), nil
	}
	t.Fatal("service has no list_location_assets operation")
	return "", nil
}

var (
	twoChars = []config.Character{{ID: 1, Name: "Hauler"}, {ID: 2, Name: "Alt"}}
	sdeNames = fakeNames{
		types: map[int64]string{34: "Tritanium", 587: "Rifter"},
		volumes: map[int64]universe.TypeVolume{
			34:  {PackagedVolume: 0.01, AssembledVolume: 0.01},
			587: {PackagedVolume: 2500, AssembledVolume: 27289, GroupID: 25, CategoryID: 6},
		},
		stations: map[int64]string{60003760: "Jita IV - Moon 4 - Caldari Navy Assembly Plant"},
	}
)

func TestOperations_NameAndKind(t *testing.T) {
	ops := newEnv(nil, fakeNames{}, nil).svc.Operations()
	var names []string
	for _, op := range ops {
		names = append(names, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s is a %v, want a Read", op.Name, op.Kind)
		}
	}
	if want := []string{"list_location_assets", "get_logistics_overview", "list_character_capabilities"}; !slices.Equal(names, want) {
		t.Errorf("operations = %v, want %v", names, want)
	}
}

// The description names the paging tool through a placeholder, and the
// acting character's field names the corporation field through one.
func TestInputAndDescriptionUsePlaceholders(t *testing.T) {
	op := newEnv(nil, fakeNames{}, nil).svc.Operations()[0]
	if !strings.Contains(op.Description, "instead of paging {{op list_assets}}.") {
		t.Errorf("description = %q, want the {{op list_assets}} placeholder", op.Description)
	}
	p := op.InputSchema().Properties["corporationCharacterId"]
	want := "the logged-in character whose corporation roles read {{in list_location_assets.corporationId}}'s assets; required with {{in list_location_assets.corporationId}}"
	if p == nil || p.Description != want {
		t.Errorf("corporationCharacterId schema = %+v, want description %q", p, want)
	}
}

func TestInventory_CombinesCharactersPagesAndTotals(t *testing.T) {
	e := newEnv(twoChars, sdeNames, func(characterID, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		switch {
		case characterID == 1 && page == 1:
			return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 587, 60003760, "Hangar", 1, true)}, 2, nil
		case characterID == 1 && page == 2:
			return []esiapi.CharactersCharacterIdAssetsGetInner{item(11, 34, 10, "Cargo", 1000, false)}, 2, nil
		case characterID == 2:
			return []esiapi.CharactersCharacterIdAssetsGetInner{
				item(20, 34, 60003760, "Hangar", 500, false),
				item(21, 34, 60008494, "Hangar", 5, false),
			}, 1, nil
		}
		return nil, 0, errors.New("unexpected page")
	})
	got, err := run(t, e.svc, `{"locationId":60003760}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	const want = `{"items":[{"assembled":true,"assembledShip":{"assembledM3":27289,"contentsM3":10,"packagedM3":2500},"contentsM3":10,"depth":0,"flag":"Hangar","itemId":10,"owner":"Hauler","quantity":1,"typeId":587,"typeName":"Rifter","volumeM3":27289},{"assembled":false,"depth":1,"flag":"Cargo","itemId":11,"owner":"Hauler","parentItemId":10,"quantity":1000,"typeId":34,"typeName":"Tritanium","volumeM3":10},{"assembled":false,"depth":0,"flag":"Hangar","itemId":20,"owner":"Alt","quantity":500,"typeId":34,"typeName":"Tritanium","volumeM3":5}],"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","sources":[{"items":2,"owner":"Hauler","totals":{"allRepackagedM3":2510,"assembledShips":1,"itemsM3":0,"shipContentsM3":10,"shipsAssembledM3":27289,"shipsPackagedM3":2500,"shipsWithRigsLost":0}},{"items":1,"owner":"Alt","totals":{"allRepackagedM3":5,"assembledShips":0,"itemsM3":5,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}}],"totals":{"allRepackagedM3":2515,"assembledShips":1,"itemsM3":5,"shipContentsM3":10,"shipsAssembledM3":27289,"shipsPackagedM3":2500,"shipsWithRigsLost":0}}`
	if got != want {
		t.Errorf("result = %s", got)
	}
	if !slices.Equal(*e.opened, []int32{1, 2}) {
		t.Errorf("opened %v, want [1 2] (every logged-in character, in order)", *e.opened)
	}
	if want := []string{"Assets character=1 page=1", "Assets character=1 page=2", "Assets character=2 page=1"}; !slices.Equal(*e.calls, want) {
		t.Errorf("calls = %v, want %v", *e.calls, want)
	}
}

func TestInventory_OneOwnerFailingIsAWarning(t *testing.T) {
	e := newEnv(twoChars, sdeNames, func(characterID, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		if characterID == 2 {
			return nil, 0, errors.New("missing scope")
		}
		return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 34, 60003760, "Hangar", 100, false)}, 1, nil
	})
	got, err := run(t, e.svc, `{"locationId":60003760}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	const want = `{"items":[{"assembled":false,"depth":0,"flag":"Hangar","itemId":10,"owner":"Hauler","quantity":100,"typeId":34,"typeName":"Tritanium","volumeM3":1}],"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","sources":[{"items":1,"owner":"Hauler","totals":{"allRepackagedM3":1,"assembledShips":0,"itemsM3":1,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}}],"totals":{"allRepackagedM3":1,"assembledShips":0,"itemsM3":1,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0},"warnings":["couldn't read Alt's assets: missing scope"]}`
	if got != want {
		t.Errorf("result = %s", got)
	}
}

func TestInventory_WarnsWhenPagesAreCapped(t *testing.T) {
	calls := 0
	e := newEnv(twoChars[:1], sdeNames, func(_, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		calls++
		return []esiapi.CharactersCharacterIdAssetsGetInner{item(int64(page), 34, 60003760, "Hangar", 1, false)}, asset.MaxPages + 10, nil
	})
	got, err := run(t, e.svc, `{"locationId":60003760}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if calls != asset.MaxPages {
		t.Errorf("read %d pages, want the cap of %d", calls, asset.MaxPages)
	}
	const warning = `"warnings":["Hauler has more than 50 pages of assets, so only the first 50 were read: items and totals here may be incomplete"]`
	if !strings.HasSuffix(got, warning+"}") {
		t.Errorf("result = %s, want it to end with %s", got, warning)
	}
}

func TestInventory_DuplicateCharacterIsCountedOnce(t *testing.T) {
	e := newEnv(twoChars[:1], sdeNames, func(_, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 34, 60003760, "Hangar", 100, false)}, 1, nil
	})
	got, err := run(t, e.svc, `{"locationId":60003760,"characterIds":[1,1]}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	const want = `{"items":[{"assembled":false,"depth":0,"flag":"Hangar","itemId":10,"owner":"Hauler","quantity":100,"typeId":34,"typeName":"Tritanium","volumeM3":1}],"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","sources":[{"items":1,"owner":"Hauler","totals":{"allRepackagedM3":1,"assembledShips":0,"itemsM3":1,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}}],"totals":{"allRepackagedM3":1,"assembledShips":0,"itemsM3":1,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}}`
	if got != want {
		t.Errorf("result = %s", got)
	}
	if !slices.Equal(*e.opened, []int32{1}) {
		t.Errorf("opened %v, want the character once", *e.opened)
	}
}

// A type the local SDE lacks counts as 0 m³, and the warning names only the
// types at the location asked for.
func TestInventory_WarnsAboutTypesMissingFromSDE(t *testing.T) {
	e := newEnv(twoChars[:1], fakeNames{}, func(_, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		return []esiapi.CharactersCharacterIdAssetsGetInner{
			item(10, 99999, 60003760, "Hangar", 1, false),
			item(11, 88888, 60008494, "Hangar", 1, false),
		}, 1, nil
	})
	got, err := run(t, e.svc, `{"locationId":60003760}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	const want = `{"items":[{"assembled":false,"depth":0,"flag":"Hangar","itemId":10,"owner":"Hauler","quantity":1,"typeId":99999,"volumeM3":0}],"locationId":60003760,"sources":[{"items":1,"owner":"Hauler","totals":{"allRepackagedM3":0,"assembledShips":0,"itemsM3":0,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}}],"totals":{"allRepackagedM3":0,"assembledShips":0,"itemsM3":0,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0},"warnings":["type IDs [99999] aren't in the local static data, so their volumes count as 0 m³ in these totals"]}`
	if got != want {
		t.Errorf("result = %s", got)
	}
}

func TestInventory_CorporationIsReadThroughTheActingCharacter(t *testing.T) {
	opened, calls := new([]int32), new([]string)
	svc := logistics.New(func(_ context.Context, id int32) (fakeESI, error) {
		*opened = append(*opened, id)
		return fakeESI{
			characterID: id, calls: calls,
			characterPages: func(characterID, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
				return []esiapi.CharactersCharacterIdAssetsGetInner{item(10+int64(characterID), 34, 60003760, "Hangar", 10, false)}, 1, nil
			},
			corporationPage: func(_ int32, corporationID int64, _ int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
				return []esiapi.CorporationsCorporationIdAssetsGetInner{{ItemId: 99, TypeId: 587, LocationId: 60003760, LocationFlag: "CorpSAG1", LocationType: "station", Quantity: 1, IsSingleton: true}}, 1, nil
			},
		}, nil
	}, registry{chars: twoChars}, sdeNames, sdeNames, sdeNames, (*sde.Store)(nil), noRouting, "test")
	got, err := run(t, svc, `{"locationId":60003760,"characterIds":[1],"corporationId":98000001,"corporationCharacterId":2}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	const want = `{"items":[{"assembled":true,"assembledShip":{"assembledM3":27289,"contentsM3":0,"packagedM3":2500},"depth":0,"flag":"CorpSAG1","itemId":99,"owner":"corporation 98000001","quantity":1,"typeId":587,"typeName":"Rifter","volumeM3":27289},{"assembled":false,"depth":0,"flag":"Hangar","itemId":11,"owner":"Hauler","quantity":10,"typeId":34,"typeName":"Tritanium","volumeM3":0.1}],"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","sources":[{"items":1,"owner":"Hauler","totals":{"allRepackagedM3":0.1,"assembledShips":0,"itemsM3":0.1,"shipContentsM3":0,"shipsAssembledM3":0,"shipsPackagedM3":0,"shipsWithRigsLost":0}},{"items":1,"owner":"corporation 98000001","totals":{"allRepackagedM3":2500,"assembledShips":1,"itemsM3":0,"shipContentsM3":0,"shipsAssembledM3":27289,"shipsPackagedM3":2500,"shipsWithRigsLost":0}}],"totals":{"allRepackagedM3":2500.1,"assembledShips":1,"itemsM3":0.1,"shipContentsM3":0,"shipsAssembledM3":27289,"shipsPackagedM3":2500,"shipsWithRigsLost":0}}`
	if got != want {
		t.Errorf("result = %s", got)
	}
	if !slices.Equal(*opened, []int32{1, 2}) {
		t.Errorf("opened %v, want character 1 for its own assets then 2 for the corporation's", *opened)
	}
	if want := []string{"Assets character=1 page=1", "CorporationAssets character=2 corporation=98000001 page=1"}; !slices.Equal(*calls, want) {
		t.Errorf("calls = %v, want %v", *calls, want)
	}
}

func TestInventory_AnUnreadableCorporationIsAWarning(t *testing.T) {
	calls := new([]string)
	svc := logistics.New(func(_ context.Context, id int32) (fakeESI, error) {
		return fakeESI{
			characterID: id, calls: calls,
			characterPages: func(_, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
				return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 34, 60003760, "Hangar", 10, false)}, 1, nil
			},
			corporationPage: func(int32, int64, int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
				return nil, 0, errors.New("403 Forbidden")
			},
		}, nil
	}, registry{chars: twoChars[:1]}, sdeNames, sdeNames, sdeNames, (*sde.Store)(nil), noRouting, "test")
	got, err := run(t, svc, `{"locationId":60003760,"corporationId":98000001,"corporationCharacterId":1}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !strings.HasSuffix(got, `"warnings":["couldn't read corporation 98000001's assets: 403 Forbidden"]}`) {
		t.Errorf("result = %s, want the corporation's failure as the one warning", got)
	}
}

func TestInventory_NothingReadableIsAnError(t *testing.T) {
	e := newEnv(twoChars, sdeNames, func(_, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		return nil, 0, errors.New("missing scope")
	})
	_, err := run(t, e.svc, `{"locationId":60003760}`)
	want := "list location assets: no assets could be read: [couldn't read Hauler's assets: missing scope couldn't read Alt's assets: missing scope]"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// A character that hasn't granted the scope is told how to in the adapter's own
// words, both as a warning and when nothing could be read.
func TestInventory_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	missing := &esi.MissingScopeError{CharacterID: 2, Scope: "esi-assets.read_assets.v1", Group: "assets"}
	ctx := operation.WithNames(context.Background(), cliNames{})
	e := newEnv(twoChars, sdeNames, func(characterID, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		if characterID == 2 {
			return nil, 0, missing
		}
		return nil, 1, nil
	})
	got, err := runWith(t, ctx, e.svc, `{"locationId":60003760}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !strings.Contains(got, "call neat add_character") {
		t.Errorf("result = %s, want the warning to name the adapter's command", got)
	}
	_, err = runWith(t, ctx, e.svc, `{"locationId":60003760,"characterIds":[2]}`)
	if err == nil || !strings.Contains(err.Error(), "call neat add_character") {
		t.Errorf("err = %v, want it to name the adapter's command", err)
	}
	got, err = run(t, e.svc, `{"locationId":60003760}`)
	if err != nil || !strings.Contains(got, "call add_character") {
		t.Errorf("result = %s, err = %v, want the operation's own name without an adapter", got, err)
	}
}

// Interrupted after one owner was read, it fails instead of returning that
// owner's assets as if they were everything.
func TestInventory_CancelledIsAnErrorNotAPartialInventory(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := newEnv(twoChars, sdeNames, func(characterID, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
		if characterID == 2 {
			cancel()
			return nil, 0, ctx.Err()
		}
		return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 34, 60003760, "Hangar", 100, false)}, 1, nil
	})
	got, err := runWith(t, ctx, e.svc, `{"locationId":60003760}`)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
	}
}

// cancellingNames cancels the call while it looks up volumes, which drops the
// error.
type cancellingNames struct {
	fakeNames
	cancel context.CancelFunc
}

func (c cancellingNames) TypeVolumes(context.Context, []int64) map[int64]universe.TypeVolume {
	c.cancel()
	return nil
}

func TestInventory_CancelledDuringTheVolumeLookupIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []string
	svc := logistics.New(func(_ context.Context, id int32) (fakeESI, error) {
		return fakeESI{characterID: id, calls: &calls, characterPages: func(_, _ int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
			return []esiapi.CharactersCharacterIdAssetsGetInner{item(10, 34, 60003760, "Hangar", 100, false)}, 1, nil
		}}, nil
	}, registry{chars: twoChars[:1]}, sdeNames, cancellingNames{sdeNames, cancel}, sdeNames, (*sde.Store)(nil), noRouting, "test")
	got, err := runWith(t, ctx, svc, `{"locationId":60003760}`)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
	}
}

func TestInventory_UnopenableClientIsAWarningNamingTheCause(t *testing.T) {
	svc := logistics.New(func(context.Context, int32) (fakeESI, error) {
		return fakeESI{}, errors.New("no refresh token")
	}, registry{chars: twoChars[:1]}, sdeNames, sdeNames, sdeNames, (*sde.Store)(nil), noRouting, "test")
	_, err := run(t, svc, `{"locationId":60003760}`)
	if err == nil || !strings.Contains(err.Error(), "couldn't read Hauler's assets: no refresh token") {
		t.Errorf("err = %v, want the open error named", err)
	}
}

func TestInventory_ConfigLoadFailureIsWrapped(t *testing.T) {
	loadErr := errors.New("disk on fire")
	svc := logistics.New(func(context.Context, int32) (fakeESI, error) {
		t.Error("opened a client after the config failed to load")
		return fakeESI{}, nil
	}, registry{err: loadErr}, sdeNames, sdeNames, sdeNames, (*sde.Store)(nil), noRouting, "test")
	_, err := run(t, svc, `{"locationId":60003760}`)
	if !errors.Is(err, loadErr) || err.Error() != "load config: disk on fire" {
		t.Errorf("err = %v, want \"load config: disk on fire\"", err)
	}
}

// The caller's mistakes are BadInput with today's text, and nothing is opened
// for them.
func TestInventory_BadInput(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"no location", `{"locationId":0}`, "list location assets: locationId is required"},
		{"corporation without the acting character", `{"locationId":1,"corporationId":98000001}`,
			"list location assets: corporationId and corporationCharacterId go together"},
		{"acting character without the corporation", `{"locationId":1,"corporationCharacterId":1}`,
			"list location assets: corporationId and corporationCharacterId go together"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(twoChars, sdeNames, nil)
			_, err := run(t, e.svc, tc.input)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !errors.Is(err, operation.ErrInvalidInput) {
				t.Errorf("err = %v, want it marked as bad input", err)
			}
			if len(*e.opened) != 0 {
				t.Errorf("opened clients for %v, want none", *e.opened)
			}
		})
	}
}

// An unknown character, as an owner or as the acting character, is
// character.ErrNotFound before any client is opened.
func TestInventory_UnknownCharacter(t *testing.T) {
	for name, input := range map[string]string{
		"listed":           `{"locationId":1,"characterIds":[9]}`,
		"acting character": `{"locationId":1,"corporationId":98000001,"corporationCharacterId":9}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(twoChars, sdeNames, nil)
			_, err := run(t, e.svc, input)
			if !errors.Is(err, character.ErrNotFound) || err.Error() != "list location assets for character 9: character not found" {
				t.Errorf("err = %v, want character 9 not found", err)
			}
			if len(*e.opened) != 0 {
				t.Errorf("opened clients for %v, want none", *e.opened)
			}
		})
	}
}

// The corporation/acting-character pairing error is worded for the adapter:
// MCP's text is today's, the CLI's names its flags.
func TestInventory_PairingErrorIsWordedPerAdapter(t *testing.T) {
	e := newEnv(twoChars, sdeNames, nil)
	_, err := run(t, e.svc, `{"locationId":1,"corporationId":98000001}`)
	if got, want := operation.ErrorText(err, cliNames{}), "list location assets: --corporation and --character go together"; got != want {
		t.Errorf("CLI text = %q, want %q", got, want)
	}
	if got, want := operation.ErrorText(err, plainNames{}), "list location assets: corporationId and corporationCharacterId go together"; got != want {
		t.Errorf("MCP text = %q, want %q", got, want)
	}
}

// cliNames words inputs as the CLI's flags, and operations as its commands.
type cliNames struct{}

func (cliNames) Op(name string) string { return "neat " + name }
func (cliNames) Input(_, field string) string {
	return map[string]string{"corporationId": "--corporation", "corporationCharacterId": "--character"}[field]
}

// plainNames words inputs as MCP does: by their field names.
type plainNames struct{}

func (plainNames) Op(name string) string        { return name }
func (plainNames) Input(_, field string) string { return field }
