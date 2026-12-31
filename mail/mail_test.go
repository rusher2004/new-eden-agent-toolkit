package mail_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/mail"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

// fakeESI answers the mail calls with fixed data and records every call and
// what each write was given; err is returned by every call.
type fakeESI struct {
	err error
	// headers is what CharacterMailHeaders answers; nil gives the default two.
	headers []esiapi.CharactersCharacterIdMailGetInner

	calls []string

	gotLabelIDs   []int64
	gotLastMailID int64
	gotMailID     int64
	gotSubject    string
	gotBody       string
	gotRecipients []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner
	gotCost       *int64
	gotName       string
	gotColor      *string
	gotLabels     []int64
	gotRead       *bool
	gotLabelID    int64
	gotTargets    []int64
}

func ts() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func (f *fakeESI) CharacterMailHeaders(_ context.Context, labelIDs []int64, lastMailID int64) ([]esiapi.CharactersCharacterIdMailGetInner, error) {
	f.calls = append(f.calls, "CharacterMailHeaders")
	f.gotLabelIDs, f.gotLastMailID = labelIDs, lastMailID
	if f.headers != nil {
		return f.headers, f.err
	}
	id1, id2, from := int64(200), int64(100), int64(90000001)
	subject, when, read := "Hi", ts(), true
	return []esiapi.CharactersCharacterIdMailGetInner{
		{MailId: &id1, From: &from, Subject: &subject, Timestamp: &when, IsRead: &read, Labels: []int64{1, 2},
			Recipients: []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner{{RecipientId: 90000002, RecipientType: "character"}}},
		{MailId: &id2, From: &from, Subject: &subject, Timestamp: &when, IsRead: &read, Labels: []int64{1}},
	}, f.err
}

func (f *fakeESI) CharacterMailLabels(context.Context) (*esiapi.CharactersCharacterIdMailLabelsGet, error) {
	f.calls = append(f.calls, "CharacterMailLabels")
	id, unread, total := int64(1), int64(3), int64(9)
	name, color := "Inbox", "#ffffff"
	return &esiapi.CharactersCharacterIdMailLabelsGet{
		Labels:           []esiapi.CharactersCharacterIdMailLabelsGetLabelsInner{{LabelId: &id, Name: &name, Color: &color, UnreadCount: &unread}, {}},
		TotalUnreadCount: &total,
	}, f.err
}

func (f *fakeESI) CharacterMailLists(context.Context) ([]esiapi.CharactersCharacterIdMailListsGetInner, error) {
	f.calls = append(f.calls, "CharacterMailLists")
	return []esiapi.CharactersCharacterIdMailListsGetInner{{MailingListId: 1, Name: "Test List"}}, f.err
}

func (f *fakeESI) CharacterMail(_ context.Context, mailID int64) (*esiapi.CharactersCharacterIdMailMailIdGet, error) {
	f.calls = append(f.calls, "CharacterMail")
	f.gotMailID = mailID
	from, subject, body, when, read := int64(90000001), "Hi", "Hello there\nsecond line, with every word", ts(), true
	return &esiapi.CharactersCharacterIdMailMailIdGet{
		From: &from, Subject: &subject, Body: &body, Timestamp: &when, Read: &read, Labels: []int64{1},
		Recipients: []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner{
			{RecipientId: 90000002, RecipientType: "character"},
			{RecipientId: 98000001, RecipientType: "corporation"},
			{RecipientId: 5, RecipientType: "mailing_list"},
		},
	}, f.err
}

func (f *fakeESI) SendCharacterMail(_ context.Context, subject, body string, recipients []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner, approvedCost *int64) (int64, error) {
	f.calls = append(f.calls, "SendCharacterMail")
	f.gotSubject, f.gotBody, f.gotRecipients, f.gotCost = subject, body, recipients, approvedCost
	return 789, f.err
}

func (f *fakeESI) CreateCharacterMailLabel(_ context.Context, name string, color *string) (int64, error) {
	f.calls = append(f.calls, "CreateCharacterMailLabel")
	f.gotName, f.gotColor = name, color
	return 42, f.err
}

