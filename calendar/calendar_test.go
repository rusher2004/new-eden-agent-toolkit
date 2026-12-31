package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/calendar"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

type registry struct{}

func (registry) Load() (config.Config, error) {
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

// fakeESI answers the calendar calls with fixed data and records every call;
// err is returned by every call.
type fakeESI struct {
	err error

	calls       []string
	gotEventID  int64
	gotResponse string
}

func (f *fakeESI) CalendarEvents(context.Context) ([]esiapi.CharactersCharacterIdCalendarGetInner, error) {
	f.calls = append(f.calls, "CalendarEvents")
	id, title, resp := int64(456), "Fleet Op", "accepted"
	date := time.Date(2026, 8, 1, 19, 0, 0, 0, time.UTC)
	imp := int64(1)
	return []esiapi.CharactersCharacterIdCalendarGetInner{
		{EventId: &id, EventDate: &date, EventResponse: &resp, Importance: &imp, Title: &title},
		{EventId: &id},
	}, f.err
}

func (f *fakeESI) CalendarEventDetail(_ context.Context, eventID int64) (*esiapi.CharactersCharacterIdCalendarEventIdGet, error) {
	f.calls = append(f.calls, "CalendarEventDetail")
	f.gotEventID = eventID
	return &esiapi.CharactersCharacterIdCalendarEventIdGet{
		Date: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), Duration: 60, Importance: 1, OwnerId: 98000001,
		OwnerName: "Test Corp", OwnerType: "corporation", Response: "needs_response",
		Text: "Bring your ship", Title: "Fleet Op",
	}, f.err
}

func (f *fakeESI) CalendarEventAttendees(_ context.Context, eventID int64) ([]esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner, error) {
	f.calls = append(f.calls, "CalendarEventAttendees")
	f.gotEventID = eventID
	id, resp := int64(998877), "accepted"
	return []esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner{{CharacterId: &id, EventResponse: &resp}, {}}, f.err
}

func (f *fakeESI) RespondToCalendarEvent(_ context.Context, eventID int64, response string) error {
	f.calls = append(f.calls, "RespondToCalendarEvent")
	f.gotEventID, f.gotResponse = eventID, response
	return f.err
}

func service(client *fakeESI, opened *[]int32) *calendar.Service {
	return calendar.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{})
}

// run decodes raw as an operation's input and runs it, returning the output
// JSON the way the adapters encode it.
func run(t *testing.T, s *calendar.Service, name, raw string) (string, error) {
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
		{"list_calendar_events", `{"characterId":7}`,
			`{"characterId":7,"events":[{"eventId":456,"eventDate":"2026-08-01T19:00:00Z","eventResponse":"accepted","importance":1,"title":"Fleet Op"},{"eventId":456}]}`},
		{"get_calendar_event", `{"characterId":7,"eventId":456}`,
			`{"characterId":7,"eventId":456,"date":"2026-08-01T00:00:00Z","duration":60,"importance":1,"ownerId":98000001,"ownerName":"Test Corp","ownerType":"corporation","response":"needs_response","text":"Bring your ship","title":"Fleet Op"}`},
		{"list_calendar_event_attendees", `{"characterId":7,"eventId":456}`,
			`{"characterId":7,"eventId":456,"attendees":[{"characterId":998877,"eventResponse":"accepted"},{}]}`},
		{"respond_calendar_event", `{"characterId":7,"eventId":456,"response":"tentative"}`,
			`{"characterId":7,"eventId":456,"response":"tentative"}`},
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

func TestEventOperations_PassTheEventID(t *testing.T) {
	for _, name := range []string{"get_calendar_event", "list_calendar_event_attendees"} {
		client := &fakeESI{}
		if _, err := run(t, service(client, nil), name, `{"characterId":7,"eventId":456}`); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if client.gotEventID != 456 {
			t.Errorf("%s: ESI saw event %d, want 456", name, client.gotEventID)
		}
	}
}

func TestRespond_PassesEventAndResponseToESI(t *testing.T) {
	for _, response := range []string{"accepted", "declined", "tentative"} {
		client := &fakeESI{}
		out, err := service(client, nil).Respond(context.Background(), calendar.RespondInput{CharacterID: 7, EventID: 456, Response: response})
		if err != nil {
			t.Fatalf("Respond(%s): %v", response, err)
		}
		if client.gotEventID != 456 || client.gotResponse != response || out.Response != response || out.EventID != 456 {
			t.Errorf("response %s: ESI saw %d/%q, out %+v, want it passed through and echoed", response, client.gotEventID, client.gotResponse, out)
		}
	}
}

// An invalid response is the caller's mistake, said as it always was, and
// is found before the character is checked or any client is built.
func TestRespond_InvalidResponseIsBadInputAndNothingIsOpened(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	for _, response := range []string{"maybe", "", "Accepted"} {
		_, err := service(client, &opened).Respond(context.Background(), calendar.RespondInput{CharacterID: 7, EventID: 456, Response: response})
		if !errors.Is(err, operation.ErrInvalidInput) {
			t.Errorf("response %q: err = %v, want operation.ErrInvalidInput", response, err)
			continue
		}
		want := `respond to calendar event: invalid response "` + response + `", must be one of accepted, declined, tentative`
		if err.Error() != want {
			t.Errorf("response %q: err = %q, want %q", response, err, want)
		}
	}
	// Even for an unknown character the response is checked first.
	_, err := service(client, &opened).Respond(context.Background(), calendar.RespondInput{CharacterID: 999, Response: "maybe"})
	if !errors.Is(err, operation.ErrInvalidInput) || errors.Is(err, character.ErrNotFound) {
		t.Errorf("unknown character with a bad response: err = %v, want bad input first", err)
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
	}
}

func TestOperations_UnknownCharacterIsNotFoundAndNothingRuns(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	s := service(client, &opened)
	ctx := context.Background()
	_, errList := s.List(ctx, calendar.ListInput{CharacterID: 999})
	_, errGet := s.Get(ctx, calendar.GetInput{CharacterID: 999, EventID: 1})
	_, errAttendees := s.Attendees(ctx, calendar.AttendeesInput{CharacterID: 999, EventID: 1})
	_, errRespond := s.Respond(ctx, calendar.RespondInput{CharacterID: 999, EventID: 1, Response: "accepted"})
	for name, err := range map[string]error{"list": errList, "get": errGet, "attendees": errAttendees, "respond": errRespond} {
		if !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want character.ErrNotFound", name, err)
		}
	}
	if len(opened) != 0 || len(client.calls) != 0 {
		t.Errorf("opened %v and called %v for an unknown character, want neither", opened, client.calls)
	}
}

