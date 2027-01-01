package location_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
)

var errBoom = errors.New("boom")

type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

var (
	lastLogin  = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	lastLogout = time.Date(2026, 6, 30, 23, 0, 0, 0, time.UTC)
	expires    = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
)

// fakeESI answers the location calls with fixed data. err fails every call,
// locError only the location call, and station is where the character is
// docked (nil: in space).
type fakeESI struct {
	err      error
	station  *int64
	locError error
	calls    []string
}

func (f *fakeESI) CharacterLocation(context.Context) (*esiapi.CharactersLocation, error) {
	f.calls = append(f.calls, "CharacterLocation")
	if f.err != nil {
		return nil, f.err
	}
	if f.locError != nil {
		return nil, f.locError
	}
	return &esiapi.CharactersLocation{SolarSystemId: 30000142, StationId: f.station}, nil
}

func (f *fakeESI) CharacterOnline(context.Context) (*esi.CharacterOnlineStatus, error) {
	f.calls = append(f.calls, "CharacterOnline")
	if f.err != nil {
		return nil, f.err
	}
	logins := int64(42)
	return &esi.CharacterOnlineStatus{Online: true, LastLogin: &lastLogin, LastLogout: &lastLogout, Logins: &logins}, nil
}

func (f *fakeESI) CharacterShip(context.Context) (*esiapi.CharactersShip, error) {
	f.calls = append(f.calls, "CharacterShip")
	if f.err != nil {
		return nil, f.err
	}
	return &esiapi.CharactersShip{ShipItemId: 1000000016991, ShipName: "My Rifter", ShipTypeId: 587}, nil
}

func (f *fakeESI) CharacterFatigue(context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
	f.calls = append(f.calls, "CharacterFatigue")
	if f.err != nil {
		return nil, f.err
	}
	return &esiapi.CharactersCharacterIdFatigueGet{JumpFatigueExpireDate: &expires}, nil
}

// names names the IDs the tests use; a name left empty is a lookup that
// failed and was dropped.
type names struct{ system, station, ship string }

func (n names) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return map[int64]string{30000142: n.system}
}

func (n names) StationNames(_ context.Context, ids []int64) map[int64]string {
	return map[int64]string{60003760: n.station}
}

func (n names) TypeNames(_ context.Context, ids []int64) map[int64]string {
	return map[int64]string{587: n.ship}
}

var jita = names{system: "Jita", station: "Jita IV - Moon 4 - Caldari Navy Assembly Plant", ship: "Rifter"}

// service builds a Service over client whose opener records the characters
// it was asked for; openErr fails the opener.
func service(client *fakeESI, opened *[]int32, openErr error, n names) *location.Service {
	return location.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		if openErr != nil {
			return nil, openErr
		}
		return client, nil
	}, registry{ids: []int32{7}}, n, n)
}