func (f *fakeESI) UpdateCharacterMail(_ context.Context, mailID int64, labels []int64, read *bool) error {
	f.calls = append(f.calls, "UpdateCharacterMail")
	f.gotMailID, f.gotLabels, f.gotRead = mailID, labels, read
	return f.err
}

func (f *fakeESI) DeleteCharacterMail(_ context.Context, mailID int64) error {
	f.calls = append(f.calls, "DeleteCharacterMail")
	f.gotMailID = mailID
	return f.err
}

func (f *fakeESI) DeleteCharacterMailLabel(_ context.Context, labelID int64) error {
	f.calls = append(f.calls, "DeleteCharacterMailLabel")
	f.gotLabelID = labelID
	return f.err
}

func (f *fakeESI) CharacterCSPACost(_ context.Context, targets []int64) (float64, error) {
	f.calls = append(f.calls, "CharacterCSPACost")
	f.gotTargets = targets
	return 1000000, f.err
}

func service(client *fakeESI, opened *[]int32) *mail.Service {
	return mail.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{})
}

// run decodes raw as an operation's input, as MCP and the CLI do, and runs
// it, returning the output JSON.
func run(t *testing.T, s *mail.Service, name, raw string) (string, error) {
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

func TestOperations_ReturnTheirFullOutputJSON(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
	}{
		{"list_character_mail", `{"characterId":7}`,
			`{"characterId":7,"mail":[` +
				`{"mailId":200,"from":90000001,"subject":"Hi","timestamp":"2026-01-01T00:00:00Z","isRead":true,"labels":[1,2],"recipients":[{"recipientId":90000002,"recipientType":"character"}]},` +
				`{"mailId":100,"from":90000001,"subject":"Hi","timestamp":"2026-01-01T00:00:00Z","isRead":true,"labels":[1]}],"nextLastMailId":100}`},
		{"get_character_mail_labels", `{"characterId":7}`,
			`{"characterId":7,"labels":[{"labelId":1,"name":"Inbox","color":"#ffffff","unreadCount":3},{}],"totalUnreadCount":9}`},
		{"list_character_mail_lists", `{"characterId":7}`,
			`{"characterId":7,"mailLists":[{"mailingListId":1,"name":"Test List"}]}`},
		{"get_character_mail", `{"characterId":7,"mailId":123}`,
			`{"characterId":7,"mailId":123,"from":90000001,"subject":"Hi","body":"Hello there\nsecond line, with every word","timestamp":"2026-01-01T00:00:00Z","read":true,"labels":[1],` +
				`"recipients":[{"recipientId":90000002,"recipientType":"character"},{"recipientId":98000001,"recipientType":"corporation"},{"recipientId":5,"recipientType":"mailing_list"}]}`},
		{"send_character_mail", `{"characterId":7,"subject":"s","body":"b","recipients":[{"recipientId":1,"recipientType":"character"}]}`,
			`{"characterId":7,"mailId":789}`},
		{"create_character_mail_label", `{"characterId":7,"name":"Important"}`, `{"characterId":7,"labelId":42}`},
		{"update_character_mail", `{"characterId":7,"mailId":123}`, `{"characterId":7,"mailId":123}`},
		{"delete_character_mail", `{"characterId":7,"mailId":123}`, `{"characterId":7,"mailId":123}`},
		{"delete_character_mail_label", `{"characterId":7,"labelId":1}`, `{"characterId":7,"labelId":1}`},
		{"get_character_cspa_cost", `{"characterId":7,"targetCharacterIds":[998878]}`, `{"characterId":7,"cost":1000000}`},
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
			if len(opened) != 1 || opened[0] != 7 || len(client.calls) != 1 {
				t.Errorf("opened %v, calls %v, want character 7 opened once and one ESI call", opened, client.calls)
			}
		})
	}
}

