package logistics_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/logistics"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

const (
	reconPilot   int32 = 101
	carrierPilot int32 = 102
	thirdPilot   int32 = 103

	jitaStation int64 = 60003760
	noBay       int64 = 1049345291823 // saved with no clone bay
	unknownBay  int64 = 1049345291824 // not saved
)

// at is what the clock says in these tests.
var at = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

// world is ESI as the overview and the capabilities read it. A call it
// doesn't fake panics on the nil client.
type world struct {
	*esi.Client
	unopened map[int32]bool                                    // characters whose client can't be opened
	refused  map[string]bool                                   // calls that fail, such as "clones 102"
	skills   map[int32]map[int64]int64                         // character to skill levels; none is refused
	docked   map[int32]int64                                   // character to station or structure; none is in space
	system   int64                                             // where everyone is; 0 is Jita
	shipType int64                                             // what everyone flies; 0 is a Falcon
	online   map[int32][]*esi.CharacterOnlineStatus            // what each read answers; a read past the last is refused, and a character not listed is offline
	clones   map[int32]*esiapi.CharactersCharacterIdClonesGet  // a character not listed has none
	fatigue  map[int32]*esiapi.CharactersCharacterIdFatigueGet // a character not listed has none
	onRead   func(call string, id int32)                       // called at the start of each read
	mu       sync.Mutex
	onlines  map[int32]int // online reads so far
	opened   []int32
	refusal  error // what a refused read fails with; nil is errScope
}

var errScope = errors.New("missing scope")

// member is w read as one character.
type member struct {
	*world
	id int32
}

func (w *world) open(_ context.Context, id int32) (member, error) {
	w.opened = append(w.opened, id)
	if w.unopened[id] {
		return member{}, errors.New("no refresh token")
	}
	return member{w, id}, nil
}

func (m member) read(call string) error {
	if m.onRead != nil {
		m.onRead(call, m.id)
	}
	if m.refused[fmt.Sprintf("%s %d", call, m.id)] {
		if m.refusal != nil {
			return m.refusal
		}
		return errScope
	}
	return nil
}

func (m member) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	if err := m.read("skills"); err != nil {
		return nil, err
	}
	levels, ok := m.skills[m.id]
	if !ok {
		return nil, errScope
	}
	out := &esiapi.CharactersSkills{}
	for id, l := range levels {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: l, TrainedSkillLevel: l})
	}
	return out, nil
}

func (m member) CharacterLocation(context.Context) (*esiapi.CharactersLocation, error) {
	if err := m.read("location"); err != nil {
		return nil, err
	}
	loc := &esiapi.CharactersLocation{SolarSystemId: 30000142}
	if m.system != 0 {
		loc.SolarSystemId = m.system
	}
	if id, ok := m.docked[m.id]; ok && id < 1e9 {
		loc.StationId = &id
	} else if ok {
		loc.StructureId = &id
	}
	return loc, nil
}

func (m member) CharacterShip(context.Context) (*esiapi.CharactersShip, error) {
	if err := m.read("ship"); err != nil {
		return nil, err
	}
	s := &esiapi.CharactersShip{ShipItemId: 1000 + int64(m.id), ShipName: "Cyno Falcon", ShipTypeId: 11957}
	if m.shipType != 0 {
		s.ShipTypeId = m.shipType
	}
	return s, nil
}

func (m member) CharacterOnline(context.Context) (*esi.CharacterOnlineStatus, error) {
	if err := m.read("online"); err != nil {
		return nil, err
	}
	answers, ok := m.online[m.id]
	if !ok {
		return &esi.CharacterOnlineStatus{}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.onlines == nil {
		m.world.onlines = map[int32]int{}
	}
	n := m.onlines[m.id]
	m.onlines[m.id]++
	if n >= len(answers) {
		return nil, errors.New("ESI unavailable")
	}
	return answers[n], nil
}

func (m member) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	if err := m.read("clones"); err != nil {
		return nil, err
	}
	if c, ok := m.clones[m.id]; ok {
		return c, nil
	}
	return &esiapi.CharactersCharacterIdClonesGet{}, nil
}

