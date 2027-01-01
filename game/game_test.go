package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/game"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("upstream failure")

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

// fakeESI records every call with its arguments, in order; err is returned by
// every call.
type fakeESI struct {
	err   error
	calls []string
}

func ptr(p *int64) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprintf("&%d", *p)
}

func (f *fakeESI) SetAutopilotWaypoint(_ context.Context, destinationID int64, addToBeginning, clearOtherWaypoints bool) error {
	f.calls = append(f.calls, fmt.Sprintf("SetAutopilotWaypoint(%d|%v|%v)", destinationID, addToBeginning, clearOtherWaypoints))
	return f.err
}

func (f *fakeESI) OpenContractWindow(_ context.Context, contractID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("OpenContractWindow(%d)", contractID))
	return f.err
}

func (f *fakeESI) OpenInformationWindow(_ context.Context, targetID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("OpenInformationWindow(%d)", targetID))
	return f.err
}

func (f *fakeESI) OpenMarketDetailsWindow(_ context.Context, typeID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("OpenMarketDetailsWindow(%d)", typeID))
	return f.err
}

func (f *fakeESI) OpenNewMailWindow(_ context.Context, recipients []int64, subject, body string, toCorpOrAllianceID, toMailingListID *int64) error {
	f.calls = append(f.calls, fmt.Sprintf("OpenNewMailWindow(%v|%s|%s|%s|%s)", recipients, subject, body, ptr(toCorpOrAllianceID), ptr(toMailingListID)))
	return f.err
}

// service builds a Service over client; opened records the characters whose
// client was built and openErr, when set, fails building it.
func service(client *fakeESI, opened *[]int32, openErr error) *game.Service {
	return game.New(func(_ context.Context, id int32) (*fakeESI, error) {
		*opened = append(*opened, id)
		if openErr != nil {
			return nil, openErr
		}
		return client, nil
	}, registry{})
}

// run decodes raw as an operation's input and runs it, returning the output
// JSON the way the adapters encode it.
func run(t *testing.T, s *game.Service, name, raw string) (string, error) {
	t.Helper()
	for _, op := range s.Operations() {
		if op.Name != name {
			continue
		}
		in, err := op.Decode([]byte(raw))
		if err != nil {
			t.Fatalf("%s: decode %s: %v", name, raw, err)
		}
		out, err := op.Run(context.Background(), in)
		if err != nil {
			return "", err
		}
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("%s: marshal output: %v", name, err)
		}
		return string(b), nil
	}
	t.Fatalf("no operation %s", name)
	return "", nil
}

func TestOperations_AreAllWritesWithTheirDescriptions(t *testing.T) {
	want := map[string]string{
		"set_autopilot_waypoint":     "Set an autopilot waypoint on the given character's live EVE client — this changes the character's active autopilot route.",
		"open_contract_window":       "Open a contract window on the given character's live EVE client — this changes what's displayed on the character's screen.",
		"open_information_window":    "Open an information window on the given character's live EVE client — this changes what's displayed on the character's screen.",
		"open_market_details_window": "Open a market details window on the given character's live EVE client — this changes what's displayed on the character's screen.",
		"open_new_mail_window":       "Open a pre-filled new mail window on the given character's live EVE client — this changes what's displayed on the character's screen.",
	}
	ops := (&game.Service{}).Operations()
	if len(ops) != len(want) {
		t.Fatalf("%d operations, want %d", len(ops), len(want))
	}
	for _, op := range ops {
		if op.Kind != operation.Write || op.Description != want[op.Name] {
			t.Errorf("%s: kind %v, description %q; want Write and %q", op.Name, op.Kind, op.Description, want[op.Name])
		}
	}
}

func TestOperations_PassTheirInputsAndReturnTheirFullOutputJSON(t *testing.T) {
	for _, tc := range []struct {
		name, input, wantOut, wantCall string
	}{
		{"set_autopilot_waypoint", `{"characterId":7,"destinationId":30000142,"addToBeginning":true,"clearOtherWaypoints":false}`,
			`{"characterId":7,"destinationId":30000142,"addToBeginning":true,"clearOtherWaypoints":false}`,
			"SetAutopilotWaypoint(30000142|true|false)"},
		{"set_autopilot_waypoint", `{"characterId":7,"destinationId":30000142,"addToBeginning":false,"clearOtherWaypoints":true}`,
			`{"characterId":7,"destinationId":30000142,"addToBeginning":false,"clearOtherWaypoints":true}`,
			"SetAutopilotWaypoint(30000142|false|true)"},
		{"open_contract_window", `{"characterId":7,"contractId":5001}`,
			`{"characterId":7,"contractId":5001}`, "OpenContractWindow(5001)"},
		{"open_information_window", `{"characterId":7,"targetId":98000001}`,
			`{"characterId":7,"targetId":98000001}`, "OpenInformationWindow(98000001)"},
		{"open_market_details_window", `{"characterId":7,"typeId":587}`,
			`{"characterId":7,"typeId":587}`, "OpenMarketDetailsWindow(587)"},
		{"open_new_mail_window", `{"characterId":7,"recipients":[12345],"subject":"Subject","body":"Body","toCorpOrAllianceId":1000035}`,
			`{"characterId":7,"recipients":[12345],"subject":"Subject","body":"Body","toCorpOrAllianceId":1000035}`,
			"OpenNewMailWindow([12345]|Subject|Body|&1000035|nil)"},
		{"open_new_mail_window", `{"characterId":7,"recipients":[12345],"subject":"Subject","body":"Body","toMailingListId":2}`,
			`{"characterId":7,"recipients":[12345],"subject":"Subject","body":"Body","toMailingListId":2}`,
			"OpenNewMailWindow([12345]|Subject|Body|nil|&2)"},
		{"open_new_mail_window", `{"characterId":7,"recipients":[12345,6],"subject":"S","body":"B"}`,
			`{"characterId":7,"recipients":[12345,6],"subject":"S","body":"B"}`,
			"OpenNewMailWindow([12345 6]|S|B|nil|nil)"},
	} {
		t.Run(tc.name+" "+tc.input, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			got, err := run(t, service(client, &opened, nil), tc.name, tc.input)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != tc.wantOut {
				t.Errorf("output\n got %s\nwant %s", got, tc.wantOut)
			}
			if !slices.Equal(client.calls, []string{tc.wantCall}) || !slices.Equal(opened, []int32{7}) {
				t.Errorf("calls %v, opened %v; want [%s] and [7]", client.calls, opened, tc.wantCall)
			}
		})
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndOpensNothing(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"set_autopilot_waypoint", `{"characterId":999,"destinationId":1,"addToBeginning":false,"clearOtherWaypoints":false}`,
			"set autopilot waypoint for character 999: character not found"},
		{"open_contract_window", `{"characterId":999,"contractId":1}`, "open contract window for character 999: character not found"},
		{"open_information_window", `{"characterId":999,"targetId":1}`, "open information window for character 999: character not found"},
		{"open_market_details_window", `{"characterId":999,"typeId":1}`, "open market details window for character 999: character not found"},
		{"open_new_mail_window", `{"characterId":999,"recipients":[1],"subject":"s","body":"b"}`, "open new mail window for character 999: character not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			_, err := run(t, service(client, &opened, nil), tc.name, tc.input)
			if !errors.Is(err, character.ErrNotFound) || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q wrapping ErrNotFound", err, tc.want)
			}
			if len(opened) != 0 || len(client.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
			}
		})
	}
}

