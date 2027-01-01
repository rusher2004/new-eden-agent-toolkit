package fleet_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/fleet"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// structureCalls is each wing and squad operation with an input, its full
// output and the one ESI call it makes.
var structureCalls = []struct {
	name, input, want, call string
}{
	{"list_fleet_wings", `{"characterId":7,"fleetId":1000}`,
		`{"characterId":7,"fleetId":1000,"wings":[` +
			`{"wingId":20,"name":"Wing One","squads":[{"squadId":10,"name":"Squad One"},{"squadId":11,"name":"Squad Two"}]},` +
			`{"wingId":21,"name":"Wing Two","squads":[]}]}`,
		"FleetWings(1000)"},
	{"create_fleet_wing", `{"characterId":7,"fleetId":1000}`,
		`{"characterId":7,"fleetId":1000,"wingId":20}`, "CreateFleetWing(1000)"},
	{"rename_fleet_wing", `{"characterId":7,"fleetId":1000,"wingId":20,"name":"Interceptor Wing"}`,
		`{"characterId":7,"fleetId":1000,"wingId":20,"name":"Interceptor Wing"}`, "RenameFleetWing(1000|20|Interceptor Wing)"},
	{"delete_fleet_wing", `{"characterId":7,"fleetId":1000,"wingId":20}`,
		`{"characterId":7,"fleetId":1000,"wingId":20}`, "DeleteFleetWing(1000|20)"},
	{"create_fleet_squad", `{"characterId":7,"fleetId":1000,"wingId":20}`,
		`{"characterId":7,"fleetId":1000,"wingId":20,"squadId":10}`, "CreateFleetSquad(1000|20)"},
	{"rename_fleet_squad", `{"characterId":7,"fleetId":1000,"squadId":10,"name":"Alpha Squad"}`,
		`{"characterId":7,"fleetId":1000,"squadId":10,"name":"Alpha Squad"}`, "RenameFleetSquad(1000|10|Alpha Squad)"},
	{"delete_fleet_squad", `{"characterId":7,"fleetId":1000,"squadId":10}`,
		`{"characterId":7,"fleetId":1000,"squadId":10}`, "DeleteFleetSquad(1000|10)"},
}

// Each wing and squad operation returns its full output JSON and makes one
// ESI call with the fleet, wing or squad ID and name given; the listing
// nests every wing's squads, an empty wing's as an empty array.
func TestStructureOperations_ReturnTheirFullOutputJSONAndMakeOneCall(t *testing.T) {
	for _, tc := range structureCalls {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			got, err := run(t, service(client, &opened), tc.name, tc.input)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != tc.want {
				t.Errorf("output\n got %s\nwant %s", got, tc.want)
			}
			if !slices.Equal(opened, []int32{7}) || !slices.Equal(client.calls, []string{tc.call}) {
				t.Errorf("opened %v, calls %v, want character 7 opened once and %q", opened, client.calls, tc.call)
			}
		})
	}
}

// ESI refusing a delete (a wing or squad that still has members, or a 403 for
// a character without the role) comes back unchanged, wrapped only with the
// operation's name.
func TestStructureOperations_ESIRefusalIsAnOrdinaryWrappedError(t *testing.T) {
	notEmpty := errors.New("400 Bad Request: the wing is not empty")
	for _, tc := range structureCalls {
		t.Run(tc.name, func(t *testing.T) {
			_, err := run(t, service(&fakeESI{err: notEmpty}, nil), tc.name, tc.input)
			if !errors.Is(err, notEmpty) || errors.Is(err, operation.ErrInvalidInput) {
				t.Fatalf("err = %v, want it to wrap the ESI error and not be bad input", err)
			}
			prefix := strings.ReplaceAll(tc.name, "_", " ") + ": "
			if want := prefix + notEmpty.Error(); err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}

// An unknown character is not found, said as it always was, and nothing is
// opened or called.
func TestStructureOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	for _, tc := range structureCalls {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			raw := strings.Replace(tc.input, `"characterId":7`, `"characterId":999`, 1)
			_, err := run(t, service(client, &opened), tc.name, raw)
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want character.ErrNotFound", err)
			}
			want := strings.ReplaceAll(tc.name, "_", " ") + " for character 999: character not found"
			if err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if len(opened) != 0 || len(client.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
			}
		})
	}
}

// Each operation's open failure says what it was doing, and no ESI call is made.
func TestStructureOperations_OpenFailureIsWrappedAndNothingIsCalled(t *testing.T) {
	client := &fakeESI{}
	s := fleet.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{}, &names{}, &names{})
	for _, tc := range structureCalls {
		_, err := run(t, s, tc.name, tc.input)
		if want := strings.ReplaceAll(tc.name, "_", " ") + ": boom"; !errors.Is(err, errBoom) || err.Error() != want {
			t.Errorf("%s: err = %v, want %q wrapping the open error", tc.name, err, want)
		}
	}
	if len(client.calls) != 0 {
		t.Errorf("calls = %v, want none", client.calls)
	}
}