func (m member) CharacterFatigue(context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
	if err := m.read("fatigue"); err != nil {
		return nil, err
	}
	if f, ok := m.fatigue[m.id]; ok {
		return f, nil
	}
	return &esiapi.CharactersCharacterIdFatigueGet{}, nil
}

// jumpClonesAt is a character's clones with a jump clone at each location.
func jumpClonesAt(last *time.Time, locations ...int64) *esiapi.CharactersCharacterIdClonesGet {
	out := &esiapi.CharactersCharacterIdClonesGet{LastCloneJumpDate: last}
	for i, l := range locations {
		out.JumpClones = append(out.JumpClones, esiapi.CharactersCharacterIdClonesGetJumpClonesInner{JumpCloneId: int64(i), LocationId: l, LocationType: "station"})
	}
	return out
}

// fixtureSDE is the shared fixture, counting the reads of basic type data.
type fixtureSDE struct {
	*sde.Store
	basicsReads int
	failGroups  func(groupIDs []int64) error
	failAttrs   map[int64]error
	failEffect  error
}

func (f *fixtureSDE) TypeBasics(ctx context.Context, ua string, ids []int64) (map[int64]sde.TypeBasic, error) {
	f.basicsReads++
	return f.Store.TypeBasics(ctx, ua, ids)
}

func (f *fixtureSDE) PublishedTypesInGroups(ctx context.Context, ua string, groupIDs []int64) ([]sde.TypeBasic, error) {
	if f.failGroups != nil {
		if err := f.failGroups(groupIDs); err != nil {
			return nil, err
		}
	}
	return f.Store.PublishedTypesInGroups(ctx, ua, groupIDs)
}

func (f *fixtureSDE) PublishedTypesWithEffect(ctx context.Context, ua, effect string) ([]sde.TypeBasic, error) {
	if f.failEffect != nil {
		return nil, f.failEffect
	}
	return f.Store.PublishedTypesWithEffect(ctx, ua, effect)
}

func (f *fixtureSDE) TypeAttributes(ctx context.Context, ua string, id int64) (map[int64]float64, error) {
	if err := f.failAttrs[id]; err != nil {
		return nil, err
	}
	return f.Store.TypeAttributes(ctx, ua, id)
}

// savedConfig is a real config store in a temp directory; loadErr fails Load.
type savedConfig struct {
	*config.Store
	loadErr error
}

func (s *savedConfig) Load() (config.Config, error) {
	if s.loadErr != nil {
		return config.Config{}, s.loadErr
	}
	return s.Store.Load()
}

// planEnv is the logistics operations over a world, the fixture SDE and a
// saved config. Its sleep fails the test, unless the test sets another; nil is
// the real one.
type planEnv struct {
	world *world
	sde   *fixtureSDE
	store *savedConfig
	sleep func(context.Context, time.Duration) error
}

// newPlanEnv logs in the recon and carrier pilots, on accounts of their own;
// edit changes the config before it is saved, and nil leaves it.
func newPlanEnv(t *testing.T, w *world, edit func(*config.Config)) *planEnv {
	t.Helper()
	cfg := config.Config{Characters: []config.Character{
		{ID: reconPilot, Name: "Recon Pilot", Account: "Main"},
		{ID: carrierPilot, Name: "Carrier Pilot", Account: "Alt"},
	}}
	if edit != nil {
		edit(&cfg)
	}
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return &planEnv{world: w, store: &savedConfig{Store: store},
		sde: &fixtureSDE{Store: sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"))},
		sleep: func(_ context.Context, d time.Duration) error {
			t.Errorf("waited %v", d)
			return nil
		}}
}

// run runs one operation the way an adapter does: decode the JSON input, run,
// encode the output.
func (e *planEnv) run(t *testing.T, ctx context.Context, tool, input string) (string, error) {
	t.Helper()
	opts := []logistics.Option{logistics.WithClock(func() time.Time { return at })}
	if e.sleep != nil {
		opts = append(opts, logistics.WithSleep(e.sleep))
	}
	svc := logistics.New(e.world.open, e.store, fakeNames{}, fakeNames{}, universe.NewNamer(e.sde, "test"), e.sde,
		func() *route.Routing { return route.NewRouting("test", e.sde) }, "test", opts...)
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("decoding %s: %v", input, err)
		}
		out, err := op.Run(ctx, in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("encoding output: %v", err)
		}
		return string(raw), nil
	}
	t.Fatalf("no operation %s", tool)
	return "", nil
}

