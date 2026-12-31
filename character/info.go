package character

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Info makes for a logged-in character.
type characterESI interface {
	CharacterAgentsResearch(ctx context.Context) ([]esiapi.CharactersCharacterIdAgentsResearchGetInner, error)
	CharacterMedals(ctx context.Context) ([]esiapi.CharactersCharacterIdMedalsGetInner, error)
	CharacterNotifications(ctx context.Context) ([]esiapi.CharactersCharacterIdNotificationsGetInner, error)
	CharacterNotificationContacts(ctx context.Context) ([]esiapi.CharactersCharacterIdNotificationsContactsGetInner, error)
	CharacterRoles(ctx context.Context) (*esiapi.CharactersCharacterIdRolesGet, error)
	CharacterStandings(ctx context.Context) ([]esiapi.CharactersCharacterIdStandingsGetInner, error)
	CharacterTitles(ctx context.Context) ([]esiapi.CharactersCharacterIdTitlesGetInner, error)
}

// affiliationsESI is the public ESI call Affiliations makes.
type affiliationsESI interface {
	CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
}

// publicESI is the public ESI calls Info makes.
type publicESI interface {
	affiliationsESI
	CharacterDetail(ctx context.Context, characterID int64) (*esiapi.CharactersDetail, error)
	CharacterCorporationHistory(ctx context.Context, characterID int64) ([]esiapi.CharactersCharacterIdCorporationhistoryGetInner, error)
	CharacterPortrait(ctx context.Context, characterID int64) (*esiapi.CharactersCharacterIdPortraitGet, error)
}

// typeNames resolves type IDs to names for the additive SkillTypeName field.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// originNames resolves race, bloodline and faction IDs to names for the
// additive *Name fields.
type originNames interface {
	RaceNames(ctx context.Context, ids []int64) map[int64]string
	BloodlineNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Info holds the character lookups: public ones about any character, and a
// logged-in character's own roles, titles, medals, standings, notifications
// and research agents.
type Info struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
	names         originNames
}

// NewInfo returns an Info. openCharacter builds a character's ESI client,
// openPublic a public one, store is the logged-in character registry, types
// resolves type names, and names race, bloodline and faction names. It is
// generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func NewInfo[C characterESI, P publicESI, L loader, T typeNames, N originNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T, names N,
) *Info {
	return &Info{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() publicESI { return openPublic() },
		characters: store,
		types:      types,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (i *Info) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_character",
			"Get public info (name, corporation, bloodline, security status) about an arbitrary character (public data, no character required).",
			operation.Read, i.Get),
		operation.New("get_character_affiliations",
			"Resolve a set of character IDs to their current corporation/alliance/faction (public data, no character required).",
			operation.Read, i.Affiliations),
		operation.New("list_character_corporation_history",
			"List an arbitrary character's corporation history (public data, no character required).",
			operation.Read, i.CorporationHistory),
		operation.New("get_character_portrait",
			"Get an arbitrary character's portrait URLs (public data, no character required).",
			operation.Read, i.Portrait),
		operation.New("list_character_agents_research",
			"List a logged-in EVE Online character's agent research progress.",
			operation.Read, i.AgentsResearch),
		operation.New("list_character_medals",
			"List a logged-in EVE Online character's medals.",
			operation.Read, i.Medals),
		operation.New("list_character_notifications",
			"List a logged-in EVE Online character's notifications.",
			operation.Read, i.Notifications),
		operation.New("list_character_notification_contacts",
			"List a logged-in EVE Online character's contact-standing notifications.",
			operation.Read, i.NotificationContacts),
		operation.New("get_character_roles",
			"Get a logged-in EVE Online character's corporation roles.",
			operation.Read, i.Roles),
		operation.New("list_character_standings",
			"List a logged-in EVE Online character's standings.",
			operation.Read, i.Standings),
		operation.New("list_character_titles",
			"List a logged-in EVE Online character's corporation titles.",
			operation.Read, i.Titles),
	}
}

