package fitting_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/fitting"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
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

type fakeTypes map[int64]string

func (f fakeTypes) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f[id]; ok {
			out[id] = n
		}
	}
	return out
}

// fakeESI answers the fitting calls with fixed data and records what it was
// asked for.
type fakeESI struct {
	err error

	calls          []string
	gotDescription string
	gotName        string
	gotShipTypeID  int64
	gotItems       []esiapi.PostCharactersCharacterIdFittingsRequestItemsInner
	gotFittingID   int64
}

func (f *fakeESI) CharacterFittings(context.Context) ([]esiapi.CharactersCharacterIdFittingsGetInner, error) {
	f.calls = append(f.calls, "CharacterFittings")
	return []esiapi.CharactersCharacterIdFittingsGetInner{{
		FittingId: 1, ShipTypeId: 587, Description: "PvP fit", Name: "My Fit",
		Items: []esiapi.CharactersCharacterIdFittingsGetInnerItemsInner{{Flag: "HiSlot0", Quantity: 1, TypeId: 588}},
	}}, f.err
}

func (f *fakeESI) CreateCharacterFitting(_ context.Context, description string, items []esiapi.PostCharactersCharacterIdFittingsRequestItemsInner, name string, shipTypeID int64) (int64, error) {
	f.calls = append(f.calls, "CreateCharacterFitting")
	f.gotDescription, f.gotItems, f.gotName, f.gotShipTypeID = description, items, name, shipTypeID
	return 12345, f.err
}

func (f *fakeESI) DeleteCharacterFitting(_ context.Context, fittingID int64) error {
	f.calls = append(f.calls, "DeleteCharacterFitting")
	f.gotFittingID = fittingID
	return f.err
}

func service(client *fakeESI, opened *[]int32, types fakeTypes) *fitting.Service {
	return fitting.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{ids: []int32{7}}, types)
}

func TestList_MapsFieldsAndResolvesTypeNames(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	out, err := service(client, &opened, fakeTypes{587: "Rifter", 588: "150mm Railgun II"}).List(context.Background(), fitting.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || len(out.Fittings) != 1 {
		t.Fatalf("out = %+v, want character 7 with one fitting", out)
	}
	f := out.Fittings[0]
	if f.FittingID != 1 || f.ShipTypeID != 587 || f.ShipTypeName != "Rifter" || f.Description != "PvP fit" || f.Name != "My Fit" || len(f.Items) != 1 {
		t.Fatalf("fitting = %+v, want every field mapped", f)
	}
	if it := f.Items[0]; it.Flag != "HiSlot0" || it.Quantity != 1 || it.TypeID != 588 || it.TypeName != "150mm Railgun II" {
		t.Errorf("item = %+v, want flag, quantity, type ID and name mapped", it)
	}
}

func TestList_FailedNameLookupsAreDropped(t *testing.T) {
	out, err := service(&fakeESI{}, nil, fakeTypes{}).List(context.Background(), fitting.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Fittings[0].ShipTypeName != "" || out.Fittings[0].Items[0].TypeName != "" {
		t.Errorf("fitting = %+v, want empty names when none resolve", out.Fittings[0])
	}
}

func TestCreate_PassesEveryFieldToESI(t *testing.T) {
	client := &fakeESI{}
	in := fitting.CreateInput{CharacterID: 7, Description: "PvP fit", Name: "My Fit", ShipTypeID: 600,
		Items: []fitting.ItemInput{{Flag: "HiSlot0", Quantity: 1, TypeID: 2456}, {Flag: "Cargo", Quantity: 5, TypeID: 34}}}
	out, err := service(client, nil, nil).Create(context.Background(), in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if client.gotDescription != "PvP fit" || client.gotName != "My Fit" || client.gotShipTypeID != 600 || len(client.gotItems) != 2 {
		t.Fatalf("ESI got %q/%q/%d/%+v, want the input", client.gotDescription, client.gotName, client.gotShipTypeID, client.gotItems)
	}
	if it := client.gotItems[1]; it.Flag != "Cargo" || it.Quantity != 5 || it.TypeId != 34 {
		t.Errorf("second item = %+v, want Cargo x5 type 34", it)
	}
	if out.CharacterID != 7 || out.FittingID != 12345 {
		t.Errorf("out = %+v, want character 7, fitting 12345", out)
	}
}

func TestDelete_PassesFittingToESI(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil, nil).Delete(context.Background(), fitting.DeleteInput{CharacterID: 7, FittingID: 12345})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if client.gotFittingID != 12345 || out.CharacterID != 7 || out.FittingID != 12345 {
		t.Errorf("ESI got %d, out = %+v, want fitting 12345 for character 7", client.gotFittingID, out)
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened, nil)
	ctx := context.Background()
	_, errList := s.List(ctx, fitting.ListInput{CharacterID: 999})
	_, errCreate := s.Create(ctx, fitting.CreateInput{CharacterID: 999})
	_, errDelete := s.Delete(ctx, fitting.DeleteInput{CharacterID: 999})
	for name, err := range map[string]error{"list": errList, "create": errCreate, "delete": errDelete} {
		if !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want character.ErrNotFound", name, err)
		}
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v for an unknown character, want neither", opened, client.calls)
	}
}

func TestOperations_ESIErrorsAreWrappedWithTheOperation(t *testing.T) {
	ctx := context.Background()
	s := service(&fakeESI{err: errBoom}, nil, nil)
	_, errList := s.List(ctx, fitting.ListInput{CharacterID: 7})
	_, errCreate := s.Create(ctx, fitting.CreateInput{CharacterID: 7})
	_, errDelete := s.Delete(ctx, fitting.DeleteInput{CharacterID: 7})
	for want, err := range map[string]error{"list character fittings": errList, "create character fitting": errCreate, "delete character fitting": errDelete} {
		if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), want+":") {
			t.Errorf("err = %v, want %q wrapping the ESI error", err, want)
		}
	}
}

func TestOperations_OpenFailureIsWrappedAndNothingIsCalled(t *testing.T) {
	client := &fakeESI{}
	s := fitting.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{ids: []int32{7}}, fakeTypes{})
	ctx := context.Background()
	_, errList := s.List(ctx, fitting.ListInput{CharacterID: 7})
	_, errCreate := s.Create(ctx, fitting.CreateInput{CharacterID: 7})
	_, errDelete := s.Delete(ctx, fitting.DeleteInput{CharacterID: 7})
	for want, err := range map[string]error{"list character fittings": errList, "create character fitting": errCreate, "delete character fitting": errDelete} {
		if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), want+":") {
			t.Errorf("err = %v, want %q wrapping the open error", err, want)
		}
	}
	if len(client.calls) != 0 {
		t.Errorf("calls = %v, want none", client.calls)
	}
}

func TestOperations_KindsAndDescriptions(t *testing.T) {
	for _, op := range service(&fakeESI{}, nil, nil).Operations() {
		switch op.Name {
		case "list_character_fittings":
			if op.Kind != operation.Read {
				t.Errorf("%s kind = %v, want read", op.Name, op.Kind)
			}
		case "create_character_fitting", "delete_character_fitting":
			if op.Kind != operation.Write {
				t.Errorf("%s kind = %v, want write", op.Name, op.Kind)
			}
			if !strings.Contains(op.Description, "on EVE's server") {
				t.Errorf("%s description %q does not say it changes state on EVE's server", op.Name, op.Description)
			}
		}
	}
}
