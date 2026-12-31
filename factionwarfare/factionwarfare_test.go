package factionwarfare_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/factionwarfare"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the two private calls and records the corporation it
// was asked about.
type fakeCharacterESI struct {
	charStats *esiapi.CharactersCharacterIdFwStatsGet
	corpStats *esiapi.CorporationsCorporationIdFwStatsGet
	err       error

	gotCorporationID int64
}

func (f *fakeCharacterESI) CharacterFwStats(context.Context) (*esiapi.CharactersCharacterIdFwStatsGet, error) {
	return f.charStats, f.err
}

func (f *fakeCharacterESI) CorporationFwStats(_ context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdFwStatsGet, error) {
	f.gotCorporationID = corporationID
	return f.corpStats, f.err
}

// fakePublicESI fakes the public calls.
type fakePublicESI struct {
	factions     *esiapi.FwLeaderboardsGet
	characters   *esiapi.FwLeaderboardsCharactersGet
	corporations *esiapi.FwLeaderboardsCorporationsGet
	stats        []esiapi.FwStatsGetInner
	systems      []esiapi.FwSystemsGetInner
	wars         []esiapi.FwWarsGetInner
	err          error
}

func (f fakePublicESI) FwLeaderboards(context.Context) (*esiapi.FwLeaderboardsGet, error) {
	return f.factions, f.err
}

func (f fakePublicESI) FwCharacterLeaderboards(context.Context) (*esiapi.FwLeaderboardsCharactersGet, error) {
	return f.characters, f.err
}

func (f fakePublicESI) FwCorporationLeaderboards(context.Context) (*esiapi.FwLeaderboardsCorporationsGet, error) {
	return f.corporations, f.err
}

func (f fakePublicESI) FwStats(context.Context) ([]esiapi.FwStatsGetInner, error) {
	return f.stats, f.err
}

func (f fakePublicESI) FwSystems(context.Context) ([]esiapi.FwSystemsGetInner, error) {
	return f.systems, f.err
}

func (f fakePublicESI) FwWars(context.Context) ([]esiapi.FwWarsGetInner, error) {
	return f.wars, f.err
}

// fakeNames resolves faction and system IDs from fixed maps, counting how many
// faction lookups were made and which IDs were asked for.
type fakeNames struct {
	factions map[int64]string
	systems  map[int64]string

	factionCalls *int
	factionAsked *[]int64
}

func (f fakeNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	if f.factionCalls != nil {
		*f.factionCalls++
		*f.factionAsked = append(*f.factionAsked, ids...)
	}
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.factions[id]; ok {
			out[id] = n
		}
	}
	return out
}

func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.systems[id]; ok {
			out[id] = n
		}
	}
	return out
}

func storeWithPilot(t *testing.T) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func openCharacter(c *fakeCharacterESI) func(context.Context, int32) (*fakeCharacterESI, error) {
	return func(context.Context, int32) (*fakeCharacterESI, error) { return c, nil }
}

func service(t *testing.T, c *fakeCharacterESI, p fakePublicESI, names fakeNames) *factionwarfare.Service {
	t.Helper()
	return factionwarfare.New(openCharacter(c), func() fakePublicESI { return p }, storeWithPilot(t), names)
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

func TestCharacterStats_MapsFieldsAndResolvesFaction(t *testing.T) {
	c := &fakeCharacterESI{charStats: &esiapi.CharactersCharacterIdFwStatsGet{
		CurrentRank: new(int64(5)), HighestRank: new(int64(3)), FactionId: new(int64(500001)),
		EnlistedOn:    new(time.Unix(1000, 0).UTC()),
		Kills:         esiapi.CharactersCharacterIdFwStatsGetKills{LastWeek: 1, Total: 2, Yesterday: 3},
		VictoryPoints: esiapi.CharactersCharacterIdFwStatsGetVictoryPoints{LastWeek: 4, Total: 5, Yesterday: 6},
	}}
	svc := service(t, c, fakePublicESI{}, fakeNames{factions: map[int64]string{500001: "Caldari State"}})

	out, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterStats returned error: %v", err)
	}
	want := `{"characterId":7,"currentRank":5,"highestRank":3,"factionId":500001,"factionName":"Caldari State",` +
		`"enlistedOn":"1970-01-01T00:16:40Z","kills":{"lastWeek":1,"total":2,"yesterday":3},"victoryPoints":{"lastWeek":4,"total":5,"yesterday":6}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

// A character with no faction has none of the optional fields, and no name
// lookup is made for it.
func TestCharacterStats_NoFactionLooksNothingUp(t *testing.T) {
	c := &fakeCharacterESI{charStats: &esiapi.CharactersCharacterIdFwStatsGet{}}
	calls, asked := 0, []int64{}
	svc := service(t, c, fakePublicESI{}, fakeNames{factionCalls: &calls, factionAsked: &asked})

	out, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterStats returned error: %v", err)
	}
	want := `{"characterId":7,"kills":{"lastWeek":0,"total":0,"yesterday":0},"victoryPoints":{"lastWeek":0,"total":0,"yesterday":0}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if calls != 0 {
		t.Errorf("faction lookups = %d, want 0", calls)
	}
}

// A faction the lookup misses is left unnamed, not an error.
func TestCharacterStats_UnresolvedFactionIsDropped(t *testing.T) {
	c := &fakeCharacterESI{charStats: &esiapi.CharactersCharacterIdFwStatsGet{FactionId: new(int64(500009))}}
	svc := service(t, c, fakePublicESI{}, fakeNames{})

	out, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterStats returned error: %v", err)
	}
	if out.FactionID == nil || *out.FactionID != 500009 || out.FactionName != "" {
		t.Errorf("out = %+v, want FactionID 500009 with no name", out)
	}
}

