// Package mail answers questions about a logged-in character's EVE mail and
// changes it: listing and reading mail, sending, updating and deleting it,
// managing mail labels, listing mailing lists and pricing a CSPA charge. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package mail

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character. Send,
// Create, Update and Delete change state on EVE's server.
type characterESI interface {
	CharacterMailHeaders(ctx context.Context, labelIDs []int64, lastMailID int64) ([]esiapi.CharactersCharacterIdMailGetInner, error)
	CharacterMailLabels(ctx context.Context) (*esiapi.CharactersCharacterIdMailLabelsGet, error)
	CharacterMailLists(ctx context.Context) ([]esiapi.CharactersCharacterIdMailListsGetInner, error)
	CharacterMail(ctx context.Context, mailID int64) (*esiapi.CharactersCharacterIdMailMailIdGet, error)
	SendCharacterMail(ctx context.Context, subject, body string, recipients []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner, approvedCost *int64) (int64, error)
	CreateCharacterMailLabel(ctx context.Context, name string, color *string) (int64, error)
	UpdateCharacterMail(ctx context.Context, mailID int64, labels []int64, read *bool) error
	DeleteCharacterMail(ctx context.Context, mailID int64) error
	DeleteCharacterMailLabel(ctx context.Context, labelID int64) error
	CharacterCSPACost(ctx context.Context, targetCharacterIDs []int64) (float64, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the mail operations.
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
		operation.New("list_character_mail",
			"List a logged-in EVE Online character's recent mail headers, optionally filtered by label and paged backwards via a mail ID cursor.",
			operation.Read, s.List),
		operation.New("get_character_mail_labels",
			"Get a logged-in EVE Online character's mail labels and unread counts.",
			operation.Read, s.Labels),
		operation.New("list_character_mail_lists",
			"List the mailing lists a logged-in EVE Online character is subscribed to.",
			operation.Read, s.Lists),
		operation.New("get_character_mail",
			"Get the full body and recipients of one of a logged-in EVE Online character's mails.",
			operation.Read, s.Get),
		operation.New("send_character_mail",
			"Send a new mail as a logged-in EVE Online character. This changes state on EVE's server.",
			operation.Write, s.Send),
		operation.New("create_character_mail_label",
			"Create a new mail label for a logged-in EVE Online character. This changes state on EVE's server.",
			operation.Write, s.CreateLabel),
		operation.New("update_character_mail",
			"Update the read status and/or labels of one of a logged-in EVE Online character's mails. This changes state on EVE's server.",
			operation.Write, s.Update),
		operation.New("delete_character_mail",
			"Delete one of a logged-in EVE Online character's mails. This changes state on EVE's server.",
			operation.Write, s.Delete),
		operation.New("delete_character_mail_label",
			"Delete one of a logged-in EVE Online character's mail labels. This changes state on EVE's server.",
			operation.Write, s.DeleteLabel),
		operation.New("get_character_cspa_cost",
			"Calculate the CSPA charge cost for a logged-in character to contact a set of target characters.",
			operation.Read, s.CSPACost),
	}
}

// MailRecipient is shared by list_character_mail and get_character_mail's outputs since ESI
// returns the exact same generated recipient shape from both endpoints
// (PostCharactersCharacterIdMailRequestRecipientsInner -- yes, the "Post" name even though this
// usage is read-only; verified from the generated model files, not a project typo, same class of
// quirk as KillmailRef's naming). RecipientType is a plain string, not a generated enum type --
// ESI documents its values (character/corporation/alliance/mailing_list) but goesi-openapi
// doesn't generate a Go enum for it, so this facade doesn't invent one either. This is NOT the
// self-referential-type trap from Killmails: it's a flat struct with a discriminator string
// field, not a oneOf/polymorphic or nested-tree shape.
type MailRecipient struct {
	RecipientID   int64  `json:"recipientId"`
	RecipientType string `json:"recipientType"`
}

func toMailRecipients(recipients []esiapi.PostCharactersCharacterIdMailRequestRecipientsInner) []MailRecipient {
	out := make([]MailRecipient, len(recipients))
	for i, r := range recipients {
		out[i] = MailRecipient{RecipientID: r.RecipientId, RecipientType: r.RecipientType}
	}
	return out
}

// --- list_character_mail ---

