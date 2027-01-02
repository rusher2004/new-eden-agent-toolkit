package clone_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

const (
	reconPilot   int32 = 101
	carrierPilot int32 = 102

	jitaStation int64 = 60003760
	sotiyo      int64 = 1049345291823
	unsaved     int64 = 1049345291824
)

// at is what the clock says in these tests.
var at = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

// world is ESI as list_jump_clones reads it, by character. Skills, clones and
// implants not listed are refused; a location not listed is in space. A call
// it doesn't fake panics on the nil client.
type world struct {
	*esi.Client
	unopened  map[int32]bool
	unlocated map[int32]bool
	skills    map[int32]map[int64]int64
	docked    map[int32]int64
	clones    map[int32]*esiapi.CharactersCharacterIdClonesGet
	implants  map[int32][]int64
	opened    []int32
	refusal   error          // what a refused read fails with; nil is errScope
	onOpen    func(id int32) // called as each client is opened
}

func (w *world) refused() error {
	if w.refusal != nil {
		return w.refusal
	}
	return errScope
}

var errScope = errors.New("missing scope")

type member struct {
	*world
	id int32
}

func (w *world) open(_ context.Context, id int32) (member, error) {
	w.opened = append(w.opened, id)
	if w.onOpen != nil {
		w.onOpen(id)
	}
	if w.unopened[id] {
		return member{}, errors.New("no refresh token")
	}
	return member{w, id}, nil
}

func (m member) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	levels, ok := m.skills[m.id]
	if !ok {
		return nil, m.refused()
	}
	out := &esiapi.CharactersSkills{}
	for id, l := range levels {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: l, TrainedSkillLevel: l})
	}
	return out, nil
}

func (m member) CharacterLocation(context.Context) (*esiapi.CharactersLocation, error) {
	if m.unlocated[m.id] {
		return nil, m.refused()
	}
	loc := &esiapi.CharactersLocation{SolarSystemId: 30000142}
	if id, ok := m.docked[m.id]; ok && id < 1e9 {
		loc.StationId = &id
	} else if ok {
		loc.StructureId = &id
	}
	return loc, nil
}

func (m member) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	c, ok := m.clones[m.id]
	if !ok {
		return nil, m.refused()
	}
	return c, nil
}

func (m member) CharacterImplants(context.Context) ([]int64, error) {
	ids, ok := m.implants[m.id]
	if !ok {
		return nil, m.refused()
	}
	return ids, nil
}

// bothReadable is a world where both pilots can be read in full, with no
// skills, clones or implants and in space.
func bothReadable() *world {
	return &world{
		skills:   map[int32]map[int64]int64{reconPilot: {}, carrierPilot: {}},
		docked:   map[int32]int64{},
		clones:   map[int32]*esiapi.CharactersCharacterIdClonesGet{reconPilot: {}, carrierPilot: {}},
		implants: map[int32][]int64{reconPilot: nil, carrierPilot: nil},
	}
}

func jumpClone(location int64, kind string, implants ...int64) esiapi.CharactersCharacterIdClonesGetJumpClonesInner {
	return esiapi.CharactersCharacterIdClonesGetJumpClonesInner{LocationId: location, LocationType: kind, Implants: implants}
}

// fixtureSDE is the shared fixture, counting the reads of basic type data.
type fixtureSDE struct {
	*sde.Store
	basicsReads int
}