func TestOperations_ESIErrorsAreWrappedWithTheOperation(t *testing.T) {
	ctx := context.Background()
	s := service(&fakeESI{err: errBoom}, nil)
	_, errList := s.List(ctx, calendar.ListInput{CharacterID: 7})
	_, errGet := s.Get(ctx, calendar.GetInput{CharacterID: 7})
	_, errAttendees := s.Attendees(ctx, calendar.AttendeesInput{CharacterID: 7})
	_, errRespond := s.Respond(ctx, calendar.RespondInput{CharacterID: 7, Response: "accepted"})
	for want, err := range map[string]error{
		"list calendar events": errList, "get calendar event": errGet,
		"list calendar event attendees": errAttendees, "respond to calendar event": errRespond,
	} {
		if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), want+":") {
			t.Errorf("err = %v, want %q wrapping the ESI error", err, want)
		}
	}
}

func TestOperations_OpenFailureIsWrappedAndNothingIsCalled(t *testing.T) {
	client := &fakeESI{}
	s := calendar.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{})
	ctx := context.Background()
	_, errList := s.List(ctx, calendar.ListInput{CharacterID: 7})
	_, errGet := s.Get(ctx, calendar.GetInput{CharacterID: 7})
	_, errAttendees := s.Attendees(ctx, calendar.AttendeesInput{CharacterID: 7})
	_, errRespond := s.Respond(ctx, calendar.RespondInput{CharacterID: 7, Response: "accepted"})
	for want, err := range map[string]error{
		"list calendar events": errList, "get calendar event": errGet,
		"list calendar event attendees": errAttendees, "respond calendar event": errRespond,
	} {
		if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), want+":") {
			t.Errorf("err = %v, want %q wrapping the open error", err, want)
		}
	}
	if len(client.calls) != 0 {
		t.Errorf("calls = %v, want none", client.calls)
	}
}

// Respond's two failures before ESI keep their old, different wording.
func TestRespond_NotFoundAndOpenFailureTextIsUnchanged(t *testing.T) {
	ctx := context.Background()
	_, err := service(&fakeESI{}, nil).Respond(ctx, calendar.RespondInput{CharacterID: 999, Response: "accepted"})
	if want := "respond to calendar event for character 999: character not found"; err == nil || err.Error() != want {
		t.Errorf("not found: err = %v, want %q", err, want)
	}
	failing := calendar.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{})
	_, err = failing.Respond(ctx, calendar.RespondInput{CharacterID: 7, Response: "accepted"})
	if want := "respond calendar event: boom"; err == nil || err.Error() != want {
		t.Errorf("open failure: err = %v, want %q", err, want)
	}
}

func TestOperations_KindsAndDescriptions(t *testing.T) {
	want := map[string]operation.Kind{
		"list_calendar_events": operation.Read, "get_calendar_event": operation.Read,
		"list_calendar_event_attendees": operation.Read, "respond_calendar_event": operation.Write,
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
		if op.Name == "respond_calendar_event" && !strings.Contains(op.Description, "changes your RSVP status on EVE's server") {
			t.Errorf("%s description %q does not say it changes state on EVE's server", op.Name, op.Description)
		}
	}
	for name := range want {
		t.Errorf("no operation %s", name)
	}
}