// planned runs an operation that must succeed and decodes its output.
func planned[Out any](t *testing.T, e *planEnv, tool, input string) Out {
	t.Helper()
	raw, err := e.run(t, context.Background(), tool, input)
	if err != nil {
		t.Fatalf("%s %s: %v", tool, input, err)
	}
	var out Out
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return out
}

func overview(t *testing.T, e *planEnv, input string) logistics.GetLogisticsOverviewOutput {
	t.Helper()
	return planned[logistics.GetLogisticsOverviewOutput](t, e, "get_logistics_overview", input)
}

// trainedFor gives exactly the skills the listed types require, read from the
// fixture, plus extra.
func trainedFor(t *testing.T, extra map[int64]int64, typeIDs ...int64) map[int64]int64 {
	t.Helper()
	store := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"))
	levels := map[int64]int64{}
	for _, id := range typeIDs {
		attrs, err := store.TypeAttributes(context.Background(), "test", id)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range ship.RequiredSkills(attrs) {
			levels[r.SkillID] = max(levels[r.SkillID], int64(r.Level))
		}
	}
	maps.Copy(levels, extra)
	return levels
}

// reconSkills fly a Falcon and light a standard cyno at level IV.
func reconSkills(t *testing.T) map[int64]int64 {
	return trainedFor(t, map[int64]int64{21603: 4}, 11957, 21096)
}

// loggedIn is an online status with a login that long ago; 0 is unknown.
func loggedIn(ago time.Duration) *esi.CharacterOnlineStatus {
	s := &esi.CharacterOnlineStatus{Online: true}
	if ago != 0 {
		last := at.Add(-ago)
		s.LastLogin = &last
	}
	return s
}

// sharedAccount labels both pilots Main.
func sharedAccount(c *config.Config) { c.Characters[1].Account = "Main" }

// The whole result for a docked recon pilot who can light a cyno and a
// carrier pilot whose location and skills are refused, both online and
// labelled alike. Logins older than ESI's cache window need no re-check.
//
// Expected values come from the mcp/ handler this operation was moved from,
// keys sorted.
const wantOverview = `{"accounts":[{"account":"Main","characters":["Recon Pilot","Carrier Pilot"]}],"characters":[{"abilities":["standard cyno: Falcon"],"account":"Main","characterId":101,"characterName":"Recon Pilot","clones":{"cooldownReady":true,"jumpClonesAt":["Jita IV - Moon 4 - Caldari Navy Assembly Plant"],"jumpFromHere":{"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","reason":"a logged-in character has a jump clone here, so it has a clone bay","status":"yes"},"readyNow":true},"fatigue":{"expiresAt":"2026-11-20T13:00:00Z","fatigued":true,"lastJump":"2026-11-19T20:00:00Z"},"hulls":[],"location":{"dockedAt":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","dockedAtId":60003760,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita"},"online":true,"ship":{"itemId":1101,"name":"Cyno Falcon","type":"Falcon"}},{"abilities":[],"account":"Main","characterId":102,"characterName":"Carrier Pilot","clones":{"cooldownReady":false,"jumpClonesAt":["Jita IV - Moon 4 - Caldari Navy Assembly Plant","structure 1049345291824"],"nextCloneJump":"2026-11-20T20:00:00Z","readyNow":false},"fatigue":{"fatigued":false},"hulls":[],"online":true,"ship":{"itemId":1102,"name":"Cyno Falcon","type":"Falcon"},"unread":["location: missing scope","skills (so abilities and hulls are left out, and the clone cooldown assumes untrained Infomorph Synchronizing): missing scope"]}],"conflicts":["Carrier Pilot and Recon Pilot are all labelled \"Main\" but are online at the same time, so they aren't all on one account. Ask the user which account each is on and fix the labels with update_character_details."]}`

