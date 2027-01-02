package route_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
)

// errUnread is what a world's call fails with when a test makes it unreadable.
var errUnread = errors.New("no scope")

// world is ESI as plan_jump_route reads it, through either kind of client: a
// trained jump freighter pilot in a corporation and an alliance who each have
// a hostile alliance (1, 2 and 3) in their contacts, and isotopes for sale in
// Jita. A call it doesn't fake panics on the nil client.
type world struct {
	*esi.Client
	fail        map[string]bool // calls that fail with errUnread
	unaffiliate bool            // ESI returns no affiliation for the pilot
	sov         map[int64]int64 // system to the alliance that holds it
	incursion   []int64
	kills       map[int64]int64
	skillReads  int
	sovReads    int
	refusal     error             // what a failing call fails with; nil is errUnread
	onCall      func(call string) // called as each call is made
}

func (w *world) err(call string) error {
	if w.onCall != nil {
		w.onCall(call)
	}
	if w.fail[call] {
		if w.refusal != nil {
			return w.refusal
		}
		return errUnread
	}
	return nil
}

func (w *world) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	w.skillReads++
	out := &esiapi.CharactersSkills{}
	for id, lvl := range map[int64]int64{21611: 5, 21610: 5, 29029: 4} {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: lvl, TrainedSkillLevel: lvl})
	}
	return out, w.err("skills")
}

func (w *world) CharacterContacts(context.Context, int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdContactsGetInner{{ContactId: 1, ContactType: "alliance", Standing: -5},
		{ContactId: 8, ContactType: "alliance", Standing: 5}, {ContactId: 9, ContactType: "corporation", Standing: -10}}, 1, w.err("character contacts")
}

func (w *world) CorporationContacts(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdContactsGetInner{{ContactId: 2, ContactType: "alliance", Standing: -10}}, 1, w.err("corporation contacts")
}

func (w *world) AllianceContacts(context.Context, int64, int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
	return []esiapi.AlliancesAllianceIdContactsGetInner{{ContactId: 3, ContactType: "alliance", Standing: -10}}, 1, w.err("alliance contacts")
}

func (w *world) CharacterAffiliations(context.Context, []int64) ([]esiapi.CharactersAffiliationPostInner, error) {
	if w.unaffiliate {
		return nil, nil
	}
	alliance := int64(500)
	return []esiapi.CharactersAffiliationPostInner{{CharacterId: int64(pilot), CorporationId: 98, AllianceId: &alliance}}, w.err("affiliations")
}

func (w *world) SovereigntySystems(context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error) {
	w.sovReads++
	var out []esiapi.SovereigntySystemsSolarsystem
	for system, alliance := range w.sov {
		out = append(out, esiapi.SovereigntySystemsSolarsystem{SolarSystemId: system, Claim: esiapi.SovereigntySystemsSolarsystemClaim{
			Alliance: &esiapi.Alliance{Alliance: &esiapi.SovereigntySystemsAlliance{AllianceId: alliance}}}})
	}
	return out, w.err("sovereignty")
}

func (w *world) Incursions(context.Context) ([]esiapi.IncursionsGetInner, error) {
	return []esiapi.IncursionsGetInner{{InfestedSolarSystems: w.incursion}}, w.err("incursions")
}

func (w *world) UniverseSystemKills(context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	var out []esiapi.UniverseSystemKillsGetInner
	for id, n := range w.kills {
		out = append(out, esiapi.UniverseSystemKillsGetInner{SystemId: id, ShipKills: n})
	}
	return out, w.err("kills")
}

func (w *world) MarketOrders(_ context.Context, _ int64, _ string, typeID int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	return []esiapi.MarketsRegionIdOrdersGetInner{{TypeId: typeID, Price: 590, VolumeRemain: 1e9, LocationId: 60003760}}, 1, w.err("orders")
}

// planning is plan_jump_route over a config with a Nomad's haul profile, a
// saved route each way and an Astrahus in NL6V-7.
type planning struct {
	svc    *route.Service
	world  *world
	sde    *fixtureSDE
	opened []int32
}

