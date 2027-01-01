package skill_test

import (
	"context"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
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
	cooldown  = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	lastRemap = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	finish    = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	start     = time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
)

// fakeESI answers the skill calls with fixed data; err fails every call.
type fakeESI struct {
	err   error
	calls []string
}

func (f *fakeESI) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	f.calls = append(f.calls, "CharacterSkills")
	if f.err != nil {
		return nil, f.err
	}
	unallocated := int64(1000)
	return &esiapi.CharactersSkills{
		TotalSp: 5000000, UnallocatedSp: &unallocated,
		Skills: []esiapi.CharactersSkillsSkill{{SkillId: 3300, ActiveSkillLevel: 4, TrainedSkillLevel: 5, SkillpointsInSkill: 256000}},
	}, nil
}

func (f *fakeESI) CharacterAttributes(context.Context) (*esiapi.CharactersCharacterIdAttributesGet, error) {
	f.calls = append(f.calls, "CharacterAttributes")
	if f.err != nil {
		return nil, f.err
	}
	bonus := int64(1)
	return &esiapi.CharactersCharacterIdAttributesGet{
		Charisma: 20, Intelligence: 21, Memory: 22, Perception: 23, Willpower: 24,
		AccruedRemapCooldownDate: &cooldown, BonusRemaps: &bonus, LastRemapDate: &lastRemap,
	}, nil
}

func (f *fakeESI) CharacterSkillQueue(context.Context) ([]esiapi.CharactersSkillqueueSkill, error) {
	f.calls = append(f.calls, "CharacterSkillQueue")
	if f.err != nil {
		return nil, f.err
	}
	levelStart, levelEnd, trainingStart := int64(90510), int64(256000), int64(90510)
	return []esiapi.CharactersSkillqueueSkill{{
		SkillId: 3300, FinishedLevel: 5, QueuePosition: 0, FinishDate: &finish, StartDate: &start,
		LevelStartSp: &levelStart, LevelEndSp: &levelEnd, TrainingStartSp: &trainingStart,
	}}, nil
}

// service builds a Service over client whose opener records the characters
// it was asked for; openErr fails the opener.
func service(client *fakeESI, opened *[]int32, openErr error) *skill.Service {
	return skill.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		if openErr != nil {
			return nil, openErr
		}
		return client, nil
	}, registry{ids: []int32{7}})
}

func TestList_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).List(context.Background(), skill.ListInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || out.TotalSp != 5000000 || out.UnallocatedSp == nil || *out.UnallocatedSp != 1000 || len(out.Skills) != 1 {
		t.Fatalf("out = %+v, want character 7, 5000000 SP, 1000 unallocated, one skill", out)
	}
	if got := out.Skills[0]; got != (skill.CharacterSkill{SkillID: 3300, ActiveSkillLevel: 4, TrainedSkillLevel: 5, SkillpointsInSkill: 256000}) {
		t.Errorf("skill = %+v, want every field mapped", got)
	}
}

func TestAttributes_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).Attributes(context.Background(), skill.AttributesInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Attributes: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || out.Charisma != 20 || out.Intelligence != 21 || out.Memory != 22 || out.Perception != 23 || out.Willpower != 24 {
		t.Errorf("out = %+v, want character 7 with attributes 20..24", out)
	}
	if out.AccruedRemapCooldownDate == nil || !out.AccruedRemapCooldownDate.Equal(cooldown) {
		t.Errorf("AccruedRemapCooldownDate = %v, want %v", out.AccruedRemapCooldownDate, cooldown)
	}
	if out.BonusRemaps == nil || *out.BonusRemaps != 1 {
		t.Errorf("BonusRemaps = %v, want 1", out.BonusRemaps)
	}
	if out.LastRemapDate == nil || !out.LastRemapDate.Equal(lastRemap) {
		t.Errorf("LastRemapDate = %v, want %v", out.LastRemapDate, lastRemap)
	}
}

func TestQueue_MapsFields(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).Queue(context.Background(), skill.QueueInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened = %v, want [7]", opened)
	}
	if out.CharacterID != 7 || len(out.Queue) != 1 {
		t.Fatalf("out = %+v, want character 7 with one entry", out)
	}
	q := out.Queue[0]
	if q.SkillID != 3300 || q.FinishedLevel != 5 || q.QueuePosition != 0 {
		t.Errorf("entry = %+v, want skill 3300 level 5 position 0", q)
	}
	if q.FinishDate == nil || !q.FinishDate.Equal(finish) || q.StartDate == nil || !q.StartDate.Equal(start) {
		t.Errorf("dates = %v, %v, want %v, %v", q.FinishDate, q.StartDate, finish, start)
	}
	if q.LevelStartSp == nil || *q.LevelStartSp != 90510 || q.LevelEndSp == nil || *q.LevelEndSp != 256000 || q.TrainingStartSp == nil || *q.TrainingStartSp != 90510 {
		t.Errorf("SP fields = %v, %v, %v, want 90510, 256000, 90510", q.LevelStartSp, q.LevelEndSp, q.TrainingStartSp)
	}
}

