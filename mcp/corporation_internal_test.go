package mcp

import (
	"context"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

//go:fix inline
func ptrInt64(v int64) *int64 { return new(v) }

// fakeCorporationESI fakes every corporation ESI interface in corporation.go
// except the blueprints one; a nil func field fails as an unfaked call.
type fakeCorporationESI struct {
	corporationContainerLogs  func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error)
	corporationStarbases      func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error)
	corporationStarbaseDetail func(ctx context.Context, corporationID, starbaseID, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error)
	corporationStructures     func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error)
}

func (f fakeCorporationESI) CorporationContainerLogs(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
	if f.corporationContainerLogs == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationContainerLogs(ctx, corporationID, page)
}

func (f fakeCorporationESI) CorporationStarbases(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
	if f.corporationStarbases == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationStarbases(ctx, corporationID, page)
}

func (f fakeCorporationESI) CorporationStarbaseDetail(ctx context.Context, corporationID int64, starbaseID int64, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
	if f.corporationStarbaseDetail == nil {
		return nil, errNotFaked
	}
	return f.corporationStarbaseDetail(ctx, corporationID, starbaseID, systemID)
}

func (f fakeCorporationESI) CorporationStructures(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
	if f.corporationStructures == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationStructures(ctx, corporationID, page)
}

// corpPilotStore is a config with the one character (7) these tests act as.
func corpPilotStore(t *testing.T) *config.Store {
	t.Helper()
	return characterStore(t, config.Character{ID: 7, Name: "Test Pilot"})
}

// --- list_corporation_blueprints ---

func TestListCorporationBlueprintsHandler_MapsFields(t *testing.T) {
	store := corpPilotStore(t)

	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdBlueprintsGetInner{{
			ItemId: 1001, LocationFlag: "Hangar", LocationId: 60003760,
			MaterialEfficiency: 10, Quantity: -1, Runs: -1, TimeEfficiency: 20, TypeId: 950,
		}}, 2, nil
	}}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 2 || len(out.Blueprints) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=2 with one blueprint", out)
	}
	bp := out.Blueprints[0]
	if bp.ItemID != 1001 || bp.LocationFlag != "Hangar" || bp.LocationID != 60003760 || bp.MaterialEfficiency != 10 ||
		bp.Quantity != -1 || bp.Runs != -1 || bp.TimeEfficiency != 20 || bp.TypeID != 950 {
		t.Errorf("blueprint = %+v, want ItemID=1001 LocationFlag=Hangar LocationID=60003760 MaterialEfficiency=10 Quantity=-1 Runs=-1 TimeEfficiency=20 TypeID=950", bp)
	}
}

func TestListCorporationBlueprintsHandler_ResolvesTypeName(t *testing.T) {
	store := corpPilotStore(t)

	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdBlueprintsGetInner{{ItemId: 1, TypeId: 587}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter"}
	}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), store, nil)
	_, out, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Blueprints) != 1 || out.Blueprints[0].TypeName != "Rifter" {
		t.Errorf("Blueprints[0].TypeName = %q, want %q", out.Blueprints[0].TypeName, "Rifter")
	}
}

