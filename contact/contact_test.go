package contact_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contact"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// fakeESI answers every contact call with fixed data and records what it was
// asked for, including each write.
type fakeESI struct {
	err error

	gotPage        int32
	gotCorporation int64
	gotAlliance    int64
	calls          []string

	gotIDs      []int64
	gotStanding float64
	gotLabels   []int64
	gotWatched  bool
}

func (f *fakeESI) CharacterContacts(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	f.calls, f.gotPage = append(f.calls, "CharacterContacts"), page
	blocked, watched := true, false
	return []esiapi.CharactersCharacterIdContactsGetInner{{ContactId: 1, ContactType: "character", Standing: 5.5, IsBlocked: &blocked, IsWatched: &watched, LabelIds: []int64{9}}}, 3, f.err
}

func (f *fakeESI) CorporationContacts(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error) {
	f.calls, f.gotCorporation, f.gotPage = append(f.calls, "CorporationContacts"), corporationID, page
	watched := true
	return []esiapi.CorporationsCorporationIdContactsGetInner{{ContactId: 2, ContactType: "corporation", Standing: -10, IsWatched: &watched}}, 2, f.err
}

func (f *fakeESI) AllianceContacts(_ context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error) {
	f.calls, f.gotAlliance, f.gotPage = append(f.calls, "AllianceContacts"), allianceID, page
	return []esiapi.AlliancesAllianceIdContactsGetInner{{ContactId: 3, ContactType: "alliance", Standing: 10}}, 1, f.err
}

func (f *fakeESI) CharacterContactLabels(context.Context) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	f.calls = append(f.calls, "CharacterContactLabels")
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: 1, LabelName: "Friends"}}, f.err
}

func (f *fakeESI) CorporationContactLabels(_ context.Context, corporationID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	f.calls, f.gotCorporation = append(f.calls, "CorporationContactLabels"), corporationID
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: 2, LabelName: "Corp VIP"}}, f.err
}

func (f *fakeESI) AllianceContactLabels(_ context.Context, allianceID int64) ([]esiapi.AlliancesAllianceIdContactsLabelsGetInner, error) {
	f.calls, f.gotAlliance = append(f.calls, "AllianceContactLabels"), allianceID
	return []esiapi.AlliancesAllianceIdContactsLabelsGetInner{{LabelId: 3, LabelName: "Alliance Blues"}}, f.err
}

func (f *fakeESI) AddCharacterContacts(_ context.Context, ids []int64, standing float64, labelIDs []int64, watched bool) ([]int64, error) {
	f.calls = append(f.calls, "AddCharacterContacts")
	f.gotIDs, f.gotStanding, f.gotLabels, f.gotWatched = ids, standing, labelIDs, watched
	return ids, f.err
}

func (f *fakeESI) UpdateCharacterContacts(_ context.Context, ids []int64, standing float64, labelIDs []int64, watched bool) error {
	f.calls = append(f.calls, "UpdateCharacterContacts")
	f.gotIDs, f.gotStanding, f.gotLabels, f.gotWatched = ids, standing, labelIDs, watched
	return f.err
}

func (f *fakeESI) RemoveCharacterContacts(_ context.Context, ids []int64) error {
	f.calls = append(f.calls, "RemoveCharacterContacts")
	f.gotIDs = ids
	return f.err
}

// service builds a Service whose opener records the characters it was asked
// for.
func service(client *fakeESI, opened *[]int32) *contact.Service {
	return contact.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		return client, nil
	}, registry{ids: []int32{7}})
}

func TestCharacterContacts_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).CharacterContacts(context.Background(), contact.CharacterContactsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterContacts: %v", err)
	}
	if out.CharacterID != 7 || out.Page != 1 || out.TotalPages != 3 || len(out.Contacts) != 1 {
		t.Fatalf("out = %+v, want character 7, page 1 of 3, one contact", out)
	}
	c := out.Contacts[0]
	if c.ContactID != 1 || c.ContactType != "character" || c.Standing != 5.5 || c.IsBlocked == nil || !*c.IsBlocked || c.IsWatched == nil || !slices.Equal(c.LabelIDs, []int64{9}) {
		t.Errorf("contact = %+v, want every field mapped, blocked and watched included", c)
	}
	if client.gotPage != 0 {
		t.Errorf("ESI asked for page %d, want the omitted page passed through as 0", client.gotPage)
	}
}

