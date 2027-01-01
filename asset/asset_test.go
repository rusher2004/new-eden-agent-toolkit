package asset_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

var errBoom = errors.New("boom")

// registry is a character registry holding the given IDs.
type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// brokenRegistry fails to load.
type brokenRegistry struct{}

func (brokenRegistry) Load() (config.Config, error) { return config.Config{}, errBoom }

// typeNames answers from a fixed map, as the SDE-backed resolver does: a type
// it lacks is left out.
type typeNames map[int64]string

func (n typeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if name, ok := n[id]; ok {
			out[id] = name
		}
	}
	return out
}

// typeVolumes answers from a fixed map; a type it lacks is left out.
type typeVolumes map[int64]universe.TypeVolume

func (v typeVolumes) TypeVolumes(_ context.Context, ids []int64) map[int64]universe.TypeVolume {
	out := map[int64]universe.TypeVolume{}
	for _, id := range ids {
		if tv, ok := v[id]; ok {
			out[id] = tv
		}
	}
	return out
}

// fakeESI answers every asset call with fixed data and records what it was
// asked; err fails every call.
type fakeESI struct {
	err error

	// assetPages is how many pages Assets and CorporationAssets report.
	assetPages int32
	// corporationTypeID, when set, is the type CorporationAssets returns
	// instead of 587.
	corporationTypeID int64

	gotPage        int32
	gotCorporation int64
	gotItemIDs     []int64
	calls          []string
}

func (f *fakeESI) Assets(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	f.calls = append(f.calls, "Assets")
	f.gotPage = page
	if f.err != nil {
		return nil, 0, f.err
	}
	isCopy := true
	return []esiapi.CharactersCharacterIdAssetsGetInner{
		{ItemId: 1, TypeId: 587, LocationId: 60003760, LocationType: "station", LocationFlag: "Hangar", Quantity: 1, IsSingleton: true, IsBlueprintCopy: &isCopy},
		{ItemId: 2, TypeId: 34, LocationId: 60003760, LocationType: "station", LocationFlag: "Hangar", Quantity: 3},
		{ItemId: 3, TypeId: 999, LocationId: 60003760, LocationType: "station", LocationFlag: "Hangar", Quantity: 2},
	}, f.assetPages, nil
}

func (f *fakeESI) CorporationAssets(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	f.calls = append(f.calls, "CorporationAssets")
	f.gotCorporation, f.gotPage = corporationID, page
	if f.err != nil {
		return nil, 0, f.err
	}
	typeID := int64(587)
	if f.corporationTypeID != 0 {
		typeID = f.corporationTypeID
	}
	return []esiapi.CorporationsCorporationIdAssetsGetInner{
		{ItemId: 10, TypeId: typeID, LocationId: 60003760, LocationType: "station", LocationFlag: "CorpSAG1", Quantity: 1, IsSingleton: true},
	}, f.assetPages, nil
}

func (f *fakeESI) AssetLocations(_ context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	f.calls = append(f.calls, "AssetLocations")
	f.gotItemIDs = itemIDs
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CharactersCharacterIdAssetsLocationsPostInner{{ItemId: 1, Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: 1.5, Y: 2.5, Z: 3.5}}}, nil
}

func (f *fakeESI) CorporationAssetLocations(_ context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	f.calls = append(f.calls, "CorporationAssetLocations")
	f.gotCorporation, f.gotItemIDs = corporationID, itemIDs
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CharactersCharacterIdAssetsLocationsPostInner{{ItemId: 2, Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: 4, Y: 5, Z: 6}}}, nil
}

func (f *fakeESI) AssetNames(_ context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	f.calls = append(f.calls, "AssetNames")
	f.gotItemIDs = itemIDs
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CharactersCharacterIdAssetsNamesPostInner{{ItemId: 1, Name: "My Renamed Ship"}}, nil
}

func (f *fakeESI) CorporationAssetNames(_ context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	f.calls = append(f.calls, "CorporationAssetNames")
	f.gotCorporation, f.gotItemIDs = corporationID, itemIDs
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CharactersCharacterIdAssetsNamesPostInner{{ItemId: 2, Name: "Corp Hauler"}}, nil
}

