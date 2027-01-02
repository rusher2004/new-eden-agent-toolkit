package commands_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	urfave "github.com/urfave/cli/v3"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/accesslist"
	"github.com/rusher2004/new-eden-agent-toolkit/alliance"
	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/calendar"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/cli"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/commands"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contact"
	"github.com/rusher2004/new-eden-agent-toolkit/contract"
	"github.com/rusher2004/new-eden-agent-toolkit/corporation"
	"github.com/rusher2004/new-eden-agent-toolkit/creds"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/factionwarfare"
	"github.com/rusher2004/new-eden-agent-toolkit/fitting"
	"github.com/rusher2004/new-eden-agent-toolkit/fleet"
	"github.com/rusher2004/new-eden-agent-toolkit/freelancejob"
	"github.com/rusher2004/new-eden-agent-toolkit/game"
	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/incursion"
	"github.com/rusher2004/new-eden-agent-toolkit/insurance"
	"github.com/rusher2004/new-eden-agent-toolkit/itemstats"
	"github.com/rusher2004/new-eden-agent-toolkit/killmail"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
	"github.com/rusher2004/new-eden-agent-toolkit/logistics"
	"github.com/rusher2004/new-eden-agent-toolkit/mail"
	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
	"github.com/rusher2004/new-eden-agent-toolkit/mercenaryden"
	"github.com/rusher2004/new-eden-agent-toolkit/militarycampaign"
	"github.com/rusher2004/new-eden-agent-toolkit/mining"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/planet"
	"github.com/rusher2004/new-eden-agent-toolkit/project"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/search"
	"github.com/rusher2004/new-eden-agent-toolkit/server"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/skinr"
	"github.com/rusher2004/new-eden-agent-toolkit/sovereignty"
	"github.com/rusher2004/new-eden-agent-toolkit/sso"
	"github.com/rusher2004/new-eden-agent-toolkit/structure"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
	"github.com/rusher2004/new-eden-agent-toolkit/wallet"
	"github.com/rusher2004/new-eden-agent-toolkit/war"
)

func TestCLIPathsCoverOperations(t *testing.T) {
	table := cli.DefaultTable()
	seen := map[string]string{}
	for _, op := range commands.Catalog() {
		if strings.TrimSpace(op.Description) == "" {
			t.Errorf("%s has no description", op.Name)
		}
		cmd, ok := table.Commands[op.Name]
		if !ok {
			t.Errorf("%s has no entry in the cli table", op.Name)
			continue
		}
		path := cmd.Path
		if len(path) < 2 {
			t.Errorf("%s: path %q needs a group and a leaf", op.Name, path)
			continue
		}
		// Operations may share a path when their owner flags tell them apart.
		key := strings.TrimSpace(strings.Join(path, " ") + " " + cmd.Owner)
		if other, dup := seen[key]; dup {
			t.Errorf("%s and %s share the path and owner %q", other, op.Name, key)
		}
		seen[key] = op.Name
		for i := 1; i < len(path); i++ {
			group := strings.Join(path[:i], " ")
			if strings.TrimSpace(table.Groups[group]) == "" {
				t.Errorf("%s: group %q has no help in the cli table", op.Name, group)
			}
		}
	}
}

type parityIn struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character"`
}

type parityItem struct {
	TypeID   int64  `json:"typeId"`
	TypeName string `json:"typeName,omitempty"`
}

type parityOut struct {
	CharacterID int32        `json:"characterId"`
	Name        string       `json:"name"`
	Items       []parityItem `json:"items"`
	Missing     *int64       `json:"missing,omitempty"`
}

func parityOp() operation.Operation {
	return operation.New("parity_demo", "A demo for adapter parity.", operation.Read,
		func(_ context.Context, in parityIn) (parityOut, error) {
			return parityOut{CharacterID: in.CharacterID, Name: "Pilot <&> \"quoted\"",
				Items: []parityItem{{TypeID: 34, TypeName: "Tritanium"}, {TypeID: 35}}}, nil
		})
}

func TestCLIAndMCPReturnTheSameJSON(t *testing.T) {
	table := cli.Table{
		Commands: map[string]cli.Command{"parity_demo": {Path: []string{"parity", "demo"}}},
		Groups:   map[string]string{"parity": "parity demo"},
	}
	ops := []operation.Operation{parityOp()}
	got := throughCLI(t, table, ops, "parity", "demo", "--character", "7")
	if want := throughMCP(t, ops, "parity_demo", map[string]any{"characterId": 7}); got != want {
		t.Errorf("CLI JSON %s differs from MCP JSON %s", got, want)
	}
}

// throughCLI runs the command args name, built from table over ops, and
// returns the JSON line it wrote. Anything on stderr fails the test.
func throughCLI(t *testing.T, table cli.Table, ops []operation.Operation, args ...string) string {
	t.Helper()
	return throughCLIOnly(t, table, ops, ops, args...)
}

// throughCLIOnly is throughCLI with the command text described from describe
// (which must hold every operation the text refers to) and only run's
// operations behind the commands.
func throughCLIOnly(t *testing.T, table cli.Table, describe, run []operation.Operation, args ...string) string {
	t.Helper()
	cmds, err := cli.Build(table, describe, func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return run, func() error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var stdout, stderr bytes.Buffer
	root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &stdout, ErrWriter: &stderr,
		ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
	if err := root.Run(context.Background(), append([]string{"neat"}, args...)); err != nil {
		t.Fatalf("cli run %v: %v (stderr %q)", args, err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("cli run %v: stderr = %q, want empty", args, stderr.String())
	}
	return strings.TrimSuffix(stdout.String(), "\n")
}

// waitServer waits for ss to end after its client closed. The in-memory pipe
// is unbuffered, and a reply of some sizes fills the client's read buffer just
// before its trailing newline: the client then has the whole reply and may
// close before the server has written that newline. That closed pipe is not a
// failure.
func waitServer(t *testing.T, ss *mcpsdk.ServerSession) {
	t.Helper()
	if err := ss.Wait(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("wait server: %v", err)
	}
}

// throughMCP calls tool on a server holding ops and returns the JSON text of
// its result, after checking that the structured content is the same value.
func throughMCP(t *testing.T, ops []operation.Operation, tool string, args map[string]any) string {
	t.Helper()
	ctx := context.Background()
	s := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "neat", Version: "test"}, nil)
	mcp.Register(s, ops)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
		waitServer(t, ss)
	})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", tool, err)
	}
	if res.IsError || len(res.Content) != 1 {
		t.Fatalf("CallTool %s result = %+v", tool, res)
	}
	text, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("%s: content is %T, want *TextContent", tool, res.Content[0])
	}
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("%s: marshal structured content: %v", tool, err)
	}
	if string(structured) != text.Text {
		t.Errorf("%s: structured content %s differs from text %s", tool, structured, text.Text)
	}
	return text.Text
}

// Fakes for the parity test. Each embeds a nil *esi.Client to satisfy the
// services' whole ESI interface: a call other than the overridden ones panics.
type fakePublicESI struct{ *esi.Client }

func (fakePublicESI) CharacterDetail(_ context.Context, id int64) (*esiapi.CharactersDetail, error) {
	return &esiapi.CharactersDetail{Name: "Pilot <&> " + strconv.FormatInt(id, 10), CorporationId: 98000001, RaceId: 1, BloodlineId: 5}, nil
}

func (fakePublicESI) Alliances(context.Context) ([]int64, error) {
	return []int64{99000001, 99000002}, nil
}

func (fakePublicESI) AllianceDetail(_ context.Context, id int64) (*esiapi.AlliancesDetail, error) {
	faction := int64(500001)
	return &esiapi.AlliancesDetail{Name: "Alliance <&> " + strconv.FormatInt(id, 10), Ticker: "ALLY", FactionId: &faction}, nil
}

func (fakePublicESI) AllianceCorporations(_ context.Context, id int64) ([]int64, error) {
	return []int64{id + 1, id + 2}, nil
}

func (fakePublicESI) AllianceIcons(context.Context, int64) (*esiapi.AlliancesAllianceIdIconsGet, error) {
	url := "https://images.evetech.net/a.png"
	return &esiapi.AlliancesAllianceIdIconsGet{Px128x128: &url}, nil
}

func (fakePublicESI) SovereigntyCampaigns(context.Context) ([]esiapi.SovereigntyCampaignsGetInner, error) {
	return []esiapi.SovereigntyCampaignsGetInner{{CampaignId: 12345, ConstellationId: 20000001, SolarSystemId: 30000001, EventType: "tcu_defense"}}, nil
}

func (fakePublicESI) SovereigntySystems(context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error) {
	return []esiapi.SovereigntySystemsSolarsystem{
		{SolarSystemId: 30000001, Claim: esiapi.SovereigntySystemsSolarsystemClaim{
			Faction: &esiapi.Faction{Faction: &esiapi.SovereigntySystemsFaction{FactionId: 500001}},
		}},
	}, nil
}

func (fakePublicESI) DogmaAttributes(context.Context) ([]int64, error) {
	return []int64{1, 2, 3}, nil
}

func (fakePublicESI) DogmaAttributeDetail(_ context.Context, id int64) (*esiapi.DogmaAttributesAttributeIdGet, error) {
	name := "Attribute " + strconv.FormatInt(id, 10)
	return &esiapi.DogmaAttributesAttributeIdGet{AttributeId: id, Name: &name}, nil
}

func (fakePublicESI) DogmaEffects(context.Context) ([]int64, error) {
	return []int64{10, 20}, nil
}

func (fakePublicESI) DogmaEffectDetail(_ context.Context, id int64) (*esiapi.DogmaEffectsEffectIdGet, error) {
	name := "Effect " + strconv.FormatInt(id, 10)
	return &esiapi.DogmaEffectsEffectIdGet{EffectId: id, Name: &name, Modifiers: []esiapi.DogmaEffectsEffectIdGetModifiersInner{{Func: "ItemModifier"}}}, nil
}

func (fakePublicESI) DogmaDynamicItemDetail(context.Context, int64, int64) (*esiapi.DogmaDynamicItemsTypeIdItemIdGet, error) {
	return &esiapi.DogmaDynamicItemsTypeIdItemIdGet{
		CreatedBy: 100, MutatorTypeId: 588, SourceTypeId: 587,
		DogmaAttributes: []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaAttributesInner{{AttributeId: 1, Value: 10.5}},
		DogmaEffects:    []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaEffectsInner{{EffectId: 5, IsDefault: true}},
	}, nil
}

func (fakePublicESI) Status(context.Context) (*esiapi.Status, error) {
	return &esiapi.Status{Players: 23456, ServerVersion: "1234567", StartTime: time.Date(2026, 7, 25, 11, 0, 0, 0, time.UTC), Vip: true}, nil
}

func (fakePublicESI) MetaChangelog(context.Context) (*esiapi.MetaChangelog, error) {
	return &esiapi.MetaChangelog{Changelog: map[string][]esiapi.MetaChangelogEntry{
		"2026-07-01": {{CompatibilityDate: "2026-07-01", Description: "Added a thing", Method: "GET", Path: "/foo", Type: "added"}},
	}}, nil
}

func (fakePublicESI) MetaCompatibilityDates(context.Context) (*esiapi.MetaCompatibilityDates, error) {
	return &esiapi.MetaCompatibilityDates{CompatibilityDates: []string{"2026-01-01", "2026-07-01"}}, nil
}

func (fakePublicESI) MetaName(context.Context) (*esiapi.MetaName, error) {
	return &esiapi.MetaName{Current: "ESI", History: []esiapi.MetaNameEntry{{Date: "2016-01-01", Name: "CREST"}}}, nil
}

func (fakePublicESI) MetaStatus(context.Context) (*esiapi.MetaStatus, error) {
	return &esiapi.MetaStatus{Routes: []esiapi.MetaStatusRoute{{Method: "GET", Path: "/status", Status: "green"}}}, nil
}

func (fakePublicESI) Wars(_ context.Context, maxWarID int64) ([]int64, error) {
	return []int64{5000 + maxWarID, 5001}, nil
}

func (fakePublicESI) WarDetail(_ context.Context, id int64) (*esiapi.WarsWarIdGet, error) {
	alliance := int64(99000001)
	return &esiapi.WarsWarIdGet{
		Id: id, Aggressor: esiapi.WarsWarIdGetAggressor{AllianceId: &alliance, IskDestroyed: 1000, ShipsKilled: 5},
		Declared: time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC), OpenForAllies: true,
	}, nil
}

func (fakePublicESI) WarKillmails(_ context.Context, id int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: id, KillmailHash: "war-hash-" + strconv.Itoa(int(page))}}, 4, nil
}

func (fakePublicESI) Incursions(context.Context) ([]esiapi.IncursionsGetInner, error) {
	return []esiapi.IncursionsGetInner{{ConstellationId: 20000001, FactionId: 500001, InfestedSolarSystems: []int64{30000001, 30000002}, StagingSolarSystemId: 30000001}}, nil
}

func (fakePublicESI) KillmailDetail(_ context.Context, id int64, hash string) (*esiapi.KillmailsKillmailIdKillmailHashGet, error) {
	moon := int64(40000001)
	factionID := int64(500001)
	return &esiapi.KillmailsKillmailIdKillmailHashGet{
		KillmailId: id, SolarSystemId: 30000001, MoonId: &moon,
		Attackers: []esiapi.KillmailsKillmailIdKillmailHashGetAttackersInner{{FactionId: &factionID, FinalBlow: true}},
		Victim:    esiapi.KillmailsKillmailIdKillmailHashGetVictim{ShipTypeId: 587, DamageTaken: int64(len(hash))},
	}, nil
}

func (fakePublicESI) InsurancePrices(context.Context) ([]esiapi.InsurancePricesGetInner, error) {
	return []esiapi.InsurancePricesGetInner{{TypeId: 587, Levels: []esiapi.InsurancePricesGetInnerLevelsInner{{Cost: 900, Payout: 450, Name: "Standard"}}}}, nil
}

type fakeMemberESI struct{ *esi.Client }

func (fakeMemberESI) CalendarEvents(context.Context) ([]esiapi.CharactersCharacterIdCalendarGetInner, error) {
	id, title := int64(456), "Fleet Op"
	return []esiapi.CharactersCharacterIdCalendarGetInner{{EventId: &id, Title: &title}}, nil
}

func (fakeMemberESI) CalendarEventDetail(_ context.Context, eventID int64) (*esiapi.CharactersCharacterIdCalendarEventIdGet, error) {
	return &esiapi.CharactersCharacterIdCalendarEventIdGet{OwnerName: "Test Corp", Title: "Event " + strconv.FormatInt(eventID, 10)}, nil
}

func (fakeMemberESI) CalendarEventAttendees(context.Context, int64) ([]esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner, error) {
	id := int64(998877)
	return []esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner{{CharacterId: &id}}, nil
}

func (fakeMemberESI) CharacterMailHeaders(context.Context, []int64, int64) ([]esiapi.CharactersCharacterIdMailGetInner, error) {
	id1, id2 := int64(200), int64(100)
	return []esiapi.CharactersCharacterIdMailGetInner{{MailId: &id1}, {MailId: &id2}}, nil
}

func (fakeMemberESI) CharacterMailLabels(context.Context) (*esiapi.CharactersCharacterIdMailLabelsGet, error) {
	total := int64(9)
	return &esiapi.CharactersCharacterIdMailLabelsGet{TotalUnreadCount: &total}, nil
}

func (fakeMemberESI) CharacterMailLists(context.Context) ([]esiapi.CharactersCharacterIdMailListsGetInner, error) {
	return []esiapi.CharactersCharacterIdMailListsGetInner{{MailingListId: 1, Name: "Test List"}}, nil
}

func (fakeMemberESI) CharacterMail(context.Context, int64) (*esiapi.CharactersCharacterIdMailMailIdGet, error) {
	body := "Hello there"
	return &esiapi.CharactersCharacterIdMailMailIdGet{Body: &body}, nil
}

func (fakeMemberESI) CharacterCSPACost(context.Context, []int64) (float64, error) {
	return 1000000, nil
}

func (fakeMemberESI) AccessLists(context.Context) ([]esiapi.CharactersAccessListsListingAccesslist, error) {
	return []esiapi.CharactersAccessListsListingAccesslist{{Id: 31}, {Id: 32}}, nil
}

func (fakeMemberESI) AccessListDetail(_ context.Context, id int64) (*esiapi.CharactersAccessListsDetail, error) {
	return &esiapi.CharactersAccessListsDetail{
		Name: "List <&> " + strconv.FormatInt(id, 10),
		Membership: esiapi.CharactersAccessListsDetailMembership{
			Corporations: []esiapi.CharactersAccessListsDetailCorporationentry{{CorporationId: 98000001, Access: "read"}},
		},
	}, nil
}

func (fakeMemberESI) CharacterSearch(_ context.Context, categories []string, search string, strict bool) (*esiapi.CharactersCharacterIdSearchGet, error) {
	return &esiapi.CharactersCharacterIdSearchGet{InventoryType: []int64{587}, Character: []int64{int64(len(categories)), int64(len(search))}}, nil
}

func (fakeMemberESI) CharacterKillmailsRecent(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: 11, KillmailHash: "from-character"}}, 2, nil
}

func (fakeMemberESI) CorporationKillmailsRecent(_ context.Context, corporationID int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: corporationID, KillmailHash: "from-corporation"}}, 6, nil
}

func (fakeMemberESI) CharacterContacts(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	blocked := true
	return []esiapi.CharactersCharacterIdContactsGetInner{{ContactId: 101, ContactType: "character", Standing: 5, IsBlocked: &blocked, LabelIds: []int64{1}}}, 2, nil
}

func (fakeMemberESI) CorporationContacts(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdContactsGetInner{{ContactId: corporationID, ContactType: "corporation", Standing: -5}}, 3, nil
}

func (fakeMemberESI) AllianceContacts(_ context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
	return []esiapi.AlliancesAllianceIdContactsGetInner{{ContactId: allianceID, ContactType: "alliance", Standing: 10}}, 4, nil
}

func (fakeMemberESI) CharacterContactLabels(context.Context) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: 1, LabelName: "from-character"}}, nil
}

func (fakeMemberESI) CorporationContactLabels(_ context.Context, corporationID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: corporationID, LabelName: "from-corporation"}}, nil
}

func (fakeMemberESI) AllianceContactLabels(_ context.Context, allianceID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: allianceID, LabelName: "from-alliance"}}, nil
}

func (fakeMemberESI) CorporationProjectListing(_ context.Context, corporationID int64, after, before string, limit int64, state string) ([]esiapi.CorporationsProjectsDetailProject, *esiapi.Cursor, error) {
	next := "next-" + after + before
	return []esiapi.CorporationsProjectsDetailProject{{Id: "p-" + strconv.FormatInt(corporationID, 10), Name: "Project <&> " + state, State: state, Progress: esiapi.CorporationsProjectsDetailProgress{Current: limit, Desired: 10}}},
		&esiapi.Cursor{After: &next}, nil
}

func (fakeMemberESI) CorporationProjectDetail(_ context.Context, corporationID int64, projectID string) (*esiapi.CorporationsProjectsDetail, error) {
	typeID, groupID, factionID, systemID, regionID := int64(587), int64(25), int64(500001), int64(30000001), int64(10000002)
	return &esiapi.CorporationsProjectsDetail{
		Configuration: esiapi.CorporationsProjectsDetailConfiguration{
			DamageShip: &esiapi.DamageShip{DamageShip: &esiapi.CorporationsProjectsDetailConfigurationdamageship{
				Identities: []esiapi.CorporationsProjectsDetailConfigurationdamageshipIdentitiesInner{{FactionId: &esiapi.FactionId{FactionId: &factionID}}},
				Ships: []esiapi.CorporationsProjectsDetailConfigurationdamageshipShipsInner{
					{TypeId: &esiapi.TypeId{TypeId: &typeID}}, {GroupId: &esiapi.GroupId{GroupId: &groupID}}},
				Locations: []esiapi.CorporationsProjectsDetailConfigurationcapturefwcomplexLocationsInner{
					{SolarSystemId: &esiapi.SolarSystemId{SolarSystemId: &systemID}}, {RegionId: &esiapi.RegionId{RegionId: &regionID}}},
			}},
		},
		Creator: esiapi.CorporationsProjectsDetailCreator{Id: corporationID, Name: "Creator <&>"},
		Id:      projectID, Name: "Detail " + projectID, State: "Active",
	}, nil
}

func (fakeMemberESI) CorporationProjectContributors(_ context.Context, corporationID int64, projectID string, after, before string, limit int64) ([]esiapi.CorporationsProjectsContributorsContributor, *esiapi.Cursor, error) {
	return []esiapi.CorporationsProjectsContributorsContributor{{Id: corporationID, Name: "Contributor " + projectID, Contributed: limit}}, nil, nil
}

func (fakeMemberESI) CorporationProjectContribution(_ context.Context, corporationID int64, projectID string, target int64) (*esiapi.CorporationsProjectsContribution, error) {
	return &esiapi.CorporationsProjectsContribution{Contributed: target}, nil
}

func (fakeMemberESI) CharacterFittings(context.Context) ([]esiapi.CharactersCharacterIdFittingsGetInner, error) {
	return []esiapi.CharactersCharacterIdFittingsGetInner{{
		FittingId: 1, ShipTypeId: 587, Name: "Fit <&>",
		Items: []esiapi.CharactersCharacterIdFittingsGetInnerItemsInner{{Flag: "HiSlot0", Quantity: 1, TypeId: 588}},
	}}, nil
}

func (fakeMemberESI) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	unallocated := int64(1000)
	return &esiapi.CharactersSkills{TotalSp: 5000000, UnallocatedSp: &unallocated,
		Skills: []esiapi.CharactersSkillsSkill{{SkillId: 3300, ActiveSkillLevel: 4, TrainedSkillLevel: 5, SkillpointsInSkill: 256000}}}, nil
}

func (fakeMemberESI) CharacterAttributes(context.Context) (*esiapi.CharactersCharacterIdAttributesGet, error) {
	return &esiapi.CharactersCharacterIdAttributesGet{Charisma: 20, Intelligence: 21, Memory: 22, Perception: 23, Willpower: 24}, nil
}

func (fakeMemberESI) CharacterSkillQueue(context.Context) ([]esiapi.CharactersSkillqueueSkill, error) {
	finish := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	return []esiapi.CharactersSkillqueueSkill{{SkillId: 3300, FinishedLevel: 5, QueuePosition: 0, FinishDate: &finish}}, nil
}

func (fakeMemberESI) UniverseStructureDetail(_ context.Context, id int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
	typeID := int64(35832)
	return &esiapi.UniverseStructuresStructureIdGet{
		Name: fmt.Sprintf("Structure %d", id), OwnerId: 98000001, SolarSystemId: 30000142, TypeId: &typeID,
		Position: &esiapi.UniverseStructuresStructureIdGetPosition{X: 1, Y: 2, Z: 3},
	}, nil
}

func marketIssued() time.Time { return time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC) }

func (fakeMemberESI) CharacterMarketOrders(context.Context) ([]esiapi.CharactersCharacterIdOrdersGetInner, error) {
	return []esiapi.CharactersCharacterIdOrdersGetInner{{
		Duration: 90, Issued: marketIssued(), LocationId: 60003760, OrderId: 101, Price: 5.5, Range: "region",
		RegionId: 10000002, TypeId: 34, VolumeRemain: 5, VolumeTotal: 10,
	}}, nil
}

func (fakeMemberESI) CharacterMarketOrderHistory(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdOrdersHistoryGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdOrdersHistoryGetInner{{
		Duration: 90, Issued: marketIssued(), LocationId: 60003760, OrderId: 102, Price: 5.5, Range: "region",
		RegionId: 10000002, State: "expired", TypeId: 34, VolumeTotal: 10,
	}}, 3, nil
}

func (fakeMemberESI) CorporationMarketOrders(_ context.Context, _ int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdOrdersGetInner{{
		Duration: 90, Issued: marketIssued(), IssuedBy: 9, LocationId: 60003760, OrderId: 103, Price: 5.5, Range: "region",
		RegionId: 10000002, TypeId: 34, VolumeRemain: 5, VolumeTotal: 10, WalletDivision: 1,
	}}, 2, nil
}

func (fakeMemberESI) CorporationMarketOrderHistory(_ context.Context, _ int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersHistoryGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdOrdersHistoryGetInner{{
		Duration: 90, Issued: marketIssued(), LocationId: 60003760, OrderId: 104, Price: 5.5, Range: "region",
		RegionId: 10000002, State: "cancelled", TypeId: 34, VolumeTotal: 10, WalletDivision: 2,
	}}, 1, nil
}

func (fakeMemberESI) StructureMarketOrders(_ context.Context, _ int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	return []esiapi.MarketsStructuresStructureIdGetInner{{
		Duration: 90, Issued: marketIssued(), LocationId: 1000000000001, MinVolume: 1, OrderId: 105, Price: 12.5, Range: "station",
		TypeId: 34, VolumeRemain: 250, VolumeTotal: 1000,
	}}, 2, nil
}

func (fakeMemberESI) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	home := int64(60003760)
	return &esiapi.CharactersCharacterIdClonesGet{
		HomeLocation: &esiapi.CharactersCharacterIdClonesGetHomeLocation{LocationId: &home},
		JumpClones:   []esiapi.CharactersCharacterIdClonesGetJumpClonesInner{{JumpCloneId: 1, LocationId: 60008494, LocationType: "station", Implants: []int64{19540}}},
	}, nil
}

func (fakeMemberESI) CharacterImplants(context.Context) ([]int64, error) {
	return []int64{19540, 19551}, nil
}

func (fakeMemberESI) CharacterLocation(context.Context) (*esiapi.CharactersLocation, error) {
	station := int64(60003760)
	return &esiapi.CharactersLocation{SolarSystemId: 30000142, StationId: &station}, nil
}

func (fakeMemberESI) CharacterOnline(context.Context) (*esi.CharacterOnlineStatus, error) {
	login := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	logins := int64(42)
	return &esi.CharacterOnlineStatus{Online: true, LastLogin: &login, Logins: &logins}, nil
}

func (fakeMemberESI) CharacterShip(context.Context) (*esiapi.CharactersShip, error) {
	return &esiapi.CharactersShip{ShipItemId: 1000000016991, ShipName: "My Rifter", ShipTypeId: 587}, nil
}

func (fakeMemberESI) CharacterFatigue(context.Context) (*esiapi.CharactersCharacterIdFatigueGet, error) {
	expires := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	return &esiapi.CharactersCharacterIdFatigueGet{JumpFatigueExpireDate: &expires}, nil
}

// The asset fakes put what they were asked for in the record they return, so
// a result says which operation ran and with what: an asset's item ID is the
// page (character) or corporation*1000+page (corporation), a position's X the
// number of item IDs asked about, a name spells the item IDs, a log's
// container the corporation*1000+page.
func (fakeMemberESI) Assets(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdAssetsGetInner{{ItemId: int64(max(page, 1)), TypeId: 587, LocationFlag: "Hangar", Quantity: 2}}, 4, nil
}

func (fakeMemberESI) CorporationAssets(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdAssetsGetInner{{ItemId: corporationID*1000 + int64(max(page, 1)), TypeId: 587, LocationFlag: "CorpSAG1", Quantity: 1, IsSingleton: true}}, 4, nil
}

func (fakeMemberESI) AssetLocations(_ context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	return []esiapi.CharactersCharacterIdAssetsLocationsPostInner{{ItemId: itemIDs[0], Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: float64(len(itemIDs))}}}, nil
}

func (fakeMemberESI) CorporationAssetLocations(_ context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	return []esiapi.CharactersCharacterIdAssetsLocationsPostInner{{ItemId: corporationID, Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: float64(len(itemIDs))}}}, nil
}

func (fakeMemberESI) AssetNames(_ context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	return []esiapi.CharactersCharacterIdAssetsNamesPostInner{{ItemId: itemIDs[0], Name: fmt.Sprintf("ship %v", itemIDs)}}, nil
}

func (fakeMemberESI) CorporationAssetNames(_ context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	return []esiapi.CharactersCharacterIdAssetsNamesPostInner{{ItemId: itemIDs[0], Name: fmt.Sprintf("corp %d item %v", corporationID, itemIDs)}}, nil
}

func (fakeMemberESI) CorporationContainerLogs(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdContainersLogsGetInner{{Action: "unlock", ContainerId: corporationID*1000 + int64(max(page, 1)), ContainerTypeId: 588}}, 4, nil
}

func (fakeMemberESI) WalletBalance(context.Context) (float64, error) { return 42.5, nil }

// The wallet fakes put what they were asked for in the record they return, so
// a result says which operation ran and with what: a journal entry's ID is the
// page (character) or corporation*1000+division*100+page (corporation), a
// transaction's the cursor (character) or corporation*1000+division*100+cursor.
func (fakeMemberESI) CharacterWalletJournal(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdWalletJournalGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdWalletJournalGetInner{{Id: int64(max(page, 1)), RefType: "player_donation"}}, 4, nil
}

func (fakeMemberESI) CharacterWalletTransactions(_ context.Context, fromID int64) ([]esiapi.CharactersCharacterIdWalletTransactionsGetInner, error) {
	return []esiapi.CharactersCharacterIdWalletTransactionsGetInner{{TransactionId: fromID, TypeId: 587}}, nil
}

func (fakeMemberESI) CorporationWallets(_ context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdWalletsGetInner, error) {
	return []esiapi.CorporationsCorporationIdWalletsGetInner{{Division: 1, Balance: float64(corporationID)}}, nil
}

func (fakeMemberESI) CorporationWalletJournal(_ context.Context, corporationID, division int64, page int32) ([]esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner{{Id: corporationID*1000 + division*100 + int64(max(page, 1)), RefType: "bounty_prizes"}}, 4, nil
}

func (fakeMemberESI) CorporationWalletTransactions(_ context.Context, corporationID, division, fromID int64) ([]esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner, error) {
	return []esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner{{TransactionId: corporationID*1000 + division*100 + fromID, TypeId: 587}}, nil
}

func (fakeMemberESI) CharacterTitles(context.Context) ([]esiapi.CharactersCharacterIdTitlesGetInner, error) {
	name := "Director"
	return []esiapi.CharactersCharacterIdTitlesGetInner{{Name: &name}}, nil
}

func (fakeMemberESI) CorporationMembers(_ context.Context, corporationID int64) ([]int64, error) {
	return []int64{corporationID, 7}, nil
}

func (fakeMemberESI) CharacterPlanets(context.Context) ([]esiapi.CharactersCharacterIdPlanetsGetInner, error) {
	return []esiapi.CharactersCharacterIdPlanetsGetInner{{PlanetId: 40000001, SolarSystemId: 30000001, PlanetType: "plasma"}}, nil
}

func (fakeMemberESI) CharacterPlanetDetail(_ context.Context, planetID int64) (*esiapi.CharactersCharacterIdPlanetsPlanetIdGet, error) {
	return &esiapi.CharactersCharacterIdPlanetsPlanetIdGet{
		Pins:   []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInner{{PinId: planetID, TypeId: 2254}},
		Routes: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetRoutesInner{{RouteId: 1, ContentTypeId: 2073}},
	}, nil
}

func (fakeMemberESI) CorporationCustomsOffices(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdCustomsOfficesGetInner, int32, error) {
	typeID := int64(2233)
	return []esiapi.CorporationsCorporationIdCustomsOfficesGetInner{{OfficeId: corporationID, SystemId: 30000001, TypeId: &typeID}}, 4, nil
}

func (fakeMemberESI) CharacterIndustryJobs(_ context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error) {
	status := "active"
	if includeCompleted {
		status = "delivered"
	}
	return []esiapi.CharactersCharacterIdIndustryJobsGetInner{{JobId: 1, BlueprintTypeId: 587, StationId: 60003760, Status: status}}, nil
}

func (fakeMemberESI) CorporationIndustryJobs(_ context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error) {
	status := "active"
	if includeCompleted {
		status = "delivered"
	}
	return []esiapi.CorporationsCorporationIdIndustryJobsGetInner{{JobId: corporationID, BlueprintTypeId: 588, LocationId: 1000000000001, Status: status}}, int32(max(page, 1)) + 1, nil
}

func (fakeMemberESI) CharacterBlueprints(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdBlueprintsGetInner{{ItemId: 11, TypeId: 950, Runs: int64(max(page, 1))}}, 4, nil
}

func (fakeMemberESI) CorporationBlueprints(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdBlueprintsGetInner{{ItemId: 12, TypeId: 951, LocationId: corporationID, Runs: int64(max(page, 1))}}, 4, nil
}

func (fakePublicESI) IndustryFacilities(context.Context) ([]esiapi.IndustryFacilitiesGetInner, error) {
	return []esiapi.IndustryFacilitiesGetInner{{FacilityId: 60003760, OwnerId: 1000035, RegionId: 10000002, SolarSystemId: 30000142, TypeId: 2502}}, nil
}

func (fakePublicESI) IndustrySystems(context.Context) ([]esiapi.IndustrySystemsGetInner, error) {
	return []esiapi.IndustrySystemsGetInner{{SolarSystemId: 30000142, CostIndices: []esiapi.IndustrySystemsGetInnerCostIndicesInner{{Activity: "manufacturing", CostIndex: 0.05}}}}, nil
}

// Route answers with the two systems asked about, so a result shows the
// route was for them.
func (fakePublicESI) Route(_ context.Context, origin, destination int64, _ []int64, _ []esiapi.RouteConnection, _ *string, _ *int64) ([]int64, error) {
	return []int64{origin, destination}, nil
}

// shipMember is a character who owns an Ark (item 500) with two Expanded
// Cargohold IIs fitted and 100 Liquid Ozone in its hold.
type shipMember struct {
	fakeMemberESI
	skills *esiapi.CharactersSkills // nil is fakeMemberESI's
}

func (m shipMember) CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error) {
	if m.skills != nil {
		return m.skills, nil
	}
	return m.fakeMemberESI.CharacterSkills(ctx)
}

func (shipMember) Assets(context.Context, int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	item := func(id, typeID, location int64, flag string, quantity int64, singleton bool) esiapi.CharactersCharacterIdAssetsGetInner {
		return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: location, LocationFlag: flag, Quantity: quantity, IsSingleton: singleton}
	}
	return []esiapi.CharactersCharacterIdAssetsGetInner{
		item(500, 28850, 60003760, "Hangar", 1, true),
		item(501, 1319, 500, "LoSlot0", 1, true),
		item(502, 1319, 500, "LoSlot1", 1, true),
		item(503, 16273, 500, "Cargo", 100, false),
	}, 1, nil
}

// shipOps builds the ship operations over a fixture SDE and a character who
// owns an Ark, recording which characters' clients were opened.
func shipOps(t *testing.T) (ops []operation.Operation, opened *[]int32) {
	t.Helper()
	opened = new([]int32)
	open := func(_ context.Context, id int32) (shipMember, error) {
		*opened = append(*opened, id)
		return shipMember{}, nil
	}
	return haulAndShipOps(t, open, onePilot{}), opened
}

// savedState is the config store or registry the operations are built over.
type savedState interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// haulAndShipOps builds the haul and ship operations, with the route,
// structure, logistics, clone, asset and account operations their text names.
func haulAndShipOps(t *testing.T, open func(context.Context, int32) (shipMember, error), store savedState) []operation.Operation {
	t.Helper()
	static := gatedSDE{sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))}
	public := func() hubMarketESI { return hubMarketESI{} }
	return slices.Concat(
		haul.New(open, public, store, numberedNames{}, static, "test-agent").Operations(),
		ship.New(open, store, static, "test-agent").Operations(),
		route.New(open, public, store, numberedNames{}, static, "test-agent").Operations(),
		structure.New(open, public, store, numberedNames{}, numberedNames{}, static, "test-agent", time.Now).Operations(),
		logistics.New(open, store, numberedNames{}, numberedNames{}, numberedNames{}, static, fixtureRouting(static), "test-agent").Operations(),
		clone.New(open, store, numberedNames{}, static, "test-agent").Operations(),
		character.NewAccounts(scopeCatalog{}, store, func(context.Context, int32) error { return errNoLogin }).Operations(),
		asset.New(open, store, numberedNames{}, numberedNames{}).Operations(),
	)
}

// fixtureRouting looks systems up in static.
func fixtureRouting(static gatedSDE) func() *route.Routing {
	return func() *route.Routing { return route.NewRouting("test-agent", static) }
}

// moveClock is the clock the overview and the jump clones are judged by: an
// hour before fakeMemberESI's jump fatigue runs out, and 16 hours after
// cloneMember's clone jump.
var moveClock = time.Date(2026, 11, 25, 11, 0, 0, 0, time.UTC)

// cloneMember is inventoryMember with a jump clone where it is docked, which it
// left by clone jump 16 hours before moveClock.
type cloneMember struct{ inventoryMember }

func (cloneMember) CharacterClones(context.Context) (*esiapi.CharactersCharacterIdClonesGet, error) {
	last := moveClock.Add(-16 * time.Hour)
	home := int64(60003760)
	return &esiapi.CharactersCharacterIdClonesGet{
		LastCloneJumpDate: &last,
		HomeLocation:      &esiapi.CharactersCharacterIdClonesGetHomeLocation{LocationId: &home},
		JumpClones: []esiapi.CharactersCharacterIdClonesGetJumpClonesInner{
			{JumpCloneId: 1, LocationId: 60008494, LocationType: "station", Implants: []int64{34}},
			{JumpCloneId: 2, LocationId: 60003760, LocationType: "station"}},
	}, nil
}

// inventoryMember is a character whose assets sit at station 60003760: a
// Rifter in its hangar and ten thousand Tritanium in the Rifter's cargo hold,
// and for a corporation one more Rifter.
type inventoryMember struct{ fakeMemberESI }

func (inventoryMember) Assets(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdAssetsGetInner{
		{ItemId: 10, TypeId: 587, LocationId: 60003760, LocationFlag: "Hangar", Quantity: 1, IsSingleton: true},
		{ItemId: 11, TypeId: 34, LocationId: 10, LocationFlag: "Cargo", Quantity: 10000},
	}, 1, nil
}

func (inventoryMember) CorporationAssets(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdAssetsGetInner{
		{ItemId: corporationID, TypeId: 587, LocationId: 60003760, LocationFlag: "CorpSAG1", Quantity: 1, IsSingleton: true},
	}, 1, nil
}

func (fakeMemberESI) CharacterMining(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdMiningGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdMiningGetInner{{Date: "2026-08-01", Quantity: int64(max(page, 1)), SolarSystemId: 30000001, TypeId: 1230}}, 4, nil
}

func (fakeMemberESI) CorporationMiningExtractions(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningExtractionsGetInner, int32, error) {
	return []esiapi.CorporationCorporationIdMiningExtractionsGetInner{{MoonId: 40000001, StructureId: corporationID}}, 4, nil
}

func (fakeMemberESI) CorporationMiningObservers(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversGetInner, int32, error) {
	return []esiapi.CorporationCorporationIdMiningObserversGetInner{{ObserverId: corporationID, ObserverType: "structure"}}, 4, nil
}

func (fakeMemberESI) CorporationMiningObserverDetail(_ context.Context, corporationID, observerID int64, page int32) ([]esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner, int32, error) {
	return []esiapi.CorporationCorporationIdMiningObserversObserverIdGetInner{{CharacterId: observerID, Quantity: int64(max(page, 1)), TypeId: 1230}}, 4, nil
}

func (fakeMemberESI) CharacterMercenaryDens(context.Context) ([]esiapi.CharactersStructuresMercenaryDensListingMercenaryden, error) {
	return []esiapi.CharactersStructuresMercenaryDensListingMercenaryden{{Id: 1001, PlanetId: 40000001}}, nil
}

func (fakeMemberESI) CharacterMercenaryDenDetail(_ context.Context, id int64) (*esiapi.CharactersStructuresMercenaryDensDetail, error) {
	return &esiapi.CharactersStructuresMercenaryDensDetail{
		Id: id, TypeId: 85230, State: "online",
		Skyhook: esiapi.CharactersStructuresMercenaryDensDetailSkyhook{CorporationId: 2, Id: 2001, PlanetId: 40000002},
	}, nil
}

func (fakeMemberESI) MercenaryTacticalOperations(context.Context) ([]esiapi.CharactersMercenaryTacticalOperationsListingOperation, error) {
	return []esiapi.CharactersMercenaryTacticalOperationsListingOperation{{Id: "op-1", MercenaryDenId: 1001}}, nil
}

func (fakeMemberESI) MercenaryTacticalOperationDetail(_ context.Context, id string) (*esiapi.CharactersMercenaryTacticalOperationsDetail, error) {
	return &esiapi.CharactersMercenaryTacticalOperationsDetail{DungeonTypeId: 30000, MercenaryDenId: 1001, State: id}, nil
}

func (fakeMemberESI) CorporationStructures(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdStructuresGetInner{{CorporationId: corporationID, StructureId: 1000000000001, SystemId: 30000142, TypeId: 35832, State: "shield_vulnerable"}}, 6, nil
}

func (fakeMemberESI) CorporationStarbases(_ context.Context, _ int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error) {
	moon := int64(40000001)
	return []esiapi.CorporationsCorporationIdStarbasesGetInner{{StarbaseId: 900, MoonId: &moon, SystemId: 30000142, TypeId: 16213}}, 2, nil
}

func (fakeMemberESI) CorporationStarbaseDetail(_ context.Context, _, _, _ int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error) {
	return &esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet{
		Anchor: "alliance_member", Fuels: []esiapi.CorporationsCorporationIdStarbasesStarbaseIdGetFuelsInner{{Quantity: 100, TypeId: 4312}},
	}, nil
}

func (fakeMemberESI) CorporationSkyhooks(context.Context, int64) ([]esiapi.CorporationsStructuresSkyhooksListingSkyhook, error) {
	return []esiapi.CorporationsStructuresSkyhooksListingSkyhook{{Id: 2001, PlanetId: 40000001}}, nil
}

func (fakeMemberESI) CorporationSkyhookDetail(_ context.Context, _, id int64) (*esiapi.CorporationsStructuresSkyhooksDetail, error) {
	return &esiapi.CorporationsStructuresSkyhooksDetail{
		Id: id, PlanetId: 40000001, State: "gathering_workforce",
		Reagents: []esiapi.CorporationsStructuresSkyhooksDetailReagent{{TypeId: 16274, SecuredStock: 10}},
	}, nil
}

func (fakeMemberESI) CorporationSovereigntyHubs(context.Context, int64) ([]esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub, error) {
	return []esiapi.CorporationsStructuresSovereigntyHubsListingSovereigntyhub{{Id: 3001, SolarSystemId: 30000142}}, nil
}

func (fakeMemberESI) CorporationSovereigntyHubDetail(_ context.Context, _, id int64) (*esiapi.CorporationsStructuresSovereigntyHubsDetail, error) {
	return &esiapi.CorporationsStructuresSovereigntyHubsDetail{
		Id: id, SolarSystemId: 30000142,
		Upgrades: []esiapi.CorporationsStructuresSovereigntyHubsDetailUpgrade{{PowerState: "online", TypeId: 81000}},
	}, nil
}

func (fakePublicESI) RaidableSkyhooks(context.Context) ([]esiapi.SkyhooksRaidableVulnerableskyhook, error) {
	return []esiapi.SkyhooksRaidableVulnerableskyhook{{PlanetId: 40000001, SolarSystemId: 30000142}}, nil
}

func (fakePublicESI) PlanetarySchematic(_ context.Context, id int64) (*esiapi.UniverseSchematicsSchematicIdGet, error) {
	return &esiapi.UniverseSchematicsSchematicIdGet{SchematicName: "Schematic " + strconv.FormatInt(id, 10), CycleTime: 1800}, nil
}

func (fakePublicESI) FwLeaderboards(context.Context) (*esiapi.FwLeaderboardsGet, error) {
	faction, amount := int64(500001), int64(10)
	return &esiapi.FwLeaderboardsGet{Kills: esiapi.FwLeaderboardsGetKills{
		ActiveTotal: []esiapi.FwLeaderboardsGetKillsActiveTotalInner{{FactionId: &faction, Amount: &amount}},
	}}, nil
}

func (fakePublicESI) FwCharacterLeaderboards(context.Context) (*esiapi.FwLeaderboardsCharactersGet, error) {
	pilot, amount := int64(2001), int64(20)
	return &esiapi.FwLeaderboardsCharactersGet{VictoryPoints: esiapi.FwLeaderboardsCharactersGetVictoryPoints{
		LastWeek: []esiapi.FwLeaderboardsCharactersGetVictoryPointsLastWeekInner{{CharacterId: &pilot, Amount: &amount}},
	}}, nil
}

func (fakePublicESI) FwCorporationLeaderboards(context.Context) (*esiapi.FwLeaderboardsCorporationsGet, error) {
	corp, amount := int64(3001), int64(30)
	return &esiapi.FwLeaderboardsCorporationsGet{Kills: esiapi.FwLeaderboardsCorporationsGetKills{
		Yesterday: []esiapi.FwLeaderboardsCorporationsGetKillsYesterdayInner{{CorporationId: &corp, Amount: &amount}},
	}}, nil
}

func (fakePublicESI) FwStats(context.Context) ([]esiapi.FwStatsGetInner, error) {
	return []esiapi.FwStatsGetInner{{FactionId: 500001, Pilots: 1000}, {FactionId: 500002, Pilots: 2000}}, nil
}

func (fakePublicESI) FwSystems(context.Context) ([]esiapi.FwSystemsGetInner, error) {
	return []esiapi.FwSystemsGetInner{{Contested: "contested", OccupierFactionId: 500001, OwnerFactionId: 500002, SolarSystemId: 30000142}}, nil
}

func (fakePublicESI) FwWars(context.Context) ([]esiapi.FwWarsGetInner, error) {
	return []esiapi.FwWarsGetInner{{AgainstId: 500002, FactionId: 500001}}, nil
}

func (fakeMemberESI) CharacterFwStats(context.Context) (*esiapi.CharactersCharacterIdFwStatsGet, error) {
	faction := int64(500001)
	return &esiapi.CharactersCharacterIdFwStatsGet{FactionId: &faction, Kills: esiapi.CharactersCharacterIdFwStatsGetKills{Total: 11}}, nil
}

func (fakeMemberESI) CorporationFwStats(_ context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdFwStatsGet, error) {
	pilots := corporationID * 10
	return &esiapi.CorporationsCorporationIdFwStatsGet{Pilots: &pilots, Kills: esiapi.CorporationsCorporationIdFwStatsGetKills{Total: 22}}, nil
}

// nextCursor is the cursor a cursor-paged fake returns: one only when the
// caller walked from an "after" cursor, so a command that sent none sees no
// next cursor.
func nextCursor(after string) *esiapi.Cursor {
	if after == "" {
		return nil
	}
	next := "next-" + after
	return &esiapi.Cursor{After: &next}
}

func (fakePublicESI) MilitaryCampaigns(context.Context) ([]esiapi.MilitaryCampaignsDetailCampaign, error) {
	return []esiapi.MilitaryCampaignsDetailCampaign{{Id: "camp-1", State: "Active", Progress: 12}}, nil
}

func (fakePublicESI) MilitaryCampaignDetail(_ context.Context, campaignID string) (*esiapi.MilitaryCampaignsDetail, error) {
	return &esiapi.MilitaryCampaignsDetail{Id: campaignID, State: "Completed", Progress: 30}, nil
}

func (fakePublicESI) MilitaryCampaignObjectives(_ context.Context, campaignID, after, before string, limit int64) ([]esiapi.MilitaryCampaignsObjectivesDetailObjective, *esiapi.Cursor, error) {
	id := fmt.Sprintf("%s/%s/%s/%d", campaignID, after, before, limit)
	return []esiapi.MilitaryCampaignsObjectivesDetailObjective{{Id: id, State: "Active"}}, nextCursor(after), nil
}

func (fakePublicESI) MilitaryCampaignObjectiveDetail(_ context.Context, campaignID, objectiveID string) (*esiapi.MilitaryCampaignsObjectivesDetail, error) {
	return &esiapi.MilitaryCampaignsObjectivesDetail{Id: objectiveID, State: "Done", Participants: esiapi.MilitaryCampaignsObjectivesDetailParticipants{Total: 10}}, nil
}

func (fakeMemberESI) CharacterMilitaryCampaignObjectives(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective, *esiapi.Cursor, error) {
	id := fmt.Sprintf("mine/%s/%s/%d", after, before, limit)
	return []esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective{{Id: id, CampaignId: "camp-1", Contributed: 42}}, nextCursor(after), nil
}

func (fakeMemberESI) CharacterMilitaryCampaignObjectiveParticipation(_ context.Context, objectiveID string) (*esiapi.CharactersMilitaryCampaignsObjectivesParticipation, error) {
	return &esiapi.CharactersMilitaryCampaignsObjectivesParticipation{Id: objectiveID, CampaignId: "camp-1", Contributed: 5}, nil
}

func (fakePublicESI) FreelanceJobDetail(_ context.Context, jobID string) (*esiapi.FreelanceJobsDetail, error) {
	return &esiapi.FreelanceJobsDetail{Id: jobID, Name: "Detail " + jobID, State: "Active", Details: esiapi.FreelanceJobsDetailDetails{Career: "Exploration"}}, nil
}

func (fakePublicESI) FreelanceJobsListing(_ context.Context, after, before string, limit, corporationID int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	name := fmt.Sprintf("board/%s/%s/%d/%d", after, before, limit, corporationID)
	return []esiapi.FreelanceJobsDetailFreelancejob{{Id: "job-1", Name: name, State: "Active"}}, nextCursor(after), nil
}

func (fakeMemberESI) CharacterFreelanceJobs(context.Context) ([]esiapi.FreelanceJobsDetailFreelancejob, error) {
	return []esiapi.FreelanceJobsDetailFreelancejob{{Id: "job-2", Name: "My Job", State: "Active"}}, nil
}

func (fakeMemberESI) CharacterFreelanceJobParticipation(_ context.Context, jobID string) (*esiapi.CharactersFreelanceJobsParticipation, error) {
	return &esiapi.CharactersFreelanceJobsParticipation{State: "committed", Contributed: 500}, nil
}

func (fakeMemberESI) CorporationFreelanceJobs(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	name := fmt.Sprintf("corp %d/%s/%s/%d", corporationID, after, before, limit)
	return []esiapi.FreelanceJobsDetailFreelancejob{{Id: "job-3", Name: name, State: "Active"}}, nextCursor(after), nil
}

func (fakeMemberESI) CorporationFreelanceJobParticipants(_ context.Context, corporationID int64, jobID string, after, before string, limit int64) ([]esiapi.CorporationsFreelanceJobsParticipantsParticipant, *esiapi.Cursor, error) {
	name := fmt.Sprintf("%s/%s/%s/%d", jobID, after, before, limit)
	return []esiapi.CorporationsFreelanceJobsParticipantsParticipant{{Id: 998879, Name: name, State: "committed", Contributed: 250}}, nextCursor(after), nil
}

// numberedSkinrSDE names every SKINR component and slot after its number.
type numberedSkinrSDE struct{}

func (numberedSkinrSDE) SkinrComponent(_ context.Context, _ string, id int64) (sde.SkinrComponent, bool, error) {
	return sde.SkinrComponent{ID: id, Name: "component " + strconv.FormatInt(id, 10)}, true, nil
}

func (numberedSkinrSDE) SkinrSlot(_ context.Context, _ string, id int64) (sde.SkinrSlot, bool, error) {
	return sde.SkinrSlot{ID: id, Name: "slot " + strconv.FormatInt(id, 10)}, true, nil
}

func (fakePublicESI) SkinrDetail(_ context.Context, skinrID string) (*esiapi.CosmeticsSkinr, error) {
	return &esiapi.CosmeticsSkinr{
		Id: skinrID, Name: "Skin " + skinrID, ShipTypeId: 587, Tier: esiapi.CosmeticsSkinrTier{Level: 3},
		Layout: esiapi.CosmeticsSkinrLayout{PatternBlendMode: "normal", Slots: []esiapi.CosmeticsSkinrLayoutslot{
			{Id: 1, Configuration: esiapi.CosmeticsSkinrLayoutslotConfiguration{Nanocoating: &esiapi.Nanocoating{Nanocoating: &esiapi.CosmeticsSkinrSlotnanocoating{Id: 1254}}}},
		}},
	}, nil
}

func (fakePublicESI) ParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	id := fmt.Sprintf("public/%s/%s/%d", after, before, limit)
	return []esiapi.ParagonHubSkinrInternalItem{{Id: id, SkinrId: "s-1", Price: esiapi.CharactersParagonHubSkinrItemPrice{Plex: &esiapi.Plex{Plex: new(int64(100))}}}}, nextCursor(after), nil
}

func (fakeMemberESI) CharacterSkinrLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrItem, error) {
	return []esiapi.CharactersCosmeticsSkinrItem{{SkinrId: "skin-1", Activated: true, Unactivated: 2}}, nil
}

func (fakeMemberESI) CharacterSkinrComponentLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrComponentsItem, error) {
	return []esiapi.CharactersCosmeticsSkinrComponentsItem{
		{ComponentId: 1254, Type: "material", Runs: esiapi.CharactersCosmeticsSkinrComponentsItemRuns{Remaining: &esiapi.Remaining{Remaining: new(int64(3))}}},
	}, nil
}

func (fakeMemberESI) CharacterParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersParagonHubSkinrItem, *esiapi.Cursor, error) {
	id := fmt.Sprintf("posted/%s/%s/%d", after, before, limit)
	return []esiapi.CharactersParagonHubSkinrItem{{
		Id: id, Price: esiapi.CharactersParagonHubSkinrItemPrice{Isk: &esiapi.Isk{Isk: new(1000.0)}},
		Target: esiapi.CharactersParagonHubSkinrItemTarget{Public: &esiapi.Public{Public: new(true)}},
	}}, nextCursor(after), nil
}

func (fakeMemberESI) ParagonHubSkinrListingsForAlliance(_ context.Context, allianceID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	id := fmt.Sprintf("alliance %d/%s/%s/%d", allianceID, after, before, limit)
	return []esiapi.ParagonHubSkinrInternalItem{{Id: id}}, nextCursor(after), nil
}

func (fakeMemberESI) ParagonHubSkinrListingsForCorporation(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	id := fmt.Sprintf("corporation %d/%s/%s/%d", corporationID, after, before, limit)
	return []esiapi.ParagonHubSkinrInternalItem{{Id: id}}, nextCursor(after), nil
}

func (fakeMemberESI) ParagonHubSkinrListingsForCharacter(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	id := fmt.Sprintf("character/%s/%s/%d", after, before, limit)
	return []esiapi.ParagonHubSkinrInternalItem{{Id: id}}, nextCursor(after), nil
}

// numberedNames names every ID after its number.
type numberedNames struct{}

func (numberedNames) names(kind string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		out[id] = kind + " " + strconv.FormatInt(id, 10)
	}
	return out
}

func (n numberedNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("type", ids)
}

// TypeVolumes gives every type a packaged volume of 2 m³ and an assembled one
// of 10 m³.
func (numberedNames) TypeVolumes(_ context.Context, ids []int64) map[int64]universe.TypeVolume {
	out := map[int64]universe.TypeVolume{}
	for _, id := range ids {
		out[id] = universe.TypeVolume{PackagedVolume: 2, AssembledVolume: 10}
	}
	return out
}

func (n numberedNames) RaceNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("race", ids)
}

func (n numberedNames) BloodlineNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("bloodline", ids)
}

func (n numberedNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("faction", ids)
}

func (n numberedNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("system", ids)
}

func (n numberedNames) MoonNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("moon", ids)
}

func (n numberedNames) PlanetNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("planet", ids)
}

func (n numberedNames) RegionNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("region", ids)
}

func (n numberedNames) GroupNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("group", ids)
}

func (n numberedNames) ConstellationNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("constellation", ids)
}

func (n numberedNames) StationNames(_ context.Context, ids []int64) map[int64]string {
	return n.names("station", ids)
}

// scopeCatalog is a login flow that only lists scope groups; it can't log
// anyone in.
type scopeCatalog struct{}

var errNoLogin = errors.New("this test logs no one in")

func (scopeCatalog) ScopeGroups() []character.ScopeGroupInfo {
	return []character.ScopeGroupInfo{{Name: "basic", Description: "who & where", Default: true, Scopes: []string{"publicData"}}}
}
func (scopeCatalog) ScopesFor([]string) ([]string, error)                   { return nil, errNoLogin }
func (scopeCatalog) GrantedGroups([]string) []string                        { return nil }
func (scopeCatalog) GrantedScopes(context.Context, int32) ([]string, error) { return nil, errNoLogin }
func (scopeCatalog) AddCharacters(context.Context, character.LoginOptions) ([]character.LoginCharacter, error) {
	return nil, errNoLogin
}

func (onePilot) Update(func(*config.Config) error) ([]config.Change, error) {
	return nil, errors.New("this test saves nothing")
}

// marketOps builds the trade operations over fakes that record which client
// each call opened.
func marketOps(t *testing.T) (ops []operation.Operation, opened *[]int32) {
	t.Helper()
	opened = new([]int32)
	open := func(_ context.Context, id int32) (fakeMemberESI, error) {
		*opened = append(*opened, id)
		return fakeMemberESI{}, nil
	}
	return trade.New(open, func() fakePublicESI { return fakePublicESI{} }, onePilot{}, numberedNames{}, numberedNames{}, fakeStructureSDE{}, fakeRouting, "test-agent", time.Now).Operations(), opened
}

// market orders is one command for four operations: --region reads a
// region's order book (public), --character the character's own orders, and
// --corporation the corporation's, as the acting --character.
func TestCLI_MarketOrdersOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		want       string
		wantOpened []int32
	}{
		{"region", []string{"--region", "10000002", "--order-type", "buy"}, `"orderId":106`, nil},
		{"character", []string{"--character", "7"}, `"orderId":101`, []int32{7}},
		{"corporation", []string{"--corporation", "2", "--character", "7"}, `"orderId":103`, []int32{7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, opened := marketOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"market", "orders"}, tc.args...)...)
			if !strings.Contains(got, tc.want) {
				t.Errorf("output %s lacks %s", got, tc.want)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

// Two owners, or none, is a usage error naming the flags, before any client
// is opened.
func TestCLI_MarketOrdersWithTwoOwnersOrNoneIsUsageError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"region and corporation", []string{"--region", "10000002", "--order-type", "buy", "--corporation", "2", "--character", "7"}, []string{"--region"}},
		{"no owner", nil, []string{"--character", "--corporation", "--region"}},
		{"no owner, a page", []string{"--page", "2"}, []string{"--character", "--corporation", "--region"}},
		{"corporation without the acting character", []string{"--corporation", "2"}, []string{"--character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, opened := marketOps(t)
			stdout, stderr, code := exitOf(t, ops, append([]string{"market", "orders"}, tc.args...)...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
		})
	}
}

// market order-history is one command for two operations, --character or
// --corporation with the acting --character.
func TestCLI_MarketOrderHistoryOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"character", []string{"--character", "7"}, `"orderId":102`},
		{"corporation", []string{"--corporation", "2", "--character", "7"}, `"orderId":104`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, _ := marketOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"market", "order-history"}, tc.args...)...)
			if !strings.Contains(got, tc.want) {
				t.Errorf("output %s lacks %s", got, tc.want)
			}
		})
	}
	ops, _ := marketOps(t)
	if _, stderr, code := exitOf(t, ops, "market", "order-history"); code != 2 || !strings.Contains(stderr, "--character") || !strings.Contains(stderr, "--corporation") {
		t.Errorf("no owner: exit %d, stderr %q, want 2 naming both flags", code, stderr)
	}
}

// Operations of every migrated area, through the real command table and
// mcp.Register over the same fakes, return byte-for-byte the same JSON.
// Results whose text is worded per adapter (list_characters' account
// warnings) differ on purpose; one saved character has none.
func TestCLIAndMCPReturnTheSameJSON_EveryArea(t *testing.T) {
	member := func(context.Context, int32) (fakeMemberESI, error) { return fakeMemberESI{}, nil }
	public := func() fakePublicESI { return fakePublicESI{} }
	shipSDE := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))
	shipOwner := func(context.Context, int32) (shipMember, error) { return shipMember{}, nil }
	moveMember := func(context.Context, int32) (cloneMember, error) { return cloneMember{}, nil }
	moveNow := func() time.Time { return moveClock }
	shipParityOps := ship.New(shipOwner, onePilot{}, shipSDE, "test-agent").Operations()
	haulParityOps := haul.New(shipOwner, func() hubMarketESI { return hubMarketESI{} }, onePilot{}, numberedNames{}, shipSDE, "test-agent").Operations()
	ops := slices.Concat(
		alliance.New(public, numberedNames{}).Operations(),
		planet.New(member, public, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		sovereignty.New(public, numberedNames{}).Operations(),
		itemstats.New(public, numberedNames{}).Operations(),
		server.New(public).Operations(),
		war.New(public).Operations(),
		factionwarfare.New(member, public, onePilot{}, numberedNames{}).Operations(),
		militarycampaign.New(member, public, onePilot{}).Operations(),
		freelancejob.New(member, public, onePilot{}).Operations(),
		skinr.New(member, public, onePilot{}, numberedNames{}, numberedSkinrSDE{}, "test-agent").Operations(),
		incursion.New(public, numberedNames{}).Operations(),
		insurance.New(public, numberedNames{}).Operations(),
		killmail.New(member, public, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		search.New(member, onePilot{}, numberedNames{}).Operations(),
		accesslist.New(member, onePilot{}).Operations(),
		character.NewAccounts(scopeCatalog{}, onePilot{}, func(context.Context, int32) error { return errNoLogin }).Operations(),
		character.NewInfo(member, public, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		corporation.New(member, public, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		contract.New(func(context.Context, int32) (*fakeContractESI, error) { return &fakeContractESI{}, nil },
			func() *esi.Client { return nil }, onePilot{}, numberedNames{}).Operations(),
		contact.New(member, onePilot{}).Operations(),
		fitting.New(member, onePilot{}, numberedNames{}).Operations(),
		calendar.New(member, onePilot{}).Operations(),
		mail.New(member, onePilot{}).Operations(),
		project.New(member, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		skill.New(member, onePilot{}).Operations(),
		clone.New(moveMember, onePilot{}, numberedNames{}, shipSDE, "test-agent", clone.WithClock(moveNow)).Operations(),
		location.New(member, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		wallet.New(member, onePilot{}, numberedNames{}).Operations(),
		asset.New(member, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		mercenaryden.New(member, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		mining.New(member, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		build.New(member, public, onePilot{}, numberedNames{}, numberedNames{}, shipSDE, noPlans{}, "test-agent").Operations(),
		route.New(member, public, onePilot{}, numberedNames{}, fakeStructureSDE{}, "test-agent").Operations(),
		shipParityOps,
		haulParityOps,
		logistics.New(moveMember, onePilot{}, numberedNames{}, numberedNames{}, numberedNames{}, shipSDE, fixtureRouting(gatedSDE{shipSDE}), "test-agent",
			logistics.WithClock(moveNow)).Operations(),
		structure.New(member, public, onePilot{}, numberedNames{}, numberedNames{}, fakeStructureSDE{}, "test-agent", time.Now).Operations(),
		trade.New(member, public, onePilot{}, numberedNames{}, numberedNames{}, fakeStructureSDE{}, fakeRouting, "test-agent", time.Now).Operations(),
		universe.New(fakeUniverseSDE{}, public, "test-agent").Operations(),
	)

	for _, tc := range []struct {
		command string
		tool    string
		args    map[string]any
		// want is something only this operation over these fakes returns.
		want string
	}{
		{"character list", "list_characters", map[string]any{}, `"Test Pilot"`},
		{"character scope-groups", "list_scope_groups", map[string]any{}, `"basic"`},
		{"character get --character 9", "get_character", map[string]any{"characterId": 9}, `"race 1"`},
		{"character titles --character 7", "list_character_titles", map[string]any{"characterId": 7}, `"Director"`},
		{"corporation members --corporation 2 --character 7", "list_corporation_members",
			map[string]any{"corporationId": 2, "characterId": 7}, `[2,7]`},
		{"contract list --character 7", "list_character_contracts", map[string]any{"characterId": 7}, `"contractId":1,`},
		{"contract list --corporation 2 --character 7", "list_corporation_contracts",
			map[string]any{"corporationId": 2, "characterId": 7}, `"contractId":2,`},
		{"alliance list", "list_alliances", map[string]any{}, `[99000001,99000002]`},
		{"alliance get --alliance 99000001", "get_alliance", map[string]any{"allianceId": 99000001}, `"faction 500001"`},
		{"alliance corporations --alliance 99000001", "list_alliance_corporations", map[string]any{"allianceId": 99000001}, `[99000002,99000003]`},
		{"alliance icons --alliance 99000001", "get_alliance_icons", map[string]any{"allianceId": 99000001}, `"px128x128":"https://images.evetech.net/a.png"`},
		{"planet list --character 7", "list_character_planets", map[string]any{"characterId": 7}, `"planet 40000001"`},
		{"planet get --character 7 --planet 40000001", "get_character_planet",
			map[string]any{"characterId": 7, "planetId": 40000001}, `"type 2073"`},
		{"planet customs-offices --corporation 2 --character 7 --page 3", "list_corporation_customs_offices",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"totalPages":4`},
		{"planet schematic --schematic 90", "get_planetary_schematic", map[string]any{"schematicId": 90}, `"Schematic 90"`},
		{"dogma attribute list", "list_dogma_attributes", map[string]any{}, `"attributeIds":[1,2,3]`},
		{"dogma attribute get --attribute 9", "get_dogma_attribute", map[string]any{"attributeId": 9}, `"name":"Attribute 9"`},
		{"dogma effect list", "list_dogma_effects", map[string]any{}, `"effectIds":[10,20]`},
		{"dogma effect get --effect 50", "get_dogma_effect", map[string]any{"effectId": 50}, `"name":"Effect 50"`},
		{"dogma dynamic-item get --type 587 --item 9", "get_dogma_dynamic_item", map[string]any{"typeId": 587, "itemId": 9},
			`"mutatorTypeName":"type 588"`},
		{"haul ships", "list_haul_ships", map[string]any{}, `"class":"Jump Freighter"`},
		{"haul ships --character-ids 7 --classes Hauler", "list_haul_ships", map[string]any{"characterIds": []int{7}, "classes": []string{"Hauler"}}, `"ships":[]`},
		{"haul ships --corporation 98000001 --character 7", "list_haul_ships",
			map[string]any{"corporationId": 98000001, "corporationCharacterId": 7}, `"owner":"Test Pilot"`},
		{"haul compare-hulls --hulls Nomad --hulls Badger --pilot 7", "compare_haul_hulls",
			map[string]any{"hulls": []string{"Nomad", "Badger"}, "pilotId": 7}, `"pilotCanFly":false`},
		{"haul compare-hulls --classes Hauler", "compare_haul_hulls", map[string]any{"classes": []string{"Hauler"}}, `"name":"Badger"`},
		{"haul profile list", "list_haul_profiles", map[string]any{}, `"profiles":null`},
		{"server status", "get_status", map[string]any{}, `"players":23456`},
		{"server esi status", "get_esi_status", map[string]any{}, `"status":"green"`},
		{"server esi changelog", "get_esi_changelog", map[string]any{}, `"description":"Added a thing"`},
		{"server esi name", "get_esi_name", map[string]any{}, `"name":"CREST"`},
		{"server esi compatibility-dates", "list_esi_compatibility_dates", map[string]any{}, `"compatibilityDates":["2026-01-01","2026-07-01"]`},
		{"war list", "list_wars", map[string]any{}, `"warIds":[5000,5001]`},
		{"war list --max-war 4000", "list_wars", map[string]any{"maxWarId": 4000}, `"warIds":[9000,5001]`},
		{"war get --war 5000", "get_war", map[string]any{"warId": 5000}, `"openForAllies":true`},
		{"war killmails --war 5000 --page 2", "list_war_killmails", map[string]any{"warId": 5000, "page": 2},
			`"killmailHash":"war-hash-2"`},
		{"war killmails --war 5000", "list_war_killmails", map[string]any{"warId": 5000}, `"page":1,"totalPages":4`},
		{"faction-warfare stats --character 7", "get_character_fw_stats", map[string]any{"characterId": 7},
			`"factionName":"faction 500001","kills":{"lastWeek":0,"total":11,"yesterday":0}`},
		{"faction-warfare stats --corporation 2 --character 7", "get_corporation_fw_stats",
			map[string]any{"corporationId": 2, "characterId": 7}, `"kills":{"lastWeek":0,"total":22,"yesterday":0},"pilots":20`},
		{"faction-warfare faction-stats", "list_fw_stats", map[string]any{}, `"factionName":"faction 500002","kills":{"lastWeek":0,"total":0,"yesterday":0},"pilots":2000`},
		{"faction-warfare leaderboard factions", "get_fw_leaderboards", map[string]any{}, `{"amount":10,"factionId":500001,"factionName":"faction 500001"}`},
		{"faction-warfare leaderboard characters", "get_fw_character_leaderboards", map[string]any{}, `{"amount":20,"characterId":2001}`},
		{"faction-warfare leaderboard corporations", "get_fw_corporation_leaderboards", map[string]any{}, `{"amount":30,"corporationId":3001}`},
		{"faction-warfare systems", "list_fw_systems", map[string]any{}, `"solarSystemName":"system 30000142"`},
		{"faction-warfare wars", "list_fw_wars", map[string]any{}, `"againstFactionName":"faction 500002"`},
		{"military-campaign list", "list_military_campaigns", map[string]any{}, `"campaignId":"camp-1"`},
		{"military-campaign get --campaign camp-1", "get_military_campaign", map[string]any{"campaignId": "camp-1"}, `"state":"Completed"`},
		{"military-campaign objectives --campaign camp-1", "list_military_campaign_objectives",
			map[string]any{"campaignId": "camp-1"}, `"objectiveId":"camp-1///0"`},
		{"military-campaign objectives --campaign camp-1 --after a --limit 20", "list_military_campaign_objectives",
			map[string]any{"campaignId": "camp-1", "after": "a", "limit": 20}, `"objectiveId":"camp-1/a//20"`},
		{"military-campaign objectives --character 7 --before b", "list_character_military_campaign_objectives",
			map[string]any{"characterId": 7, "before": "b"}, `"objectiveId":"mine//b/0"`},
		{"military-campaign objective --campaign camp-1 --objective obj-1", "get_military_campaign_objective",
			map[string]any{"campaignId": "camp-1", "objectiveId": "obj-1"}, `"objectiveId":"obj-1"`},
		{"military-campaign participation --character 7 --objective obj-1", "get_character_military_campaign_objective_participation",
			map[string]any{"characterId": 7, "objectiveId": "obj-1"}, `"contributed":5`},
		{"freelance-job find", "list_freelance_jobs", map[string]any{}, `"name":"board///0/0"`},
		{"freelance-job find --corporation 98000001 --after a --before b --limit 40", "list_freelance_jobs",
			map[string]any{"corporationId": 98000001, "after": "a", "before": "b", "limit": 40}, `"name":"board/a/b/40/98000001","progress":{"current":0,"desired":0},"state":"Active"}],"nextAfter":"next-a"`},
		{"freelance-job list --character 7", "list_character_freelance_jobs", map[string]any{"characterId": 7}, `"name":"My Job"`},
		{"freelance-job list --corporation 2 --character 7 --after a", "list_corporation_freelance_jobs",
			map[string]any{"corporationId": 2, "characterId": 7, "after": "a"}, `"name":"corp 2/a//0"`},
		{"freelance-job get --job job-9", "get_freelance_job", map[string]any{"jobId": "job-9"}, `"name":"Detail job-9"`},
		{"freelance-job participation --character 7 --job job-9", "get_character_freelance_job_participation",
			map[string]any{"characterId": 7, "jobId": "job-9"}, `"contributed":500`},
		{"freelance-job participants --corporation 2 --character 7 --job job-9 --limit 10", "list_corporation_freelance_job_participants",
			map[string]any{"corporationId": 2, "characterId": 7, "jobId": "job-9", "limit": 10}, `"name":"job-9///10"`},
		{"skinr licenses --character 7", "list_character_skinr_licenses", map[string]any{"characterId": 7}, `"activated":true,"skinrId":"skin-1","unactivated":2`},
		{"skinr component-licenses --character 7", "list_character_skinr_component_licenses", map[string]any{"characterId": 7}, `"componentName":"component 1254"`},
		{"skinr get --skinr s9", "get_skinr", map[string]any{"skinrId": "s9"}, `"componentId":1254,"componentName":"component 1254","kind":"nanocoating","slotId":1,"slotName":"slot 1"`},
		{"skinr public-listings --after a --limit 20", "list_paragon_hub_skinr_listings", map[string]any{"after": "a", "limit": 20},
			`"listingId":"public/a//20"`},
		{"skinr posted-listings --character 7 --before b", "list_character_paragon_hub_skinr_listings", map[string]any{"characterId": 7, "before": "b"},
			`"listingId":"posted//b/0"`},
		{"skinr listings --character 7", "list_paragon_hub_skinr_listings_for_character", map[string]any{"characterId": 7}, `"listingId":"character///0"`},
		{"skinr listings --corporation 2 --character 7 --after a", "list_paragon_hub_skinr_listings_for_corporation",
			map[string]any{"corporationId": 2, "characterId": 7, "after": "a"}, `"listingId":"corporation 2/a//0"`},
		{"skinr listings --alliance 3 --character 7 --limit 5", "list_paragon_hub_skinr_listings_for_alliance",
			map[string]any{"allianceId": 3, "characterId": 7, "limit": 5}, `"listingId":"alliance 3///5"`},
		{"sovereignty campaigns", "list_sovereignty_campaigns", map[string]any{}, `"constellation 20000001"`},
		{"sovereignty systems", "list_sovereignty_systems", map[string]any{}, `"faction 500001"`},
		{"incursion list", "list_incursions", map[string]any{}, `"infestedSolarSystemNames":["system 30000001","system 30000002"]`},
		{"insurance prices", "list_insurance_prices", map[string]any{}, `"typeName":"type 587"`},
		{"search find --character 7 --search wanted --categories character --categories inventory_type --strict", "search_character",
			map[string]any{"characterId": 7, "search": "wanted", "categories": []string{"character", "inventory_type"}, "strict": true},
			`"inventoryTypeNames":["type 587"]`},
		{"access-list list --character 7", "list_access_lists", map[string]any{"characterId": 7}, `"accessListIds":[31,32]`},
		{"access-list get --character 7 --access-list 31", "get_access_list",
			map[string]any{"characterId": 7, "accessListId": 31}, `"entityId":98000001`},
		{"killmail list --character 7", "list_character_killmails_recent", map[string]any{"characterId": 7}, `"killmailHash":"from-character"`},
		{"killmail list --corporation 2 --character 7 --page 3", "list_corporation_killmails_recent",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"killmailHash":"from-corporation"`},
		{"killmail get --killmail 5 --killmail-hash abc", "get_killmail",
			map[string]any{"killmailId": 5, "killmailHash": "abc"}, `"moonName":"moon 40000001"`},
		{"fitting list --character 7", "list_character_fittings", map[string]any{"characterId": 7}, `"typeName":"type 588"`},
		{"calendar list --character 7", "list_calendar_events", map[string]any{"characterId": 7}, `"title":"Fleet Op"`},
		{"calendar get --character 7 --event 456", "get_calendar_event", map[string]any{"characterId": 7, "eventId": 456}, `"ownerName":"Test Corp"`},
		{"calendar attendees --character 7 --event 456", "list_calendar_event_attendees", map[string]any{"characterId": 7, "eventId": 456}, `"characterId":998877`},
		{"mail list --character 7", "list_character_mail", map[string]any{"characterId": 7}, `"nextLastMailId":100`},
		{"mail list --character 7 --label-ids 1 --label-ids 2 --last-mail 300", "list_character_mail",
			map[string]any{"characterId": 7, "labelIds": []int64{1, 2}, "lastMailId": 300}, `"nextLastMailId":100`},
		{"mail get --character 7 --mail 123", "get_character_mail", map[string]any{"characterId": 7, "mailId": 123}, `"body":"Hello there"`},
		{"mail label list --character 7", "get_character_mail_labels", map[string]any{"characterId": 7}, `"totalUnreadCount":9`},
		{"mail mailing-lists --character 7", "list_character_mail_lists", map[string]any{"characterId": 7}, `"mailingListId":1`},
		{"mail cspa-cost --character 7 --target-character-ids 998878", "get_character_cspa_cost",
			map[string]any{"characterId": 7, "targetCharacterIds": []int64{998878}}, `"cost":1000000`},
		{"project list --corporation 2 --character 7 --state Closed --after a --limit 5", "list_corporation_projects",
			map[string]any{"corporationId": 2, "characterId": 7, "state": "Closed", "after": "a", "limit": 5}, `"nextAfter":"next-a"`},
		{"project get --corporation 2 --character 7 --project abc", "get_corporation_project_detail",
			map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc"}, `"groupName":"group 25"`},
		{"project contributors --corporation 2 --character 7 --project abc --before b --limit 3", "list_corporation_project_contributors",
			map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc", "before": "b", "limit": 3}, `"name":"Contributor abc"`},
		{"project contribution --corporation 2 --character 7 --project abc --target-character 9", "get_corporation_project_contribution",
			map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc", "targetCharacterId": 9}, `"contributed":9`},
		{"skill list --character 7", "list_character_skills", map[string]any{"characterId": 7}, `"totalSp":5000000`},
		{"skill attributes --character 7", "get_character_attributes", map[string]any{"characterId": 7}, `"willpower":24`},
		{"skill queue --character 7", "list_character_skill_queue", map[string]any{"characterId": 7}, `"finishedLevel":5`},
		{"clone list --character 7", "get_character_clones", map[string]any{"characterId": 7}, `"homeLocationId":60003760`},
		{"clone implants --character 7", "list_character_implants", map[string]any{"characterId": 7}, `"implantTypeIds":[19540,19551]`},
		{"location get --character 7", "get_character_location", map[string]any{"characterId": 7},
			`"solarSystemName":"system 30000142","stationId":60003760,"stationName":"station 60003760"`},
		{"location online --character 7", "get_character_online", map[string]any{"characterId": 7}, `"logins":42`},
		{"location ship --character 7", "get_character_ship", map[string]any{"characterId": 7}, `"shipTypeName":"type 587"`},
		{"location fatigue --character 7", "get_character_fatigue", map[string]any{"characterId": 7}, `"jumpFatigueExpireDate":"2026-11-25T12:00:00Z"`},
		{"wallet balance --character 7", "get_wallet_balance", map[string]any{"characterId": 7}, `"balanceIsk":42.5`},
		{"wallet balance --corporation 2 --character 7", "list_corporation_wallets",
			map[string]any{"corporationId": 2, "characterId": 7}, `"wallets":[{"balanceIsk":2,"division":1}]`},
		{"wallet journal --character 7", "list_character_wallet_journal", map[string]any{"characterId": 7}, `"id":1,`},
		{"wallet journal --character 7 --page 3", "list_character_wallet_journal",
			map[string]any{"characterId": 7, "page": 3}, `"id":3,`},
		{"wallet journal --corporation 2 --character 7 --division 4 --page 3", "list_corporation_wallet_journal",
			map[string]any{"corporationId": 2, "characterId": 7, "division": 4, "page": 3}, `"id":2403,`},
		{"wallet transactions --character 7", "list_character_wallet_transactions",
			map[string]any{"characterId": 7}, `"transactionId":0,"typeId":587,"typeName":"type 587"`},
		{"wallet transactions --character 7 --from 50", "list_character_wallet_transactions",
			map[string]any{"characterId": 7, "fromId": 50}, `"transactionId":50,`},
		{"wallet transactions --corporation 2 --character 7 --division 4 --from 50", "list_corporation_wallet_transactions",
			map[string]any{"corporationId": 2, "characterId": 7, "division": 4, "fromId": 50}, `"transactionId":2450,`},
		{"asset list --character 7", "list_assets", map[string]any{"characterId": 7},
			`"typeId":587,"typeName":"type 587","volumeM3":4}]`},
		{"asset list --character 7 --page 3", "list_assets", map[string]any{"characterId": 7, "page": 3}, `"itemId":3,"locationFlag":"Hangar"`},
		{"asset list --corporation 2 --character 7", "list_corporation_assets",
			map[string]any{"corporationId": 2, "characterId": 7}, `"itemId":2001,"locationFlag":"CorpSAG1","locationId":0,"locationType":"","quantity":1,"typeId":587,"typeName":"type 587","volumeM3":10}]`},
		{"asset list --corporation 2 --character 7 --page 3", "list_corporation_assets",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"itemId":2003,`},
		{"asset locations lookup --character 7 --item-ids 5 --item-ids 6", "get_asset_locations",
			map[string]any{"characterId": 7, "itemIds": []int64{5, 6}}, `"locations":[{"itemId":5,"x":2,"y":0,"z":0}]`},
		{"asset locations lookup --corporation 2 --character 7 --item-ids 5 --item-ids 6 --item-ids 7", "get_corporation_asset_locations",
			map[string]any{"corporationId": 2, "characterId": 7, "itemIds": []int64{5, 6, 7}}, `"locations":[{"itemId":2,"x":3,"y":0,"z":0}]`},
		{"asset names lookup --character 7 --item-ids 5", "get_asset_names",
			map[string]any{"characterId": 7, "itemIds": []int64{5}}, `"names":[{"itemId":5,"name":"ship [5]"}]`},
		{"asset names lookup --corporation 2 --character 7 --item-ids 5", "get_corporation_asset_names",
			map[string]any{"corporationId": 2, "characterId": 7, "itemIds": []int64{5}}, `"name":"corp 2 item [5]"`},
		{"asset container-logs --corporation 2 --character 7", "list_corporation_container_logs",
			map[string]any{"corporationId": 2, "characterId": 7}, `"containerId":2001,"containerTypeId":588,"containerTypeName":"type 588"`},
		{"asset container-logs --corporation 2 --character 7 --page 3", "list_corporation_container_logs",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"containerId":2003,`},
		{"contact list --character 7", "list_character_contacts", map[string]any{"characterId": 7}, `"contactId":101,`},
		{"contact list --corporation 2 --character 7 --page 3", "list_corporation_contacts",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"contactType":"corporation"`},
		{"contact list --alliance 99000001 --character 7", "list_alliance_contacts",
			map[string]any{"allianceId": 99000001, "characterId": 7}, `"contactType":"alliance"`},
		{"contact labels --character 7", "list_character_contact_labels", map[string]any{"characterId": 7}, `"from-character"`},
		{"contact labels --corporation 2 --character 7", "list_corporation_contact_labels",
			map[string]any{"corporationId": 2, "characterId": 7}, `"from-corporation"`},
		{"contact labels --alliance 99000001 --character 7", "list_alliance_contact_labels",
			map[string]any{"allianceId": 99000001, "characterId": 7}, `"from-alliance"`},
		{"universe region list", "list_universe_regions", map[string]any{}, `"ids":[10000002,10000043]`},
		{"universe region get --region 10000002", "get_universe_region", map[string]any{"regionId": 10000002}, `"name":"The Forge (SDE)"`},
		{"universe region get --region 10000043", "get_universe_region", map[string]any{"regionId": 10000043}, `"description":"Domain (ESI)"`},
		{"universe constellation list", "list_universe_constellations", map[string]any{}, `"ids":[20000020]`},
		{"universe constellation get --constellation 20000020", "get_universe_constellation", map[string]any{"constellationId": 20000020}, `"name":"Kimotoro (SDE)"`},
		{"universe constellation get --constellation 20000021", "get_universe_constellation", map[string]any{"constellationId": 20000021}, `"name":"Kimotoro (ESI)"`},
		{"universe system list", "list_universe_systems", map[string]any{}, `"ids":[30000142]`},
		{"universe system get --system 30000142", "get_universe_system", map[string]any{"systemId": 30000142}, `"securityDisplay":"0.9"`},
		{"universe system get --system 30000144", "get_universe_system", map[string]any{"systemId": 30000144},
			`"planets":[{"asteroidBeltIds":[2],"moonIds":[3],"planetId":1}]`},
		{"universe asteroid-belt get --asteroid-belt 1", "get_universe_asteroid_belt", map[string]any{"asteroidBeltId": 1}, `"name":"Belt (SDE)"`},
		{"universe asteroid-belt get --asteroid-belt 2", "get_universe_asteroid_belt", map[string]any{"asteroidBeltId": 2}, `"name":"Belt (ESI)"`},
		{"universe moon get --moon 1", "get_universe_moon", map[string]any{"moonId": 1}, `"name":"Moon (SDE)"`},
		{"universe moon get --moon 2", "get_universe_moon", map[string]any{"moonId": 2}, `"name":"Moon (ESI)"`},
		{"universe planet get --planet 1", "get_universe_planet", map[string]any{"planetId": 1}, `"name":"Planet (SDE)"`},
		{"universe planet get --planet 2", "get_universe_planet", map[string]any{"planetId": 2}, `"name":"Planet (ESI)"`},
		{"universe stargate get --stargate 1", "get_universe_stargate", map[string]any{"stargateId": 1}, `"name":"Gate (SDE)"`},
		{"universe stargate get --stargate 2", "get_universe_stargate", map[string]any{"stargateId": 2}, `"destinationSystemId":30000145`},
		{"universe star get --star 1", "get_universe_star", map[string]any{"starId": 1}, `"name":"Star (SDE)"`},
		{"universe star get --star 2", "get_universe_star", map[string]any{"starId": 2}, `"name":"Star (ESI)"`},
		{"industry mining --character 7 --page 3", "list_character_mining", map[string]any{"characterId": 7, "page": 3},
			`"page":3,"totalPages":4`},
		{"industry mining-observers --corporation 2 --character 7", "list_corporation_mining_observers",
			map[string]any{"corporationId": 2, "characterId": 7}, `"observerId":2`},
		{"industry mining-observer --corporation 2 --character 7 --observer 900 --page 2", "get_corporation_mining_observer_detail",
			map[string]any{"corporationId": 2, "characterId": 7, "observerId": 900, "page": 2}, `"typeName":"type 1230"`},
		{"industry moon-extractions --corporation 2 --character 7", "list_corporation_mining_extractions",
			map[string]any{"corporationId": 2, "characterId": 7}, `"moonName":"moon 40000001"`},
		{"industry jobs --character 7", "list_character_industry_jobs", map[string]any{"characterId": 7},
			`"blueprintTypeName":"type 587","duration":0`},
		{"industry jobs --character 7 --include-completed", "list_character_industry_jobs", map[string]any{"characterId": 7, "includeCompleted": true},
			`"status":"delivered"`},
		{"industry jobs --corporation 2 --character 7 --page 3", "list_corporation_industry_jobs",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"page":3,"totalPages":4`},
		{"industry blueprints --character 7", "list_character_blueprints", map[string]any{"characterId": 7}, `"typeName":"type 950"`},
		{"industry blueprints --corporation 2 --character 7 --page 2", "list_corporation_blueprints",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 2}, `"typeName":"type 951"`},
		{"industry facilities", "list_industry_facilities", map[string]any{}, `"regionName":"region 10000002","solarSystemId":30000142,"solarSystemName":"system 30000142"`},
		{"industry systems", "list_industry_systems", map[string]any{}, `"solarSystemName":"system 30000142"`},
		{"route plan --origin-system 30000142 --destination-system 30000144", "get_route",
			map[string]any{"originSystemId": 30000142, "destinationSystemId": 30000144},
			`"route":[30000142,30000144],"routeNames":["system 30000142","system 30000144"]`},
		{"route plan --origin-system 30000142 --destination-system 30000144 --avoid-systems 30000143 --avoid-systems 30000145 --preference Safer --security-penalty 1", "get_route",
			map[string]any{"originSystemId": 30000142, "destinationSystemId": 30000144, "avoidSystems": []int64{30000143, 30000145}, "preference": "Safer", "securityPenalty": 1},
			`"originSystemName":"system 30000142"`},
		{"logistics inventory --location 60003760", "list_location_assets", map[string]any{"locationId": 60003760},
			`"locationName":"station 60003760"`},
		{"logistics inventory --location 60003760 --character-ids 7 --corporation 98000001 --character 7", "list_location_assets",
			map[string]any{"locationId": 60003760, "characterIds": []int32{7}, "corporationId": 98000001, "corporationCharacterId": 7},
			`"owner":"corporation 98000001"`},
		{"logistics overview", "get_logistics_overview", map[string]any{}, `"readyNow":false},"fatigue":{"expiresAt":"2026-11-25T12:00:00Z","fatigued":true}`},
		{"logistics overview --character-ids 7", "get_logistics_overview", map[string]any{"characterIds": []int32{7}},
			`"nextCloneJump":"2026-11-25T19:00:00Z"`},
		{"logistics capabilities", "list_character_capabilities", map[string]any{}, `{"characters":[{"abilities":[],"characterId":7,"characterName":"Test Pilot","hulls":[]}]}`},
		{"logistics capabilities --character-ids 7 --include-missing", "list_character_capabilities",
			map[string]any{"characterIds": []int32{7}, "includeMissing": true}, `"missingSkills":["Cynosural Field Theory V"]`},
		{"clone jump-clones", "list_jump_clones", map[string]any{}, `"nextCloneJump":"2026-11-25T19:00:00Z"`},
		{"clone jump-clones --character-ids 7", "list_jump_clones", map[string]any{"characterIds": []int32{7}}, `"implants":["Tritanium"]`},
		{"ship estimate-hold --ship-type Venture --pilot 7", "estimate_ship_hold", map[string]any{"shipType": "Venture", "pilotId": 7},
			`"pilot":"Test Pilot","ship":"Venture"`},
		{"ship estimate-hold --ship-item 500 --owner 7", "estimate_ship_hold", map[string]any{"shipItemId": 500, "ownerId": 7},
			`"shipName":"ship [500]"`},
		{"ship estimate-cyno --ship-type Venture --lighter 7 --cyno industrial --lights 2", "estimate_cyno",
			map[string]any{"shipType": "Venture", "lighterId": 7, "cyno": "industrial", "lights": 2}, `"missingSkills":["Cynosural Field Theory I"]`},
		{"mercenary-den list --character 7", "list_character_mercenary_dens", map[string]any{"characterId": 7}, `"planetName":"planet 40000001"`},
		{"mercenary-den get --character 7 --mercenary-den 1001", "get_character_mercenary_den",
			map[string]any{"characterId": 7, "mercenaryDenId": 1001}, `"typeName":"type 85230"`},
		{"mercenary-den operations --character 7", "list_mercenary_tactical_operations", map[string]any{"characterId": 7}, `"id":"op-1"`},
		{"mercenary-den operation --character 7 --operation op-1", "get_mercenary_tactical_operation",
			map[string]any{"characterId": 7, "operationId": "op-1"}, `"dungeonTypeName":"type 30000"`},
		{"structure list --corporation 2 --character 7 --page 3", "list_corporation_structures",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 3}, `"page":3,"structures":[{"corporationId":2,`},
		{"structure starbases --corporation 2 --character 7", "list_corporation_starbases",
			map[string]any{"corporationId": 2, "characterId": 7}, `"moonName":"moon 40000001"`},
		{"structure starbase --corporation 2 --character 7 --starbase 900 --system 30000142", "get_corporation_starbase",
			map[string]any{"corporationId": 2, "characterId": 7, "starbaseId": 900, "systemId": 30000142}, `"typeName":"type 4312"`},
		{"structure skyhooks --corporation 2 --character 7", "list_corporation_skyhooks",
			map[string]any{"corporationId": 2, "characterId": 7}, `"planetName":"planet 40000001"`},
		{"structure skyhook --corporation 2 --character 7 --skyhook 2001", "get_corporation_skyhook",
			map[string]any{"corporationId": 2, "characterId": 7, "skyhookId": 2001}, `"typeName":"type 16274"`},
		{"structure raidable-skyhooks --character 7", "list_raidable_skyhooks", map[string]any{"characterId": 7}, `"solarSystemName":"system 30000142"`},
		{"structure sovereignty-hubs --corporation 2 --character 7", "list_corporation_sovereignty_hubs",
			map[string]any{"corporationId": 2, "characterId": 7}, `"solarSystemName":"system 30000142"`},
		{"structure sovereignty-hub --corporation 2 --character 7 --sovereignty-hub 3001", "get_corporation_sovereignty_hub",
			map[string]any{"corporationId": 2, "characterId": 7, "sovereigntyHubId": 3001}, `"typeName":"type 81000"`},
		{"structure public --filter market", "list_universe_structures", map[string]any{"filter": "market"}, `"ids":[1000000000002]`},
		{"structure get --structure 1000000000001 --character 7", "get_universe_structure",
			map[string]any{"structureId": 1000000000001, "characterId": 7}, `"name":"Structure 1000000000001"`},
		{"market orders --character 7", "list_character_market_orders", map[string]any{"characterId": 7},
			`"orders":[{"duration":90,"isCorporation":false,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"orderId":101,`},
		{"market orders --corporation 2 --character 7 --page 2", "list_corporation_market_orders",
			map[string]any{"corporationId": 2, "characterId": 7, "page": 2}, `"issuedBy":9`},
		{"market orders --region 10000002 --order-type buy --type 34", "list_market_orders",
			map[string]any{"regionId": 10000002, "orderType": "buy", "typeId": 34}, `"systemName":"system 30000142"`},
		{"market structure --structure 1000000000001 --character 7", "list_structure_market_orders",
			map[string]any{"structureId": 1000000000001, "characterId": 7}, `"orderId":105`},
		{"market order-history --character 7", "list_character_market_order_history", map[string]any{"characterId": 7}, `"state":"expired"`},
		{"market order-history --corporation 2 --character 7", "list_corporation_market_order_history",
			map[string]any{"corporationId": 2, "characterId": 7}, `"walletDivision":2`},
		{"market history --region 10000002 --type 34", "get_market_history", map[string]any{"regionId": 10000002, "typeId": 34}, `"date":"2026-07-20"`},
		{"market prices", "list_market_prices", map[string]any{}, `"typeName":"type 34"`},
		{"market groups", "list_market_groups", map[string]any{}, `"marketGroupIds":[1,2,3]`},
		{"market group --market-group 9", "get_market_group", map[string]any{"marketGroupId": 9}, `"name":"Ammo \u0026 Charges"`},
		{"market types --region 10000002", "list_market_types", map[string]any{"regionId": 10000002}, `"typeNames":["type 34","type 35"]`},
		{"universe station get --station 1", "get_universe_station", map[string]any{"stationId": 1}, `"name":"Station (SDE)"`},
		{"universe station get --station 2", "get_universe_station", map[string]any{"stationId": 2}, `"services":["market"]`},
		{"universe ancestry list", "list_universe_ancestries", map[string]any{}, `"name":"Liberal Holders"`},
		{"universe bloodline list", "list_universe_bloodlines", map[string]any{}, `"name":"Civire"`},
		{"universe race list", "list_universe_races", map[string]any{}, `"name":"Caldari"`},
		{"universe faction list", "list_universe_factions", map[string]any{}, `"isUnique":true`},
		{"universe category list", "list_universe_categories", map[string]any{}, `"ids":[4,6]`},
		{"universe category get --category 6", "get_universe_category", map[string]any{"categoryId": 6}, `"name":"Ship (SDE)"`},
		{"universe category get --category 7", "get_universe_category", map[string]any{"categoryId": 7}, `"name":"Ship (ESI)"`},
		{"universe group list --page 2", "list_universe_groups", map[string]any{"page": 2}, `"ids":[],"page":2,"totalPages":1`},
		{"universe group list", "list_universe_groups", map[string]any{}, `"ids":[25,26],"page":1,"totalPages":1`},
		{"universe group get --group 25", "get_universe_group", map[string]any{"groupId": 25}, `"name":"Frigate (SDE)"`},
		{"universe group get --group 26", "get_universe_group", map[string]any{"groupId": 26}, `"name":"Frigate (ESI)"`},
		{"universe type list", "list_universe_types", map[string]any{}, `"ids":[587,588],"page":1,"totalPages":1`},
		{"universe type get --type 587", "get_universe_type", map[string]any{"typeId": 587}, `"name":"Rifter (SDE)","published":true`},
		{"universe type get --type 588", "get_universe_type", map[string]any{"typeId": 588},
			`"dogmaAttributes":[{"attributeId":9,"value":2500}]`},
		{"universe graphic list", "list_universe_graphics", map[string]any{}, `"ids":[1234]`},
		{"universe graphic get --graphic 1234", "get_universe_graphic", map[string]any{"graphicId": 1234}, `"graphicFile":"sde.gr2"`},
		{"universe graphic get --graphic 1235", "get_universe_graphic", map[string]any{"graphicId": 1235}, `"collisionFile":"collision.gr2"`},
		{"universe system jumps", "list_universe_system_jumps", map[string]any{}, `"shipJumps":10`},
		{"universe system kills", "list_universe_system_kills", map[string]any{}, `"npcKills":5`},
		{"universe ids resolve --names Jita --names Perimeter", "resolve_universe_ids",
			map[string]any{"names": []string{"Jita", "Perimeter"}}, `"systems":[{"id":30000142,"name":"Jita"}]`},
		{"universe names resolve --ids 30000142 --ids 30000144", "resolve_universe_names",
			map[string]any{"ids": []int64{30000142, 30000144}}, `"names":[{"category":"solar_system","id":30000142,"name":"Jita"}]`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			// Run and register only this case's operations (and any owner
			// variant sharing its command path): registering the whole list
			// costs far more per case than it proves. The command text is
			// still described from the whole list, which its references need.
			table := cli.DefaultTable()
			path := table.Commands[tc.tool].Path
			var caseOps []operation.Operation
			for _, op := range ops {
				if op.Name == tc.tool || slices.Equal(table.Commands[op.Name].Path, path) {
					caseOps = append(caseOps, op)
				}
			}
			if !slices.ContainsFunc(caseOps, func(op operation.Operation) bool { return op.Name == tc.tool }) {
				t.Fatalf("no operation named %s", tc.tool)
			}
			fromCLI := throughCLIOnly(t, table, ops, caseOps, strings.Fields(tc.command)...)
			fromMCP := throughMCP(t, caseOps, tc.tool, tc.args)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
		})
	}
}

// unlocatedMember is a character with no station or structure to be docked
// in (in space), or, with noLocation set, one ESI has no location for.
type unlocatedMember struct {
	fakeMemberESI
	noLocation bool
}

func (m unlocatedMember) CharacterLocation(context.Context) (*esiapi.CharactersLocation, error) {
	if m.noLocation {
		return nil, errors.New("404 Not Found: character location not found")
	}
	return &esiapi.CharactersLocation{SolarSystemId: 30000142}, nil
}

// errorThroughCLI runs args and returns the {"error"} line it writes to
// stderr, after checking that stdout is empty and the exit code is 1.
func errorThroughCLI(t *testing.T, ops []operation.Operation, args ...string) string {
	t.Helper()
	return errorThroughCLIWithExit(t, ops, 1, args...)
}

// errorThroughCLIWithExit is errorThroughCLI for a command that must exit with
// the given code (2 for the caller's bad input).
func errorThroughCLIWithExit(t *testing.T, ops []operation.Operation, exit int, args ...string) string {
	t.Helper()
	cmds, err := cli.Build(cli.DefaultTable(), ops, func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return ops, func() error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var stdout, stderr bytes.Buffer
	root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &stdout, ErrWriter: &stderr,
		ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
	err = root.Run(context.Background(), append([]string{"neat"}, args...))
	var ec urfave.ExitCoder
	if !errors.As(err, &ec) || ec.ExitCode() != exit {
		t.Fatalf("cli run %v: err = %v, want exit %d", args, err, exit)
	}
	if stdout.Len() != 0 {
		t.Errorf("cli run %v: stdout = %q, want empty", args, stdout.String())
	}
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stderr.String())), &e); err != nil {
		t.Fatalf("stderr %q is not one {\"error\"} line: %v", stderr.String(), err)
	}
	return e.Error
}

// errorThroughMCP calls tool and returns the text of the error result.
func errorThroughMCP(t *testing.T, ops []operation.Operation, tool string, args map[string]any) string {
	t.Helper()
	ctx := context.Background()
	s := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "neat", Version: "test"}, nil)
	mcp.Register(s, ops)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
		if err := ss.Wait(); err != nil {
			t.Errorf("wait server: %v", err)
		}
	})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", tool, err)
	}
	if !res.IsError || len(res.Content) != 1 {
		t.Fatalf("CallTool %s result = %+v, want one error content", tool, res)
	}
	text, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("%s: content is %T, want *TextContent", tool, res.Content[0])
	}
	return text.Text
}

// A character docked nowhere gives the same JSON, with no station, through
// both interfaces; one ESI has no location for fails the same way, with the
// same message, through both.
func TestCLIAndMCPAgree_CharacterWithNoLocation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		noLocation bool
	}{{"in space", false}, {"no location", true}} {
		t.Run(tc.name, func(t *testing.T) {
			open := func(context.Context, int32) (unlocatedMember, error) {
				return unlocatedMember{noLocation: tc.noLocation}, nil
			}
			ops := location.New(open, onePilot{}, numberedNames{}, numberedNames{}).Operations()
			if !tc.noLocation {
				fromCLI := throughCLI(t, cli.DefaultTable(), ops, "location", "get", "--character", "7")
				fromMCP := throughMCP(t, ops, "get_character_location", map[string]any{"characterId": 7})
				if fromCLI != fromMCP {
					t.Errorf("CLI JSON %s differs from MCP's %s", fromCLI, fromMCP)
				}
				if want := `{"characterId":7,"solarSystemId":30000142,"solarSystemName":"system 30000142"}`; fromCLI != want {
					t.Errorf("JSON = %s, want %s", fromCLI, want)
				}
				return
			}
			fromCLI := errorThroughCLI(t, ops, "location", "get", "--character", "7")
			fromMCP := errorThroughMCP(t, ops, "get_character_location", map[string]any{"characterId": 7})
			if fromCLI != fromMCP {
				t.Errorf("CLI error %q differs from MCP's %q", fromCLI, fromMCP)
			}
			if want := "get character location: 404 Not Found: character location not found"; fromCLI != want {
				t.Errorf("error = %q, want %q", fromCLI, want)
			}
		})
	}
}

// emptyRegistry is a character registry that fails the test when it is read,
// for operations that must never look at config.
type emptyRegistry struct{ t *testing.T }

func (r emptyRegistry) Update(func(*config.Config) error) ([]config.Change, error) {
	r.t.Error("a public command wrote the character registry")
	return nil, errNoLogin
}

func (r emptyRegistry) Load() (config.Config, error) {
	r.t.Error("a public command read the character registry")
	return config.Config{}, errNoLogin
}

// Public commands answer with no character logged in and never open a
// character's ESI client or read the character registry, whatever the
// service they belong to can also do as a character.
func TestCLI_PublicCommandsNeedNoCharacter(t *testing.T) {
	public := func() fakePublicESI { return fakePublicESI{} }
	noCharacter := func(context.Context, int32) (fakeMemberESI, error) {
		t.Error("a public command opened a character's ESI client")
		return fakeMemberESI{}, errNoLogin
	}
	ops := slices.Concat(
		alliance.New(public, numberedNames{}).Operations(),
		planet.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedNames{}).Operations(),
		sovereignty.New(public, numberedNames{}).Operations(),
		itemstats.New(public, numberedNames{}).Operations(),
		server.New(public).Operations(),
		war.New(public).Operations(),
		factionwarfare.New(noCharacter, public, emptyRegistry{t}, numberedNames{}).Operations(),
		militarycampaign.New(noCharacter, public, emptyRegistry{t}).Operations(),
		freelancejob.New(noCharacter, public, emptyRegistry{t}).Operations(),
		skinr.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedSkinrSDE{}, "test-agent").Operations(),
		incursion.New(public, numberedNames{}).Operations(),
		insurance.New(public, numberedNames{}).Operations(),
		killmail.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedNames{}).Operations(),
		build.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedNames{}, (*sde.Store)(nil), noPlans{}, "test-agent").Operations(),
		route.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, fakeStructureSDE{}, "test-agent").Operations(),
		structure.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedNames{}, fakeStructureSDE{}, "test-agent", time.Now).Operations(),
		trade.New(noCharacter, public, emptyRegistry{t}, numberedNames{}, numberedNames{}, fakeStructureSDE{}, fakeRouting, "test-agent", time.Now).Operations(),
		universe.New(fakeUniverseSDE{}, public, "test-agent").Operations(),
	)
	for _, tc := range []struct {
		command string
		want    string
	}{
		{"alliance list", `[99000001,99000002]`},
		{"alliance get --alliance 99000001", `"Alliance \u003c\u0026\u003e 99000001"`},
		{"alliance corporations --alliance 99000001", `[99000002,99000003]`},
		{"alliance icons --alliance 99000001", `"px128x128"`},
		{"planet schematic --schematic 90", `"Schematic 90"`},
		{"dogma attribute list", `"attributeIds":[1,2,3]`},
		{"dogma attribute get --attribute 9", `"name":"Attribute 9"`},
		{"dogma effect list", `"effectIds":[10,20]`},
		{"dogma effect get --effect 50", `"func":"ItemModifier"`},
		{"dogma dynamic-item get --type 587 --item 9", `"dogmaEffects":[{"effectId":5,"isDefault":true}]`},
		{"server status", `"serverVersion":"1234567"`},
		{"server esi status", `"status":"green"`},
		{"server esi changelog", `"compatibilityDate":"2026-07-01"`},
		{"server esi name", `"current":"ESI"`},
		{"server esi compatibility-dates", `"2026-07-01"`},
		{"war list", `"warIds":[5000,5001]`},
		{"war get --war 5000", `"shipsKilled":5`},
		{"war killmails --war 5000", `"killmailId":5000`},
		{"faction-warfare faction-stats", `"factionName":"faction 500001"`},
		{"faction-warfare leaderboard factions", `"factionName":"faction 500001"`},
		{"faction-warfare leaderboard characters", `"characterId":2001`},
		{"faction-warfare leaderboard corporations", `"corporationId":3001`},
		{"faction-warfare systems", `"solarSystemName":"system 30000142"`},
		{"faction-warfare wars", `"againstFactionName":"faction 500002"`},
		{"military-campaign list", `"campaignId":"camp-1"`},
		{"military-campaign get --campaign camp-1", `"state":"Completed"`},
		{"military-campaign objectives --campaign camp-1", `"objectiveId":"camp-1///0"`},
		{"military-campaign objective --campaign camp-1 --objective obj-1", `"objectiveId":"obj-1"`},
		{"freelance-job find", `"name":"board///0/0"`},
		{"freelance-job find --corporation 98000001", `"name":"board///0/98000001"`},
		{"freelance-job get --job job-9", `"name":"Detail job-9"`},
		{"skinr get --skinr s9", `"componentName":"component 1254"`},
		{"skinr public-listings", `"listingId":"public///0"`},
		{"sovereignty campaigns", `"campaignId":12345`},
		{"sovereignty systems", `"kind":"faction"`},
		{"incursion list", `"stagingSolarSystemId":30000001`},
		{"insurance prices", `"name":"Standard"`},
		{"killmail get --killmail 5 --killmail-hash abc", `"killmailId":5`},
		{"industry facilities", `"typeName":"type 2502"`},
		{"industry systems", `"costIndex":0.05`},
		{"route plan --origin-system 30000142 --destination-system 30000144", `"route":[30000142,30000144]`},
		{"market prices", `"typeName":"type 34"`},
		{"market history --region 10000002 --type 34", `"volume":1000`},
		{"market groups", `"marketGroupIds":[1,2,3]`},
		{"market group --market-group 9", `"parentGroupId":1`},
		{"market types --region 10000002", `"totalPages":7`},
		{"market orders --region 10000002 --order-type sell", `"orderId":106`},
		{"structure public", `"ids":[1000000000001,1000000000002]`},
		{"structure public --filter manufacturing_basic", `"ids":[1000000000001,1000000000002]`},
		{"universe region list", `"ids":[10000002,10000043]`},
		{"universe region get --region 10000002", `"name":"The Forge (SDE)"`},
		{"universe constellation list", `"ids":[20000020]`},
		{"universe constellation get --constellation 20000020", `"name":"Kimotoro (SDE)"`},
		{"universe system list", `"ids":[30000142]`},
		{"universe system get --system 30000142", `"name":"Jita (SDE)"`},
		{"universe asteroid-belt get --asteroid-belt 1", `"name":"Belt (SDE)"`},
		{"universe moon get --moon 1", `"name":"Moon (SDE)"`},
		{"universe planet get --planet 1", `"name":"Planet (SDE)"`},
		{"universe stargate get --stargate 1", `"name":"Gate (SDE)"`},
		{"universe star get --star 1", `"name":"Star (SDE)"`},
		{"universe station get --station 1", `"name":"Station (SDE)"`},
		{"universe ancestry list", `"name":"Liberal Holders"`},
		{"universe bloodline list", `"name":"Civire"`},
		{"universe race list", `"name":"Caldari"`},
		{"universe faction list", `"isUnique":true`},
		{"universe category list", `"ids":[4,6]`},
		{"universe category get --category 6", `"name":"Ship (SDE)"`},
		{"universe group list", `"totalPages":1`},
		{"universe group get --group 25", `"name":"Frigate (SDE)"`},
		{"universe type list", `"ids":[587,588]`},
		{"universe type get --type 587", `"name":"Rifter (SDE)"`},
		{"universe graphic list", `"ids":[1234]`},
		{"universe graphic get --graphic 1234", `"graphicFile":"sde.gr2"`},
		{"universe system jumps", `"shipJumps":10`},
		{"universe system kills", `"npcKills":5`},
		{"universe ids resolve --names Jita", `"id":30000142`},
		{"universe names resolve --ids 30000142", `"name":"Jita"`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			got := throughCLI(t, cli.DefaultTable(), ops, strings.Fields(tc.command)...)
			if !strings.Contains(got, tc.want) {
				t.Errorf("JSON %s lacks %s", got, tc.want)
			}
		})
	}
}

// commandText matches neat's own command groups in text ("neat contract"), for
// every group of the real table.
func commandText(t *testing.T) *regexp.Regexp {
	t.Helper()
	var groups []string
	for group := range cli.DefaultTable().Groups {
		if !strings.Contains(group, " ") {
			groups = append(groups, regexp.QuoteMeta(group))
		}
	}
	slices.Sort(groups)
	return regexp.MustCompile(`\bneat (` + strings.Join(groups, "|") + `)\b`)
}

// What an MCP client is told never speaks of the command line, and no
// placeholder reaches it: checked on every tool the real server lists.
func TestMCPTextHasNoPlaceholdersOrCommands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	data, err := listTools(context.Background(), t)
	if err != nil {
		t.Fatal(err)
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(data, &tools); err != nil {
		t.Fatalf("decode tool list: %v", err)
	}
	if len(tools) < len(commands.Catalog()) {
		t.Fatalf("the server lists %d tools, fewer than the %d operations", len(tools), len(commands.Catalog()))
	}
	command := commandText(t)
	for _, raw := range tools {
		var tool struct{ Name string }
		if err := json.Unmarshal(raw, &tool); err != nil {
			t.Fatalf("decode tool: %v", err)
		}
		if strings.Contains(string(raw), "{{") {
			t.Errorf("%s shows an unrendered placeholder: %s", tool.Name, raw)
		}
		if found := command.FindString(string(raw)); found != "" {
			t.Errorf("%s names the command %q: %s", tool.Name, found, raw)
		}
	}
}

// allowedUntilMigrated lists the MCP tools whose names a CLI command's help
// still mentions because the tool has not moved to the CLI yet (its name stays
// literal in the text of a moved tool). The key is the tool, the value the
// commands whose help mention it (a shared input can name it in several). Every
// area task deletes the entries its move clears; a command listed for a tool
// whose help no longer names it fails the test.
var allowedUntilMigrated = map[string][]string{}

// What the CLI's help says never names an MCP tool, migrated or not, and no
// placeholder reaches it: checked on the help of every command of the real
// root against every tool the real server lists.
func TestCLIHelpHasNoPlaceholdersOrToolNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	data, err := listTools(context.Background(), t)
	if err != nil {
		t.Fatal(err)
	}
	var tools []struct{ Name string }
	if err := json.Unmarshal(data, &tools); err != nil {
		t.Fatalf("decode tool list: %v", err)
	}
	if len(tools) < len(commands.Catalog()) {
		t.Fatalf("the server lists %d tools, fewer than the %d operations", len(tools), len(commands.Catalog()))
	}
	// A tool name is a whole word: underscores are word characters, so
	// get_character does not match inside get_character_ship.
	names := map[string]bool{}
	for _, tool := range tools {
		if !wholeWord.MatchString(tool.Name) {
			t.Fatalf("tool name %q is not all word characters, so toolNamesIn cannot find it", tool.Name)
		}
		names[tool.Name] = true
	}

	var paths [][]string
	var walk func(cmd *urfave.Command, path []string)
	walk = func(cmd *urfave.Command, path []string) {
		paths = append(paths, path)
		for _, sub := range cmd.Commands {
			walk(sub, append(slices.Clone(path), sub.Name))
		}
	}
	// One root serves every path's help: building a root per command
	// dominates this test's time, and help leaves no state behind.
	root := commands.Root("dev", "test-client-id", "", false)
	walk(root, nil)

	table := cli.DefaultTable()
	seen := map[string]bool{}
	for _, path := range paths {
		seen[strings.Join(path, " ")] = true
	}
	for name, cmd := range table.Commands {
		if !seen[strings.Join(cmd.Path, " ")] {
			t.Errorf("the walk missed %s's command %q", name, cmd.Path)
		}
	}

	mentioned := map[[2]string]bool{}
	for _, path := range paths {
		command := strings.Join(append([]string{"neat"}, path...), " ")
		t.Run(command, func(t *testing.T) {
			var out, errOut bytes.Buffer
			root.Writer, root.ErrWriter, root.Reader = &out, &errOut, strings.NewReader("")
			if err := root.Run(context.Background(), append([]string{"neat"}, append(slices.Clone(path), "--help")...)); err != nil {
				t.Fatalf("help for %q: %v (stderr %q)", command, err, errOut.String())
			}
			stdout := out.String()
			if stdout == "" {
				t.Fatalf("help for %q is empty (stderr %q)", command, errOut.String())
			}
			if strings.Contains(stdout, "{{") {
				t.Errorf("help shows an unrendered placeholder:\n%s", stdout)
			}
			for _, name := range toolNamesIn(stdout, names) {
				if commands, ok := allowedUntilMigrated[name]; ok && slices.Contains(commands, command) {
					mentioned[[2]string{name, command}] = true
					continue
				}
				t.Errorf("help names the tool %s:\n%s", name, stdout)
			}
		})
	}
	for name, commands := range allowedUntilMigrated {
		if !names[name] {
			t.Errorf("allowedUntilMigrated lists %s, which is not a tool", name)
			continue
		}
		for _, command := range commands {
			if !mentioned[[2]string{name, command}] {
				t.Errorf("allowedUntilMigrated lists %s for %q, whose help no longer names it: delete the entry", name, command)
			}
		}
	}
}

// wholeWord matches a string made only of word characters, as every tool
// name is.
var wholeWord = regexp.MustCompile(`^\w+$`)

// words matches each maximal run of word characters in a text.
var words = regexp.MustCompile(`\w+`)

// toolNamesIn returns the sorted, distinct tool names that appear in text as a
// whole word. A name made only of word characters is found by `\bname\b` exactly
// when it is one whole run of word characters, so one pass over the text's
// words replaces a regular expression per tool.
func toolNamesIn(text string, names map[string]bool) []string {
	var found []string
	for _, word := range words.FindAllString(text, -1) {
		if names[word] && !slices.Contains(found, word) {
			found = append(found, word)
		}
	}
	slices.Sort(found)
	return found
}

// toolNamesIn finds a tool name only as a whole word, so a longer name that
// contains it, or a prefix of one, is not a match.
func TestToolNamesIn(t *testing.T) {
	names := map[string]bool{"get_character": true, "get_character_ship": true, "list_fleet_members": true}
	for _, tc := range []struct {
		name string
		text string
		want []string
	}{
		{"nothing", "Usage: neat character get --character <id>", nil},
		{"a name in prose", "see get_character for details", []string{"get_character"}},
		{"a name in punctuation", "(list_fleet_members), or `get_character`.", []string{"get_character", "list_fleet_members"}},
		{"only the longer name", "get_character_ship", []string{"get_character_ship"}},
		{"a prefix of a longer word", "get_character_info get_characters xget_character", nil},
		{"both, once each", "get_character get_character get_character_ship", []string{"get_character", "get_character_ship"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := toolNamesIn(tc.text, names); !slices.Equal(got, tc.want) {
				t.Errorf("toolNamesIn(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

// runNeat runs the real root command with captured writers and a no-op exit
// handler, returning stdout, stderr and the exit code the error carries.
func runNeat(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	root := commands.Root("dev", "test-client-id", "", false)
	root.Writer, root.ErrWriter, root.Reader = &out, &errOut, strings.NewReader("")
	err := root.Run(context.Background(), append([]string{"neat"}, args...))
	if err != nil {
		var ec urfave.ExitCoder
		if !errors.As(err, &ec) {
			t.Fatalf("Run(%v) = %v, which carries no exit code", args, err)
		}
		code = ec.ExitCode()
	}
	return out.String(), errOut.String(), code
}

func TestCLI_UnknownCharacterNoESI(t *testing.T) {
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	stdout, stderr, code := runNeat(t, "loyalty", "points", "--character", "999")
	if code != 1 {
		t.Errorf("exit %d, want 1 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &e); err != nil {
		t.Fatalf("stderr %q is not one {\"error\"} line: %v", stderr, err)
	}
	// This exact message comes from the logged-in check, which returns before
	// the ESI client is opened; opening one would fail with a message naming
	// the keychain token instead ("list character loyalty points: character
	// 999: ...").
	if want := "list character loyalty points for character 999: character not found"; e.Error != want {
		t.Errorf("error = %q, want %q", e.Error, want)
	}
}

type refuseTokenRequests struct{}

func (refuseTokenRequests) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no token requests in this test")
}

// Refreshing and removing a character take its lock under ~/.neat/locks,
// beside the config the command uses, where every other neat looks for it.
func TestCLI_CharacterLocksAreUnderNeatHome(t *testing.T) {
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	sso.SetRefreshForTest(refuseTokenRequests{}, time.Second, time.Second)
	t.Cleanup(sso.ResetRefreshForTest)
	store, err := config.NewStore()
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 301, Name: "Refreshed"}, {ID: 302, Name: "Removed"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	for _, id := range []int32{301, 302} {
		if err := creds.SaveCharacterRefreshToken(id, "refresh"); err != nil {
			t.Fatalf("SaveCharacterRefreshToken: %v", err)
		}
	}

	if _, stderr, code := runNeat(t, "loyalty", "points", "--character", "301"); code != 1 || !strings.Contains(stderr, "no token requests in this test") {
		t.Errorf("loyalty points: exit %d, stderr %q; want 1 and the refused refresh", code, stderr)
	}
	if _, stderr, code := runNeat(t, "character", "remove", "--character", "302"); code != 0 {
		t.Errorf("character remove: exit %d, stderr %q", code, stderr)
	}
	entries, err := os.ReadDir(filepath.Join(home, ".neat", "locks"))
	if err != nil {
		t.Fatalf("read the lock directory: %v", err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if want := []string{"character-301.lock", "character-302.lock"}; !slices.Equal(got, want) {
		t.Errorf("lock files = %q, want %q", got, want)
	}
}

func TestCLI_UsageErrorIsExit2(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	_, stderr, code := runNeat(t, "loyalty", "store-offers", "--corporation", "abc")
	if code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
	}
	if !strings.HasPrefix(stderr, `{"error":`) {
		t.Errorf("stderr = %q, want a JSON error", stderr)
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("read HOME: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("a usage error created %d entries under HOME, want none", len(entries))
	}
}

func TestCLI_HelpAndVersionTouchNothing(t *testing.T) {
	// HOME is a regular file, so anything that tries to create ~/.neat fails.
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, args := range [][]string{{"--help"}, {"loyalty", "--help"}, {"loyalty", "points", "--help"}, {"version"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, args...)
			if code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if stdout == "" {
				t.Error("printed nothing")
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want empty", stderr)
			}
		})
	}
	stdout, _, _ := runNeat(t, "--help")
	if !strings.Contains(stdout, "loyalty") {
		t.Errorf("neat --help does not list the loyalty group:\n%s", stdout)
	}
	if strings.Contains(stdout, "store-offers") {
		t.Errorf("neat --help lists leaf commands; it should list groups only:\n%s", stdout)
	}
	stdout, _, _ = runNeat(t, "loyalty", "--help")
	for _, want := range []string{"points", "store-offers"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("neat loyalty --help lacks %q:\n%s", want, stdout)
		}
	}
}

// jsonLines decodes every line of stderr as a JSON object.
func jsonLines(t *testing.T, stderr string) []map[string]string {
	t.Helper()
	var out []map[string]string
	for line := range strings.SplitSeq(strings.TrimRight(stderr, "\n"), "\n") {
		var m map[string]string
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("stderr line %q is not a JSON object: %v (stderr %q)", line, err, stderr)
		}
		out = append(out, m)
	}
	return out
}

func TestCLI_UnknownCommandIsExit2WithJSONError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, args := range [][]string{{"bogus"}, {"loyalty", "bogus"}, {"--bogus"}, {"loyalty", "--bogus"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, args...)
			if code != 2 {
				t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			lines := jsonLines(t, stderr)
			if len(lines) != 1 || !strings.Contains(lines[0]["error"], "bogus") {
				t.Errorf("stderr = %q, want one {\"error\"} line naming bogus", stderr)
			}
		})
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("read HOME: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("an unknown command created %d entries under HOME, want none", len(entries))
	}
}

func TestCLI_BareRootAndGroupShowHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, args := range [][]string{nil, {"loyalty"}} {
		t.Run(strings.Join(append([]string{"neat"}, args...), " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, args...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q; want 0 and empty", code, stderr)
			}
			if !strings.Contains(stdout, "USAGE") {
				t.Errorf("stdout is not help:\n%s", stdout)
			}
		})
	}
}

func TestCLI_FixedCommandsKeepTheirBehavior(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	stdout, stderr, code := runNeat(t, "version")
	if code != 0 || !strings.Contains(stdout, "dev") || stderr != "" {
		t.Errorf("version: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	stdout, _, code = runNeat(t, "analytics", "--help")
	if code != 0 || !strings.Contains(stdout, "status") {
		t.Errorf("analytics --help: exit %d, stdout %q", code, stdout)
	}
	stdout, _, code = runNeat(t, "mcp", "--help")
	if code != 0 || stdout == "" {
		t.Errorf("mcp --help: exit %d, stdout %q", code, stdout)
	}
	stdout, _, code = runNeat(t, "setup", "--help")
	if code != 0 || stdout == "" {
		t.Errorf("setup --help: exit %d, stdout %q", code, stdout)
	}
}

func TestCLI_SDEOpenFailureIsJSONWarning(t *testing.T) {
	keyring.MockInit()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// ~/.neat/sde is a file, so the SDE cache directory can't be created.
	if err := os.MkdirAll(filepath.Join(home, ".neat"), 0o700); err != nil {
		t.Fatalf("create ~/.neat: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, ".neat", "sde"), []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write ~/.neat/sde: %v", err)
	}

	_, stderr, code := runNeat(t, "loyalty", "points", "--character", "999")
	if code != 1 {
		t.Errorf("exit %d, want 1 (stderr %q)", code, stderr)
	}
	lines := jsonLines(t, stderr)
	if len(lines) != 2 {
		t.Fatalf("stderr = %q, want a warning line then an error line", stderr)
	}
	if !strings.Contains(lines[0]["warning"], "sde") {
		t.Errorf("first line = %v, want a warning about the SDE cache", lines[0])
	}
	if !strings.Contains(lines[1]["error"], "character not found") {
		t.Errorf("second line = %v, want the operation's error", lines[1])
	}
}

func TestCLI_MissingFlagNamesTheFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	_, stderr, code := runNeat(t, "loyalty", "points")
	if code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
	}
	lines := jsonLines(t, stderr)
	if len(lines) != 1 {
		t.Fatalf("stderr = %q, want one error line", stderr)
	}
	if msg := lines[0]["error"]; !strings.Contains(msg, "--character") || strings.Contains(msg, "characterId") {
		t.Errorf("error %q should name --character and not characterId", msg)
	}
}

// A shared contract command with no owner flag is refused before anything is
// opened, so it can't turn into a lookup the caller didn't ask for.
func TestCLI_ContractItemsWithoutOwnerIsUsageError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	stdout, stderr, code := runNeat(t, "contract", "items", "--contract", "3")
	if code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	lines := jsonLines(t, stderr)
	if len(lines) != 1 {
		t.Fatalf("stderr = %q, want one error line", stderr)
	}
	for _, want := range []string{"--character", "--corporation"} {
		if msg := lines[0]["error"]; !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %s", msg, want)
		}
	}
	// ESI clients come from the same sources as the config store, which
	// creates ~/.neat when opened: an empty HOME means no request was possible.
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("read HOME: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("the usage error created %d entries under HOME, want none", len(entries))
	}
}

// killmail list needs an owner: --character, or --corporation with the acting
// --character. Neither, or a corporation with no acting character, is a usage
// error before anything is opened.
func TestCLI_KillmailListWithoutAnOwnerIsUsageError(t *testing.T) {
	for _, args := range [][]string{
		{"killmail", "list"},
		{"killmail", "list", "--page", "2"},
		{"killmail", "list", "--corporation", "2"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			stdout, stderr, code := runNeat(t, args...)
			if code != 2 {
				t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			if lines := jsonLines(t, stderr); len(lines) != 1 || lines[0]["error"] == "" {
				t.Errorf("stderr = %q, want one error line", stderr)
			}
			entries, err := os.ReadDir(home)
			if err != nil {
				t.Fatalf("read HOME: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("the usage error created %d entries under HOME, want none", len(entries))
			}
		})
	}
}

// --character alone lists the character's killmails; with --corporation it
// is the character whose roles read the corporation's, and the page is sent
// only when given.
func TestCLI_KillmailListOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantHash string
	}{
		{"character", []string{"--character", "7"}, "from-character"},
		{"corporation", []string{"--corporation", "2", "--character", "7"}, "from-corporation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opened []int32
			ops := killmail.New(
				func(_ context.Context, id int32) (fakeMemberESI, error) {
					opened = append(opened, id)
					return fakeMemberESI{}, nil
				},
				func() fakePublicESI {
					t.Error("opened a public ESI client")
					return fakePublicESI{}
				},
				onePilot{}, numberedNames{}, numberedNames{},
			).Operations()
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"killmail", "list"}, tc.args...)...)
			var out struct {
				CharacterID int32
				Page        int32
				Killmails   []struct{ KillmailHash string }
			}
			if err := json.Unmarshal([]byte(got), &out); err != nil {
				t.Fatalf("output %q is not JSON: %v", got, err)
			}
			if len(out.Killmails) != 1 || out.Killmails[0].KillmailHash != tc.wantHash {
				t.Errorf("killmails = %+v, want one from %s", out.Killmails, tc.wantHash)
			}
			if out.CharacterID != 7 || out.Page != 1 {
				t.Errorf("character %d page %d, want 7 and the default page 1", out.CharacterID, out.Page)
			}
			if !slices.Equal(opened, []int32{7}) {
				t.Errorf("opened clients for characters %v, want [7]", opened)
			}
		})
	}
}

// industryOps builds the build operations over fakes that record which
// character's client each call opened.
func industryOps(t *testing.T, store interface {
	Load() (config.Config, error)
	Update(func(*config.Config) error) ([]config.Change, error)
}) (ops []operation.Operation, opened *[]int32) {
	t.Helper()
	opened = new([]int32)
	open := func(_ context.Context, id int32) (fakeMemberESI, error) {
		*opened = append(*opened, id)
		return fakeMemberESI{}, nil
	}
	return build.New(open, func() fakePublicESI { return fakePublicESI{} }, store, numberedNames{}, numberedNames{}, (*sde.Store)(nil), noPlans{}, "test-agent").Operations(), opened
}

// industry jobs and industry blueprints are one command each for a character
// and a corporation: --character alone runs the character's, and with
// --corporation it is the acting character whose roles read the corporation's.
func TestCLI_IndustryJobsAndBlueprintsOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"jobs, character", []string{"industry", "jobs", "--character", "7"}, `{"characterId":7,"includeCompleted":false,"jobs":[{"activityId":0,"blueprintId":0,"blueprintLocationId":0,"blueprintTypeId":587,"blueprintTypeName":"type 587",`},
		{"jobs, corporation", []string{"industry", "jobs", "--corporation", "2", "--character", "7", "--include-completed"}, `"jobId":2,"locationId":1000000000001,`},
		{"blueprints, character", []string{"industry", "blueprints", "--character", "7"}, `"typeId":950,"typeName":"type 950"`},
		{"blueprints, corporation", []string{"industry", "blueprints", "--corporation", "2", "--character", "7"}, `"locationId":2,`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, opened := industryOps(t, onePilot{})
			got := throughCLI(t, cli.DefaultTable(), ops, tc.args...)
			if !strings.Contains(got, tc.want) {
				t.Errorf("output %s lacks %s", got, tc.want)
			}
			if !slices.Equal(*opened, []int32{7}) {
				t.Errorf("opened clients for %v, want [7]", *opened)
			}
		})
	}
	// Each command runs the operation its owner flag names: the character's
	// jobs have no totalPages, the corporation's do.
	ops, _ := industryOps(t, onePilot{})
	if got := throughCLI(t, cli.DefaultTable(), ops, "industry", "jobs", "--character", "7"); strings.Contains(got, "totalPages") {
		t.Errorf("--character ran the corporation operation: %s", got)
	}
	if got := throughCLI(t, cli.DefaultTable(), ops, "industry", "jobs", "--corporation", "2", "--character", "7"); !strings.Contains(got, `"corporationId":2`) {
		t.Errorf("--corporation did not run the corporation operation: %s", got)
	}
}

// Neither owner flag, or --corporation without the acting --character, is a
// usage error before any client is opened.
func TestCLI_IndustryJobsAndBlueprintsWithoutAnOwnerIsUsageError(t *testing.T) {
	for _, command := range []string{"jobs", "blueprints"} {
		for _, args := range [][]string{nil, {"--page", "2"}, {"--corporation", "2"}} {
			name := strings.TrimSpace(command + " " + strings.Join(args, " "))
			t.Run(name, func(t *testing.T) {
				ops, opened := industryOps(t, onePilot{})
				stdout, stderr, code := exitOf(t, ops, append([]string{"industry", command}, args...)...)
				if code != 2 || stdout != "" {
					t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
				}
				if !strings.Contains(stderr, "--character") {
					t.Errorf("stderr %q does not name --character", stderr)
				}
				if len(*opened) != 0 {
					t.Errorf("opened clients for %v, want none", *opened)
				}
			})
		}
	}
}

// profileStore is a config store holding facility profiles in memory.
type profileStore struct {
	cfg     config.Config
	updates int
}

func (p *profileStore) Load() (config.Config, error) { return p.cfg, nil }

func (p *profileStore) Update(change func(*config.Config) error) ([]config.Change, error) {
	p.updates++
	next := p.cfg
	next.FacilityProfiles = slices.Clone(p.cfg.FacilityProfiles)
	if err := change(&next); err != nil {
		return nil, err
	}
	p.cfg = next
	return nil, nil
}

func TestCLI_IndustryProfileListAndDelete(t *testing.T) {
	store := &profileStore{cfg: config.Config{FacilityProfiles: []config.FacilityProfile{
		{Name: "Home", Kind: "upwell", SystemID: 30000142}, {Name: "Away", Kind: "npc_station", SystemID: 30000144},
	}}}
	ops, opened := industryOps(t, store)
	table := cli.DefaultTable()
	if got, want := throughCLI(t, table, ops, "industry", "profile", "list"),
		`{"profiles":[{"kind":"upwell","name":"Home","systemId":30000142},{"kind":"npc_station","name":"Away","systemId":30000144}]}`; got != want {
		t.Errorf("list = %s, want %s", got, want)
	}
	if got, want := throughCLI(t, table, ops, "industry", "profile", "delete", "--name", "Home"), `{"deleted":"Home"}`; got != want {
		t.Errorf("delete = %s, want %s", got, want)
	}
	if len(store.cfg.FacilityProfiles) != 1 || store.cfg.FacilityProfiles[0].Name != "Away" {
		t.Errorf("profiles = %+v, want only Away left", store.cfg.FacilityProfiles)
	}
	// A name that isn't saved is the caller's mistake: exit 2, nothing changed.
	stdout, stderr, code := exitOf(t, ops, "industry", "profile", "delete", "--name", "Nope")
	if code != 2 || stdout != "" || !strings.Contains(stderr, `no profile named \"Nope\"`) {
		t.Errorf("delete of an unknown profile: exit %d, stdout %q, stderr %q, want 2, nothing and the missing name", code, stdout, stderr)
	}
	if len(store.cfg.FacilityProfiles) != 1 {
		t.Errorf("profiles = %+v, want Away unchanged", store.cfg.FacilityProfiles)
	}
	if len(*opened) != 0 {
		t.Errorf("profile commands opened clients for %v, want none", *opened)
	}
}

// industryMember is a trained builder with one charged job of its own (job 1)
// and one of its corporation (the job's ID is the corporation's).
type industryMember struct{ fakeMemberESI }

func (industryMember) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	out := &esiapi.CharactersSkills{}
	for id, level := range map[int64]int64{3380: 5, 3388: 4, 3387: 5, 22242: 4, 3385: 5, 3389: 4, 60379: 4, 3402: 5, 3403: 3, 3409: 4, 11433: 4, 11445: 3, 21791: 5} {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: level})
	}
	return out, nil
}

func (industryMember) CharacterImplants(context.Context) ([]int64, error) {
	return []int64{27174}, nil
}

func (industryMember) CharacterIndustryJobs(context.Context, bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error) {
	return []esiapi.CharactersCharacterIdIndustryJobsGetInner{{JobId: 1, BlueprintTypeId: 21040, ActivityId: 1, Runs: 1, Cost: new(1000.0)}}, nil
}

func (industryMember) CorporationIndustryJobs(_ context.Context, corporationID int64, _ bool, _ int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdIndustryJobsGetInner{{JobId: corporationID, BlueprintTypeId: 21040, ActivityId: 1, Runs: 1, Cost: new(2000.0)}}, 1, nil
}

// facilityOps builds the build operations over the fixture SDE and a real
// config store in a new directory, which it returns, holding a Sotiyo and a
// Tatara.
func facilityOps(t *testing.T) ([]operation.Operation, string) {
	t.Helper()
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}, FacilityProfiles: []config.FacilityProfile{
		{Name: "Sotiyo", Kind: "upwell", StructureType: 35827, SystemID: 30001324, Services: []string{"manufacturing", "capital_shipyard", "research", "invention"}},
		{Name: "Tatara", Kind: "upwell", StructureType: 35836, SystemID: 30001324, Services: []string{"reprocessing"}, ReprocessingRigTier: 1},
	}}); err != nil {
		t.Fatal(err)
	}
	static := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("invention"))
	clock := func() time.Time { return time.Date(2026, 11, 20, 15, 4, 5, 0, time.UTC) }
	return build.New(func(context.Context, int32) (industryMember, error) { return industryMember{}, nil },
		func() hubMarketESI { return hubMarketESI{} }, store, numberedNames{}, numberedNames{}, static, store, "test-agent", build.WithClock(clock)).Operations(), dir
}

func readFacilities(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "facilities.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The facility profile and estimate commands and tools answer the same and
// leave the same facilities.yaml: through both adapters, over separate config
// directories.
func TestCLIAndMCPUseTheSameFacilityProfiles(t *testing.T) {
	cliOps, cliDir := facilityOps(t)
	mcpOps, mcpDir := facilityOps(t)
	const save = "industry profile save --kind upwell --structure-type Sotiyo --system PF-QHK"
	for _, tc := range []struct {
		name string
		args []string
		tool string
		in   string
		want string
	}{
		{"save with repeated rigs and services", append(strings.Fields(save), "--name", "Home",
			"--rigs", "Standup XL-Set Ship Manufacturing Efficiency I", "--rigs", "Standup XL-Set Structure and Component Manufacturing Efficiency I",
			"--services", "manufacturing", "--services", "capital_shipyard", "--facility-tax", "0.01", "--reprocessing-rig-tier", "1", "--notes", "measured"), "save_facility_profile",
			`{"name":"Home","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK","rigs":["Standup XL-Set Ship Manufacturing Efficiency I","Standup XL-Set Structure and Component Manufacturing Efficiency I"],"services":["manufacturing","capital_shipyard"],"facilityTax":0.01,"reprocessingRigTier":1,"notes":"measured"}`,
			`"reprocessingRigTier":1,"rigTypeIds":[37180,43704],"services":["manufacturing","capital_shipyard"]`},
		{"describe", []string{"industry", "profile", "describe", "--name", "home", "--product-name", "Capital Siege Array"}, "describe_facility",
			`{"name":"home","productName":"Capital Siege Array"}`, `"notes":"measured"`},
		// --notes left out keeps the notes instead of sending "", and the name
		// keeps its capitalization.
		{"save again without notes", append(strings.Fields(save), "--name", "HOME"), "save_facility_profile",
			`{"name":"HOME","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK"}`, `"systemName":"PF-QHK"`},
		{"describe what was kept", []string{"industry", "profile", "describe", "--name", "home"}, "describe_facility",
			`{"name":"home"}`, `"profile":{"kind":"upwell","name":"Home","notes":"measured",`},
		{"save with empty notes", append(strings.Fields(save), "--name", "Home", "--notes", ""), "save_facility_profile",
			`{"name":"Home","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK","notes":""}`, `"name":"Home"`},
		{"describe what was cleared", []string{"industry", "profile", "describe", "--name", "home"}, "describe_facility",
			`{"name":"home"}`, `"profile":{"kind":"upwell","name":"Home","structureType":35827,`},
		{"calibrate on a character's job", []string{"industry", "profile", "calibrate", "--name", "Home", "--job", "1", "--character", "7"}, "calibrate_facility_profile",
			`{"name":"Home","jobId":1,"characterId":7}`, `"chargedFee":1000,`},
		{"calibrate on a corporation's job", []string{"industry", "profile", "calibrate", "--name", "Home", "--job", "98", "--character", "7", "--corporation", "98"}, "calibrate_facility_profile",
			`{"name":"Home","jobId":98,"characterId":7,"corporationId":98}`, `"observedAt":"2026-11-20T15:04:05Z"`},
		{"check skills", []string{"industry", "check-skills", "--character-ids", "7", "--character-ids", "7", "--product", "Capital Siege Array"}, "check_build_skills",
			`{"characterIds":[7,7],"product":"Capital Siege Array"}`, `"name":"Test Pilot"`},
		{"job cost, calibrated", []string{"industry", "estimate-job-cost", "--product", "Capital Siege Array", "--facility", "Home", "--runs", "2"}, "estimate_job_cost",
			`{"product":"Capital Siege Array","facility":"Home","runs":2}`, `"calibrated":true`},
		{"job cost, alpha", []string{"industry", "estimate-job-cost", "--product", "Capital Siege Array", "--facility", "Sotiyo", "--runs", "2", "--alpha"}, "estimate_job_cost",
			`{"product":"Capital Siege Array","facility":"Sotiyo","runs":2,"alpha":true}`, `"calibrated":false`},
		{"research", []string{"industry", "estimate-research", "--blueprint", "Capital Siege Array Blueprint", "--facility", "Sotiyo", "--character", "7", "--kind", "me", "--from-level", "8", "--to-level", "10"}, "estimate_research",
			`{"blueprint":"Capital Siege Array Blueprint","facility":"Sotiyo","characterId":7,"kind":"me","fromLevel":8,"toLevel":10}`, `"feeNote":`},
		{"copying", []string{"industry", "estimate-research", "--blueprint", "Capital Siege Array Blueprint", "--facility", "Sotiyo", "--character", "7", "--kind", "copy", "--copies", "2", "--runs-per-copy", "10"}, "estimate_research",
			`{"blueprint":"Capital Siege Array Blueprint","facility":"Sotiyo","characterId":7,"kind":"copy","copies":2,"runsPerCopy":10}`, `"hours":`},
		{"invention", []string{"industry", "estimate-invention", "--product", "Sabre", "--facility", "Sotiyo", "--character", "7", "--hub", "Jita"}, "estimate_invention",
			`{"product":"Sabre","facility":"Sotiyo","characterId":7,"hub":"Jita"}`, `"t1Blueprint":"Thrasher Blueprint"`},
		{"reprocessing", []string{"industry", "estimate-reprocessing", "--character", "7", "--facility", "Tatara"}, "estimate_reprocessing_yield",
			`{"characterId":7,"facility":"Tatara"}`, `"implant":"`},
		{"list", []string{"industry", "profile", "list"}, "list_facility_profiles", `{}`, `"fromJobId":98`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in map[string]any
			if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
				t.Fatal(err)
			}
			fromCLI := throughCLI(t, cli.DefaultTable(), cliOps, tc.args...)
			fromMCP := throughMCP(t, mcpOps, tc.tool, in)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
			if cliFile, mcpFile := readFacilities(t, cliDir), readFacilities(t, mcpDir); cliFile != mcpFile {
				t.Errorf("facilities.yaml differs:\nCLI:\n%s\nMCP:\n%s", cliFile, mcpFile)
			}
		})
	}
}

// --use-implant left out reaches the operation as absent, which counts the
// implant, and --use-implant=false as false, which doesn't.
func TestCLI_EstimateReprocessingUseImplant(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flag    []string
		want    *bool
		implant bool
	}{
		{"left out", nil, nil, true},
		{"true", []string{"--use-implant"}, new(true), true},
		{"false", []string{"--use-implant=false"}, new(false), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, _ := facilityOps(t)
			var got *build.EstimateReprocessingYieldInput
			for i, op := range ops {
				if op.Name == "estimate_reprocessing_yield" {
					ops[i].Run = func(ctx context.Context, in any) (any, error) {
						got = in.(*build.EstimateReprocessingYieldInput)
						return op.Run(ctx, in)
					}
				}
			}
			out := throughCLI(t, cli.DefaultTable(), ops, append([]string{"industry", "estimate-reprocessing", "--character", "7", "--facility", "Tatara"}, tc.flag...)...)
			if got == nil {
				t.Fatal("the operation didn't run")
			}
			if (got.UseImplant == nil) != (tc.want == nil) || tc.want != nil && *got.UseImplant != *tc.want {
				t.Errorf("useImplant = %v, want %v", got.UseImplant, tc.want)
			}
			if strings.Contains(out, `"implant":`) != tc.implant {
				t.Errorf("output %s: want an implant counted %v", out, tc.implant)
			}
		})
	}
}

// What is wrong with the input is a usage error (exit 2), a job ESI doesn't
// list is a failure (exit 1), and neither changes the saved profiles.
func TestCLI_FacilityProfileAndEstimateErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"save: no kind", []string{"industry", "profile", "save", "--name", "X", "--system", "Jita"}, 2, "--kind"},
		{"save: unknown kind", []string{"industry", "profile", "save", "--name", "X", "--kind", "citadel"}, 2, `kind must be npc_station, upwell or starbase, not \"citadel\"`},
		{"save: unknown service", []string{"industry", "profile", "save", "--name", "X", "--kind", "upwell", "--services", "teleporter"}, 2, `unknown service \"teleporter\"`},
		{"save: unknown rig", []string{"industry", "profile", "save", "--name", "X", "--kind", "upwell", "--structure-type", "Sotiyo", "--system", "Jita", "--rigs", "Nope"}, 2, `unknown rig \"Nope\"`},
		{"save: unknown system", []string{"industry", "profile", "save", "--name", "X", "--kind", "upwell", "--structure-type", "Sotiyo", "--system", "Nowhere"}, 2, "Nowhere"},
		{"describe: unknown profile", []string{"industry", "profile", "describe", "--name", "Nope"}, 2, `no facility profile named \"Nope\" (saved: Sotiyo, Tatara)`},
		{"describe: unknown product", []string{"industry", "profile", "describe", "--name", "Sotiyo", "--product-name", "Nope"}, 2, `unknown product \"Nope\"`},
		{"calibrate: no character", []string{"industry", "profile", "calibrate", "--name", "Sotiyo", "--job", "1", "--corporation", "98"}, 2, "--character"},
		{"calibrate: no such job", []string{"industry", "profile", "calibrate", "--name", "Sotiyo", "--job", "404", "--character", "7"}, 1, "job 404 not found"},
		{"check-skills: no characters", []string{"industry", "check-skills", "--product", "Sabre"}, 2, "--character-ids"},
		{"job cost: unknown item", []string{"industry", "estimate-job-cost", "--product", "Nope", "--facility", "Sotiyo", "--runs", "1"}, 2, `unknown item \"Nope\"`},
		{"research: unknown kind", []string{"industry", "estimate-research", "--blueprint", "Capital Siege Array Blueprint", "--facility", "Sotiyo", "--character", "7", "--kind", "nope"}, 2, "kind must be me, te or copy"},
		{"invention: not a T2 item", []string{"industry", "estimate-invention", "--product", "Capital Siege Array", "--facility", "Sotiyo", "--character", "7"}, 2, "nothing invents the Capital Siege Array blueprint"},
		{"reprocessing: no facility", []string{"industry", "estimate-reprocessing", "--character", "7"}, 2, "--facility"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, dir := facilityOps(t)
			before := readFacilities(t, dir)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != tc.code || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want %d, nothing and %q", code, stdout, stderr, tc.code, tc.want)
			}
			if after := readFacilities(t, dir); after != before {
				t.Errorf("facilities.yaml changed to:\n%s", after)
			}
		})
	}
}

// noPlans refuses to save a build plan, for tests that plan none.
type noPlans struct{}

func (noPlans) SavePlan(string, []byte) (string, error) { return "", errors.New("no plans here") }

// planMember is industryMember trained to fly a jump freighter too, owning a
// free 10-run Capital Siege Array copy and some Tritanium at Jita, as its
// corporation does with half the runs and twice the Tritanium.
type planMember struct{ industryMember }

func (m planMember) CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error) {
	out, err := m.industryMember.CharacterSkills(ctx)
	for id, level := range map[int64]int64{21611: 5, 21610: 5, 29029: 4} {
		out.Skills = append(out.Skills, esiapi.CharactersSkillsSkill{SkillId: id, ActiveSkillLevel: level})
	}
	return out, err
}

func (planMember) CharacterBlueprints(context.Context, int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdBlueprintsGetInner{
		{ItemId: 2, TypeId: 21040, MaterialEfficiency: 10, TimeEfficiency: 20, Runs: 10, Quantity: -2, LocationId: 60003760, LocationFlag: "Hangar"}}, 1, nil
}

func (planMember) CorporationBlueprints(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdBlueprintsGetInner{
		{ItemId: 3, TypeId: 21040, MaterialEfficiency: 10, TimeEfficiency: 20, Runs: 5, Quantity: -2, LocationId: 60003760, LocationFlag: "CorpSAG2"}}, 1, nil
}

func (planMember) Assets(context.Context, int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdAssetsGetInner{
		{ItemId: 11, TypeId: 34, LocationId: 60003760, LocationFlag: "Hangar", LocationType: "station", Quantity: 100}}, 1, nil
}

func (planMember) CorporationAssets(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	return []esiapi.CorporationsCorporationIdAssetsGetInner{
		{ItemId: 12, TypeId: 34, LocationId: 60003760, LocationFlag: "CorpSAG2", LocationType: "station", Quantity: 200}}, 1, nil
}

// plentyESI is hubMarketESI with all anyone could buy of everything.
type plentyESI struct{ hubMarketESI }

func (m plentyESI) MarketOrders(ctx context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	out, pages, err := m.hubMarketESI.MarketOrders(ctx, regionID, orderType, typeID, page)
	for i := range out {
		out[i].VolumeRemain = 1e9
	}
	return out, pages, err
}

// planOps builds the build operations, as commands.Operations does over a real
// config store that the plans are saved beside, in a new directory. It returns
// the directory and every character whose client was opened.
func planOps(t *testing.T) (ops []operation.Operation, dir string, opened *[]int32) {
	t.Helper()
	dir = t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}},
		FacilityProfiles: []config.FacilityProfile{
			{Name: "Sotiyo", Kind: "upwell", StructureType: 35827, SystemID: 30001324, StationID: 60003760, Services: []string{"manufacturing", "capital_shipyard"}},
			{Name: "Tatara", Kind: "upwell", StructureType: 35836, SystemID: 30001324, Services: []string{"reprocessing"}, ReprocessingRigTier: 1}},
		HaulProfiles: []config.HaulProfile{{Name: "JF", ShipTypeID: 28846, PilotID: 7, HoldM3: 158400}},
	}); err != nil {
		t.Fatal(err)
	}
	opened = new([]int32)
	open := func(_ context.Context, id int32) (planMember, error) {
		*opened = append(*opened, id)
		return planMember{}, nil
	}
	static := gatedSDE{sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("invention"))}
	clock := func() time.Time { return time.Date(2027, 1, 1, 12, 30, 0, 0, time.UTC) }
	return build.New(open, func() plentyESI { return plentyESI{} }, store, numberedNames{}, numberedNames{}, static, store, "test-agent", build.WithClock(clock)).Operations(), dir, opened
}

// savedPlans reads every plan saved under dir, by file name.
func savedPlans(t *testing.T, dir string) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "plans", "*"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(raw)
	}
	return out
}

// withoutDir is a plan's JSON with the directory it was saved in left out,
// which is the one thing two config directories may differ in.
func withoutDir(t *testing.T, data, dir string) string {
	t.Helper()
	quoted, err := json.Marshal(dir)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(data, strings.Trim(string(quoted), `"`), "")
}

// The blueprint, stock, ore mix and build plan commands and tools answer the
// same, and a plan is saved as the same bytes under the same name: through
// both adapters, over separate config directories.
func TestCLIAndMCPPlanTheSameBuilds(t *testing.T) {
	cliOps, cliDir, _ := planOps(t)
	mcpOps, mcpDir, _ := planOps(t)
	const siege = "20270101T123000Z-capital-siege-array.json"
	plan := []string{"industry", "plan-build", "--character", "7", "--product", "Capital Siege Array", "--facility", "Sotiyo"}
	for _, tc := range []struct {
		name string
		args []string
		tool string
		in   string
		want string
	}{
		{"blueprints", []string{"industry", "find-blueprints", "--character", "7"}, "find_owned_blueprints", `{"characterId":7}`, `"freeRuns":10`},
		{"blueprints of a corporation by product", []string{"industry", "find-blueprints", "--character", "7", "--corporation", "98", "--product", "Capital Siege Array"}, "find_owned_blueprints",
			`{"characterId":7,"corporationId":98,"product":"Capital Siege Array"}`, `"freeRuns":5`},
		{"blueprints by name", []string{"industry", "find-blueprints", "--character", "7", "--blueprint", "nothing"}, "find_owned_blueprints",
			`{"characterId":7,"blueprint":"nothing"}`, `{"blueprints":null,"groups":null}`},
		{"stock", []string{"industry", "check-stock", "--json", `{"characterId":7,"locationId":60003760,"materials":[{"name":"Tritanium","quantity":150}]}`}, "check_material_stock",
			`{"characterId":7,"locationId":60003760,"materials":[{"name":"Tritanium","quantity":150}]}`, `"inStock":100,"name":"Tritanium","needed":150,"remaining":50`},
		{"stock of a corporation's division", []string{"industry", "check-stock", "--json", `{"characterId":7,"corporationId":98,"division":"CorpSAG2","locationId":60003760,"materials":[{"typeId":34,"quantity":150}]}`}, "check_material_stock",
			`{"characterId":7,"corporationId":98,"division":"CorpSAG2","locationId":60003760,"materials":[{"typeId":34,"quantity":150}]}`, `"inStock":200,"name":"Tritanium","needed":150,"remaining":0`},
		{"ore mix", []string{"industry", "solve-ore-mix", "--json", `{"refinerId":7,"facility":"Tatara","minerals":[{"name":"Tritanium","quantity":1000},{"name":"Pyerite","quantity":1000}]}`}, "solve_ore_mix",
			`{"refinerId":7,"facility":"Tatara","minerals":[{"name":"Tritanium","quantity":1000},{"name":"Pyerite","quantity":1000}]}`, `"yieldBasis":"yields per ore at Tatara by character 7 with `},
		{"plan", plan, "plan_build", `{"characterId":7,"product":"Capital Siege Array","facility":"Sotiyo"}`, `"units":10}`},
		{"plan for a corporation", append(slices.Clone(plan), "--corporation", "98", "--ignore-stock", "--builder-ids", "7", "--blueprint-item-ids", "3", "--freight-per-m3", "250.5"), "plan_build",
			`{"characterId":7,"product":"Capital Siege Array","facility":"Sotiyo","corporationId":98,"ignoreStock":true,"builderIds":[7],"blueprintItemIds":[3],"freightPerM3":250.5}`, `"units":5}`},
		{"plan hauled with compressed ore", append(slices.Clone(plan), "--haul-profile", "JF", "--use-compressed-ore", "--refine-facility", "Tatara", "--quantity", "2"), "plan_build",
			`{"characterId":7,"product":"Capital Siege Array","facility":"Sotiyo","haulProfile":"JF","useCompressedOre":true,"refineFacility":"Tatara","quantity":2}`, `"oreMix":{`},
		// decisions has no flag, so giving it means giving everything as JSON.
		{"plan with decisions", []string{"industry", "plan-build", "--json", `{"characterId":7,"product":"Capital Siege Array","facility":"Sotiyo","decisions":{"Reinforced Carbon Fiber":"buy"}}`}, "plan_build",
			`{"characterId":7,"product":"Capital Siege Array","facility":"Sotiyo","decisions":{"Reinforced Carbon Fiber":"buy"}}`, `"reason":"your choice"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in map[string]any
			if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
				t.Fatal(err)
			}
			fromCLI := withoutDir(t, throughCLI(t, cli.DefaultTable(), cliOps, tc.args...), cliDir)
			fromMCP := withoutDir(t, throughMCP(t, mcpOps, tc.tool, in), mcpDir)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
			cliPlans, mcpPlans := savedPlans(t, cliDir), savedPlans(t, mcpDir)
			if !maps.Equal(cliPlans, mcpPlans) {
				t.Errorf("the saved plans differ:\nCLI:\n%s\nMCP:\n%s", cliPlans, mcpPlans)
			}
			if tc.tool == "plan_build" && (len(cliPlans) != 1 || cliPlans[siege] == "" || !strings.Contains(fromCLI, siege)) {
				t.Errorf("saved %v, want %s, named in %s", cliPlans, siege, fromCLI)
			}
			if tc.tool != "plan_build" && len(cliPlans) != 0 {
				t.Errorf("%s saved %v", tc.tool, cliPlans)
			}
		})
	}
}

// useImplant left out reaches plan_build and solve_ore_mix as absent, which
// counts the refiner's implant, and false as false, which doesn't.
func TestCLI_PlanBuildAndSolveOreMixUseImplant(t *testing.T) {
	plan := func(flag ...string) []string {
		return append([]string{"industry", "plan-build", "--character", "7", "--product", "Capital Siege Array", "--facility", "Sotiyo", "--use-compressed-ore", "--refine-facility", "Tatara"}, flag...)
	}
	mix := func(field string) []string {
		return []string{"industry", "solve-ore-mix", "--json", `{"refinerId":7,"facility":"Tatara","minerals":[{"name":"Pyerite","quantity":1000}]` + field + `}`}
	}
	for _, tc := range []struct {
		name string
		args []string
		want *bool
	}{
		{"plan: left out", plan(), nil},
		{"plan: true", plan("--use-implant"), new(true)},
		{"plan: false", plan("--use-implant=false"), new(false)},
		{"mix: left out", mix(""), nil},
		{"mix: true", mix(`,"useImplant":true`), new(true)},
		{"mix: false", mix(`,"useImplant":false`), new(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, _, _ := planOps(t)
			var got *bool
			ran := false
			for i, op := range ops {
				if op.Name == "plan_build" || op.Name == "solve_ore_mix" {
					ops[i].Run = func(ctx context.Context, in any) (any, error) {
						ran = true
						switch in := in.(type) {
						case *build.PlanBuildInput:
							got = in.UseImplant
						case *build.SolveOreMixInput:
							got = in.UseImplant
						}
						return op.Run(ctx, in)
					}
				}
			}
			out := throughCLI(t, cli.DefaultTable(), ops, tc.args...)
			if !ran {
				t.Fatal("the operation didn't run")
			}
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("useImplant = %v, want %v", got, tc.want)
			}
			if implant := tc.want == nil || *tc.want; strings.Contains(out, "Beancounter") != implant {
				t.Errorf("output %s: want an implant counted %v", out, implant)
			}
		})
	}
}

// What is wrong with the input is a usage error (exit 2); missing flags are one
// before any client is opened, and no failed plan saves a file.
func TestCLI_PlanBuildAndOwnershipErrors(t *testing.T) {
	plan := func(flags ...string) []string {
		return append([]string{"industry", "plan-build", "--character", "7", "--facility", "Sotiyo"}, flags...)
	}
	for _, tc := range []struct {
		name   string
		args   []string
		code   int
		want   string
		opened bool // whether a client may have been opened
	}{
		{"find: no character", []string{"industry", "find-blueprints"}, 2, "--character", false},
		{"find: corporation alone", []string{"industry", "find-blueprints", "--corporation", "98"}, 2, "--character", false},
		{"find: unknown product", []string{"industry", "find-blueprints", "--character", "7", "--product", "Nope"}, 2, `unknown item \"Nope\"`, true},
		{"find: unknown character", []string{"industry", "find-blueprints", "--character", "8"}, 1, "character 8: character not found", false},
		{"stock: flags can't give materials", []string{"industry", "check-stock", "--character", "7", "--location", "60003760"}, 2, "--json", false},
		{"stock: corporation alone", []string{"industry", "check-stock", "--json", `{"corporationId":98,"locationId":1,"materials":[]}`}, 2, "characterId", false},
		{"stock: unknown item", []string{"industry", "check-stock", "--json", `{"characterId":7,"locationId":1,"materials":[{"name":"Nope","quantity":1}]}`}, 2, `unknown item \"Nope\"`, false},
		{"mix: flags can't give minerals", []string{"industry", "solve-ore-mix", "--refiner", "7", "--facility", "Tatara"}, 2, "--json", false},
		{"mix: unknown facility", []string{"industry", "solve-ore-mix", "--json", `{"refinerId":7,"facility":"Nope","minerals":[{"name":"Pyerite","quantity":1}]}`}, 2, `no facility profile named \"Nope\"`, false},
		{"plan: no product", plan(), 2, "--product", false},
		{"plan: corporation alone", []string{"industry", "plan-build", "--corporation", "98", "--product", "Capital Siege Array", "--facility", "Sotiyo"}, 2, "--character", false},
		{"plan: decisions beside flags", plan("--product", "Capital Siege Array", "--json", `{"decisions":{"Tritanium":"buy"}}`), 2, "--json", false},
		{"plan: raw material", plan("--product", "Tritanium"), 2, "plan build: Tritanium isn't manufactured or reacted", false},
		{"plan: unknown haul profile", plan("--product", "Capital Siege Array", "--haul-profile", "Nope"), 2, `no haul profile named \"Nope\"`, true},
		{"plan: unknown builder", plan("--product", "Capital Siege Array", "--builder-ids", "8"), 1, "plan build: character 8: character not found", true},
		{"plan: no free copies", plan("--product", "Capital Siege Array", "--blueprint-item-ids", "404"), 2, "pass --quantity, or quantity in the --json input to plan from an original", true},
		{"plan: no refinery", plan("--product", "Capital Siege Array", "--use-compressed-ore"), 2, "plan build: --use-compressed-ore needs --refine-facility, or refineFacility in the --json input", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, dir, opened := planOps(t)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != tc.code || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want %d, nothing and %q", code, stdout, stderr, tc.code, tc.want)
			}
			if !tc.opened && len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
			if plans := savedPlans(t, dir); len(plans) != 0 {
				t.Errorf("saved %v, want nothing", plans)
			}
		})
	}
	// MCP words the same errors with the field names.
	ops, _, _ := planOps(t)
	for want, rest := range map[string]map[string]any{
		"plan build: useCompressedOre needs refineFacility": {"useCompressedOre": true},
		"plan build: no free copies of the Capital Siege Array blueprint found; pass quantity to plan from an original or without owned blueprints": {"blueprintItemIds": []int64{404}},
	} {
		in := map[string]any{"characterId": 7, "product": "Capital Siege Array", "facility": "Sotiyo"}
		maps.Copy(in, rest)
		if got := mcpErrorText(t, ops, "plan_build", in); got != want {
			t.Errorf("MCP error = %q, want %q", got, want)
		}
	}
}

// recordingRouteESI records what get_route asked ESI for.
type recordingRouteESI struct {
	fakePublicESI
	avoid      []int64
	connection []esiapi.RouteConnection
	preference *string
	penalty    *int64
}

func (r *recordingRouteESI) Route(_ context.Context, origin, destination int64, avoid []int64, connections []esiapi.RouteConnection, preference *string, penalty *int64) ([]int64, error) {
	r.avoid, r.connection, r.preference, r.penalty = avoid, connections, preference, penalty
	return []int64{origin, destination}, nil
}

// recordedRouteOps builds the route operations over rec.
func recordedRouteOps(rec *recordingRouteESI) []operation.Operation {
	return route.New(func(context.Context, int32) (fakeMemberESI, error) { return fakeMemberESI{}, nil },
		func() *recordingRouteESI { return rec }, onePilot{}, numberedNames{}, fakeStructureSDE{}, "test-agent").Operations()
}

// route plan sends ESI only the flags that were set: a preference or a
// security penalty left out stays nil instead of reaching ESI as "" or 0, and
// a penalty of 0 given on purpose reaches it as 0. The connections have no
// flag, so they arrive through --json, which then carries the whole input.
func TestCLI_RoutePlanForwardsOnlyTheFlagsGiven(t *testing.T) {
	for _, tc := range []struct {
		name            string
		args            []string
		wantAvoid       []int64
		wantConnections []esiapi.RouteConnection
		wantPreference  string // "" means nil
		wantPenalty     *int64
	}{
		{"neither", []string{"--origin-system", "1", "--destination-system", "2"}, nil, nil, "", nil},
		{"preference only", []string{"--origin-system", "1", "--destination-system", "2", "--preference", "LessSecure"}, nil, nil, "LessSecure", nil},
		{"penalty of zero", []string{"--origin-system", "1", "--destination-system", "2", "--security-penalty", "0"}, nil, nil, "", new(int64)},
		{"avoid and penalty", []string{"--origin-system", "1", "--destination-system", "2", "--avoid-systems", "5", "--avoid-systems", "6", "--security-penalty", "3"},
			[]int64{5, 6}, nil, "", new(int64(3))},
		{"connections through json", []string{"--json", `{"originSystemId":1,"destinationSystemId":2,"connections":[{"from":1,"to":2}]}`},
			nil, []esiapi.RouteConnection{{From: 1, To: 2}}, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recordingRouteESI{}
			ops := recordedRouteOps(rec)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"route", "plan"}, tc.args...)...)
			if !strings.Contains(got, `"route":[1,2]`) {
				t.Errorf("output %s lacks the route", got)
			}
			if !slices.Equal(rec.avoid, tc.wantAvoid) || !slices.Equal(rec.connection, tc.wantConnections) {
				t.Errorf("ESI got avoid %v and connections %v, want %v and %v", rec.avoid, rec.connection, tc.wantAvoid, tc.wantConnections)
			}
			if tc.wantPreference == "" && rec.preference != nil || tc.wantPreference != "" && (rec.preference == nil || *rec.preference != tc.wantPreference) {
				t.Errorf("ESI got preference %v, want %q (\"\" is nil)", rec.preference, tc.wantPreference)
			}
			if (tc.wantPenalty == nil) != (rec.penalty == nil) || tc.wantPenalty != nil && *tc.wantPenalty != *rec.penalty {
				t.Errorf("ESI got penalty %v, want %v", rec.penalty, tc.wantPenalty)
			}
		})
	}
}

// route plan, like every command, is a usage error before ESI is asked when a
// required system is missing.
func TestCLI_RoutePlanNeedsBothSystems(t *testing.T) {
	rec := &recordingRouteESI{}
	ops := recordedRouteOps(rec)
	for _, args := range [][]string{{"--origin-system", "1"}, {"--destination-system", "2"}} {
		stdout, stderr, code := exitOf(t, ops, append([]string{"route", "plan"}, args...)...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "--") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want 2 naming the missing flag", args, code, stdout, stderr)
		}
	}
}

// routeMember is a trained jump freighter pilot.
type routeMember struct{ fakeMemberESI }

func (routeMember) CharacterSkills(context.Context) (*esiapi.CharactersSkills, error) {
	return &esiapi.CharactersSkills{Skills: []esiapi.CharactersSkillsSkill{
		{SkillId: 21611, ActiveSkillLevel: 5}, {SkillId: 21610, ActiveSkillLevel: 5}, {SkillId: 29029, ActiveSkillLevel: 4}}}, nil
}

// gatedSDE is the fixture SDE with a stargate between Jita and Hakonen.
type gatedSDE struct{ *sde.Store }

func (gatedSDE) StargateConnections(context.Context, string) ([][2]int64, error) {
	return [][2]int64{{30000142, 30001448}, {30001448, 30000142}}, nil
}

// savedRouteOps builds the route operations over the fixture SDE and a real
// config store in a new directory, which it returns, holding one Nomad's haul
// profile.
func savedRouteOps(t *testing.T) ([]operation.Operation, string) {
	t.Helper()
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}},
		HaulProfiles: []config.HaulProfile{{Name: "JF", ShipTypeID: 28846, PilotID: 7, HoldM3: 158400}}}); err != nil {
		t.Fatal(err)
	}
	return route.New(func(context.Context, int32) (routeMember, error) { return routeMember{}, nil },
		func() hubMarketESI { return hubMarketESI{} }, store, numberedNames{},
		gatedSDE{sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"))}, "test-agent").Operations(), dir
}

func readRoutes(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "routes.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The jump route commands and tools answer the same and leave the same
// routes.yaml: through both adapters, over separate config directories.
func TestCLIAndMCPUseTheSameRoutes(t *testing.T) {
	cliOps, cliDir := savedRouteOps(t)
	mcpOps, mcpDir := savedRouteOps(t)
	for _, tc := range []struct {
		args []string
		tool string
		in   string
		want string
	}{
		{[]string{"route", "saved", "save", "--name", "JF out", "--systems", "Jita", "--systems", "Hakonen", "--systems", "NL6V-7", "--systems", "PF-QHK",
			"--ship-class", "jump_freighter", "--notes", "quiet"}, "save_route",
			`{"name":"JF out","systems":["Jita","Hakonen","NL6V-7","PF-QHK"],"shipClass":"jump_freighter","notes":"quiet"}`, `"new":"added"`},
		// --notes left out keeps the notes instead of sending "".
		{[]string{"route", "saved", "save", "--name", "jf OUT", "--systems", "Jita", "--systems", "Hakonen", "--systems", "NL6V-7", "--systems", "PF-QHK"}, "save_route",
			`{"name":"jf OUT","systems":["Jita","Hakonen","NL6V-7","PF-QHK"]}`, `{"changes":[],"route":{"name":"JF out","notes":"quiet","shipClass":"jump_freighter"`},
		{[]string{"route", "saved", "list"}, "list_routes", `{}`, `"name":"JF out"`},
		{[]string{"route", "plan-jump", "--haul-profile", "JF", "--from", "Jita", "--to", "PF-QHK", "--route", "JF out"}, "plan_jump_route",
			`{"haulProfile":"JF","from":"Jita","to":"PF-QHK","route":"JF out"}`, `"url":"https://evemaps.dotlan.net/jump/Nomad,554/Jita:Hakonen:NL6V-7:PF-QHK"`},
		{[]string{"route", "plan-jump", "--haul-profile", "JF", "--from", "PF-QHK", "--to", "Hakonen", "--waypoints", "PF-QHK", "--waypoints", "NL6V-7", "--waypoints", "Hakonen"}, "plan_jump_route",
			`{"haulProfile":"JF","from":"PF-QHK","to":"Hakonen","waypoints":["PF-QHK","NL6V-7","Hakonen"]}`, `"systems":[30001324,30000855,30001448]`},
		{[]string{"route", "saved", "delete", "--name", "JF out"}, "delete_route", `{"name":"JF out"}`, `{"deleted":"JF out"}`},
	} {
		t.Run(strings.Join(tc.args[:3], " "), func(t *testing.T) {
			var in map[string]any
			if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
				t.Fatal(err)
			}
			fromCLI := throughCLI(t, cli.DefaultTable(), cliOps, tc.args...)
			fromMCP := throughMCP(t, mcpOps, tc.tool, in)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
			if cliFile, mcpFile := readRoutes(t, cliDir), readRoutes(t, mcpDir); cliFile != mcpFile {
				t.Errorf("routes.yaml differs:\nCLI:\n%s\nMCP:\n%s", cliFile, mcpFile)
			}
		})
	}
}

// prefs has no flag, so it comes through --json, which then carries the whole
// input: maxGates left out reaches the operation as nil (no limit) and 0 as 0
// (no gates), which flags a pinned route that takes one.
func TestCLI_RoutePlanJumpPrefsThroughJSON(t *testing.T) {
	const flagged = `"brokenPreferences":["takes 1 gates, more than your limit of 0"]`
	for _, tc := range []struct {
		name, prefs string
		want        *int
	}{
		{"maxGates left out", `{"optimize":"jumps"}`, nil},
		{"maxGates 0", `{"maxGates":0}`, new(int)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, _ := savedRouteOps(t)
			var got *route.PlanJumpRouteInput
			for i, op := range ops {
				if op.Name == "plan_jump_route" {
					ops[i].Run = func(ctx context.Context, in any) (any, error) {
						got = in.(*route.PlanJumpRouteInput)
						return op.Run(ctx, in)
					}
				}
			}
			out := throughCLI(t, cli.DefaultTable(), ops, "route", "plan-jump", "--json",
				`{"haulProfile":"JF","from":"PF-QHK","to":"Jita","waypoints":["PF-QHK","NL6V-7","Hakonen","Jita"],"prefs":`+tc.prefs+`}`)
			if got == nil || got.Prefs == nil {
				t.Fatalf("the operation got %+v, want prefs", got)
			}
			if mg := got.Prefs.MaxGates; (mg == nil) != (tc.want == nil) || mg != nil && *mg != *tc.want {
				t.Errorf("maxGates = %v, want %v", mg, tc.want)
			}
			if strings.Contains(out, flagged) != (tc.want != nil) {
				t.Errorf("output %s: want the gate flagged only by a limit of 0", out)
			}
		})
	}
}

// What is wrong with a route's input is a usage error (exit 2) with the text
// MCP clients read, and nothing is saved.
func TestCLI_RouteUsageErrors(t *testing.T) {
	plan := []string{"route", "plan-jump", "--from", "Jita", "--to", "PF-QHK"}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"save: unknown system", []string{"route", "saved", "save", "--name", "X", "--systems", "Jita", "--systems", "Nowhere"}, `save route: unknown system \"Nowhere\"`},
		{"save: one system", []string{"route", "saved", "save", "--name", "X", "--systems", "Jita"}, "needs at least two systems"},
		{"save: no systems", []string{"route", "saved", "save", "--name", "X"}, "--systems"},
		{"delete: unknown route", []string{"route", "saved", "delete", "--name", "X"}, `no saved route named \"X\"`},
		{"plan: no profile", plan, "--haul-profile"},
		{"plan: unknown profile", append(slices.Clone(plan), "--haul-profile", "Nope"), `no haul profile named \"Nope\"`},
		{"plan: waypoints and route", append(slices.Clone(plan), "--haul-profile", "JF", "--route", "X", "--waypoints", "Jita"), "give waypoints or route, not both"},
		{"plan: json with a flag", append(slices.Clone(plan), "--json", `{"haulProfile":"JF","from":"Jita","to":"PF-QHK"}`), "--json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, dir := savedRouteOps(t)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want 2, nothing and %q", code, stdout, stderr, tc.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "routes.yaml")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("routes.yaml: %v, want it never written", err)
			}
		})
	}
}

// inventoryOps builds the logistics operations over fakes that record which
// character's client each call opened.
func inventoryOps() (ops []operation.Operation, opened *[]int32) {
	opened = new([]int32)
	open := func(_ context.Context, id int32) (inventoryMember, error) {
		*opened = append(*opened, id)
		return inventoryMember{}, nil
	}
	// The asset and clone operations are here only so the logistics text can
	// name list_assets and list_jump_clones.
	return slices.Concat(
		logistics.New(open, onePilot{}, numberedNames{}, numberedNames{}, numberedNames{}, (*sde.Store)(nil), fixtureRouting(gatedSDE{}), "test-agent").Operations(),
		asset.New(open, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
		clone.New(open, onePilot{}, numberedNames{}, (*sde.Store)(nil), "test-agent").Operations(),
	), opened
}

// logistics inventory names the acting character --character, and
// --character-ids the characters whose own assets to include. A corporation
// is read through the acting character, and giving one without the other is a
// usage error with the CLI's words, before any client is opened; MCP says the
// same with the field names.
func TestCLI_InventoryCorporationAndActingCharacterGoTogether(t *testing.T) {
	const cliText = "list location assets: --corporation and --character go together"
	const mcpText = "list location assets: corporationId and corporationCharacterId go together"
	for name, args := range map[string][]string{
		"corporation only": {"--location", "60003760", "--corporation", "98000001"},
		"character only":   {"--location", "60003760", "--character", "7"},
	} {
		t.Run(name, func(t *testing.T) {
			ops, opened := inventoryOps()
			stdout, stderr, code := exitOf(t, ops, append([]string{"logistics", "inventory"}, args...)...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, cliText) {
				t.Errorf("exit %d, stdout %q, stderr %q, want 2, nothing and %q", code, stdout, stderr, cliText)
			}
			if len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
		})
	}
	ops, _ := inventoryOps()
	for _, op := range ops {
		if op.Name != "list_location_assets" {
			continue
		}
		in, err := op.Decode([]byte(`{"locationId":60003760,"corporationId":98000001}`))
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if _, err := op.Run(context.Background(), in); err == nil || err.Error() != mcpText || !errors.Is(err, operation.ErrInvalidInput) {
			t.Errorf("MCP-side error = %v, want bad input saying %q", err, mcpText)
		}
	}
}

// logistics inventory reads the characters asked for, or every logged-in one,
// and a corporation through the acting character.
func TestCLI_InventoryOwnerFlags(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantOpened []int32
		want       string
	}{
		{"every character", []string{"--location", "60003760"}, []int32{7}, `"owner":"Test Pilot"`},
		{"listed character", []string{"--location", "60003760", "--character-ids", "7"}, []int32{7}, `"owner":"Test Pilot"`},
		{"with a corporation", []string{"--location", "60003760", "--corporation", "98000001", "--character", "7"}, []int32{7, 7}, `"owner":"corporation 98000001"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, opened := inventoryOps()
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"logistics", "inventory"}, tc.args...)...)
			if !strings.Contains(got, tc.want) {
				t.Errorf("output %s lacks %s", got, tc.want)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

// logistics inventory --location is required, and an unknown character is
// named before any client is opened.
func TestCLI_InventoryNeedsALocationAndAKnownCharacter(t *testing.T) {
	ops, opened := inventoryOps()
	if stdout, stderr, code := exitOf(t, ops, "logistics", "inventory"); code != 2 || stdout != "" || !strings.Contains(stderr, "--location") {
		t.Errorf("no location: exit %d, stdout %q, stderr %q, want 2 naming --location", code, stdout, stderr)
	}
	if _, stderr, code := exitOf(t, ops, "logistics", "inventory", "--location", "60003760", "--character-ids", "9"); code == 0 || !strings.Contains(stderr, "character 9") {
		t.Errorf("unknown character: exit %d, stderr %q, want a failure naming character 9", code, stderr)
	}
	if len(*opened) != 0 {
		t.Errorf("opened clients for %v, want none", *opened)
	}
}

// ship estimate-hold: --ship-item reads the ship from its owner's assets and
// wins over --ship-type and --modules, which are then ignored even when they
// name nothing real, exactly as the MCP tool does; no error is added for the
// conflict.
func TestCLI_ShipItemWinsOverShipTypeAndModules(t *testing.T) {
	ops, opened := shipOps(t)
	got := throughCLI(t, cli.DefaultTable(), ops, "ship", "estimate-hold", "--ship-item", "500", "--owner", "7",
		"--ship-type", "Rhea", "--modules", "Nope")
	for _, want := range []string{`"ship":"Ark"`, `"shipName":"ship [500]"`, `"modules":["Expanded Cargohold II","Expanded Cargohold II"]`, `"cargoUsedM3":40`} {
		if !strings.Contains(got, want) {
			t.Errorf("output %s lacks %s", got, want)
		}
	}
	// One client for the owner's assets and one for the pilot's skills, the
	// owner being the pilot.
	if !slices.Equal(*opened, []int32{7, 7}) {
		t.Errorf("opened clients for %v, want the owner's only", *opened)
	}
}

// --modules is repeatable: each flag is one module by name, in order, and a
// name with spaces stays one module.
func TestCLI_ShipModulesRepeat(t *testing.T) {
	ops, opened := shipOps(t)
	got := throughCLI(t, cli.DefaultTable(), ops, "ship", "estimate-hold", "--ship-type", "Venture",
		"--modules", "Expanded Cargohold II", "--modules", "Small Cargohold Optimization I")
	if !strings.Contains(got, `"modules":["Expanded Cargohold II","Small Cargohold Optimization I"]`) {
		t.Errorf("output %s lacks both modules in order", got)
	}
	if len(*opened) != 0 {
		t.Errorf("opened clients for %v, want none for an untrained pilot", *opened)
	}
}

// ship estimate-cyno lists the skill the lighter lacks and says the generator
// doesn't fit a hull that can't carry it.
func TestCLI_ShipEstimateCynoMissingSkill(t *testing.T) {
	ops, _ := shipOps(t)
	got := throughCLI(t, cli.DefaultTable(), ops, "ship", "estimate-cyno", "--ship-type", "Ark", "--lighter", "7", "--cyno", "industrial")
	for _, want := range []string{`"missingSkills":["Cynosural Field Theory I"]`, `"generatorDoesntFit":true`} {
		if !strings.Contains(got, want) {
			t.Errorf("output %s lacks %s", got, want)
		}
	}
}

// What is wrong with a ship's input is a usage error (exit 2) before a
// character's client is opened, whichever ship command finds it.
func TestCLI_ShipUsageErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"hold: no ship", []string{"ship", "estimate-hold"}, "give shipItemId, or shipType with its modules"},
		{"hold: modules alone", []string{"ship", "estimate-hold", "--modules", "Expanded Cargohold II"}, "give shipItemId, or shipType with its modules"},
		{"hold: item without an owner or pilot", []string{"ship", "estimate-hold", "--ship-item", "500"}, "needs ownerId or a pilot"},
		{"hold: unknown module", []string{"ship", "estimate-hold", "--ship-type", "Venture", "--modules", "Nope"}, "unknown type"},
		{"cyno: unknown kind", []string{"ship", "estimate-cyno", "--ship-type", "Venture", "--lighter", "7", "--cyno", "big"}, "cyno must be standard, industrial or covert, not"},
		{"cyno: no lighter", []string{"ship", "estimate-cyno", "--ship-type", "Venture", "--cyno", "industrial"}, "--lighter"},
		{"cyno: no kind", []string{"ship", "estimate-cyno", "--ship-type", "Venture", "--lighter", "7"}, "--cyno"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, opened := shipOps(t)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want 2, nothing and %q", code, stdout, stderr, tc.want)
			}
			if len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
		})
	}
}

// haulOps builds the haul operations over the fixture SDE and a real config
// store in a new directory, which it returns, holding character 7's Nomad as a
// haul profile. opened records which characters' clients were opened.
func haulOps(t *testing.T) (ops []operation.Operation, dir string, opened *[]int32) {
	t.Helper()
	dir, opened = t.TempDir(), new([]int32)
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}},
		HaulProfiles: []config.HaulProfile{{Name: "JF", ShipTypeID: 28846, PilotID: 7, HoldM3: 158400}}}); err != nil {
		t.Fatal(err)
	}
	trained, err := routeMember{}.CharacterSkills(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return haulAndShipOps(t, func(_ context.Context, id int32) (shipMember, error) {
		*opened = append(*opened, id)
		return shipMember{skills: trained}, nil
	}, store), dir, opened
}

// readHaulFiles is the files the haul profile commands write, "" for one not
// written.
func readHaulFiles(t *testing.T, dir string) string {
	t.Helper()
	var all strings.Builder
	for _, name := range []string{"haul_profiles.yaml", "routes.yaml"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		fmt.Fprintf(&all, "--- %s\n%s", name, raw)
	}
	return all.String()
}

// The haul commands and tools answer the same and leave the same files:
// through both adapters, over separate config directories.
func TestCLIAndMCPUseTheSameHaulProfiles(t *testing.T) {
	cliOps, cliDir, _ := haulOps(t)
	mcpOps, mcpDir, _ := haulOps(t)
	const (
		save    = `{"name":"Main","ship":"Nomad","pilotId":7,"holdM3":158400,"outbound":["Jita","Hakonen","NL6V-7","PF-QHK"],"prefs":{"maxGates":1},"notes":"quiet"}`
		resave  = `{"name":"main","ship":"Nomad","pilotId":7,"holdM3":160000,"outboundRoute":"main OUTBOUND","prefs":{}}`
		fromArk = `{"name":"Ark","ship":"","pilotId":7,"shipItemId":500,"prefs":{}}`
		plan    = `{"haulProfile":"Main","from":"Jita","to":"PF-QHK","items":[{"name":"Tritanium","quantity":10}]}`
	)
	for _, tc := range []struct {
		name string
		args []string
		tool string
		in   string
		want string
	}{
		{"save", []string{"haul", "profile", "save", "--json", save}, "save_haul_profile", save, `"outboundRoute":"Main outbound"`},
		{"save again", []string{"haul", "profile", "save", "--json", resave}, "save_haul_profile", resave, `{"holdM3":160000,"name":"Main","notes":"quiet"`},
		{"save from the ship", []string{"haul", "profile", "save", "--json", fromArk}, "save_haul_profile", fromArk, `"shipName":"Ark"`},
		{"list", []string{"haul", "profile", "list"}, "list_haul_profiles", `{}`, `"name":"Ark"`},
		{"plan", []string{"haul", "plan", "--json", plan}, "plan_haul", plan, `Jita:Hakonen:NL6V-7:PF-QHK`},
		{"delete", []string{"haul", "profile", "delete", "--name", "jf"}, "delete_haul_profile", `{"name":"jf"}`, `{"deleted":"jf"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in map[string]any
			if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
				t.Fatal(err)
			}
			fromCLI := throughCLI(t, cli.DefaultTable(), cliOps, tc.args...)
			fromMCP := throughMCP(t, mcpOps, tc.tool, in)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
			if cliFiles, mcpFiles := readHaulFiles(t, cliDir), readHaulFiles(t, mcpDir); cliFiles != mcpFiles {
				t.Errorf("files differ:\nCLI:\n%s\nMCP:\n%s", cliFiles, mcpFiles)
			}
		})
	}
}

// A saved profile's maxGates comes only through --json: left out it is saved
// as no limit, and 0 as no gates at all.
func TestCLI_HaulProfileSaveMaxGates(t *testing.T) {
	for name, tc := range map[string]struct {
		prefs string
		want  *int
	}{
		"left out": {`{"optimize":"jumps"}`, nil},
		"zero":     {`{"maxGates":0}`, new(int)},
	} {
		t.Run(name, func(t *testing.T) {
			ops, dir, _ := haulOps(t)
			throughCLI(t, cli.DefaultTable(), ops, "haul", "profile", "save", "--json", `{"name":"X","ship":"Nomad","pilotId":7,"holdM3":1,"prefs":`+tc.prefs+`}`)
			cfg, err := config.NewStoreAt(filepath.Join(dir, "config.json")).Load()
			if err != nil {
				t.Fatal(err)
			}
			prof, _ := cfg.HaulProfile("X")
			if mg := prof.Prefs.MaxGates; (mg == nil) != (tc.want == nil) || mg != nil && *mg != *tc.want {
				t.Errorf("saved maxGates = %v, want %v", mg, tc.want)
			}
		})
	}
}

// What is wrong with a haul command's input is a usage error (exit 2) worded
// with the CLI's commands and flags, before a client is opened or a file is
// changed.
func TestCLI_HaulUsageErrors(t *testing.T) {
	const pair = "list haul ships: --corporation and --character go together"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"plan: nothing", []string{"haul", "plan"}, "--json"},
		{"plan: a flag", []string{"haul", "plan", "--haul-profile", "JF", "--from", "Jita", "--to", "PF-QHK"}, "--json"},
		{"plan: unknown profile", []string{"haul", "plan", "--json", `{"haulProfile":"Nope","from":"Jita","to":"PF-QHK","items":[]}`}, `no haul profile named \"Nope\"`},
		{"save: nothing", []string{"haul", "profile", "save"}, "--json"},
		{"save: no hold", []string{"haul", "profile", "save", "--json", `{"name":"X","ship":"Nomad","pilotId":7,"prefs":{}}`}, "give ship and holdM3, or shipItemId"},
		{"save: unknown route", []string{"haul", "profile", "save", "--json", `{"name":"X","ship":"Nomad","pilotId":7,"holdM3":1,"prefs":{},"outboundRoute":"Nope"}`},
			`save haul profile: no saved route named \"Nope\"; save it with neat route saved save first`},
		{"delete: unknown profile", []string{"haul", "profile", "delete", "--name", "Nope"}, `no profile named \"Nope\"`},
		{"delete: no name", []string{"haul", "profile", "delete"}, "--name"},
		{"ships: corporation only", []string{"haul", "ships", "--corporation", "98000001"}, pair},
		{"ships: character only", []string{"haul", "ships", "--character", "7"}, pair},
		{"ships: unknown class", []string{"haul", "ships", "--classes", "Battleship"}, `unknown class \"battleship\"`},
		{"hulls: unknown hull", []string{"haul", "compare-hulls", "--hulls", "Nomda"}, `unknown hull \"Nomda\"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, dir, opened := haulOps(t)
			before := readHaulFiles(t, dir)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d, stdout %q, stderr %q, want 2, nothing and %q", code, stdout, stderr, tc.want)
			}
			if len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
			if after := readHaulFiles(t, dir); after != before {
				t.Errorf("files changed to:\n%s", after)
			}
		})
	}
}

// The errors worded for the CLI above keep the field and tool names in MCP.
func TestMCP_HaulErrorsNameToolsAndFields(t *testing.T) {
	ops, _, _ := haulOps(t)
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"list_haul_ships", map[string]any{"corporationId": 98000001}, "list haul ships: corporationId and corporationCharacterId go together"},
		{"save_haul_profile", map[string]any{"name": "X", "ship": "Nomad", "pilotId": 7, "holdM3": 1, "prefs": map[string]any{}, "outboundRoute": "Nope"},
			`save haul profile: no saved route named "Nope"; save it with save_route first`},
	} {
		if got := mcpErrorText(t, ops, tc.tool, tc.args); got != tc.want {
			t.Errorf("%s: error = %q, want %q", tc.tool, got, tc.want)
		}
	}
}

// pairedPilots are two characters labelled as sharing an account.
type pairedPilots struct{ onePilot }

func (pairedPilots) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot", Account: "Main"}, {ID: 8, Name: "Alt", Account: "Main"}}}, nil
}

// The overview and the jump clones tell the caller what to run next with the
// CLI's commands, and over MCP with the tool names, in otherwise the same
// result.
func TestCLIAndMCP_MoveHintsNameTheAdaptersOwnCommands(t *testing.T) {
	// Both pilots are online since July and docked where neither has a clone.
	ops := haulAndShipOps(t, func(context.Context, int32) (shipMember, error) { return shipMember{}, nil }, pairedPilots{})
	const cliSave, mcpSave = "save the answer with neat structure saved save", "save the answer with save_structure"
	const cliLabel, mcpLabel = "fix the labels with neat character update.", "fix the labels with update_character_details."
	for _, tc := range []struct {
		args       []string
		tool       string
		inCLI, mcp []string
	}{
		{[]string{"logistics", "overview"}, "get_logistics_overview", []string{cliSave, cliLabel}, []string{mcpSave, mcpLabel}},
		{[]string{"clone", "jump-clones"}, "list_jump_clones", []string{cliSave}, []string{mcpSave}},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			fromCLI := throughCLI(t, cli.DefaultTable(), ops, tc.args...)
			fromMCP := throughMCP(t, ops, tc.tool, map[string]any{})
			reworded := fromCLI
			for i, hint := range tc.inCLI {
				if !strings.Contains(fromCLI, hint) || !strings.Contains(fromMCP, tc.mcp[i]) {
					t.Errorf("want %q in the CLI's %s and %q in MCP's %s", hint, fromCLI, tc.mcp[i], fromMCP)
				}
				reworded = strings.ReplaceAll(reworded, hint, tc.mcp[i])
			}
			if reworded != fromMCP {
				t.Errorf("beyond the hints, CLI JSON %s differs from MCP's %s", fromCLI, fromMCP)
			}
		})
	}
}

// recordingSearchESI records what search_character asked ESI for.
type recordingSearchESI struct {
	categories []string
	search     string
	strict     bool
	calls      int
}

func (r *recordingSearchESI) CharacterSearch(_ context.Context, categories []string, search string, strict bool) (*esiapi.CharactersCharacterIdSearchGet, error) {
	r.categories, r.search, r.strict = categories, search, strict
	r.calls++
	return &esiapi.CharactersCharacterIdSearchGet{}, nil
}

// An absent --strict sends exactly what an absent strict sends through MCP
// (a substring match), --strict=false is the same, and --strict is an exact
// match, as strict true is.
func TestCLI_SearchStrictDefaultMatchesMCP(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cliArgs    []string
		mcpStrict  any // nil leaves strict out of the MCP call
		wantStrict bool
	}{
		{"absent", nil, nil, false},
		{"false", []string{"--strict=false"}, false, false},
		{"true", []string{"--strict"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingSearchESI
			build := func(r *recordingSearchESI) []operation.Operation {
				return search.New(func(context.Context, int32) (*recordingSearchESI, error) { return r, nil },
					onePilot{}, numberedNames{}).Operations()
			}

			throughCLI(t, cli.DefaultTable(), build(&viaCLI), append([]string{"search", "find",
				"--character", "7", "--search", "wanted", "--categories", "character", "--categories", "corporation"}, tc.cliArgs...)...)
			args := map[string]any{"characterId": 7, "search": "wanted", "categories": []string{"character", "corporation"}}
			if tc.mcpStrict != nil {
				args["strict"] = tc.mcpStrict
			}
			throughMCP(t, build(&viaMCP), "search_character", args)

			if viaCLI.calls != 1 || viaMCP.calls != 1 {
				t.Fatalf("ESI calls: CLI %d, MCP %d, want 1 each", viaCLI.calls, viaMCP.calls)
			}
			if viaCLI.strict != tc.wantStrict || viaMCP.strict != tc.wantStrict {
				t.Errorf("strict: CLI %v, MCP %v, want both %v", viaCLI.strict, viaMCP.strict, tc.wantStrict)
			}
			if viaCLI.search != viaMCP.search || !slices.Equal(viaCLI.categories, viaMCP.categories) {
				t.Errorf("CLI sent %q %v, MCP sent %q %v, want the same", viaCLI.search, viaCLI.categories, viaMCP.search, viaMCP.categories)
			}
		})
	}
}

// fakeContractESI answers each contract call with one record whose ID says
// which call it was, and records the owner it was asked for.
type fakeContractESI struct {
	gotCorporation int64
	gotContract    int64
}

const (
	fromCharacter   = int64(1)
	fromCorporation = int64(2)
)

func (f *fakeContractESI) CharacterContracts(context.Context, int32) ([]esiapi.CharactersCharacterIdContractsGetInner, int32, error) {
	return []esiapi.CharactersCharacterIdContractsGetInner{{ContractId: fromCharacter}}, 1, nil
}

func (f *fakeContractESI) CharacterContractItems(_ context.Context, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error) {
	f.gotContract = contractID
	return []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner{{RecordId: fromCharacter}}, nil
}

func (f *fakeContractESI) CharacterContractBids(_ context.Context, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, error) {
	f.gotContract = contractID
	return []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner{{BidId: fromCharacter}}, nil
}

func (f *fakeContractESI) CorporationContracts(_ context.Context, corporationID int64, _ int32) ([]esiapi.CorporationsCorporationIdContractsGetInner, int32, error) {
	f.gotCorporation = corporationID
	return []esiapi.CorporationsCorporationIdContractsGetInner{{ContractId: fromCorporation}}, 1, nil
}

func (f *fakeContractESI) CorporationContractItems(_ context.Context, corporationID, contractID int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error) {
	f.gotCorporation, f.gotContract = corporationID, contractID
	return []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner{{RecordId: fromCorporation}}, nil
}

func (f *fakeContractESI) CorporationContractBids(_ context.Context, corporationID, contractID int64, _ int32) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, int32, error) {
	f.gotCorporation, f.gotContract = corporationID, contractID
	return []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner{{BidId: fromCorporation}}, 1, nil
}

// onePilot is a character registry holding character 7.
type onePilot struct{}

func (onePilot) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

type noTypeNames struct{}

func (noTypeNames) TypeNames(context.Context, []int64) map[int64]string { return nil }

// The real command table and contract operations, over a fake ESI: --character
// alone reads the character's contracts, and with --corporation it is the
// character whose roles read the corporation's.
func TestCLI_ContractOwnerSelection(t *testing.T) {
	for _, leaf := range []string{"list", "items", "bids"} {
		for _, tc := range []struct {
			owner           string
			args            []string
			wantID          int64
			wantCorporation int64
		}{
			{"character", []string{"--character", "7"}, fromCharacter, 0},
			{"corporation", []string{"--corporation", "98000001", "--character", "7"}, fromCorporation, 98000001},
		} {
			t.Run(leaf+"/"+tc.owner, func(t *testing.T) {
				client := &fakeContractESI{}
				var opened []int32
				ops := contract.New(
					func(_ context.Context, id int32) (*fakeContractESI, error) {
						opened = append(opened, id)
						return client, nil
					},
					// Never called: these commands make no public request.
					func() *esi.Client {
						t.Error("opened a public ESI client")
						return nil
					},
					onePilot{}, noTypeNames{},
				).Operations()
				cmds, err := cli.Build(cli.DefaultTable(), ops, func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
					return ops, func() error { return nil }, nil
				})
				if err != nil {
					t.Fatalf("Build: %v", err)
				}
				var stdout, stderr bytes.Buffer
				root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &stdout, ErrWriter: &stderr,
					ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
				args := append([]string{"neat", "contract", leaf}, tc.args...)
				wantContract := int64(0)
				if leaf != "list" {
					args = append(args, "--contract", "3")
					wantContract = 3
				}
				if err := root.Run(context.Background(), args); err != nil {
					t.Fatalf("Run(%v): %v (stderr %q)", args, err, stderr.String())
				}

				var out struct {
					CharacterID   int32
					CorporationID int64
					Contracts     []struct{ ContractID int64 }
					Items         []struct{ RecordID int64 }
					Bids          []struct{ BidID int64 }
				}
				if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
					t.Fatalf("stdout %q is not JSON: %v", stdout.String(), err)
				}
				var ids []int64
				for _, c := range out.Contracts {
					ids = append(ids, c.ContractID)
				}
				for _, it := range out.Items {
					ids = append(ids, it.RecordID)
				}
				for _, b := range out.Bids {
					ids = append(ids, b.BidID)
				}
				if !slices.Equal(ids, []int64{tc.wantID}) {
					t.Errorf("record IDs = %v, want [%d]: another operation ran (stdout %s)", ids, tc.wantID, stdout.String())
				}
				if out.CharacterID != 7 || out.CorporationID != tc.wantCorporation {
					t.Errorf("output has character %d and corporation %d, want 7 and %d", out.CharacterID, out.CorporationID, tc.wantCorporation)
				}
				if !slices.Equal(opened, []int32{7}) {
					t.Errorf("opened clients for characters %v, want [7]", opened)
				}
				if client.gotCorporation != tc.wantCorporation || client.gotContract != wantContract {
					t.Errorf("ESI got corporation %d and contract %d, want %d and %d", client.gotCorporation, client.gotContract, tc.wantCorporation, wantContract)
				}
			})
		}
	}
}

// A contract ID's help names the command that lists the IDs, with the owner
// flag that selects it.
func TestCLI_ContractHelpNamesTheListCommand(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"contract", "items", "--help"}, []string{"neat contract list --character", "neat contract list --corporation"}},
		{[]string{"contract", "bids", "--help"}, []string{"neat contract list --character", "neat contract list --corporation"}},
		{[]string{"contract", "public", "items", "--help"}, []string{"neat contract public list"}},
		{[]string{"contract", "public", "bids", "--help"}, []string{"neat contract public list"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			// Help wraps long lines.
			text := strings.Join(strings.Fields(stdout), " ")
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("help lacks %q:\n%s", want, stdout)
				}
			}
		})
	}
}

// TestCLI_MissingScopeErrorFlagsParse runs `neat character add` with a stubbed
// add_character that fails with a MissingScopeError, then feeds the
// scope-group flag the error tells the user to pass back through the same
// command, so the wording is checked against the real parser.
func TestCLI_MissingScopeErrorFlagsParse(t *testing.T) {
	var gotInput string
	var failing bool
	ops := commands.Catalog()
	for i, op := range ops {
		if op.Name != "add_character" {
			continue
		}
		ops[i].Run = func(_ context.Context, in any) (any, error) {
			if failing {
				return nil, &esi.MissingScopeError{CharacterID: 7, Scope: "esi-wallet.read_character_wallet.v1", Group: "wallet"}
			}
			b, err := json.Marshal(in)
			gotInput = string(b)
			return nil, err
		}
	}
	source := func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return ops, nil, nil
	}
	run := func(args ...string) (string, int) {
		cmds, err := cli.Build(cli.DefaultTable(), commands.Catalog(), source)
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		var errOut bytes.Buffer
		root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &bytes.Buffer{}, ErrWriter: &errOut, ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
		code := 0
		if err := root.Run(context.Background(), append([]string{"neat"}, args...)); err != nil {
			var ec urfave.ExitCoder
			if !errors.As(err, &ec) {
				t.Fatalf("Run(%v) = %v", args, err)
			}
			code = ec.ExitCode()
		}
		return errOut.String(), code
	}

	failing = true
	stderr, code := run("character", "add", "--character", "7")
	if code != 1 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	const wantText = "call neat character add with --character 7 and --scope-groups wallet and have them"
	if !strings.Contains(stderr, wantText) {
		t.Fatalf("stderr %q lacks %q", stderr, wantText)
	}

	failing = false
	if stderr, code := run("character", "add", "--character", "7", "--scope-groups", "wallet"); code != 0 {
		t.Fatalf("the flags the error names were rejected: exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(gotInput, `"scopeGroups":["wallet"]`) || !strings.Contains(gotInput, `"characterId":7`) {
		t.Errorf("input = %s, want characterId 7 and scopeGroups [wallet]", gotInput)
	}
}

// Input the update operation alone can judge wrong is the caller's mistake:
// the CLI exits 2 with the message worded in flags and prints nothing on
// stdout, and an MCP client reads the same text it always has.
func TestCLI_UpdateBadInputExits2(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"nothing to change", []string{"--character-ids", "7"},
			"update character details: give --account, --notes or renameAccount"},
		{"account without characters", []string{"--account", "Main"},
			"update character details: --account and --notes need --character-ids"},
		{"notes without characters", []string{"--notes", "x"},
			"update character details: --account and --notes need --character-ids"},
		{"notes for two characters", []string{"--notes", "x", "--character-ids", "7", "--character-ids", "8"},
			"update character details: notes belong to one character, but 2 were given"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keyring.MockInit()
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)

			stdout, stderr, code := runNeat(t, append([]string{"character", "update"}, tc.args...)...)
			if code != 2 {
				t.Fatalf("exit %d, want 2 (stderr %q)", code, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
			var e struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &e); err != nil {
				t.Fatalf("stderr %q is not one {\"error\"} line: %v", stderr, err)
			}
			if e.Error != tc.want {
				t.Errorf("CLI error = %q, want %q", e.Error, tc.want)
			}
		})
	}
}

// The same nothing-to-change input through MCP keeps its text and stays an
// error result.
func TestMCP_UpdateNothingToChangeText(t *testing.T) {
	ops := character.NewAccounts(scopeCatalog{}, onePilot{}, func(context.Context, int32) error { return errNoLogin }).Operations()
	ctx := context.Background()
	s := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "neat", Version: "test"}, nil)
	mcp.Register(s, ops)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
		waitServer(t, ss)
	})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "update_character_details", Arguments: map[string]any{"characterIds": []int{7}}})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError || len(res.Content) != 1 {
		t.Fatalf("result = %+v, want one error content", res)
	}
	text, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("content is %T, want *TextContent", res.Content[0])
	}
	const want = "update character details: give account, notes or renameAccount"
	if text.Text != want {
		t.Errorf("MCP error text = %q, want %q", text.Text, want)
	}
}

// recordingContactESI answers the contact calls and records every write.
type recordingContactESI struct {
	calls      []string
	ids        []int64
	standing   float64
	labelIDs   []int64
	watched    bool
	readOwners []string
}

func (r *recordingContactESI) CharacterContacts(context.Context, int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	r.readOwners = append(r.readOwners, "character")
	watched := true
	return []esiapi.CharactersCharacterIdContactsGetInner{{ContactId: 5, ContactType: "character", IsWatched: &watched, LabelIds: []int64{9}}}, 1, nil
}

func (r *recordingContactESI) CorporationContacts(context.Context, int64, int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	r.readOwners = append(r.readOwners, "corporation")
	return nil, 1, nil
}

func (r *recordingContactESI) AllianceContacts(context.Context, int64, int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
	r.readOwners = append(r.readOwners, "alliance")
	return nil, 1, nil
}

func (r *recordingContactESI) CharacterContactLabels(context.Context) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	r.readOwners = append(r.readOwners, "character")
	return nil, nil
}

func (r *recordingContactESI) CorporationContactLabels(context.Context, int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	r.readOwners = append(r.readOwners, "corporation")
	return nil, nil
}

func (r *recordingContactESI) AllianceContactLabels(context.Context, int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	r.readOwners = append(r.readOwners, "alliance")
	return nil, nil
}

func (r *recordingContactESI) AddCharacterContacts(_ context.Context, ids []int64, standing float64, labelIDs []int64, watched bool) ([]int64, error) {
	r.calls = append(r.calls, "add")
	r.ids, r.standing, r.labelIDs, r.watched = ids, standing, labelIDs, watched
	return ids, nil
}

func (r *recordingContactESI) UpdateCharacterContacts(_ context.Context, ids []int64, standing float64, labelIDs []int64, watched bool) error {
	r.calls = append(r.calls, "update")
	r.ids, r.standing, r.labelIDs, r.watched = ids, standing, labelIDs, watched
	return nil
}

func (r *recordingContactESI) RemoveCharacterContacts(_ context.Context, ids []int64) error {
	r.calls = append(r.calls, "remove")
	r.ids = ids
	return nil
}

// contactOps builds the contact operations over r; opened records the
// characters whose client was built.
func contactOps(r *recordingContactESI, opened *[]int32) []operation.Operation {
	return contact.New(func(_ context.Context, id int32) (*recordingContactESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}, onePilot{}).Operations()
}

// exitOf runs the command table over ops the way the real root does and
// returns what it wrote and the exit code its error carries.
func exitOf(t *testing.T, ops []operation.Operation, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmds, err := cli.Build(cli.DefaultTable(), ops, func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return ops, func() error { return nil }, nil
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var out, errOut bytes.Buffer
	root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &out, ErrWriter: &errOut,
		ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
	if err := root.Run(context.Background(), append([]string{"neat"}, args...)); err != nil {
		var ec urfave.ExitCoder
		if !errors.As(err, &ec) {
			t.Fatalf("run %v = %v, which carries no exit code", args, err)
		}
		code = ec.ExitCode()
	}
	return out.String(), errOut.String(), code
}

// With two specific owners given, contact list and labels refuse to choose;
// with none they list the owner flags. Either is a usage error before any
// client is opened, and --character on its own is only the acting character
// when another owner is given.
func TestCLI_ContactOwnerFlags(t *testing.T) {
	for _, leaf := range []string{"list", "labels"} {
		t.Run(leaf+" corporation and alliance", func(t *testing.T) {
			var opened []int32
			r := &recordingContactESI{}
			_, stderr, code := exitOf(t, contactOps(r, &opened), "contact", leaf, "--corporation", "2", "--alliance", "3", "--character", "7")
			if code != 2 {
				t.Errorf("exit %d, want 2 (stderr %q)", code, stderr)
			}
			if lines := jsonLines(t, stderr); len(lines) != 1 || !strings.Contains(lines[0]["error"], "--corporation") || !strings.Contains(lines[0]["error"], "--alliance") {
				t.Errorf("stderr = %q, want one error naming both owner flags", stderr)
			}
			if len(opened) != 0 || len(r.readOwners) != 0 {
				t.Errorf("opened %v and read %v, want nothing", opened, r.readOwners)
			}
		})
		t.Run(leaf+" no owner", func(t *testing.T) {
			var opened []int32
			r := &recordingContactESI{}
			stdout, stderr, code := exitOf(t, contactOps(r, &opened), "contact", leaf)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range []string{"--character", "--corporation", "--alliance"} {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(opened) != 0 {
				t.Errorf("opened %v, want nothing", opened)
			}
		})
	}
}

// --alliance runs the alliance version, never the corporation's or the
// character's, and the acting --character is the one whose client is opened.
func TestCLI_ContactAllianceRunsTheAllianceVariant(t *testing.T) {
	for _, leaf := range []string{"list", "labels"} {
		for _, tc := range []struct {
			name  string
			args  []string
			owner string
		}{
			{"character", []string{"--character", "7"}, "character"},
			{"corporation", []string{"--corporation", "2", "--character", "7"}, "corporation"},
			{"alliance", []string{"--alliance", "5", "--character", "7"}, "alliance"},
		} {
			t.Run(leaf+" "+tc.name, func(t *testing.T) {
				var opened []int32
				r := &recordingContactESI{}
				throughCLI(t, cli.DefaultTable(), contactOps(r, &opened), append([]string{"contact", leaf}, tc.args...)...)
				if !slices.Equal(r.readOwners, []string{tc.owner}) {
					t.Errorf("read %v, want only the %s version", r.readOwners, tc.owner)
				}
				if !slices.Equal(opened, []int32{7}) {
					t.Errorf("opened clients for %v, want [7]", opened)
				}
			})
		}
	}
}

// A standing outside -10 to 10 is not checked by neat: the CLI sends it to ESI
// exactly as the MCP tool does.
func TestCLI_ContactOutOfRangeStandingReachesESILikeMCP(t *testing.T) {
	var viaCLI, viaMCP recordingContactESI
	var opened []int32
	throughCLI(t, cli.DefaultTable(), contactOps(&viaCLI, &opened), "contact", "add", "--character", "7", "--contact-ids", "5", "--standing", "11")
	throughMCP(t, contactOps(&viaMCP, &opened), "add_character_contacts", map[string]any{"characterId": 7, "contactIds": []int64{5}, "standing": 11})
	if viaCLI.standing != 11 || viaMCP.standing != 11 || !slices.Equal(viaCLI.calls, []string{"add"}) || !slices.Equal(viaMCP.calls, []string{"add"}) {
		t.Errorf("ESI got standing CLI %v (calls %v), MCP %v (calls %v), want 11 and one add each", viaCLI.standing, viaCLI.calls, viaMCP.standing, viaMCP.calls)
	}
}

// The writes through the CLI send ESI what the same call through MCP sends,
// and answer the same JSON.
func TestCLIAndMCPWriteTheSame(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cli   []string
		tool  string
		args  map[string]any
		call  string
		check func(t *testing.T, r *recordingContactESI)
	}{
		{"add", []string{"contact", "add", "--character", "7", "--contact-ids", "5", "--contact-ids", "6", "--standing", "-5", "--label-ids", "9", "--watched"},
			"add_character_contacts",
			map[string]any{"characterId": 7, "contactIds": []int64{5, 6}, "standing": -5, "labelIds": []int64{9}, "watched": true}, "add", nil},
		{"update", []string{"contact", "update", "--character", "7", "--contact-ids", "5", "--standing", "10"},
			"update_character_contacts",
			map[string]any{"characterId": 7, "contactIds": []int64{5}, "standing": 10}, "update",
			func(t *testing.T, r *recordingContactESI) {
				if !r.watched || !slices.Equal(r.labelIDs, []int64{9}) {
					t.Errorf("sent watched %v, labels %v, want the contact's own true and [9]", r.watched, r.labelIDs)
				}
			}},
		{"update unwatch", []string{"contact", "update", "--character", "7", "--contact-ids", "5", "--standing", "10", "--watched=false"},
			"update_character_contacts",
			map[string]any{"characterId": 7, "contactIds": []int64{5}, "standing": 10, "watched": false}, "update",
			func(t *testing.T, r *recordingContactESI) {
				if r.watched {
					t.Error("sent watched true, want the false asked for")
				}
			}},
		{"remove", []string{"contact", "remove", "--character", "7", "--contact-ids", "5"},
			"remove_character_contacts",
			map[string]any{"characterId": 7, "contactIds": []int64{5}}, "remove", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingContactESI
			var opened []int32
			fromCLI := throughCLI(t, cli.DefaultTable(), contactOps(&viaCLI, &opened), tc.cli...)
			fromMCP := throughMCP(t, contactOps(&viaMCP, &opened), tc.tool, tc.args)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !slices.Equal(viaCLI.calls, []string{tc.call}) || !slices.Equal(viaMCP.calls, []string{tc.call}) {
				t.Errorf("writes: CLI %v, MCP %v, want one %s each", viaCLI.calls, viaMCP.calls, tc.call)
			}
			if !slices.Equal(viaCLI.ids, viaMCP.ids) || viaCLI.standing != viaMCP.standing || !slices.Equal(viaCLI.labelIDs, viaMCP.labelIDs) || viaCLI.watched != viaMCP.watched {
				t.Errorf("CLI sent %+v, MCP sent %+v, want the same", viaCLI, viaMCP)
			}
			if tc.check != nil {
				tc.check(t, &viaCLI)
			}
		})
	}
}

// Help of a write command shows what it changes on EVE's server and opens
// nothing: HOME is a file, so touching ~/.neat would fail.
func TestCLI_ContactWriteHelpOpensNothing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for command, want := range map[string]string{
		"add":    "creates new contacts on EVE's server",
		"update": "changes state on EVE's server",
		"remove": "deletes contacts on EVE's server",
	} {
		t.Run(command, func(t *testing.T) {
			stdout, stderr, code := runNeat(t, "contact", command, "--help")
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if !strings.Contains(stdout, want) {
				t.Errorf("help lacks %q:\n%s", want, stdout)
			}
			if strings.Contains(stdout, "confirm") {
				t.Errorf("help of a write command mentions a confirmation:\n%s", stdout)
			}
		})
	}
}

// The three writes keep the MCP texts and the Write kind they had as tools.
func TestMCP_ContactWriteDescriptions(t *testing.T) {
	var opened []int32
	want := map[string]string{
		"add_character_contacts":    "Add contacts to a character's contact list with a given standing — this creates new contacts on EVE's server.",
		"update_character_contacts": "Update the standing/label/watched status of existing contacts — this changes state on EVE's server.",
		"remove_character_contacts": "Remove contacts from a character's contact list — this deletes contacts on EVE's server.",
	}
	for _, op := range contactOps(&recordingContactESI{}, &opened) {
		text, ok := want[op.Name]
		if !ok {
			continue
		}
		if op.Description != text || op.Kind != operation.Write {
			t.Errorf("%s: description %q kind %v, want %q and Write", op.Name, op.Description, op.Kind, text)
		}
		delete(want, op.Name)
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}

// recordingFittingESI answers the fitting calls and records every write.
type recordingFittingESI struct {
	calls       []string
	description string
	name        string
	shipTypeID  int64
	items       []esiapi.PostCharactersCharacterIdFittingsRequestItemsInner
	fittingID   int64
}

func (r *recordingFittingESI) CharacterFittings(context.Context) ([]esiapi.CharactersCharacterIdFittingsGetInner, error) {
	r.calls = append(r.calls, "list")
	return nil, nil
}

func (r *recordingFittingESI) CreateCharacterFitting(_ context.Context, description string, items []esiapi.PostCharactersCharacterIdFittingsRequestItemsInner, name string, shipTypeID int64) (int64, error) {
	r.calls = append(r.calls, "create")
	r.description, r.items, r.name, r.shipTypeID = description, items, name, shipTypeID
	return 4242, nil
}

func (r *recordingFittingESI) DeleteCharacterFitting(_ context.Context, fittingID int64) error {
	r.calls = append(r.calls, "delete")
	r.fittingID = fittingID
	return nil
}

// fittingOps builds the fitting operations over r; opened records the
// characters whose client was built.
func fittingOps(r *recordingFittingESI, opened *[]int32) []operation.Operation {
	return fitting.New(func(_ context.Context, id int32) (*recordingFittingESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}, onePilot{}, numberedNames{}).Operations()
}

// A fitting's items go through --json, which takes the whole input, and send
// ESI what the same call through MCP sends; the JSON answered is the same.
func TestCLIAndMCPCreateFittingTheSame(t *testing.T) {
	const input = `{"characterId":7,"description":"PvP fit","name":"My Fit","shipTypeId":600,` +
		`"items":[{"flag":"HiSlot0","quantity":1,"typeId":2456},{"flag":"Cargo","quantity":5,"typeId":34}]}`
	var args map[string]any
	if err := json.Unmarshal([]byte(input), &args); err != nil {
		t.Fatalf("decode input: %v", err)
	}
	var viaCLI, viaMCP recordingFittingESI
	var opened []int32
	fromCLI := throughCLI(t, cli.DefaultTable(), fittingOps(&viaCLI, &opened), "fitting", "create", "--json", input)
	fromMCP := throughMCP(t, fittingOps(&viaMCP, &opened), "create_character_fitting", args)
	if fromCLI != fromMCP {
		t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
	}
	if !slices.Equal(viaCLI.calls, []string{"create"}) || !slices.Equal(viaMCP.calls, []string{"create"}) {
		t.Fatalf("writes: CLI %v, MCP %v, want one create each", viaCLI.calls, viaMCP.calls)
	}
	if viaCLI.description != "PvP fit" || viaCLI.name != "My Fit" || viaCLI.shipTypeID != 600 || len(viaCLI.items) != 2 || viaCLI.items[1].Flag != "Cargo" || viaCLI.items[1].Quantity != 5 || viaCLI.items[1].TypeId != 34 {
		t.Errorf("CLI sent %+v, want the whole fitting with both items", viaCLI)
	}
	if !reflect.DeepEqual(viaCLI, viaMCP) {
		t.Errorf("CLI sent %+v, MCP sent %+v, want the same", viaCLI, viaMCP)
	}
}

// Flags cannot give the items, so a create from flags alone is a usage error
// before any client is opened, and the help says items need --json.
func TestCLI_FittingCreateNeedsItemsThroughJSON(t *testing.T) {
	var opened []int32
	r := &recordingFittingESI{}
	stdout, stderr, code := exitOf(t, fittingOps(r, &opened), "fitting", "create", "--character", "7", "--name", "x", "--description", "y", "--ship-type", "600")
	if code != 2 || stdout != "" {
		t.Errorf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "items") {
		t.Errorf("stderr %q does not name items", stderr)
	}
	if len(opened) != 0 || len(r.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
	}
	help, _, _ := exitOf(t, fittingOps(r, &opened), "fitting", "create", "--help")
	if !strings.Contains(help, "items") || !strings.Contains(help, "--json") {
		t.Errorf("help does not say items come through --json:\n%s", help)
	}
}

// fitting delete needs --fitting: a usage error naming it, and nothing is
// opened or deleted.
func TestCLI_FittingDeleteNeedsFitting(t *testing.T) {
	var opened []int32
	r := &recordingFittingESI{}
	stdout, stderr, code := exitOf(t, fittingOps(r, &opened), "fitting", "delete", "--character", "7")
	if code != 2 || stdout != "" {
		t.Errorf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "--fitting") {
		t.Errorf("stderr %q does not name --fitting", stderr)
	}
	if len(opened) != 0 || len(r.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
	}
}

func TestCLIAndMCPDeleteFittingTheSame(t *testing.T) {
	var viaCLI, viaMCP recordingFittingESI
	var opened []int32
	fromCLI := throughCLI(t, cli.DefaultTable(), fittingOps(&viaCLI, &opened), "fitting", "delete", "--character", "7", "--fitting", "12345")
	fromMCP := throughMCP(t, fittingOps(&viaMCP, &opened), "delete_character_fitting", map[string]any{"characterId": 7, "fittingId": 12345})
	if fromCLI != fromMCP {
		t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
	}
	if !slices.Equal(viaCLI.calls, []string{"delete"}) || !slices.Equal(viaMCP.calls, []string{"delete"}) || viaCLI.fittingID != 12345 || viaMCP.fittingID != 12345 {
		t.Errorf("deletes: CLI %v (%d), MCP %v (%d), want one delete of 12345 each", viaCLI.calls, viaCLI.fittingID, viaMCP.calls, viaMCP.fittingID)
	}
}

// Help of the fitting writes shows what they change on EVE's server and opens
// nothing: HOME is a file, so touching ~/.neat would fail.
func TestCLI_FittingWriteHelpOpensNothing(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for command, want := range map[string]string{
		"create": "creates a new fitting on EVE's server",
		"delete": "deletes the fitting on EVE's server",
	} {
		t.Run(command, func(t *testing.T) {
			stdout, stderr, code := runNeat(t, "fitting", command, "--help")
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if !strings.Contains(stdout, want) {
				t.Errorf("help lacks %q:\n%s", want, stdout)
			}
			if strings.Contains(stdout, "confirm") {
				t.Errorf("help of a write command mentions a confirmation:\n%s", stdout)
			}
		})
	}
}

// The fitting writes keep the MCP texts and the Write kind they had as tools.
func TestMCP_FittingWriteDescriptions(t *testing.T) {
	var opened []int32
	want := map[string]string{
		"create_character_fitting": "Save a new ship fitting for a logged-in character — this creates a new fitting on EVE's server.",
		"delete_character_fitting": "Delete one of a logged-in character's saved ship fittings — this deletes the fitting on EVE's server.",
	}
	for _, op := range fittingOps(&recordingFittingESI{}, &opened) {
		text, ok := want[op.Name]
		if !ok {
			continue
		}
		if op.Description != text || op.Kind != operation.Write {
			t.Errorf("%s: description %q kind %v, want %q and Write", op.Name, op.Description, op.Kind, text)
		}
		delete(want, op.Name)
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}

// recordingProjectESI answers the project calls and records what ESI was
// asked for.
type recordingProjectESI struct{ asked []string }

func (r *recordingProjectESI) ask(call string, parts ...any) {
	r.asked = append(r.asked, fmt.Sprint(append([]any{call}, parts...)...))
}

func (r *recordingProjectESI) CorporationProjectListing(_ context.Context, corporationID int64, after, before string, limit int64, state string) ([]esiapi.CorporationsProjectsDetailProject, *esiapi.Cursor, error) {
	r.ask("listing", corporationID, "|", after, "|", before, "|", limit, "|", state)
	return nil, nil, nil
}

func (r *recordingProjectESI) CorporationProjectDetail(_ context.Context, corporationID int64, projectID string) (*esiapi.CorporationsProjectsDetail, error) {
	r.ask("detail", corporationID, "|", projectID)
	return &esiapi.CorporationsProjectsDetail{}, nil
}

func (r *recordingProjectESI) CorporationProjectContributors(_ context.Context, corporationID int64, projectID string, after, before string, limit int64) ([]esiapi.CorporationsProjectsContributorsContributor, *esiapi.Cursor, error) {
	r.ask("contributors", corporationID, "|", projectID, "|", after, "|", before, "|", limit)
	return nil, nil, nil
}

func (r *recordingProjectESI) CorporationProjectContribution(_ context.Context, corporationID int64, projectID string, target int64) (*esiapi.CorporationsProjectsContribution, error) {
	r.ask("contribution", corporationID, "|", projectID, "|", target)
	return &esiapi.CorporationsProjectsContribution{}, nil
}

func projectOps(r *recordingProjectESI, opened *[]int32) []operation.Operation {
	return project.New(func(_ context.Context, id int32) (*recordingProjectESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}, onePilot{}, numberedNames{}, numberedNames{}).Operations()
}

// The project commands send ESI exactly what the same call through MCP sends:
// the corporation, the project, the cursor and limit as given, and nothing
// for what was left out. The acting --character is the client that is opened.
func TestCLIAndMCPSendTheSameProjectRequests(t *testing.T) {
	for _, tc := range []struct {
		name string
		cli  []string
		tool string
		args map[string]any
	}{
		{"list with everything", []string{"project", "list", "--corporation", "2", "--character", "7", "--state", "Closed", "--after", "a", "--limit", "5"},
			"list_corporation_projects", map[string]any{"corporationId": 2, "characterId": 7, "state": "Closed", "after": "a", "limit": 5}},
		{"list with nothing optional", []string{"project", "list", "--corporation", "2", "--character", "7"},
			"list_corporation_projects", map[string]any{"corporationId": 2, "characterId": 7}},
		{"get", []string{"project", "get", "--corporation", "2", "--character", "7", "--project", "abc"},
			"get_corporation_project_detail", map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc"}},
		{"contributors", []string{"project", "contributors", "--corporation", "2", "--character", "7", "--project", "abc", "--before", "b"},
			"list_corporation_project_contributors", map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc", "before": "b"}},
		{"contribution", []string{"project", "contribution", "--corporation", "2", "--character", "7", "--project", "abc", "--target-character", "9"},
			"get_corporation_project_contribution", map[string]any{"corporationId": 2, "characterId": 7, "projectId": "abc", "targetCharacterId": 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingProjectESI
			var openedCLI, openedMCP []int32
			fromCLI := throughCLI(t, cli.DefaultTable(), projectOps(&viaCLI, &openedCLI), tc.cli...)
			fromMCP := throughMCP(t, projectOps(&viaMCP, &openedMCP), tc.tool, tc.args)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
			}
			if len(viaCLI.asked) != 1 || !slices.Equal(viaCLI.asked, viaMCP.asked) {
				t.Errorf("ESI asked for %v through the CLI and %v through MCP, want one identical request", viaCLI.asked, viaMCP.asked)
			}
			if !slices.Equal(openedCLI, []int32{7}) || !slices.Equal(openedMCP, []int32{7}) {
				t.Errorf("opened clients for %v (CLI) and %v (MCP), want [7] each", openedCLI, openedMCP)
			}
		})
	}
}

// Without the corporation or the project a project command is a usage error
// naming the flag, before any client is opened.
func TestCLI_ProjectRequiredFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		flag string
	}{
		{[]string{"project", "list", "--character", "7"}, "--corporation"},
		{[]string{"project", "get", "--corporation", "2", "--character", "7"}, "--project"},
		{[]string{"project", "contribution", "--corporation", "2", "--character", "7", "--project", "abc"}, "--target-character"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingProjectESI{}
			stdout, stderr, code := exitOf(t, projectOps(r, &opened), tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.flag) {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and a message naming %s", code, stdout, stderr, tc.flag)
			}
			if len(opened) != 0 || len(r.asked) != 0 {
				t.Errorf("opened %v and asked %v, want nothing", opened, r.asked)
			}
		})
	}
}

// recordingWalletESI is a fakeMemberESI that notes which wallet call ran and
// the cursor, page and division it was given.
type recordingWalletESI struct {
	fakeMemberESI
	calls   *[]string
	gotFrom *int64
	gotPage *int32
	gotDiv  *int64
	roleErr error // when set, CorporationWallets refuses with it
}

func (r recordingWalletESI) note(name string) { *r.calls = append(*r.calls, name) }

func (r recordingWalletESI) CorporationWallets(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdWalletsGetInner, error) {
	r.note("CorporationWallets")
	if r.roleErr != nil {
		return nil, r.roleErr
	}
	return r.fakeMemberESI.CorporationWallets(ctx, corporationID)
}

func (r recordingWalletESI) CharacterWalletJournal(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdWalletJournalGetInner, int32, error) {
	r.note("CharacterWalletJournal")
	*r.gotPage = page
	return r.fakeMemberESI.CharacterWalletJournal(ctx, page)
}

func (r recordingWalletESI) CorporationWalletJournal(ctx context.Context, corporationID, division int64, page int32) ([]esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner, int32, error) {
	r.note("CorporationWalletJournal")
	*r.gotPage, *r.gotDiv = page, division
	return r.fakeMemberESI.CorporationWalletJournal(ctx, corporationID, division, page)
}

func (r recordingWalletESI) CharacterWalletTransactions(ctx context.Context, fromID int64) ([]esiapi.CharactersCharacterIdWalletTransactionsGetInner, error) {
	r.note("CharacterWalletTransactions")
	*r.gotFrom = fromID
	return r.fakeMemberESI.CharacterWalletTransactions(ctx, fromID)
}

func (r recordingWalletESI) CorporationWalletTransactions(ctx context.Context, corporationID, division, fromID int64) ([]esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner, error) {
	r.note("CorporationWalletTransactions")
	*r.gotFrom, *r.gotDiv = fromID, division
	return r.fakeMemberESI.CorporationWalletTransactions(ctx, corporationID, division, fromID)
}

// walletOps builds the wallet operations over a recording fake, which keeps
// its notes in the returned pointers.
func walletOps(roleErr error) (ops []operation.Operation, calls *[]string, gotFrom, gotDiv *int64, gotPage *int32, opened *[]int32) {
	calls, gotFrom, gotDiv, gotPage, opened = new([]string), new(int64), new(int64), new(int32), new([]int32)
	*gotFrom, *gotDiv, *gotPage = -1, -1, -1
	open := func(_ context.Context, id int32) (recordingWalletESI, error) {
		*opened = append(*opened, id)
		return recordingWalletESI{calls: calls, gotFrom: gotFrom, gotPage: gotPage, gotDiv: gotDiv, roleErr: roleErr}, nil
	}
	// The corporation operations are there for the text that refers to them.
	member := func(context.Context, int32) (fakeMemberESI, error) { return fakeMemberESI{}, nil }
	ops = slices.Concat(
		wallet.New(open, onePilot{}, numberedNames{}).Operations(),
		corporation.New(member, func() fakePublicESI { return fakePublicESI{} }, onePilot{}, numberedNames{}, numberedNames{}).Operations(),
	)
	return ops, calls, gotFrom, gotDiv, gotPage, opened
}

// --character alone reads the character's wallet; with --corporation it is
// the acting character that reads the corporation's. Each command runs only
// its own owner's call, and --page, --from and --division reach ESI only when
// given.
func TestCLI_WalletOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantCall string
		from     int64
		div      int64
		page     int32
	}{
		{"balance character", []string{"wallet", "balance", "--character", "7"}, "", -1, -1, -1},
		{"balance corporation", []string{"wallet", "balance", "--corporation", "2", "--character", "7"}, "CorporationWallets", -1, -1, -1},
		{"journal character", []string{"wallet", "journal", "--character", "7"}, "CharacterWalletJournal", -1, -1, 0},
		{"journal character, page", []string{"wallet", "journal", "--character", "7", "--page", "5"}, "CharacterWalletJournal", -1, -1, 5},
		{"journal corporation", []string{"wallet", "journal", "--corporation", "2", "--character", "7", "--division", "3"}, "CorporationWalletJournal", -1, 3, 0},
		{"journal corporation, page", []string{"wallet", "journal", "--corporation", "2", "--character", "7", "--division", "3", "--page", "5"}, "CorporationWalletJournal", -1, 3, 5},
		{"transactions character", []string{"wallet", "transactions", "--character", "7"}, "CharacterWalletTransactions", 0, -1, -1},
		{"transactions character, from", []string{"wallet", "transactions", "--character", "7", "--from", "9"}, "CharacterWalletTransactions", 9, -1, -1},
		{"transactions corporation", []string{"wallet", "transactions", "--corporation", "2", "--character", "7", "--division", "3"}, "CorporationWalletTransactions", 0, 3, -1},
		{"transactions corporation, from", []string{"wallet", "transactions", "--corporation", "2", "--character", "7", "--division", "3", "--from", "9"}, "CorporationWalletTransactions", 9, 3, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, gotFrom, gotDiv, gotPage, opened := walletOps(nil)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d (stderr %q)", code, stderr)
			}
			if !slices.Equal(*opened, []int32{7}) {
				t.Errorf("opened clients for %v, want [7]", *opened)
			}
			wantCalls := []string{tc.wantCall}
			if tc.wantCall == "" {
				wantCalls = nil
			}
			if !slices.Equal(*calls, wantCalls) {
				t.Errorf("ESI calls %v, want %v (stdout %s)", *calls, wantCalls, stdout)
			}
			if *gotFrom != tc.from || *gotDiv != tc.div || *gotPage != tc.page {
				t.Errorf("ESI got from %d, division %d, page %d; want %d, %d, %d", *gotFrom, *gotDiv, *gotPage, tc.from, tc.div, tc.page)
			}
		})
	}
}

// A flag the selected owner's command doesn't take is a usage error naming it,
// and so is a command with no owner flag, which lists them; nothing is opened.
func TestCLI_WalletFlagsOfTheOtherOwnerAndNoOwner(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"journal, division with character", []string{"wallet", "journal", "--character", "7", "--division", "1"}, []string{"--division"}},
		{"transactions, division with character", []string{"wallet", "transactions", "--character", "7", "--division", "1"}, []string{"--division"}},
		{"balance, page with character", []string{"wallet", "balance", "--character", "7", "--page", "2"}, []string{"-page"}},
		{"balance, division with corporation", []string{"wallet", "balance", "--corporation", "2", "--character", "7", "--division", "1"}, []string{"-division"}},
		{"journal, corporation without acting character", []string{"wallet", "journal", "--corporation", "2", "--division", "1"}, []string{"--character"}},
		{"balance, no owner", []string{"wallet", "balance"}, []string{"--character", "--corporation"}},
		{"journal, no owner", []string{"wallet", "journal", "--page", "2"}, []string{"--character", "--corporation"}},
		{"transactions, no owner", []string{"wallet", "transactions"}, []string{"--character", "--corporation"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, _, _, _, opened := walletOps(nil)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*opened) != 0 || len(*calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", *opened, *calls)
			}
		})
	}
}

// A corporation the character has no wallet role for fails with ESI's refusal
// behind the same prefix through both interfaces.
func TestCLIAndMCPAgree_CorporationWalletWithoutTheRole(t *testing.T) {
	refusal := errors.New("403 Forbidden: Character does not have required role(s)")
	ops, _, _, _, _, _ := walletOps(refusal)
	fromCLI := errorThroughCLI(t, ops, "wallet", "balance", "--corporation", "2", "--character", "7")
	fromMCP := errorThroughMCP(t, ops, "list_corporation_wallets", map[string]any{"corporationId": 2, "characterId": 7})
	if fromCLI != fromMCP {
		t.Errorf("CLI error %q differs from MCP's %q", fromCLI, fromMCP)
	}
	if want := "list corporation wallets: " + refusal.Error(); fromCLI != want {
		t.Errorf("error = %q, want %q", fromCLI, want)
	}
}

// The merged help describes what each owner's variant returns, takes the
// flags of each, and names no MCP tool or placeholder.
func TestCLI_WalletHelpShowsEachOwnersVariant(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"wallet", "balance", "--help"}, []string{"With --character: Get a logged-in EVE Online character's current ISK wallet balance", "With --corporation: List a corporation's wallet division balances", "--corporation"}},
		{[]string{"wallet", "journal", "--help"}, []string{"With --character: List a logged-in EVE Online character's wallet journal", "With --corporation: List a corporation wallet division's journal", "--division", "--page", "neat corporation divisions"}},
		{[]string{"wallet", "transactions", "--help"}, []string{"With --character: List a logged-in EVE Online character's market wallet transactions", "With --corporation: List a corporation wallet division's market transactions", "--division", "--from"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			text := strings.Join(strings.Fields(stdout), " ")
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("help lacks %q:\n%s", want, stdout)
				}
			}
			for _, bad := range []string{"{{", "get_corporation_divisions", "list_corporation_wallet", "get_wallet_balance"} {
				if strings.Contains(text, bad) {
					t.Errorf("help contains %q:\n%s", bad, stdout)
				}
			}
		})
	}
}

// recordingAssetESI is a fakeMemberESI that notes which asset call ran and
// the page and item IDs it was given.
type recordingAssetESI struct {
	fakeMemberESI
	calls   *[]string
	gotPage *int32
	gotIDs  *[]int64
	refusal error // when set, the corporation reads refuse with it
}

func (r recordingAssetESI) note(name string) { *r.calls = append(*r.calls, name) }

func (r recordingAssetESI) Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	r.note("Assets")
	*r.gotPage = page
	return r.fakeMemberESI.Assets(ctx, page)
}

func (r recordingAssetESI) CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	r.note("CorporationAssets")
	*r.gotPage = page
	if r.refusal != nil {
		return nil, 0, r.refusal
	}
	return r.fakeMemberESI.CorporationAssets(ctx, corporationID, page)
}

func (r recordingAssetESI) AssetLocations(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	r.note("AssetLocations")
	*r.gotIDs = itemIDs
	return r.fakeMemberESI.AssetLocations(ctx, itemIDs)
}

func (r recordingAssetESI) CorporationAssetLocations(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error) {
	r.note("CorporationAssetLocations")
	*r.gotIDs = itemIDs
	return r.fakeMemberESI.CorporationAssetLocations(ctx, corporationID, itemIDs)
}

func (r recordingAssetESI) AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	r.note("AssetNames")
	*r.gotIDs = itemIDs
	return r.fakeMemberESI.AssetNames(ctx, itemIDs)
}

func (r recordingAssetESI) CorporationAssetNames(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	r.note("CorporationAssetNames")
	*r.gotIDs = itemIDs
	return r.fakeMemberESI.CorporationAssetNames(ctx, corporationID, itemIDs)
}

func (r recordingAssetESI) CorporationContainerLogs(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error) {
	r.note("CorporationContainerLogs")
	*r.gotPage = page
	return r.fakeMemberESI.CorporationContainerLogs(ctx, corporationID, page)
}

// assetOps builds the asset operations over a recording fake, which keeps its
// notes in the returned pointers.
func assetOps(refusal error) (ops []operation.Operation, calls *[]string, gotPage *int32, gotIDs *[]int64, opened *[]int32) {
	calls, gotPage, gotIDs, opened = new([]string), new(int32), new([]int64), new([]int32)
	*gotPage = -1
	open := func(_ context.Context, id int32) (recordingAssetESI, error) {
		*opened = append(*opened, id)
		return recordingAssetESI{calls: calls, gotPage: gotPage, gotIDs: gotIDs, refusal: refusal}, nil
	}
	return asset.New(open, onePilot{}, numberedNames{}, numberedNames{}).Operations(), calls, gotPage, gotIDs, opened
}

// --character alone reads the character's assets; with --corporation it is the
// acting character that reads the corporation's. Each command runs only its
// own owner's call, --page reaches ESI only when given, and every --item-ids
// value reaches it, in order, with no limit of the CLI's own.
func TestCLI_AssetOwnerSelection(t *testing.T) {
	manyIDs := make([]string, 0, 2*1000)
	wantMany := make([]int64, 0, 1000)
	for i := 1; i <= 1000; i++ {
		manyIDs = append(manyIDs, "--item-ids", strconv.Itoa(i))
		wantMany = append(wantMany, int64(i))
	}
	for _, tc := range []struct {
		name     string
		args     []string
		wantCall string
		page     int32
		ids      []int64
	}{
		{"list character", []string{"asset", "list", "--character", "7"}, "Assets", 0, nil},
		{"list character, page", []string{"asset", "list", "--character", "7", "--page", "5"}, "Assets", 5, nil},
		{"list corporation", []string{"asset", "list", "--corporation", "2", "--character", "7"}, "CorporationAssets", 0, nil},
		{"list corporation, page", []string{"asset", "list", "--corporation", "2", "--character", "7", "--page", "5"}, "CorporationAssets", 5, nil},
		{"locations character", []string{"asset", "locations", "lookup", "--character", "7", "--item-ids", "5", "--item-ids", "6"}, "AssetLocations", -1, []int64{5, 6}},
		{"locations corporation", []string{"asset", "locations", "lookup", "--corporation", "2", "--character", "7", "--item-ids", "5"}, "CorporationAssetLocations", -1, []int64{5}},
		{"names character", []string{"asset", "names", "lookup", "--character", "7", "--item-ids", "5"}, "AssetNames", -1, []int64{5}},
		{"names corporation", []string{"asset", "names", "lookup", "--corporation", "2", "--character", "7", "--item-ids", "5", "--item-ids", "6"}, "CorporationAssetNames", -1, []int64{5, 6}},
		{"names character, a thousand IDs", append([]string{"asset", "names", "lookup", "--character", "7"}, manyIDs...), "AssetNames", -1, wantMany},
		{"container logs", []string{"asset", "container-logs", "--corporation", "2", "--character", "7"}, "CorporationContainerLogs", 0, nil},
		{"container logs, page", []string{"asset", "container-logs", "--corporation", "2", "--character", "7", "--page", "5"}, "CorporationContainerLogs", 5, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, gotPage, gotIDs, opened := assetOps(nil)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d (stderr %q)", code, stderr)
			}
			if !slices.Equal(*opened, []int32{7}) {
				t.Errorf("opened clients for %v, want [7]", *opened)
			}
			if !slices.Equal(*calls, []string{tc.wantCall}) {
				t.Errorf("ESI calls %v, want [%s] (stdout %s)", *calls, tc.wantCall, stdout)
			}
			if tc.page != -1 && *gotPage != tc.page {
				t.Errorf("ESI got page %d, want %d", *gotPage, tc.page)
			}
			if tc.ids != nil && !slices.Equal(*gotIDs, tc.ids) {
				t.Errorf("ESI got item IDs %v, want %v", *gotIDs, tc.ids)
			}
		})
	}
}

// A flag the selected owner's command doesn't take is a usage error naming it,
// and so is a command with no owner flag, which lists them, a missing acting
// character, or missing item IDs; nothing is opened.
func TestCLI_AssetFlagsOfTheOtherOwnerAndNoOwner(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"list, no owner", []string{"asset", "list"}, []string{"--character", "--corporation"}},
		{"list, no owner, page", []string{"asset", "list", "--page", "2"}, []string{"--character", "--corporation"}},
		{"locations, no owner", []string{"asset", "locations", "lookup", "--item-ids", "1"}, []string{"--character", "--corporation"}},
		{"names, no owner", []string{"asset", "names", "lookup", "--item-ids", "1"}, []string{"--character", "--corporation"}},
		{"list, corporation without acting character", []string{"asset", "list", "--corporation", "2"}, []string{"--character"}},
		{"locations, corporation without acting character", []string{"asset", "locations", "lookup", "--corporation", "2", "--item-ids", "1"}, []string{"--character"}},
		{"names, corporation without acting character", []string{"asset", "names", "lookup", "--corporation", "2", "--item-ids", "1"}, []string{"--character"}},
		{"locations, no item IDs", []string{"asset", "locations", "lookup", "--character", "7"}, []string{"item-ids"}},
		{"names, no item IDs", []string{"asset", "names", "lookup", "--corporation", "2", "--character", "7"}, []string{"item-ids"}},
		{"locations, page", []string{"asset", "locations", "lookup", "--character", "7", "--item-ids", "1", "--page", "2"}, []string{"-page"}},
		{"names, page", []string{"asset", "names", "lookup", "--character", "7", "--item-ids", "1", "--page", "2"}, []string{"-page"}},
		{"list, item IDs", []string{"asset", "list", "--character", "7", "--item-ids", "1"}, []string{"item-ids"}},
		{"container logs, no corporation", []string{"asset", "container-logs", "--character", "7"}, []string{"corporation"}},
		{"container logs, no acting character", []string{"asset", "container-logs", "--corporation", "2"}, []string{"character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, _, _, opened := assetOps(nil)
			stdout, stderr, code := exitOf(t, ops, tc.args...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*opened) != 0 || len(*calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", *opened, *calls)
			}
		})
	}
}

// A corporation the character has no role for fails with ESI's refusal behind
// the same prefix through both interfaces.
func TestCLIAndMCPAgree_CorporationAssetsWithoutTheRole(t *testing.T) {
	refusal := errors.New("403 Forbidden: Character does not have required role(s)")
	ops, _, _, _, _ := assetOps(refusal)
	fromCLI := errorThroughCLI(t, ops, "asset", "list", "--corporation", "2", "--character", "7")
	fromMCP := errorThroughMCP(t, ops, "list_corporation_assets", map[string]any{"corporationId": 2, "characterId": 7})
	if fromCLI != fromMCP {
		t.Errorf("CLI error %q differs from MCP's %q", fromCLI, fromMCP)
	}
	if want := "list corporation assets: " + refusal.Error(); fromCLI != want {
		t.Errorf("error = %q, want %q", fromCLI, want)
	}
}

// The merged help describes what each owner's variant returns, takes the
// flags of each, and names no MCP tool or placeholder.
func TestCLI_AssetHelpShowsEachOwnersVariant(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"asset", "list", "--help"}, []string{"With --character: List a logged-in EVE Online character's assets", "With --corporation: List a corporation's assets", "--page"}},
		{[]string{"asset", "locations", "lookup", "--help"}, []string{"With --character: Resolve a set of a character's asset item IDs into their positions", "With --corporation: Resolve a set of a corporation's asset item IDs", "--item-ids", "neat asset list"}},
		{[]string{"asset", "names", "lookup", "--help"}, []string{"With --character: Resolve a set of a character's asset item IDs into their player-assigned custom names", "With --corporation: Resolve a set of a corporation's asset item IDs", "--item-ids", "neat asset list"}},
		{[]string{"asset", "container-logs", "--help"}, []string{"List a corporation's container access logs", "--corporation", "--page"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, tc.args...)
			if code != 0 {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			text := strings.Join(strings.Fields(stdout), " ")
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("help lacks %q:\n%s", want, stdout)
				}
			}
			for _, bad := range []string{"{{", "list_assets", "list_corporation_assets", "get_asset_", "get_corporation_asset_"} {
				if strings.Contains(text, bad) {
					t.Errorf("help contains %q:\n%s", bad, stdout)
				}
			}
		})
	}
}

// fakeUniverseSDE is the SDE universe.New reads: the ancestries, races,
// category 6, group 25, type 587 and graphic 1234 are in it; everything else
// (bloodlines, factions, the other records) is a miss that goes to ESI.
type fakeUniverseSDE struct{}

func (fakeUniverseSDE) Ancestries(context.Context, string) ([]sde.Ancestry, error) {
	return []sde.Ancestry{{ID: 1, BloodlineID: 5, Name: "Liberal Holders", Description: "d"}}, nil
}
func (fakeUniverseSDE) Bloodlines(context.Context, string) ([]sde.Bloodline, error) { return nil, nil }
func (fakeUniverseSDE) Races(context.Context, string) ([]sde.Race, error) {
	return []sde.Race{{ID: 1, Name: "Caldari", Description: "d"}}, nil
}
func (fakeUniverseSDE) Factions(context.Context, string) ([]sde.Faction, error) { return nil, nil }
func (fakeUniverseSDE) Category(_ context.Context, _ string, id int64) (sde.Category, bool, error) {
	return sde.Category{ID: 6, Name: "Ship (SDE)", Published: true, GroupIDs: []int64{25}}, id == 6, nil
}
func (fakeUniverseSDE) PutCategory(sde.Category) error { return nil }
func (fakeUniverseSDE) CategoryIDs(context.Context, string) ([]int64, error) {
	return []int64{4, 6}, nil
}
func (fakeUniverseSDE) Group(_ context.Context, _ string, id int64) (sde.Group, bool, error) {
	return sde.Group{ID: 25, CategoryID: 6, Name: "Frigate (SDE)", Published: true, TypeIDs: []int64{587}}, id == 25, nil
}
func (fakeUniverseSDE) PutGroup(sde.Group) error { return nil }
func (fakeUniverseSDE) GroupIDs(context.Context, string) ([]int64, error) {
	return []int64{25, 26}, nil
}
func (fakeUniverseSDE) Type(_ context.Context, _ string, id int64) (sde.Type, bool, error) {
	return sde.Type{ID: 587, GroupID: 25, Name: "Rifter (SDE)", Published: true}, id == 587, nil
}
func (fakeUniverseSDE) PutType(sde.Type) error { return nil }
func (fakeUniverseSDE) TypeIDs(context.Context, string) ([]int64, error) {
	return []int64{587, 588}, nil
}
func (fakeUniverseSDE) Graphic(_ context.Context, _ string, id int64) (sde.Graphic, bool, error) {
	file := "sde.gr2"
	return sde.Graphic{ID: 1234, GraphicFile: &file}, id == 1234, nil
}
func (fakeUniverseSDE) PutGraphic(sde.Graphic) error { return nil }
func (fakeUniverseSDE) GraphicIDs(context.Context, string) ([]int64, error) {
	return []int64{1234}, nil
}

func (fakeUniverseSDE) Region(_ context.Context, _ string, id int64) (sde.Region, bool, error) {
	return sde.Region{ID: 10000002, Name: "The Forge (SDE)", ConstellationIDs: []int64{20000020}}, id == 10000002, nil
}
func (fakeUniverseSDE) PutRegion(sde.Region) error { return nil }
func (fakeUniverseSDE) RegionIDs(context.Context, string) ([]int64, error) {
	return []int64{10000002, 10000043}, nil
}
func (fakeUniverseSDE) Constellation(_ context.Context, _ string, id int64) (sde.Constellation, bool, error) {
	return sde.Constellation{ID: 20000020, RegionID: 10000002, Name: "Kimotoro (SDE)"}, id == 20000020, nil
}
func (fakeUniverseSDE) PutConstellation(sde.Constellation) error { return nil }
func (fakeUniverseSDE) ConstellationIDs(context.Context, string) ([]int64, error) {
	return []int64{20000020}, nil
}
func (fakeUniverseSDE) System(_ context.Context, _ string, id int64) (sde.System, bool, error) {
	return sde.System{ID: 30000142, ConstellationID: 20000020, Name: "Jita (SDE)", SecurityStatus: 0.9459}, id == 30000142, nil
}
func (fakeUniverseSDE) PutSystem(sde.System) error { return nil }
func (fakeUniverseSDE) SystemIDs(context.Context, string) ([]int64, error) {
	return []int64{30000142}, nil
}
func (fakeUniverseSDE) AsteroidBelt(_ context.Context, _ string, id int64) (sde.AsteroidBelt, bool, error) {
	return sde.AsteroidBelt{ID: 1, Name: "Belt (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutAsteroidBelt(sde.AsteroidBelt) error { return nil }
func (fakeUniverseSDE) Moon(_ context.Context, _ string, id int64) (sde.Moon, bool, error) {
	return sde.Moon{ID: 1, Name: "Moon (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutMoon(sde.Moon) error { return nil }
func (fakeUniverseSDE) Planet(_ context.Context, _ string, id int64) (sde.Planet, bool, error) {
	return sde.Planet{ID: 1, Name: "Planet (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutPlanet(sde.Planet) error { return nil }
func (fakeUniverseSDE) Stargate(_ context.Context, _ string, id int64) (sde.Stargate, bool, error) {
	return sde.Stargate{ID: 1, Name: "Gate (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutStargate(sde.Stargate) error { return nil }
func (fakeUniverseSDE) Star(_ context.Context, _ string, id int64) (sde.Star, bool, error) {
	return sde.Star{ID: 1, Name: "Star (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutStar(sde.Star) error { return nil }
func (fakeUniverseSDE) Station(_ context.Context, _ string, id int64) (sde.Station, bool, error) {
	return sde.Station{ID: 1, Name: "Station (SDE)"}, id == 1, nil
}
func (fakeUniverseSDE) PutStation(sde.Station) error { return nil }

func (fakePublicESI) UniverseRegions(context.Context) ([]int64, error) {
	return nil, errors.New("regions come from the SDE")
}
func (fakePublicESI) UniverseRegionDetail(_ context.Context, id int64) (*esiapi.UniverseRegionsRegionIdGet, error) {
	desc := "Domain (ESI)"
	return &esiapi.UniverseRegionsRegionIdGet{RegionId: id, Name: "Domain", Description: &desc}, nil
}
func (fakePublicESI) UniverseConstellations(context.Context) ([]int64, error) {
	return nil, errors.New("constellations come from the SDE")
}
func (fakePublicESI) UniverseConstellationDetail(_ context.Context, id int64) (*esiapi.UniverseConstellationsConstellationIdGet, error) {
	return &esiapi.UniverseConstellationsConstellationIdGet{ConstellationId: id, Name: "Kimotoro (ESI)"}, nil
}
func (fakePublicESI) UniverseSystems(context.Context) ([]int64, error) {
	return nil, errors.New("systems come from the SDE")
}
func (fakePublicESI) UniverseSystemDetail(_ context.Context, id int64) (*esiapi.UniverseSystemsSystemIdGet, error) {
	return &esiapi.UniverseSystemsSystemIdGet{
		SystemId: id, Name: "Amarr (ESI)", SecurityStatus: 1,
		Planets: []esiapi.UniverseSystemsSystemIdGetPlanetsInner{{PlanetId: 1, AsteroidBelts: []int64{2}, Moons: []int64{3}}},
	}, nil
}
func (fakePublicESI) UniverseAsteroidBeltDetail(context.Context, int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error) {
	return &esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet{Name: "Belt (ESI)"}, nil
}
func (fakePublicESI) UniverseMoonDetail(_ context.Context, id int64) (*esiapi.UniverseMoonsMoonIdGet, error) {
	return &esiapi.UniverseMoonsMoonIdGet{MoonId: id, Name: "Moon (ESI)"}, nil
}
func (fakePublicESI) UniversePlanetDetail(_ context.Context, id int64) (*esiapi.UniversePlanetsPlanetIdGet, error) {
	return &esiapi.UniversePlanetsPlanetIdGet{PlanetId: id, Name: "Planet (ESI)"}, nil
}
func (fakePublicESI) UniverseStargateDetail(_ context.Context, id int64) (*esiapi.UniverseStargatesStargateIdGet, error) {
	return &esiapi.UniverseStargatesStargateIdGet{
		StargateId: id, Name: "Gate (ESI)",
		Destination: esiapi.UniverseStargatesStargateIdGetDestination{StargateId: 9, SystemId: 30000145},
	}, nil
}
func (fakePublicESI) UniverseStarDetail(context.Context, int64) (*esiapi.UniverseStarsStarIdGet, error) {
	return &esiapi.UniverseStarsStarIdGet{Name: "Star (ESI)"}, nil
}
func (fakePublicESI) UniverseStationDetail(_ context.Context, id int64) (*esiapi.UniverseStationsStationIdGet, error) {
	return &esiapi.UniverseStationsStationIdGet{StationId: id, Name: "Station (ESI)", Services: []string{"market"}}, nil
}
func (fakePublicESI) UniverseAncestries(context.Context) ([]esiapi.UniverseAncestriesGetInner, error) {
	return nil, errors.New("ancestries come from the SDE")
}
func (fakePublicESI) UniverseBloodlines(context.Context) ([]esiapi.UniverseBloodlinesGetInner, error) {
	return []esiapi.UniverseBloodlinesGetInner{{BloodlineId: 2, Name: "Civire", RaceId: 1, ShipTypeId: 601}}, nil
}
func (fakePublicESI) UniverseRaces(context.Context) ([]esiapi.UniverseRacesGetInner, error) {
	return nil, errors.New("races come from the SDE")
}
func (fakePublicESI) UniverseFactions(context.Context) ([]esiapi.UniverseFactionsGetInner, error) {
	return []esiapi.UniverseFactionsGetInner{{FactionId: 500001, Name: "Caldari State", IsUnique: true}}, nil
}
func (fakePublicESI) UniverseCategories(context.Context) ([]int64, error) {
	return nil, errors.New("categories come from the SDE")
}
func (fakePublicESI) UniverseCategoryDetail(_ context.Context, id int64) (*esiapi.UniverseCategoriesCategoryIdGet, error) {
	return &esiapi.UniverseCategoriesCategoryIdGet{CategoryId: id, Name: "Ship (ESI)", Published: true, Groups: []int64{25}}, nil
}
func (fakePublicESI) UniverseGroups(context.Context, int32) ([]int64, int32, error) {
	return nil, 0, errors.New("groups come from the SDE")
}
func (fakePublicESI) UniverseGroupDetail(_ context.Context, id int64) (*esiapi.UniverseGroupsGroupIdGet, error) {
	return &esiapi.UniverseGroupsGroupIdGet{GroupId: id, CategoryId: 6, Name: "Frigate (ESI)", Published: true, Types: []int64{587}}, nil
}
func (fakePublicESI) UniverseTypes(context.Context, int32) ([]int64, int32, error) {
	return nil, 0, errors.New("types come from the SDE")
}
func (fakePublicESI) UniverseTypeDetail(_ context.Context, id int64) (*esiapi.UniverseTypesTypeIdGet, error) {
	return &esiapi.UniverseTypesTypeIdGet{
		TypeId: id, GroupId: 25, Name: "Rifter (ESI)", Published: true,
		DogmaAttributes: []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaAttributesInner{{AttributeId: 9, Value: 2500}},
	}, nil
}
func (fakePublicESI) UniverseGraphics(context.Context) ([]int64, error) {
	return nil, errors.New("graphics come from the SDE")
}
func (fakePublicESI) UniverseGraphicDetail(_ context.Context, id int64) (*esiapi.UniverseGraphicsGraphicIdGet, error) {
	file, collision := "esi.gr2", "collision.gr2"
	return &esiapi.UniverseGraphicsGraphicIdGet{GraphicId: id, GraphicFile: &file, CollisionFile: &collision}, nil
}
func (fakePublicESI) UniverseSystemJumps(context.Context) ([]esiapi.UniverseSystemJumpsGetInner, error) {
	return []esiapi.UniverseSystemJumpsGetInner{{SystemId: 30000142, ShipJumps: 10}}, nil
}
func (fakePublicESI) UniverseSystemKills(context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	return []esiapi.UniverseSystemKillsGetInner{{SystemId: 30000142, NpcKills: 5, PodKills: 1, ShipKills: 2}}, nil
}
func (fakePublicESI) UniverseIDsByName(_ context.Context, names []string) (*esiapi.UniverseIdsPost, error) {
	id, name := int64(30000142), names[0]
	return &esiapi.UniverseIdsPost{Systems: []esiapi.UniverseIdsPostSystemsInner{{Id: &id, Name: &name}}}, nil
}
func (fakePublicESI) MarketGroups(context.Context) ([]int64, error) { return []int64{1, 2, 3}, nil }

func (fakePublicESI) MarketGroup(_ context.Context, id int64) (*esiapi.MarketsGroupsMarketGroupIdGet, error) {
	parent := int64(1)
	return &esiapi.MarketsGroupsMarketGroupIdGet{MarketGroupId: id, Name: "Ammo & Charges", Description: "Things that go bang", ParentGroupId: &parent, Types: []int64{10, 11}}, nil
}

func (fakePublicESI) MarketPrices(context.Context) ([]esiapi.MarketsPricesGetInner, error) {
	adjusted, average := 306.11, 306.29
	return []esiapi.MarketsPricesGetInner{{AdjustedPrice: &adjusted, AveragePrice: &average, TypeId: 34}}, nil
}

func (fakePublicESI) MarketHistory(context.Context, int64, int64) ([]esiapi.MarketsRegionIdHistoryGetInner, error) {
	return []esiapi.MarketsRegionIdHistoryGetInner{{Average: 5.5, Date: "2026-07-20", Highest: 6, Lowest: 5, OrderCount: 10, Volume: 1000}}, nil
}

func (fakePublicESI) MarketOrders(_ context.Context, _ int64, _ string, _ int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	return []esiapi.MarketsRegionIdOrdersGetInner{{
		Duration: 90, IsBuyOrder: true, Issued: marketIssued(), LocationId: 60003760, MinVolume: 1, OrderId: 106, Price: 5.55,
		Range: "region", SystemId: 30000142, TypeId: 34, VolumeRemain: 500, VolumeTotal: 1000,
	}}, 5, nil
}

func (fakePublicESI) MarketTypes(context.Context, int64, int32) ([]int64, int32, error) {
	return []int64{34, 35}, 7, nil
}

func (fakePublicESI) UniverseStructures(_ context.Context, filter string) ([]int64, error) {
	if filter == "market" {
		return []int64{1000000000002}, nil
	}
	return []int64{1000000000001, 1000000000002}, nil
}
func (fakePublicESI) UniverseNamesByID(_ context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error) {
	return []esiapi.UniverseNamesPostInner{{Category: "solar_system", Id: ids[0], Name: "Jita"}}, nil
}

// An empty list for the two resolvers is bad input: the CLI exits 2 with the
// text MCP clients read, and writes nothing to stdout.
func TestCLI_UniverseResolversExitTwoOnAnEmptyList(t *testing.T) {
	ops := universe.New(fakeUniverseSDE{}, func() fakePublicESI { return fakePublicESI{} }, "test-agent").Operations()
	for _, tc := range []struct {
		args []string
		tool string
		in   map[string]any
		want string
	}{
		{[]string{"universe", "ids", "resolve", "--json", `{"names":[]}`}, "resolve_universe_ids",
			map[string]any{"names": []string{}}, "resolve universe ids: names must not be empty"},
		{[]string{"universe", "names", "resolve", "--json", `{"ids":[]}`}, "resolve_universe_names",
			map[string]any{"ids": []int64{}}, "resolve universe names: ids must not be empty"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			fromCLI := errorThroughCLIWithExit(t, ops, 2, tc.args...)
			fromMCP := errorThroughMCP(t, ops, tc.tool, tc.in)
			if fromCLI != tc.want || fromMCP != tc.want {
				t.Errorf("CLI error %q, MCP error %q, want %q from both", fromCLI, fromMCP, tc.want)
			}
		})
	}
}

// fakeStructureSDE knows two NPC stations, for save_structure.
type fakeStructureSDE struct{}

func (fakeStructureSDE) Station(_ context.Context, _ string, id int64) (sde.Station, bool, error) {
	switch id {
	case 60003760:
		return sde.Station{ID: id, Name: "Station 60003760", SystemID: 30000142, TypeID: 1531}, true, nil
	case 60008494:
		return sde.Station{ID: id, Name: "Station 60008494", SystemID: 30002187, TypeID: 1932}, true, nil
	}
	return sde.Station{}, false, nil
}

func (fakeStructureSDE) TypeBasics(_ context.Context, _ string, ids []int64) (map[int64]sde.TypeBasic, error) {
	out := map[int64]sde.TypeBasic{}
	for _, id := range ids {
		out[id] = sde.TypeBasic{TypeID: id, Name: fmt.Sprintf("type %d", id)}
	}
	return out, nil
}

func (fakeStructureSDE) TypeAttributes(context.Context, string, int64) (map[int64]float64, error) {
	return map[int64]float64{}, nil
}

func (fakeStructureSDE) RoutingSystems(context.Context, string) ([]sde.RoutingSystem, error) {
	return []sde.RoutingSystem{{ID: 30000142, Name: "Jita", RegionID: 10000002, RegionName: "The Forge", Security: 0.945913}, {ID: 30002187, Name: "Amarr", RegionID: 10000043, RegionName: "Domain", Security: 1}}, nil
}

func (fakeStructureSDE) TypesByName(_ context.Context, _ string, names []string) (map[string]int64, error) {
	out := map[string]int64{}
	if slices.Contains(names, "Tritanium") {
		out["Tritanium"] = 34
	}
	return out, nil
}

func (fakeStructureSDE) StargateConnections(context.Context, string) ([][2]int64, error) {
	return [][2]int64{{30000142, 30002187}}, nil
}

// fakeRouting is the planners' own routing over fakeStructureSDE.
func fakeRouting() *route.Routing { return route.NewRouting("test-agent", fakeStructureSDE{}) }

// The saved-structure commands and tools write the same records: through both
// adapters, over separate config directories, every result is byte-for-byte
// the same and so is the structures.yaml they leave.
func TestCLIAndMCPWriteTheSameStructureRecords(t *testing.T) {
	member := func(context.Context, int32) (fakeMemberESI, error) { return fakeMemberESI{}, nil }
	public := func() fakePublicESI { return fakePublicESI{} }
	clock := func() time.Time { return time.Date(2026, 11, 20, 15, 4, 5, 0, time.UTC) }
	build := func() ([]operation.Operation, string) {
		dir := t.TempDir()
		store := config.NewStoreAt(filepath.Join(dir, "config.json"))
		if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
			t.Fatal(err)
		}
		return structure.New(member, public, store, numberedNames{}, numberedNames{}, fakeStructureSDE{}, "test-agent", clock).Operations(), dir
	}
	cliOps, cliDir := build()
	mcpOps, mcpDir := build()

	for _, tc := range []struct {
		command string
		tool    string
		args    map[string]any
		want    string
	}{
		// A clone bay the user checked in game.
		{"structure saved save --id 60003760 --clone-bay yes --uses market --notes hi", "save_structure",
			map[string]any{"id": 60003760, "cloneBay": "yes", "uses": []string{"market"}, "notes": "hi"},
			`"cloneBay":{"checked":"2026-11-20","source":"user","status":"yes"}`},
		{"structure saved save --id 60008494", "save_structure", map[string]any{"id": 60008494}, `"name":"Station 60008494"`},
		// The character's jump clone at 60008494 proves a clone bay there.
		{"structure saved list --character-ids 7", "list_structures", map[string]any{"characterIds": []int32{7}},
			`"cloneBay":{"checked":"2026-11-20","source":"jump_clone","status":"yes"}`},
		{"structure saved delete --id 60003760", "delete_structure", map[string]any{"id": 60003760}, `"deleted":"Station 60003760"`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			fromCLI := throughCLI(t, cli.DefaultTable(), cliOps, strings.Fields(tc.command)...)
			fromMCP := throughMCP(t, mcpOps, tc.tool, tc.args)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
		})
	}
	// An ID that isn't saved is a usage error (exit 2), in the same words.
	const gone = "no saved structure with ID 60003760"
	if got := errorThroughCLIWithExit(t, cliOps, 2, "structure", "saved", "delete", "--id", "60003760"); got != gone {
		t.Errorf("CLI error %q, want %q", got, gone)
	}
	if got := errorThroughMCP(t, mcpOps, "delete_structure", map[string]any{"id": 60003760}); got != gone {
		t.Errorf("MCP error %q, want %q", got, gone)
	}
	fromCLI, err := os.ReadFile(filepath.Join(cliDir, "structures.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	fromMCP, err := os.ReadFile(filepath.Join(mcpDir, "structures.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(fromCLI) != string(fromMCP) {
		t.Errorf("structures.yaml differs:\nCLI:\n%s\nMCP:\n%s", fromCLI, fromMCP)
	}
	if !strings.Contains(string(fromCLI), "60008494") || strings.Contains(string(fromCLI), "60003760") {
		t.Errorf("structures.yaml = %s, want only the station that wasn't deleted", fromCLI)
	}
}

// hubMarketESI answers a region's order book with one sell order at the
// region's hub for every type, and has one public contract at Jita 4-4.
type hubMarketESI struct{ fakePublicESI }

func (hubMarketESI) MarketOrders(_ context.Context, regionID int64, orderType string, typeID int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	station, ok := map[int64]int64{10000002: 60003760, 10000043: 60008494}[regionID]
	if !ok || orderType == "buy" {
		return nil, 1, nil
	}
	return []esiapi.MarketsRegionIdOrdersGetInner{{TypeId: typeID, Price: float64(typeID), VolumeRemain: 100, LocationId: station}}, 1, nil
}

func (hubMarketESI) PublicContracts(context.Context, int64, int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error) {
	price, station := 2e9, int64(60003760)
	return []esiapi.ContractsPublicRegionIdGetInner{{ContractId: 1, Type: "item_exchange", Price: &price, StartLocationId: &station}}, 1, nil
}

func (hubMarketESI) PublicContractItems(context.Context, int64, int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error) {
	return []esiapi.ContractsPublicItemsContractIdGetInner{{TypeId: 28846, Quantity: 1, IsIncluded: true}}, 1, nil
}

// hubOps builds the trade operations over a real config store in a new
// directory, with character 7 logged in, and returns the directory.
func hubOps(t *testing.T) ([]operation.Operation, string) {
	t.Helper()
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Date(2026, 11, 20, 15, 4, 5, 0, time.UTC) }
	return trade.New(func(context.Context, int32) (fakeMemberESI, error) { return fakeMemberESI{}, nil },
		func() hubMarketESI { return hubMarketESI{} }, store, numberedNames{}, numberedNames{}, fakeStructureSDE{}, fakeRouting, "test-agent", clock).Operations(), dir
}

// The trade hub commands and tools answer the same and leave the same
// hubs.yaml: through both adapters, over separate config directories, every
// result and then the file are byte-for-byte the same.
func TestCLIAndMCPUseTheSameTradeHubs(t *testing.T) {
	cliOps, cliDir := hubOps(t)
	mcpOps, mcpDir := hubOps(t)
	for _, tc := range []struct {
		args []string
		tool string
		in   string
		want string
	}{
		{[]string{"market", "hub", "list"}, "list_hub_profiles", `{}`, `"validationStale":true`},
		// With no basket the 24 everyday goods are checked, from flags alone.
		{[]string{"market", "hub", "validate", "--hub", "Jita", "--contracts"}, "validate_trade_hub", `{"hub":"Jita","contracts":true}`,
			`"validation":{"basket":{"buyOrders":0,"of":24,"sellOrders":24,"stocked":24},"contracts":{"over10b":0,"over1b":1,"public":1},"date":"2026-11-20"}`},
		{[]string{"market", "hub", "validate", "--json", `{"hub":"Amarr","basket":[{"name":"Tritanium","quantity":0},{"typeId":35,"quantity":0}]}`}, "validate_trade_hub",
			`{"hub":"Amarr","basket":[{"name":"Tritanium","quantity":0},{"typeId":35,"quantity":0}]}`, `"of":2,"sellOrders":2,"stocked":2`},
		{[]string{"market", "hub", "validate", "--hub", "1022167642188", "--character", "7"}, "validate_trade_hub",
			`{"hub":"1022167642188","characterId":7}`, `"readVia":{"id":7,"name":"Test Pilot"}`},
		{[]string{"market", "hub", "save", "--id", "60003760", "--name", "Jita 4-4", "--traits", "busy", "--notes", "my default"}, "save_hub_profile",
			`{"id":60003760,"name":"Jita 4-4","traits":["busy"],"notes":"my default"}`, `"name":"Jita 4-4","notes":"my default"`},
		{[]string{"market", "hub", "save", "--id", "1000000000001", "--character", "7", "--tier", "lowsec"}, "save_hub_profile",
			`{"id":1000000000001,"characterId":7,"tier":"lowsec"}`, `"name":"Structure 1000000000001"`},
		{[]string{"market", "hub", "compare", "--json", `{"items":[{"typeId":34,"quantity":10}],"hubs":["Jita 4-4","Amarr"],"from":"Amarr"}`}, "compare_trade_hubs",
			`{"items":[{"typeId":34,"quantity":10}],"hubs":["Jita 4-4","Amarr"],"from":"Amarr"}`, `"jumps":1`},
		{[]string{"market", "quote", "--json", `{"items":[{"name":"Tritanium","quantity":10},{"typeId":35,"quantity":200}]}`}, "quote_market_purchase",
			`{"items":[{"name":"Tritanium","quantity":10},{"typeId":35,"quantity":200}]}`, `"shortfall":100`},
		{[]string{"market", "hub", "delete", "--hub", "Amarr"}, "delete_hub_profile", `{"hub":"Amarr"}`, `"deleted":"Amarr VIII (Oris) - Emperor Family Academy"`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var in map[string]any
			if err := json.Unmarshal([]byte(tc.in), &in); err != nil {
				t.Fatal(err)
			}
			fromCLI := throughCLI(t, cli.DefaultTable(), cliOps, tc.args...)
			fromMCP := throughMCP(t, mcpOps, tc.tool, in)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from %s's %s", fromCLI, tc.tool, fromMCP)
			}
			if !strings.Contains(fromCLI, tc.want) {
				t.Errorf("JSON %s lacks %s", fromCLI, tc.want)
			}
			// The writes so far left both files the same.
			if cliFile, mcpFile := readHubs(t, cliDir), readHubs(t, mcpDir); cliFile != mcpFile {
				t.Errorf("hubs.yaml differs:\nCLI:\n%s\nMCP:\n%s", cliFile, mcpFile)
			}
		})
	}
	file := readHubs(t, cliDir)
	for _, want := range []string{"name: Jita 4-4", "date: \"2026-11-20\"", "Structure 1000000000001"} {
		if !strings.Contains(file, want) {
			t.Errorf("hubs.yaml lacks %q:\n%s", want, file)
		}
	}
	if strings.Contains(file, "60008494") {
		t.Errorf("hubs.yaml still has the deleted hub:\n%s", file)
	}
}

func readHubs(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "hubs.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// quote and compare take their shopping list through --json: without it they
// are usage errors naming items, and their help says how to give each item.
func TestCLI_QuoteAndCompareNeedItemsThroughJSON(t *testing.T) {
	ops, _ := hubOps(t)
	for _, args := range [][]string{{"market", "quote", "--hub", "Jita"}, {"market", "hub", "compare", "--from", "Jita"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			stdout, stderr, code := exitOf(t, ops, args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, "items") {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and items named", code, stdout, stderr)
			}
			help, _, _ := exitOf(t, ops, append(args[:len(args)-2:len(args)-2], "--help")...)
			for _, want := range []string{"--json", "items", "name", "typeId", "quantity"} {
				if !strings.Contains(help, want) {
					t.Errorf("help lacks %q:\n%s", want, help)
				}
			}
		})
	}
}

// A hub the CLI can't use is a usage error (exit 2) in the CLI's own words;
// MCP clients read tool and input names.
func TestCLIAndMCPWordHubErrorsTheirOwnWay(t *testing.T) {
	ops, _ := hubOps(t)
	const needs = "Amamake - 5 times nearly AT winners is a player structure, so its market can only be read through a character with docking access: "
	const notStation = "1000000000009 isn't an NPC station, so it's read as a player structure, which needs %s: a logged-in character with docking access"
	for _, tc := range []struct {
		args     []string
		tool     string
		in       map[string]any
		cli, mcp string
	}{
		{[]string{"market", "quote", "--json", `{"hub":"Amamake","items":[{"typeId":34,"quantity":1}]}`}, "quote_market_purchase",
			map[string]any{"hub": "Amamake", "items": []map[string]any{{"typeId": 34, "quantity": 1}}},
			needs + "pass --character, or characterId in the --json input, or run neat market hub validate with one so neat remembers it",
			needs + "pass characterId, or run validate_trade_hub with one so neat remembers it"},
		{[]string{"market", "hub", "save", "--id", "1000000000009"}, "save_hub_profile", map[string]any{"id": 1000000000009},
			"save hub profile: " + fmt.Sprintf(notStation, "--character, or characterId in the --json input"), "save hub profile: " + fmt.Sprintf(notStation, "characterId")},
		{[]string{"market", "hub", "validate", "--hub", "1000000000009"}, "validate_trade_hub", map[string]any{"hub": "1000000000009"},
			"validate trade hub: " + fmt.Sprintf(notStation, "--character, or characterId in the --json input"), "validate trade hub: " + fmt.Sprintf(notStation, "characterId")},
		{[]string{"market", "hub", "delete", "--hub", "Nowhere"}, "delete_hub_profile", map[string]any{"hub": "Nowhere"},
			`no hub named "Nowhere"`, `no hub named "Nowhere"`},
		{[]string{"market", "hub", "compare", "--json", `{"from":"Jitta","items":[{"typeId":34,"quantity":1}]}`}, "compare_trade_hubs",
			map[string]any{"from": "Jitta", "items": []map[string]any{{"typeId": 34, "quantity": 1}}}, `unknown system "Jitta"`, `unknown system "Jitta"`},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			if got := errorThroughCLIWithExit(t, ops, 2, tc.args...); got != tc.cli {
				t.Errorf("CLI error %q, want %q", got, tc.cli)
			}
			if got := errorThroughMCP(t, ops, tc.tool, tc.in); got != tc.mcp {
				t.Errorf("MCP error %q, want %q", got, tc.mcp)
			}
		})
	}
}

// war commands need their IDs: without one the CLI exits 2 before any ESI
// call, and an optional --max-war that isn't given stays out of the input.
func TestCLI_WarCommandsNeedTheirIDs(t *testing.T) {
	public := func() fakePublicESI { return fakePublicESI{} }
	ops := war.New(public).Operations()
	for _, args := range [][]string{{"war", "get"}, {"war", "killmails"}, {"war", "killmails", "--page", "2"}} {
		if _, stderr, code := exitOf(t, ops, args...); code != 2 || !strings.Contains(stderr, "--war") {
			t.Errorf("%v: exit %d, stderr %q, want 2 naming --war", args, code, stderr)
		}
	}
	if got := throughCLI(t, cli.DefaultTable(), ops, "war", "list"); got != `{"warIds":[5000,5001]}` {
		t.Errorf("war list = %s, want the recent wars (no max-war sent)", got)
	}
}

// areaESI is the character and public ESI client of the faction warfare,
// military campaign, freelance job and SKINR services. It records each call with the
// arguments that reached ESI, so a test sees which operation a command ran.
type areaESI struct{ calls *[]string }

func (a areaESI) rec(format string, args ...any) {
	*a.calls = append(*a.calls, fmt.Sprintf(format, args...))
}

func (a areaESI) CharacterFwStats(context.Context) (*esiapi.CharactersCharacterIdFwStatsGet, error) {
	a.rec("CharacterFwStats")
	return &esiapi.CharactersCharacterIdFwStatsGet{}, nil
}

func (a areaESI) CorporationFwStats(_ context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdFwStatsGet, error) {
	a.rec("CorporationFwStats %d", corporationID)
	return &esiapi.CorporationsCorporationIdFwStatsGet{}, nil
}

func (a areaESI) MilitaryCampaignObjectives(_ context.Context, campaignID, after, before string, limit int64) ([]esiapi.MilitaryCampaignsObjectivesDetailObjective, *esiapi.Cursor, error) {
	a.rec("MilitaryCampaignObjectives %s after=%q before=%q limit=%d", campaignID, after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) CharacterMilitaryCampaignObjectives(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective, *esiapi.Cursor, error) {
	a.rec("CharacterMilitaryCampaignObjectives after=%q before=%q limit=%d", after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) CharacterFreelanceJobs(context.Context) ([]esiapi.FreelanceJobsDetailFreelancejob, error) {
	a.rec("CharacterFreelanceJobs")
	return nil, nil
}

func (a areaESI) CorporationFreelanceJobs(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	a.rec("CorporationFreelanceJobs %d after=%q before=%q limit=%d", corporationID, after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) FreelanceJobsListing(_ context.Context, after, before string, limit, corporationID int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	a.rec("FreelanceJobsListing after=%q before=%q limit=%d corporation=%d", after, before, limit, corporationID)
	return nil, nextCursor(after), nil
}

func (a areaESI) CharacterFreelanceJobParticipation(_ context.Context, jobID string) (*esiapi.CharactersFreelanceJobsParticipation, error) {
	a.rec("CharacterFreelanceJobParticipation %s", jobID)
	return &esiapi.CharactersFreelanceJobsParticipation{}, nil
}

func (a areaESI) CorporationFreelanceJobParticipants(_ context.Context, corporationID int64, jobID string, after, before string, limit int64) ([]esiapi.CorporationsFreelanceJobsParticipantsParticipant, *esiapi.Cursor, error) {
	a.rec("CorporationFreelanceJobParticipants %d %s after=%q before=%q limit=%d", corporationID, jobID, after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) CharacterSkinrLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrItem, error) {
	a.rec("CharacterSkinrLicenses")
	return nil, nil
}

func (a areaESI) CharacterSkinrComponentLicenses(context.Context) ([]esiapi.CharactersCosmeticsSkinrComponentsItem, error) {
	a.rec("CharacterSkinrComponentLicenses")
	return nil, nil
}

func (a areaESI) SkinrDetail(_ context.Context, skinrID string) (*esiapi.CosmeticsSkinr, error) {
	a.rec("SkinrDetail %s", skinrID)
	return &esiapi.CosmeticsSkinr{}, nil
}

func (a areaESI) ParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	a.rec("ParagonHubSkinrListings after=%q before=%q limit=%d", after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) CharacterParagonHubSkinrListings(_ context.Context, after, before string, limit int64) ([]esiapi.CharactersParagonHubSkinrItem, *esiapi.Cursor, error) {
	a.rec("CharacterParagonHubSkinrListings after=%q before=%q limit=%d", after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) ParagonHubSkinrListingsForCharacter(_ context.Context, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	a.rec("ParagonHubSkinrListingsForCharacter after=%q before=%q limit=%d", after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) ParagonHubSkinrListingsForCorporation(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	a.rec("ParagonHubSkinrListingsForCorporation %d after=%q before=%q limit=%d", corporationID, after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) ParagonHubSkinrListingsForAlliance(_ context.Context, allianceID int64, after, before string, limit int64) ([]esiapi.ParagonHubSkinrInternalItem, *esiapi.Cursor, error) {
	a.rec("ParagonHubSkinrListingsForAlliance %d after=%q before=%q limit=%d", allianceID, after, before, limit)
	return nil, nextCursor(after), nil
}

func (a areaESI) FwLeaderboards(context.Context) (*esiapi.FwLeaderboardsGet, error) {
	return &esiapi.FwLeaderboardsGet{}, nil
}

func (a areaESI) FwCharacterLeaderboards(context.Context) (*esiapi.FwLeaderboardsCharactersGet, error) {
	return &esiapi.FwLeaderboardsCharactersGet{}, nil
}

func (a areaESI) FwCorporationLeaderboards(context.Context) (*esiapi.FwLeaderboardsCorporationsGet, error) {
	return &esiapi.FwLeaderboardsCorporationsGet{}, nil
}

func (a areaESI) FwStats(context.Context) ([]esiapi.FwStatsGetInner, error) { return nil, nil }

func (a areaESI) FwSystems(context.Context) ([]esiapi.FwSystemsGetInner, error) { return nil, nil }

func (a areaESI) FwWars(context.Context) ([]esiapi.FwWarsGetInner, error) { return nil, nil }

func (a areaESI) MilitaryCampaigns(context.Context) ([]esiapi.MilitaryCampaignsDetailCampaign, error) {
	return nil, nil
}

func (a areaESI) MilitaryCampaignDetail(context.Context, string) (*esiapi.MilitaryCampaignsDetail, error) {
	return &esiapi.MilitaryCampaignsDetail{}, nil
}

func (a areaESI) MilitaryCampaignObjectiveDetail(context.Context, string, string) (*esiapi.MilitaryCampaignsObjectivesDetail, error) {
	return &esiapi.MilitaryCampaignsObjectivesDetail{}, nil
}

func (a areaESI) CharacterMilitaryCampaignObjectiveParticipation(context.Context, string) (*esiapi.CharactersMilitaryCampaignsObjectivesParticipation, error) {
	return &esiapi.CharactersMilitaryCampaignsObjectivesParticipation{}, nil
}

func (a areaESI) FreelanceJobDetail(context.Context, string) (*esiapi.FreelanceJobsDetail, error) {
	return &esiapi.FreelanceJobsDetail{}, nil
}

// areaOps builds the four services over a recording client, returning what
// each command did: the ESI calls it made and the characters it opened a
// client for.
func areaOps(t *testing.T) (ops []operation.Operation, calls *[]string, opened *[]int32) {
	t.Helper()
	calls, opened = new([]string), new([]int32)
	client := areaESI{calls: calls}
	open := func(_ context.Context, id int32) (areaESI, error) {
		*opened = append(*opened, id)
		return client, nil
	}
	public := func() areaESI { return client }
	ops = slices.Concat(
		factionwarfare.New(open, public, onePilot{}, numberedNames{}).Operations(),
		militarycampaign.New(open, public, onePilot{}).Operations(),
		freelancejob.New(open, public, onePilot{}).Operations(),
		skinr.New(open, public, onePilot{}, numberedNames{}, numberedSkinrSDE{}, "test-agent").Operations(),
	)
	return ops, calls, opened
}

// faction-warfare stats is one command for two operations: --character reads
// the character's own stats, and --corporation the corporation's, as the
// acting --character.
func TestCLI_FactionWarfareStatsOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantCalls  []string
		wantOpened []int32
		wantJSON   string
	}{
		{"character", []string{"--character", "7"}, []string{"CharacterFwStats"}, []int32{7}, `"characterId":7,"kills"`},
		{"corporation", []string{"--corporation", "2", "--character", "7"}, []string{"CorporationFwStats 2"}, []int32{7}, `"characterId":7,"corporationId":2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"faction-warfare", "stats"}, tc.args...)...)
			if !strings.Contains(got, tc.wantJSON) {
				t.Errorf("output %s lacks %s", got, tc.wantJSON)
			}
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

// No owner, or a corporation without the acting character, is a usage error
// before any client is opened or call is made.
func TestCLI_FactionWarfareStatsWithoutAnOwnerIsUsageError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"no owner", nil, []string{"--character", "--corporation"}},
		{"corporation without the acting character", []string{"--corporation", "2"}, []string{"--character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			stdout, stderr, code := exitOf(t, ops, append([]string{"faction-warfare", "stats"}, tc.args...)...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*calls) != 0 || len(*opened) != 0 {
				t.Errorf("made calls %v and opened %v, want none", *calls, *opened)
			}
		})
	}
}

// military-campaign objectives is one command for two operations: --campaign
// reads a campaign's objectives (public), --character the character's own.
// Cursor flags reach ESI only when given, and no next cursor in ESI's answer
// means none in the output.
func TestCLI_MilitaryCampaignObjectivesOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantCalls  []string
		wantOpened []int32
		wantJSON   string
		wantNext   bool
	}{
		{"campaign", []string{"--campaign", "camp-1"},
			[]string{`MilitaryCampaignObjectives camp-1 after="" before="" limit=0`}, nil, `{"campaignId":"camp-1","objectives":[]}`, false},
		{"campaign with every cursor flag", []string{"--campaign", "camp-1", "--after", "a", "--before", "b", "--limit", "20"},
			[]string{`MilitaryCampaignObjectives camp-1 after="a" before="b" limit=20`}, nil, `"nextAfter":"next-a"`, true},
		{"character", []string{"--character", "7"},
			[]string{`CharacterMilitaryCampaignObjectives after="" before="" limit=0`}, []int32{7}, `{"characterId":7,"objectives":[]}`, false},
		{"character with a limit", []string{"--character", "7", "--limit", "30"},
			[]string{`CharacterMilitaryCampaignObjectives after="" before="" limit=30`}, []int32{7}, `{"characterId":7,"objectives":[]}`, false},
		{"character with an after cursor", []string{"--character", "7", "--after", "c"},
			[]string{`CharacterMilitaryCampaignObjectives after="c" before="" limit=0`}, []int32{7}, `"nextAfter":"next-c"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"military-campaign", "objectives"}, tc.args...)...)
			if !strings.Contains(got, tc.wantJSON) {
				t.Errorf("output %s lacks %s", got, tc.wantJSON)
			}
			if has := strings.Contains(got, "nextAfter") || strings.Contains(got, "nextBefore"); has != tc.wantNext {
				t.Errorf("output %s: next cursor present = %v, want %v", got, has, tc.wantNext)
			}
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

// Two owners, or none, is a usage error naming the flags, before any client is
// opened or call is made.
func TestCLI_MilitaryCampaignObjectivesWithTwoOwnersOrNoneIsUsageError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"campaign and character", []string{"--campaign", "camp-1", "--character", "7"}, []string{"--campaign", "--character"}},
		{"no owner", nil, []string{"--campaign", "--character"}},
		{"no owner, a limit", []string{"--limit", "20"}, []string{"--campaign", "--character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			stdout, stderr, code := exitOf(t, ops, append([]string{"military-campaign", "objectives"}, tc.args...)...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*calls) != 0 || len(*opened) != 0 {
				t.Errorf("made calls %v and opened %v, want none", *calls, *opened)
			}
		})
	}
}

// freelance-job list is one command for two operations: --character lists the
// character's own jobs, and --corporation the corporation's, as the acting
// --character. Cursor flags reach ESI only when given.
func TestCLI_FreelanceJobListOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantCalls  []string
		wantOpened []int32
		wantJSON   string
	}{
		{"character", []string{"--character", "7"}, []string{"CharacterFreelanceJobs"}, []int32{7}, `{"characterId":7,"jobs":[]}`},
		{"corporation", []string{"--corporation", "2", "--character", "7"},
			[]string{`CorporationFreelanceJobs 2 after="" before="" limit=0`}, []int32{7}, `{"characterId":7,"corporationId":2,"jobs":[]}`},
		{"corporation with every cursor flag", []string{"--corporation", "2", "--character", "7", "--after", "a", "--before", "b", "--limit", "40"},
			[]string{`CorporationFreelanceJobs 2 after="a" before="b" limit=40`}, []int32{7}, `"nextAfter":"next-a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"freelance-job", "list"}, tc.args...)...)
			if !strings.Contains(got, tc.wantJSON) {
				t.Errorf("output %s lacks %s", got, tc.wantJSON)
			}
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

func TestCLI_FreelanceJobListWithoutAnOwnerIsUsageError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"no owner", nil, []string{"--character", "--corporation"}},
		{"no owner, a cursor", []string{"--after", "a"}, []string{"--character", "--corporation"}},
		{"corporation without the acting character", []string{"--corporation", "2"}, []string{"--character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			stdout, stderr, code := exitOf(t, ops, append([]string{"freelance-job", "list"}, tc.args...)...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*calls) != 0 || len(*opened) != 0 {
				t.Errorf("made calls %v and opened %v, want none", *calls, *opened)
			}
		})
	}
}

// freelance-job find's --corporation is a filter on the public board, not an
// owner: it opens no client and needs no acting character, and the cursor flags
// reach ESI only when given.
func TestCLI_FreelanceJobFindFiltersAndNeedsNoCharacter(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		wantCalls []string
		wantNext  bool
	}{
		{"no flags", nil, []string{`FreelanceJobsListing after="" before="" limit=0 corporation=0`}, false},
		{"corporation filter", []string{"--corporation", "98000001"}, []string{`FreelanceJobsListing after="" before="" limit=0 corporation=98000001`}, false},
		{"every flag", []string{"--corporation", "98000001", "--after", "a", "--before", "b", "--limit", "50"},
			[]string{`FreelanceJobsListing after="a" before="b" limit=50 corporation=98000001`}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"freelance-job", "find"}, tc.args...)...)
			if has := strings.Contains(got, "nextAfter"); has != tc.wantNext {
				t.Errorf("output %s: next cursor present = %v, want %v", got, has, tc.wantNext)
			}
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if len(*opened) != 0 {
				t.Errorf("opened clients for %v, want none", *opened)
			}
		})
	}
}

// The single-operation commands need their IDs: without one the CLI exits 2
// before any call, and the acting character reaches the character's client.
func TestCLI_CampaignAndJobCommandsNeedTheirIDs(t *testing.T) {
	for _, args := range [][]string{
		{"military-campaign", "get"},
		{"military-campaign", "objective", "--campaign", "camp-1"},
		{"military-campaign", "objective", "--objective", "obj-1"},
		{"military-campaign", "participation", "--character", "7"},
		{"military-campaign", "participation", "--objective", "obj-1"},
		{"freelance-job", "get"},
		{"freelance-job", "participation", "--character", "7"},
		{"freelance-job", "participation", "--job", "job-1"},
		{"freelance-job", "participants", "--corporation", "2", "--character", "7"},
		{"freelance-job", "participants", "--job", "job-1", "--character", "7"},
		{"freelance-job", "participants", "--job", "job-1", "--corporation", "2"},
	} {
		ops, calls, opened := areaOps(t)
		if _, stderr, code := exitOf(t, ops, args...); code != 2 {
			t.Errorf("%v: exit %d, stderr %q, want 2", args, code, stderr)
		}
		if len(*calls) != 0 || len(*opened) != 0 {
			t.Errorf("%v: made calls %v and opened %v, want none", args, *calls, *opened)
		}
	}

	ops, calls, opened := areaOps(t)
	throughCLI(t, cli.DefaultTable(), ops, "freelance-job", "participants", "--corporation", "2", "--character", "7", "--job", "job-1", "--limit", "10")
	if want := []string{`CorporationFreelanceJobParticipants 2 job-1 after="" before="" limit=10`}; !slices.Equal(*calls, want) {
		t.Errorf("ESI calls %v, want %v", *calls, want)
	}
	if !slices.Equal(*opened, []int32{7}) {
		t.Errorf("opened clients for %v, want [7]", *opened)
	}
}

// skinr listings is one command for three operations: --character browses the
// listings visible to the character, and --corporation or --alliance those
// visible to that entity, as the acting --character. Cursor flags reach ESI
// only when given, and an absent next cursor stays absent.
func TestCLI_SkinrListingsOwnerSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantCalls  []string
		wantOpened []int32
		wantJSON   string
		wantNext   bool
	}{
		{"character", []string{"--character", "7"},
			[]string{`ParagonHubSkinrListingsForCharacter after="" before="" limit=0`}, []int32{7}, `{"characterId":7,"listings":[]}`, false},
		{"corporation", []string{"--corporation", "2", "--character", "7"},
			[]string{`ParagonHubSkinrListingsForCorporation 2 after="" before="" limit=0`}, []int32{7}, `{"characterId":7,"corporationId":2,"listings":[]}`, false},
		{"alliance", []string{"--alliance", "3", "--character", "7"},
			[]string{`ParagonHubSkinrListingsForAlliance 3 after="" before="" limit=0`}, []int32{7}, `{"allianceId":3,"characterId":7,"listings":[]}`, false},
		{"character with every cursor flag", []string{"--character", "7", "--after", "a", "--before", "b", "--limit", "40"},
			[]string{`ParagonHubSkinrListingsForCharacter after="a" before="b" limit=40`}, []int32{7}, `"nextAfter":"next-a"`, true},
		{"corporation with every cursor flag", []string{"--corporation", "2", "--character", "7", "--after", "a", "--before", "b", "--limit", "40"},
			[]string{`ParagonHubSkinrListingsForCorporation 2 after="a" before="b" limit=40`}, []int32{7}, `"nextAfter":"next-a"`, true},
		{"alliance with every cursor flag", []string{"--alliance", "3", "--character", "7", "--after", "a", "--before", "b", "--limit", "40"},
			[]string{`ParagonHubSkinrListingsForAlliance 3 after="a" before="b" limit=40`}, []int32{7}, `"nextAfter":"next-a"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			got := throughCLI(t, cli.DefaultTable(), ops, append([]string{"skinr", "listings"}, tc.args...)...)
			if !strings.Contains(got, tc.wantJSON) {
				t.Errorf("output %s lacks %s", got, tc.wantJSON)
			}
			if has := strings.Contains(got, "nextAfter"); has != tc.wantNext {
				t.Errorf("output %s: next cursor present = %v, want %v", got, has, tc.wantNext)
			}
			if strings.Contains(got, "null") {
				t.Errorf("output %s has a null, want absent fields to stay absent", got)
			}
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

func TestCLI_SkinrListingsWithTwoOwnersOrNoneIsUsageError(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		names []string
	}{
		{"no owner", nil, []string{"--character", "--corporation", "--alliance"}},
		{"no owner, a cursor", []string{"--after", "a"}, []string{"--character", "--corporation", "--alliance"}},
		{"corporation and alliance", []string{"--corporation", "2", "--alliance", "3", "--character", "7"}, []string{"--corporation", "--alliance"}},
		{"corporation without the acting character", []string{"--corporation", "2"}, []string{"--character"}},
		{"alliance without the acting character", []string{"--alliance", "3"}, []string{"--character"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			stdout, stderr, code := exitOf(t, ops, append([]string{"skinr", "listings"}, tc.args...)...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d, stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			for _, want := range tc.names {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr %q does not name %s", stderr, want)
				}
			}
			if len(*calls) != 0 || len(*opened) != 0 {
				t.Errorf("made calls %v and opened %v, want none", *calls, *opened)
			}
		})
	}
}

// The other skinr commands send cursor flags only when given, and the public
// ones open no client.
func TestCLI_SkinrCommandsForwardOnlyTheFlagsGiven(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		wantCalls  []string
		wantOpened []int32
	}{
		{"public-listings", []string{"public-listings"}, []string{`ParagonHubSkinrListings after="" before="" limit=0`}, nil},
		{"public-listings with every flag", []string{"public-listings", "--after", "a", "--before", "b", "--limit", "50"},
			[]string{`ParagonHubSkinrListings after="a" before="b" limit=50`}, nil},
		{"posted-listings", []string{"posted-listings", "--character", "7"}, []string{`CharacterParagonHubSkinrListings after="" before="" limit=0`}, []int32{7}},
		{"posted-listings with a limit", []string{"posted-listings", "--character", "7", "--limit", "10"},
			[]string{`CharacterParagonHubSkinrListings after="" before="" limit=10`}, []int32{7}},
		{"get", []string{"get", "--skinr", "abc"}, []string{`SkinrDetail abc`}, nil},
		{"licenses", []string{"licenses", "--character", "7"}, []string{`CharacterSkinrLicenses`}, []int32{7}},
		{"component-licenses", []string{"component-licenses", "--character", "7"}, []string{`CharacterSkinrComponentLicenses`}, []int32{7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ops, calls, opened := areaOps(t)
			throughCLI(t, cli.DefaultTable(), ops, append([]string{"skinr"}, tc.args...)...)
			if !slices.Equal(*calls, tc.wantCalls) {
				t.Errorf("ESI calls %v, want %v", *calls, tc.wantCalls)
			}
			if !slices.Equal(*opened, tc.wantOpened) {
				t.Errorf("opened clients for %v, want %v", *opened, tc.wantOpened)
			}
		})
	}
}

func TestCLI_SkinrCommandsNeedTheirInputs(t *testing.T) {
	for _, args := range [][]string{
		{"skinr", "get"},
		{"skinr", "licenses"},
		{"skinr", "component-licenses"},
		{"skinr", "posted-listings"},
	} {
		ops, calls, opened := areaOps(t)
		if _, stderr, code := exitOf(t, ops, args...); code != 2 {
			t.Errorf("%v: exit %d, stderr %q, want 2", args, code, stderr)
		}
		if len(*calls) != 0 || len(*opened) != 0 {
			t.Errorf("%v: made calls %v and opened %v, want none", args, *calls, *opened)
		}
	}
}

// echoIn has every kind of optional input the plan's ruling 6 is about: a
// pointer to a number, a pointer to a boolean, a list and plain scalars.
type echoIn struct {
	Name  string  `json:"name,omitempty" jsonschema:"a name"`
	Count int64   `json:"count,omitempty" jsonschema:"a count"`
	Cost  *int64  `json:"cost,omitempty" jsonschema:"a cost"`
	Read  *bool   `json:"read,omitempty" jsonschema:"a flag"`
	Ids   []int64 `json:"ids,omitempty" jsonschema:"some IDs"`
}

// The CLI builds the input from the flags the user set and nothing else, so
// an optional input left out reaches the operation absent, not as 0 or false,
// and one set to 0 or false reaches it as given. Plan 3c's ruling 6 relies on
// it for mail's approved cost and read flag and the fleet writes' IDs.
func TestCLI_UnsetFlagsAreAbsentFromTheInput(t *testing.T) {
	table := cli.Table{
		Commands: map[string]cli.Command{"echo_input": {Path: []string{"echo", "input"}}},
		Groups:   map[string]string{"echo": "echo the input"},
	}
	ops := []operation.Operation{operation.New("echo_input", "Echo the input it was given.", operation.Read,
		func(_ context.Context, in echoIn) (echoIn, error) { return in, nil })}
	for _, tc := range []struct{ args, want string }{
		{"echo input", `{}`},
		{"echo input --name x", `{"name":"x"}`},
		{"echo input --cost 0", `{"cost":0}`},
		{"echo input --cost 5", `{"cost":5}`},
		{"echo input --read=false", `{"read":false}`},
		{"echo input --read", `{"read":true}`},
		{"echo input --ids 1 --ids 2", `{"ids":[1,2]}`},
		{"echo input --name x --cost 0 --read=false", `{"cost":0,"name":"x","read":false}`},
	} {
		t.Run(tc.args, func(t *testing.T) {
			if got := throughCLI(t, table, ops, strings.Fields(tc.args)...); got != tc.want {
				t.Errorf("output %s, want %s", got, tc.want)
			}
		})
	}
}

// recordingMailESI answers the mail and calendar calls and records every call,
// with its arguments, in order.
type recordingMailESI struct{ calls []string }

func (r *recordingMailESI) record(call string, args ...any) {
	parts := make([]string, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case *int64:
			parts[i] = "nil"
			if v != nil {
				parts[i] = "&" + strconv.FormatInt(*v, 10)
			}
		case *bool:
			parts[i] = "nil"
			if v != nil {
				parts[i] = "&" + strconv.FormatBool(*v)
			}
		case *string:
			parts[i] = "nil"
			if v != nil {
				parts[i] = "&" + *v
			}
		default:
			parts[i] = fmt.Sprintf("%v", a)
		}
	}
	r.calls = append(r.calls, call+"("+strings.Join(parts, "|")+")")
}

func (r *recordingMailESI) CharacterMailHeaders(_ context.Context, labelIDs []int64, lastMailID int64) ([]esiapi.CharactersCharacterIdMailGetInner, error) {
	r.record("CharacterMailHeaders", labelIDs, lastMailID)
	return nil, nil
}

func (r *recordingMailESI) CharacterMailLabels(context.Context) (*esiapi.CharactersCharacterIdMailLabelsGet, error) {
	r.record("CharacterMailLabels")
	return &esiapi.CharactersCharacterIdMailLabelsGet{}, nil
}

func (r *recordingMailESI) CharacterMailLists(context.Context) ([]esiapi.CharactersCharacterIdMailListsGetInner, error) {
	r.record("CharacterMailLists")
	return nil, nil
}

func (r *recordingMailESI) CharacterMail(_ context.Context, mailID int64) (*esiapi.CharactersCharacterIdMailMailIdGet, error) {
	r.record("CharacterMail", mailID)
	return &esiapi.CharactersCharacterIdMailMailIdGet{}, nil
}

func (r *recordingMailESI) SendCharacterMail(_ context.Context, subject, body string, recipients []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner, approvedCost *int64) (int64, error) {
	r.record("SendCharacterMail", subject, body, recipients, approvedCost)
	return 789, nil
}

func (r *recordingMailESI) CreateCharacterMailLabel(_ context.Context, name string, color *string) (int64, error) {
	r.record("CreateCharacterMailLabel", name, color)
	return 42, nil
}

func (r *recordingMailESI) UpdateCharacterMail(_ context.Context, mailID int64, labels []int64, read *bool) error {
	r.record("UpdateCharacterMail", mailID, labels, read)
	return nil
}

func (r *recordingMailESI) DeleteCharacterMail(_ context.Context, mailID int64) error {
	r.record("DeleteCharacterMail", mailID)
	return nil
}

func (r *recordingMailESI) DeleteCharacterMailLabel(_ context.Context, labelID int64) error {
	r.record("DeleteCharacterMailLabel", labelID)
	return nil
}

func (r *recordingMailESI) CharacterCSPACost(_ context.Context, targets []int64) (float64, error) {
	r.record("CharacterCSPACost", targets)
	return 1, nil
}

func (r *recordingMailESI) CalendarEvents(context.Context) ([]esiapi.CharactersCharacterIdCalendarGetInner, error) {
	r.record("CalendarEvents")
	return nil, nil
}

func (r *recordingMailESI) CalendarEventDetail(_ context.Context, eventID int64) (*esiapi.CharactersCharacterIdCalendarEventIdGet, error) {
	r.record("CalendarEventDetail", eventID)
	return &esiapi.CharactersCharacterIdCalendarEventIdGet{}, nil
}

func (r *recordingMailESI) CalendarEventAttendees(_ context.Context, eventID int64) ([]esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner, error) {
	r.record("CalendarEventAttendees", eventID)
	return nil, nil
}

func (r *recordingMailESI) RespondToCalendarEvent(_ context.Context, eventID int64, response string) error {
	r.record("RespondToCalendarEvent", eventID, response)
	return nil
}

// mailOps builds the mail and calendar operations over r; opened records the
// characters whose client was built.
func mailOps(r *recordingMailESI, opened *[]int32) []operation.Operation {
	open := func(_ context.Context, id int32) (*recordingMailESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}
	return slices.Concat(mail.New(open, onePilot{}).Operations(), calendar.New(open, onePilot{}).Operations())
}

// Each write, through the CLI and through MCP over the same recording fake,
// answers the same JSON and makes the same ESI calls with the same arguments.
func TestCLIAndMCPMailAndCalendarWritesTheSame(t *testing.T) {
	const recipients = `[{"recipientId":90000002,"recipientType":"character"},{"recipientId":5,"recipientType":"mailing_list"}]`
	for _, tc := range []struct {
		name  string
		args  []string
		tool  string
		input map[string]any
		want  []string
	}{
		{"send, no approved cost", []string{"mail", "send", "--json", `{"characterId":7,"subject":"Hi","body":"Hello","recipients":` + recipients + `}`},
			"send_character_mail", map[string]any{"characterId": 7, "subject": "Hi", "body": "Hello", "recipients": []any{
				map[string]any{"recipientId": 90000002, "recipientType": "character"}, map[string]any{"recipientId": 5, "recipientType": "mailing_list"}}},
			[]string{"SendCharacterMail(Hi|Hello|[{90000002 character} {5 mailing_list}]|nil)"}},
		{"send, approved cost 0", []string{"mail", "send", "--json", `{"characterId":7,"subject":"Hi","body":"Hello","recipients":` + recipients + `,"approvedCost":0}`},
			"send_character_mail", map[string]any{"characterId": 7, "subject": "Hi", "body": "Hello", "approvedCost": 0, "recipients": []any{
				map[string]any{"recipientId": 90000002, "recipientType": "character"}, map[string]any{"recipientId": 5, "recipientType": "mailing_list"}}},
			[]string{"SendCharacterMail(Hi|Hello|[{90000002 character} {5 mailing_list}]|&0)"}},
		{"update, read false and labels", []string{"mail", "update", "--character", "7", "--mail", "123", "--read=false", "--labels", "1", "--labels", "2"},
			"update_character_mail", map[string]any{"characterId": 7, "mailId": 123, "read": false, "labels": []int64{1, 2}},
			[]string{"UpdateCharacterMail(123|[1 2]|&false)"}},
		{"update, labels only", []string{"mail", "update", "--character", "7", "--mail", "123", "--labels", "3"},
			"update_character_mail", map[string]any{"characterId": 7, "mailId": 123, "labels": []int64{3}},
			[]string{"UpdateCharacterMail(123|[3]|nil)"}},
		{"update, read only", []string{"mail", "update", "--character", "7", "--mail", "123", "--read"},
			"update_character_mail", map[string]any{"characterId": 7, "mailId": 123, "read": true},
			[]string{"UpdateCharacterMail(123|[]|&true)"}},
		{"update, nothing to change", []string{"mail", "update", "--character", "7", "--mail", "123"},
			"update_character_mail", map[string]any{"characterId": 7, "mailId": 123},
			[]string{"UpdateCharacterMail(123|[]|nil)"}},
		{"delete", []string{"mail", "delete", "--character", "7", "--mail", "123"},
			"delete_character_mail", map[string]any{"characterId": 7, "mailId": 123}, []string{"DeleteCharacterMail(123)"}},
		{"label create with color", []string{"mail", "label", "create", "--character", "7", "--name", "Important", "--color", "#ffffff"},
			"create_character_mail_label", map[string]any{"characterId": 7, "name": "Important", "color": "#ffffff"},
			[]string{"CreateCharacterMailLabel(Important|&#ffffff)"}},
		{"label create without color", []string{"mail", "label", "create", "--character", "7", "--name", "Important"},
			"create_character_mail_label", map[string]any{"characterId": 7, "name": "Important"},
			[]string{"CreateCharacterMailLabel(Important|nil)"}},
		{"label delete", []string{"mail", "label", "delete", "--character", "7", "--label", "55"},
			"delete_character_mail_label", map[string]any{"characterId": 7, "labelId": 55}, []string{"DeleteCharacterMailLabel(55)"}},
		{"calendar respond", []string{"calendar", "respond", "--character", "7", "--event", "456", "--response", "declined"},
			"respond_calendar_event", map[string]any{"characterId": 7, "eventId": 456, "response": "declined"},
			[]string{"RespondToCalendarEvent(456|declined)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingMailESI
			var openedCLI, openedMCP []int32
			fromCLI := throughCLI(t, cli.DefaultTable(), mailOps(&viaCLI, &openedCLI), tc.args...)
			fromMCP := throughMCP(t, mailOps(&viaMCP, &openedMCP), tc.tool, tc.input)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
			}
			if !slices.Equal(viaCLI.calls, tc.want) || !slices.Equal(viaMCP.calls, tc.want) {
				t.Errorf("ESI calls: CLI %v, MCP %v, want %v", viaCLI.calls, viaMCP.calls, tc.want)
			}
			if !slices.Equal(openedCLI, []int32{7}) || !slices.Equal(openedMCP, []int32{7}) {
				t.Errorf("clients opened: CLI %v, MCP %v, want character 7 once each", openedCLI, openedMCP)
			}
		})
	}
}

// The reads keep their paging: labels and the cursor reach ESI as given, and
// the next cursor is the lowest mail ID.
func TestCLI_MailListPassesLabelsAndCursor(t *testing.T) {
	var opened []int32
	r := &recordingMailESI{}
	got := throughCLI(t, cli.DefaultTable(), mailOps(r, &opened), "mail", "list", "--character", "7", "--label-ids", "1", "--label-ids", "2", "--last-mail", "300")
	if want := `{"characterId":7,"mail":[]}`; got != want {
		t.Errorf("output %s, want %s", got, want)
	}
	if want := []string{"CharacterMailHeaders([1 2]|300)"}; !slices.Equal(r.calls, want) {
		t.Errorf("ESI calls %v, want %v", r.calls, want)
	}
}

// An invalid calendar response is the caller's mistake: exit 2, a JSON error
// saying what it always said, and no client opened or ESI call made.
func TestCLI_CalendarRespondInvalidResponseIsExit2(t *testing.T) {
	var opened []int32
	r := &recordingMailESI{}
	stdout, stderr, code := exitOf(t, mailOps(r, &opened), "calendar", "respond", "--character", "7", "--event", "456", "--response", "maybe")
	if code != 2 || stdout != "" {
		t.Errorf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
	}
	lines := jsonLines(t, stderr)
	if want := `respond to calendar event: invalid response "maybe", must be one of accepted, declined, tentative`; len(lines) != 1 || lines[0]["error"] != want {
		t.Errorf("stderr = %q, want one error %q", stderr, want)
	}
	if len(opened) != 0 || len(r.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
	}
}

// Required inputs left out are usage errors before anything is opened or
// sent, for the writes and the reads alike.
func TestCLI_MailWritesNeedTheirRequiredInputs(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"mail", "send", "--character", "7", "--subject", "Hi", "--body", "Hello"}, "recipients"},
		{[]string{"mail", "delete", "--character", "7"}, "--mail"},
		{[]string{"mail", "update", "--character", "7"}, "--mail"},
		{[]string{"mail", "label", "create", "--character", "7"}, "--name"},
		{[]string{"mail", "label", "delete", "--character", "7"}, "--label"},
		{[]string{"calendar", "respond", "--character", "7", "--event", "456"}, "--response"},
		{[]string{"calendar", "respond", "--character", "7", "--response", "accepted"}, "--event"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingMailESI{}
			stdout, stderr, code := exitOf(t, mailOps(r, &opened), tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and %q named", code, stdout, stderr, tc.want)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// An unknown character fails every mail and calendar command with the
// character-not-found error, and no client is opened.
func TestCLI_MailAndCalendarUnknownCharacter(t *testing.T) {
	for _, args := range [][]string{
		{"calendar", "list"},
		{"calendar", "get", "--event", "1"},
		{"calendar", "attendees", "--event", "1"},
		{"calendar", "respond", "--event", "1", "--response", "accepted"},
		{"mail", "list"},
		{"mail", "get", "--mail", "1"},
		{"mail", "send", "--json", `{"characterId":999,"subject":"s","body":"b","recipients":[]}`},
		{"mail", "update", "--mail", "1"},
		{"mail", "delete", "--mail", "1"},
		{"mail", "label", "list"},
		{"mail", "label", "create", "--name", "n"},
		{"mail", "label", "delete", "--label", "1"},
		{"mail", "mailing-lists"},
		{"mail", "cspa-cost", "--target-character-ids", "1"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if args[len(args)-2] != "--json" {
				args = append(slices.Clone(args), "--character", "999")
			}
			var opened []int32
			r := &recordingMailESI{}
			stdout, stderr, code := exitOf(t, mailOps(r, &opened), args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "for character 999: "+character.ErrNotFound.Error()) {
				t.Errorf("exit %d stdout %q stderr %q, want 1, nothing and a character-not-found error", code, stdout, stderr)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// Help of the mail and calendar writes shows what they change on EVE's server
// and opens nothing: HOME is a file, so touching ~/.neat would fail. Texts
// that named another tool name its command, and none shows a placeholder.
func TestCLI_MailAndCalendarHelp(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"mail", "send"}, "This changes state on EVE's server."},
		{[]string{"mail", "send"}, "(see neat mail cspa-cost)"},
		{[]string{"mail", "send"}, "the only way to give recipients"},
		{[]string{"mail", "update"}, "This changes state on EVE's server."},
		{[]string{"mail", "delete"}, "This changes state on EVE's server."},
		{[]string{"mail", "label", "create"}, "This changes state on EVE's server."},
		{[]string{"mail", "label", "delete"}, "This changes state on EVE's server."},
		{[]string{"mail", "get"}, "from a neat mail list result"},
		{[]string{"calendar", "respond"}, "changes your RSVP status on EVE's server"},
		{[]string{"calendar", "get"}, "from neat calendar list"},
		{[]string{"calendar", "attendees"}, "from neat calendar list"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, append(slices.Clone(tc.args), "--help")...)
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Errorf("help lacks %q:\n%s", tc.want, stdout)
			}
			if strings.Contains(stdout, "{{") || strings.Contains(stdout, "confirm") {
				t.Errorf("help shows a placeholder or mentions a confirmation:\n%s", stdout)
			}
		})
	}
}

// The mail and calendar writes keep the MCP texts and the Write kind they had
// as tools, and the reads stay reads.
func TestMCP_MailAndCalendarDescriptionsAndKinds(t *testing.T) {
	var opened []int32
	write := map[string]string{
		"send_character_mail":         "Send a new mail as a logged-in EVE Online character. This changes state on EVE's server.",
		"create_character_mail_label": "Create a new mail label for a logged-in EVE Online character. This changes state on EVE's server.",
		"update_character_mail":       "Update the read status and/or labels of one of a logged-in EVE Online character's mails. This changes state on EVE's server.",
		"delete_character_mail":       "Delete one of a logged-in EVE Online character's mails. This changes state on EVE's server.",
		"delete_character_mail_label": "Delete one of a logged-in EVE Online character's mail labels. This changes state on EVE's server.",
		"respond_calendar_event":      "Respond to a calendar event invite (accepted/declined/tentative) — this changes your RSVP status on EVE's server.",
	}
	reads := map[string]bool{"list_character_mail": true, "get_character_mail": true, "get_character_mail_labels": true,
		"list_character_mail_lists": true, "get_character_cspa_cost": true, "list_calendar_events": true,
		"get_calendar_event": true, "list_calendar_event_attendees": true}
	for _, op := range mailOps(&recordingMailESI{}, &opened) {
		if text, ok := write[op.Name]; ok {
			if op.Description != text || op.Kind != operation.Write {
				t.Errorf("%s: description %q kind %v, want %q and Write", op.Name, op.Description, op.Kind, text)
			}
			delete(write, op.Name)
			continue
		}
		if !reads[op.Name] || op.Kind != operation.Read {
			t.Errorf("%s: kind %v, want a known read", op.Name, op.Kind)
		}
		delete(reads, op.Name)
	}
	for name := range write {
		t.Errorf("no operation %s", name)
	}
	for name := range reads {
		t.Errorf("no operation %s", name)
	}
}

// recordingGameESI answers the in-game user interface calls and records every
// call, with its arguments, in order.
type recordingGameESI struct{ calls []string }

func int64Arg(p *int64) string {
	if p == nil {
		return "nil"
	}
	return "&" + strconv.FormatInt(*p, 10)
}

func (r *recordingGameESI) SetAutopilotWaypoint(_ context.Context, destinationID int64, addToBeginning, clearOtherWaypoints bool) error {
	r.calls = append(r.calls, fmt.Sprintf("SetAutopilotWaypoint(%d|%v|%v)", destinationID, addToBeginning, clearOtherWaypoints))
	return nil
}

func (r *recordingGameESI) OpenContractWindow(_ context.Context, contractID int64) error {
	r.calls = append(r.calls, fmt.Sprintf("OpenContractWindow(%d)", contractID))
	return nil
}

func (r *recordingGameESI) OpenInformationWindow(_ context.Context, targetID int64) error {
	r.calls = append(r.calls, fmt.Sprintf("OpenInformationWindow(%d)", targetID))
	return nil
}

func (r *recordingGameESI) OpenMarketDetailsWindow(_ context.Context, typeID int64) error {
	r.calls = append(r.calls, fmt.Sprintf("OpenMarketDetailsWindow(%d)", typeID))
	return nil
}

func (r *recordingGameESI) OpenNewMailWindow(_ context.Context, recipients []int64, subject, body string, toCorpOrAllianceID, toMailingListID *int64) error {
	r.calls = append(r.calls, fmt.Sprintf("OpenNewMailWindow(%v|%s|%s|%s|%s)", recipients, subject, body, int64Arg(toCorpOrAllianceID), int64Arg(toMailingListID)))
	return nil
}

// gameOps builds the game operations over r; opened records the characters
// whose client was built.
func gameOps(r *recordingGameESI, opened *[]int32) []operation.Operation {
	return game.New(func(_ context.Context, id int32) (*recordingGameESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}, onePilot{}).Operations()
}

// Each game write, through the CLI and through MCP over the same recording
// fake, answers the same JSON and makes the same ESI calls.
func TestCLIAndMCPGameWritesTheSame(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		tool  string
		input map[string]any
		want  string
	}{
		{"contract", []string{"game", "open", "contract", "--character", "7", "--contract", "5001"},
			"open_contract_window", map[string]any{"characterId": 7, "contractId": 5001}, "OpenContractWindow(5001)"},
		{"information", []string{"game", "open", "information", "--character", "7", "--target", "98000001"},
			"open_information_window", map[string]any{"characterId": 7, "targetId": 98000001}, "OpenInformationWindow(98000001)"},
		{"market details", []string{"game", "open", "market-details", "--character", "7", "--type", "587"},
			"open_market_details_window", map[string]any{"characterId": 7, "typeId": 587}, "OpenMarketDetailsWindow(587)"},
		{"new mail, corporation", []string{"game", "open", "new-mail", "--json", `{"characterId":7,"recipients":[12345],"subject":"S","body":"B","toCorpOrAllianceId":1000035}`},
			"open_new_mail_window", map[string]any{"characterId": 7, "recipients": []int64{12345}, "subject": "S", "body": "B", "toCorpOrAllianceId": 1000035},
			"OpenNewMailWindow([12345]|S|B|&1000035|nil)"},
		{"new mail, mailing list", []string{"game", "open", "new-mail", "--character", "7", "--subject", "S", "--body", "B", "--to-mailing-list", "2", "--recipients", "12345"},
			"open_new_mail_window", map[string]any{"characterId": 7, "recipients": []int64{12345}, "subject": "S", "body": "B", "toMailingListId": 2},
			"OpenNewMailWindow([12345]|S|B|nil|&2)"},
		{"new mail, neither group", []string{"game", "open", "new-mail", "--json", `{"characterId":7,"recipients":[12345],"subject":"S","body":"B"}`},
			"open_new_mail_window", map[string]any{"characterId": 7, "recipients": []int64{12345}, "subject": "S", "body": "B"},
			"OpenNewMailWindow([12345]|S|B|nil|nil)"},
		{"waypoint, true and false", []string{"game", "waypoint", "--character", "7", "--destination", "30000142", "--add-to-beginning", "--clear-other-waypoints=false"},
			"set_autopilot_waypoint", map[string]any{"characterId": 7, "destinationId": 30000142, "addToBeginning": true, "clearOtherWaypoints": false},
			"SetAutopilotWaypoint(30000142|true|false)"},
		{"waypoint, false and true", []string{"game", "waypoint", "--character", "7", "--destination", "30000142", "--add-to-beginning=false", "--clear-other-waypoints"},
			"set_autopilot_waypoint", map[string]any{"characterId": 7, "destinationId": 30000142, "addToBeginning": false, "clearOtherWaypoints": true},
			"SetAutopilotWaypoint(30000142|false|true)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingGameESI
			var openedCLI, openedMCP []int32
			fromCLI := throughCLI(t, cli.DefaultTable(), gameOps(&viaCLI, &openedCLI), tc.args...)
			fromMCP := throughMCP(t, gameOps(&viaMCP, &openedMCP), tc.tool, tc.input)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
			}
			want := []string{tc.want}
			if !slices.Equal(viaCLI.calls, want) || !slices.Equal(viaMCP.calls, want) {
				t.Errorf("ESI calls: CLI %v, MCP %v, want %v", viaCLI.calls, viaMCP.calls, want)
			}
			if !slices.Equal(openedCLI, []int32{7}) || !slices.Equal(openedMCP, []int32{7}) {
				t.Errorf("clients opened: CLI %v, MCP %v, want character 7 once each", openedCLI, openedMCP)
			}
		})
	}
}

// The waypoint schema requires both booleans, so leaving either flag out is a
// usage error before anything is opened or sent.
func TestCLI_WaypointNeedsBothBooleans(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"game", "waypoint", "--character", "7", "--destination", "1", "--clear-other-waypoints"}, "--add-to-beginning"},
		{[]string{"game", "waypoint", "--character", "7", "--destination", "1", "--add-to-beginning"}, "--clear-other-waypoints"},
		{[]string{"game", "waypoint", "--character", "7", "--destination", "1"}, "--add-to-beginning"},
		{[]string{"game", "waypoint", "--character", "7", "--add-to-beginning", "--clear-other-waypoints"}, "--destination"},
		{[]string{"game", "open", "contract", "--character", "7"}, "--contract"},
		{[]string{"game", "open", "information", "--character", "7"}, "--target"},
		{[]string{"game", "open", "market-details", "--character", "7"}, "--type"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingGameESI{}
			stdout, stderr, code := exitOf(t, gameOps(r, &opened), tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and %q named", code, stdout, stderr, tc.want)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// Giving both mailing groups to new-mail exits 2 with the flags' names; MCP
// keeps the field names it always used. No client is opened and nothing is sent.
func TestGameNewMail_BothMailingGroupsIsBadInput(t *testing.T) {
	var opened []int32
	r := &recordingGameESI{}
	stdout, stderr, code := exitOf(t, gameOps(r, &opened), "game", "open", "new-mail", "--character", "7", "--subject", "S", "--body", "B",
		"--to-corp-or-alliance", "1000035", "--to-mailing-list", "2", "--recipients", "1")
	if code != 2 || stdout != "" {
		t.Fatalf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
	}
	lines := jsonLines(t, stderr)
	const want = "open new mail window: --to-corp-or-alliance and --to-mailing-list are mutually exclusive, set at most one"
	if len(lines) != 1 || lines[0]["error"] != want {
		t.Errorf("stderr = %q, want one error %q", stderr, want)
	}
	if len(opened) != 0 || len(r.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
	}

	var mcpOpened []int32
	mcpR := &recordingGameESI{}
	text := mcpErrorText(t, gameOps(mcpR, &mcpOpened), "open_new_mail_window", map[string]any{
		"characterId": 7, "recipients": []int64{1}, "subject": "S", "body": "B", "toCorpOrAllianceId": 1000035, "toMailingListId": 2})
	const wantMCP = "open new mail window: toCorpOrAllianceId and toMailingListId are mutually exclusive, set at most one"
	if text != wantMCP {
		t.Errorf("MCP error text = %q, want %q", text, wantMCP)
	}
	if len(mcpOpened) != 0 || len(mcpR.calls) != 0 {
		t.Errorf("MCP opened %v and called %v, want nothing", mcpOpened, mcpR.calls)
	}
}

// mcpErrorText calls tool on a server holding ops and returns the text of its
// error result.
func mcpErrorText(t *testing.T, ops []operation.Operation, tool string, args map[string]any) string {
	t.Helper()
	ctx := context.Background()
	s := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "neat", Version: "test"}, nil)
	mcp.Register(s, ops)
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	cs, err := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() {
		if err := cs.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
		waitServer(t, ss)
	})
	res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", tool, err)
	}
	if !res.IsError || len(res.Content) != 1 {
		t.Fatalf("CallTool %s result = %+v, want one error content", tool, res)
	}
	text, ok := res.Content[0].(*mcpsdk.TextContent)
	if !ok {
		t.Fatalf("%s: content is %T, want *TextContent", tool, res.Content[0])
	}
	return text.Text
}

// An unknown character fails every game command with the character-not-found
// error (exit 1), and no client is opened.
func TestCLI_GameUnknownCharacter(t *testing.T) {
	for _, args := range [][]string{
		{"game", "waypoint", "--destination", "1", "--add-to-beginning=false", "--clear-other-waypoints=false"},
		{"game", "open", "contract", "--contract", "1"},
		{"game", "open", "information", "--target", "1"},
		{"game", "open", "market-details", "--type", "1"},
		{"game", "open", "new-mail", "--subject", "s", "--body", "b", "--recipients", "1"},
	} {
		t.Run(strings.Join(args[:min(3, len(args))], " "), func(t *testing.T) {
			args = append(slices.Clone(args), "--character", "999")
			var opened []int32
			r := &recordingGameESI{}
			stdout, stderr, code := exitOf(t, gameOps(r, &opened), args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "for character 999: "+character.ErrNotFound.Error()) {
				t.Errorf("exit %d stdout %q stderr %q, want 1, nothing and a character-not-found error", code, stdout, stderr)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// Help of the game commands says they change state on EVE's server, opens
// nothing (HOME is a file, so touching ~/.neat would fail) and shows no
// placeholder.
func TestCLI_GameHelp(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"game", "waypoint"}, "this changes the character's active autopilot route"},
		{[]string{"game", "open", "contract"}, "this changes what's displayed on the character's screen"},
		{[]string{"game", "open", "information"}, "this changes what's displayed on the character's screen"},
		{[]string{"game", "open", "market-details"}, "this changes what's displayed on the character's screen"},
		{[]string{"game", "open", "new-mail"}, "--to-mailing-list"},
		{[]string{"game", "open"}, "new-mail"},
		{[]string{"game"}, "waypoint"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, append(slices.Clone(tc.args), "--help")...)
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Errorf("help lacks %q:\n%s", tc.want, stdout)
			}
			if strings.Contains(stdout, "{{") {
				t.Errorf("help shows a placeholder:\n%s", stdout)
			}
		})
	}
}

// The game operations are all writes.
func TestMCP_GameOperationsAreWrites(t *testing.T) {
	var opened []int32
	ops := gameOps(&recordingGameESI{}, &opened)
	if len(ops) != 5 {
		t.Fatalf("%d game operations, want 5", len(ops))
	}
	for _, op := range ops {
		if op.Kind != operation.Write {
			t.Errorf("%s: kind %v, want Write", op.Name, op.Kind)
		}
	}
}

// recordingFleetESI answers the fleet calls and records every call, with its
// arguments, in order (through recordingMailESI's recorder); err, when set, is
// every call's failure.
type recordingFleetESI struct {
	recordingMailESI
	err error
}

func (r *recordingFleetESI) CharacterFleet(context.Context) (*esiapi.CharactersCharacterIdFleetGet, error) {
	r.record("CharacterFleet")
	return &esiapi.CharactersCharacterIdFleetGet{FleetId: 1000, FleetBossId: 100, Role: "fleet_commander", SquadId: 10, WingId: 20}, r.err
}

func (r *recordingFleetESI) FleetInfo(_ context.Context, fleetID int64) (*esiapi.FleetsFleetIdGet, error) {
	r.record("FleetInfo", fleetID)
	return &esiapi.FleetsFleetIdGet{IsFreeMove: true, Motd: "Form up"}, r.err
}

func (r *recordingFleetESI) UpdateFleet(_ context.Context, fleetID int64, isFreeMove *bool, motd *string) error {
	r.record("UpdateFleet", fleetID, isFreeMove, motd)
	return r.err
}

func (r *recordingFleetESI) FleetMembers(_ context.Context, fleetID int64) ([]esiapi.FleetsFleetIdMembersGetInner, error) {
	r.record("FleetMembers", fleetID)
	station := int64(60003760)
	return []esiapi.FleetsFleetIdMembersGetInner{
		{CharacterId: 100, Role: "squad_member", ShipTypeId: 587, SolarSystemId: 30000142, StationId: &station},
		{CharacterId: 101, Role: "fleet_commander", ShipTypeId: 999, SolarSystemId: 30000999},
	}, r.err
}

func (r *recordingFleetESI) InviteFleetMember(_ context.Context, fleetID, characterID int64, role string, wingID, squadID *int64) error {
	r.record("InviteFleetMember", fleetID, characterID, role, wingID, squadID)
	return r.err
}

func (r *recordingFleetESI) MoveFleetMember(_ context.Context, fleetID, memberID int64, role string, wingID, squadID *int64) error {
	r.record("MoveFleetMember", fleetID, memberID, role, wingID, squadID)
	return r.err
}

func (r *recordingFleetESI) KickFleetMember(_ context.Context, fleetID, memberID int64) error {
	r.record("KickFleetMember", fleetID, memberID)
	return r.err
}

func (r *recordingFleetESI) FleetWings(_ context.Context, fleetID int64) ([]esiapi.FleetsFleetIdWingsGetInner, error) {
	r.record("FleetWings", fleetID)
	return []esiapi.FleetsFleetIdWingsGetInner{
		{Id: 20, Name: "Wing One", Squads: []esiapi.FleetsFleetIdWingsGetInnerSquadsInner{{Id: 10, Name: "Squad One"}, {Id: 11, Name: "Squad Two"}}},
		{Id: 21, Name: "Wing Two"},
	}, r.err
}

func (r *recordingFleetESI) CreateFleetWing(_ context.Context, fleetID int64) (int64, error) {
	r.record("CreateFleetWing", fleetID)
	return 20, r.err
}

func (r *recordingFleetESI) RenameFleetWing(_ context.Context, fleetID, wingID int64, name string) error {
	r.record("RenameFleetWing", fleetID, wingID, name)
	return r.err
}

func (r *recordingFleetESI) DeleteFleetWing(_ context.Context, fleetID, wingID int64) error {
	r.record("DeleteFleetWing", fleetID, wingID)
	return r.err
}

func (r *recordingFleetESI) CreateFleetSquad(_ context.Context, fleetID, wingID int64) (int64, error) {
	r.record("CreateFleetSquad", fleetID, wingID)
	return 10, r.err
}

func (r *recordingFleetESI) RenameFleetSquad(_ context.Context, fleetID, squadID int64, name string) error {
	r.record("RenameFleetSquad", fleetID, squadID, name)
	return r.err
}

func (r *recordingFleetESI) DeleteFleetSquad(_ context.Context, fleetID, squadID int64) error {
	r.record("DeleteFleetSquad", fleetID, squadID)
	return r.err
}

// fleetPlaces names one ship, system and station; every other ID is a miss.
type fleetPlaces struct{}

func (fleetPlaces) TypeNames(context.Context, []int64) map[int64]string {
	return map[int64]string{587: "Rifter"}
}

func (fleetPlaces) SystemNames(context.Context, []int64) map[int64]string {
	return map[int64]string{30000142: "Jita"}
}

func (fleetPlaces) StationNames(context.Context, []int64) map[int64]string {
	return map[int64]string{60003760: "Jita IV - Moon 4"}
}

// fleetOps builds the fleet operations over r; opened records the characters
// whose client was built.
func fleetOps(r *recordingFleetESI, opened *[]int32) []operation.Operation {
	return fleet.New(func(_ context.Context, id int32) (*recordingFleetESI, error) {
		*opened = append(*opened, id)
		return r, nil
	}, onePilot{}, fleetPlaces{}, fleetPlaces{}).Operations()
}

// Each fleet operation, through the CLI and through MCP over the same
// recording fake, answers the same JSON and makes the same ESI calls with the
// same arguments. Settings and IDs left out reach ESI absent, never as zero.
func TestCLIAndMCPFleetTheSame(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		tool  string
		input map[string]any
		want  []string
	}{
		{"get, character alone", []string{"fleet", "get", "--character", "7"},
			"get_character_fleet", map[string]any{"characterId": 7}, []string{"CharacterFleet()"}},
		{"get, fleet with its acting character", []string{"fleet", "get", "--fleet", "1000", "--character", "7"},
			"get_fleet", map[string]any{"characterId": 7, "fleetId": 1000}, []string{"FleetInfo(1000)"}},
		{"update, only motd", []string{"fleet", "update", "--character", "7", "--fleet", "1000", "--motd", "Hi"},
			"update_fleet", map[string]any{"characterId": 7, "fleetId": 1000, "motd": "Hi"}, []string{"UpdateFleet(1000|nil|&Hi)"}},
		{"update, only free move", []string{"fleet", "update", "--character", "7", "--fleet", "1000", "--is-free-move"},
			"update_fleet", map[string]any{"characterId": 7, "fleetId": 1000, "isFreeMove": true}, []string{"UpdateFleet(1000|&true|nil)"}},
		{"update, free move off", []string{"fleet", "update", "--character", "7", "--fleet", "1000", "--is-free-move=false"},
			"update_fleet", map[string]any{"characterId": 7, "fleetId": 1000, "isFreeMove": false}, []string{"UpdateFleet(1000|&false|nil)"}},
		{"update, both", []string{"fleet", "update", "--character", "7", "--fleet", "1000", "--is-free-move=false", "--motd", "Hi"},
			"update_fleet", map[string]any{"characterId": 7, "fleetId": 1000, "isFreeMove": false, "motd": "Hi"}, []string{"UpdateFleet(1000|&false|&Hi)"}},
		{"member list", []string{"fleet", "member", "list", "--character", "7", "--fleet", "1000"},
			"list_fleet_members", map[string]any{"characterId": 7, "fleetId": 1000}, []string{"FleetMembers(1000)"}},
		{"member add, fleet commander without wing or squad", []string{"fleet", "member", "add", "--character", "7", "--fleet", "1000", "--invite-character", "200", "--role", "fleet_commander"},
			"invite_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "inviteCharacterId": 200, "role": "fleet_commander"},
			[]string{"InviteFleetMember(1000|200|fleet_commander|nil|nil)"}},
		{"member add, wing commander", []string{"fleet", "member", "add", "--character", "7", "--fleet", "1000", "--invite-character", "200", "--role", "wing_commander", "--wing", "20"},
			"invite_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "inviteCharacterId": 200, "role": "wing_commander", "wingId": 20},
			[]string{"InviteFleetMember(1000|200|wing_commander|&20|nil)"}},
		{"member add, squad commander", []string{"fleet", "member", "add", "--character", "7", "--fleet", "1000", "--invite-character", "200", "--role", "squad_commander", "--wing", "20", "--squad", "10"},
			"invite_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "inviteCharacterId": 200, "role": "squad_commander", "wingId": 20, "squadId": 10},
			[]string{"InviteFleetMember(1000|200|squad_commander|&20|&10)"}},
		{"member add, squad member", []string{"fleet", "member", "add", "--character", "7", "--fleet", "1000", "--invite-character", "200", "--role", "squad_member", "--wing", "20", "--squad", "10"},
			"invite_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "inviteCharacterId": 200, "role": "squad_member", "wingId": 20, "squadId": 10},
			[]string{"InviteFleetMember(1000|200|squad_member|&20|&10)"}},
		{"member remove", []string{"fleet", "member", "remove", "--character", "7", "--fleet", "1000", "--member", "200"},
			"kick_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "memberId": 200}, []string{"KickFleetMember(1000|200)"}},
		{"member update, fleet commander", []string{"fleet", "member", "update", "--character", "7", "--fleet", "1000", "--member", "200", "--role", "fleet_commander"},
			"move_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "memberId": 200, "role": "fleet_commander"},
			[]string{"MoveFleetMember(1000|200|fleet_commander|nil|nil)"}},
		{"member update, wing commander", []string{"fleet", "member", "update", "--character", "7", "--fleet", "1000", "--member", "200", "--role", "wing_commander", "--wing", "20"},
			"move_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "memberId": 200, "role": "wing_commander", "wingId": 20},
			[]string{"MoveFleetMember(1000|200|wing_commander|&20|nil)"}},
		{"member update, squad commander", []string{"fleet", "member", "update", "--character", "7", "--fleet", "1000", "--member", "200", "--role", "squad_commander", "--wing", "20", "--squad", "10"},
			"move_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "memberId": 200, "role": "squad_commander", "wingId": 20, "squadId": 10},
			[]string{"MoveFleetMember(1000|200|squad_commander|&20|&10)"}},
		{"member update, squad member without squad", []string{"fleet", "member", "update", "--character", "7", "--fleet", "1000", "--member", "200", "--role", "squad_member", "--wing", "20"},
			"move_fleet_member", map[string]any{"characterId": 7, "fleetId": 1000, "memberId": 200, "role": "squad_member", "wingId": 20},
			[]string{"MoveFleetMember(1000|200|squad_member|&20|nil)"}},
		{"wing list", []string{"fleet", "wing", "list", "--character", "7", "--fleet", "1000"},
			"list_fleet_wings", map[string]any{"characterId": 7, "fleetId": 1000}, []string{"FleetWings(1000)"}},
		{"wing create", []string{"fleet", "wing", "create", "--character", "7", "--fleet", "1000"},
			"create_fleet_wing", map[string]any{"characterId": 7, "fleetId": 1000}, []string{"CreateFleetWing(1000)"}},
		{"wing update", []string{"fleet", "wing", "update", "--character", "7", "--fleet", "1000", "--wing", "20", "--name", "Interceptor Wing"},
			"rename_fleet_wing", map[string]any{"characterId": 7, "fleetId": 1000, "wingId": 20, "name": "Interceptor Wing"},
			[]string{"RenameFleetWing(1000|20|Interceptor Wing)"}},
		{"wing delete", []string{"fleet", "wing", "delete", "--character", "7", "--fleet", "1000", "--wing", "20"},
			"delete_fleet_wing", map[string]any{"characterId": 7, "fleetId": 1000, "wingId": 20}, []string{"DeleteFleetWing(1000|20)"}},
		{"squad create", []string{"fleet", "squad", "create", "--character", "7", "--fleet", "1000", "--wing", "20"},
			"create_fleet_squad", map[string]any{"characterId": 7, "fleetId": 1000, "wingId": 20}, []string{"CreateFleetSquad(1000|20)"}},
		{"squad update", []string{"fleet", "squad", "update", "--character", "7", "--fleet", "1000", "--squad", "10", "--name", "Alpha Squad"},
			"rename_fleet_squad", map[string]any{"characterId": 7, "fleetId": 1000, "squadId": 10, "name": "Alpha Squad"},
			[]string{"RenameFleetSquad(1000|10|Alpha Squad)"}},
		{"squad delete", []string{"fleet", "squad", "delete", "--character", "7", "--fleet", "1000", "--squad", "10"},
			"delete_fleet_squad", map[string]any{"characterId": 7, "fleetId": 1000, "squadId": 10}, []string{"DeleteFleetSquad(1000|10)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var viaCLI, viaMCP recordingFleetESI
			var openedCLI, openedMCP []int32
			fromCLI := throughCLI(t, cli.DefaultTable(), fleetOps(&viaCLI, &openedCLI), tc.args...)
			fromMCP := throughMCP(t, fleetOps(&viaMCP, &openedMCP), tc.tool, tc.input)
			if fromCLI != fromMCP {
				t.Errorf("CLI JSON %s differs from MCP JSON %s", fromCLI, fromMCP)
			}
			if !slices.Equal(viaCLI.calls, tc.want) || !slices.Equal(viaMCP.calls, tc.want) {
				t.Errorf("ESI calls: CLI %v, MCP %v, want %v", viaCLI.calls, viaMCP.calls, tc.want)
			}
			if !slices.Equal(openedCLI, []int32{7}) || !slices.Equal(openedMCP, []int32{7}) {
				t.Errorf("clients opened: CLI %v, MCP %v, want character 7 once each", openedCLI, openedMCP)
			}
		})
	}
}

// The outputs of the fleet reads, in full: which variant answered, and the
// members' names with a miss left out.
func TestCLI_FleetReadsPrintTheirOutput(t *testing.T) {
	for _, tc := range []struct{ args, want string }{
		{"fleet get --character 7", `{"characterId":7,"fleetBossId":100,"fleetId":1000,"role":"fleet_commander","squadId":10,"wingId":20}`},
		{"fleet get --fleet 1000 --character 7", `{"characterId":7,"fleetId":1000,"isFreeMove":true,"isRegistered":false,"isVoiceEnabled":false,"motd":"Form up"}`},
		{"fleet member list --character 7 --fleet 1000", `{"characterId":7,"fleetId":1000,"members":[` +
			`{"characterId":100,"joinTime":"0001-01-01T00:00:00Z","role":"squad_member","roleName":"","shipTypeId":587,"shipTypeName":"Rifter","solarSystemId":30000142,"solarSystemName":"Jita","squadId":0,"stationId":60003760,"stationName":"Jita IV - Moon 4","takesFleetWarp":false,"wingId":0},` +
			`{"characterId":101,"joinTime":"0001-01-01T00:00:00Z","role":"fleet_commander","roleName":"","shipTypeId":999,"solarSystemId":30000999,"squadId":0,"takesFleetWarp":false,"wingId":0}]}`},
		{"fleet wing list --character 7 --fleet 1000", `{"characterId":7,"fleetId":1000,"wings":[` +
			`{"name":"Wing One","squads":[{"name":"Squad One","squadId":10},{"name":"Squad Two","squadId":11}],"wingId":20},` +
			`{"name":"Wing Two","squads":[],"wingId":21}]}`},
		{"fleet wing create --character 7 --fleet 1000", `{"characterId":7,"fleetId":1000,"wingId":20}`},
		{"fleet wing update --character 7 --fleet 1000 --wing 20 --name Interceptor", `{"characterId":7,"fleetId":1000,"name":"Interceptor","wingId":20}`},
		{"fleet wing delete --character 7 --fleet 1000 --wing 20", `{"characterId":7,"fleetId":1000,"wingId":20}`},
		{"fleet squad create --character 7 --fleet 1000 --wing 20", `{"characterId":7,"fleetId":1000,"squadId":10,"wingId":20}`},
		{"fleet squad update --character 7 --fleet 1000 --squad 10 --name Alpha", `{"characterId":7,"fleetId":1000,"name":"Alpha","squadId":10}`},
		{"fleet squad delete --character 7 --fleet 1000 --squad 10", `{"characterId":7,"fleetId":1000,"squadId":10}`},
		{"fleet update --character 7 --fleet 1000 --motd Hi", `{"characterId":7,"fleetId":1000,"motd":"Hi"}`},
		{"fleet member add --character 7 --fleet 1000 --invite-character 200 --role fleet_commander", `{"characterId":7,"fleetId":1000,"inviteCharacterId":200,"role":"fleet_commander"}`},
		{"fleet member remove --character 7 --fleet 1000 --member 200", `{"characterId":7,"fleetId":1000,"memberId":200}`},
		{"fleet member update --character 7 --fleet 1000 --member 200 --role squad_member --wing 20 --squad 10", `{"characterId":7,"fleetId":1000,"memberId":200,"role":"squad_member"}`},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var opened []int32
			if got := throughCLI(t, cli.DefaultTable(), fleetOps(&recordingFleetESI{}, &opened), strings.Fields(tc.args)...); got != tc.want {
				t.Errorf("output\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}

// --fleet names the fleet's settings and needs the character acting in it: on
// its own it is a usage error, and so is neither flag. Nothing is opened.
func TestCLI_FleetGetNeedsACharacter(t *testing.T) {
	for _, args := range [][]string{{"fleet", "get", "--fleet", "1000"}, {"fleet", "get"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingFleetESI{}
			stdout, stderr, code := exitOf(t, fleetOps(r, &opened), args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, "--character") {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and --character named", code, stdout, stderr)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// An invalid role is the caller's mistake: exit 2, a JSON error saying what it
// always said, and no client opened or ESI call made.
func TestCLI_FleetInvalidRoleIsExit2(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"fleet", "member", "add", "--character", "7", "--fleet", "1000", "--invite-character", "200", "--role", "boss"},
			`invite fleet member: invalid role "boss", must be one of fleet_commander, wing_commander, squad_commander, squad_member`},
		{[]string{"fleet", "member", "update", "--character", "7", "--fleet", "1000", "--member", "200", "--role", "boss"},
			`move fleet member: invalid role "boss", must be one of fleet_commander, wing_commander, squad_commander, squad_member`},
	} {
		t.Run(tc.args[2], func(t *testing.T) {
			var opened []int32
			r := &recordingFleetESI{}
			stdout, stderr, code := exitOf(t, fleetOps(r, &opened), tc.args...)
			if code != 2 || stdout != "" {
				t.Errorf("exit %d stdout %q, want 2 and nothing (stderr %q)", code, stdout, stderr)
			}
			if lines := jsonLines(t, stderr); len(lines) != 1 || lines[0]["error"] != tc.want {
				t.Errorf("stderr = %q, want one error %q", stderr, tc.want)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// Required inputs left out are usage errors before anything is opened or sent.
func TestCLI_FleetCommandsNeedTheirRequiredInputs(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"fleet", "update", "--character", "7"}, "--fleet"},
		{[]string{"fleet", "member", "list", "--character", "7"}, "--fleet"},
		{[]string{"fleet", "member", "add", "--character", "7", "--fleet", "1", "--role", "squad_member"}, "--invite-character"},
		{[]string{"fleet", "member", "add", "--character", "7", "--fleet", "1", "--invite-character", "2"}, "--role"},
		{[]string{"fleet", "member", "remove", "--character", "7", "--fleet", "1"}, "--member"},
		{[]string{"fleet", "member", "update", "--character", "7", "--fleet", "1", "--role", "squad_member"}, "--member"},
		{[]string{"fleet", "member", "update", "--character", "7", "--fleet", "1", "--member", "2"}, "--role"},
		{[]string{"fleet", "wing", "list", "--character", "7"}, "--fleet"},
		{[]string{"fleet", "wing", "create", "--character", "7"}, "--fleet"},
		{[]string{"fleet", "wing", "update", "--character", "7", "--fleet", "1", "--name", "X"}, "--wing"},
		{[]string{"fleet", "wing", "update", "--character", "7", "--fleet", "1", "--wing", "2"}, "--name"},
		{[]string{"fleet", "wing", "delete", "--character", "7", "--fleet", "1"}, "--wing"},
		{[]string{"fleet", "squad", "create", "--character", "7", "--fleet", "1"}, "--wing"},
		{[]string{"fleet", "squad", "update", "--character", "7", "--fleet", "1", "--name", "X"}, "--squad"},
		{[]string{"fleet", "squad", "update", "--character", "7", "--fleet", "1", "--squad", "2"}, "--name"},
		{[]string{"fleet", "squad", "delete", "--character", "7", "--fleet", "1"}, "--squad"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingFleetESI{}
			stdout, stderr, code := exitOf(t, fleetOps(r, &opened), tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Errorf("exit %d stdout %q stderr %q, want 2, nothing and %q named", code, stdout, stderr, tc.want)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// An unknown character fails every fleet command with the character-not-found
// error, and no client is opened.
func TestCLI_FleetUnknownCharacter(t *testing.T) {
	for _, args := range [][]string{
		{"fleet", "get"},
		{"fleet", "get", "--fleet", "1"},
		{"fleet", "update", "--fleet", "1"},
		{"fleet", "member", "list", "--fleet", "1"},
		{"fleet", "member", "add", "--fleet", "1", "--invite-character", "2", "--role", "squad_member"},
		{"fleet", "member", "remove", "--fleet", "1", "--member", "2"},
		{"fleet", "member", "update", "--fleet", "1", "--member", "2", "--role", "squad_member"},
		{"fleet", "wing", "list", "--fleet", "1"},
		{"fleet", "wing", "create", "--fleet", "1"},
		{"fleet", "wing", "update", "--fleet", "1", "--wing", "2", "--name", "X"},
		{"fleet", "wing", "delete", "--fleet", "1", "--wing", "2"},
		{"fleet", "squad", "create", "--fleet", "1", "--wing", "2"},
		{"fleet", "squad", "update", "--fleet", "1", "--squad", "2", "--name", "X"},
		{"fleet", "squad", "delete", "--fleet", "1", "--squad", "2"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var opened []int32
			r := &recordingFleetESI{}
			stdout, stderr, code := exitOf(t, fleetOps(r, &opened), append(slices.Clone(args), "--character", "999")...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "for character 999: "+character.ErrNotFound.Error()) {
				t.Errorf("exit %d stdout %q stderr %q, want 1, nothing and a character-not-found error", code, stdout, stderr)
			}
			if len(opened) != 0 || len(r.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, r.calls)
			}
		})
	}
}

// ESI refusing a fleet command (a 403 for a character that isn't the fleet's
// boss) is an ordinary failure: exit 1 with ESI's words, nothing on stdout.
func TestCLI_FleetESIRefusalIsExit1(t *testing.T) {
	forbidden := errors.New("403 Forbidden: the character is not the fleet boss")
	for _, args := range [][]string{
		{"fleet", "get", "--character", "7"},
		{"fleet", "get", "--fleet", "1", "--character", "7"},
		{"fleet", "update", "--character", "7", "--fleet", "1", "--motd", "Hi"},
		{"fleet", "member", "list", "--character", "7", "--fleet", "1"},
		{"fleet", "member", "add", "--character", "7", "--fleet", "1", "--invite-character", "2", "--role", "squad_commander"},
		{"fleet", "member", "remove", "--character", "7", "--fleet", "1", "--member", "2"},
		{"fleet", "member", "update", "--character", "7", "--fleet", "1", "--member", "2", "--role", "squad_member"},
		{"fleet", "wing", "list", "--character", "7", "--fleet", "1"},
		{"fleet", "wing", "create", "--character", "7", "--fleet", "1"},
		{"fleet", "wing", "update", "--character", "7", "--fleet", "1", "--wing", "2", "--name", "X"},
		{"fleet", "wing", "delete", "--character", "7", "--fleet", "1", "--wing", "2"},
		{"fleet", "squad", "create", "--character", "7", "--fleet", "1", "--wing", "2"},
		{"fleet", "squad", "update", "--character", "7", "--fleet", "1", "--squad", "2", "--name", "X"},
		{"fleet", "squad", "delete", "--character", "7", "--fleet", "1", "--squad", "2"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var opened []int32
			stdout, stderr, code := exitOf(t, fleetOps(&recordingFleetESI{err: forbidden}, &opened), args...)
			if code != 1 || stdout != "" || !strings.Contains(stderr, forbidden.Error()) {
				t.Errorf("exit %d stdout %q stderr %q, want 1, nothing and the ESI error", code, stdout, stderr)
			}
		})
	}
}

// Help of the fleet commands shows what the writes change on EVE's server and
// opens nothing: HOME is a file, so touching ~/.neat would fail. Texts that
// named another tool name its command, and none shows a placeholder.
func TestCLI_FleetHelp(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write HOME file: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"fleet", "update"}, "this changes state on EVE's server."},
		{[]string{"fleet", "update"}, "from neat fleet get"},
		{[]string{"fleet", "member", "add"}, "this changes state on EVE's server."},
		{[]string{"fleet", "member", "remove"}, "this changes state on EVE's server."},
		{[]string{"fleet", "member", "remove"}, "from neat fleet member list"},
		{[]string{"fleet", "member", "update"}, "this changes state on EVE's server."},
		{[]string{"fleet", "member", "list"}, "from neat fleet get"},
		{[]string{"fleet", "get"}, "from neat fleet get"},
		{[]string{"fleet", "wing", "list"}, "from neat fleet get"},
		{[]string{"fleet", "wing", "create"}, "this changes state on EVE's server."},
		{[]string{"fleet", "wing", "update"}, "this changes state on EVE's server."},
		{[]string{"fleet", "wing", "update"}, "from neat fleet wing list"},
		{[]string{"fleet", "wing", "delete"}, "this changes state on EVE's server."},
		{[]string{"fleet", "wing", "delete"}, "from neat fleet wing list"},
		{[]string{"fleet", "squad", "create"}, "this changes state on EVE's server."},
		{[]string{"fleet", "squad", "create"}, "from neat fleet wing list"},
		{[]string{"fleet", "squad", "update"}, "this changes state on EVE's server."},
		{[]string{"fleet", "squad", "update"}, "from neat fleet wing list"},
		{[]string{"fleet", "squad", "delete"}, "this changes state on EVE's server."},
		{[]string{"fleet", "squad", "delete"}, "from neat fleet wing list"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			stdout, stderr, code := runNeat(t, append(slices.Clone(tc.args), "--help")...)
			if code != 0 || stderr != "" {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Errorf("help lacks %q:\n%s", tc.want, stdout)
			}
			if strings.Contains(stdout, "{{") || strings.Contains(stdout, "confirm") || strings.Contains(stdout, "_fleet") {
				t.Errorf("help shows a placeholder, a confirmation or an MCP tool name:\n%s", stdout)
			}
		})
	}
}

// The fleet operations keep the MCP descriptions and kinds they had as tools
// (their schemas are pinned by the tool list golden file).
func TestMCP_FleetDescriptionsAndKinds(t *testing.T) {
	var opened []int32
	want := map[string]struct {
		description string
		kind        operation.Kind
	}{
		"get_character_fleet": {"Get a logged-in EVE Online character's current fleet membership.", operation.Read},
		"get_fleet":           {"Get a fleet's settings, using a logged-in character's fleet membership to authorize.", operation.Read},
		"update_fleet":        {"Update a fleet's settings — this changes state on EVE's server.", operation.Write},
		"list_fleet_members":  {"List a fleet's members, using a logged-in character's fleet membership to authorize.", operation.Read},
		"invite_fleet_member": {"Invite a character into a fleet — this changes state on EVE's server.", operation.Write},
		"kick_fleet_member":   {"Remove a member from a fleet — this changes state on EVE's server.", operation.Write},
		"move_fleet_member":   {"Move a fleet member to a new role, wing, or squad — this changes state on EVE's server.", operation.Write},
		"list_fleet_wings":    {"List a fleet's wings and their nested squads, using a logged-in character's fleet membership to authorize.", operation.Read},
		"create_fleet_wing":   {"Create a new wing in a fleet — this changes state on EVE's server.", operation.Write},
		"rename_fleet_wing":   {"Rename a fleet wing — this changes state on EVE's server.", operation.Write},
		"delete_fleet_wing":   {"Delete a fleet wing — this changes state on EVE's server.", operation.Write},
		"create_fleet_squad":  {"Create a new squad within a fleet wing — this changes state on EVE's server.", operation.Write},
		"rename_fleet_squad":  {"Rename a fleet squad — this changes state on EVE's server.", operation.Write},
		"delete_fleet_squad":  {"Delete a fleet squad — this changes state on EVE's server.", operation.Write},
	}
	for _, op := range fleetOps(&recordingFleetESI{}, &opened) {
		w, ok := want[op.Name]
		if !ok {
			t.Errorf("unexpected operation %s", op.Name)
			continue
		}
		if op.Description != w.description || op.Kind != w.kind {
			t.Errorf("%s: description %q kind %v, want %q and %v", op.Name, op.Description, op.Kind, w.description, w.kind)
		}
		delete(want, op.Name)
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}