func TestCharacterContacts_ReportsTheAskedPage(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).CharacterContacts(context.Background(), contact.CharacterContactsInput{CharacterID: 7, Page: 2})
	if err != nil {
		t.Fatalf("CharacterContacts: %v", err)
	}
	if out.Page != 2 || client.gotPage != 2 {
		t.Errorf("page = %d, ESI got %d, want 2 and 2", out.Page, client.gotPage)
	}
}

func TestCorporationContacts_MapsFieldsWithoutBlocked(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).CorporationContacts(context.Background(), contact.CorporationContactsInput{CharacterID: 7, CorporationID: 98000001, Page: 4})
	if err != nil {
		t.Fatalf("CorporationContacts: %v", err)
	}
	if out.CorporationID != 98000001 || out.Page != 4 || out.TotalPages != 2 || client.gotCorporation != 98000001 || client.gotPage != 4 {
		t.Errorf("out = %+v, ESI got corporation %d page %d", out, client.gotCorporation, client.gotPage)
	}
	c := out.Contacts[0]
	if c.ContactID != 2 || c.Standing != -10 || c.IsBlocked != nil || c.IsWatched == nil || !*c.IsWatched {
		t.Errorf("contact = %+v, want watched and no blocked flag", c)
	}
}

func TestAllianceContacts_MapsFieldsWithoutFlags(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).AllianceContacts(context.Background(), contact.AllianceContactsInput{CharacterID: 7, AllianceID: 99000001})
	if err != nil {
		t.Fatalf("AllianceContacts: %v", err)
	}
	if out.AllianceID != 99000001 || out.Page != 1 || client.gotAlliance != 99000001 {
		t.Errorf("out = %+v, ESI got alliance %d", out, client.gotAlliance)
	}
	c := out.Contacts[0]
	if c.ContactID != 3 || c.Standing != 10 || c.IsBlocked != nil || c.IsWatched != nil {
		t.Errorf("contact = %+v, want no blocked or watched flag", c)
	}
}