func (f *fakeESI) CorporationContainerLogs(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
	f.calls = append(f.calls, "CorporationContainerLogs")
	f.gotCorporation, f.gotPage = corporationID, page
	if f.err != nil {
		return nil, 0, f.err
	}
	loggedAt := time.Unix(0, 0)
	newBitmask, oldBitmask, quantity, typeID := int64(1), int64(2), int64(5), int64(587)
	passwordType := "Config"
	return []esiapi.CorporationsCorporationIdContainersLogsGetInner{
		{
			Action: "unlock", CharacterId: 100, ContainerId: 200, ContainerTypeId: 300,
			LocationFlag: "Hangar", LocationId: 60003760, LoggedAt: loggedAt,
			NewConfigBitmask: &newBitmask, OldConfigBitmask: &oldBitmask,
			PasswordType: &passwordType, Quantity: &quantity, TypeId: &typeID,
		},
		{Action: "lock", ContainerTypeId: 300},
	}, 3, nil
}

var (
	names   = typeNames{587: "Rifter", 34: "Tritanium", 300: "Station Container"}
	volumes = typeVolumes{
		587: {PackagedVolume: 2500, AssembledVolume: 27289},
		34:  {PackagedVolume: 0.01, AssembledVolume: 0.01},
		300: {PackagedVolume: 1, AssembledVolume: 0},
	}
)

// service builds a Service over f, opening clients for the characters 7 and
// 8 (it records who was asked for) and failing with openErr when set.
func service(f *fakeESI, opened *[]int32, openErr error) *asset.Service {
	return asset.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		if openErr != nil {
			return nil, openErr
		}
		return f, nil
	}, registry{ids: []int32{7, 8}}, names, volumes)
}

func TestList_MapsFieldsNamesAndVolumes(t *testing.T) {
	f := &fakeESI{assetPages: 3}
	var opened []int32
	out, err := service(f, &opened, nil).List(context.Background(), asset.ListInput{CharacterID: 7, Page: 2})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !slices.Equal(opened, []int32{7}) || f.gotPage != 2 {
		t.Errorf("opened %v, page %d; want [7], 2", opened, f.gotPage)
	}
	if out.CharacterID != 7 || out.Page != 2 || out.TotalPages != 3 || len(out.Assets) != 3 {
		t.Fatalf("out = %+v", out)
	}
	ship, ore, unknown := out.Assets[0], out.Assets[1], out.Assets[2]
	if ship.ItemID != 1 || ship.TypeName != "Rifter" || ship.LocationType != "station" || ship.LocationFlag != "Hangar" ||
		!ship.IsSingleton || ship.IsBlueprintCopy == nil || !*ship.IsBlueprintCopy {
		t.Errorf("ship = %+v", ship)
	}
	// An assembled item takes its assembled volume; a stack, its packaged volume times the quantity.
	if ship.VolumeM3 != 27289 {
		t.Errorf("ship volume = %v, want 27289", ship.VolumeM3)
	}
	if got := ore.VolumeM3; got < 0.0299 || got > 0.0301 {
		t.Errorf("ore volume = %v, want 0.03", got)
	}
	// A type the SDE lacks is left bare, not failed.
	if unknown.TypeName != "" || unknown.VolumeM3 != 0 {
		t.Errorf("unknown = %+v, want no name or volume", unknown)
	}
}