func TestQueue_EmptyQueueIsAnEmptyList(t *testing.T) {
	// A queue with nothing in it is [] in the JSON, not null.
	out, err := skill.New(func(context.Context, int32) (*emptyQueueESI, error) { return &emptyQueueESI{}, nil }, registry{ids: []int32{7}}).
		Queue(context.Background(), skill.QueueInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	if out.Queue == nil || len(out.Queue) != 0 {
		t.Errorf("Queue = %#v, want an empty non-nil slice", out.Queue)
	}
}

type emptyQueueESI struct{ fakeESI }

func (*emptyQueueESI) CharacterSkillQueue(context.Context) ([]esiapi.CharactersSkillqueueSkill, error) {
	return nil, nil
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened, nil)
	ctx := context.Background()
	_, errList := s.List(ctx, skill.ListInput{CharacterID: 999})
	_, errAttrs := s.Attributes(ctx, skill.AttributesInput{CharacterID: 999})
	_, errQueue := s.Queue(ctx, skill.QueueInput{CharacterID: 999})
	for name, err := range map[string]error{"list": errList, "attributes": errAttrs, "queue": errQueue} {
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
	_, errList := s.List(ctx, skill.ListInput{CharacterID: 7})
	_, errAttrs := s.Attributes(ctx, skill.AttributesInput{CharacterID: 7})
	_, errQueue := s.Queue(ctx, skill.QueueInput{CharacterID: 7})
	for name, err := range map[string]error{"list": errList, "attributes": errAttrs, "queue": errQueue} {
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want it to wrap the ESI error", name, err)
		}
	}
}

func TestOperations_OpenErrorsAreWrapped(t *testing.T) {
	s := service(&fakeESI{}, nil, errBoom)
	ctx := context.Background()
	_, errList := s.List(ctx, skill.ListInput{CharacterID: 7})
	_, errAttrs := s.Attributes(ctx, skill.AttributesInput{CharacterID: 7})
	_, errQueue := s.Queue(ctx, skill.QueueInput{CharacterID: 7})
	for name, err := range map[string]error{"list": errList, "attributes": errAttrs, "queue": errQueue} {
		if !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want it to wrap the open error", name, err)
		}
	}
}

func TestListCharacter_ReadsWhatThePlannersNeed(t *testing.T) {
	skills, total, unallocated, err := skill.ListCharacter(context.Background(), &fakeESI{})
	if err != nil {
		t.Fatalf("ListCharacter: %v", err)
	}
	if len(skills) != 1 || skills[0].SkillID != 3300 || total != 5000000 || unallocated == nil || *unallocated != 1000 {
		t.Errorf("got %+v, %d, %v, want the faked skill, 5000000 SP and 1000 unallocated", skills, total, unallocated)
	}
	if _, _, _, err := skill.ListCharacter(context.Background(), &fakeESI{err: errBoom}); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the ESI error unwrapped by ListCharacter", err)
	}
}

func TestActiveLevels_MapsSkillsToActiveLevels(t *testing.T) {
	var opened []int32
	open := func(_ context.Context, id int32) (*fakeESI, error) {
		opened = append(opened, id)
		return &fakeESI{}, nil
	}
	got, err := skill.ActiveLevels(context.Background(), registry{ids: []int32{7}}, open, 7)
	if err != nil {
		t.Fatalf("ActiveLevels: %v", err)
	}
	// The fake skill is trained to 5 but active at 4, as an Alpha clone's is.
	if len(got) != 1 || got[3300] != 4 || len(opened) != 1 || opened[0] != 7 {
		t.Errorf("levels = %v through clients for %v, want skill 3300 at its active level 4, through 7", got, opened)
	}
}

func TestActiveLevels_Errors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		id      int32
		client  *fakeESI
		openErr error
		want    string
		is      error
		opens   int
	}{
		{"not logged in", 999, &fakeESI{}, nil, "character 999: character not found", character.ErrNotFound, 0},
		{"client won't open", 7, nil, errBoom, "read skills: boom", errBoom, 1},
		{"skills unread", 7, &fakeESI{err: errBoom}, nil, "skills of 7: boom", errBoom, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opens := 0
			open := func(context.Context, int32) (*fakeESI, error) {
				opens++
				return tc.client, tc.openErr
			}
			got, err := skill.ActiveLevels(context.Background(), registry{ids: []int32{7}}, open, tc.id)
			if got != nil || err == nil || err.Error() != tc.want || !errors.Is(err, tc.is) || opens != tc.opens {
				t.Errorf("levels %v, err = %v after %d opens, want %q after %d", got, err, opens, tc.want, tc.opens)
			}
		})
	}
}
