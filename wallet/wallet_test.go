package wallet_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/wallet"
)

var errBoom = errors.New("boom")

// registry is a character registry holding the given IDs.
type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// brokenRegistry fails to load.
type brokenRegistry struct{}

func (brokenRegistry) Load() (config.Config, error) { return config.Config{}, errBoom }

// typeNames answers from a fixed map, as the SDE-backed resolver does: a type
// it lacks is left out.
type typeNames map[int64]string

func (n typeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if name, ok := n[id]; ok {
			out[id] = name
		}
	}
	return out
}

// fakeESI answers every wallet call with fixed data and records what it was
// asked; err fails every call.
type fakeESI struct {
	err error

	gotPage        int32
	gotFrom        int64
	gotCorporation int64
	gotDivision    int64
	calls          []string
}

func (f *fakeESI) WalletBalance(context.Context) (float64, error) {
	f.calls = append(f.calls, "WalletBalance")
	return 42.5, f.err
}

func (f *fakeESI) CharacterWalletJournal(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdWalletJournalGetInner, int32, error) {
	f.calls = append(f.calls, "CharacterWalletJournal")
	f.gotPage = page
	if f.err != nil {
		return nil, 0, f.err
	}
	return []esiapi.CharactersCharacterIdWalletJournalGetInner{{Id: 1, RefType: "player_donation"}}, 3, nil
}

func (f *fakeESI) CharacterWalletTransactions(_ context.Context, fromID int64) ([]esiapi.CharactersCharacterIdWalletTransactionsGetInner, error) {
	f.calls = append(f.calls, "CharacterWalletTransactions")
	f.gotFrom = fromID
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CharactersCharacterIdWalletTransactionsGetInner{
		{TransactionId: 5, TypeId: 587, IsPersonal: true, Date: time.Unix(0, 0).UTC()},
		{TransactionId: 6, TypeId: 999999},
	}, nil
}

func (f *fakeESI) CorporationWallets(_ context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdWalletsGetInner, error) {
	f.calls = append(f.calls, "CorporationWallets")
	f.gotCorporation = corporationID
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CorporationsCorporationIdWalletsGetInner{{Division: 1, Balance: 10}, {Division: 2, Balance: 20.5}}, nil
}

func (f *fakeESI) CorporationWalletJournal(_ context.Context, corporationID, division int64, page int32) ([]esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner, int32, error) {
	f.calls = append(f.calls, "CorporationWalletJournal")
	f.gotCorporation, f.gotDivision, f.gotPage = corporationID, division, page
	if f.err != nil {
		return nil, 0, f.err
	}
	return []esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner{{Id: 2, RefType: "bounty_prizes"}}, 4, nil
}

func (f *fakeESI) CorporationWalletTransactions(_ context.Context, corporationID, division, fromID int64) ([]esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner, error) {
	f.calls = append(f.calls, "CorporationWalletTransactions")
	f.gotCorporation, f.gotDivision, f.gotFrom = corporationID, division, fromID
	if f.err != nil {
		return nil, f.err
	}
	return []esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner{{TransactionId: 7, TypeId: 587}}, nil
}

// service builds a Service over client whose opener records the characters it
// was asked for; openErr fails the opener.
func service(client *fakeESI, opened *[]int32, openErr error) *wallet.Service {
	return wallet.New(func(_ context.Context, id int32) (*fakeESI, error) {
		if opened != nil {
			*opened = append(*opened, id)
		}
		if openErr != nil {
			return nil, openErr
		}
		return client, nil
	}, registry{ids: []int32{7}}, typeNames{587: "Rifter"})
}

func TestBalance_ReturnsBalanceForTheCharacter(t *testing.T) {
	var opened []int32
	out, err := service(&fakeESI{}, &opened, nil).Balance(context.Background(), wallet.BalanceInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if out.CharacterID != 7 || out.BalanceISK != 42.5 {
		t.Errorf("out = %+v, want {7 42.5}", out)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened %v, want [7]", opened)
	}
}

func TestCharacterJournal_ReportsPageAndEntries(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil, nil).CharacterJournal(context.Background(), wallet.CharacterJournalInput{CharacterID: 7, Page: 2})
	if err != nil {
		t.Fatalf("CharacterJournal: %v", err)
	}
	if out.Page != 2 || out.TotalPages != 3 || len(out.Entries) != 1 || out.Entries[0].ID != 1 {
		t.Errorf("out = %+v, want page 2 of 3 with one entry of ID 1", out)
	}
	if client.gotPage != 2 {
		t.Errorf("ESI got page %d, want 2", client.gotPage)
	}
}

