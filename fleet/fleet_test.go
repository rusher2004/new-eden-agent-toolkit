package fleet_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/fleet"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

// names answers the type, system and station lookups from fixed maps and
// records the IDs it was asked for; an ID not in the maps is a miss.
type names struct {
	typeIDs, systemIDs, stationIDs [][]int64
}

func (n *names) TypeNames(_ context.Context, ids []int64) map[int64]string {
	n.typeIDs = append(n.typeIDs, ids)
	return map[int64]string{587: "Rifter"}
}

func (n *names) SystemNames(_ context.Context, ids []int64) map[int64]string {
	n.systemIDs = append(n.systemIDs, ids)
	return map[int64]string{30000142: "Jita"}
}

func (n *names) StationNames(_ context.Context, ids []int64) map[int64]string {
	n.stationIDs = append(n.stationIDs, ids)
	return map[int64]string{60003760: "Jita IV - Moon 4 - Caldari Navy Assembly Plant"}
}

// fakeESI answers the fleet calls with fixed data and records every call with
// its arguments; err is returned by every call.
type fakeESI struct {
	err error

	calls []string
}

func ptr[T any](v *T) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("&%v", *v)
}

func (f *fakeESI) CharacterFleet(context.Context) (*esiapi.CharactersCharacterIdFleetGet, error) {
	f.calls = append(f.calls, "CharacterFleet")
	return &esiapi.CharactersCharacterIdFleetGet{FleetId: 1000, FleetBossId: 100, Role: "fleet_commander", SquadId: 10, WingId: 20}, f.err
}

func (f *fakeESI) FleetInfo(_ context.Context, fleetID int64) (*esiapi.FleetsFleetIdGet, error) {
	f.calls = append(f.calls, fmt.Sprintf("FleetInfo(%d)", fleetID))
	return &esiapi.FleetsFleetIdGet{IsFreeMove: true, IsRegistered: true, IsVoiceEnabled: true, Motd: "Form up on grid"}, f.err
}

func (f *fakeESI) UpdateFleet(_ context.Context, fleetID int64, isFreeMove *bool, motd *string) error {
	f.calls = append(f.calls, fmt.Sprintf("UpdateFleet(%d|%s|%s)", fleetID, ptr(isFreeMove), ptr(motd)))
	return f.err
}

func (f *fakeESI) FleetMembers(_ context.Context, fleetID int64) ([]esiapi.FleetsFleetIdMembersGetInner, error) {
	f.calls = append(f.calls, fmt.Sprintf("FleetMembers(%d)", fleetID))
	station := int64(60003760)
	return []esiapi.FleetsFleetIdMembersGetInner{
		{CharacterId: 100, JoinTime: time.Date(2026, 8, 1, 19, 0, 0, 0, time.UTC), Role: "squad_member", RoleName: "Squad Member",
			ShipTypeId: 587, SolarSystemId: 30000142, SquadId: 10, StationId: &station, TakesFleetWarp: true, WingId: 20},
		{CharacterId: 101, Role: "fleet_commander", ShipTypeId: 999, SolarSystemId: 30000999},
	}, f.err
}

func (f *fakeESI) InviteFleetMember(_ context.Context, fleetID, characterID int64, role string, wingID, squadID *int64) error {
	f.calls = append(f.calls, fmt.Sprintf("InviteFleetMember(%d|%d|%s|%s|%s)", fleetID, characterID, role, ptr(wingID), ptr(squadID)))
	return f.err
}

func (f *fakeESI) MoveFleetMember(_ context.Context, fleetID, memberID int64, role string, wingID, squadID *int64) error {
	f.calls = append(f.calls, fmt.Sprintf("MoveFleetMember(%d|%d|%s|%s|%s)", fleetID, memberID, role, ptr(wingID), ptr(squadID)))
	return f.err
}

func (f *fakeESI) KickFleetMember(_ context.Context, fleetID, memberID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("KickFleetMember(%d|%d)", fleetID, memberID))
	return f.err
}

func (f *fakeESI) FleetWings(_ context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error) {
	f.calls = append(f.calls, fmt.Sprintf("FleetWings(%d)", fleetID))
	return []esiapi.FleetsFleetIdWingsGetInner{
		{Id: 20, Name: "Wing One", Squads: []esiapi.FleetsFleetIdWingsGetInnerSquadsInner{{Id: 10, Name: "Squad One"}, {Id: 11, Name: "Squad Two"}}},
		{Id: 21, Name: "Wing Two"},
	}, f.err
}