func TestOverview_PinsFullOutput(t *testing.T) {
	expires, last := at.Add(time.Hour), at.Add(-16*time.Hour)
	w := &world{
		skills:  map[int32]map[int64]int64{reconPilot: reconSkills(t)},
		refused: map[string]bool{"location 102": true},
		docked:  map[int32]int64{reconPilot: jitaStation},
		online:  map[int32][]*esi.CharacterOnlineStatus{reconPilot: {loggedIn(time.Hour)}, carrierPilot: {loggedIn(time.Hour)}},
		clones:  map[int32]*esiapi.CharactersCharacterIdClonesGet{reconPilot: jumpClonesAt(nil, jitaStation), carrierPilot: jumpClonesAt(&last, jitaStation, unknownBay)},
		fatigue: map[int32]*esiapi.CharactersCharacterIdFatigueGet{reconPilot: {JumpFatigueExpireDate: &expires, LastJumpDate: &last}},
	}
	got, err := newPlanEnv(t, w, sharedAccount).run(t, context.Background(), "get_logistics_overview", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != wantOverview {
		t.Errorf("result = %s\nwant %s", got, wantOverview)
	}
}

// Each of the six reads that ESI refuses is named in unread and its part left
// out, with every other part still there.
func TestOverview_UnreadNamesEachRefusedPart(t *testing.T) {
	for _, tc := range []struct {
		call, want string
		absent     string // the field left out
	}{
		{"online", "online status: missing scope", "online"},
		{"location", "location: missing scope", "location"},
		{"ship", "ship: missing scope", "ship"},
		{"skills", "skills (so abilities and hulls are left out, and the clone cooldown assumes untrained Infomorph Synchronizing): missing scope", "abilities"},
		{"clones", "clones: missing scope", "clones"},
		{"fatigue", "jump fatigue: missing scope", "fatigue"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			w := &world{skills: map[int32]map[int64]int64{reconPilot: reconSkills(t)}, refused: map[string]bool{tc.call + " 101": true}}
			c := overview(t, newPlanEnv(t, w, nil), `{"characterIds":[101]}`).Characters[0]
			if !slices.Equal(c.Unread, []string{tc.want}) {
				t.Errorf("unread = %q, want only %q", c.Unread, tc.want)
			}
			have := map[string]bool{"online": c.Online != nil, "location": c.Location != nil, "ship": c.Ship != nil,
				"abilities": len(c.Abilities) > 0, "clones": c.Clones != nil, "fatigue": c.Fatigue != nil}
			for part, ok := range have {
				if ok == (part == tc.absent) {
					t.Errorf("%s present = %v, want only %s left out: %+v", part, ok, tc.absent, c)
				}
			}
		})
	}
}

// A system and a ship type the static data lacks keep their IDs.
func TestOverview_UnknownSystemAndShipKeepTheirIDs(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}}, system: 31999999, shipType: 999999}
	c := overview(t, newPlanEnv(t, w, nil), `{"characterIds":[101]}`).Characters[0]
	if c.Location == nil || c.Location.System != "system 31999999" || c.Location.SecurityDisplay != "" || len(c.Unread) != 1 || !strings.HasPrefix(c.Unread[0], "location's system: ") {
		t.Errorf("location = %+v, unread %q, want the system's ID and the lookup in unread", c.Location, c.Unread)
	}
	if c.Ship == nil || c.Ship.Type != "type 999999" {
		t.Errorf("ship = %+v, want type 999999", c.Ship)
	}
}

// A character's six ESI reads run together: none returns until all have
// started.
func TestOverview_ReadsRunInParallel(t *testing.T) {
	var started sync.WaitGroup
	started.Add(6)
	all := make(chan struct{})
	go func() { started.Wait(); close(all) }()
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}}, onRead: func(call string, id int32) {
		if id != reconPilot {
			return
		}
		started.Done()
		select {
		case <-all:
		case <-time.After(10 * time.Second):
			t.Errorf("%s waited for the other reads to start, which never did", call)
		}
	}}
	overview(t, newPlanEnv(t, w, nil), `{"characterIds":[101]}`)
}