func TestListCorporationBlueprintsHandler_UnknownCharacter(t *testing.T) {
	handler := listCorporationBlueprintsHandler("v1", noNarrow[corporationBlueprintsESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCorporationBlueprintsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationBlueprintsESI{corporationBlueprints: func(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCorporationBlueprintsHandler("v1", openNarrow[corporationBlueprintsESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- list_corporation_container_logs ---

func TestListCorporationContainerLogsHandler_MapsFields(t *testing.T) {
	loggedAt := time.Unix(0, 0)
	newBitmask := int64(1)
	oldBitmask := int64(2)
	passwordType := "Config"
	quantity := int64(5)
	typeID := int64(17366)
	fake := fakeCorporationESI{corporationContainerLogs: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdContainersLogsGetInner{{
			Action: "unlock", CharacterId: 100, ContainerId: 200, ContainerTypeId: 300,
			LocationFlag: "Hangar", LocationId: 60003760, LoggedAt: loggedAt,
			NewConfigBitmask: &newBitmask, OldConfigBitmask: &oldBitmask,
			PasswordType: &passwordType, Quantity: &quantity, TypeId: &typeID,
		}}, 3, nil
	}}

	handler := listCorporationContainerLogsHandler("v1", openNarrow[corporationContainerLogsESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationContainerLogsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 3 || len(out.Logs) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=3 with one log", out)
	}
	l := out.Logs[0]
	if l.Action != "unlock" || l.CharacterID != 100 || l.ContainerID != 200 || l.ContainerTypeID != 300 ||
		l.LocationFlag != "Hangar" || l.LocationID != 60003760 || !l.LoggedAt.Equal(loggedAt) ||
		l.NewConfigBitmask == nil || *l.NewConfigBitmask != newBitmask ||
		l.OldConfigBitmask == nil || *l.OldConfigBitmask != oldBitmask ||
		l.PasswordType == nil || *l.PasswordType != passwordType ||
		l.Quantity == nil || *l.Quantity != quantity ||
		l.TypeID == nil || *l.TypeID != typeID {
		t.Errorf("log = %+v, want Action=unlock CharacterID=100 ContainerID=200 ContainerTypeID=300 LocationFlag=Hangar LocationID=60003760 LoggedAt=%v NewConfigBitmask=%d OldConfigBitmask=%d PasswordType=%q Quantity=%d TypeID=%d",
			l, loggedAt, newBitmask, oldBitmask, passwordType, quantity, typeID)
	}
}

func TestListCorporationContainerLogsHandler_ResolvesTypeNames(t *testing.T) {
	fake := fakeCorporationESI{corporationContainerLogs: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdContainersLogsGetInner{{ContainerTypeId: 588, TypeId: new(int64(587))}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter", 588: "Slasher"}
	}

	handler := listCorporationContainerLogsHandler("v1", openNarrow[corporationContainerLogsESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationContainerLogsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Logs) != 1 || out.Logs[0].ContainerTypeName != "Slasher" || out.Logs[0].TypeName != "Rifter" {
		t.Errorf("Logs[0].ContainerTypeName = %q, TypeName = %q, want ContainerTypeName=%q TypeName=%q",
			out.Logs[0].ContainerTypeName, out.Logs[0].TypeName, "Slasher", "Rifter")
	}
}

func TestListCorporationContainerLogsHandler_UnknownCharacter(t *testing.T) {
	handler := listCorporationContainerLogsHandler("v1", noNarrow[corporationContainerLogsESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationContainerLogsInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCorporationContainerLogsHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationESI{corporationContainerLogs: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCorporationContainerLogsHandler("v1", openNarrow[corporationContainerLogsESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationContainerLogsInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- list_corporation_starbases ---

func TestListCorporationStarbasesHandler_MapsFields(t *testing.T) {
	moonID := int64(40000001)
	onlinedSince := time.Unix(1000, 0)
	reinforcedUntil := time.Unix(2000, 0)
	state := "online"
	unanchorAt := time.Unix(3000, 0)
	fake := fakeCorporationESI{corporationStarbases: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStarbasesGetInner{{
			MoonId: &moonID, OnlinedSince: &onlinedSince, ReinforcedUntil: &reinforcedUntil,
			StarbaseId: 900, State: &state, SystemId: 30000142, TypeId: 16213, UnanchorAt: &unanchorAt,
		}}, 2, nil
	}}

	handler := listCorporationStarbasesHandler("v1", openNarrow[corporationStarbasesESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStarbasesInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 2 || len(out.Starbases) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=2 with one starbase", out)
	}
	s := out.Starbases[0]
	if s.MoonID == nil || *s.MoonID != moonID ||
		s.OnlinedSince == nil || !s.OnlinedSince.Equal(onlinedSince) ||
		s.ReinforcedUntil == nil || !s.ReinforcedUntil.Equal(reinforcedUntil) ||
		s.StarbaseID != 900 || s.State == nil || *s.State != state ||
		s.SystemID != 30000142 || s.TypeID != 16213 ||
		s.UnanchorAt == nil || !s.UnanchorAt.Equal(unanchorAt) {
		t.Errorf("starbase = %+v, want MoonID=%d OnlinedSince=%v ReinforcedUntil=%v StarbaseID=900 State=%q SystemID=30000142 TypeID=16213 UnanchorAt=%v",
			s, moonID, onlinedSince, reinforcedUntil, state, unanchorAt)
	}
}

func TestListCorporationStarbasesHandler_ResolvesTypeName(t *testing.T) {
	fake := fakeCorporationESI{corporationStarbases: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStarbasesGetInner{{StarbaseId: 1, TypeId: 587}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter"}
	}

	handler := listCorporationStarbasesHandler("v1", openNarrow[corporationStarbasesESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStarbasesInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Starbases) != 1 || out.Starbases[0].TypeName != "Rifter" {
		t.Errorf("Starbases[0].TypeName = %q, want %q", out.Starbases[0].TypeName, "Rifter")
	}
}

func TestListCorporationStarbasesHandler_ResolvesLocationNames(t *testing.T) {
	moonID := int64(40009087)
	fake := fakeCorporationESI{corporationStarbases: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStarbasesGetInner{{StarbaseId: 1, SystemId: 30000142, MoonId: &moonID}}, 1, nil
	}}

	origSystem := resolveSystemNames
	t.Cleanup(func() { resolveSystemNames = origSystem })
	resolveSystemNames = func(ctx context.Context, sdeStore systemNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{30000142: "Jita"}
	}
	origMoon := resolveMoonNames
	t.Cleanup(func() { resolveMoonNames = origMoon })
	resolveMoonNames = func(ctx context.Context, sdeStore moonNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{40009087: "Jita IV - Moon 4"}
	}

	handler := listCorporationStarbasesHandler("v1", openNarrow[corporationStarbasesESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStarbasesInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Starbases[0].SystemName != "Jita" {
		t.Errorf("SystemName = %q, want %q", out.Starbases[0].SystemName, "Jita")
	}
	if out.Starbases[0].MoonName != "Jita IV - Moon 4" {
		t.Errorf("MoonName = %q, want %q", out.Starbases[0].MoonName, "Jita IV - Moon 4")
	}
}

func TestListCorporationStarbasesHandler_UnknownCharacter(t *testing.T) {
	handler := listCorporationStarbasesHandler("v1", noNarrow[corporationStarbasesESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationStarbasesInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCorporationStarbasesHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationESI{corporationStarbases: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCorporationStarbasesHandler("v1", openNarrow[corporationStarbasesESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationStarbasesInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- get_corporation_starbase ---

func TestGetCorporationStarbaseHandler_MapsFields(t *testing.T) {
	attackSecThreshold := 0.5
	attackStandingThreshold := 0.0
	var gotCorp, gotStarbase, gotSystem int64
	fake := fakeCorporationESI{corporationStarbaseDetail: func(_ context.Context, corporationID, starbaseID, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
		gotCorp, gotStarbase, gotSystem = corporationID, starbaseID, systemID
		return &esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet{
			AllowAllianceMembers: true, AllowCorporationMembers: true, Anchor: "starbaseFuelTechnician",
			AttackIfAtWar: true, AttackIfOtherSecurityStatusDropping: true,
			AttackSecurityStatusThreshold: &attackSecThreshold, AttackStandingThreshold: &attackStandingThreshold,
			FuelBayTake: "starbaseFuelTechnician", FuelBayView: "corporationMembers",
			Fuels:                []esiapi.CorporationsCorporationIdStarbasesStarbaseIdGetFuelsInner{{Quantity: 100, TypeId: 4312}},
			Offline:              "starbaseFuelTechnician",
			Online:               "starbaseFuelTechnician",
			Unanchor:             "starbaseFuelTechnician",
			UseAllianceStandings: true,
		}, nil
	}}

	handler := getCorporationStarbaseHandler("v1", openNarrow[corporationStarbaseESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, GetCorporationStarbaseInput{CharacterID: 7, CorporationID: 98000001, StarbaseID: 900, SystemID: 30000142})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if gotCorp != 98000001 || gotStarbase != 900 || gotSystem != 30000142 {
		t.Errorf("ESI called with corporation=%d starbase=%d system=%d, want 98000001/900/30000142", gotCorp, gotStarbase, gotSystem)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.StarbaseID != 900 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 StarbaseID=900", out)
	}
	d := out.Detail
	if !d.AllowAllianceMembers || !d.AllowCorporationMembers || d.Anchor != "starbaseFuelTechnician" ||
		!d.AttackIfAtWar || !d.AttackIfOtherSecurityStatusDropping ||
		d.AttackSecurityStatusThreshold == nil || *d.AttackSecurityStatusThreshold != attackSecThreshold ||
		d.AttackStandingThreshold == nil || *d.AttackStandingThreshold != attackStandingThreshold ||
		d.FuelBayTake != "starbaseFuelTechnician" || d.FuelBayView != "corporationMembers" ||
		len(d.Fuels) != 1 || d.Fuels[0].Quantity != 100 || d.Fuels[0].TypeID != 4312 ||
		d.Offline != "starbaseFuelTechnician" || d.Online != "starbaseFuelTechnician" || d.Unanchor != "starbaseFuelTechnician" ||
		!d.UseAllianceStandings {
		t.Errorf("detail = %+v, want all bools true, Anchor/FuelBayTake/Offline/Online/Unanchor=starbaseFuelTechnician, FuelBayView=corporationMembers, one fuel Quantity=100 TypeID=4312, thresholds %v/%v",
			d, attackSecThreshold, attackStandingThreshold)
	}
}

func TestGetCorporationStarbaseHandler_ResolvesFuelTypeNames(t *testing.T) {
	fake := fakeCorporationESI{corporationStarbaseDetail: func(context.Context, int64, int64, int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
		return &esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet{
			Fuels: []esiapi.CorporationsCorporationIdStarbasesStarbaseIdGetFuelsInner{{TypeId: 587}},
		}, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter"}
	}

	handler := getCorporationStarbaseHandler("v1", openNarrow[corporationStarbaseESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, GetCorporationStarbaseInput{CharacterID: 7, CorporationID: 98000001, StarbaseID: 900, SystemID: 30000142})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Detail.Fuels) != 1 || out.Detail.Fuels[0].TypeName != "Rifter" {
		t.Errorf("Detail.Fuels[0].TypeName = %q, want %q", out.Detail.Fuels[0].TypeName, "Rifter")
	}
}

func TestGetCorporationStarbaseHandler_UnknownCharacter(t *testing.T) {
	handler := getCorporationStarbaseHandler("v1", noNarrow[corporationStarbaseESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, GetCorporationStarbaseInput{CharacterID: 999, CorporationID: 98000001, StarbaseID: 900, SystemID: 30000142})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestGetCorporationStarbaseHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationESI{corporationStarbaseDetail: func(context.Context, int64, int64, int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
		return nil, wantErr
	}}

	handler := getCorporationStarbaseHandler("v1", openNarrow[corporationStarbaseESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, GetCorporationStarbaseInput{CharacterID: 7, CorporationID: 98000001, StarbaseID: 1000000000001, SystemID: 30000142})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// --- list_corporation_structures ---

func TestListCorporationStructuresHandler_MapsFields(t *testing.T) {
	fuelExpires := time.Unix(1000, 0)
	name := "My Keepstar"
	nextReinforceApply := time.Unix(2000, 0)
	nextReinforceHour := int64(18)
	reinforceHour := int64(19)
	stateTimerEnd := time.Unix(3000, 0)
	stateTimerStart := time.Unix(4000, 0)
	unanchorsAt := time.Unix(5000, 0)
	fake := fakeCorporationESI{corporationStructures: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStructuresGetInner{{
			CorporationId: 98000001, FuelExpires: &fuelExpires, Name: &name,
			NextReinforceApply: &nextReinforceApply, NextReinforceHour: &nextReinforceHour, ProfileId: 101,
			ReinforceHour: &reinforceHour, Services: []esiapi.CorporationsCorporationIdStructuresGetInnerServicesInner{{Name: "Clone Bay", State: "online"}},
			State: "shield_vulnerable", StateTimerEnd: &stateTimerEnd, StateTimerStart: &stateTimerStart,
			StructureId: 1000000000001, SystemId: 30000142, TypeId: 35832, UnanchorsAt: &unanchorsAt,
		}}, 2, nil
	}}

	handler := listCorporationStructuresHandler("v1", openNarrow[corporationStructuresESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStructuresInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 2 || len(out.Structures) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=2 with one structure", out)
	}
	s := out.Structures[0]
	if s.CorporationID != 98000001 ||
		s.FuelExpires == nil || !s.FuelExpires.Equal(fuelExpires) ||
		s.Name == nil || *s.Name != name ||
		s.NextReinforceApply == nil || !s.NextReinforceApply.Equal(nextReinforceApply) ||
		s.NextReinforceHour == nil || *s.NextReinforceHour != nextReinforceHour ||
		s.ProfileID != 101 ||
		s.ReinforceHour == nil || *s.ReinforceHour != reinforceHour ||
		len(s.Services) != 1 || s.Services[0].Name != "Clone Bay" || s.Services[0].State != "online" ||
		s.State != "shield_vulnerable" ||
		s.StateTimerEnd == nil || !s.StateTimerEnd.Equal(stateTimerEnd) ||
		s.StateTimerStart == nil || !s.StateTimerStart.Equal(stateTimerStart) ||
		s.StructureID != 1000000000001 || s.SystemID != 30000142 || s.TypeID != 35832 ||
		s.UnanchorsAt == nil || !s.UnanchorsAt.Equal(unanchorsAt) {
		t.Errorf("structure = %+v, want fields matching fixture (CorporationID=98000001, Name=%q, ProfileID=101, one service Name=Clone Bay State=online, State=shield_vulnerable, StructureID=1000000000001, SystemID=30000142, TypeID=35832)",
			s, name)
	}
}

func TestListCorporationStructuresHandler_ResolvesTypeName(t *testing.T) {
	fake := fakeCorporationESI{corporationStructures: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStructuresGetInner{{StructureId: 1, TypeId: 587}}, 1, nil
	}}

	origResolve := resolveTypeNames
	t.Cleanup(func() { resolveTypeNames = origResolve })
	resolveTypeNames = func(ctx context.Context, sdeStore typeNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{587: "Rifter"}
	}

	handler := listCorporationStructuresHandler("v1", openNarrow[corporationStructuresESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStructuresInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if len(out.Structures) != 1 || out.Structures[0].TypeName != "Rifter" {
		t.Errorf("Structures[0].TypeName = %q, want %q", out.Structures[0].TypeName, "Rifter")
	}
}

func TestListCorporationStructuresHandler_ResolvesSystemName(t *testing.T) {
	fake := fakeCorporationESI{corporationStructures: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
		return []esiapi.CorporationsCorporationIdStructuresGetInner{{StructureId: 1, SystemId: 30000142}}, 1, nil
	}}

	origSystem := resolveSystemNames
	t.Cleanup(func() { resolveSystemNames = origSystem })
	resolveSystemNames = func(ctx context.Context, sdeStore systemNameCache, userAgent string, ids []int64) map[int64]string {
		return map[int64]string{30000142: "Jita"}
	}

	handler := listCorporationStructuresHandler("v1", openNarrow[corporationStructuresESI](fake), corpPilotStore(t), nil)
	_, out, err := handler(context.Background(), nil, ListCorporationStructuresInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.Structures[0].SystemName != "Jita" {
		t.Errorf("SystemName = %q, want %q", out.Structures[0].SystemName, "Jita")
	}
}

func TestListCorporationStructuresHandler_UnknownCharacter(t *testing.T) {
	handler := listCorporationStructuresHandler("v1", noNarrow[corporationStructuresESI](t), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationStructuresInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestListCorporationStructuresHandler_PropagatesError(t *testing.T) {
	wantErr := errors.New("upstream failure")
	fake := fakeCorporationESI{corporationStructures: func(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
		return nil, 0, wantErr
	}}

	handler := listCorporationStructuresHandler("v1", openNarrow[corporationStructuresESI](fake), corpPilotStore(t), nil)
	_, _, err := handler(context.Background(), nil, ListCorporationStructuresInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, wantErr) {
		t.Errorf("err = %v, want wrapping %v", err, wantErr)
	}
}

// fakeCorporationBlueprintsESI fakes corporationBlueprintsESI; a nil corporationBlueprints fails as an unfaked call.
type fakeCorporationBlueprintsESI struct {
	corporationBlueprints func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

func (f fakeCorporationBlueprintsESI) CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	if f.corporationBlueprints == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationBlueprints(ctx, corporationID, page)
}

// Each handler reports a client that can't be opened, wrapping the cause.
func TestCorporationHandlers_PropagateOpenError(t *testing.T) {
	store := corpPilotStore(t)
	wantErr := errors.New("no refresh token")
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"list_corporation_blueprints": func() error {
			_, _, err := listCorporationBlueprintsHandler("v1", failNarrow[corporationBlueprintsESI](wantErr), store, nil)(ctx, nil, ListCorporationBlueprintsInput{CharacterID: 7, CorporationID: 98000001})
			return err
		},
		"list_corporation_container_logs": func() error {
			_, _, err := listCorporationContainerLogsHandler("v1", failNarrow[corporationContainerLogsESI](wantErr), store, nil)(ctx, nil, ListCorporationContainerLogsInput{CharacterID: 7, CorporationID: 98000001})
			return err
		},
		"list_corporation_starbases": func() error {
			_, _, err := listCorporationStarbasesHandler("v1", failNarrow[corporationStarbasesESI](wantErr), store, nil)(ctx, nil, ListCorporationStarbasesInput{CharacterID: 7, CorporationID: 98000001})
			return err
		},
		"get_corporation_starbase": func() error {
			_, _, err := getCorporationStarbaseHandler("v1", failNarrow[corporationStarbaseESI](wantErr), store, nil)(ctx, nil, GetCorporationStarbaseInput{CharacterID: 7, CorporationID: 98000001, StarbaseID: 900, SystemID: 30000142})
			return err
		},
		"list_corporation_structures": func() error {
			_, _, err := listCorporationStructuresHandler("v1", failNarrow[corporationStructuresESI](wantErr), store, nil)(ctx, nil, ListCorporationStructuresInput{CharacterID: 7, CorporationID: 98000001})
			return err
		},
	} {
		if err := call(); !errors.Is(err, wantErr) {
			t.Errorf("%s: err = %v, want wrapping %v", name, err, wantErr)
		}
	}
}