// MailHeader mirrors CharactersCharacterIdMailGetInner. Every field is a pointer because ESI
// itself marks every field of this response optional (verified from the generated model, not
// assumed) -- e.g. IsRead/Subject can be genuinely absent on some mail headers.
type MailHeader struct {
	MailID     *int64          `json:"mailId,omitempty"`
	From       *int64          `json:"from,omitempty"`
	Subject    *string         `json:"subject,omitempty"`
	Timestamp  *time.Time      `json:"timestamp,omitempty"`
	IsRead     *bool           `json:"isRead,omitempty"`
	Labels     []int64         `json:"labels,omitempty"`
	Recipients []MailRecipient `json:"recipients,omitempty"`
}

func toMailHeaders(headers []esiapi.CharactersCharacterIdMailGetInner) []MailHeader {
	out := make([]MailHeader, len(headers))
	for i, h := range headers {
		out[i] = MailHeader{
			MailID: h.MailId, From: h.From, Subject: h.Subject, Timestamp: h.Timestamp,
			IsRead: h.IsRead, Labels: h.Labels, Recipients: toMailRecipients(h.Recipients),
		}
	}
	return out
}

// minMailID returns the lowest non-nil MailID across headers, for ListOutput's
// NextLastMailID -- see that field's own doc comment for why.
func minMailID(headers []MailHeader) *int64 {
	var min *int64
	for _, h := range headers {
		if h.MailID == nil {
			continue
		}
		if min == nil || *h.MailID < *min {
			min = h.MailID
		}
	}
	return min
}

// ListInput is list_character_mail's input.
type ListInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	LabelIDs    []int64 `json:"labelIds,omitempty" jsonschema:"only return mail carrying at least one of these label IDs; omit for no label filter"`
	LastMailID  int64   `json:"lastMailId,omitempty" jsonschema:"page backwards through older mail: omit for the most recent mail, or pass the previous call's nextLastMailId to fetch the next older batch"`
}

// ListOutput's pagination is ESI's own cursor scheme, not this project's usual
// page/totalPages shape (see esi/mail.go's package doc for why) -- there is no total count or
// page number to report, only "here's where to resume paging backwards from".
type ListOutput struct {
	CharacterID    int32        `json:"characterId"`
	Mail           []MailHeader `json:"mail"`
	NextLastMailID *int64       `json:"nextLastMailId,omitempty"`
}

// List lists a character's recent mail headers.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list character mail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	found, err := client.CharacterMailHeaders(ctx, in.LabelIDs, in.LastMailID)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	headers := toMailHeaders(found)
	return ListOutput{CharacterID: in.CharacterID, Mail: headers, NextLastMailID: minMailID(headers)}, nil
}

// --- get_character_mail_labels ---

// MailLabel is one of a character's mail labels.
type MailLabel struct {
	LabelID     *int64  `json:"labelId,omitempty"`
	Name        *string `json:"name,omitempty"`
	Color       *string `json:"color,omitempty"`
	UnreadCount *int64  `json:"unreadCount,omitempty"`
}

// LabelsInput is get_character_mail_labels's input.
type LabelsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// LabelsOutput is get_character_mail_labels's result.
type LabelsOutput struct {
	CharacterID      int32       `json:"characterId"`
	Labels           []MailLabel `json:"labels"`
	TotalUnreadCount *int64      `json:"totalUnreadCount,omitempty"`
}

// Labels returns a character's mail labels and unread counts.
func (s *Service) Labels(ctx context.Context, in LabelsInput) (LabelsOutput, error) {
	const what = "get character mail labels"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return LabelsOutput{}, err
	}
	labels, err := client.CharacterMailLabels(ctx)
	if err != nil {
		return LabelsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MailLabel, len(labels.Labels))
	for i, l := range labels.Labels {
		out[i] = MailLabel{LabelID: l.LabelId, Name: l.Name, Color: l.Color, UnreadCount: l.UnreadCount}
	}
	return LabelsOutput{CharacterID: in.CharacterID, Labels: out, TotalUnreadCount: labels.TotalUnreadCount}, nil
}

// --- list_character_mail_lists ---

// MailList mirrors CharactersCharacterIdMailListsGetInner, whose two fields are both required
// (non-pointer) in the generated model -- verified from source, unlike MailHeader's all-optional
// fields above.
type MailList struct {
	MailingListID int64  `json:"mailingListId"`
	Name          string `json:"name"`
}