func TestList_OmittedPageIsReportedAsPageOne(t *testing.T) {
	f := &fakeESI{assetPages: 1}
	out, err := service(f, nil, nil).List(context.Background(), asset.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Page != 1 || f.gotPage != 0 {
		t.Errorf("reported page %d, sent page %d; want 1 and 0 (omitted)", out.Page, f.gotPage)
	}
}

// A type whose assembled volume the SDE leaves at zero takes its packaged
// volume even when assembled.
func TestListCorporation_AssembledVolumeFallsBackToPackaged(t *testing.T) {
	f := &fakeESI{assetPages: 1, corporationTypeID: 300}
	out, err := service(f, nil, nil).ListCorporation(context.Background(), asset.ListCorporationInput{CharacterID: 7, CorporationID: 1})
	if err != nil || len(out.Assets) != 1 || out.Assets[0].VolumeM3 != 1 {
		t.Errorf("assets = %+v, err %v, want volume 1 (the packaged volume)", out.Assets, err)
	}
}

func TestListCorporation_ActsAsTheCharacter(t *testing.T) {
	f := &fakeESI{assetPages: 5}
	var opened []int32
	out, err := service(f, &opened, nil).ListCorporation(context.Background(), asset.ListCorporationInput{CharacterID: 8, CorporationID: 98000001, Page: 4})
	if err != nil {
		t.Fatalf("ListCorporation: %v", err)
	}
	if !slices.Equal(opened, []int32{8}) || f.gotCorporation != 98000001 || f.gotPage != 4 {
		t.Errorf("opened %v, corporation %d, page %d", opened, f.gotCorporation, f.gotPage)
	}
	if out.CharacterID != 8 || out.CorporationID != 98000001 || out.Page != 4 || out.TotalPages != 5 ||
		len(out.Assets) != 1 || out.Assets[0].TypeName != "Rifter" || out.Assets[0].VolumeM3 != 27289 {
		t.Errorf("out = %+v", out)
	}
}

func TestLocations_MapsPositions(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).Locations(context.Background(), asset.LocationsInput{CharacterID: 7, ItemIDs: []int64{1, 2}})
	if err != nil {
		t.Fatalf("Locations: %v", err)
	}
	if !slices.Equal(f.gotItemIDs, []int64{1, 2}) || len(out.Locations) != 1 || out.Locations[0].ItemID != 1 || out.Locations[0].X != 1.5 || out.Locations[0].Z != 3.5 {
		t.Errorf("out = %+v, asked for %v", out, f.gotItemIDs)
	}
}

func TestCorporationLocations_MapsPositions(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).CorporationLocations(context.Background(), asset.CorporationLocationsInput{CharacterID: 7, CorporationID: 98000001, ItemIDs: []int64{2}})
	if err != nil {
		t.Fatalf("CorporationLocations: %v", err)
	}
	if f.gotCorporation != 98000001 || out.CorporationID != 98000001 || len(out.Locations) != 1 || out.Locations[0].ItemID != 2 || out.Locations[0].Y != 5 {
		t.Errorf("out = %+v, corporation %d", out, f.gotCorporation)
	}
}

func TestNames_MapsNames(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).Names(context.Background(), asset.NamesInput{CharacterID: 7, ItemIDs: []int64{1}})
	if err != nil {
		t.Fatalf("Names: %v", err)
	}
	if len(out.Names) != 1 || out.Names[0].ItemID != 1 || out.Names[0].Name != "My Renamed Ship" {
		t.Errorf("out = %+v", out)
	}
}

func TestCorporationNames_MapsNames(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).CorporationNames(context.Background(), asset.CorporationNamesInput{CharacterID: 7, CorporationID: 98000001, ItemIDs: []int64{2}})
	if err != nil {
		t.Fatalf("CorporationNames: %v", err)
	}
	if f.gotCorporation != 98000001 || len(out.Names) != 1 || out.Names[0].Name != "Corp Hauler" {
		t.Errorf("out = %+v, corporation %d", out, f.gotCorporation)
	}
}

// The operations add no limit of their own on how many item IDs a lookup
// takes: every ID given reaches ESI, unchanged and in order, and ESI's own
// answer or refusal comes back.
func TestLookups_PassEveryItemIDThrough(t *testing.T) {
	ids := make([]int64, 2500)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	for name, run := range map[string]func(*asset.Service) error{
		"locations": func(s *asset.Service) error {
			_, err := s.Locations(context.Background(), asset.LocationsInput{CharacterID: 7, ItemIDs: ids})
			return err
		},
		"names": func(s *asset.Service) error {
			_, err := s.Names(context.Background(), asset.NamesInput{CharacterID: 7, ItemIDs: ids})
			return err
		},
		"corporation locations": func(s *asset.Service) error {
			_, err := s.CorporationLocations(context.Background(), asset.CorporationLocationsInput{CharacterID: 7, CorporationID: 1, ItemIDs: ids})
			return err
		},
		"corporation names": func(s *asset.Service) error {
			_, err := s.CorporationNames(context.Background(), asset.CorporationNamesInput{CharacterID: 7, CorporationID: 1, ItemIDs: ids})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeESI{}
			if err := run(service(f, nil, nil)); err != nil {
				t.Fatalf("err = %v, want none: the operation adds no limit", err)
			}
			if !slices.Equal(f.gotItemIDs, ids) {
				t.Errorf("ESI got %d item IDs, want all %d in order", len(f.gotItemIDs), len(ids))
			}
			refusal := errors.New("400 Bad Request: too many item ids")
			f = &fakeESI{err: refusal}
			if err := run(service(f, nil, nil)); !errors.Is(err, refusal) {
				t.Errorf("err = %v, want ESI's refusal wrapped", err)
			}
		})
	}
}

