package clone_test

import (
	"context"
	"errors"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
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

// fakeESI answers the clone calls with fixed data; err fails every call.
type fakeESI struct {
	*esi.Client // nil: the operations tested here make no other call
	err         error
	calls       []string
}

func (f *fakeESI) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	f.calls = append(f.calls, "CharacterClones")
	if f.err != nil {
		return nil, f.err
	}
	home := int64(60003760)
	return &esiapi.CharactersCharacterIdClonesGet{
		HomeLocation: &esiapi.CharactersCharacterIdClonesGetHomeLocation{LocationId: &home},
		JumpClones:   []esiapi.CharactersCharacterIdClonesGetJumpClonesInner{{JumpCloneId: 1, LocationId: 60008494, LocationType: "station", Implants: []int64{19540}}},
	}, nil
}

func (f *fakeESI) CharacterImplants(context.Context) ([]int64, error) {
	f.calls = append(f.calls, "CharacterImplants")
	if f.err != nil {
		return nil, f.err
	}
	return []int64{19540, 19551}, nil
}

// service builds a Service over client whose opener records the characters
// it was asked for; openErr fails the opener.
func service(client *fakeESI, opened *[]int32, openErr error) *clone.Service {
	return clone.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		if openErr != nil {
			return nil, openErr
		}
		return client, nil
	}, registry{ids: []int32{7}}, noNames{}, (*sde.Store)(nil), "test")
}

func TestList_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).List(context.Background(), clone.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || out.HomeLocationID == nil || *out.HomeLocationID != 60003760 || len(out.JumpClones) != 1 {
		t.Fatalf("out = %+v, want character 7, home 60003760 and one jump clone", out)
	}
	if jc := out.JumpClones[0]; jc.JumpCloneID != 1 || jc.LocationID != 60008494 || jc.LocationType != "station" || len(jc.Implants) != 1 {
		t.Errorf("JumpClones[0] = %+v, want clone 1 at station 60008494 with one implant", jc)
	}
}

func TestImplants_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).Implants(context.Background(), clone.ImplantsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Implants: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || len(out.ImplantTypeIDs) != 2 || out.ImplantTypeIDs[0] != 19540 {
		t.Errorf("out = %+v, want character 7 with implants [19540 19551]", out)
	}
}

func TestRead_ReadsClonesThroughAnyClient(t *testing.T) {
	out, err := clone.Read(context.Background(), &fakeESI{}, 9)
	if err != nil || out.CharacterID != 9 || len(out.JumpClones) != 1 {
		t.Fatalf("Read = %+v, %v; want character 9 with one jump clone", out, err)
	}
	if _, err := clone.Read(context.Background(), &fakeESI{err: errBoom}, 9); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the ESI error unwrapped for the caller to word", err)
	}
}

func TestReadImplants_ReadsImplantsThroughAnyClient(t *testing.T) {
	ids, err := clone.ReadImplants(context.Background(), &fakeESI{})
	if err != nil || len(ids) != 2 {
		t.Fatalf("ReadImplants = %v, %v; want two implants", ids, err)
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened, nil)
	ctx := context.Background()
	_, errList := s.List(ctx, clone.ListInput{CharacterID: 999})
	_, errImplants := s.Implants(ctx, clone.ImplantsInput{CharacterID: 999})
	for name, err := range map[string]error{"list": errList, "implants": errImplants} {
		if !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want character.ErrNotFound", name, err)
		}
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v for an unknown character, want neither", opened, client.calls)
	}
}

func TestOperations_ESIErrorsAreWrapped(t *testing.T) {
	s := service(&fakeESI{err: errBoom}, nil, nil)
	ctx := context.Background()
	_, errList := s.List(ctx, clone.ListInput{CharacterID: 7})
	_, errImplants := s.Implants(ctx, clone.ImplantsInput{CharacterID: 7})
	for name, err := range map[string]error{"list": errList, "implants": errImplants} {
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want it to wrap the ESI error", name, err)
		}
	}
	if want := "get character clones: boom"; errList.Error() != want {
		t.Errorf("list err = %q, want %q", errList, want)
	}
	if want := "list character implants: boom"; errImplants.Error() != want {
		t.Errorf("implants err = %q, want %q", errImplants, want)
	}
}

func TestOperations_OpenErrorsAreWrapped(t *testing.T) {
	s := service(&fakeESI{}, nil, errBoom)
	ctx := context.Background()
	_, errList := s.List(ctx, clone.ListInput{CharacterID: 7})
	_, errImplants := s.Implants(ctx, clone.ImplantsInput{CharacterID: 7})
	for name, err := range map[string]error{"list": errList, "implants": errImplants} {
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want it to wrap the open error", name, err)
		}
	}
}
