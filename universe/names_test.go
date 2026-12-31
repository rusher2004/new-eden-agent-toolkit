package universe_test

import (
	"context"
	"errors"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

type fakeCache struct {
	types map[int64]sde.Type
	errs  map[int64]error
	calls int
}

func (f *fakeCache) Type(_ context.Context, _ string, id int64) (sde.Type, bool, error) {
	f.calls++
	if err := f.errs[id]; err != nil {
		return sde.Type{}, false, err
	}
	t, ok := f.types[id]
	return t, ok, nil
}

func TestTypeNames_DedupesLookups(t *testing.T) {
	c := &fakeCache{types: map[int64]sde.Type{34: {Name: "Tritanium"}, 35: {Name: "Pyerite"}}}
	got := universe.NewTypeNamer(c, "ua").TypeNames(context.Background(), []int64{34, 34, 35})
	if c.calls != 2 {
		t.Fatalf("lookups = %d, want 2", c.calls)
	}
	if got[34] != "Tritanium" || got[35] != "Pyerite" || len(got) != 2 {
		t.Fatalf("names = %v", got)
	}
}

func TestTypeNames_DropsMissesAndErrors(t *testing.T) {
	c := &fakeCache{
		types: map[int64]sde.Type{34: {Name: "Tritanium"}},
		errs:  map[int64]error{36: errors.New("boom")},
	}
	got := universe.NewTypeNamer(c, "ua").TypeNames(context.Background(), []int64{34, 35, 36})
	if len(got) != 1 || got[34] != "Tritanium" {
		t.Fatalf("names = %v, want only 34", got)
	}
}

func TestTypeNames_NoIDsReturnsNil(t *testing.T) {
	c := &fakeCache{}
	if got := universe.NewTypeNamer(c, "ua").TypeNames(context.Background(), nil); got != nil {
		t.Fatalf("names = %v, want nil", got)
	}
	if c.calls != 0 {
		t.Fatalf("lookups = %d, want 0", c.calls)
	}
}

type typeLooker interface {
	Type(ctx context.Context, userAgent string, id int64) (sde.Type, bool, error)
}

func TestTypeNames_NilCacheReturnsNil(t *testing.T) {
	var c typeLooker
	if got := universe.NewTypeNamer(c, "ua").TypeNames(context.Background(), []int64{34}); got != nil {
		t.Fatalf("names = %v, want nil", got)
	}
}

// namerFake fakes every SDE lookup Namer uses, keyed by ID, for all kinds.
type namerFake struct {
	names map[int64]string
	errs  map[int64]error
	calls int
}

func (f *namerFake) get(id int64) (string, bool, error) {
	f.calls++
	if err := f.errs[id]; err != nil {
		return "", false, err
	}
	n, ok := f.names[id]
	return n, ok, nil
}

func (f *namerFake) Race(_ context.Context, _ string, id int64) (sde.Race, bool, error) {
	n, ok, err := f.get(id)
	return sde.Race{Name: n}, ok, err
}

func (f *namerFake) Bloodline(_ context.Context, _ string, id int64) (sde.Bloodline, bool, error) {
	n, ok, err := f.get(id)
	return sde.Bloodline{Name: n}, ok, err
}

func (f *namerFake) Faction(_ context.Context, _ string, id int64) (sde.Faction, bool, error) {
	n, ok, err := f.get(id)
	return sde.Faction{Name: n}, ok, err
}

func (f *namerFake) System(_ context.Context, _ string, id int64) (sde.System, bool, error) {
	n, ok, err := f.get(id)
	return sde.System{Name: n}, ok, err
}

func (f *namerFake) Station(_ context.Context, _ string, id int64) (sde.Station, bool, error) {
	n, ok, err := f.get(id)
	return sde.Station{Name: n}, ok, err
}

func (f *namerFake) Moon(_ context.Context, _ string, id int64) (sde.Moon, bool, error) {
	n, ok, err := f.get(id)
	return sde.Moon{Name: n}, ok, err
}

func (f *namerFake) Planet(_ context.Context, _ string, id int64) (sde.Planet, bool, error) {
	n, ok, err := f.get(id)
	return sde.Planet{Name: n}, ok, err
}

func (f *namerFake) Constellation(_ context.Context, _ string, id int64) (sde.Constellation, bool, error) {
	n, ok, err := f.get(id)
	return sde.Constellation{Name: n}, ok, err
}

func (f *namerFake) Region(_ context.Context, _ string, id int64) (sde.Region, bool, error) {
	n, ok, err := f.get(id)
	return sde.Region{Name: n}, ok, err
}

func (f *namerFake) Group(_ context.Context, _ string, id int64) (sde.Group, bool, error) {
	n, ok, err := f.get(id)
	return sde.Group{Name: n}, ok, err
}

type namerLooker interface {
	Race(ctx context.Context, userAgent string, id int64) (sde.Race, bool, error)
	Bloodline(ctx context.Context, userAgent string, id int64) (sde.Bloodline, bool, error)
	Faction(ctx context.Context, userAgent string, id int64) (sde.Faction, bool, error)
	System(ctx context.Context, userAgent string, id int64) (sde.System, bool, error)
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	Moon(ctx context.Context, userAgent string, id int64) (sde.Moon, bool, error)
	Planet(ctx context.Context, userAgent string, id int64) (sde.Planet, bool, error)
	Constellation(ctx context.Context, userAgent string, id int64) (sde.Constellation, bool, error)
	Region(ctx context.Context, userAgent string, id int64) (sde.Region, bool, error)
	Group(ctx context.Context, userAgent string, id int64) (sde.Group, bool, error)
}

func TestNamer(t *testing.T) {
	methods := []struct {
		name string
		call func(*universe.Namer, context.Context, []int64) map[int64]string
	}{
		{"RaceNames", (*universe.Namer).RaceNames},
		{"BloodlineNames", (*universe.Namer).BloodlineNames},
		{"FactionNames", (*universe.Namer).FactionNames},
		{"SystemNames", (*universe.Namer).SystemNames},
		{"StationNames", (*universe.Namer).StationNames},
		{"MoonNames", (*universe.Namer).MoonNames},
		{"PlanetNames", (*universe.Namer).PlanetNames},
		{"ConstellationNames", (*universe.Namer).ConstellationNames},
		{"RegionNames", (*universe.Namer).RegionNames},
		{"GroupNames", (*universe.Namer).GroupNames},
	}
	for _, m := range methods {
		t.Run(m.name+"/dedupes lookups", func(t *testing.T) {
			c := &namerFake{names: map[int64]string{1: "One", 2: "Two"}}
			got := m.call(universe.NewNamer(c, "ua"), context.Background(), []int64{1, 1, 2})
			if c.calls != 2 {
				t.Fatalf("lookups = %d, want 2", c.calls)
			}
			if got[1] != "One" || got[2] != "Two" || len(got) != 2 {
				t.Fatalf("names = %v", got)
			}
		})
		t.Run(m.name+"/drops misses and errors", func(t *testing.T) {
			c := &namerFake{
				names: map[int64]string{1: "One"},
				errs:  map[int64]error{3: errors.New("boom")},
			}
			got := m.call(universe.NewNamer(c, "ua"), context.Background(), []int64{1, 2, 3})
			if len(got) != 1 || got[1] != "One" {
				t.Fatalf("names = %v, want only 1", got)
			}
		})
		t.Run(m.name+"/no ids returns nil", func(t *testing.T) {
			c := &namerFake{}
			if got := m.call(universe.NewNamer(c, "ua"), context.Background(), nil); got != nil {
				t.Fatalf("names = %v, want nil", got)
			}
			if c.calls != 0 {
				t.Fatalf("lookups = %d, want 0", c.calls)
			}
		})
		t.Run(m.name+"/nil cache returns nil", func(t *testing.T) {
			var c namerLooker
			if got := m.call(universe.NewNamer(c, "ua"), context.Background(), []int64{1}); got != nil {
				t.Fatalf("names = %v, want nil", got)
			}
		})
	}
}