// edit changes the saved config before it is stored; nil leaves it.
func newPlanning(t *testing.T, w *world, edit func(*config.Config)) *planning {
	t.Helper()
	cfg := config.Config{
		Characters: []config.Character{{ID: pilot, Name: "Test Pilot"}},
		Structures: []config.Structure{
			{ID: 1049000000001, Name: "NL6V-7 Astrahus", Kind: config.StructureUpwell, System: &config.NamedID{ID: nl6v7, Name: "NL6V-7"}, Type: &config.NamedID{ID: 35832, Name: "Astrahus"}},
			{ID: 1049000000002, Name: "Nobody knows where", Kind: config.StructureUpwell},
		},
		HaulProfiles: []config.HaulProfile{{Name: "JF", ShipTypeID: 28846, PilotID: int64(pilot), HoldM3: 158400}},
		Routes: []config.Route{
			{Name: "JF out", Waypoints: []config.RouteWaypoint{{ID: jita}, {ID: hakonen}, {ID: nl6v7}, {ID: pfqhk}}},
			{Name: "JF back", Waypoints: []config.RouteWaypoint{{ID: pfqhk}, {ID: nl6v7}, {ID: hakonen}, {ID: jita}}},
		},
	}
	if edit != nil {
		edit(&cfg)
	}
	p := &planning{world: w, sde: newFixtureSDE(t)}
	p.svc = route.New(func(_ context.Context, id int32) (*world, error) {
		p.opened = append(p.opened, id)
		return w, w.err("open")
	}, func() *fakeESI { return &fakeESI{world: w} }, newConfig(t, cfg), fakeNames{}, p.sde, "test")
	return p
}

// plan runs plan_jump_route and decodes its answer.
func (p *planning) plan(t *testing.T, input string) route.PlanJumpRouteOutput {
	t.Helper()
	got, err := run(t, p.svc, "plan_jump_route", input)
	if err != nil {
		t.Fatalf("%s: %v", input, err)
	}
	var out route.PlanJumpRouteOutput
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Routes) == 0 || len(out.Checks) != len(out.Routes) {
		t.Fatalf("%d routes and %d checks, want some, one check each", len(out.Routes), len(out.Checks))
	}
	return out
}

const outbound = `"haulProfile":"jf","from":"Jita","to":"PF-QHK"`

func TestPlanJumpRoute_PinsFullOutputOfASavedRoute(t *testing.T) {
	p := newPlanning(t, &world{}, nil)
	got, err := run(t, p.svc, "plan_jump_route", `{`+outbound+`,"route":"jf OUT"}`)
	if err != nil {
		t.Fatal(err)
	}
	if rounded(t, got) != wantSavedRoute {
		t.Errorf("result = %s\nwant %s", got, wantSavedRoute)
	}
	// The same systems as waypoints are the same route.
	again, err := run(t, p.svc, "plan_jump_route", `{`+outbound+`,"waypoints":["Jita","Hakonen","NL6V-7","PF-QHK"]}`)
	if err != nil || again != got {
		t.Errorf("as waypoints = %s, %v, want the same answer", again, err)
	}
	// Nothing one run read is kept for the next.
	if p.world.skillReads != 2 || !slices.Equal(p.opened, []int32{pilot, pilot}) || p.sde.systemReads != 4 {
		t.Errorf("two runs read skills %d times, opened %v and read the systems %d times, want 2, the pilot twice and 4 (names and graph, each run)", p.world.skillReads, p.opened, p.sde.systemReads)
	}
	// No preference needs the sovereignty map, so it is never read.
	if p.world.sovReads != 0 {
		t.Errorf("sovereignty read %d times, want none", p.world.sovReads)
	}
}

// A search ranks routes instead of costing the one given.
func TestPlanJumpRoute_Searches(t *testing.T) {
	out := newPlanning(t, &world{}, nil).plan(t, `{`+outbound+`}`)
	if r := out.Routes[0]; r.Label == "Your route" || r.Systems[0] != jita || r.Systems[len(r.Systems)-1] != pfqhk || len(r.Links) == 0 {
		t.Errorf("route = %+v, want one found from Jita to PF-QHK", r)
	}
}

// maxGates left out is no limit, and 0 is no gates: the way back takes the
// gate into Jita, which only a limit flags. The same holds for a limit saved
// with the profile, which the call's own prefs replace.
func TestPlanJumpRoute_MaxGatesOmittedIsNotZero(t *testing.T) {
	const back = `"haulProfile":"JF","from":"PF-QHK","to":"Jita","route":"JF back"`
	tooMany := []string{"takes 1 gates, more than your limit of 0"}
	noGates := func(cfg *config.Config) { cfg.HaulProfiles[0].Prefs.MaxGates = new(int) }
	for _, tc := range []struct {
		name, in string
		edit     func(*config.Config)
		want     []string
	}{
		{"no prefs", `{` + back + `}`, nil, nil},
		{"prefs without maxGates", `{` + back + `,"prefs":{"optimize":"jumps"}}`, nil, nil},
		{"maxGates 0", `{` + back + `,"prefs":{"maxGates":0}}`, nil, tooMany},
		{"maxGates 1", `{` + back + `,"prefs":{"maxGates":1}}`, nil, nil},
		{"saved 0", `{` + back + `}`, noGates, tooMany},
		{"saved 0, overridden", `{` + back + `,"prefs":{}}`, noGates, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPlanning(t, &world{}, tc.edit).plan(t, tc.in).Routes[0]
			if r.Gates != 1 || !slices.Equal(r.Broken, tc.want) {
				t.Errorf("gates = %d, broken preferences = %q, want 1 and %q", r.Gates, r.Broken, tc.want)
			}
		})
	}
}