func TestLabels_MapEveryOwner(t *testing.T) {
	client := &fakeESI{}
	svc := service(client, nil)
	ctx := context.Background()

	char, err := svc.CharacterLabels(ctx, contact.CharacterLabelsInput{CharacterID: 7})
	if err != nil || char.CharacterID != 7 || len(char.Labels) != 1 || char.Labels[0] != (contact.Label{LabelID: 1, LabelName: "Friends"}) {
		t.Errorf("character labels = %+v, %v", char, err)
	}
	corp, err := svc.CorporationLabels(ctx, contact.CorporationLabelsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil || corp.CorporationID != 98000001 || corp.Labels[0].LabelName != "Corp VIP" || client.gotCorporation != 98000001 {
		t.Errorf("corporation labels = %+v, %v", corp, err)
	}
	ally, err := svc.AllianceLabels(ctx, contact.AllianceLabelsInput{CharacterID: 7, AllianceID: 99000001})
	if err != nil || ally.AllianceID != 99000001 || ally.Labels[0].LabelName != "Alliance Blues" || client.gotAlliance != 99000001 {
		t.Errorf("alliance labels = %+v, %v", ally, err)
	}
}

// Every operation fails for a character that is not logged in, naming the
// operation and opening no client.
func TestUnknownCharacterOpensNothing(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		call func(*contact.Service) error
		want string
	}{
		"list_character_contacts": {func(s *contact.Service) error {
			_, err := s.CharacterContacts(ctx, contact.CharacterContactsInput{CharacterID: 999})
			return err
		}, "list character contacts for character 999: character not found"},
		"list_character_contact_labels": {func(s *contact.Service) error {
			_, err := s.CharacterLabels(ctx, contact.CharacterLabelsInput{CharacterID: 999})
			return err
		}, "list character contact labels for character 999: character not found"},
		"list_corporation_contacts": {func(s *contact.Service) error {
			_, err := s.CorporationContacts(ctx, contact.CorporationContactsInput{CharacterID: 999, CorporationID: 1})
			return err
		}, "list corporation contacts for character 999: character not found"},
		"list_corporation_contact_labels": {func(s *contact.Service) error {
			_, err := s.CorporationLabels(ctx, contact.CorporationLabelsInput{CharacterID: 999, CorporationID: 1})
			return err
		}, "list corporation contact labels for character 999: character not found"},
		"list_alliance_contacts": {func(s *contact.Service) error {
			_, err := s.AllianceContacts(ctx, contact.AllianceContactsInput{CharacterID: 999, AllianceID: 1})
			return err
		}, "list alliance contacts for character 999: character not found"},
		"list_alliance_contact_labels": {func(s *contact.Service) error {
			_, err := s.AllianceLabels(ctx, contact.AllianceLabelsInput{CharacterID: 999, AllianceID: 1})
			return err
		}, "list alliance contact labels for character 999: character not found"},
		"add_character_contacts": {func(s *contact.Service) error {
			_, err := s.Add(ctx, contact.AddInput{CharacterID: 999, ContactIDs: []int64{5}, Standing: 5})
			return err
		}, "add character contacts for character 999: character not found"},
		"update_character_contacts": {func(s *contact.Service) error {
			_, err := s.Update(ctx, contact.UpdateInput{CharacterID: 999, ContactIDs: []int64{5}, Standing: 5})
			return err
		}, "update character contacts for character 999: character not found"},
		"remove_character_contacts": {func(s *contact.Service) error {
			_, err := s.Remove(ctx, contact.RemoveInput{CharacterID: 999, ContactIDs: []int64{5}})
			return err
		}, "remove character contacts for character 999: character not found"},
	} {
		t.Run(name, func(t *testing.T) {
			var opened []int32
			client := &fakeESI{}
			err := tc.call(service(client, &opened))
			if !errors.Is(err, character.ErrNotFound) || err.Error() != tc.want {
				t.Errorf("err = %v, want %q wrapping ErrNotFound", err, tc.want)
			}
			if len(opened) != 0 || len(client.calls) != 0 {
				t.Errorf("opened %v and called %v, want nothing", opened, client.calls)
			}
		})
	}
}

// Every operation wraps an ESI failure and a failure to open the client with
// its own name.
func TestESIAndOpenErrorsAreWrapped(t *testing.T) {
	ctx := context.Background()
	calls := map[string]func(*contact.Service) error{
		"list character contacts": func(s *contact.Service) error {
			_, err := s.CharacterContacts(ctx, contact.CharacterContactsInput{CharacterID: 7})
			return err
		},
		"list character contact labels": func(s *contact.Service) error {
			_, err := s.CharacterLabels(ctx, contact.CharacterLabelsInput{CharacterID: 7})
			return err
		},
		"list corporation contacts": func(s *contact.Service) error {
			_, err := s.CorporationContacts(ctx, contact.CorporationContactsInput{CharacterID: 7, CorporationID: 1})
			return err
		},
		"list corporation contact labels": func(s *contact.Service) error {
			_, err := s.CorporationLabels(ctx, contact.CorporationLabelsInput{CharacterID: 7, CorporationID: 1})
			return err
		},
		"list alliance contacts": func(s *contact.Service) error {
			_, err := s.AllianceContacts(ctx, contact.AllianceContactsInput{CharacterID: 7, AllianceID: 1})
			return err
		},
		"list alliance contact labels": func(s *contact.Service) error {
			_, err := s.AllianceLabels(ctx, contact.AllianceLabelsInput{CharacterID: 7, AllianceID: 1})
			return err
		},
		"add character contacts": func(s *contact.Service) error {
			_, err := s.Add(ctx, contact.AddInput{CharacterID: 7, ContactIDs: []int64{5}, Standing: 5})
			return err
		},
		"update character contacts": func(s *contact.Service) error {
			_, err := s.Update(ctx, contact.UpdateInput{CharacterID: 7, ContactIDs: []int64{5}, Standing: 5, LabelIDs: []int64{1}, Watched: new(true)})
			return err
		},
		"remove character contacts": func(s *contact.Service) error {
			_, err := s.Remove(ctx, contact.RemoveInput{CharacterID: 7, ContactIDs: []int64{5}})
			return err
		},
	}
	failing := contact.New(func(context.Context, int32) (*fakeESI, error) { return nil, errBoom }, registry{ids: []int32{7}})
	for what, call := range calls {
		t.Run(what, func(t *testing.T) {
			if err := call(service(&fakeESI{err: errBoom}, nil)); !errors.Is(err, errBoom) || err.Error() != what+": boom" {
				t.Errorf("ESI failure: err = %v, want %q wrapping errBoom", err, what+": boom")
			}
			if err := call(failing); !errors.Is(err, errBoom) || err.Error() != what+": boom" {
				t.Errorf("open failure: err = %v, want %q wrapping errBoom", err, what+": boom")
			}
		})
	}
}