func TestJournal_OmittedPageIsReportedAsPageOne(t *testing.T) {
	client := &fakeESI{}
	svc := service(client, nil, nil)
	char, err := svc.CharacterJournal(context.Background(), wallet.CharacterJournalInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterJournal: %v", err)
	}
	corp, err := svc.CorporationJournal(context.Background(), wallet.CorporationJournalInput{CharacterID: 7, CorporationID: 1, Division: 2})
	if err != nil {
		t.Fatalf("CorporationJournal: %v", err)
	}
	if char.Page != 1 || corp.Page != 1 {
		t.Errorf("pages = %d and %d, want 1 and 1", char.Page, corp.Page)
	}
	if client.gotPage != 0 {
		t.Errorf("ESI got page %d, want 0 (omitted, as sent before)", client.gotPage)
	}
}

func TestCharacterTransactions_NamesTypesAndDropsMisses(t *testing.T) {
	out, err := service(&fakeESI{}, nil, nil).CharacterTransactions(context.Background(), wallet.CharacterTransactionsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterTransactions: %v", err)
	}
	if len(out.Transactions) != 2 {
		t.Fatalf("transactions = %+v, want 2", out.Transactions)
	}
	if got := out.Transactions[0]; got.TypeName != "Rifter" || got.IsPersonal == nil || !*got.IsPersonal {
		t.Errorf("first transaction = %+v, want TypeName Rifter and IsPersonal true", got)
	}
	if got := out.Transactions[1].TypeName; got != "" {
		t.Errorf("a type the SDE lacks has TypeName %q, want empty (a failed lookup is dropped, not an error)", got)
	}
}

func TestTransactions_OmittedFromSendsNoCursor(t *testing.T) {
	client := &fakeESI{gotFrom: -1}
	svc := service(client, nil, nil)
	if _, err := svc.CharacterTransactions(context.Background(), wallet.CharacterTransactionsInput{CharacterID: 7}); err != nil {
		t.Fatalf("CharacterTransactions: %v", err)
	}
	if client.gotFrom != 0 {
		t.Errorf("character ESI got from_id %d, want 0 (none)", client.gotFrom)
	}
	client.gotFrom = -1
	if _, err := svc.CorporationTransactions(context.Background(), wallet.CorporationTransactionsInput{CharacterID: 7, CorporationID: 1, Division: 2}); err != nil {
		t.Fatalf("CorporationTransactions: %v", err)
	}
	if client.gotFrom != 0 {
		t.Errorf("corporation ESI got from_id %d, want 0 (none)", client.gotFrom)
	}
	if _, err := svc.CharacterTransactions(context.Background(), wallet.CharacterTransactionsInput{CharacterID: 7, FromID: 99}); err != nil {
		t.Fatalf("CharacterTransactions: %v", err)
	}
	if client.gotFrom != 99 {
		t.Errorf("ESI got from_id %d, want 99", client.gotFrom)
	}
}

func TestCorporationWallets_ListsEveryDivision(t *testing.T) {
	client := &fakeESI{}
	var opened []int32
	out, err := service(client, &opened, nil).CorporationWallets(context.Background(), wallet.CorporationWalletsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("CorporationWallets: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || len(out.Wallets) != 2 || out.Wallets[1].Division != 2 || out.Wallets[1].BalanceISK != 20.5 {
		t.Errorf("out = %+v", out)
	}
	if client.gotCorporation != 98000001 || len(opened) != 1 || opened[0] != 7 {
		t.Errorf("ESI got corporation %d via characters %v, want 98000001 via [7]", client.gotCorporation, opened)
	}
}

func TestCorporationJournal_PassesDivisionAndPage(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil, nil).CorporationJournal(context.Background(), wallet.CorporationJournalInput{CharacterID: 7, CorporationID: 98000001, Division: 3, Page: 2})
	if err != nil {
		t.Fatalf("CorporationJournal: %v", err)
	}
	if out.Division != 3 || out.Page != 2 || out.TotalPages != 4 || len(out.Entries) != 1 || out.Entries[0].ID != 2 {
		t.Errorf("out = %+v", out)
	}
	if client.gotCorporation != 98000001 || client.gotDivision != 3 || client.gotPage != 2 {
		t.Errorf("ESI got corporation %d, division %d, page %d", client.gotCorporation, client.gotDivision, client.gotPage)
	}
}

