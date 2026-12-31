package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

func TestListFleetWingsHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}
	fake.fleetWings = func(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error) {
		return []esiapi.FleetsFleetIdWingsGetInner{{
			Id: 20, Name: "Wing One",
			Squads: []esiapi.FleetsFleetIdWingsGetInnerSquadsInner{{Id: 10, Name: "Squad One"}, {Id: 11, Name: "Squad Two"}},
		}}, nil
	}

	handler := listFleetWingsHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, ListFleetWingsInput{CharacterID: 7, FleetID: 1000})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || len(out.Wings) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 FleetID=1000 with one wing", out)
	}
	w := out.Wings[0]
	if w.WingID != 20 || w.Name != "Wing One" || len(w.Squads) != 2 {
		t.Fatalf("wing = %+v, want WingID=20 Name=%q with two squads", w, "Wing One")
	}
	if w.Squads[0].SquadID != 10 || w.Squads[0].Name != "Squad One" {
		t.Errorf("squad[0] = %+v, want SquadID=10 Name=%q", w.Squads[0], "Squad One")
	}
	if w.Squads[1].SquadID != 11 || w.Squads[1].Name != "Squad Two" {
		t.Errorf("squad[1] = %+v, want SquadID=11 Name=%q", w.Squads[1], "Squad Two")
	}
}

func TestListFleetWingsHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.fleetWings = func(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error) {
		t.Fatal("listFleetWings should not be called for an unknown character")
		return nil, nil
	}

	handler := listFleetWingsHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, ListFleetWingsInput{CharacterID: 999, FleetID: 1000})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestCreateFleetWingHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}
	fake.createFleetWing = func(ctx context.Context, fleetID int64) (int64, error) {
		return 20, nil
	}

	handler := createFleetWingHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, CreateFleetWingInput{CharacterID: 7, FleetID: 1000})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.WingID != 20 {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 WingID=20", out)
	}
}

func TestCreateFleetWingHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.createFleetWing = func(ctx context.Context, fleetID int64) (int64, error) {
		t.Fatal("createFleetWing should not be called for an unknown character")
		return 0, nil
	}

	handler := createFleetWingHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, CreateFleetWingInput{CharacterID: 999, FleetID: 1000})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestRenameFleetWingHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}

	var gotFleetID, gotWingID int64
	var gotName string
	fake.renameFleetWing = func(ctx context.Context, fleetID, wingID int64, name string) error {
		gotFleetID = fleetID
		gotWingID = wingID
		gotName = name
		return nil
	}

	handler := renameFleetWingHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, RenameFleetWingInput{CharacterID: 7, FleetID: 1000, WingID: 20, Name: "Interceptor Wing"})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	if gotFleetID != 1000 || gotWingID != 20 || gotName != "Interceptor Wing" {
		t.Errorf("captured fleetID/wingID/name = %d/%d/%q, want 1000/20/%q", gotFleetID, gotWingID, gotName, "Interceptor Wing")
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.WingID != 20 || out.Name != "Interceptor Wing" {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 WingID=20 Name=%q", out, "Interceptor Wing")
	}
}

func TestRenameFleetWingHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.renameFleetWing = func(ctx context.Context, fleetID, wingID int64, name string) error {
		t.Fatal("renameFleetWing should not be called for an unknown character")
		return nil
	}

	handler := renameFleetWingHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, RenameFleetWingInput{CharacterID: 999, FleetID: 1000, WingID: 20, Name: "Interceptor Wing"})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestDeleteFleetWingHandler_Succeeds(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}
	fake.deleteFleetWing = func(ctx context.Context, fleetID, wingID int64) error {
		return nil
	}

	handler := deleteFleetWingHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, DeleteFleetWingInput{CharacterID: 7, FleetID: 1000, WingID: 20})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.WingID != 20 {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 WingID=20", out)
	}
}

func TestDeleteFleetWingHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.deleteFleetWing = func(ctx context.Context, fleetID, wingID int64) error {
		t.Fatal("deleteFleetWing should not be called for an unknown character")
		return nil
	}

	handler := deleteFleetWingHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, DeleteFleetWingInput{CharacterID: 999, FleetID: 1000, WingID: 20})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestCreateFleetSquadHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}

	var gotFleetID, gotWingID int64
	fake.createFleetSquad = func(ctx context.Context, fleetID, wingID int64) (int64, error) {
		gotFleetID = fleetID
		gotWingID = wingID
		return 10, nil
	}

	handler := createFleetSquadHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, CreateFleetSquadInput{CharacterID: 7, FleetID: 1000, WingID: 20})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	if gotFleetID != 1000 || gotWingID != 20 {
		t.Errorf("captured fleetID/wingID = %d/%d, want 1000/20", gotFleetID, gotWingID)
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.WingID != 20 || out.SquadID != 10 {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 WingID=20 SquadID=10", out)
	}
}

func TestCreateFleetSquadHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.createFleetSquad = func(ctx context.Context, fleetID, wingID int64) (int64, error) {
		t.Fatal("createFleetSquad should not be called for an unknown character")
		return 0, nil
	}

	handler := createFleetSquadHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, CreateFleetSquadInput{CharacterID: 999, FleetID: 1000, WingID: 20})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestRenameFleetSquadHandler_MapsFields(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}

	var gotFleetID, gotSquadID int64
	var gotName string
	fake.renameFleetSquad = func(ctx context.Context, fleetID, squadID int64, name string) error {
		gotFleetID = fleetID
		gotSquadID = squadID
		gotName = name
		return nil
	}

	handler := renameFleetSquadHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, RenameFleetSquadInput{CharacterID: 7, FleetID: 1000, SquadID: 10, Name: "Alpha Squad"})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}

	if gotFleetID != 1000 || gotSquadID != 10 || gotName != "Alpha Squad" {
		t.Errorf("captured fleetID/squadID/name = %d/%d/%q, want 1000/10/%q", gotFleetID, gotSquadID, gotName, "Alpha Squad")
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.SquadID != 10 || out.Name != "Alpha Squad" {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 SquadID=10 Name=%q", out, "Alpha Squad")
	}
}

func TestRenameFleetSquadHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.renameFleetSquad = func(ctx context.Context, fleetID, squadID int64, name string) error {
		t.Fatal("renameFleetSquad should not be called for an unknown character")
		return nil
	}

	handler := renameFleetSquadHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, RenameFleetSquadInput{CharacterID: 999, FleetID: 1000, SquadID: 10, Name: "Alpha Squad"})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

func TestDeleteFleetSquadHandler_Succeeds(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	fake := &fleetsFake{}
	fake.deleteFleetSquad = func(ctx context.Context, fleetID, squadID int64) error {
		return nil
	}

	handler := deleteFleetSquadHandler(fake.open, store)
	_, out, err := handler(context.Background(), nil, DeleteFleetSquadInput{CharacterID: 7, FleetID: 1000, SquadID: 10})
	if err != nil {
		t.Fatalf("handler returned error: %v", err)
	}
	if out.CharacterID != 7 || out.FleetID != 1000 || out.SquadID != 10 {
		t.Errorf("out = %+v, want CharacterID=7 FleetID=1000 SquadID=10", out)
	}
}

func TestDeleteFleetSquadHandler_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")

	fake := &fleetsFake{}
	fake.deleteFleetSquad = func(ctx context.Context, fleetID, squadID int64) error {
		t.Fatal("deleteFleetSquad should not be called for an unknown character")
		return nil
	}

	handler := deleteFleetSquadHandler(fake.open, store)
	_, _, err := handler(context.Background(), nil, DeleteFleetSquadInput{CharacterID: 999, FleetID: 1000, SquadID: 10})
	if !errors.Is(err, ErrCharacterNotFound) {
		t.Errorf("err = %v, want wrapping ErrCharacterNotFound", err)
	}
}