func TestContainerLogs_MapsFieldsAndNamesBothTypes(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).ContainerLogs(context.Background(), asset.ContainerLogsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("ContainerLogs: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 3 || len(out.Logs) != 2 || f.gotPage != 0 {
		t.Fatalf("out = %+v, sent page %d", out, f.gotPage)
	}
	l := out.Logs[0]
	if l.Action != "unlock" || l.CharacterID != 100 || l.ContainerID != 200 || l.ContainerTypeID != 300 || l.ContainerTypeName != "Station Container" ||
		l.LocationFlag != "Hangar" || l.LocationID != 60003760 || !l.LoggedAt.Equal(time.Unix(0, 0)) ||
		l.NewConfigBitmask == nil || *l.NewConfigBitmask != 1 || l.OldConfigBitmask == nil || *l.OldConfigBitmask != 2 ||
		l.PasswordType == nil || *l.PasswordType != "Config" || l.Quantity == nil || *l.Quantity != 5 ||
		l.TypeID == nil || *l.TypeID != 587 || l.TypeName != "Rifter" {
		t.Errorf("log = %+v", l)
	}
	if bare := out.Logs[1]; bare.TypeID != nil || bare.TypeName != "" || bare.ContainerTypeName != "Station Container" {
		t.Errorf("bare log = %+v, want only the container named", bare)
	}
}

func TestContainerLogs_PassesPage(t *testing.T) {
	f := &fakeESI{}
	out, err := service(f, nil, nil).ContainerLogs(context.Background(), asset.ContainerLogsInput{CharacterID: 7, CorporationID: 1, Page: 3})
	if err != nil || f.gotPage != 3 || out.Page != 3 {
		t.Errorf("out.Page = %d, sent %d, err %v; want 3, 3", out.Page, f.gotPage, err)
	}
}

// Every operation fails the same ways: an unknown or unloadable character
// never opens a client, an opener or ESI failure keeps its cause behind the
// operation's own prefix.
func TestOperations_Failures(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		what string
		run  func(*asset.Service, int32) error
	}{
		{"list", "list assets", func(s *asset.Service, id int32) error {
			_, err := s.List(ctx, asset.ListInput{CharacterID: id})
			return err
		}},
		{"list corporation", "list corporation assets", func(s *asset.Service, id int32) error {
			_, err := s.ListCorporation(ctx, asset.ListCorporationInput{CharacterID: id, CorporationID: 1})
			return err
		}},
		{"locations", "get asset locations", func(s *asset.Service, id int32) error {
			_, err := s.Locations(ctx, asset.LocationsInput{CharacterID: id})
			return err
		}},
		{"corporation locations", "get corporation asset locations", func(s *asset.Service, id int32) error {
			_, err := s.CorporationLocations(ctx, asset.CorporationLocationsInput{CharacterID: id, CorporationID: 1})
			return err
		}},
		{"names", "get asset names", func(s *asset.Service, id int32) error {
			_, err := s.Names(ctx, asset.NamesInput{CharacterID: id})
			return err
		}},
		{"corporation names", "get corporation asset names", func(s *asset.Service, id int32) error {
			_, err := s.CorporationNames(ctx, asset.CorporationNamesInput{CharacterID: id, CorporationID: 1})
			return err
		}},
		{"container logs", "list corporation container logs", func(s *asset.Service, id int32) error {
			_, err := s.ContainerLogs(ctx, asset.ContainerLogsInput{CharacterID: id, CorporationID: 1})
			return err
		}},
	} {
		t.Run(tc.name+"/unknown character", func(t *testing.T) {
			var opened []int32
			err := tc.run(service(&fakeESI{}, &opened, nil), 999)
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want wrapping character.ErrNotFound", err)
			}
			if want := fmt.Sprintf("%s for character 999: ", tc.what); !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
			if len(opened) != 0 {
				t.Errorf("opened clients for %v, want none", opened)
			}
		})
		t.Run(tc.name+"/opener fails", func(t *testing.T) {
			err := tc.run(service(&fakeESI{}, nil, errBoom), 7)
			if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), tc.what+": ") {
				t.Errorf("err = %v, want %q wrapping errBoom", err, tc.what+": ...")
			}
		})
		t.Run(tc.name+"/ESI fails", func(t *testing.T) {
			err := tc.run(service(&fakeESI{err: errBoom}, nil, nil), 7)
			if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), tc.what+": ") {
				t.Errorf("err = %v, want %q wrapping errBoom", err, tc.what+": ...")
			}
		})
		t.Run(tc.name+"/registry fails", func(t *testing.T) {
			svc := asset.New(func(context.Context, int32) (*fakeESI, error) {
				t.Error("opened a client")
				return nil, nil
			}, brokenRegistry{}, names, volumes)
			err := tc.run(svc, 7)
			if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "load config") {
				t.Errorf("err = %v, want load config wrapping errBoom", err)
			}
		})
	}
}