func (f *fakeESI) CreateFleetWing(_ context.Context, fleetID int64) (int64, error) {
	f.calls = append(f.calls, fmt.Sprintf("CreateFleetWing(%d)", fleetID))
	return 20, f.err
}

func (f *fakeESI) RenameFleetWing(_ context.Context, fleetID, wingID int64, name string) error {
	f.calls = append(f.calls, fmt.Sprintf("RenameFleetWing(%d|%d|%s)", fleetID, wingID, name))
	return f.err
}

func (f *fakeESI) DeleteFleetWing(_ context.Context, fleetID, wingID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("DeleteFleetWing(%d|%d)", fleetID, wingID))
	return f.err
}

func (f *fakeESI) CreateFleetSquad(_ context.Context, fleetID, wingID int64) (int64, error) {
	f.calls = append(f.calls, fmt.Sprintf("CreateFleetSquad(%d|%d)", fleetID, wingID))
	return 10, f.err
}

func (f *fakeESI) RenameFleetSquad(_ context.Context, fleetID, squadID int64, name string) error {
	f.calls = append(f.calls, fmt.Sprintf("RenameFleetSquad(%d|%d|%s)", fleetID, squadID, name))
	return f.err
}

func (f *fakeESI) DeleteFleetSquad(_ context.Context, fleetID, squadID int64) error {
	f.calls = append(f.calls, fmt.Sprintf("DeleteFleetSquad(%d|%d)", fleetID, squadID))
	return f.err
}

func service(client *fakeESI, opened *[]int32) *fleet.Service {
	return fleet.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{}, &names{}, &names{})
}