// open returns a logged-in character's ESI client. An unknown character fails
// with ErrNotFound before any client is opened. what names the lookup in
// errors ("list character medals"); a config load error is returned as Known
// words it, which already says what failed.
func (i *Info) open(ctx context.Context, characterID int32, what string) (characterESI, error) {
	found, err := Known(i.characters, characterID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%s for character %d: %w", what, characterID, ErrNotFound)
	}
	client, err := i.openCharacter(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return client, nil
}

// --- get_character (public) ---

type GetInput struct {
	CharacterID int64 `json:"characterId" jsonschema:"the character ID to look up"`
}

type GetOutput struct {
	CharacterID      int64     `json:"characterId"`
	Name             string    `json:"name"`
	CorporationID    int64     `json:"corporationId"`
	AllianceID       *int64    `json:"allianceId,omitempty"`
	FactionID        *int64    `json:"factionId,omitempty"`
	FactionName      string    `json:"factionName,omitempty"`
	Birthday         time.Time `json:"birthday"`
	BloodlineID      int64     `json:"bloodlineId"`
	BloodlineName    string    `json:"bloodlineName,omitempty"`
	RaceID           int64     `json:"raceId"`
	RaceName         string    `json:"raceName,omitempty"`
	Gender           string    `json:"gender"`
	SecurityStatus   *float64  `json:"securityStatus,omitempty"`
	Description      *string   `json:"description,omitempty"`
	Title            *string   `json:"title,omitempty"`
	AchievementScore int64     `json:"achievementScore"`
}

// Get returns any character's public details, naming its race, bloodline and
// faction. A name the SDE lacks stays empty rather than failing the call.
func (i *Info) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	detail, err := i.openPublic().CharacterDetail(ctx, in.CharacterID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get character: %w", err)
	}
	out := GetOutput{
		CharacterID: in.CharacterID, Name: detail.Name, CorporationID: detail.CorporationId,
		AllianceID: detail.AllianceId, FactionID: detail.FactionId, Birthday: detail.Birthday,
		BloodlineID: detail.BloodlineId, RaceID: detail.RaceId, Gender: detail.Gender,
		SecurityStatus: detail.SecurityStatus, Description: detail.Description,
		Title: detail.CorporationTitle, AchievementScore: detail.AchievementScore,
	}
	out.RaceName = i.names.RaceNames(ctx, []int64{out.RaceID})[out.RaceID]
	out.BloodlineName = i.names.BloodlineNames(ctx, []int64{out.BloodlineID})[out.BloodlineID]
	if out.FactionID != nil {
		out.FactionName = i.names.FactionNames(ctx, []int64{*out.FactionID})[*out.FactionID]
	}
	return out, nil
}

// --- get_character_affiliations (public) ---

type Affiliation struct {
	CharacterID   int64  `json:"characterId"`
	CorporationID int64  `json:"corporationId"`
	AllianceID    *int64 `json:"allianceId,omitempty"`
	FactionID     *int64 `json:"factionId,omitempty"`
	FactionName   string `json:"factionName,omitempty"`
}

type AffiliationsInput struct {
	CharacterIDs []int64 `json:"characterIds" jsonschema:"character IDs to resolve"`
}

type AffiliationsOutput struct {
	Affiliations []Affiliation `json:"affiliations"`
}

// Affiliations reads the current corporation, alliance and faction of each
// character, leaving FactionName empty. The error is the client's own, for the
// caller to wrap. Like Known, it is generic over an unexported interface.
func Affiliations[C affiliationsESI](ctx context.Context, client C, characterIDs []int64) ([]Affiliation, error) {
	affs, err := client.CharacterAffiliations(ctx, characterIDs)
	if err != nil {
		return nil, err
	}
	out := make([]Affiliation, len(affs))
	for i, a := range affs {
		out[i] = Affiliation{CharacterID: a.CharacterId, CorporationID: a.CorporationId, AllianceID: a.AllianceId, FactionID: a.FactionId}
	}
	return out, nil
}