// A character whose ESI client can't be opened is reported unread once, with
// the reason, rather than failing the whole overview or repeating the error
// for every part.
func TestOverview_UnopenableClientLeavesEveryPartUnread(t *testing.T) {
	w := &world{unopened: map[int32]bool{reconPilot: true, carrierPilot: true}}
	out := overview(t, newPlanEnv(t, w, nil), `{"characterIds":[101]}`)
	if len(out.Characters) != 1 {
		t.Fatalf("characters = %+v, want one", out.Characters)
	}
	c := out.Characters[0]
	if !slices.Equal(c.Unread, []string{"everything (the ESI client couldn't be opened): no refresh token"}) || c.Location != nil || c.Ship != nil || c.Online != nil || c.Clones != nil || c.Fatigue != nil {
		t.Errorf("character = %+v, want one unread entry and no part", c)
	}
	want := []string{"couldn't read Carrier Pilot's jump clones, so clone bays they'd prove aren't counted: open ESI client to read clones of character 102: no refresh token"}
	if !slices.Equal(out.Warnings, want) {
		t.Errorf("warnings = %q, want %q", out.Warnings, want)
	}
}

// Labels the game contradicts: two characters on one account online at once.
// A login within ESI's cache window is checked again once the cache expires.
func TestOverview_OnlineConflicts(t *testing.T) {
	const (
		window   = 65 * time.Second
		conflict = `Carrier Pilot and Recon Pilot are all labelled "Main" but are online at the same time, so they aren't all on one account. Ask the user which account each is on and fix the labels with update_character_details.`
		refused  = "couldn't re-check Recon Pilot's online status, so an account conflict involving them may be missed: ESI unavailable"
	)
	on, off := &esi.CharacterOnlineStatus{Online: true}, &esi.CharacterOnlineStatus{}
	old, recent, unknown := loggedIn(10*time.Minute), loggedIn(20*time.Second), loggedIn(0)
	for _, tc := range []struct {
		name           string
		recon, carrier []*esi.CharacterOnlineStatus // first read, then the re-check; no second is refused
		wantWait       time.Duration
		want           []string
		wantWarnings   []string
	}{
		{"old logins stand without a re-check", []*esi.CharacterOnlineStatus{old}, []*esi.CharacterOnlineStatus{old}, 0, []string{conflict}, nil},
		{"a login exactly the window ago stands", []*esi.CharacterOnlineStatus{old}, []*esi.CharacterOnlineStatus{loggedIn(window)}, 0, []string{conflict}, nil},
		{"recent switch cleared by the re-check", []*esi.CharacterOnlineStatus{old, off}, []*esi.CharacterOnlineStatus{recent, on}, window - 20*time.Second, nil, nil},
		{"recent login still online together", []*esi.CharacterOnlineStatus{old, on}, []*esi.CharacterOnlineStatus{recent, on}, window - 20*time.Second, []string{conflict}, nil},
		{"unknown login time waits the full window", []*esi.CharacterOnlineStatus{unknown, on}, []*esi.CharacterOnlineStatus{old, on}, window, []string{conflict}, nil},
		{"a login after the clock waits no longer than the window", []*esi.CharacterOnlineStatus{old, on}, []*esi.CharacterOnlineStatus{loggedIn(-time.Minute), on}, window, []string{conflict}, nil},
		{"a failed re-check isn't reported", []*esi.CharacterOnlineStatus{recent}, []*esi.CharacterOnlineStatus{recent, on}, window - 20*time.Second, nil, []string{refused}},
		{"one online", []*esi.CharacterOnlineStatus{recent}, []*esi.CharacterOnlineStatus{off}, 0, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}},
				online: map[int32][]*esi.CharacterOnlineStatus{reconPilot: tc.recon, carrierPilot: tc.carrier}}
			e := newPlanEnv(t, w, sharedAccount)
			var waits []time.Duration
			e.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
			out := overview(t, e, `{}`)
			var wantWaits []time.Duration
			if tc.wantWait != 0 {
				wantWaits = []time.Duration{tc.wantWait}
			}
			if !slices.Equal(waits, wantWaits) {
				t.Errorf("waited %v, want %v", waits, wantWaits)
			}
			if !slices.Equal(out.Conflicts, tc.want) || !slices.Equal(out.Warnings, tc.wantWarnings) {
				t.Errorf("conflicts %q warnings %q, want %q and %q", out.Conflicts, out.Warnings, tc.want, tc.wantWarnings)
			}
			if len(out.Accounts) != 1 || !slices.Equal(out.Accounts[0].Characters, []string{"Recon Pilot", "Carrier Pilot"}) {
				t.Errorf("accounts = %+v, want both on Main", out.Accounts)
			}
		})
	}
}