// run decodes raw as an operation's input and runs it, returning the output
// JSON the way the adapters encode it.
func run(t *testing.T, s *fleet.Service, name, raw string) (string, error) {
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

func TestOperations_ReturnTheirFullOutputJSONAndMakeOneCall(t *testing.T) {
	for _, tc := range []struct {
		name, input, want, call string
	}{
		{"get_character_fleet", `{"characterId":7}`,
			`{"characterId":7,"fleetId":1000,"fleetBossId":100,"role":"fleet_commander","squadId":10,"wingId":20}`,
			"CharacterFleet"},
		{"get_fleet", `{"characterId":7,"fleetId":1000}`,
			`{"characterId":7,"fleetId":1000,"isFreeMove":true,"isRegistered":true,"isVoiceEnabled":true,"motd":"Form up on grid"}`,
			"FleetInfo(1000)"},
		{"update_fleet", `{"characterId":7,"fleetId":1000,"isFreeMove":true,"motd":"New MOTD"}`,
			`{"characterId":7,"fleetId":1000,"isFreeMove":true,"motd":"New MOTD"}`,
			"UpdateFleet(1000|&true|&New MOTD)"},
		{"invite_fleet_member", `{"characterId":7,"fleetId":1000,"inviteCharacterId":200,"role":"squad_member","wingId":20,"squadId":10}`,
			`{"characterId":7,"fleetId":1000,"inviteCharacterId":200,"role":"squad_member"}`,
			"InviteFleetMember(1000|200|squad_member|&20|&10)"},
		{"move_fleet_member", `{"characterId":7,"fleetId":1000,"memberId":200,"role":"squad_commander","wingId":20,"squadId":10}`,
			`{"characterId":7,"fleetId":1000,"memberId":200,"role":"squad_commander"}`,
			"MoveFleetMember(1000|200|squad_commander|&20|&10)"},
		{"kick_fleet_member", `{"characterId":7,"fleetId":1000,"memberId":200}`,
			`{"characterId":7,"fleetId":1000,"memberId":200}`,
			"KickFleetMember(1000|200)"},
	} {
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

// list_fleet_members names each ship, system and station the SDE knows; a miss
// leaves the name out, and a member with no station asks for none.
func TestMembers_NamesWhatTheSDEKnowsAndDropsMisses(t *testing.T) {
	client := &fakeESI{}
	n := &names{}
	s := fleet.New(func(context.Context, int32) (*fakeESI, error) { return client, nil }, registry{}, n, n)
	got, err := run(t, s, "list_fleet_members", `{"characterId":7,"fleetId":1000}`)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	want := `{"characterId":7,"fleetId":1000,"members":[` +
		`{"characterId":100,"joinTime":"2026-08-01T19:00:00Z","role":"squad_member","roleName":"Squad Member","shipTypeId":587,"shipTypeName":"Rifter",` +
		`"solarSystemId":30000142,"solarSystemName":"Jita","squadId":10,"stationId":60003760,"stationName":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","takesFleetWarp":true,"wingId":20},` +
		`{"characterId":101,"joinTime":"0001-01-01T00:00:00Z","role":"fleet_commander","roleName":"","shipTypeId":999,"solarSystemId":30000999,"squadId":0,"takesFleetWarp":false,"wingId":0}]}`
	if got != want {
		t.Errorf("output\n got %s\nwant %s", got, want)
	}
	if !slices.Equal(client.calls, []string{"FleetMembers(1000)"}) {
		t.Errorf("calls = %v, want one FleetMembers call", client.calls)
	}
	if len(n.typeIDs) != 1 || !slices.Equal(n.typeIDs[0], []int64{587, 999}) ||
		len(n.systemIDs) != 1 || !slices.Equal(n.systemIDs[0], []int64{30000142, 30000999}) ||
		len(n.stationIDs) != 1 || !slices.Equal(n.stationIDs[0], []int64{60003760}) {
		t.Errorf("lookups types %v systems %v stations %v, want each asked once with the members' IDs", n.typeIDs, n.systemIDs, n.stationIDs)
	}
}

// An empty fleet lists no members, as an empty array, not null.
func TestMembers_EmptyFleetIsAnEmptyArray(t *testing.T) {
	n := &names{}
	s := fleet.New(func(context.Context, int32) (*emptyMembers, error) { return &emptyMembers{}, nil }, registry{}, n, n)
	out, err := s.Members(context.Background(), fleet.ListFleetMembersInput{CharacterID: 7, FleetID: 1})
	if err != nil {
		t.Fatalf("Members: %v", err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if want := `{"characterId":7,"fleetId":1,"members":[]}`; string(b) != want {
		t.Errorf("output %s, want %s", b, want)
	}
}

// emptyMembers is a fakeESI whose fleet has no members.
type emptyMembers struct{ fakeESI }

func (*emptyMembers) FleetMembers(context.Context, int64) ([]esiapi.FleetsFleetIdMembersGetInner, error) {
	return nil, nil
}

// Omitted stays omitted: update_fleet passes exactly the settings given, and
// echoes only those.
func TestUpdate_PassesOnlyTheSettingsGiven(t *testing.T) {
	for _, tc := range []struct {
		name, input, want, call string
	}{
		{"only motd", `{"characterId":7,"fleetId":1000,"motd":"Hi"}`,
			`{"characterId":7,"fleetId":1000,"motd":"Hi"}`, "UpdateFleet(1000|nil|&Hi)"},
		{"only free move true", `{"characterId":7,"fleetId":1000,"isFreeMove":true}`,
			`{"characterId":7,"fleetId":1000,"isFreeMove":true}`, "UpdateFleet(1000|&true|nil)"},
		{"only free move false", `{"characterId":7,"fleetId":1000,"isFreeMove":false}`,
			`{"characterId":7,"fleetId":1000,"isFreeMove":false}`, "UpdateFleet(1000|&false|nil)"},
		{"both", `{"characterId":7,"fleetId":1000,"isFreeMove":false,"motd":"Hi"}`,
			`{"characterId":7,"fleetId":1000,"isFreeMove":false,"motd":"Hi"}`, "UpdateFleet(1000|&false|&Hi)"},
		{"neither", `{"characterId":7,"fleetId":1000}`,
			`{"characterId":7,"fleetId":1000}`, "UpdateFleet(1000|nil|nil)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			got, err := run(t, service(client, nil), "update_fleet", tc.input)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != tc.want || !slices.Equal(client.calls, []string{tc.call}) {
				t.Errorf("output %s calls %v, want %s and %q", got, client.calls, tc.want, tc.call)
			}
		})
	}
}

// Each of the four roles reaches ESI as given. A wing or squad left out
// reaches it absent (a 0 would name a wing that doesn't exist), and ESI's own
// refusal for a missing one is the error.
func TestInviteAndMove_PassEachRoleAndLeaveWingAndSquadAbsent(t *testing.T) {
	for _, role := range []string{"fleet_commander", "wing_commander", "squad_commander", "squad_member"} {
		t.Run("invite "+role+" without wing or squad", func(t *testing.T) {
			client := &fakeESI{}
			_, err := run(t, service(client, nil), "invite_fleet_member",
				`{"characterId":7,"fleetId":1000,"inviteCharacterId":200,"role":"`+role+`"}`)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if want := "InviteFleetMember(1000|200|" + role + "|nil|nil)"; !slices.Equal(client.calls, []string{want}) {
				t.Errorf("calls %v, want %q", client.calls, want)
			}
		})
		t.Run("move "+role+" with wing only", func(t *testing.T) {
			client := &fakeESI{}
			_, err := run(t, service(client, nil), "move_fleet_member",
				`{"characterId":7,"fleetId":1000,"memberId":200,"role":"`+role+`","wingId":20}`)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if want := "MoveFleetMember(1000|200|" + role + "|&20|nil)"; !slices.Equal(client.calls, []string{want}) {
				t.Errorf("calls %v, want %q", client.calls, want)
			}
		})
	}
}

// ESI's refusal comes back as an ordinary error, wrapped with the operation:
// a 403 for a character that isn't the fleet's boss, or a missing wing.
func TestOperations_ESIRefusalIsAnOrdinaryWrappedError(t *testing.T) {
	forbidden := errors.New("403 Forbidden: the character is not the fleet boss")
	for name, tc := range map[string]struct{ raw, prefix string }{
		"get_character_fleet": {`{"characterId":7}`, "get character fleet: "},
		"get_fleet":           {`{"characterId":7,"fleetId":1}`, "get fleet: "},
		"update_fleet":        {`{"characterId":7,"fleetId":1}`, "update fleet: "},
		"list_fleet_members":  {`{"characterId":7,"fleetId":1}`, "list fleet members: "},
		"invite_fleet_member": {`{"characterId":7,"fleetId":1,"inviteCharacterId":2,"role":"squad_commander"}`, "invite fleet member: "},
		"move_fleet_member":   {`{"characterId":7,"fleetId":1,"memberId":2,"role":"squad_member"}`, "move fleet member: "},
		"kick_fleet_member":   {`{"characterId":7,"fleetId":1,"memberId":2}`, "kick fleet member: "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, service(&fakeESI{err: forbidden}, nil), name, tc.raw)
			if !errors.Is(err, forbidden) || errors.Is(err, operation.ErrInvalidInput) {
				t.Fatalf("err = %v, want it to wrap the ESI error and not be bad input", err)
			}
			if want := tc.prefix + forbidden.Error(); err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}
}

// An invalid role is the caller's mistake, said as it always was, and found
// before the character is checked or any client is built or ESI called.
func TestInviteAndMove_InvalidRoleIsBadInputAndNothingIsOpened(t *testing.T) {
	const roles = "fleet_commander, wing_commander, squad_commander, squad_member"
	for _, role := range []string{"bogus_role", "", "Squad_Member"} {
		for _, tc := range []struct{ name, prefix, raw string }{
			{"invite_fleet_member", "invite fleet member", `{"characterId":7,"fleetId":1,"inviteCharacterId":2,"role":%q}`},
			{"move_fleet_member", "move fleet member", `{"characterId":7,"fleetId":1,"memberId":2,"role":%q}`},
			// An unknown character: the role is still checked first.
			{"invite_fleet_member", "invite fleet member", `{"characterId":999,"fleetId":1,"inviteCharacterId":2,"role":%q}`},
			{"move_fleet_member", "move fleet member", `{"characterId":999,"fleetId":1,"memberId":2,"role":%q}`},
		} {
			client := &fakeESI{}
			var opened []int32
			_, err := run(t, service(client, &opened), tc.name, fmt.Sprintf(tc.raw, role))
			if !errors.Is(err, operation.ErrInvalidInput) || errors.Is(err, character.ErrNotFound) {
				t.Errorf("%s role %q: err = %v, want bad input", tc.name, role, err)
				continue
			}
			if want := fmt.Sprintf("%s: invalid role %q, must be one of %s", tc.prefix, role, roles); err.Error() != want {
				t.Errorf("%s role %q: err = %q, want %q", tc.name, role, err, want)
			}
			if len(opened) != 0 || len(client.calls) != 0 {
				t.Errorf("%s role %q: opened %v and called %v, want nothing", tc.name, role, opened, client.calls)
			}
		}
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	for name, raw := range map[string]string{
		"get_character_fleet": `{"characterId":999}`,
		"get_fleet":           `{"characterId":999,"fleetId":1}`,
		"update_fleet":        `{"characterId":999,"fleetId":1}`,
		"list_fleet_members":  `{"characterId":999,"fleetId":1}`,
		"invite_fleet_member": `{"characterId":999,"fleetId":1,"inviteCharacterId":2,"role":"squad_member"}`,
		"move_fleet_member":   `{"characterId":999,"fleetId":1,"memberId":2,"role":"squad_member"}`,
		"kick_fleet_member":   `{"characterId":999,"fleetId":1,"memberId":2}`,
	} {
		t.Run(name, func(t *testing.T) {
			client := &fakeESI{}
			var opened []int32
			_, err := run(t, service(client, &opened), name, raw)
			if !errors.Is(err, character.ErrNotFound) {
				t.Fatalf("err = %v, want character.ErrNotFound", err)
			}
			if !strings.HasSuffix(err.Error(), " for character 999: character not found") {
				t.Errorf("err = %q, want it to end with the not-found text", err)
			}
			if len(opened) != 0 || len(client.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
			}
		})
	}
}

// Each operation's open failure says what it was doing, and no ESI call is made.
func TestOperations_OpenFailureIsWrappedAndNothingIsCalled(t *testing.T) {
	client := &fakeESI{}
	s := fleet.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{}, &names{}, &names{})
	for name, tc := range map[string]struct{ raw, want string }{
		"get_character_fleet": {`{"characterId":7}`, "get character fleet: boom"},
		"get_fleet":           {`{"characterId":7,"fleetId":1}`, "get fleet: boom"},
		"update_fleet":        {`{"characterId":7,"fleetId":1}`, "update fleet: boom"},
		"list_fleet_members":  {`{"characterId":7,"fleetId":1}`, "list fleet members: boom"},
		"invite_fleet_member": {`{"characterId":7,"fleetId":1,"inviteCharacterId":2,"role":"squad_member"}`, "invite fleet member: boom"},
		"move_fleet_member":   {`{"characterId":7,"fleetId":1,"memberId":2,"role":"squad_member"}`, "move fleet member: boom"},
		"kick_fleet_member":   {`{"characterId":7,"fleetId":1,"memberId":2}`, "kick fleet member: boom"},
	} {
		_, err := run(t, s, name, tc.raw)
		if !errors.Is(err, errBoom) || err.Error() != tc.want {
			t.Errorf("%s: err = %v, want %q wrapping the open error", name, err, tc.want)
		}
	}
	if len(client.calls) != 0 {
		t.Errorf("calls = %v, want none", client.calls)
	}
}

func TestOperations_KindsAndDescriptions(t *testing.T) {
	want := map[string]operation.Kind{
		"get_character_fleet": operation.Read, "get_fleet": operation.Read, "list_fleet_members": operation.Read,
		"update_fleet": operation.Write, "invite_fleet_member": operation.Write,
		"kick_fleet_member": operation.Write, "move_fleet_member": operation.Write,
		"list_fleet_wings": operation.Read, "create_fleet_wing": operation.Write, "rename_fleet_wing": operation.Write,
		"delete_fleet_wing": operation.Write, "create_fleet_squad": operation.Write,
		"rename_fleet_squad": operation.Write, "delete_fleet_squad": operation.Write,
	}
	for _, op := range service(&fakeESI{}, nil).Operations() {
		kind, ok := want[op.Name]
		if !ok {
			t.Errorf("unexpected operation %s", op.Name)
			continue
		}
		if op.Kind != kind {
			t.Errorf("%s kind = %v, want %v", op.Name, op.Kind, kind)
		}
		delete(want, op.Name)
		if kind == operation.Write && !strings.Contains(op.Description, "this changes state on EVE's server") {
			t.Errorf("%s description %q does not say it changes state on EVE's server", op.Name, op.Description)
		}
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}