func TestGet_MapsFieldsAndNamesThePlace(t *testing.T) {
	station := int64(60003760)
	var opened []int32
	out, err := service(&fakeESI{station: &station}, &opened, nil, jita).Get(context.Background(), location.GetInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || out.SolarSystemID != 30000142 || out.SolarSystemName != "Jita" {
		t.Fatalf("out = %+v, want character 7 in Jita", out)
	}
	if out.StationID == nil || *out.StationID != 60003760 || out.StationName != jita.station {
		t.Errorf("station = %v %q, want 60003760 %q", out.StationID, out.StationName, jita.station)
	}
	if out.StructureID != nil {
		t.Errorf("StructureID = %v, want nil", out.StructureID)
	}
}

func TestGet_DockedNowhereHasNoStation(t *testing.T) {
	// In space: a system and nothing else, and no station lookup to name.
	out, err := service(&fakeESI{}, nil, nil, jita).Get(context.Background(), location.GetInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if out.SolarSystemID != 30000142 || out.StationID != nil || out.StationName != "" || out.StructureID != nil {
		t.Errorf("out = %+v, want only the system", out)
	}
}

func TestGet_NoLocationFromESIIsAWrappedError(t *testing.T) {
	// ESI answers 404 for a character with no location (not logged in to
	// the game); the call fails rather than returning an empty location.
	notFound := errors.New("404 Not Found: character location not found")
	_, err := service(&fakeESI{locError: notFound}, nil, nil, jita).Get(context.Background(), location.GetInput{CharacterID: 7})
	if !errors.Is(err, notFound) {
		t.Fatalf("err = %v, want it to wrap the ESI error", err)
	}
	if want := "get character location: 404 Not Found: character location not found"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestGet_FailedNameLookupsAreDropped(t *testing.T) {
	station := int64(60003760)
	out, err := service(&fakeESI{station: &station}, nil, nil, names{}).Get(context.Background(), location.GetInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if out.SolarSystemName != "" || out.StationName != "" || out.StationID == nil {
		t.Errorf("out = %+v, want the IDs and no names", out)
	}
}

func TestOnline_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil, jita).Online(context.Background(), location.OnlineInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Online: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || !out.Online {
		t.Fatalf("out = %+v, want character 7 online", out)
	}
	if out.LastLogin == nil || !out.LastLogin.Equal(lastLogin) || out.LastLogout == nil || !out.LastLogout.Equal(lastLogout) {
		t.Errorf("logins = %v, %v, want %v, %v", out.LastLogin, out.LastLogout, lastLogin, lastLogout)
	}
	if out.Logins == nil || *out.Logins != 42 {
		t.Errorf("Logins = %v, want 42", out.Logins)
	}
}

func TestOnline_OpenErrorSaysTheClientCouldNotBeOpened(t *testing.T) {
	_, err := service(&fakeESI{}, nil, errBoom, jita).Online(context.Background(), location.OnlineInput{CharacterID: 7})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want it to wrap the open error", err)
	}
	if want := "get character online status: open ESI client: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestShip_MapsFieldsAndNamesTheHull(t *testing.T) {
	out, err := service(&fakeESI{}, nil, nil, jita).Ship(context.Background(), location.ShipInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Ship: %v", err)
	}
	if out.CharacterID != 7 || out.ShipItemID != 1000000016991 || out.ShipName != "My Rifter" || out.ShipTypeID != 587 || out.ShipTypeName != "Rifter" {
		t.Errorf("out = %+v, want character 7's Rifter", out)
	}
}

func TestShip_FailedNameLookupIsDropped(t *testing.T) {
	out, err := service(&fakeESI{}, nil, nil, names{}).Ship(context.Background(), location.ShipInput{CharacterID: 7})
	if err != nil || out.ShipTypeName != "" || out.ShipTypeID != 587 {
		t.Errorf("out = %+v, err = %v; want the type ID and no name", out, err)
	}
}

func TestFatigue_MapsFields(t *testing.T) {
	out, err := service(&fakeESI{}, nil, nil, jita).Fatigue(context.Background(), location.FatigueInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Fatigue: %v", err)
	}
	if out.CharacterID != 7 || out.JumpFatigueExpireDate == nil || !out.JumpFatigueExpireDate.Equal(expires) {
		t.Errorf("out = %+v, want character 7 with the fatigue expiry", out)
	}
	if out.LastJumpDate != nil || out.LastUpdateDate != nil {
		t.Errorf("out = %+v, want the other dates unset", out)
	}
}

func TestReaders_ReadThroughAnyClient(t *testing.T) {
	ctx := context.Background()
	station := int64(60003760)
	client := &fakeESI{station: &station}
	system, st, structure, err := location.ReadLocation(ctx, client)
	if err != nil || system != 30000142 || st == nil || *st != station || structure != nil {
		t.Errorf("ReadLocation = %v %v %v %v", system, st, structure, err)
	}
	if status, err := location.ReadOnline(ctx, client); err != nil || !status.Online {
		t.Errorf("ReadOnline = %+v, %v", status, err)
	}
	item, name, typeID, err := location.ReadShip(ctx, client)
	if err != nil || item != 1000000016991 || name != "My Rifter" || typeID != 587 {
		t.Errorf("ReadShip = %v %v %v %v", item, name, typeID, err)
	}
	if fatigue, err := location.ReadFatigue(ctx, client, 9); err != nil || fatigue.CharacterID != 9 {
		t.Errorf("ReadFatigue = %+v, %v", fatigue, err)
	}
	failing := &fakeESI{err: errBoom}
	if _, _, _, err := location.ReadLocation(ctx, failing); !errors.Is(err, errBoom) {
		t.Errorf("ReadLocation err = %v, want the ESI error", err)
	}
	if _, err := location.ReadOnline(ctx, failing); !errors.Is(err, errBoom) {
		t.Errorf("ReadOnline err = %v, want the ESI error", err)
	}
	if _, _, _, err := location.ReadShip(ctx, failing); !errors.Is(err, errBoom) {
		t.Errorf("ReadShip err = %v, want the ESI error", err)
	}
	if _, err := location.ReadFatigue(ctx, failing, 9); !errors.Is(err, errBoom) {
		t.Errorf("ReadFatigue err = %v, want the ESI error", err)
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened, nil, jita)
	ctx := context.Background()
	_, errGet := s.Get(ctx, location.GetInput{CharacterID: 999})
	_, errOnline := s.Online(ctx, location.OnlineInput{CharacterID: 999})
	_, errShip := s.Ship(ctx, location.ShipInput{CharacterID: 999})
	_, errFatigue := s.Fatigue(ctx, location.FatigueInput{CharacterID: 999})
	for name, err := range map[string]error{"get": errGet, "online": errOnline, "ship": errShip, "fatigue": errFatigue} {
		if !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want character.ErrNotFound", name, err)
		}
	}
	if want := "get character online status for character 999: character not found"; errOnline.Error() != want {
		t.Errorf("online err = %q, want %q", errOnline, want)
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v for an unknown character, want neither", opened, client.calls)
	}
}

func TestOperations_ESIErrorsAreWrapped(t *testing.T) {
	s := service(&fakeESI{err: errBoom}, nil, nil, jita)
	ctx := context.Background()
	_, errGet := s.Get(ctx, location.GetInput{CharacterID: 7})
	_, errOnline := s.Online(ctx, location.OnlineInput{CharacterID: 7})
	_, errShip := s.Ship(ctx, location.ShipInput{CharacterID: 7})
	_, errFatigue := s.Fatigue(ctx, location.FatigueInput{CharacterID: 7})
	for name, err := range map[string]error{"get": errGet, "online": errOnline, "ship": errShip, "fatigue": errFatigue} {
		if !errors.Is(err, errBoom) || !strings.HasSuffix(err.Error(), ": boom") {
			t.Errorf("%s: err = %v, want it to wrap the ESI error", name, err)
		}
	}
}

func TestOperations_OpenErrorsAreWrapped(t *testing.T) {
	s := service(&fakeESI{}, nil, errBoom, jita)
	ctx := context.Background()
	_, errGet := s.Get(ctx, location.GetInput{CharacterID: 7})
	_, errOnline := s.Online(ctx, location.OnlineInput{CharacterID: 7})
	_, errShip := s.Ship(ctx, location.ShipInput{CharacterID: 7})
	_, errFatigue := s.Fatigue(ctx, location.FatigueInput{CharacterID: 7})
	for name, err := range map[string]error{"get": errGet, "online": errOnline, "ship": errShip, "fatigue": errFatigue} {
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want it to wrap the open error", name, err)
		}
	}
}

func TestPlaceName(t *testing.T) {
	cfg := config.Config{Structures: []config.Structure{{ID: 1049345291823, Name: "Jita Keepstar"}}}
	for _, tc := range []struct {
		name  string
		names names
		id    int64
		want  string
	}{
		{"saved structure", names{station: "never asked"}, 1049345291823, "Jita Keepstar"},
		{"station", names{station: "Jita IV - Moon 4 - Caldari Navy Assembly Plant"}, 60003760, "Jita IV - Moon 4 - Caldari Navy Assembly Plant"},
		{"neither", names{}, 1049000000009, "structure 1049000000009"},
	} {
		if got := location.PlaceName(context.Background(), tc.names, cfg, tc.id); got != tc.want {
			t.Errorf("%s: name = %q, want %q", tc.name, got, tc.want)
		}
	}
}
