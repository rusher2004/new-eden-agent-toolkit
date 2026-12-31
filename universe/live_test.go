package universe_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// The live tools ask ESI directly and never touch the SDE.
func TestSystemJumps_MapsFields(t *testing.T) {
	cache, client := &fakeSDE{readErr: errBoom}, &fakeESI{jumps: []esiapi.UniverseSystemJumpsGetInner{{SystemId: 30000142, ShipJumps: 10}}}
	got, err := run(t, cache, client, "list_universe_system_jumps", `{}`)
	if err != nil || got != `{"systemJumps":[{"shipJumps":10,"systemId":30000142}]}` {
		t.Errorf("result = %s, err = %v, want one system with 10 jumps", got, err)
	}
}

func TestSystemJumps_PropagatesError(t *testing.T) {
	_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, "list_universe_system_jumps", `{}`)
	if want := "list universe system jumps: boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
	}
}

func TestSystemKills_MapsFields(t *testing.T) {
	client := &fakeESI{kills: []esiapi.UniverseSystemKillsGetInner{{SystemId: 30000142, NpcKills: 5, PodKills: 1, ShipKills: 2}}}
	got, err := run(t, &fakeSDE{readErr: errBoom}, client, "list_universe_system_kills", `{}`)
	if want := `{"systemKills":[{"npcKills":5,"podKills":1,"shipKills":2,"systemId":30000142}]}`; err != nil || got != want {
		t.Errorf("result = %s, err = %v, want %s", got, err, want)
	}
}

func TestSystemKills_PropagatesError(t *testing.T) {
	_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, "list_universe_system_kills", `{}`)
	if want := "list universe system kills: boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
	}
}

// ListSystemKills is the plain function the route planners call; it returns
// ESI's error as it is.
func TestListSystemKills_MapsFieldsAndReturnsTheRawError(t *testing.T) {
	client := &fakeESI{kills: []esiapi.UniverseSystemKillsGetInner{{SystemId: 30000142, NpcKills: 5, PodKills: 1, ShipKills: 2}}}
	got, err := universe.ListSystemKills(context.Background(), client)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := (universe.SystemKills{SystemID: 30000142, NPCKills: 5, PodKills: 1, ShipKills: 2}); len(got) != 1 || got[0] != want {
		t.Errorf("got = %+v, want [%+v]", got, want)
	}
	if _, err := universe.ListSystemKills(context.Background(), &fakeESI{err: errBoom}); err != errBoom {
		t.Errorf("err = %v, want %v itself", err, errBoom)
	}
}

func TestResolveNames_MapsFields(t *testing.T) {
	client := &fakeESI{namesByID: []esiapi.UniverseNamesPostInner{{Category: "solar_system", Id: 30000142, Name: "Jita"}}}
	got, err := run(t, &fakeSDE{}, client, "resolve_universe_names", `{"ids":[30000142]}`)
	if want := `{"names":[{"category":"solar_system","id":30000142,"name":"Jita"}]}`; err != nil || got != want {
		t.Errorf("result = %s, err = %v, want %s", got, err, want)
	}
	if len(client.gotIDs) != 1 || client.gotIDs[0] != 30000142 {
		t.Errorf("ESI asked for %v, want [30000142]", client.gotIDs)
	}
}

func TestResolveNames_PropagatesError(t *testing.T) {
	_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, "resolve_universe_names", `{"ids":[1]}`)
	if want := "resolve universe names: boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
	}
}

// The exported ResolveNames is what save_structure calls; it returns ESI's
// error as it is and checks no length (its caller passes one ID).
func TestResolveNamesFunc_MapsFieldsAndReturnsTheRawError(t *testing.T) {
	client := &fakeESI{namesByID: []esiapi.UniverseNamesPostInner{{Category: "corporation", Id: 98000001, Name: "Acme"}}}
	got, err := universe.ResolveNames(context.Background(), client, []int64{98000001})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if want := (universe.ResolvedName{Category: "corporation", ID: 98000001, Name: "Acme"}); len(got) != 1 || got[0] != want {
		t.Errorf("got = %+v, want [%+v]", got, want)
	}
	if _, err := universe.ResolveNames(context.Background(), &fakeESI{err: errBoom}, []int64{1}); err != errBoom {
		t.Errorf("err = %v, want %v itself", err, errBoom)
	}
}