func (f *fixtureSDE) TypeBasics(ctx context.Context, ua string, ids []int64) (map[int64]sde.TypeBasic, error) {
	f.basicsReads++
	return f.Store.TypeBasics(ctx, ua, ids)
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

type jumpEnv struct {
	world *world
	sde   *fixtureSDE
	store *savedConfig
}

// newJumpEnv logs in two pilots and saves structures.
func newJumpEnv(t *testing.T, w *world, structures ...config.Structure) *jumpEnv {
	t.Helper()
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{Structures: structures, Characters: []config.Character{
		{ID: reconPilot, Name: "Recon Pilot", Account: "Main"},
		{ID: carrierPilot, Name: "Carrier Pilot", Account: "Alt"},
	}}); err != nil {
		t.Fatal(err)
	}
	return &jumpEnv{w, &fixtureSDE{Store: sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"))}, &savedConfig{Store: store}}
}

// run runs list_jump_clones the way an adapter does: decode the JSON input,
// run, encode the output.
func (e *jumpEnv) run(t *testing.T, ctx context.Context, input string) (string, error) {
	t.Helper()
	return runJumpClones(t, ctx, e.service(), input)
}

func (e *jumpEnv) service() *clone.Service {
	return clone.New(e.world.open, e.store, universe.NewNamer(e.sde, "test"), e.sde, "test", clone.WithClock(func() time.Time { return at }))
}

func runJumpClones(t *testing.T, ctx context.Context, svc *clone.Service, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != "list_jump_clones" {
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
	t.Fatal("no list_jump_clones operation")
	return "", nil
}

func jumpClones(t *testing.T, e *jumpEnv, input string) clone.ListJumpClonesOutput {
	t.Helper()
	raw, err := e.run(t, context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	var out clone.ListJumpClonesOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decoding %s: %v", raw, err)
	}
	return out
}

// cooling is a world whose first pilot clone jumped 16 hours ago with a
// 20-hour cooldown and is docked in the Sotiyo, and whose second can't be read.
func cooling() *world {
	last, home, kind := at.Add(-16*time.Hour), jitaStation, "station"
	return &world{
		skills:   map[int32]map[int64]int64{reconPilot: {33399: 4, 24242: 5, 33407: 2}},
		docked:   map[int32]int64{reconPilot: sotiyo},
		implants: map[int32][]int64{reconPilot: {35}},
		clones: map[int32]*esiapi.CharactersCharacterIdClonesGet{reconPilot: {
			LastCloneJumpDate: &last,
			HomeLocation:      &esiapi.CharactersCharacterIdClonesGetHomeLocation{LocationId: &home, LocationType: &kind},
			JumpClones:        []esiapi.CharactersCharacterIdClonesGetJumpClonesInner{jumpClone(sotiyo, "structure", 34, 999999), jumpClone(1, "structure")},
		}},
	}
}

// What the mcp/ handler this operation was moved from returned for the same
// world, keys sorted.
const wantJumpClones = `{"characters":[{"account":"Main","activeImplants":["Pyerite"],"capacity":7,"characterId":101,"characterName":"Recon Pilot","cooldownHours":20,"cooldownReady":false,"home":{"locationId":60003760,"locationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationType":"station"},"jumpClones":[{"implants":["Tritanium","type 999999"],"locationId":1049345291823,"locationName":"CX7-70 Sotiyo","locationType":"structure"},{"locationId":1,"locationType":"structure"}],"jumpFromHere":{"locationId":1049345291823,"locationName":"CX7-70 Sotiyo","reason":"a logged-in character has a jump clone here, so it has a clone bay","status":"yes"},"lastCloneJump":"2026-11-19T20:00:00Z","nextCloneJump":"2026-11-20T16:00:00Z","readyNow":false}],"warnings":["couldn't read Carrier Pilot's clones: missing scope"]}`

func TestListJumpClones_PinsFullOutput(t *testing.T) {
	got, err := newJumpEnv(t, cooling(), config.Structure{ID: sotiyo, Name: "CX7-70 Sotiyo", Kind: config.StructureUpwell}).run(t, context.Background(), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != wantJumpClones {
		t.Errorf("result = %s\nwant %s", got, wantJumpClones)
	}
}

func TestListJumpClones_CooldownCapacityAndNames(t *testing.T) {
	out := jumpClones(t, newJumpEnv(t, cooling(), config.Structure{ID: sotiyo, Name: "CX7-70 Sotiyo", Kind: config.StructureUpwell}), `{}`)
	if len(out.Characters) != 1 || len(out.Warnings) != 1 {
		t.Fatalf("out = %+v", out)
	}
	c := out.Characters[0]
	if c.CooldownHours != 20 || c.ReadyNow || c.CooldownReady || c.JumpFromHere.Status != "yes" || !c.NextCloneJump.Equal(time.Date(2026, 11, 20, 16, 0, 0, 0, time.UTC)) || c.Capacity != 7 {
		t.Errorf("readiness = %+v next %v", c, c.NextCloneJump)
	}
	if c.Home == nil || c.Home.LocationName != "Jita IV - Moon 4 - Caldari Navy Assembly Plant" {
		t.Errorf("home = %+v", c.Home)
	}
	if c.JumpClones[0].LocationName != "CX7-70 Sotiyo" || !slices.Equal(c.JumpClones[0].Implants, []string{"Tritanium", "type 999999"}) {
		t.Errorf("clones = %+v", c.JumpClones)
	}
	if c.ActiveImplants == nil || !slices.Equal(*c.ActiveImplants, []string{"Pyerite"}) {
		t.Errorf("active implants = %v, want the current clone's", c.ActiveImplants)
	}
}

// A clone at a place neither saved nor in the static data keeps only its ID,
// where location.PlaceName (jumpFromHere's) makes a name of it.
func TestListJumpClones_UnknownCloneLocationHasNoName(t *testing.T) {
	w := bothReadable()
	w.docked[reconPilot] = unsaved
	w.clones[reconPilot].JumpClones = append(w.clones[reconPilot].JumpClones, jumpClone(unsaved, "structure"))
	c := jumpClones(t, newJumpEnv(t, w), `{"characterIds":[101]}`).Characters[0]
	if got := c.JumpClones[0]; got.LocationID != unsaved || got.LocationName != "" || got.LocationType != "structure" {
		t.Errorf("jump clone = %+v, want its ID and no name", got)
	}
	if c.JumpFromHere.LocationName != "structure 1049345291824" {
		t.Errorf("jumpFromHere = %+v, want a name made from the ID", c.JumpFromHere)
	}
}

// Without static data nothing names a station, and the result still comes.
func TestListJumpClones_NoStationNames(t *testing.T) {
	w := bothReadable()
	w.clones[reconPilot].JumpClones = append(w.clones[reconPilot].JumpClones, jumpClone(jitaStation, "station"))
	w.docked[reconPilot] = jitaStation
	e := newJumpEnv(t, w)
	svc := clone.New(e.world.open, e.store, noNames{}, e.sde, "test", clone.WithClock(func() time.Time { return at }))
	out, err := svc.ListJumpClones(context.Background(), clone.ListJumpClonesInput{CharacterIDs: []int32{reconPilot}})
	if err != nil {
		t.Fatal(err)
	}
	c := out.Characters[0]
	if c.JumpClones[0].LocationName != "" || c.JumpFromHere.LocationName != "structure 60003760" {
		t.Errorf("clone named %q and place %q, want no name and one made from the ID", c.JumpClones[0].LocationName, c.JumpFromHere.LocationName)
	}
}

// noNames is station names with no static data behind them.
type noNames struct{}

func (noNames) StationNames(context.Context, []int64) map[int64]string { return nil }

// A clone with no implants reads as an empty list; implants that couldn't be
// read are left out, so neither is mistaken for the other.
func TestListJumpClones_NoImplantsIsNotUnknownImplants(t *testing.T) {
	w := bothReadable()
	delete(w.implants, carrierPilot)
	raw, err := newJumpEnv(t, w).run(t, context.Background(), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var out clone.ListJumpClonesOutput
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	none, unknown := out.Characters[0], out.Characters[1]
	if none.ActiveImplants == nil || len(*none.ActiveImplants) != 0 {
		t.Errorf("no implants: %v, want an empty list", none.ActiveImplants)
	}
	want := []string{"couldn't read the implants in Carrier Pilot's current clone, so they're unknown, not none: missing scope"}
	if unknown.ActiveImplants != nil || !slices.Equal(out.Warnings, want) {
		t.Errorf("unreadable implants: %v, warnings %q; want them left out with %q", unknown.ActiveImplants, out.Warnings, want)
	}
	if !strings.Contains(raw, `"activeImplants":[]`) || strings.Count(raw, "activeImplants") != 1 {
		t.Errorf("json = %s, want activeImplants:[] for the first character only", raw)
	}
}

// readyNow needs a clone bay where the character is docked, not just a
// finished cooldown. Every reason is pinned.
func TestListJumpClones_ReadyNowNeedsACloneBayHere(t *testing.T) {
	const (
		byClone = "a logged-in character has a jump clone here, so it has a clone bay"
		unknown = "neat doesn't know whether this has a clone bay: ask the user to check in game, and save the answer with save_structure"
		saved   = "saved in structures.yaml as having a clone bay"
		savedNo = "saved in structures.yaml as having no clone bay, so they can't clone jump from here: they have to move to a station or structure with one first"
	)
	bay := func(status, checked string) *config.CloneBay {
		return &config.CloneBay{Status: status, Source: config.CloneBayFromUser, Checked: checked}
	}
	for _, tc := range []struct {
		name   string
		docked int64
		bay    *config.CloneBay // the Sotiyo's
		want   clone.JumpFromHere
		ready  bool
	}{
		{"saved with no clone bay", sotiyo, bay(config.CloneBayNo, "2026-11-01"), clone.JumpFromHere{Status: "no", LocationID: sotiyo, LocationName: "Sotiyo", Reason: savedNo + " (checked 2026-11-01)"}, false},
		{"saved with no clone bay, no date", sotiyo, bay(config.CloneBayNo, ""), clone.JumpFromHere{Status: "no", LocationID: sotiyo, LocationName: "Sotiyo", Reason: savedNo}, false},
		{"saved with a clone bay", sotiyo, bay(config.CloneBayYes, "2026-11-01"), clone.JumpFromHere{Status: "yes", LocationID: sotiyo, LocationName: "Sotiyo", Reason: saved + ", checked 2026-11-01"}, true},
		{"saved with a clone bay, no date", sotiyo, bay(config.CloneBayYes, ""), clone.JumpFromHere{Status: "yes", LocationID: sotiyo, LocationName: "Sotiyo", Reason: saved}, true},
		{"saved, bay unknown", sotiyo, nil, clone.JumpFromHere{Status: "unknown", LocationID: sotiyo, LocationName: "Sotiyo", Reason: unknown}, false},
		{"not saved", unsaved, nil, clone.JumpFromHere{Status: "unknown", LocationID: unsaved, LocationName: "structure 1049345291824", Reason: unknown}, false},
		{"another character's jump clone proves it", jitaStation, nil, clone.JumpFromHere{Status: "yes", LocationID: jitaStation, LocationName: "Jita IV - Moon 4 - Caldari Navy Assembly Plant", Reason: byClone}, true},
		{"in space", 0, nil, clone.JumpFromHere{Status: "not_docked", Reason: "not docked: a clone jump has to start docked where there's a clone bay"}, false},
	} {
		for _, asked := range []string{`{"characterIds":[101,102]}`, `{"characterIds":[101]}`} { // the other's clone counts asked about or not
			t.Run(tc.name+" "+asked, func(t *testing.T) {
				w := bothReadable()
				if tc.docked != 0 {
					w.docked[reconPilot] = tc.docked
				}
				w.clones[carrierPilot].JumpClones = append(w.clones[carrierPilot].JumpClones, jumpClone(jitaStation, "station"))
				out := jumpClones(t, newJumpEnv(t, w, config.Structure{ID: sotiyo, Name: "Sotiyo", Kind: config.StructureUpwell, CloneBay: tc.bay}), asked)
				if want := strings.Count(asked, ",") + 1; len(out.Characters) != want {
					t.Fatalf("characters = %+v, want the %d asked about", out.Characters, want)
				}
				if c := out.Characters[0]; !c.CooldownReady || c.JumpFromHere != tc.want || c.ReadyNow != tc.ready {
					t.Errorf("cooldownReady %v readyNow %v jumpFromHere %+v; want readyNow %v, %+v", c.CooldownReady, c.ReadyNow, c.JumpFromHere, tc.ready, tc.want)
				}
			})
		}
	}
}

// What can't be read is a warning, never a failure, and a location that can't
// be read leaves where they can jump from unknown.
func TestListJumpClones_Warnings(t *testing.T) {
	const others = "couldn't read Carrier Pilot's jump clones, so clone bays they'd prove aren't counted: "
	for _, tc := range []struct {
		name string
		edit func(*world)
		want []string
		read int // characters listed
	}{
		{"client won't open", func(w *world) { w.unopened = map[int32]bool{reconPilot: true, carrierPilot: true} },
			[]string{"couldn't read Recon Pilot's clones: no refresh token", others + "open ESI client to read clones of character 102: no refresh token"}, 0},
		{"clones refused", func(w *world) { w.clones = nil },
			[]string{"couldn't read Recon Pilot's clones: missing scope", others + "missing scope"}, 0},
		{"location refused", func(w *world) { w.unlocated = map[int32]bool{reconPilot: true} },
			[]string{"couldn't read Recon Pilot's location, so whether they can clone jump from there is unknown: missing scope"}, 1},
		{"skills refused", func(w *world) { w.skills = nil },
			[]string{"couldn't read Recon Pilot's skills, so their cooldown and clone capacity assume untrained skills: skills of 101: missing scope"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := bothReadable()
			tc.edit(w)
			out := jumpClones(t, newJumpEnv(t, w), `{"characterIds":[101]}`)
			if !slices.Equal(out.Warnings, tc.want) || len(out.Characters) != tc.read {
				t.Errorf("out = %+v, want %d characters and %q", out, tc.read, tc.want)
			}
			if tc.name == "location refused" {
				want := clone.JumpFromHere{Status: "unknown", Reason: "couldn't read their location (see warnings)"}
				if c := out.Characters[0]; c.JumpFromHere != want || c.ReadyNow || !c.CooldownReady {
					t.Errorf("character = %+v, want %+v", c, want)
				}
			}
			if tc.name == "skills refused" && (out.Characters[0].CooldownHours != 24 || out.Characters[0].Capacity != 0) {
				t.Errorf("character = %+v, want an untrained 24-hour cooldown and no clones", out.Characters[0])
			}
		})
	}
}

// The cooldown is over at the moment the next clone jump is allowed.
func TestListJumpClones_CooldownEndsOnTheHour(t *testing.T) {
	for ago, want := range map[time.Duration]bool{24 * time.Hour: true, 24*time.Hour - time.Second: false} {
		w := bothReadable()
		last := at.Add(-ago)
		w.clones[reconPilot].LastCloneJumpDate = &last
		if c := jumpClones(t, newJumpEnv(t, w), `{"characterIds":[101]}`).Characters[0]; c.CooldownReady != want {
			t.Errorf("jumped %v ago: cooldownReady = %v, want %v", ago, c.CooldownReady, want)
		}
	}
}

// cliNames words operations as a command line would.
type cliNames struct{}

func (cliNames) Op(name string) string        { return "neat " + name }
func (cliNames) Input(_, field string) string { return "--" + field }

func TestListJumpClones_HintIsWordedForTheAdapter(t *testing.T) {
	w := bothReadable()
	w.docked[reconPilot] = unsaved
	got, err := newJumpEnv(t, w).run(t, operation.WithNames(context.Background(), cliNames{}), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "save the answer with neat save_structure"; !strings.Contains(got, want) {
		t.Errorf("result lacks %q: %s", want, got)
	}
}

func TestListJumpClones_Errors(t *testing.T) {
	e := newJumpEnv(t, bothReadable())
	if _, err := e.run(t, context.Background(), `{"characterIds":[9]}`); !errors.Is(err, character.ErrNotFound) || err.Error() != "character 9: character not found" {
		t.Errorf("unknown character: err = %v", err)
	}
	e.store.loadErr = errBoom
	if _, err := e.run(t, context.Background(), `{}`); !errors.Is(err, errBoom) || err.Error() != "boom" {
		t.Errorf("config: err = %v, want the store's own", err)
	}
	if len(e.world.opened) != 0 {
		t.Errorf("opened %v, want nobody", e.world.opened)
	}
}

// What one call remembers about types is not kept for the next, and within a
// call a type is read once.
func TestListJumpClones_RemembersTypesForOneCall(t *testing.T) {
	w := bothReadable()
	w.implants = map[int32][]int64{reconPilot: {35, 35}, carrierPilot: {35}}
	e := newJumpEnv(t, w)
	svc := e.service()
	for call := 1; call <= 2; call++ {
		if _, err := runJumpClones(t, context.Background(), svc, `{}`); err != nil {
			t.Fatal(err)
		}
		if e.sde.basicsReads != call {
			t.Errorf("after %d calls the type was read %d times, want once a call", call, e.sde.basicsReads)
		}
	}
}

// Every warning about a scope not granted names the adapter's own command.
func TestListJumpClones_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	missing := &esi.MissingScopeError{CharacterID: reconPilot, Scope: "esi-clones.read_clones.v1", Group: "clones"}
	for name, edit := range map[string]func(*world){
		"clones":   func(w *world) { w.clones = nil },
		"location": func(w *world) { w.unlocated = map[int32]bool{reconPilot: true} },
		"skills":   func(w *world) { w.skills = nil },
		"implants": func(w *world) { w.implants = nil },
	} {
		t.Run(name, func(t *testing.T) {
			w := bothReadable()
			w.refusal = missing
			edit(w)
			got, err := newJumpEnv(t, w).run(t, operation.WithNames(context.Background(), cliNames{}), `{"characterIds":[101]}`)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, "call neat add_character") || strings.Contains(got, "call add_character") {
				t.Errorf("result = %s, want only the adapter's command named", got)
			}
		})
	}
}

// Interrupted between characters, it fails instead of returning the ones read.
func TestListJumpClones_CancelledIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := bothReadable()
	w.onOpen = func(id int32) {
		if id == carrierPilot {
			cancel()
		}
	}
	if got, err := newJumpEnv(t, w).run(t, ctx, `{}`); !errors.Is(err, context.Canceled) {
		t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
	}
}