// Characters on different accounts, or whose account is unknown, can be online
// together; an unknown account is a warning.
func TestOverview_OnlyASharedLabelConflicts(t *testing.T) {
	both := map[int32][]*esi.CharacterOnlineStatus{reconPilot: {loggedIn(time.Hour)}, carrierPilot: {loggedIn(time.Hour)}}
	skills := map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}}
	out := overview(t, newPlanEnv(t, &world{skills: skills, online: both}, nil), `{}`)
	if len(out.Conflicts) != 0 || len(out.Warnings) != 0 || len(out.Accounts) != 2 {
		t.Errorf("two accounts: %+v, want no conflict", out)
	}
	out = overview(t, newPlanEnv(t, &world{skills: skills, online: both}, func(c *config.Config) {
		c.Characters[0].Account, c.Characters[1].Account = "", ""
	}), `{}`)
	if len(out.Conflicts) != 0 || len(out.Accounts) != 0 || len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "save it with update_character_details,") {
		t.Errorf("unknown accounts: %+v, want one warning and no conflict", out)
	}
}

// A re-check whose client can't be opened leaves that character out, like any
// failed re-check.
func TestOverview_RecheckWithAnUnopenableClientIsNotReported(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}},
		online: map[int32][]*esi.CharacterOnlineStatus{reconPilot: {loggedIn(20 * time.Second)}, carrierPilot: {loggedIn(20 * time.Second)}}}
	e := newPlanEnv(t, w, sharedAccount)
	e.sleep = func(context.Context, time.Duration) error {
		w.unopened = map[int32]bool{reconPilot: true, carrierPilot: true}
		return nil
	}
	out := overview(t, e, `{}`)
	want := []string{
		"couldn't re-check Recon Pilot's online status, so an account conflict involving them may be missed: open ESI client: no refresh token",
		"couldn't re-check Carrier Pilot's online status, so an account conflict involving them may be missed: open ESI client: no refresh token",
	}
	if len(out.Conflicts) != 0 || !slices.Equal(out.Warnings, want) {
		t.Errorf("conflicts %q warnings %q, want none and %q", out.Conflicts, out.Warnings, want)
	}
}

// Cancelling the call ends the wait at once with the context's error. This is
// the real wait, not a fake: the third pilot's clones are the last read before
// it, and cancel there.
func TestOverview_CancelledWhileWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}},
		online: map[int32][]*esi.CharacterOnlineStatus{reconPilot: {loggedIn(0)}, carrierPilot: {loggedIn(0)}},
		onRead: func(_ string, id int32) {
			if id == thirdPilot {
				cancel()
			}
		}}
	e := newPlanEnv(t, w, func(c *config.Config) {
		sharedAccount(c)
		c.Characters = append(c.Characters, config.Character{ID: thirdPilot, Name: "Third Pilot", Account: "Other"})
	})
	e.sleep = nil
	start := time.Now()
	_, err := e.run(t, ctx, "get_logistics_overview", `{"characterIds":[101,102]}`)
	if !errors.Is(err, context.Canceled) || err.Error() != "wait to re-check online status: context canceled" {
		t.Errorf("err = %v, want the context's error", err)
	}
	if waited := time.Since(start); waited > 30*time.Second {
		t.Errorf("took %v, want the wait cut short", waited)
	}
	if want := []int32{reconPilot, carrierPilot, thirdPilot}; !slices.Equal(w.opened, want) {
		t.Errorf("opened %v, want %v and nobody re-checked", w.opened, want)
	}
}