// ListsInput is list_character_mail_lists's input.
type ListsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// ListsOutput is list_character_mail_lists's result.
type ListsOutput struct {
	CharacterID int32      `json:"characterId"`
	MailLists   []MailList `json:"mailLists"`
}

// Lists lists the mailing lists a character is subscribed to.
func (s *Service) Lists(ctx context.Context, in ListsInput) (ListsOutput, error) {
	const what = "list character mail lists"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListsOutput{}, err
	}
	lists, err := client.CharacterMailLists(ctx)
	if err != nil {
		return ListsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]MailList, len(lists))
	for i, l := range lists {
		out[i] = MailList{MailingListID: l.MailingListId, Name: l.Name}
	}
	return ListsOutput{CharacterID: in.CharacterID, MailLists: out}, nil
}

// --- get_character_mail ---

// GetInput is get_character_mail's input.
type GetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	MailID      int64 `json:"mailId" jsonschema:"the mail ID, from a {{op list_character_mail}} result"`
}

// GetOutput is get_character_mail's result.
type GetOutput struct {
	CharacterID int32           `json:"characterId"`
	MailID      int64           `json:"mailId"`
	From        *int64          `json:"from,omitempty"`
	Subject     *string         `json:"subject,omitempty"`
	Body        *string         `json:"body,omitempty"`
	Timestamp   *time.Time      `json:"timestamp,omitempty"`
	Read        *bool           `json:"read,omitempty"`
	Labels      []int64         `json:"labels,omitempty"`
	Recipients  []MailRecipient `json:"recipients,omitempty"`
}

// Get returns one mail's body and recipients.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	const what = "get character mail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetOutput{}, err
	}
	mail, err := client.CharacterMail(ctx, in.MailID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return GetOutput{
		CharacterID: in.CharacterID, MailID: in.MailID, Body: mail.Body, From: mail.From, Subject: mail.Subject,
		Timestamp: mail.Timestamp, Read: mail.Read, Labels: mail.Labels, Recipients: toMailRecipients(mail.Recipients),
	}, nil
}

// --- send_character_mail ---

// MailRecipientInput is send_character_mail's input counterpart to MailRecipient -- same split
// as fitting.Item/fitting.ItemInput.
type MailRecipientInput struct {
	RecipientID   int64  `json:"recipientId" jsonschema:"the recipient's character, corporation, alliance, or mailing list ID"`
	RecipientType string `json:"recipientType" jsonschema:"one of: character, corporation, alliance, mailing_list"`
}

// SendInput is send_character_mail's input.
type SendInput struct {
	CharacterID  int32                `json:"characterId" jsonschema:"the character ID to check"`
	Subject      string               `json:"subject" jsonschema:"the mail's subject line"`
	Body         string               `json:"body" jsonschema:"the mail's body"`
	Recipients   []MailRecipientInput `json:"recipients" jsonschema:"who to send the mail to"`
	ApprovedCost *int64               `json:"approvedCost,omitempty" jsonschema:"pre-approved CSPA charge cost; omit unless sending through a mailing list that requires it (see {{op get_character_cspa_cost}})"`
}

// SendOutput is send_character_mail's result.
type SendOutput struct {
	CharacterID int32 `json:"characterId"`
	MailID      int64 `json:"mailId"`
}

// Send sends a new mail. It changes state on EVE's server.
func (s *Service) Send(ctx context.Context, in SendInput) (SendOutput, error) {
	const what = "send character mail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return SendOutput{}, err
	}
	recipients := make([]esiapi.PostCharactersCharacterIdMailRequestRecipientsInner, len(in.Recipients))
	for i, r := range in.Recipients {
		recipients[i] = esiapi.PostCharactersCharacterIdMailRequestRecipientsInner{RecipientId: r.RecipientID, RecipientType: r.RecipientType}
	}
	mailID, err := client.SendCharacterMail(ctx, in.Subject, in.Body, recipients, in.ApprovedCost)
	if err != nil {
		return SendOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return SendOutput{CharacterID: in.CharacterID, MailID: mailID}, nil
}

// --- create_character_mail_label ---

// CreateLabelInput is create_character_mail_label's input.
type CreateLabelInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	Name        string  `json:"name" jsonschema:"the label's name"`
	Color       *string `json:"color,omitempty" jsonschema:"hex color for the label, e.g. #0000fe; omit to accept ESI's default"`
}

// CreateLabelOutput is create_character_mail_label's result.
type CreateLabelOutput struct {
	CharacterID int32 `json:"characterId"`
	LabelID     int64 `json:"labelId"`
}

