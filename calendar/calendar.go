// Package calendar answers questions about a logged-in character's in-game
// calendar and answers its invites: listing events, one event's detail and
// attendees, and responding to an invite. Its operations are exposed by the
// MCP server and the CLI through operation.Operation.
package calendar

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
// RespondToCalendarEvent changes state on EVE's server.
type characterESI interface {
	CalendarEvents(ctx context.Context) ([]esiapi.CharactersCharacterIdCalendarGetInner, error)
	CalendarEventDetail(ctx context.Context, eventID int64) (*esiapi.CharactersCharacterIdCalendarEventIdGet, error)
	CalendarEventAttendees(ctx context.Context, eventID int64) ([]esiapi.CharactersCharacterIdCalendarEventIdAttendeesGetInner, error)
	RespondToCalendarEvent(ctx context.Context, eventID int64, response string) error
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the calendar operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
}

// New returns a Service. openCharacter builds a character's ESI client and
// store is the logged-in character registry. It is generic so callers outside
// the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, L loader](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_calendar_events",
			"List a logged-in EVE Online character's calendar events.",
			operation.Read, s.List),
		operation.New("get_calendar_event",
			"Get detail (date, duration, owner, description, RSVP status) for one calendar event.",
			operation.Read, s.Get),
		operation.New("list_calendar_event_attendees",
			"List the attendees and their RSVP status for one calendar event.",
			operation.Read, s.Attendees),
		operation.New("respond_calendar_event",
			"Respond to a calendar event invite (accepted/declined/tentative) — this changes your RSVP status on EVE's server.",
			operation.Write, s.Respond),
	}
}

// --- list_calendar_events ---

// CalendarEventSummary is one calendar event's bare-ID summary. All fields are pointers — a
// still-pending invite can have some fields unset (verified from ESI's response model).
type CalendarEventSummary struct {
	EventID       *int64     `json:"eventId,omitempty"`
	EventDate     *time.Time `json:"eventDate,omitempty"`
	EventResponse *string    `json:"eventResponse,omitempty"`
	Importance    *int64     `json:"importance,omitempty"`
	Title         *string    `json:"title,omitempty"`
}

// ListInput is list_calendar_events's input.
type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// ListOutput is list_calendar_events's result.
type ListOutput struct {
	CharacterID int32                  `json:"characterId"`
	Events      []CalendarEventSummary `json:"events"`
}

// List lists a character's calendar events.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list calendar events"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	events, err := client.CalendarEvents(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]CalendarEventSummary, len(events))
	for i, e := range events {
		out[i] = CalendarEventSummary{
			EventID: e.EventId, EventDate: e.EventDate, EventResponse: e.EventResponse,
			Importance: e.Importance, Title: e.Title,
		}
	}
	return ListOutput{CharacterID: in.CharacterID, Events: out}, nil
}

// --- get_calendar_event ---

// GetInput is get_calendar_event's input.
type GetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	EventID     int64 `json:"eventId" jsonschema:"the calendar event ID, from {{op list_calendar_events}}"`
}

// GetOutput is get_calendar_event's result.
type GetOutput struct {
	CharacterID int32     `json:"characterId"`
	EventID     int64     `json:"eventId"`
	Date        time.Time `json:"date"`
	Duration    int64     `json:"duration"`
	Importance  int64     `json:"importance"`
	OwnerID     int64     `json:"ownerId"`
	OwnerName   string    `json:"ownerName"`
	OwnerType   string    `json:"ownerType"`
	Response    string    `json:"response"`
	Text        string    `json:"text"`
	Title       string    `json:"title"`
}

// Get returns one calendar event's detail.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	const what = "get calendar event"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetOutput{}, err
	}
	detail, err := client.CalendarEventDetail(ctx, in.EventID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return GetOutput{
		CharacterID: in.CharacterID, EventID: in.EventID, Date: detail.Date, Duration: detail.Duration,
		Importance: detail.Importance, OwnerID: detail.OwnerId, OwnerName: detail.OwnerName,
		OwnerType: detail.OwnerType, Response: detail.Response, Text: detail.Text, Title: detail.Title,
	}, nil
}

// --- list_calendar_event_attendees ---

// CalendarAttendee is one calendar event attendee.
type CalendarAttendee struct {
	CharacterID   *int64  `json:"characterId,omitempty"`
	EventResponse *string `json:"eventResponse,omitempty"`
}

// AttendeesInput is list_calendar_event_attendees's input.
type AttendeesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	EventID     int64 `json:"eventId" jsonschema:"the calendar event ID, from {{op list_calendar_events}}"`
}

// AttendeesOutput is list_calendar_event_attendees's result.
type AttendeesOutput struct {
	CharacterID int32              `json:"characterId"`
	EventID     int64              `json:"eventId"`
	Attendees   []CalendarAttendee `json:"attendees"`
}

// Attendees lists one calendar event's attendees.
func (s *Service) Attendees(ctx context.Context, in AttendeesInput) (AttendeesOutput, error) {
	const what = "list calendar event attendees"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return AttendeesOutput{}, err
	}
	attendees, err := client.CalendarEventAttendees(ctx, in.EventID)
	if err != nil {
		return AttendeesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]CalendarAttendee, len(attendees))
	for i, a := range attendees {
		out[i] = CalendarAttendee{CharacterID: a.CharacterId, EventResponse: a.EventResponse}
	}
	return AttendeesOutput{CharacterID: in.CharacterID, EventID: in.EventID, Attendees: out}, nil
}

// --- respond_calendar_event ---

// validResponses are ESI's own accepted values for RespondToCalendarEvent.
var validResponses = map[string]bool{"accepted": true, "declined": true, "tentative": true}

// RespondInput is respond_calendar_event's input.
type RespondInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to respond as"`
	EventID     int64  `json:"eventId" jsonschema:"the calendar event ID to respond to"`
	Response    string `json:"response" jsonschema:"one of accepted, declined, or tentative"`
}

// RespondOutput is respond_calendar_event's result.
type RespondOutput struct {
	CharacterID int32  `json:"characterId"`
	EventID     int64  `json:"eventId"`
	Response    string `json:"response"`
}

// Respond answers a calendar invite. It changes state on EVE's server, so it
// validates the response BEFORE loading the config or calling ESI, failing
// fast on bad input without an IO round-trip.
func (s *Service) Respond(ctx context.Context, in RespondInput) (RespondOutput, error) {
	if !validResponses[in.Response] {
		return RespondOutput{}, operation.BadInput(fmt.Errorf("respond to calendar event: invalid response %q, must be one of accepted, declined, tentative", in.Response))
	}
	// Not character.Open: the tool's open-failure text has always differed
	// from its not-found text ("respond calendar event: ..." versus
	// "respond to calendar event for character N: ..."), and both stay as they were.
	found, err := character.Known(s.characters, in.CharacterID)
	if err != nil {
		return RespondOutput{}, err
	}
	if !found {
		return RespondOutput{}, fmt.Errorf("respond to calendar event for character %d: %w", in.CharacterID, character.ErrNotFound)
	}
	client, err := s.openCharacter(ctx, in.CharacterID)
	if err != nil {
		return RespondOutput{}, fmt.Errorf("respond calendar event: %w", err)
	}
	if err := client.RespondToCalendarEvent(ctx, in.EventID, in.Response); err != nil {
		return RespondOutput{}, fmt.Errorf("respond to calendar event: %w", err)
	}
	return RespondOutput{CharacterID: in.CharacterID, EventID: in.EventID, Response: in.Response}, nil
}
