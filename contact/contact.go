// Package contact answers questions about EVE contacts and changes a
// character's contact list: the contacts and contact labels of a logged-in
// character, a corporation or an alliance, and adding, updating and removing a
// character's contacts. Its operations are exposed by the MCP server and the
// CLI through operation.Operation.
package contact

import (
	"context"
	"fmt"
	"slices"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character. The
// three writes change state on EVE's server.
type characterESI interface {
	characterContactsESI
	corporationContactsESI
	allianceContactsESI
	CharacterContactLabels(ctx context.Context) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error)
	CorporationContactLabels(ctx context.Context, corporationID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error)
	AllianceContactLabels(ctx context.Context, allianceID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error)
	AddCharacterContacts(ctx context.Context, contactIDs []int64, standing float64, labelIDs []int64, watched bool) ([]int64, error)
	UpdateCharacterContacts(ctx context.Context, contactIDs []int64, standing float64, labelIDs []int64, watched bool) error
	RemoveCharacterContacts(ctx context.Context, contactIDs []int64) error
}

// characterContactsESI is the ESI call ListCharacter makes.
type characterContactsESI interface {
	CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
}

// corporationContactsESI is the ESI call ListCorporation makes.
type corporationContactsESI interface {
	CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
}

// allianceContactsESI is the ESI call ListAlliance makes.
type allianceContactsESI interface {
	AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the contact operations.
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
		operation.New("list_character_contacts",
			"List a logged-in EVE Online character's contacts.",
			operation.Read, s.CharacterContacts),
		operation.New("list_character_contact_labels",
			"List a logged-in EVE Online character's contact labels.",
			operation.Read, s.CharacterLabels),
		operation.New("list_corporation_contacts",
			"List a corporation's contacts, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationContacts),
		operation.New("list_corporation_contact_labels",
			"List a corporation's contact labels, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationLabels),
		operation.New("list_alliance_contacts",
			"List an alliance's contacts, using a logged-in character's roles to authorize.",
			operation.Read, s.AllianceContacts),
		operation.New("list_alliance_contact_labels",
			"List an alliance's contact labels, using a logged-in character's roles to authorize.",
			operation.Read, s.AllianceLabels),
		operation.New("add_character_contacts",
			"Add contacts to a character's contact list with a given standing — this creates new contacts on EVE's server.",
			operation.Write, s.Add),
		operation.New("update_character_contacts",
			"Update the standing/label/watched status of existing contacts — this changes state on EVE's server.",
			operation.Write, s.Update),
		operation.New("remove_character_contacts",
			"Remove contacts from a character's contact list — this deletes contacts on EVE's server.",
			operation.Write, s.Remove),
	}
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// Contact is one contact entry, shared by character/corporation/alliance listings.
type Contact struct {
	ContactID   int64   `json:"contactId"`
	ContactType string  `json:"contactType"`
	Standing    float64 `json:"standing"`
	IsBlocked   *bool   `json:"isBlocked,omitempty"`
	IsWatched   *bool   `json:"isWatched,omitempty"`
	LabelIDs    []int64 `json:"labelIds,omitempty"`
}

// Label is one contact label, shared by character/corporation/alliance listings.
type Label struct {
	LabelID   int64  `json:"labelId"`
	LabelName string `json:"labelName"`
}

// ListCharacter returns one page of a character's contacts. The route planner
// reads standings through it too.
func ListCharacter(ctx context.Context, client characterContactsESI, page int32) ([]Contact, int32, error) {
	contacts, totalPages, err := client.CharacterContacts(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Contact, len(contacts))
	for i, c := range contacts {
		out[i] = Contact{ContactID: c.ContactId, ContactType: c.ContactType, Standing: c.Standing, IsBlocked: c.IsBlocked, IsWatched: c.IsWatched, LabelIDs: c.LabelIds}
	}
	return out, totalPages, nil
}

// ListCorporation returns one page of a corporation's contacts. The route
// planner reads standings through it too.
func ListCorporation(ctx context.Context, client corporationContactsESI, corporationID int64, page int32) ([]Contact, int32, error) {
	contacts, totalPages, err := client.CorporationContacts(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Contact, len(contacts))
	for i, c := range contacts {
		out[i] = Contact{ContactID: c.ContactId, ContactType: c.ContactType, Standing: c.Standing, IsWatched: c.IsWatched, LabelIDs: c.LabelIds}
	}
	return out, totalPages, nil
}

// ListAlliance returns one page of an alliance's contacts. The route planner
// reads standings through it too.
func ListAlliance(ctx context.Context, client allianceContactsESI, allianceID int64, page int32) ([]Contact, int32, error) {
	contacts, totalPages, err := client.AllianceContacts(ctx, allianceID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Contact, len(contacts))
	for i, c := range contacts {
		out[i] = Contact{ContactID: c.ContactId, ContactType: c.ContactType, Standing: c.Standing, LabelIDs: c.LabelIds}
	}
	return out, totalPages, nil
}

func labels(in []esiapi.AlliancesAllianceIdContactsLabelsGetInner) []Label {
	out := make([]Label, len(in))
	for i, l := range in {
		out[i] = Label{LabelID: l.LabelId, LabelName: l.LabelName}
	}
	return out
}

// --- list_character_contacts ---

type CharacterContactsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CharacterContactsOutput struct {
	CharacterID int32     `json:"characterId"`
	Page        int32     `json:"page"`
	TotalPages  int32     `json:"totalPages"`
	Contacts    []Contact `json:"contacts"`
}

// CharacterContacts lists one page of a character's contacts.
func (s *Service) CharacterContacts(ctx context.Context, in CharacterContactsInput) (CharacterContactsOutput, error) {
	const what = "list character contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterContactsOutput{}, err
	}
	contacts, totalPages, err := ListCharacter(ctx, client, in.Page)
	if err != nil {
		return CharacterContactsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CharacterContactsOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Contacts: contacts}, nil
}

// --- list_character_contact_labels ---

type CharacterLabelsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type CharacterLabelsOutput struct {
	CharacterID int32   `json:"characterId"`
	Labels      []Label `json:"labels"`
}

// CharacterLabels lists a character's contact labels.
func (s *Service) CharacterLabels(ctx context.Context, in CharacterLabelsInput) (CharacterLabelsOutput, error) {
	const what = "list character contact labels"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterLabelsOutput{}, err
	}
	found, err := client.CharacterContactLabels(ctx)
	if err != nil {
		return CharacterLabelsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CharacterLabelsOutput{CharacterID: in.CharacterID, Labels: labels(found)}, nil
}

// --- list_corporation_contacts ---

type CorporationContactsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CorporationContactsOutput struct {
	CharacterID   int32     `json:"characterId"`
	CorporationID int64     `json:"corporationId"`
	Page          int32     `json:"page"`
	TotalPages    int32     `json:"totalPages"`
	Contacts      []Contact `json:"contacts"`
}

// CorporationContacts lists one page of a corporation's contacts.
func (s *Service) CorporationContacts(ctx context.Context, in CorporationContactsInput) (CorporationContactsOutput, error) {
	const what = "list corporation contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationContactsOutput{}, err
	}
	contacts, totalPages, err := ListCorporation(ctx, client, in.CorporationID, in.Page)
	if err != nil {
		return CorporationContactsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationContactsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Contacts: contacts}, nil
}