func TestAdd_SendsEverythingAndEchoesTheAddedIDs(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).Add(context.Background(), contact.AddInput{
		CharacterID: 7, ContactIDs: []int64{10, 11}, Standing: -5, LabelIDs: []int64{1}, Watched: true})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if out.CharacterID != 7 || !slices.Equal(out.AddedContactIDs, []int64{10, 11}) {
		t.Errorf("out = %+v, want character 7 and contacts [10 11]", out)
	}
	if !slices.Equal(client.gotIDs, []int64{10, 11}) || client.gotStanding != -5 || !slices.Equal(client.gotLabels, []int64{1}) || !client.gotWatched {
		t.Errorf("ESI got ids %v standing %v labels %v watched %v", client.gotIDs, client.gotStanding, client.gotLabels, client.gotWatched)
	}
}

func TestUpdate_SendsEverythingAndEchoesTheIDs(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).Update(context.Background(), contact.UpdateInput{
		CharacterID: 7, ContactIDs: []int64{10}, Standing: 3, LabelIDs: []int64{2}, Watched: new(true)})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if out.CharacterID != 7 || !slices.Equal(out.ContactIDs, []int64{10}) {
		t.Errorf("out = %+v, want character 7 and contacts [10]", out)
	}
	if client.gotStanding != 3 || !slices.Equal(client.gotLabels, []int64{2}) || !client.gotWatched {
		t.Errorf("ESI got standing %v labels %v watched %v", client.gotStanding, client.gotLabels, client.gotWatched)
	}
}

func TestRemove_SendsTheIDsAndEchoesThem(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil).Remove(context.Background(), contact.RemoveInput{CharacterID: 7, ContactIDs: []int64{10, 12}})
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if out.CharacterID != 7 || !slices.Equal(out.RemovedContactIDs, []int64{10, 12}) || !slices.Equal(client.gotIDs, []int64{10, 12}) {
		t.Errorf("out = %+v, ESI got %v, want [10 12] both ways", out, client.gotIDs)
	}
}

func TestWrites_AcceptTheLimitsOfTheStandingRange(t *testing.T) {
	for _, standing := range []float64{-10, 0, 10} {
		client := &fakeESI{}
		if _, err := service(client, nil).Add(context.Background(), contact.AddInput{CharacterID: 7, ContactIDs: []int64{1}, Standing: standing}); err != nil {
			t.Errorf("standing %v: %v", standing, err)
		}
		if client.gotStanding != standing {
			t.Errorf("standing %v: ESI got %v", standing, client.gotStanding)
		}
	}
}

