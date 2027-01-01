package universe_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

type fakeBasics struct {
	basics map[int64]sde.TypeBasic
	err    error
	asked  [][]int64
}

func (f *fakeBasics) TypeBasics(_ context.Context, _ string, ids []int64) (map[int64]sde.TypeBasic, error) {
	f.asked = append(f.asked, ids)
	return f.basics, f.err
}

func TestTypeVolumes_DedupesAndMapsVolumes(t *testing.T) {
	c := &fakeBasics{basics: map[int64]sde.TypeBasic{587: {Volume: 2500, AssembledVolume: 27289, GroupID: 25, CategoryID: 6}}}
	got := universe.NewTypeVolumer(c, "ua").TypeVolumes(context.Background(), []int64{587, 587, 999})
	if len(c.asked) != 1 || !slices.Equal(c.asked[0], []int64{587, 999}) {
		t.Fatalf("asked = %v, want one batch [587 999]", c.asked)
	}
	if v, ok := got[587]; !ok || v.PackagedVolume != 2500 || v.AssembledVolume != 27289 || v.GroupID != 25 || v.CategoryID != 6 || len(got) != 1 {
		t.Fatalf("volumes = %v", got)
	}
}

func TestTypeVolumes_DropsFailureAndEmpty(t *testing.T) {
	c := &fakeBasics{err: errors.New("boom")}
	if got := universe.NewTypeVolumer(c, "ua").TypeVolumes(context.Background(), []int64{1}); got != nil {
		t.Fatalf("volumes = %v, want nil on failure", got)
	}
	c = &fakeBasics{}
	if got := universe.NewTypeVolumer(c, "ua").TypeVolumes(context.Background(), nil); got != nil || len(c.asked) != 0 {
		t.Fatalf("volumes = %v, asked = %v, want nil and no lookup", got, c.asked)
	}
}