// --- list_corporation_contact_labels ---

type CorporationLabelsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type CorporationLabelsOutput struct {
	CharacterID   int32   `json:"characterId"`
	CorporationID int64   `json:"corporationId"`
	Labels        []Label `json:"labels"`
}

// CorporationLabels lists a corporation's contact labels.
func (s *Service) CorporationLabels(ctx context.Context, in CorporationLabelsInput) (CorporationLabelsOutput, error) {
	const what = "list corporation contact labels"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationLabelsOutput{}, err
	}
	found, err := client.CorporationContactLabels(ctx, in.CorporationID)
	if err != nil {
		return CorporationLabelsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationLabelsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Labels: labels(found)}, nil
}

// --- list_alliance_contacts ---

type AllianceContactsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	AllianceID  int64 `json:"allianceId" jsonschema:"the alliance ID to look up"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type AllianceContactsOutput struct {
	CharacterID int32     `json:"characterId"`
	AllianceID  int64     `json:"allianceId"`
	Page        int32     `json:"page"`
	TotalPages  int32     `json:"totalPages"`
	Contacts    []Contact `json:"contacts"`
}

// AllianceContacts lists one page of an alliance's contacts.
func (s *Service) AllianceContacts(ctx context.Context, in AllianceContactsInput) (AllianceContactsOutput, error) {
	const what = "list alliance contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return AllianceContactsOutput{}, err
	}
	contacts, totalPages, err := ListAlliance(ctx, client, in.AllianceID, in.Page)
	if err != nil {
		return AllianceContactsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return AllianceContactsOutput{CharacterID: in.CharacterID, AllianceID: in.AllianceID, Page: pageShown(in.Page), TotalPages: totalPages, Contacts: contacts}, nil
}

// --- list_alliance_contact_labels ---

type AllianceLabelsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	AllianceID  int64 `json:"allianceId" jsonschema:"the alliance ID to look up"`
}

type AllianceLabelsOutput struct {
	CharacterID int32   `json:"characterId"`
	AllianceID  int64   `json:"allianceId"`
	Labels      []Label `json:"labels"`
}

// AllianceLabels lists an alliance's contact labels.
func (s *Service) AllianceLabels(ctx context.Context, in AllianceLabelsInput) (AllianceLabelsOutput, error) {
	const what = "list alliance contact labels"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return AllianceLabelsOutput{}, err
	}
	found, err := client.AllianceContactLabels(ctx, in.AllianceID)
	if err != nil {
		return AllianceLabelsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return AllianceLabelsOutput{CharacterID: in.CharacterID, AllianceID: in.AllianceID, Labels: labels(found)}, nil
}

// --- add_character_contacts (write) ---

type AddInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	ContactIDs  []int64 `json:"contactIds" jsonschema:"character/corporation/alliance IDs to add as contacts"`
	Standing    float64 `json:"standing" jsonschema:"standing to assign, from -10.0 to 10.0"`
	LabelIDs    []int64 `json:"labelIds,omitempty" jsonschema:"label IDs to apply, from {{op list_character_contact_labels}}"`
	Watched     bool    `json:"watched,omitempty" jsonschema:"whether to watch these contacts"`
}

type AddOutput struct {
	CharacterID     int32   `json:"characterId"`
	AddedContactIDs []int64 `json:"addedContactIds"`
}

// Add adds contacts to a character's contact list. It changes state on EVE's
// server.
func (s *Service) Add(ctx context.Context, in AddInput) (AddOutput, error) {
	const what = "add character contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return AddOutput{}, err
	}
	added, err := client.AddCharacterContacts(ctx, in.ContactIDs, in.Standing, in.LabelIDs, in.Watched)
	if err != nil {
		return AddOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return AddOutput{CharacterID: in.CharacterID, AddedContactIDs: added}, nil
}

// --- update_character_contacts (write) ---

type UpdateInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	ContactIDs  []int64 `json:"contactIds" jsonschema:"contact IDs to update"`
	Standing    float64 `json:"standing" jsonschema:"new standing to assign, from -10.0 to 10.0"`
	LabelIDs    []int64 `json:"labelIds,omitempty" jsonschema:"label IDs to apply; omit to keep each contact's current labels"`
	Watched     *bool   `json:"watched,omitempty" jsonschema:"whether to watch these contacts; omit to keep each contact's current setting"`
}

type UpdateOutput struct {
	CharacterID int32   `json:"characterId"`
	ContactIDs  []int64 `json:"contactIds"`
}

// Update changes the standing, labels and watched flag of existing contacts.
// EVE's update replaces all three, so labels or a watched flag left out of in
// are read first and sent back unchanged, in one write per distinct
// combination. It changes state on EVE's server.
func (s *Service) Update(ctx context.Context, in UpdateInput) (UpdateOutput, error) {
	const what = "update character contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return UpdateOutput{}, err
	}
	batches, err := updateBatches(ctx, client, in)
	if err != nil {
		return UpdateOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	var updated []int64
	for _, b := range batches {
		if err := client.UpdateCharacterContacts(ctx, b.contactIDs, in.Standing, b.labelIDs, b.watched); err != nil {
			if len(updated) > 0 {
				return UpdateOutput{}, fmt.Errorf("%s: contacts %v were updated, the rest were not: %w", what, updated, err)
			}
			return UpdateOutput{}, fmt.Errorf("%s: %w", what, err)
		}
		updated = append(updated, b.contactIDs...)
	}
	return UpdateOutput{CharacterID: in.CharacterID, ContactIDs: in.ContactIDs}, nil
}

// updateBatch is contacts that one update call can cover: they get the same
// labels and watched flag.
type updateBatch struct {
	contactIDs []int64
	labelIDs   []int64
	watched    bool
}

// updateBatches groups in's contacts by the labels and watched flag to send,
// reading the contacts' current values only when in leaves one out.
func updateBatches(ctx context.Context, client characterContactsESI, in UpdateInput) ([]updateBatch, error) {
	if in.Watched != nil && in.LabelIDs != nil {
		return []updateBatch{{contactIDs: in.ContactIDs, labelIDs: in.LabelIDs, watched: *in.Watched}}, nil
	}
	contacts, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]Contact, int32, error) {
		return ListCharacter(ctx, client, page)
	})
	if err != nil {
		return nil, fmt.Errorf("read current labels and watched flags: %w", err)
	}
	current := make(map[int64]Contact, len(contacts))
	for _, c := range contacts {
		current[c.ContactID] = c
	}
	var batches []updateBatch
	for _, id := range in.ContactIDs {
		c, ok := current[id]
		if !ok {
			return nil, operation.BadInput(fmt.Errorf("%d is not in the character's contacts; nothing was changed", id))
		}
		labels, watched := in.LabelIDs, c.IsWatched != nil && *c.IsWatched
		if labels == nil {
			labels = slices.Sorted(slices.Values(c.LabelIDs))
		}
		if in.Watched != nil {
			watched = *in.Watched
		}
		i := slices.IndexFunc(batches, func(b updateBatch) bool { return b.watched == watched && slices.Equal(b.labelIDs, labels) })
		if i < 0 {
			i = len(batches)
			batches = append(batches, updateBatch{labelIDs: labels, watched: watched})
		}
		batches[i].contactIDs = append(batches[i].contactIDs, id)
	}
	return batches, nil
}

// --- remove_character_contacts (write) ---

type RemoveInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	ContactIDs  []int64 `json:"contactIds" jsonschema:"contact IDs to remove"`
}

type RemoveOutput struct {
	CharacterID       int32   `json:"characterId"`
	RemovedContactIDs []int64 `json:"removedContactIds"`
}

// Remove removes contacts from a character's contact list. It deletes
// contacts on EVE's server.
func (s *Service) Remove(ctx context.Context, in RemoveInput) (RemoveOutput, error) {
	const what = "remove character contacts"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return RemoveOutput{}, err
	}
	if err := client.RemoveCharacterContacts(ctx, in.ContactIDs); err != nil {
		return RemoveOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return RemoveOutput{CharacterID: in.CharacterID, RemovedContactIDs: in.ContactIDs}, nil
}