// Affiliations resolves characters to their corporation, alliance and faction,
// naming the factions.
func (i *Info) Affiliations(ctx context.Context, in AffiliationsInput) (AffiliationsOutput, error) {
	affs, err := Affiliations(ctx, i.openPublic(), in.CharacterIDs)
	if err != nil {
		return AffiliationsOutput{}, fmt.Errorf("get character affiliations: %w", err)
	}
	var factionIDs []int64
	for _, a := range affs {
		if a.FactionID != nil {
			factionIDs = append(factionIDs, *a.FactionID)
		}
	}
	names := i.names.FactionNames(ctx, factionIDs)
	for j := range affs {
		if affs[j].FactionID != nil {
			affs[j].FactionName = names[*affs[j].FactionID]
		}
	}
	return AffiliationsOutput{Affiliations: affs}, nil
}

// --- list_character_corporation_history (public) ---

type CorporationHistoryEntry struct {
	CorporationID int64     `json:"corporationId"`
	RecordID      int64     `json:"recordId"`
	StartDate     time.Time `json:"startDate"`
	IsDeleted     *bool     `json:"isDeleted,omitempty"`
}

type CorporationHistoryInput struct {
	CharacterID int64 `json:"characterId" jsonschema:"the character ID to look up"`
}

type CorporationHistoryOutput struct {
	CharacterID int64                     `json:"characterId"`
	History     []CorporationHistoryEntry `json:"history"`
}

// CorporationHistory lists the corporations any character has been in.
func (i *Info) CorporationHistory(ctx context.Context, in CorporationHistoryInput) (CorporationHistoryOutput, error) {
	raw, err := i.openPublic().CharacterCorporationHistory(ctx, in.CharacterID)
	if err != nil {
		return CorporationHistoryOutput{}, fmt.Errorf("list character corporation history: %w", err)
	}
	history := make([]CorporationHistoryEntry, len(raw))
	for j, h := range raw {
		history[j] = CorporationHistoryEntry{CorporationID: h.CorporationId, RecordID: h.RecordId, StartDate: h.StartDate, IsDeleted: h.IsDeleted}
	}
	return CorporationHistoryOutput{CharacterID: in.CharacterID, History: history}, nil
}

// --- get_character_portrait (public) ---

type PortraitInput struct {
	CharacterID int64 `json:"characterId" jsonschema:"the character ID to look up"`
}

type PortraitOutput struct {
	CharacterID int64   `json:"characterId"`
	Px64x64     *string `json:"px64x64,omitempty"`
	Px128x128   *string `json:"px128x128,omitempty"`
	Px256x256   *string `json:"px256x256,omitempty"`
	Px512x512   *string `json:"px512x512,omitempty"`
}

// Portrait returns any character's portrait URLs.
func (i *Info) Portrait(ctx context.Context, in PortraitInput) (PortraitOutput, error) {
	portrait, err := i.openPublic().CharacterPortrait(ctx, in.CharacterID)
	if err != nil {
		return PortraitOutput{}, fmt.Errorf("get character portrait: %w", err)
	}
	return PortraitOutput{
		CharacterID: in.CharacterID, Px64x64: portrait.Px64x64, Px128x128: portrait.Px128x128,
		Px256x256: portrait.Px256x256, Px512x512: portrait.Px512x512,
	}, nil
}

// --- list_character_agents_research (private) ---

type AgentResearch struct {
	AgentID         int64     `json:"agentId"`
	SkillTypeID     int64     `json:"skillTypeId"`
	SkillTypeName   string    `json:"skillTypeName,omitempty"`
	PointsPerDay    float64   `json:"pointsPerDay"`
	RemainderPoints float64   `json:"remainderPoints"`
	StartedAt       time.Time `json:"startedAt"`
}

type AgentsResearchInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type AgentsResearchOutput struct {
	CharacterID int32           `json:"characterId"`
	Agents      []AgentResearch `json:"agents"`
}