func TestResolveIDs_MapsFields(t *testing.T) {
	charID, charName, sysID, sysName := int64(12345), "Test Pilot", int64(30000142), "Jita"
	client := &fakeESI{idsByName: &esiapi.UniverseIdsPost{
		Characters: []esiapi.UniverseIdsPostCharactersInner{{Id: &charID, Name: &charName}},
		Systems:    []esiapi.UniverseIdsPostSystemsInner{{Id: &sysID, Name: &sysName}},
	}}
	got, err := run(t, &fakeSDE{}, client, "resolve_universe_ids", `{"names":["Test Pilot","Jita"]}`)
	if want := `{"characters":[{"id":12345,"name":"Test Pilot"}],"systems":[{"id":30000142,"name":"Jita"}]}`; err != nil || got != want {
		t.Errorf("result = %s, err = %v, want %s", got, err, want)
	}
	if len(client.gotNames) != 2 || client.gotNames[0] != "Test Pilot" {
		t.Errorf("ESI asked for %v, want [Test Pilot Jita]", client.gotNames)
	}
}

func TestResolveIDs_PropagatesError(t *testing.T) {
	_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, "resolve_universe_ids", `{"names":["Jita"]}`)
	if want := "resolve universe ids: boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
	}
}

func repeatedStrings(n int) string {
	return `"` + strings.Join(make([]string, n), `","`) + `"`
}

// An empty or oversized list is the caller's bad input: the text is the one
// MCP clients have always read, the error satisfies operation.ErrInvalidInput
// (so the CLI exits 2), and ESI is never asked.
func TestResolve_RejectsBadListLengthsAsBadInput(t *testing.T) {
	ids := func(n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = "1"
		}
		return strings.Join(parts, ",")
	}
	for _, tc := range []struct {
		name  string
		tool  string
		input string
		want  string
	}{
		{"no names", "resolve_universe_ids", `{"names":[]}`, "resolve universe ids: names must not be empty"},
		{"501 names", "resolve_universe_ids", `{"names":[` + repeatedStrings(501) + `]}`, "resolve universe ids: got 501 names, ESI accepts at most 500 per request"},
		{"no ids", "resolve_universe_names", `{"ids":[]}`, "resolve universe names: ids must not be empty"},
		{"1001 ids", "resolve_universe_names", `{"ids":[` + ids(1001) + `]}`, "resolve universe names: got 1001 ids, ESI accepts at most 1000 per request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			_, err := run(t, &fakeSDE{}, client, tc.tool, tc.input)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if !errors.Is(err, operation.ErrInvalidInput) {
				t.Errorf("err does not wrap operation.ErrInvalidInput")
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0", client.calls)
			}
		})
	}
}

// The largest allowed lists reach ESI.
func TestResolve_AcceptsTheLargestLists(t *testing.T) {
	client := &fakeESI{idsByName: &esiapi.UniverseIdsPost{}}
	if _, err := run(t, &fakeSDE{}, client, "resolve_universe_ids", `{"names":[`+repeatedStrings(500)+`]}`); err != nil {
		t.Errorf("500 names: %v", err)
	}
	parts := make([]string, 1000)
	for i := range parts {
		parts[i] = "1"
	}
	if _, err := run(t, &fakeSDE{}, client, "resolve_universe_names", `{"ids":[`+strings.Join(parts, ",")+`]}`); err != nil {
		t.Errorf("1000 ids: %v", err)
	}
	if client.calls != 2 {
		t.Errorf("ESI calls = %d, want 2", client.calls)
	}
}