func TestOperations_OpenFailureIsWrappedAndMakesNoESICall(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"set_autopilot_waypoint", `{"characterId":7,"destinationId":1,"addToBeginning":false,"clearOtherWaypoints":false}`,
			"set autopilot waypoint: upstream failure"},
		{"open_contract_window", `{"characterId":7,"contractId":1}`, "open contract window: upstream failure"},
		{"open_information_window", `{"characterId":7,"targetId":1}`, "open information window: upstream failure"},
		{"open_market_details_window", `{"characterId":7,"typeId":1}`, "open market details window: upstream failure"},
		{"open_new_mail_window", `{"characterId":7,"recipients":[1],"subject":"s","body":"b"}`, "open new mail window: upstream failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			_, err := run(t, service(client, &opened, errBoom), tc.name, tc.input)
			if !errors.Is(err, errBoom) || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q wrapping the open error", err, tc.want)
			}
			if len(client.calls) != 0 {
				t.Errorf("called %v, want nothing", client.calls)
			}
		})
	}
}

func TestOperations_ESIFailureIsWrapped(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"set_autopilot_waypoint", `{"characterId":7,"destinationId":1,"addToBeginning":false,"clearOtherWaypoints":false}`,
			"set autopilot waypoint: upstream failure"},
		{"open_contract_window", `{"characterId":7,"contractId":1}`, "open contract window: upstream failure"},
		{"open_information_window", `{"characterId":7,"targetId":1}`, "open information window: upstream failure"},
		{"open_market_details_window", `{"characterId":7,"typeId":1}`, "open market details window: upstream failure"},
		{"open_new_mail_window", `{"characterId":7,"recipients":[1],"subject":"s","body":"b"}`, "open new mail window: upstream failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []int32
			_, err := run(t, service(&fakeESI{err: errBoom}, &opened, nil), tc.name, tc.input)
			if !errors.Is(err, errBoom) || err.Error() != tc.want {
				t.Fatalf("err = %v, want %q wrapping the ESI error", err, tc.want)
			}
		})
	}
}

func TestWaypoint_BothBooleansAreRequired(t *testing.T) {
	var op operation.Operation
	for _, o := range (&game.Service{}).Operations() {
		if o.Name == "set_autopilot_waypoint" {
			op = o
		}
	}
	for _, raw := range []string{
		`{"characterId":7,"destinationId":1,"clearOtherWaypoints":false}`,
		`{"characterId":7,"destinationId":1,"addToBeginning":false}`,
	} {
		if _, err := op.Decode([]byte(raw)); !errors.Is(err, operation.ErrInvalidInput) {
			t.Errorf("Decode(%s) = %v, want ErrInvalidInput", raw, err)
		}
	}
}

// Giving both mailing-group inputs is the caller's mistake: bad input, the old
// text for MCP, the flags' names for the CLI, and nothing opened or sent.
func TestOpenNewMail_BothMailingGroupsIsWordedBadInput(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	_, err := run(t, service(client, &opened, nil), "open_new_mail_window",
		`{"characterId":7,"recipients":[1],"subject":"s","body":"b","toCorpOrAllianceId":1000035,"toMailingListId":2}`)
	if !errors.Is(err, operation.ErrInvalidInput) {
		t.Fatalf("err = %v, want bad input", err)
	}
	const mcp = "open new mail window: toCorpOrAllianceId and toMailingListId are mutually exclusive, set at most one"
	if err.Error() != mcp {
		t.Errorf("MCP text %q, want %q", err.Error(), mcp)
	}
	const cliText = "open new mail window: --to-corp-or-alliance and --to-mailing-list are mutually exclusive, set at most one"
	if got := operation.ErrorText(err, flagNames{}); got != cliText {
		t.Errorf("CLI text %q, want %q", got, cliText)
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
	}
}

type flagNames struct{}

func (flagNames) Op(name string) string { return name }
func (flagNames) Input(_, field string) string {
	return map[string]string{"toCorpOrAllianceId": "--to-corp-or-alliance", "toMailingListId": "--to-mailing-list"}[field]
}