// The clone part: whether the cooldown has passed and whether a clone jump can
// start where the character is docked, which any logged-in character's jump
// clone proves, asked about or not.
func TestOverview_CloneReadiness(t *testing.T) {
	recent, old := at.Add(-time.Hour), at.Add(-25*time.Hour)
	for _, tc := range []struct {
		name                 string
		docked               int64
		last                 *time.Time
		wantStatus           string
		wantCooldown, wantGo bool
	}{
		{"bay proved by a character not asked about", jitaStation, &old, "yes", true, true},
		{"bay known, still cooling down", jitaStation, &recent, "yes", false, false},
		{"saved with no clone bay", noBay, nil, "no", true, false},
		{"clone bay unknown", unknownBay, nil, "unknown", true, false},
		{"in space", 0, nil, "not_docked", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &world{skills: map[int32]map[int64]int64{reconPilot: {}}, docked: map[int32]int64{},
				clones: map[int32]*esiapi.CharactersCharacterIdClonesGet{reconPilot: jumpClonesAt(tc.last), carrierPilot: jumpClonesAt(nil, jitaStation)}}
			if tc.docked != 0 {
				w.docked[reconPilot] = tc.docked
			}
			out := overview(t, newPlanEnv(t, w, func(c *config.Config) {
				c.UpsertStructure(config.Structure{ID: noBay, Name: "No Bay Fortizar", Kind: config.StructureUpwell, CloneBay: &config.CloneBay{Status: config.CloneBayNo}})
			}), `{"characterIds":[101]}`)
			cl := out.Characters[0].Clones
			if cl == nil || cl.JumpFromHere == nil || cl.JumpFromHere.Status != tc.wantStatus || cl.CooldownReady != tc.wantCooldown || cl.ReadyNow != tc.wantGo {
				t.Errorf("clones = %+v, want status %s, cooldownReady %v, readyNow %v", cl, tc.wantStatus, tc.wantCooldown, tc.wantGo)
			}
			if len(out.Characters) != 1 {
				t.Errorf("characters = %+v, want only the one asked about", out.Characters)
			}
		})
	}
}

// Fatigue that has run out is not fatigue.
func TestOverview_ExpiredFatigue(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}}, fatigue: map[int32]*esiapi.CharactersCharacterIdFatigueGet{reconPilot: {JumpFatigueExpireDate: &at}}}
	if f := overview(t, newPlanEnv(t, w, nil), `{"characterIds":[101]}`).Characters[0].Fatigue; f == nil || f.Fatigued || f.ExpiresAt == nil {
		t.Errorf("fatigue = %+v, want expired now", f)
	}
}

// What the result tells the caller to run next is worded by the adapter.
func TestOverview_HintsAreWordedForTheAdapter(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}}, docked: map[int32]int64{reconPilot: unknownBay},
		online: map[int32][]*esi.CharacterOnlineStatus{reconPilot: {loggedIn(time.Hour)}, carrierPilot: {loggedIn(time.Hour)}}}
	got, err := newPlanEnv(t, w, sharedAccount).run(t, operation.WithNames(context.Background(), cliNames{}), "get_logistics_overview", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fix the labels with neat update_character_details.", "save the answer with neat save_structure"} {
		if !strings.Contains(got, want) {
			t.Errorf("result lacks %q: %s", want, got)
		}
	}
}

func TestOverview_Errors(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range planFailures(boom) {
		t.Run(tc.name, func(t *testing.T) {
			e := newPlanEnv(t, &world{}, nil)
			tc.breakIt(e)
			_, err := e.run(t, context.Background(), "get_logistics_overview", tc.in)
			if !errors.Is(err, tc.is) || err.Error() != tc.overview {
				t.Errorf("err = %v, want %q", err, tc.overview)
			}
			if len(e.world.opened) != 0 {
				t.Errorf("opened %v, want nobody", e.world.opened)
			}
		})
	}
}