// A fuel price that can't be read is a note, not a failure.
func TestPlanJumpRoute_UnreadPriceAndKillsAreNotes(t *testing.T) {
	out := newPlanning(t, &world{fail: map[string]bool{"orders": true, "kills": true}}, nil).plan(t, `{`+outbound+`,"route":"JF out"}`)
	want := []string{"recent kills unavailable: no scope", "fuel price unavailable: sell orders for type 17889: page 1: no scope"}
	if out.FuelPrice != 0 || !slices.Equal(out.Notes, want) {
		t.Errorf("price %v, notes %q, want none and %q", out.FuelPrice, out.Notes, want)
	}
}

func TestPlanJumpRoute_Errors(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
		bad            bool // the caller's input
		world          *world
		edit           func(*config.Config)
	}{
		{"unknown profile", `{"haulProfile":"Nope","from":"Jita","to":"PF-QHK"}`, `no haul profile named "Nope"`, true, &world{}, nil},
		{"unknown origin", `{"haulProfile":"JF","from":"Nowhere","to":"PF-QHK"}`, `unknown system "Nowhere"`, true, &world{}, nil},
		{"unknown waypoint", `{` + outbound + `,"waypoints":["Jita","Nowhere"]}`, `unknown system "Nowhere"`, true, &world{}, nil},
		{"waypoints and route", `{` + outbound + `,"waypoints":["Jita","PF-QHK"],"route":"JF out"}`, "plan jump route: give waypoints or route, not both", true, &world{}, nil},
		{"unknown route", `{` + outbound + `,"route":"Nope"}`, `no saved route named "Nope"`, true, &world{}, nil},
		{"bad prefs", `{` + outbound + `,"prefs":{"maxGates":-1}}`, "maxGates must be 0 (no gates) or more, or omitted for no limit, not -1", true, &world{}, nil},
		{"pilot not logged in", `{` + outbound + `}`, "character 90000001: " + character.ErrNotFound.Error(), false, &world{}, func(c *config.Config) { c.Characters = nil }},
		{"client won't open", `{` + outbound + `}`, "read skills: no scope", false, &world{fail: map[string]bool{"open": true}}, nil},
		{"skills unread", `{` + outbound + `}`, "skills of 90000001: no scope", false, &world{fail: map[string]bool{"skills": true}}, nil},
		{"sovereignty unread", `{` + outbound + `,"prefs":{"avoidAlliances":[1]}}`, "sovereignty map: no scope", false, &world{fail: map[string]bool{"sovereignty": true}}, nil},
		{"incursions unread", `{` + outbound + `,"prefs":{"avoidIncursions":true}}`, "incursions: no scope", false, &world{fail: map[string]bool{"incursions": true}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPlanning(t, tc.world, tc.edit)
			_, err := run(t, p.svc, "plan_jump_route", tc.in)
			if err == nil || err.Error() != tc.want || errors.Is(err, operation.ErrInvalidInput) != tc.bad {
				t.Errorf("err = %v (bad input %v), want %q (%v)", err, errors.Is(err, operation.ErrInvalidInput), tc.want, tc.bad)
			}
			if tc.bad && len(p.opened) != 0 {
				t.Errorf("opened clients for %v before finding the input wrong", p.opened)
			}
		})
	}
}

func TestPinnedRoute_OnlyWhenItRunsTheWayAsked(t *testing.T) {
	saved := []int64{jita, hakonen, pfqhk}
	if got := route.PinnedRoute(saved, jita, pfqhk); !slices.Equal(got, saved) {
		t.Errorf("same ends = %v, want the route", got)
	}
	for name, got := range map[string][]int64{
		"reversed": route.PinnedRoute(saved, pfqhk, jita), "other end": route.PinnedRoute(saved, jita, nl6v7),
		"one system": route.PinnedRoute([]int64{jita}, jita, jita), "none": route.PinnedRoute(nil, jita, pfqhk),
	} {
		if got != nil {
			t.Errorf("%s = %v, want nil so a route is searched", name, got)
		}
	}
}

// longFraction matches a number with more than six decimals, whose last
// digits depend on whether the processor fuses multiply and add.
var longFraction = regexp.MustCompile(`\d+\.\d{7,}`)

// rounded is JSON with its long fractions cut to six decimals.
func rounded(t *testing.T, data string) string {
	t.Helper()
	return longFraction.ReplaceAllStringFunc(data, func(s string) string {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return strconv.FormatFloat(f, 'f', 6, 64)
	})
}

