package search_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/search"
)

var errBoom = errors.New("boom")

// fakeESI fakes the one ESI call and records its arguments.
type fakeESI struct {
	result *esiapi.CharactersCharacterIdSearchGet
	err    error

	gotCategories []string
	gotSearch     string
	gotStrict     bool
}

func (f *fakeESI) CharacterSearch(_ context.Context, categories []string, search string, strict bool) (*esiapi.CharactersCharacterIdSearchGet, error) {
	f.gotCategories, f.gotSearch, f.gotStrict = categories, search, strict
	return f.result, f.err
}

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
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

func service(client *fakeESI, types fakeTypes, opened *[]int32) *search.Service {
	return search.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{}, types)
}

func TestFind_MapsFields(t *testing.T) {
	client := &fakeESI{result: &esiapi.CharactersCharacterIdSearchGet{
		Character:   []int64{90000001, 90000002},
		Corporation: []int64{98000001},
	}}
	var opened []int32

	out, err := service(client, nil, &opened).Find(context.Background(),
		search.FindInput{CharacterID: 7, Categories: []string{"character", "corporation"}, Search: "wanted", Strict: true})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}

	if !slices.Equal(client.gotCategories, []string{"character", "corporation"}) || client.gotSearch != "wanted" || !client.gotStrict {
		t.Errorf("ESI got categories %v, search %q, strict %v; want [character corporation], \"wanted\", true", client.gotCategories, client.gotSearch, client.gotStrict)
	}
	if !slices.Equal(opened, []int32{7}) {
		t.Errorf("opened %v, want [7]", opened)
	}
	if out.CharacterID != 7 || !slices.Equal(out.Results.Character, []int64{90000001, 90000002}) || !slices.Equal(out.Results.Corporation, []int64{98000001}) {
		t.Errorf("out = %+v, want character 7 with both characters and the corporation", out)
	}
	r := out.Results
	if len(r.Agent) != 0 || len(r.Alliance) != 0 || len(r.Constellation) != 0 || len(r.Faction) != 0 ||
		len(r.InventoryType) != 0 || len(r.Region) != 0 || len(r.SolarSystem) != 0 || len(r.Station) != 0 || len(r.Structure) != 0 {
		t.Errorf("out.Results = %+v, want all other category fields empty", r)
	}
}

// An omitted strict is a substring match.
func TestFind_OmittedStrictIsFalse(t *testing.T) {
	client := &fakeESI{result: &esiapi.CharactersCharacterIdSearchGet{}}
	client.gotStrict = true

	if _, err := service(client, nil, nil).Find(context.Background(),
		search.FindInput{CharacterID: 7, Categories: []string{"character"}, Search: "wanted"}); err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if client.gotStrict {
		t.Error("ESI got strict = true, want false when Strict is omitted")
	}
}

func TestFind_UnknownCharacterOpensNothing(t *testing.T) {
	var opened []int32

	_, err := service(&fakeESI{}, nil, &opened).Find(context.Background(),
		search.FindInput{CharacterID: 999, Categories: []string{"character"}, Search: "wanted"})
	if !errors.Is(err, character.ErrNotFound) {
		t.Fatalf("err = %v, want wrapping ErrNotFound", err)
	}
	if want := "search character for character 999: character not found"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if len(opened) != 0 {
		t.Errorf("opened %v, want no client opened", opened)
	}
}

func TestFind_WrapsESIError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}, nil, nil).Find(context.Background(),
		search.FindInput{CharacterID: 7, Categories: []string{"character"}, Search: "wanted"})
	if !errors.Is(err, errBoom) || err.Error() != "search character: boom" {
		t.Errorf("err = %v, want \"search character: boom\" wrapping errBoom", err)
	}
}

func TestFind_WrapsOpenError(t *testing.T) {
	svc := search.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{}, fakeTypes{})

	_, err := svc.Find(context.Background(), search.FindInput{CharacterID: 7, Categories: []string{"character"}, Search: "wanted"})
	if !errors.Is(err, errBoom) || err.Error() != "search character: boom" {
		t.Errorf("err = %v, want \"search character: boom\" wrapping errBoom", err)
	}
}

func TestFind_ResolvesInventoryTypeNames(t *testing.T) {
	client := &fakeESI{result: &esiapi.CharactersCharacterIdSearchGet{InventoryType: []int64{587, 588}}}

	out, err := service(client, fakeTypes{587: "Rifter", 588: "Slasher"}, nil).Find(context.Background(),
		search.FindInput{CharacterID: 7, Categories: []string{"inventory_type"}, Search: "rifter"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !slices.Equal(out.Results.InventoryTypeNames, []string{"Rifter", "Slasher"}) {
		t.Errorf("InventoryTypeNames = %v, want [Rifter Slasher]", out.Results.InventoryTypeNames)
	}
}

// A miss on the middle ID must not shift the surrounding names out of
// position, and is dropped rather than failing the call.
func TestFind_InventoryTypeNamesSurvivesPartialMiss(t *testing.T) {
	client := &fakeESI{result: &esiapi.CharactersCharacterIdSearchGet{InventoryType: []int64{587, 999, 588}}}

	out, err := service(client, fakeTypes{587: "Rifter", 588: "Slasher"}, nil).Find(context.Background(),
		search.FindInput{CharacterID: 7, Categories: []string{"inventory_type"}, Search: "rifter"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := []string{"Rifter", "", "Slasher"}; !slices.Equal(out.Results.InventoryTypeNames, want) {
		t.Errorf("InventoryTypeNames = %v, want %v", out.Results.InventoryTypeNames, want)
	}
}