// planFailure is a failure both planning reads report, each in its own words.
type planFailure struct {
	name, in               string
	breakIt                func(*planEnv)
	is                     error
	overview, capabilities string
}

func planFailures(boom error) []planFailure {
	return []planFailure{
		{"config", `{}`, func(e *planEnv) { e.store.loadErr = boom }, boom, "load config: boom", "boom"},
		{"unknown character", `{"characterIds":[9]}`, func(*planEnv) {}, character.ErrNotFound, "character 9: character not found", "character 9: character not found"},
		{"module attributes", `{}`, func(e *planEnv) { e.sde.failAttrs = map[int64]error{21096: boom} }, boom,
			"standard cyno ability: attributes of module 21096: boom", "ability catalog: standard cyno ability: attributes of module 21096: boom"},
		{"carriers", `{}`, func(e *planEnv) { e.sde.failEffect = boom }, boom,
			"carrier conduit hulls: boom", "ability catalog: carrier conduit hulls: boom"},
		{"hull classes", `{}`, func(e *planEnv) {
			e.sde.failGroups = func(ids []int64) error {
				if slices.Equal(ids, ship.HullClassGroups) {
					return boom
				}
				return nil
			}
		}, boom, "hull classes: boom", "hull classes: boom"},
		{"hull requirements", `{}`, func(e *planEnv) { e.sde.failAttrs = map[int64]error{28846: boom} }, boom,
			"attributes of Nomad: boom", "hull class requirements: attributes of Nomad: boom"},
	}
}

// What one call remembers about types is not kept for the next.
func TestPlanningReads_RememberNothingBetweenCalls(t *testing.T) {
	for _, tool := range []string{"get_logistics_overview", "list_character_capabilities"} {
		e := newPlanEnv(t, &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}}}, nil)
		svc := logistics.New(e.world.open, e.store, fakeNames{}, fakeNames{}, fakeNames{}, e.sde,
			func() *route.Routing { return route.NewRouting("test", e.sde) }, "test", logistics.WithClock(func() time.Time { return at }))
		var reads []int
		for range 2 {
			before := e.sde.basicsReads
			for _, op := range svc.Operations() {
				if op.Name != tool {
					continue
				}
				in, err := op.Decode([]byte(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := op.Run(context.Background(), in); err != nil {
					t.Fatal(err)
				}
			}
			reads = append(reads, e.sde.basicsReads-before)
		}
		if reads[0] == 0 || reads[0] != reads[1] {
			t.Errorf("%s: basic type reads per call = %v, want the same number each time", tool, reads)
		}
	}
}

// A part left out for want of a scope names the adapter's own command.
func TestOverview_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}}, refused: map[string]bool{"clones 101": true, "clones 102": true},
		refusal: &esi.MissingScopeError{CharacterID: reconPilot, Scope: "esi-clones.read_clones.v1", Group: "clones"}}
	got, err := newPlanEnv(t, w, nil).run(t, operation.WithNames(context.Background(), cliNames{}), "get_logistics_overview", `{"characterIds":[101]}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "call neat add_character") != 2 || strings.Contains(got, "call add_character") {
		t.Errorf("result = %s, want the unread part and the warning to name the adapter's command", got)
	}
}

// Interrupted between characters, both reads of several characters fail
// instead of returning the ones they had.
func TestPlanningReads_CancelledIsAnError(t *testing.T) {
	for _, tool := range []string{"get_logistics_overview", capabilitiesTool} {
		t.Run(tool, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &world{skills: map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}}, onRead: func(_ string, id int32) {
				if id == carrierPilot {
					cancel()
				}
			}}
			if got, err := newPlanEnv(t, w, nil).run(t, ctx, tool, `{}`); !errors.Is(err, context.Canceled) {
				t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
			}
		})
	}
}