// wantSavedRoute is JF out costed for the Nomad, whose 59,025 isotopes are
// dotlan's figure to the unit: each leg's security and distance, the dotlan
// link, and the checks (nowhere to dock in Hakonen or PF-QHK, the saved
// Astrahus in NL6V-7, and the fuel fitting the bay).
const wantSavedRoute = `{"checks":[{"fuel":{"fitsInFuelBay":true,"fuelBayM3":12000,"fuelBayUnits":400000,"routeFuel":59025},"landings":[{"cynoTypes":["standard","industrial"],"leg":1,"noDock":true,"security":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"system":"Hakonen"},{"cynoTypes":["standard","industrial"],"dockAt":["NL6V-7 Astrahus"],"leg":2,"lighterGatesFromPreviousLanding":-1,"security":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"system":"NL6V-7"},{"cynoTypes":["standard","industrial"],"leg":3,"lighterGatesFromPreviousLanding":-1,"noDock":true,"security":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402},"system":"PF-QHK"}]}],` +
	`"cynoTypes":["standard","industrial"],"dotlanSuggestion":{"label":"dotlan's own route with your avoid list","url":"https://evemaps.dotlan.net/jump/Nomad,554/Jita:PF-QHK"},"fuelName":"Hydrogen Isotopes","fuelPerLy":2460,"fuelPrice":590,"rangeLy":10,` +
	`"routes":[{"dotlanLinks":[{"label":"Jumps: Jita → PF-QHK","url":"https://evemaps.dotlan.net/jump/Nomad,554/Jita:Hakonen:NL6V-7:PF-QHK"}],"fatigueMinutes":48.719372,"fuel":59025,"gates":0,"highsecGates":0,"jumps":3,"label":"Your route",` +
	`"legs":[` +
	`{"From":30000142,"FromName":"Jita","Kind":"jump","To":30001448,"ToName":"Hakonen","cooldownMinutes":1.710014,"fatigueAfterMinutes":17.100136,"fromSecurity":{"band":"highsec","color":"#399AEB","display":"0.9","status":0.945913},"fuel":17466,"ly":7.100136,"toSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379}},` +
	`{"From":30001448,"FromName":"Hakonen","Kind":"jump","To":30000855,"ToName":"NL6V-7","cooldownMinutes":1.713182,"fatigueAfterMinutes":26.366075,"fromSecurity":{"band":"lowsec","color":"#CE440F","display":"0.3","status":0.296379},"fuel":17544,"ly":7.131817,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748}},` +
	`{"From":30000855,"FromName":"NL6V-7","Kind":"jump","To":30001324,"ToName":"PF-QHK","cooldownMinutes":2.465289,"fatigueAfterMinutes":48.719372,"fromSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.3","status":-0.255748},"fuel":24015,"ly":9.762131,"toSecurity":{"band":"nullsec","color":"#8D3163","display":"-0.1","status":-0.134402}}],"ly":23.994084,"systems":[30000142,30001448,30000855,30001324]}],"ship":"Nomad"}`

// cliNames words operations as a command line would.
type cliNames struct{}

func (cliNames) Op(name string) string        { return "neat " + name }
func (cliNames) Input(_, field string) string { return "--" + field }

// A note about a scope not granted names the adapter's own command, every time
// when several lists need it.
func TestPlanJumpRoute_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	ctx := operation.WithNames(context.Background(), cliNames{})
	for name, tc := range map[string]struct {
		fail []string
		want int
	}{
		"fuel price":        {[]string{"orders"}, 1},
		"own contacts":      {[]string{"character contacts"}, 1},
		"two contact lists": {[]string{"corporation contacts", "alliance contacts"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			w := &world{fail: map[string]bool{}, refusal: &esi.MissingScopeError{CharacterID: pilot, Scope: "esi-characters.read_contacts.v1", Group: "contacts"}}
			for _, call := range tc.fail {
				w.fail[call] = true
			}
			got, err := runWith(t, ctx, newPlanning(t, w, nil).svc, "plan_jump_route", `{`+outbound+`,"route":"JF out","prefs":{"avoidBadStanding":true}}`)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(got, "call neat add_character") != tc.want || strings.Contains(got, "call add_character") {
				t.Errorf("result = %s, want the adapter's command named %d times", got, tc.want)
			}
		})
	}
}

// Interrupted while pricing fuel, the last read, it fails instead of returning
// a route with no price.
func TestPlanJumpRoute_CancelledIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &world{fail: map[string]bool{"orders": true}, onCall: func(call string) {
		if call == "orders" {
			cancel()
		}
	}}
	if got, err := runWith(t, ctx, newPlanning(t, w, nil).svc, "plan_jump_route", `{`+outbound+`,"route":"JF out"}`); !errors.Is(err, context.Canceled) {
		t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
	}
}