// AgentsResearch lists a logged-in character's research agents, naming the
// skill each one researches.
func (i *Info) AgentsResearch(ctx context.Context, in AgentsResearchInput) (AgentsResearchOutput, error) {
	const what = "list character agents research"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return AgentsResearchOutput{}, err
	}
	raw, err := client.CharacterAgentsResearch(ctx)
	if err != nil {
		return AgentsResearchOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	agents := make([]AgentResearch, len(raw))
	ids := make([]int64, len(raw))
	for j, a := range raw {
		agents[j] = AgentResearch{AgentID: a.AgentId, SkillTypeID: a.SkillTypeId, PointsPerDay: a.PointsPerDay, RemainderPoints: a.RemainderPoints, StartedAt: a.StartedAt}
		ids[j] = a.SkillTypeId
	}
	names := i.types.TypeNames(ctx, ids)
	for j := range agents {
		agents[j].SkillTypeName = names[agents[j].SkillTypeID]
	}
	return AgentsResearchOutput{CharacterID: in.CharacterID, Agents: agents}, nil
}

// --- list_character_medals (private) ---

type MedalGraphic struct {
	Graphic string `json:"graphic"`
	Layer   int64  `json:"layer"`
	Part    int64  `json:"part"`
	Color   *int64 `json:"color,omitempty"`
}

type Medal struct {
	MedalID       int64          `json:"medalId"`
	CorporationID int64          `json:"corporationId"`
	IssuerID      int64          `json:"issuerId"`
	Date          time.Time      `json:"date"`
	Description   string         `json:"description"`
	Reason        string         `json:"reason"`
	Status        string         `json:"status"`
	Title         string         `json:"title"`
	Graphics      []MedalGraphic `json:"graphics"`
}

type MedalsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type MedalsOutput struct {
	CharacterID int32   `json:"characterId"`
	Medals      []Medal `json:"medals"`
}

// Medals lists the medals a logged-in character has been given.
func (i *Info) Medals(ctx context.Context, in MedalsInput) (MedalsOutput, error) {
	const what = "list character medals"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return MedalsOutput{}, err
	}
	raw, err := client.CharacterMedals(ctx)
	if err != nil {
		return MedalsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	medals := make([]Medal, len(raw))
	for j, m := range raw {
		graphics := make([]MedalGraphic, len(m.Graphics))
		for k, g := range m.Graphics {
			graphics[k] = MedalGraphic{Graphic: g.Graphic, Layer: g.Layer, Part: g.Part, Color: g.Color}
		}
		medals[j] = Medal{
			MedalID: m.MedalId, CorporationID: m.CorporationId, IssuerID: m.IssuerId, Date: m.Date,
			Description: m.Description, Reason: m.Reason, Status: m.Status, Title: m.Title, Graphics: graphics,
		}
	}
	return MedalsOutput{CharacterID: in.CharacterID, Medals: medals}, nil
}

// --- list_character_notifications (private) ---

type Notification struct {
	NotificationID int64     `json:"notificationId"`
	SenderID       int64     `json:"senderId"`
	SenderType     string    `json:"senderType"`
	Type           string    `json:"type"`
	Timestamp      time.Time `json:"timestamp"`
	IsRead         *bool     `json:"isRead,omitempty"`
	Text           *string   `json:"text,omitempty"`
}

type NotificationsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type NotificationsOutput struct {
	CharacterID   int32          `json:"characterId"`
	Notifications []Notification `json:"notifications"`
}

// Notifications lists a logged-in character's notifications.
func (i *Info) Notifications(ctx context.Context, in NotificationsInput) (NotificationsOutput, error) {
	const what = "list character notifications"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return NotificationsOutput{}, err
	}
	raw, err := client.CharacterNotifications(ctx)
	if err != nil {
		return NotificationsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	notifications := make([]Notification, len(raw))
	for j, n := range raw {
		notifications[j] = Notification{NotificationID: n.NotificationId, SenderID: n.SenderId, SenderType: n.SenderType, Type: n.Type, Timestamp: n.Timestamp, IsRead: n.IsRead, Text: n.Text}
	}
	return NotificationsOutput{CharacterID: in.CharacterID, Notifications: notifications}, nil
}

// --- list_character_notification_contacts (private) ---