func TestList_PassesLabelsAndCursorAndPagesBackwards(t *testing.T) {
	client := &fakeESI{}
	if _, err := run(t, service(client, nil), "list_character_mail", `{"characterId":7,"labelIds":[1,2],"lastMailId":300}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !reflect.DeepEqual(client.gotLabelIDs, []int64{1, 2}) || client.gotLastMailID != 300 {
		t.Errorf("ESI saw labels %v and cursor %d, want [1 2] and 300", client.gotLabelIDs, client.gotLastMailID)
	}

	// Without a label filter or a cursor, ESI is asked for the newest mail.
	client = &fakeESI{}
	if _, err := run(t, service(client, nil), "list_character_mail", `{"characterId":7}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if client.gotLabelIDs != nil || client.gotLastMailID != 0 {
		t.Errorf("ESI saw labels %v and cursor %d, want none and 0", client.gotLabelIDs, client.gotLastMailID)
	}
}

// The next cursor is the lowest mail ID, whatever the order, skipping headers
// without one; it is absent when no header has an ID or there is no mail.
func TestList_NextLastMailIDIsTheLowestMailID(t *testing.T) {
	id := func(n int64) *int64 { return &n }
	for _, tc := range []struct {
		name    string
		headers []esiapi.CharactersCharacterIdMailGetInner
		want    string
	}{
		{"unordered", []esiapi.CharactersCharacterIdMailGetInner{{MailId: id(50)}, {MailId: id(10)}, {MailId: id(30)}},
			`{"characterId":7,"mail":[{"mailId":50},{"mailId":10},{"mailId":30}],"nextLastMailId":10}`},
		{"one without an ID", []esiapi.CharactersCharacterIdMailGetInner{{}, {MailId: id(30)}},
			`{"characterId":7,"mail":[{},{"mailId":30}],"nextLastMailId":30}`},
		{"none has an ID", []esiapi.CharactersCharacterIdMailGetInner{{}},
			`{"characterId":7,"mail":[{}]}`},
		{"no mail", []esiapi.CharactersCharacterIdMailGetInner{},
			`{"characterId":7,"mail":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(t, service(&fakeESI{headers: tc.headers}, nil), "list_character_mail", `{"characterId":7}`)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != tc.want {
				t.Errorf("output\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestGet_PassesTheMailID(t *testing.T) {
	client := &fakeESI{}
	if _, err := run(t, service(client, nil), "get_character_mail", `{"characterId":7,"mailId":123}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if client.gotMailID != 123 {
		t.Errorf("ESI saw mail %d, want 123", client.gotMailID)
	}
}

// Subject, body and every recipient reach ESI in the order given, and the
// approved cost only when it was: absent is nil, not 0, and an explicit 0 is 0.
func TestSend_PassesEverythingAndApprovedCostOnlyWhenGiven(t *testing.T) {
	const recipients = `[{"recipientId":90000002,"recipientType":"character"},{"recipientId":98000001,"recipientType":"corporation"},` +
		`{"recipientId":99000001,"recipientType":"alliance"},{"recipientId":5,"recipientType":"mailing_list"}]`
	wantRecipients := []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner{
		{RecipientId: 90000002, RecipientType: "character"}, {RecipientId: 98000001, RecipientType: "corporation"},
		{RecipientId: 99000001, RecipientType: "alliance"}, {RecipientId: 5, RecipientType: "mailing_list"},
	}
	for _, tc := range []struct {
		name, cost string
		want       *int64
	}{
		{"omitted", ``, nil},
		{"given", `,"approvedCost":5000`, new(int64(5000))},
		{"explicit zero", `,"approvedCost":0`, new(int64(0))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			input := `{"characterId":7,"subject":"Hi","body":"Hello there","recipients":` + recipients + tc.cost + `}`
			if _, err := run(t, service(client, nil), "send_character_mail", input); err != nil {
				t.Fatalf("run: %v", err)
			}
			if client.gotSubject != "Hi" || client.gotBody != "Hello there" {
				t.Errorf("ESI saw subject/body %q/%q, want \"Hi\"/\"Hello there\"", client.gotSubject, client.gotBody)
			}
			if !reflect.DeepEqual(client.gotRecipients, wantRecipients) {
				t.Errorf("ESI saw recipients %+v, want %+v in order", client.gotRecipients, wantRecipients)
			}
			if !reflect.DeepEqual(client.gotCost, tc.want) {
				t.Errorf("ESI saw approved cost %v, want %v", deref(client.gotCost), deref(tc.want))
			}
		})
	}
}

func TestCreateLabel_PassesNameAndColorOnlyWhenGiven(t *testing.T) {
	client := &fakeESI{}
	if _, err := run(t, service(client, nil), "create_character_mail_label", `{"characterId":7,"name":"Important","color":"#ffffff"}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if client.gotName != "Important" || client.gotColor == nil || *client.gotColor != "#ffffff" {
		t.Errorf("ESI saw %q and color %v, want \"Important\" and #ffffff", client.gotName, client.gotColor)
	}

	client = &fakeESI{}
	if _, err := run(t, service(client, nil), "create_character_mail_label", `{"characterId":7,"name":"Important"}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if client.gotColor != nil {
		t.Errorf("ESI saw color %q, want none", *client.gotColor)
	}
}

// read and labels are forwarded independently: what was not given stays
// absent, and --read=false (false) is not the same as absent.
func TestUpdate_ForwardsReadAndLabelsIndependently(t *testing.T) {
	for _, tc := range []struct {
		name, extra string
		labels      []int64
		read        *bool
	}{
		{"neither", ``, nil, nil},
		{"read true", `,"read":true`, nil, new(true)},
		{"read false", `,"read":false`, nil, new(false)},
		{"labels only", `,"labels":[1,2]`, []int64{1, 2}, nil},
		{"both", `,"labels":[3],"read":false`, []int64{3}, new(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeESI{}
			if _, err := run(t, service(client, nil), "update_character_mail", `{"characterId":7,"mailId":123`+tc.extra+`}`); err != nil {
				t.Fatalf("run: %v", err)
			}
			if client.gotMailID != 123 {
				t.Errorf("ESI saw mail %d, want 123", client.gotMailID)
			}
			if !reflect.DeepEqual(client.gotLabels, tc.labels) {
				t.Errorf("ESI saw labels %v, want %v", client.gotLabels, tc.labels)
			}
			if !reflect.DeepEqual(client.gotRead, tc.read) {
				t.Errorf("ESI saw read %v, want %v", deref(client.gotRead), deref(tc.read))
			}
		})
	}
}

func TestDeleteOperations_PassTheRightIDs(t *testing.T) {
	client := &fakeESI{}
	if _, err := run(t, service(client, nil), "delete_character_mail", `{"characterId":7,"mailId":123}`); err != nil {
		t.Fatalf("delete mail: %v", err)
	}
	if _, err := run(t, service(client, nil), "delete_character_mail_label", `{"characterId":7,"labelId":55}`); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	if client.gotMailID != 123 || client.gotLabelID != 55 || !reflect.DeepEqual(client.calls, []string{"DeleteCharacterMail", "DeleteCharacterMailLabel"}) {
		t.Errorf("ESI saw mail %d and label %d via %v, want 123 and 55 via the two deletes", client.gotMailID, client.gotLabelID, client.calls)
	}
}

func TestCSPACost_PassesTheTargets(t *testing.T) {
	client := &fakeESI{}
	if _, err := run(t, service(client, nil), "get_character_cspa_cost", `{"characterId":7,"targetCharacterIds":[1,2]}`); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !reflect.DeepEqual(client.gotTargets, []int64{1, 2}) {
		t.Errorf("ESI saw targets %v, want [1 2]", client.gotTargets)
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened)
	ctx := context.Background()
	calls := map[string]func() error{
		"list":         func() error { _, err := s.List(ctx, mail.ListInput{CharacterID: 999}); return err },
		"get":          func() error { _, err := s.Get(ctx, mail.GetInput{CharacterID: 999}); return err },
		"labels":       func() error { _, err := s.Labels(ctx, mail.LabelsInput{CharacterID: 999}); return err },
		"lists":        func() error { _, err := s.Lists(ctx, mail.ListsInput{CharacterID: 999}); return err },
		"send":         func() error { _, err := s.Send(ctx, mail.SendInput{CharacterID: 999}); return err },
		"create label": func() error { _, err := s.CreateLabel(ctx, mail.CreateLabelInput{CharacterID: 999}); return err },
		"update":       func() error { _, err := s.Update(ctx, mail.UpdateInput{CharacterID: 999}); return err },
		"delete":       func() error { _, err := s.Delete(ctx, mail.DeleteInput{CharacterID: 999}); return err },
		"delete label": func() error { _, err := s.DeleteLabel(ctx, mail.DeleteLabelInput{CharacterID: 999}); return err },
		"cspa cost":    func() error { _, err := s.CSPACost(ctx, mail.CSPACostInput{CharacterID: 999}); return err },
	}
	if len(calls) != 10 {
		t.Fatalf("%d calls listed, want all 10 operations", len(calls))
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want character.ErrNotFound", name, err)
		}
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v for an unknown character, want neither", opened, client.calls)
	}
}

// Both an ESI failure and a client that cannot be opened are wrapped with the
// operation's words and the cause stays inspectable; a failed open calls
// nothing.
func TestOperations_ESIAndOpenErrorsAreWrappedWithTheOperation(t *testing.T) {
	type call func(s *mail.Service) error
	ctx := context.Background()
	calls := map[string]call{
		"list character mail":       func(s *mail.Service) error { _, err := s.List(ctx, mail.ListInput{CharacterID: 7}); return err },
		"get character mail":        func(s *mail.Service) error { _, err := s.Get(ctx, mail.GetInput{CharacterID: 7}); return err },
		"get character mail labels": func(s *mail.Service) error { _, err := s.Labels(ctx, mail.LabelsInput{CharacterID: 7}); return err },
		"list character mail lists": func(s *mail.Service) error { _, err := s.Lists(ctx, mail.ListsInput{CharacterID: 7}); return err },
		"send character mail":       func(s *mail.Service) error { _, err := s.Send(ctx, mail.SendInput{CharacterID: 7}); return err },
		"create character mail label": func(s *mail.Service) error {
			_, err := s.CreateLabel(ctx, mail.CreateLabelInput{CharacterID: 7})
			return err
		},
		"update character mail": func(s *mail.Service) error { _, err := s.Update(ctx, mail.UpdateInput{CharacterID: 7}); return err },
		"delete character mail": func(s *mail.Service) error { _, err := s.Delete(ctx, mail.DeleteInput{CharacterID: 7}); return err },
		"delete character mail label": func(s *mail.Service) error {
			_, err := s.DeleteLabel(ctx, mail.DeleteLabelInput{CharacterID: 7})
			return err
		},
		"get character cspa cost": func(s *mail.Service) error { _, err := s.CSPACost(ctx, mail.CSPACostInput{CharacterID: 7}); return err },
	}
	failingOpen := mail.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{})
	failingESI := service(&fakeESI{err: errBoom}, nil)
	for want, c := range calls {
		for kind, s := range map[string]*mail.Service{"open": failingOpen, "ESI": failingESI} {
			err := c(s)
			if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), want+":") {
				t.Errorf("%s: %s error = %v, want %q wrapping the cause", want, kind, err, want)
			}
		}
	}
}

func TestOperations_KindsAndDescriptions(t *testing.T) {
	want := map[string]operation.Kind{
		"list_character_mail": operation.Read, "get_character_mail": operation.Read, "get_character_mail_labels": operation.Read,
		"list_character_mail_lists": operation.Read, "get_character_cspa_cost": operation.Read,
		"send_character_mail": operation.Write, "update_character_mail": operation.Write, "delete_character_mail": operation.Write,
		"create_character_mail_label": operation.Write, "delete_character_mail_label": operation.Write,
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
		if kind == operation.Write && !strings.Contains(op.Description, "This changes state on EVE's server.") {
			t.Errorf("%s description %q does not say it changes state on EVE's server", op.Name, op.Description)
		}
		delete(want, op.Name)
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}

//go:fix inline
func ptr(n int64) *int64 { return new(n) }

//go:fix inline
func boolPtr(b bool) *bool { return new(b) }

// deref words a pointer for a failure message: nil reads as "absent".
func deref[T any](p *T) any {
	if p == nil {
		return "absent"
	}
	return *p
}