func TestOperations_AreReadsWithTheMCPNames(t *testing.T) {
	var names []string
	for _, op := range service(&fakeESI{}, nil, nil).Operations() {
		if op.Kind != operation.Read {
			t.Errorf("%s is not a read", op.Name)
		}
		names = append(names, op.Name)
	}
	want := "list_assets get_asset_locations get_asset_names list_corporation_assets get_corporation_asset_locations get_corporation_asset_names list_corporation_container_logs"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("names = %q, want %q", got, want)
	}
}

// --- the functions the planners call ---

func TestListAssets_ReadsOnePage(t *testing.T) {
	f := &fakeESI{assetPages: 4}
	items, total, err := asset.ListAssets(context.Background(), f, 2)
	if err != nil || total != 4 || len(items) != 3 || f.gotPage != 2 {
		t.Fatalf("items %d, total %d, page %d, err %v", len(items), total, f.gotPage, err)
	}
	// No SDE enrichment: that is the operation's, not the planner read's.
	if items[0].ItemID != 1 || items[0].TypeName != "" || items[0].VolumeM3 != 0 {
		t.Errorf("item = %+v, want the bare ESI fields", items[0])
	}
}

func TestListCorporationAssets_ReadsOnePage(t *testing.T) {
	f := &fakeESI{assetPages: 2}
	items, total, err := asset.ListCorporationAssets(context.Background(), f, 98000001, 1)
	if err != nil || total != 2 || len(items) != 1 || items[0].LocationFlag != "CorpSAG1" || f.gotCorporation != 98000001 {
		t.Fatalf("items %+v, total %d, err %v", items, total, err)
	}
}

func TestListAssets_ErrorIsReturnedUnwrapped(t *testing.T) {
	if _, _, err := asset.ListAssets(context.Background(), &fakeESI{err: errBoom}, 1); err != errBoom {
		t.Errorf("err = %v, want errBoom itself", err)
	}
	if _, _, err := asset.ListCorporationAssets(context.Background(), &fakeESI{err: errBoom}, 1, 1); err != errBoom {
		t.Errorf("err = %v, want errBoom itself", err)
	}
}

func TestReadNames_ReadsCustomNames(t *testing.T) {
	f := &fakeESI{}
	got, err := asset.ReadNames(context.Background(), f, []int64{1})
	if err != nil || len(got) != 1 || got[0].Name != "My Renamed Ship" {
		t.Errorf("names = %+v, err %v", got, err)
	}
	got, err = asset.ReadCorporationNames(context.Background(), f, 98000001, []int64{2})
	if err != nil || len(got) != 1 || got[0].Name != "Corp Hauler" || f.gotCorporation != 98000001 {
		t.Errorf("names = %+v, err %v", got, err)
	}
	if _, err := asset.ReadNames(context.Background(), &fakeESI{err: errBoom}, nil); err != errBoom {
		t.Errorf("err = %v, want errBoom itself", err)
	}
}