func TestCorporationTransactions_NamesTypesWithoutIsPersonal(t *testing.T) {
	client := &fakeESI{}
	out, err := service(client, nil, nil).CorporationTransactions(context.Background(), wallet.CorporationTransactionsInput{CharacterID: 7, CorporationID: 98000001, Division: 3, FromID: 50})
	if err != nil {
		t.Fatalf("CorporationTransactions: %v", err)
	}
	if len(out.Transactions) != 1 || out.Transactions[0].TypeName != "Rifter" || out.Transactions[0].IsPersonal != nil {
		t.Errorf("transactions = %+v, want one named Rifter with no IsPersonal", out.Transactions)
	}
	if client.gotCorporation != 98000001 || client.gotDivision != 3 || client.gotFrom != 50 {
		t.Errorf("ESI got corporation %d, division %d, from %d", client.gotCorporation, client.gotDivision, client.gotFrom)
	}
}

// Every operation runs through one path: an unknown character is refused
// before a client is built, a failing opener and a failing ESI call keep their
// cause, and the text names what was being done.
func TestOperations_Failures(t *testing.T) {
	// input is each operation's JSON input for the given character.
	for _, tc := range []struct {
		name  string
		what  string
		input string
	}{
		{"get_wallet_balance", "get wallet balance", `{"characterId":%d}`},
		{"list_character_wallet_journal", "list character wallet journal", `{"characterId":%d}`},
		{"list_character_wallet_transactions", "list character wallet transactions", `{"characterId":%d}`},
		{"list_corporation_wallets", "list corporation wallets", `{"characterId":%d,"corporationId":1}`},
		{"list_corporation_wallet_journal", "list corporation wallet journal", `{"characterId":%d,"corporationId":1,"division":1}`},
		{"list_corporation_wallet_transactions", "list corporation wallet transactions", `{"characterId":%d,"corporationId":1,"division":1}`},
	} {
		run := func(t *testing.T, svc *wallet.Service, characterID int) error {
			t.Helper()
			for _, op := range svc.Operations() {
				if op.Name != tc.name {
					continue
				}
				in, err := op.Decode([]byte(fmt.Sprintf(tc.input, characterID)))
				if err != nil {
					t.Fatalf("Decode: %v", err)
				}
				_, err = op.Run(context.Background(), in)
				return err
			}
			t.Fatalf("no operation %s", tc.name)
			return nil
		}
		t.Run(tc.name+"/unknown character", func(t *testing.T) {
			var opened []int32
			err := run(t, service(&fakeESI{}, &opened, nil), 999)
			if !errors.Is(err, character.ErrNotFound) {
				t.Errorf("err = %v, want wrapping character.ErrNotFound", err)
			}
			if want := tc.what + " for character 999"; err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
			if len(opened) != 0 {
				t.Errorf("opened clients for %v, want none", opened)
			}
		})
		t.Run(tc.name+"/opener fails", func(t *testing.T) {
			err := run(t, service(&fakeESI{}, nil, errBoom), 7)
			if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), tc.what+": ") {
				t.Errorf("err = %v, want %q wrapping errBoom", err, tc.what+": ...")
			}
		})
		t.Run(tc.name+"/ESI fails", func(t *testing.T) {
			err := run(t, service(&fakeESI{err: errBoom}, nil, nil), 7)
			if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), tc.what+": ") {
				t.Errorf("err = %v, want %q wrapping errBoom", err, tc.what+": ...")
			}
		})
		t.Run(tc.name+"/registry fails", func(t *testing.T) {
			svc := wallet.New(func(context.Context, int32) (*fakeESI, error) {
				t.Error("opened a client")
				return nil, nil
			}, brokenRegistry{}, typeNames{})
			err := run(t, svc, 7)
			if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "load config") {
				t.Errorf("err = %v, want load config wrapping errBoom", err)
			}
		})
	}
}

// A corporation the character lacks the wallet role for is ESI's refusal,
// word for word behind the operation's own prefix.
func TestCorporationWallets_NoWalletRoleKeepsESIText(t *testing.T) {
	refusal := errors.New("403 Forbidden: Character does not have required role(s)")
	_, err := service(&fakeESI{err: refusal}, nil, nil).CorporationWallets(context.Background(), wallet.CorporationWalletsInput{CharacterID: 7, CorporationID: 1})
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v, want wrapping the refusal", err)
	}
	if want := "list corporation wallets: " + refusal.Error(); err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestOperations_AreReadsWithTheMCPNames(t *testing.T) {
	var names []string
	for _, op := range service(&fakeESI{}, nil, nil).Operations() {
		if op.Kind != operation.Read {
			t.Errorf("%s is not a read", op.Name)
		}
		names = append(names, op.Name)
	}
	want := "get_wallet_balance list_character_wallet_journal list_character_wallet_transactions list_corporation_wallets list_corporation_wallet_journal list_corporation_wallet_transactions"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("names = %q, want %q", got, want)
	}
}