// CreateLabel creates a mail label. It changes state on EVE's server.
func (s *Service) CreateLabel(ctx context.Context, in CreateLabelInput) (CreateLabelOutput, error) {
	const what = "create character mail label"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CreateLabelOutput{}, err
	}
	labelID, err := client.CreateCharacterMailLabel(ctx, in.Name, in.Color)
	if err != nil {
		return CreateLabelOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CreateLabelOutput{CharacterID: in.CharacterID, LabelID: labelID}, nil
}

// --- update_character_mail ---

// UpdateInput is update_character_mail's input.
type UpdateInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	MailID      int64   `json:"mailId" jsonschema:"the mail ID to update"`
	Labels      []int64 `json:"labels,omitempty" jsonschema:"replace the mail's label IDs with this set; omit to leave labels unchanged"`
	Read        *bool   `json:"read,omitempty" jsonschema:"mark the mail read (true) or unread (false); omit to leave read status unchanged"`
}

// UpdateOutput is update_character_mail's result.
type UpdateOutput struct {
	CharacterID int32 `json:"characterId"`
	MailID      int64 `json:"mailId"`
}

// Update changes a mail's read status and/or labels. It changes state on
// EVE's server.
func (s *Service) Update(ctx context.Context, in UpdateInput) (UpdateOutput, error) {
	const what = "update character mail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return UpdateOutput{}, err
	}
	if err := client.UpdateCharacterMail(ctx, in.MailID, in.Labels, in.Read); err != nil {
		return UpdateOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return UpdateOutput{CharacterID: in.CharacterID, MailID: in.MailID}, nil
}

// --- delete_character_mail ---

// DeleteInput is delete_character_mail's input.
type DeleteInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	MailID      int64 `json:"mailId" jsonschema:"the mail ID to delete"`
}

// DeleteOutput is delete_character_mail's result.
type DeleteOutput struct {
	CharacterID int32 `json:"characterId"`
	MailID      int64 `json:"mailId"`
}

// Delete deletes one mail. It changes state on EVE's server.
func (s *Service) Delete(ctx context.Context, in DeleteInput) (DeleteOutput, error) {
	const what = "delete character mail"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DeleteOutput{}, err
	}
	if err := client.DeleteCharacterMail(ctx, in.MailID); err != nil {
		return DeleteOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return DeleteOutput{CharacterID: in.CharacterID, MailID: in.MailID}, nil
}

// --- delete_character_mail_label ---

// DeleteLabelInput is delete_character_mail_label's input.
type DeleteLabelInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	LabelID     int64 `json:"labelId" jsonschema:"the label ID to delete"`
}

// DeleteLabelOutput is delete_character_mail_label's result.
type DeleteLabelOutput struct {
	CharacterID int32 `json:"characterId"`
	LabelID     int64 `json:"labelId"`
}

// DeleteLabel deletes one mail label. It changes state on EVE's server.
func (s *Service) DeleteLabel(ctx context.Context, in DeleteLabelInput) (DeleteLabelOutput, error) {
	const what = "delete character mail label"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return DeleteLabelOutput{}, err
	}
	if err := client.DeleteCharacterMailLabel(ctx, in.LabelID); err != nil {
		return DeleteLabelOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return DeleteLabelOutput{CharacterID: in.CharacterID, LabelID: in.LabelID}, nil
}

// --- get_character_cspa_cost ---

// CSPACostInput is get_character_cspa_cost's input.
type CSPACostInput struct {
	CharacterID        int32   `json:"characterId" jsonschema:"the character ID to check"`
	TargetCharacterIDs []int64 `json:"targetCharacterIds" jsonschema:"target character IDs to calculate CSPA cost for"`
}

// CSPACostOutput is get_character_cspa_cost's result.
type CSPACostOutput struct {
	CharacterID int32   `json:"characterId"`
	Cost        float64 `json:"cost"`
}

// CSPACost prices the CSPA charge for a character to contact a set of targets.
func (s *Service) CSPACost(ctx context.Context, in CSPACostInput) (CSPACostOutput, error) {
	const what = "get character cspa cost"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CSPACostOutput{}, err
	}
	cost, err := client.CharacterCSPACost(ctx, in.TargetCharacterIDs)
	if err != nil {
		return CSPACostOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CSPACostOutput{CharacterID: in.CharacterID, Cost: cost}, nil
}
