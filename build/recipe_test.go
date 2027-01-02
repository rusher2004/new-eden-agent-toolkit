package build_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
)

// planner returns a Planner over the env's fakes, as a caller outside the
// package makes one per call.
func (e *env) planner() *build.Planner {
	return build.NewPlanner("test-agent", e.world.open, func() *world { return e.world }, e.store, e.sde)
}

// A Planner reads each thing once however often it is asked; the next Planner
// reads it again.
func TestPlanner_RemembersWhatItReadAndTheNextOneDoesNot(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for range 2 {
		e.world.calls = nil
		p := e.planner()
		for range 3 {
			if r, ok, err := p.Recipe(ctx, 21039); err != nil || !ok || r.BlueprintTypeID != 21040 {
				t.Fatalf("Recipe = %+v, %v, %v, want the Siege Array's", r, ok, err)
			}
			// What nobody makes is remembered too.
			if _, ok, err := p.Recipe(ctx, 34); err != nil || ok {
				t.Fatalf("Recipe of Tritanium = %v, %v, want none", ok, err)
			}
			if ci, err := p.CostIndex(ctx, pfqhk, industry.ActManufacturing); err != nil || ci != 0.25 {
				t.Fatalf("CostIndex = %v, %v, want 0.25", ci, err)
			}
			if prices, err := p.AdjustedPrices(ctx); err != nil || prices[34] != 4 {
				t.Fatalf("AdjustedPrices = %v, %v", prices, err)
			}
			if bs, err := p.Builders(ctx, []int32{pilot, pilot}); err != nil || len(bs) != 2 {
				t.Fatalf("Builders = %+v, %v, want two", bs, err)
			}
			if b, err := p.TypeBasics(ctx, []int64{57457, 57457}); err != nil || b[57457].Name != "Reinforced Carbon Fiber" {
				t.Fatalf("TypeBasics = %v, %v", b, err)
			}
		}
		for _, name := range []string{"blueprints of 21039", "blueprints of 34", "indices", "prices", "skills", "type 57457"} {
			if got := e.world.reads(name); got != 1 {
				t.Errorf("read %s %d times, want once per Planner", name, got)
			}
		}
	}
}

// Reactions use the reaction facility when there is one, everything else the
// manufacturing facility, and no facility means no bonus.
func TestPlanner_MultipliersForChoosesTheFacility(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := e.planner()
	facility := func(name string) *industry.Facility {
		t.Helper()
		prof, err := p.FacilityProfile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := p.Facility(ctx, prof)
		if err != nil {
			t.Fatal(err)
		}
		return &f
	}
	sotiyo, tatara := facility("home sotiyo"), facility("Home Tatara")
	const fiber, array = 57457, 21039
	if got := p.MultipliersFor(ctx, sotiyo, tatara)(industry.ActReaction, fiber).Time; got != 0.75 {
		t.Errorf("reaction time = %v, want the Tatara's 0.75", got)
	}
	if got := p.MultipliersFor(ctx, sotiyo, nil)(industry.ActReaction, fiber).Time; got != 1 {
		t.Errorf("reaction time with no reaction facility = %v, want the Sotiyo's 1", got)
	}
	if got := p.MultipliersFor(ctx, sotiyo, tatara)(industry.ActManufacturing, array).Cost; got != 0.95 {
		t.Errorf("manufacturing cost = %v, want the Sotiyo's 0.95", got)
	}
	if got := p.MultipliersFor(ctx, nil, nil)(industry.ActManufacturing, array); got.Material != 1 || got.Time != 1 || got.Cost != 1 {
		t.Errorf("multipliers with no facility = %+v, want 1s", got)
	}
}

// A starbase's security limit is its array's, from the SDE.
func TestPlanner_StarbaseLimitComesFromTheSDE(t *testing.T) {
	e := newEnv(t)
	f, err := e.planner().Facility(context.Background(), config.FacilityProfile{Name: "POS", Kind: industry.KindStarbase, StructureType: 24656, SystemID: 30001448})
	if err != nil || f.StarbaseSecurityMax != 0.4 {
		t.Errorf("limit = %v, %v, want the array's 0.4", f.StarbaseSecurityMax, err)
	}
}

// Failures keep their cause, so callers can branch on it.
func TestPlanner_ErrorsKeepTheirCause(t *testing.T) {
	e := newEnv(t)
	if err := e.planner().RequireCharacter(404); !errors.Is(err, character.ErrNotFound) {
		t.Errorf("RequireCharacter = %v, want wrapping character.ErrNotFound", err)
	}
	if err := e.planner().RequireCharacter(pilot); err != nil {
		t.Errorf("RequireCharacter of a logged-in character = %v", err)
	}
	e.world.fail = map[string]bool{"skills": true, "prices": true, "indices": true}
	ctx := context.Background()
	for name, read := range map[string]func(*build.Planner) error{
		"skills":   func(p *build.Planner) error { _, err := p.Skills(ctx, pilot); return err },
		"builders": func(p *build.Planner) error { _, err := p.Builders(ctx, []int32{pilot}); return err },
		"prices":   func(p *build.Planner) error { _, err := p.AdjustedPrices(ctx); return err },
		"indices": func(p *build.Planner) error {
			_, err := p.CostIndex(ctx, pfqhk, industry.ActManufacturing)
			return err
		},
	} {
		if err := read(e.planner()); !errors.Is(err, errUnread) {
			t.Errorf("%s: err = %v, want wrapping %v", name, err, errUnread)
		}
	}
}

// Every read through a character's client reports one that can't be opened,
// with what it was reading.
func TestReads_ReportUnopenableClients(t *testing.T) {
	e := newEnv(t)
	tatara, err := e.planner().FacilityProfile("Home Tatara")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	calibrate := func(input string) func() error {
		return func() error { _, err := e.run(t, "calibrate_facility_profile", input); return err }
	}
	for name, tc := range map[string]struct {
		read func() error
		want string
	}{
		"skills":           {func() error { _, err := e.planner().Skills(ctx, pilot); return err }, "read skills"},
		"character jobs":   {calibrate(`{"name":"Home Sotiyo","characterId":90000001,"jobId":1}`), "character jobs: "},
		"corporation jobs": {calibrate(`{"name":"Home Sotiyo","characterId":90000001,"corporationId":98000001,"jobId":1}`), "corporation jobs: "},
		"implants": {func() error {
			// The skills are read before the client stops opening.
			e.world.unopened = false
			p := e.planner()
			if _, err := p.Skills(ctx, pilot); err != nil {
				return err
			}
			e.world.unopened = true
			_, _, _, err := p.ReprocessYield(ctx, pilot, tatara, true)
			return err
		}, "implants: "},
	} {
		e.world.unopened = true
		if err := tc.read(); !errors.Is(err, errUnopened) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q wrapping %v", name, err, tc.want, errUnopened)
		}
	}
}