type ContactNotification struct {
	NotificationID    int64     `json:"notificationId"`
	SenderCharacterID int64     `json:"senderCharacterId"`
	SendDate          time.Time `json:"sendDate"`
	StandingLevel     float64   `json:"standingLevel"`
	Message           string    `json:"message"`
}

type NotificationContactsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type NotificationContactsOutput struct {
	CharacterID   int32                 `json:"characterId"`
	Notifications []ContactNotification `json:"notifications"`
}

// NotificationContacts lists the notifications a logged-in character got from
// others adding them as a contact.
func (i *Info) NotificationContacts(ctx context.Context, in NotificationContactsInput) (NotificationContactsOutput, error) {
	const what = "list character notification contacts"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return NotificationContactsOutput{}, err
	}
	raw, err := client.CharacterNotificationContacts(ctx)
	if err != nil {
		return NotificationContactsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	notifications := make([]ContactNotification, len(raw))
	for j, n := range raw {
		notifications[j] = ContactNotification{NotificationID: n.NotificationId, SenderCharacterID: n.SenderCharacterId, SendDate: n.SendDate, StandingLevel: n.StandingLevel, Message: n.Message}
	}
	return NotificationContactsOutput{CharacterID: in.CharacterID, Notifications: notifications}, nil
}

// --- get_character_roles (private) ---

type RolesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type RolesOutput struct {
	CharacterID  int32    `json:"characterId"`
	Roles        []string `json:"roles,omitempty"`
	RolesAtBase  []string `json:"rolesAtBase,omitempty"`
	RolesAtHq    []string `json:"rolesAtHq,omitempty"`
	RolesAtOther []string `json:"rolesAtOther,omitempty"`
}

// Roles returns a logged-in character's roles in its corporation.
func (i *Info) Roles(ctx context.Context, in RolesInput) (RolesOutput, error) {
	const what = "get character roles"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return RolesOutput{}, err
	}
	roles, err := client.CharacterRoles(ctx)
	if err != nil {
		return RolesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return RolesOutput{CharacterID: in.CharacterID, Roles: roles.Roles, RolesAtBase: roles.RolesAtBase, RolesAtHq: roles.RolesAtHq, RolesAtOther: roles.RolesAtOther}, nil
}

// --- list_character_standings (private) ---

type Standing struct {
	FromID   int64   `json:"fromId"`
	FromType string  `json:"fromType"`
	Standing float64 `json:"standing"`
}

type StandingsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type StandingsOutput struct {
	CharacterID int32      `json:"characterId"`
	Standings   []Standing `json:"standings"`
}

// Standings lists a logged-in character's standings with agents, NPC
// corporations and factions.
func (i *Info) Standings(ctx context.Context, in StandingsInput) (StandingsOutput, error) {
	const what = "list character standings"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return StandingsOutput{}, err
	}
	raw, err := client.CharacterStandings(ctx)
	if err != nil {
		return StandingsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	standings := make([]Standing, len(raw))
	for j, s := range raw {
		standings[j] = Standing{FromID: s.FromId, FromType: s.FromType, Standing: s.Standing}
	}
	return StandingsOutput{CharacterID: in.CharacterID, Standings: standings}, nil
}

// --- list_character_titles (private) ---

type Title struct {
	TitleID *int64  `json:"titleId,omitempty"`
	Name    *string `json:"name,omitempty"`
}

type TitlesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type TitlesOutput struct {
	CharacterID int32   `json:"characterId"`
	Titles      []Title `json:"titles"`
}

// Titles lists the corporation titles a logged-in character holds.
func (i *Info) Titles(ctx context.Context, in TitlesInput) (TitlesOutput, error) {
	const what = "list character titles"
	client, err := i.open(ctx, in.CharacterID, what)
	if err != nil {
		return TitlesOutput{}, err
	}
	raw, err := client.CharacterTitles(ctx)
	if err != nil {
		return TitlesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	titles := make([]Title, len(raw))
	for j, t := range raw {
		titles[j] = Title{TitleID: t.TitleId, Name: t.Name}
	}
	return TitlesOutput{CharacterID: in.CharacterID, Titles: titles}, nil
}
