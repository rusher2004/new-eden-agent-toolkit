package route_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
)

func TestResolvePrefs_NamesToIDsAndOmittedStaysOmitted(t *testing.T) {
	r := route.NewRouting("test", newFixtureSDE(t))
	got, err := r.ResolvePrefs(context.Background(), route.RoutePrefsInput{
		AvoidSystems: []string{"hakonen"}, Midpoints: []string{"NL6V-7"}, AvoidConstellations: []string{"kimotoro"}, AvoidRegions: []string{"VENAL"},
		AvoidAlliances: []int64{1}, PreferAlliances: []int64{2}, AvoidBadStanding: true, MidpointsRequired: true, PreferStationSystems: true,
		AvoidIncursions: true, Optimize: "fatigue", MaxGates: new(int), MaxRecentKills: 3,
	})
	want := config.RoutePrefs{
		AvoidSystems: []int64{hakonen}, Midpoints: []int64{nl6v7}, AvoidConstellations: []int64{20000020}, AvoidRegions: []int64{10000015},
		AvoidAlliances: []int64{1}, PreferAlliances: []int64{2}, AvoidBadStanding: true, MidpointsRequired: true, PreferStationSystems: true,
		AvoidIncursions: true, Optimize: "fatigue", MaxGates: new(int), MaxRecentKills: 3,
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("prefs = %+v, %v, want %+v", got, err, want)
	}
	if got, err := r.ResolvePrefs(context.Background(), route.RoutePrefsInput{}); err != nil || got.MaxGates != nil {
		t.Errorf("no prefs = %+v, %v, want no gate limit", got, err)
	}
}

func TestResolvePrefs_BadInput(t *testing.T) {
	r := route.NewRouting("test", newFixtureSDE(t))
	for want, in := range map[string]route.RoutePrefsInput{
		`optimize must be fuel, jumps or fatigue, not "speed"`:                   {Optimize: "speed"},
		"maxGates must be 0 (no gates) or more, or omitted for no limit, not -2": {MaxGates: new(-2)},
		`unknown system "Nowhere"`:                                               {Midpoints: []string{"Nowhere"}},
		`unknown constellation "Nowhere"`:                                        {AvoidConstellations: []string{"Nowhere"}},
		`unknown region "Nowhere"`:                                               {AvoidRegions: []string{"Nowhere"}},
	} {
		if _, err := r.ResolvePrefs(context.Background(), in); err == nil || err.Error() != want || !errors.Is(err, operation.ErrInvalidInput) {
			t.Errorf("err = %v, want bad input %q", err, want)
		}
	}
}

// Each preference that reads ESI reaches the route: a pinned route through
// NL6V-7 is flagged when a hostile alliance holds it or an incursion is there.
func TestPlanJumpRoute_AvoidsSovereigntyAndIncursions(t *testing.T) {
	flagged := []string{"passes NL6V-7, which your preferences avoid"}
	held := map[int64]int64{nl6v7: 3} // by the alliance the pilot's alliance set to -10
	for _, tc := range []struct {
		name, prefs string
		world       *world
		want        []string
	}{
		{"bad standing", `{"avoidBadStanding":true}`, &world{sov: held}, flagged},
		{"avoided alliance", `{"avoidAlliances":[3]}`, &world{sov: held}, flagged},
		{"another alliance", `{"avoidAlliances":[4]}`, &world{sov: held}, nil},
		{"incursion", `{"avoidIncursions":true}`, &world{incursion: []int64{nl6v7}}, flagged},
		{"incursion not avoided", `{}`, &world{incursion: []int64{nl6v7}}, nil},
		{"avoided system", `{"avoidSystems":["NL6V-7"]}`, &world{}, flagged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := newPlanning(t, tc.world, nil).plan(t, `{`+outbound+`,"route":"JF out","prefs":`+tc.prefs+`}`)
			if got := out.Routes[0].Broken; !slices.Equal(got, tc.want) || len(out.Notes) != 0 {
				t.Errorf("broken preferences = %q, notes %q, want %q and none", got, out.Notes, tc.want)
			}
		})
	}
}

// A contact list that can't be read leaves the hostile alliances of the
// others in place and is reported, so a route never silently ignores one.
func TestBadStandingAlliances_ReportsUnreadLists(t *testing.T) {
	failing := func(call string) *world { return &world{fail: map[string]bool{call: true}} }
	for name, tc := range map[string]struct {
		world   *world
		want    []int64
		wantErr string
	}{
		"all read":           {&world{}, []int64{1, 2, 3}, ""},
		"client won't open":  {failing("open"), nil, "character contacts: no scope"},
		"character unread":   {failing("character contacts"), nil, "character contacts: "},
		"corporation unread": {failing("corporation contacts"), []int64{1, 3}, "corporation contacts: "},
		"alliance unread":    {failing("alliance contacts"), []int64{1, 2}, "alliance contacts: "},
		"affiliation unread": {failing("affiliations"), []int64{1}, "corporation and alliance contacts: "},
		"no affiliation":     {&world{unaffiliate: true}, []int64{1}, "ESI returned no affiliation for character 90000001"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := route.BadStandingAlliances(context.Background(), func(context.Context, int32) (*world, error) { return tc.world, tc.world.err("open") }, tc.world, pilot)
			if ids := slices.Sorted(maps.Keys(got)); !slices.Equal(ids, tc.want) {
				t.Errorf("hostile alliances = %v, want %v", ids, tc.want)
			}
			if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
			if tc.world.fail["open"] {
				return // the route fails on the skills first
			}
			out := newPlanning(t, tc.world, nil).plan(t, `{`+outbound+`,"route":"JF out","prefs":{"avoidBadStanding":true}}`)
			noted := slices.ContainsFunc(out.Notes, func(n string) bool {
				return strings.HasPrefix(n, "couldn't read every contact list, so some bad-standing sovereignty may not be avoided: ") && strings.Contains(n, tc.wantErr)
			})
			if noted != (tc.wantErr != "") {
				t.Errorf("notes = %q, want the unread list noted: %v", out.Notes, tc.wantErr != "")
			}
		})
	}
}