func TestCharacterStats_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	open := func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Fatal("no ESI client should be opened for an unknown character")
		return nil, nil
	}
	svc := factionwarfare.New(open, func() fakePublicESI { return fakePublicESI{} }, store, fakeNames{})

	_, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 999})
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("err = %v, want wrapping character.ErrNotFound", err)
	}
	if want := "get character fw stats for character 999: character not found"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestCharacterStats_PropagatesErrors(t *testing.T) {
	svc := service(t, &fakeCharacterESI{err: errBoom}, fakePublicESI{}, fakeNames{})
	if _, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 7}); !errors.Is(err, errBoom) {
		t.Errorf("ESI error: err = %v, want wrapping errBoom", err)
	}

	open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	svc = factionwarfare.New(open, func() fakePublicESI { return fakePublicESI{} }, storeWithPilot(t), fakeNames{})
	_, err := svc.CharacterStats(context.Background(), factionwarfare.CharacterStatsInput{CharacterID: 7})
	if !errors.Is(err, errBoom) {
		t.Errorf("open error: err = %v, want wrapping errBoom", err)
	}
}

func TestCorporationStats_MapsFieldsAndResolvesFaction(t *testing.T) {
	c := &fakeCharacterESI{corpStats: &esiapi.CorporationsCorporationIdFwStatsGet{
		FactionId: new(int64(500001)), Pilots: new(int64(42)), EnlistedOn: new(time.Unix(2000, 0).UTC()),
		Kills:         esiapi.CorporationsCorporationIdFwStatsGetKills{LastWeek: 10, Total: 20, Yesterday: 30},
		VictoryPoints: esiapi.CorporationsCorporationIdFwStatsGetVictoryPoints{LastWeek: 40, Total: 50, Yesterday: 60},
	}}
	svc := service(t, c, fakePublicESI{}, fakeNames{factions: map[int64]string{500001: "Caldari State"}})

	out, err := svc.CorporationStats(context.Background(), factionwarfare.CorporationStatsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("CorporationStats returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"factionId":500001,"factionName":"Caldari State","pilots":42,` +
		`"enlistedOn":"1970-01-01T00:33:20Z","kills":{"lastWeek":10,"total":20,"yesterday":30},"victoryPoints":{"lastWeek":40,"total":50,"yesterday":60}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotCorporationID != 98000001 {
		t.Errorf("asked about corporation %d, want 98000001", c.gotCorporationID)
	}
}

func TestCorporationStats_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	open := func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Fatal("no ESI client should be opened for an unknown character")
		return nil, nil
	}
	svc := factionwarfare.New(open, func() fakePublicESI { return fakePublicESI{} }, store, fakeNames{})

	_, err := svc.CorporationStats(context.Background(), factionwarfare.CorporationStatsInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("err = %v, want wrapping character.ErrNotFound", err)
	}
}

func TestCorporationStats_PropagatesErrors(t *testing.T) {
	svc := service(t, &fakeCharacterESI{err: errBoom}, fakePublicESI{}, fakeNames{})
	if _, err := svc.CorporationStats(context.Background(), factionwarfare.CorporationStatsInput{CharacterID: 7, CorporationID: 1}); !errors.Is(err, errBoom) {
		t.Errorf("ESI error: err = %v, want wrapping errBoom", err)
	}

	open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	svc = factionwarfare.New(open, func() fakePublicESI { return fakePublicESI{} }, storeWithPilot(t), fakeNames{})
	_, err := svc.CorporationStats(context.Background(), factionwarfare.CorporationStatsInput{CharacterID: 7, CorporationID: 1})
	if !errors.Is(err, errBoom) {
		t.Errorf("open error: err = %v, want wrapping errBoom", err)
	}
}

func TestLeaderboards_MapsFieldsAndNamesFactionsInOneLookup(t *testing.T) {
	entry := func(id, amount int64) (*int64, *int64) { return &id, &amount }
	f1, a1 := entry(500001, 101)
	f2, a2 := entry(500002, 102)
	f3, a3 := entry(500003, 103)
	f4, a4 := entry(500004, 104)
	f5, a5 := entry(500005, 105)
	f6, a6 := entry(500006, 106)
	p := fakePublicESI{factions: &esiapi.FwLeaderboardsGet{
		Kills: esiapi.FwLeaderboardsGetKills{
			ActiveTotal: []esiapi.FwLeaderboardsGetKillsActiveTotalInner{{FactionId: f1, Amount: a1}},
			LastWeek:    []esiapi.FwLeaderboardsGetKillsLastWeekInner{{FactionId: f2, Amount: a2}},
			Yesterday:   []esiapi.FwLeaderboardsGetKillsYesterdayInner{{FactionId: f3, Amount: a3}},
		},
		VictoryPoints: esiapi.FwLeaderboardsGetVictoryPoints{
			ActiveTotal: []esiapi.FwLeaderboardsGetVictoryPointsActiveTotalInner{{FactionId: f4, Amount: a4}},
			LastWeek:    []esiapi.FwLeaderboardsGetVictoryPointsLastWeekInner{{FactionId: f5, Amount: a5}},
			Yesterday:   []esiapi.FwLeaderboardsGetVictoryPointsYesterdayInner{{FactionId: f6, Amount: a6}},
		},
	}}
	calls, asked := 0, []int64{}
	names := fakeNames{
		factions:     map[int64]string{500001: "Caldari State", 500002: "Gallente Federation", 500003: "Minmatar Republic", 500004: "Amarr Empire"},
		factionCalls: &calls, factionAsked: &asked,
	}
	svc := service(t, &fakeCharacterESI{}, p, names)

	out, err := svc.Leaderboards(context.Background(), factionwarfare.LeaderboardsInput{})
	if err != nil {
		t.Fatalf("Leaderboards returned error: %v", err)
	}
	// 500005 and 500006 miss the name lookup and stay unnamed.
	want := `{"kills":{` +
		`"activeTotal":[{"factionId":500001,"factionName":"Caldari State","amount":101}],` +
		`"lastWeek":[{"factionId":500002,"factionName":"Gallente Federation","amount":102}],` +
		`"yesterday":[{"factionId":500003,"factionName":"Minmatar Republic","amount":103}]},` +
		`"victoryPoints":{` +
		`"activeTotal":[{"factionId":500004,"factionName":"Amarr Empire","amount":104}],` +
		`"lastWeek":[{"factionId":500005,"amount":105}],` +
		`"yesterday":[{"factionId":500006,"amount":106}]}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if calls != 1 {
		t.Errorf("faction lookups = %d, want 1 (all six rankings share one)", calls)
	}
	if len(asked) != 6 {
		t.Errorf("asked for %v, want the six ranked factions", asked)
	}
}

// Empty rankings are empty arrays, not null.
func TestLeaderboards_EmptyRankingsAreArrays(t *testing.T) {
	svc := service(t, &fakeCharacterESI{}, fakePublicESI{factions: &esiapi.FwLeaderboardsGet{}}, fakeNames{})

	out, err := svc.Leaderboards(context.Background(), factionwarfare.LeaderboardsInput{})
	if err != nil {
		t.Fatalf("Leaderboards returned error: %v", err)
	}
	want := `{"kills":{"activeTotal":[],"lastWeek":[],"yesterday":[]},"victoryPoints":{"activeTotal":[],"lastWeek":[],"yesterday":[]}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestCharacterLeaderboards_MapsFields(t *testing.T) {
	id := func(v int64) *int64 { return &v }
	p := fakePublicESI{characters: &esiapi.FwLeaderboardsCharactersGet{
		Kills: esiapi.FwLeaderboardsCharactersGetKills{
			ActiveTotal: []esiapi.FwLeaderboardsCharactersGetKillsActiveTotalInner{{CharacterId: id(2001), Amount: id(201)}},
			LastWeek:    []esiapi.FwLeaderboardsCharactersGetKillsLastWeekInner{{CharacterId: id(2002), Amount: id(202)}},
			Yesterday:   []esiapi.FwLeaderboardsCharactersGetKillsYesterdayInner{{CharacterId: id(2003), Amount: id(203)}},
		},
		VictoryPoints: esiapi.FwLeaderboardsCharactersGetVictoryPoints{
			ActiveTotal: []esiapi.FwLeaderboardsCharactersGetVictoryPointsActiveTotalInner{{CharacterId: id(2004), Amount: id(204)}},
			LastWeek:    []esiapi.FwLeaderboardsCharactersGetVictoryPointsLastWeekInner{{CharacterId: id(2005), Amount: id(205)}},
			Yesterday:   []esiapi.FwLeaderboardsCharactersGetVictoryPointsYesterdayInner{{CharacterId: id(2006), Amount: id(206)}},
		},
	}}
	svc := service(t, &fakeCharacterESI{}, p, fakeNames{})

	out, err := svc.CharacterLeaderboards(context.Background(), factionwarfare.CharacterLeaderboardsInput{})
	if err != nil {
		t.Fatalf("CharacterLeaderboards returned error: %v", err)
	}
	want := `{"kills":{"activeTotal":[{"characterId":2001,"amount":201}],"lastWeek":[{"characterId":2002,"amount":202}],"yesterday":[{"characterId":2003,"amount":203}]},` +
		`"victoryPoints":{"activeTotal":[{"characterId":2004,"amount":204}],"lastWeek":[{"characterId":2005,"amount":205}],"yesterday":[{"characterId":2006,"amount":206}]}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestCorporationLeaderboards_MapsFields(t *testing.T) {
	id := func(v int64) *int64 { return &v }
	p := fakePublicESI{corporations: &esiapi.FwLeaderboardsCorporationsGet{
		Kills: esiapi.FwLeaderboardsCorporationsGetKills{
			ActiveTotal: []esiapi.FwLeaderboardsCorporationsGetKillsActiveTotalInner{{CorporationId: id(3001), Amount: id(301)}},
			LastWeek:    []esiapi.FwLeaderboardsCorporationsGetKillsLastWeekInner{{CorporationId: id(3002), Amount: id(302)}},
			Yesterday:   []esiapi.FwLeaderboardsCorporationsGetKillsYesterdayInner{{CorporationId: id(3003), Amount: id(303)}},
		},
		VictoryPoints: esiapi.FwLeaderboardsCorporationsGetVictoryPoints{
			ActiveTotal: []esiapi.FwLeaderboardsCorporationsGetVictoryPointsActiveTotalInner{{CorporationId: id(3004), Amount: id(304)}},
			LastWeek:    []esiapi.FwLeaderboardsCorporationsGetVictoryPointsLastWeekInner{{CorporationId: id(3005), Amount: id(305)}},
			Yesterday:   []esiapi.FwLeaderboardsCorporationsGetVictoryPointsYesterdayInner{{CorporationId: id(3006), Amount: id(306)}},
		},
	}}
	svc := service(t, &fakeCharacterESI{}, p, fakeNames{})

	out, err := svc.CorporationLeaderboards(context.Background(), factionwarfare.CorporationLeaderboardsInput{})
	if err != nil {
		t.Fatalf("CorporationLeaderboards returned error: %v", err)
	}
	want := `{"kills":{"activeTotal":[{"corporationId":3001,"amount":301}],"lastWeek":[{"corporationId":3002,"amount":302}],"yesterday":[{"corporationId":3003,"amount":303}]},` +
		`"victoryPoints":{"activeTotal":[{"corporationId":3004,"amount":304}],"lastWeek":[{"corporationId":3005,"amount":305}],"yesterday":[{"corporationId":3006,"amount":306}]}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

// Every faction in ESI's answer is listed, in ESI's order, and each is named
// when the lookup knows it.
func TestFactionStats_ListsEveryFactionWithNames(t *testing.T) {
	p := fakePublicESI{stats: []esiapi.FwStatsGetInner{
		{FactionId: 500001, Pilots: 1000, SystemsControlled: 25,
			Kills:         esiapi.FwStatsGetInnerKills{LastWeek: 1, Total: 2, Yesterday: 3},
			VictoryPoints: esiapi.FwStatsGetInnerVictoryPoints{LastWeek: 4, Total: 5, Yesterday: 6}},
		{FactionId: 500002, Pilots: 7},
		{FactionId: 500003, Pilots: 8},
		{FactionId: 500004, Pilots: 9},
	}}
	names := fakeNames{factions: map[int64]string{500001: "Caldari State", 500002: "Minmatar Republic"}}
	svc := service(t, &fakeCharacterESI{}, p, names)

	out, err := svc.FactionStats(context.Background(), factionwarfare.FactionStatsInput{})
	if err != nil {
		t.Fatalf("FactionStats returned error: %v", err)
	}
	zero := `{"lastWeek":0,"total":0,"yesterday":0}`
	want := `{"stats":[` +
		`{"factionId":500001,"factionName":"Caldari State","pilots":1000,"systemsControlled":25,"kills":{"lastWeek":1,"total":2,"yesterday":3},"victoryPoints":{"lastWeek":4,"total":5,"yesterday":6}},` +
		`{"factionId":500002,"factionName":"Minmatar Republic","pilots":7,"systemsControlled":0,"kills":` + zero + `,"victoryPoints":` + zero + `},` +
		`{"factionId":500003,"pilots":8,"systemsControlled":0,"kills":` + zero + `,"victoryPoints":` + zero + `},` +
		`{"factionId":500004,"pilots":9,"systemsControlled":0,"kills":` + zero + `,"victoryPoints":` + zero + `}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestSystems_MapsFieldsAndResolvesNames(t *testing.T) {
	p := fakePublicESI{systems: []esiapi.FwSystemsGetInner{
		{Contested: "contested", OccupierFactionId: 500001, OwnerFactionId: 500002, SolarSystemId: 30000142, VictoryPoints: 100, VictoryPointsThreshold: 500},
		{Contested: "uncontested", OccupierFactionId: 500003, OwnerFactionId: 500003, SolarSystemId: 30000144},
	}}
	names := fakeNames{
		factions: map[int64]string{500001: "Caldari State", 500002: "Gallente Federation"},
		systems:  map[int64]string{30000142: "Jita"},
	}
	svc := service(t, &fakeCharacterESI{}, p, names)

	out, err := svc.Systems(context.Background(), factionwarfare.SystemsInput{})
	if err != nil {
		t.Fatalf("Systems returned error: %v", err)
	}
	want := `{"systems":[` +
		`{"contested":"contested","occupierFactionId":500001,"occupierFactionName":"Caldari State","ownerFactionId":500002,"ownerFactionName":"Gallente Federation","solarSystemId":30000142,"solarSystemName":"Jita","victoryPoints":100,"victoryPointsThreshold":500},` +
		`{"contested":"uncontested","occupierFactionId":500003,"ownerFactionId":500003,"solarSystemId":30000144,"victoryPoints":0,"victoryPointsThreshold":0}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestWars_MapsFieldsAndResolvesNames(t *testing.T) {
	p := fakePublicESI{wars: []esiapi.FwWarsGetInner{{AgainstId: 500002, FactionId: 500001}, {AgainstId: 500009, FactionId: 500001}}}
	names := fakeNames{factions: map[int64]string{500001: "Caldari State", 500002: "Minmatar Republic"}}
	svc := service(t, &fakeCharacterESI{}, p, names)

	out, err := svc.Wars(context.Background(), factionwarfare.WarsInput{})
	if err != nil {
		t.Fatalf("Wars returned error: %v", err)
	}
	want := `{"wars":[` +
		`{"againstId":500002,"againstFactionName":"Minmatar Republic","factionId":500001,"factionName":"Caldari State"},` +
		`{"againstId":500009,"factionId":500001,"factionName":"Caldari State"}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestPublicOperations_PropagateESIErrors(t *testing.T) {
	svc := service(t, &fakeCharacterESI{}, fakePublicESI{err: errBoom}, fakeNames{})
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"get_fw_leaderboards": func() error {
			_, err := svc.Leaderboards(ctx, factionwarfare.LeaderboardsInput{})
			return err
		},
		"get_fw_character_leaderboards": func() error {
			_, err := svc.CharacterLeaderboards(ctx, factionwarfare.CharacterLeaderboardsInput{})
			return err
		},
		"get_fw_corporation_leaderboards": func() error {
			_, err := svc.CorporationLeaderboards(ctx, factionwarfare.CorporationLeaderboardsInput{})
			return err
		},
		"list_fw_stats": func() error {
			_, err := svc.FactionStats(ctx, factionwarfare.FactionStatsInput{})
			return err
		},
		"list_fw_systems": func() error {
			_, err := svc.Systems(ctx, factionwarfare.SystemsInput{})
			return err
		},
		"list_fw_wars": func() error {
			_, err := svc.Wars(ctx, factionwarfare.WarsInput{})
			return err
		},
	} {
		if err := call(); !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want wrapping errBoom", name, err)
		}
	}
}