// The operation adds no checks of its own: a standing outside -10 to 10 and an
// empty contact list reach ESI as given, as they did through the tool, and
// ESI's answer is the result.
func TestWrites_OutOfRangeInputReachesESI(t *testing.T) {
	ctx := context.Background()
	client := &fakeESI{}
	if _, err := service(client, nil).Add(ctx, contact.AddInput{CharacterID: 7, ContactIDs: []int64{1}, Standing: 11}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if client.gotStanding != 11 || !slices.Equal(client.calls, []string{"AddCharacterContacts"}) {
		t.Errorf("ESI got standing %v after calls %v, want 11 after one add", client.gotStanding, client.calls)
	}
	client = &fakeESI{err: errBoom}
	_, err := service(client, nil).Remove(ctx, contact.RemoveInput{CharacterID: 7})
	if !errors.Is(err, errBoom) || errors.Is(err, operation.ErrInvalidInput) || err.Error() != "remove character contacts: boom" {
		t.Errorf("err = %v, want ESI's own error wrapped, not bad input", err)
	}
}

func TestOperations_KindsAndNames(t *testing.T) {
	ops := service(&fakeESI{}, nil).Operations()
	want := map[string]operation.Kind{
		"list_character_contacts": operation.Read, "list_character_contact_labels": operation.Read,
		"list_corporation_contacts": operation.Read, "list_corporation_contact_labels": operation.Read,
		"list_alliance_contacts": operation.Read, "list_alliance_contact_labels": operation.Read,
		"add_character_contacts": operation.Write, "update_character_contacts": operation.Write, "remove_character_contacts": operation.Write,
	}
	if len(ops) != len(want) {
		t.Fatalf("%d operations, want %d", len(ops), len(want))
	}
	for _, op := range ops {
		if kind, ok := want[op.Name]; !ok || op.Kind != kind {
			t.Errorf("operation %s has kind %v, want %v (listed: %v)", op.Name, op.Kind, kind, ok)
		}
	}
}

func TestList_ExportedReadersPassPagesAndErrors(t *testing.T) {
	ctx := context.Background()
	client := &fakeESI{}
	chars, total, err := contact.ListCharacter(ctx, client, 2)
	if err != nil || total != 3 || len(chars) != 1 || chars[0].ContactID != 1 || client.gotPage != 2 {
		t.Errorf("ListCharacter = %+v, %d, %v (page %d)", chars, total, err, client.gotPage)
	}
	corps, _, err := contact.ListCorporation(ctx, client, 98000001, 1)
	if err != nil || len(corps) != 1 || corps[0].ContactID != 2 || client.gotCorporation != 98000001 {
		t.Errorf("ListCorporation = %+v, %v", corps, err)
	}
	allies, _, err := contact.ListAlliance(ctx, client, 99000001, 1)
	if err != nil || len(allies) != 1 || allies[0].ContactID != 3 || client.gotAlliance != 99000001 {
		t.Errorf("ListAlliance = %+v, %v", allies, err)
	}
	failing := &fakeESI{err: errBoom}
	if _, _, err := contact.ListCharacter(ctx, failing, 1); !errors.Is(err, errBoom) {
		t.Errorf("ListCharacter err = %v, want errBoom", err)
	}
	if _, _, err := contact.ListCorporation(ctx, failing, 1, 1); !errors.Is(err, errBoom) {
		t.Errorf("ListCorporation err = %v, want errBoom", err)
	}
	if _, _, err := contact.ListAlliance(ctx, failing, 1, 1); !errors.Is(err, errBoom) {
		t.Errorf("ListAlliance err = %v, want errBoom", err)
	}
}

// listESI answers the character's contacts with pages and records each
// update, failing the one numbered failAt (from 1).
type listESI struct {
	fakeESI
	pages   [][]esiapi.CharactersCharacterIdContactsGetInner
	readErr error
	failAt  int
	updates []update
}

type update struct {
	ids     []int64
	labels  []int64
	watched bool
}

func (f *listESI) CharacterContacts(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error) {
	if f.readErr != nil {
		return nil, 0, f.readErr
	}
	return f.pages[page-1], int32(len(f.pages)), nil
}

func (f *listESI) UpdateCharacterContacts(_ context.Context, ids []int64, _ float64, labels []int64, watched bool) error {
	f.updates = append(f.updates, update{ids, labels, watched})
	if len(f.updates) == f.failAt {
		return errBoom
	}
	return nil
}

func updateWith(client *listESI, in contact.UpdateInput) (contact.UpdateOutput, error) {
	in.CharacterID = 7
	return contact.New(func(context.Context, int32) (*listESI, error) { return client, nil }, registry{ids: []int32{7}}).Update(context.Background(), in)
}

// savedContacts is two pages: 1 and 4 watched with labels 8 and 9, 2 with
// neither, 3 watched without labels.
func savedContacts() [][]esiapi.CharactersCharacterIdContactsGetInner {
	return [][]esiapi.CharactersCharacterIdContactsGetInner{
		{{ContactId: 1, IsWatched: new(true), LabelIds: []int64{8, 9}}, {ContactId: 2}},
		{{ContactId: 3, IsWatched: new(true)}, {ContactId: 4, IsWatched: new(true), LabelIds: []int64{9, 8}}},
	}
}

// EVE's update replaces the labels and watched flag, so one the caller left
// out must be sent back as it was.
func TestUpdate_KeepsWhatTheCallerLeftOut(t *testing.T) {
	for name, tc := range map[string]struct {
		in   contact.UpdateInput
		want []update
	}{
		"standing only": {contact.UpdateInput{ContactIDs: []int64{1, 2, 3, 4}},
			[]update{{[]int64{1, 4}, []int64{8, 9}, true}, {[]int64{2}, nil, false}, {[]int64{3}, nil, true}}},
		"labels given": {contact.UpdateInput{ContactIDs: []int64{1, 2, 3}, LabelIDs: []int64{5}},
			[]update{{[]int64{1, 3}, []int64{5}, true}, {[]int64{2}, []int64{5}, false}}},
		"empty labels given": {contact.UpdateInput{ContactIDs: []int64{1}, LabelIDs: []int64{}},
			[]update{{[]int64{1}, []int64{}, true}}},
		"watched given": {contact.UpdateInput{ContactIDs: []int64{1, 3}, Watched: new(false)},
			[]update{{[]int64{1}, []int64{8, 9}, false}, {[]int64{3}, nil, false}}},
	} {
		t.Run(name, func(t *testing.T) {
			client := &listESI{pages: savedContacts()}
			out, err := updateWith(client, tc.in)
			if err != nil {
				t.Fatalf("Update: %v", err)
			}
			if !slices.Equal(out.ContactIDs, tc.in.ContactIDs) {
				t.Errorf("ContactIDs = %v, want %v", out.ContactIDs, tc.in.ContactIDs)
			}
			if !slices.EqualFunc(client.updates, tc.want, func(a, b update) bool {
				return slices.Equal(a.ids, b.ids) && slices.Equal(a.labels, b.labels) && a.watched == b.watched
			}) {
				t.Errorf("updates = %+v, want %+v", client.updates, tc.want)
			}
		})
	}
}

func TestUpdate_ChangesNothingWhenCurrentValuesAreUnknown(t *testing.T) {
	client := &listESI{pages: savedContacts()}
	if _, err := updateWith(client, contact.UpdateInput{ContactIDs: []int64{1, 99}}); !errors.Is(err, operation.ErrInvalidInput) || !strings.Contains(err.Error(), "99 is not in the character's contacts") {
		t.Errorf("unknown contact: err = %v, want bad input naming 99", err)
	}
	if len(client.updates) != 0 {
		t.Errorf("unknown contact: updates = %+v, want none", client.updates)
	}
	client = &listESI{readErr: errBoom}
	if _, err := updateWith(client, contact.UpdateInput{ContactIDs: []int64{1}}); !errors.Is(err, errBoom) || len(client.updates) != 0 {
		t.Errorf("failed read: err = %v, updates = %+v, want errBoom and no update", err, client.updates)
	}
}

func TestUpdate_NamesWhatWasUpdatedBeforeAFailure(t *testing.T) {
	client := &listESI{pages: savedContacts(), failAt: 2}
	_, err := updateWith(client, contact.UpdateInput{ContactIDs: []int64{1, 2, 4}})
	if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "contacts [1 4] were updated, the rest were not") {
		t.Errorf("err = %v, want errBoom naming contacts 1 and 4 as updated", err)
	}
}