// TestFleetsHandlers_OpenFailure: every handler that opens an ESI client wraps and returns
// the opener's error, and never reaches an ESI call.
func TestFleetsHandlers_OpenFailure(t *testing.T) {
	store := newTestStoreWithCharacter(t)
	openErr := errors.New("keychain locked")
	fake := &fleetsFake{openErr: openErr}
	tests := []struct {
		name string
		call func() error
	}{
		{"list_fleet_wings", func() error {
			return callHandlerForOpenFailure(listFleetWingsHandler(fake.open, store), ListFleetWingsInput{CharacterID: 7})
		}},
		{"create_fleet_wing", func() error {
			return callHandlerForOpenFailure(createFleetWingHandler(fake.open, store), CreateFleetWingInput{CharacterID: 7})
		}},
		{"rename_fleet_wing", func() error {
			return callHandlerForOpenFailure(renameFleetWingHandler(fake.open, store), RenameFleetWingInput{CharacterID: 7})
		}},
		{"delete_fleet_wing", func() error {
			return callHandlerForOpenFailure(deleteFleetWingHandler(fake.open, store), DeleteFleetWingInput{CharacterID: 7})
		}},
		{"create_fleet_squad", func() error {
			return callHandlerForOpenFailure(createFleetSquadHandler(fake.open, store), CreateFleetSquadInput{CharacterID: 7})
		}},
		{"rename_fleet_squad", func() error {
			return callHandlerForOpenFailure(renameFleetSquadHandler(fake.open, store), RenameFleetSquadInput{CharacterID: 7})
		}},
		{"delete_fleet_squad", func() error {
			return callHandlerForOpenFailure(deleteFleetSquadHandler(fake.open, store), DeleteFleetSquadInput{CharacterID: 7})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if !errors.Is(err, openErr) {
				t.Fatalf("err = %v, want wrapping %v", err, openErr)
			}
			if !strings.Contains(err.Error(), strings.ReplaceAll(tt.name, "_", " ")) {
				t.Errorf("err = %q, want it to start with the tool name %q", err, tt.name)
			}
		})
	}
}

// fleetsFake fakes fleetsESI: set a field to answer that call, and open records the character IDs it was asked for.
type fleetsFake struct {
	fleetWings       func(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error)
	createFleetWing  func(ctx context.Context, fleetID int64) (int64, error)
	renameFleetWing  func(ctx context.Context, fleetID, wingID int64, name string) error
	deleteFleetWing  func(ctx context.Context, fleetID, wingID int64) error
	createFleetSquad func(ctx context.Context, fleetID, wingID int64) (int64, error)
	renameFleetSquad func(ctx context.Context, fleetID, squadID int64, name string) error
	deleteFleetSquad func(ctx context.Context, fleetID, squadID int64) error
	openErr          error
	openedFor        []int32
}

func (f *fleetsFake) open(ctx context.Context, characterID int32) (fleetsESI, error) {
	f.openedFor = append(f.openedFor, characterID)
	if f.openErr != nil {
		return nil, f.openErr
	}
	return f, nil
}

func (f *fleetsFake) FleetWings(ctx context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error) {
	if f.fleetWings == nil {
		return nil, errors.New("fleetsFake: unexpected FleetWings call")
	}
	return f.fleetWings(ctx, fleetID)
}

func (f *fleetsFake) CreateFleetWing(ctx context.Context, fleetID int64) (int64, error) {
	if f.createFleetWing == nil {
		return 0, errors.New("fleetsFake: unexpected CreateFleetWing call")
	}
	return f.createFleetWing(ctx, fleetID)
}

func (f *fleetsFake) RenameFleetWing(ctx context.Context, fleetID, wingID int64, name string) error {
	if f.renameFleetWing == nil {
		return errors.New("fleetsFake: unexpected RenameFleetWing call")
	}
	return f.renameFleetWing(ctx, fleetID, wingID, name)
}

func (f *fleetsFake) DeleteFleetWing(ctx context.Context, fleetID, wingID int64) error {
	if f.deleteFleetWing == nil {
		return errors.New("fleetsFake: unexpected DeleteFleetWing call")
	}
	return f.deleteFleetWing(ctx, fleetID, wingID)
}

func (f *fleetsFake) CreateFleetSquad(ctx context.Context, fleetID, wingID int64) (int64, error) {
	if f.createFleetSquad == nil {
		return 0, errors.New("fleetsFake: unexpected CreateFleetSquad call")
	}
	return f.createFleetSquad(ctx, fleetID, wingID)
}

func (f *fleetsFake) RenameFleetSquad(ctx context.Context, fleetID, squadID int64, name string) error {
	if f.renameFleetSquad == nil {
		return errors.New("fleetsFake: unexpected RenameFleetSquad call")
	}
	return f.renameFleetSquad(ctx, fleetID, squadID, name)
}

func (f *fleetsFake) DeleteFleetSquad(ctx context.Context, fleetID, squadID int64) error {
	if f.deleteFleetSquad == nil {
		return errors.New("fleetsFake: unexpected DeleteFleetSquad call")
	}
	return f.deleteFleetSquad(ctx, fleetID, squadID)
}

// callHandlerForOpenFailure runs a tool handler for a known character and returns its error.
func callHandlerForOpenFailure[In, Out any](h mcpsdk.ToolHandlerFor[In, Out], in In) error {
	_, _, err := h(context.Background(), nil, in)
	return err
}