func pagesOf(total int32, calls *[]int32) func(int32) ([]asset.AssetItem, int32, error) {
	return func(page int32) ([]asset.AssetItem, int32, error) {
		*calls = append(*calls, page)
		return []asset.AssetItem{{ItemID: int64(page)}}, total, nil
	}
}

func TestAllPages_WalksEveryPage(t *testing.T) {
	var calls []int32
	all, truncated, err := asset.AllPages(pagesOf(3, &calls))
	if err != nil || truncated || len(all) != 3 || !slices.Equal(calls, []int32{1, 2, 3}) {
		t.Errorf("all %d, truncated %v, calls %v, err %v", len(all), truncated, calls, err)
	}
}

func TestAllPages_StopsAtMaxPagesAndSaysSo(t *testing.T) {
	var calls []int32
	all, truncated, err := asset.AllPages(pagesOf(asset.MaxPages+10, &calls))
	if err != nil || !truncated || len(calls) != asset.MaxPages || len(all) != asset.MaxPages {
		t.Errorf("all %d, truncated %v, calls %d, err %v; want %d pages, truncated", len(all), truncated, len(calls), err, asset.MaxPages)
	}
}

func TestAllPages_ExactlyMaxPagesIsNotTruncated(t *testing.T) {
	var calls []int32
	all, truncated, err := asset.AllPages(pagesOf(asset.MaxPages, &calls))
	if err != nil || truncated || len(all) != asset.MaxPages {
		t.Errorf("all %d, truncated %v, err %v; want %d pages, not truncated", len(all), truncated, err, asset.MaxPages)
	}
}

func TestAllPages_ErrorDropsWhatWasRead(t *testing.T) {
	all, truncated, err := asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
		if page == 2 {
			return nil, 0, errBoom
		}
		return []asset.AssetItem{{ItemID: 1}}, 5, nil
	})
	if !errors.Is(err, errBoom) || all != nil || truncated {
		t.Errorf("all %v, truncated %v, err %v; want nothing and errBoom", all, truncated, err)
	}
}

func TestAllPages_NoPagesReportedStillReadsPageOne(t *testing.T) {
	var calls []int32
	all, truncated, err := asset.AllPages(pagesOf(0, &calls))
	if err != nil || truncated || len(all) != 1 || !slices.Equal(calls, []int32{1}) {
		t.Errorf("all %d, truncated %v, calls %v, err %v", len(all), truncated, calls, err)
	}
}

// CargoItem pairs an asset with its type's group, category and volumes; an
// assembled volume of 0 falls back to the packaged one.
func TestCargoItem_PairsAnAssetWithItsTypeDetails(t *testing.T) {
	a := asset.AssetItem{ItemID: 10, TypeID: 587, TypeName: "Rifter", LocationID: 60003760, LocationFlag: "Hangar", Quantity: 3, IsSingleton: true}
	got := asset.CargoItem(a, universe.TypeVolume{PackagedVolume: 2500, AssembledVolume: 27289, GroupID: 25, CategoryID: 6}, "Hauler")
	want := cargo.Item{
		ItemID: 10, TypeID: 587, Name: "Rifter", GroupID: 25, CategoryID: 6, LocationID: 60003760, Flag: "Hangar",
		Quantity: 3, Singleton: true, Volume: 27289, PackagedVolume: 2500, Owner: "Hauler",
	}
	if got != want {
		t.Errorf("CargoItem = %+v, want %+v", got, want)
	}
	if got := asset.CargoItem(a, universe.TypeVolume{PackagedVolume: 1}, "").Volume; got != 1 {
		t.Errorf("volume with no assembled volume = %v, want the packaged 1", got)
	}
	if got := asset.CargoItem(a, universe.TypeVolume{}, "").StackVolume(); got != 0 {
		t.Errorf("stack volume of a type the SDE lacks = %v, want 0", got)
	}
}

func TestTruncatedWarning_NamesTheOwnerAndTheCap(t *testing.T) {
	got := asset.TruncatedWarning("Hauler")
	want := "Hauler has more than 50 pages of assets, so only the first 50 were read: items and totals here may be incomplete"
	if got != want || asset.MaxPages != 50 {
		t.Errorf("TruncatedWarning = %q (cap %d), want %q", got, asset.MaxPages, want)
	}
}
