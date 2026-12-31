package accesslist_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/accesslist"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

var errBoom = errors.New("boom")

// fakeESI fakes the access list calls and records the list it was asked for.
type fakeESI struct {
	lists  []esiapi.CharactersAccessListsListingAccesslist
	detail *esiapi.CharactersAccessListsDetail
	err    error

	gotList int64
}

func (f *fakeESI) AccessLists(context.Context) ([]esiapi.CharactersAccessListsListingAccesslist, error) {
	return f.lists, f.err
}

func (f *fakeESI) AccessListDetail(_ context.Context, id int64) (*esiapi.CharactersAccessListsDetail, error) {
	f.gotList = id
	return f.detail, f.err
}

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

func service(client *fakeESI, opened *[]int32) *accesslist.Service {
	return accesslist.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{})
}

func TestList_ReturnsIDs(t *testing.T) {
	client := &fakeESI{lists: []esiapi.CharactersAccessListsListingAccesslist{{Id: 1}, {Id: 2}}}
	var opened []int32

	out, err := service(client, &opened).List(context.Background(), accesslist.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.CharacterID != 7 || !slices.Equal(out.AccessListIDs, []int64{1, 2}) {
		t.Errorf("out = %+v, want {CharacterID:7 AccessListIDs:[1 2]}", out)
	}
	if !slices.Equal(opened, []int32{7}) {
		t.Errorf("opened %v, want [7]", opened)
	}
}

func TestGet_ReturnsDetail(t *testing.T) {
	client := &fakeESI{detail: &esiapi.CharactersAccessListsDetail{
		Name:        "My List",
		Description: "desc",
		Membership: esiapi.CharactersAccessListsDetailMembership{
			AllowEveryone: true,
			Characters:    []esiapi.CharactersAccessListsDetailCharacterentry{{CharacterId: 123, Access: "read"}},
			Corporations:  []esiapi.CharactersAccessListsDetailCorporationentry{{CorporationId: 456, Access: "admin"}},
			Alliances:     []esiapi.CharactersAccessListsDetailAllianceentry{{AllianceId: 789, Access: "read"}},
		},
	}}
	var opened []int32

	out, err := service(client, &opened).Get(context.Background(), accesslist.GetInput{CharacterID: 7, AccessListID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.CharacterID != 7 || out.Name != "My List" || out.Description != "desc" || out.AccessListID != 1 || !out.AllowEveryone {
		t.Errorf("out = %+v, want CharacterID=7 Name=\"My List\" Description=\"desc\" AccessListID=1 AllowEveryone=true", out)
	}
	if !slices.Equal(out.Characters, []accesslist.AccessListEntry{{EntityID: 123, Access: "read"}}) {
		t.Errorf("out.Characters = %+v, want one entry {123 read}", out.Characters)
	}
	if !slices.Equal(out.Corporations, []accesslist.AccessListEntry{{EntityID: 456, Access: "admin"}}) {
		t.Errorf("out.Corporations = %+v, want one entry {456 admin}", out.Corporations)
	}
	if !slices.Equal(out.Alliances, []accesslist.AccessListEntry{{EntityID: 789, Access: "read"}}) {
		t.Errorf("out.Alliances = %+v, want one entry {789 read}", out.Alliances)
	}
	if client.gotList != 1 || !slices.Equal(opened, []int32{7}) {
		t.Errorf("ESI got list %d for characters %v, want 1 for [7]", client.gotList, opened)
	}
}

func TestUnknownCharacterOpensNothing(t *testing.T) {
	var opened []int32
	svc := service(&fakeESI{}, &opened)

	_, err := svc.List(context.Background(), accesslist.ListInput{CharacterID: 999})
	if !errors.Is(err, character.ErrNotFound) || err.Error() != "list access lists for character 999: character not found" {
		t.Errorf("list: err = %v, want \"list access lists for character 999: character not found\" wrapping ErrNotFound", err)
	}
	_, err = svc.Get(context.Background(), accesslist.GetInput{CharacterID: 999, AccessListID: 1})
	if !errors.Is(err, character.ErrNotFound) || err.Error() != "get access list for character 999: character not found" {
		t.Errorf("get: err = %v, want \"get access list for character 999: character not found\" wrapping ErrNotFound", err)
	}
	if len(opened) != 0 {
		t.Errorf("opened %v, want no client opened", opened)
	}
}

func TestWrapsESIError(t *testing.T) {
	svc := service(&fakeESI{err: errBoom}, nil)

	_, err := svc.List(context.Background(), accesslist.ListInput{CharacterID: 7})
	if !errors.Is(err, errBoom) || err.Error() != "list access lists: boom" {
		t.Errorf("list: err = %v, want \"list access lists: boom\" wrapping errBoom", err)
	}
	_, err = svc.Get(context.Background(), accesslist.GetInput{CharacterID: 7, AccessListID: 1})
	if !errors.Is(err, errBoom) || err.Error() != "get access list detail: boom" {
		t.Errorf("get: err = %v, want \"get access list detail: boom\" wrapping errBoom", err)
	}
}

func TestWrapsOpenError(t *testing.T) {
	svc := accesslist.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{})

	_, err := svc.List(context.Background(), accesslist.ListInput{CharacterID: 7})
	if !errors.Is(err, errBoom) || err.Error() != "list access lists: boom" {
		t.Errorf("list: err = %v, want \"list access lists: boom\" wrapping errBoom", err)
	}
	_, err = svc.Get(context.Background(), accesslist.GetInput{CharacterID: 7, AccessListID: 1})
	if !errors.Is(err, errBoom) || err.Error() != "get access list: boom" {
		t.Errorf("get: err = %v, want \"get access list: boom\" wrapping errBoom", err)
	}
}
