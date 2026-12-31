// Package wallet answers questions about ISK: a logged-in character's wallet
// balance, journal and market transactions, and the same for the wallet
// divisions of a corporation. Its operations are exposed by the MCP server and
// the CLI through operation.Operation.
package wallet

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// walletESI is the ESI calls Service makes as a logged-in character.
type walletESI interface {
	WalletBalance(ctx context.Context) (float64, error)
	CharacterWalletJournal(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdWalletJournalGetInner, int32, error)
	CharacterWalletTransactions(ctx context.Context, fromID int64) ([]esiapi.CharactersCharacterIdWalletTransactionsGetInner, error)
	CorporationWallets(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdWalletsGetInner, error)
	CorporationWalletJournal(ctx context.Context, corporationID, division int64, page int32) ([]esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner, int32, error)
	CorporationWalletTransactions(ctx context.Context, corporationID, division, fromID int64) ([]esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive TypeName field.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the wallet operations.
type Service struct {
	open       func(ctx context.Context, characterID int32) (walletESI, error)
	characters loader
	types      typeNames
}

// New returns a Service. open builds a character's ESI client, store is the
// logged-in character registry, and types resolves type names. It is generic
// so callers outside the package can pass concrete values without naming the
// unexported interfaces.
func New[C walletESI, L loader, T typeNames](
	open func(ctx context.Context, characterID int32) (C, error), store L, types T,
) *Service {
	return &Service{
		open: func(ctx context.Context, characterID int32) (walletESI, error) {
			c, err := open(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside walletESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
		types:      types,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_wallet_balance",
			"Get a logged-in EVE Online character's current ISK wallet balance.",
			operation.Read, s.Balance),
		operation.New("list_character_wallet_journal",
			"List a logged-in EVE Online character's wallet journal entries (ISK gains/losses with reasons), paginated.",
			operation.Read, s.CharacterJournal),
		operation.New("list_character_wallet_transactions",
			"List a logged-in EVE Online character's market wallet transactions (buys/sells), newest first.",
			operation.Read, s.CharacterTransactions),
		operation.New("list_corporation_wallets",
			"List a corporation's wallet division balances, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationWallets),
		operation.New("list_corporation_wallet_journal",
			"List a corporation wallet division's journal entries, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationJournal),
		operation.New("list_corporation_wallet_transactions",
			"List a corporation wallet division's market transactions, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationTransactions),
	}
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// nameTransactions fills in each transaction's TypeName, leaving it empty for
// a type the SDE lacks.
func (s *Service) nameTransactions(ctx context.Context, txns []Transaction) {
	ids := make([]int64, len(txns))
	for i, t := range txns {
		ids[i] = t.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range txns {
		txns[i].TypeName = names[txns[i].TypeID]
	}
}

// --- get_wallet_balance ---

// BalanceInput is get_wallet_balance's input.
type BalanceInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

// BalanceOutput is get_wallet_balance's result.
type BalanceOutput struct {
	CharacterID int32   `json:"characterId"`
	BalanceISK  float64 `json:"balanceIsk"`
}

// Balance returns a character's ISK balance.
func (s *Service) Balance(ctx context.Context, in BalanceInput) (BalanceOutput, error) {
	const what = "get wallet balance"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return BalanceOutput{}, err
	}
	balance, err := client.WalletBalance(ctx)
	if err != nil {
		return BalanceOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return BalanceOutput{CharacterID: in.CharacterID, BalanceISK: balance}, nil
}

// JournalEntry is shared by list_character_wallet_journal and
// list_corporation_wallet_journal -- the two underlying ESI models share every field exactly.
// FirstPartyID/SecondPartyID have no consistent entity type across ref_types (character,
// corporation, faction, or system depending on RefType), so they're left as raw IDs -- resolving
// them would require per-ref_type logic this tool doesn't attempt.
type JournalEntry struct {
	Amount        *float64  `json:"amount,omitempty"`
	Balance       *float64  `json:"balance,omitempty"`
	ContextID     *int64    `json:"contextId,omitempty"`
	ContextIDType *string   `json:"contextIdType,omitempty"`
	Date          time.Time `json:"date"`
	Description   string    `json:"description"`
	FirstPartyID  *int64    `json:"firstPartyId,omitempty"`
	ID            int64     `json:"id"`
	Reason        *string   `json:"reason,omitempty"`
	RefType       string    `json:"refType"`
	SecondPartyID *int64    `json:"secondPartyId,omitempty"`
	Tax           *float64  `json:"tax,omitempty"`
	TaxReceiverID *int64    `json:"taxReceiverId,omitempty"`
}

func journalFromCharacter(e esiapi.CharactersCharacterIdWalletJournalGetInner) JournalEntry {
	return JournalEntry{
		Amount: e.Amount, Balance: e.Balance, ContextID: e.ContextId, ContextIDType: e.ContextIdType,
		Date: e.Date, Description: e.Description, FirstPartyID: e.FirstPartyId, ID: e.Id,
		Reason: e.Reason, RefType: e.RefType, SecondPartyID: e.SecondPartyId, Tax: e.Tax, TaxReceiverID: e.TaxReceiverId,
	}
}

func journalFromCorporation(e esiapi.CorporationsCorporationIdWalletsDivisionJournalGetInner) JournalEntry {
	return JournalEntry{
		Amount: e.Amount, Balance: e.Balance, ContextID: e.ContextId, ContextIDType: e.ContextIdType,
		Date: e.Date, Description: e.Description, FirstPartyID: e.FirstPartyId, ID: e.Id,
		Reason: e.Reason, RefType: e.RefType, SecondPartyID: e.SecondPartyId, Tax: e.Tax, TaxReceiverID: e.TaxReceiverId,
	}
}

// Transaction is shared by list_character_wallet_transactions and
// list_corporation_wallet_transactions -- identical fields except IsPersonal, which the
// corporation model doesn't carry (verified from source, not assumed).
type Transaction struct {
	ClientID      int64     `json:"clientId"`
	Date          time.Time `json:"date"`
	IsBuy         bool      `json:"isBuy"`
	IsPersonal    *bool     `json:"isPersonal,omitempty"`
	JournalRefID  int64     `json:"journalRefId"`
	LocationID    int64     `json:"locationId"`
	Quantity      int64     `json:"quantity"`
	TransactionID int64     `json:"transactionId"`
	TypeID        int64     `json:"typeId"`
	TypeName      string    `json:"typeName,omitempty"`
	UnitPrice     float64   `json:"unitPrice"`
}

func transactionFromCharacter(t esiapi.CharactersCharacterIdWalletTransactionsGetInner) Transaction {
	return Transaction{
		ClientID: t.ClientId, Date: t.Date, IsBuy: t.IsBuy, IsPersonal: &t.IsPersonal, JournalRefID: t.JournalRefId,
		LocationID: t.LocationId, Quantity: t.Quantity, TransactionID: t.TransactionId, TypeID: t.TypeId, UnitPrice: t.UnitPrice,
	}
}

func transactionFromCorporation(t esiapi.CorporationsCorporationIdWalletsDivisionTransactionsGetInner) Transaction {
	return Transaction{
		ClientID: t.ClientId, Date: t.Date, IsBuy: t.IsBuy, JournalRefID: t.JournalRefId,
		LocationID: t.LocationId, Quantity: t.Quantity, TransactionID: t.TransactionId, TypeID: t.TypeId, UnitPrice: t.UnitPrice,
	}
}

// --- list_character_wallet_journal ---

// CharacterJournalInput is list_character_wallet_journal's input.
type CharacterJournalInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// CharacterJournalOutput is list_character_wallet_journal's result.
type CharacterJournalOutput struct {
	CharacterID int32          `json:"characterId"`
	Page        int32          `json:"page"`
	TotalPages  int32          `json:"totalPages"`
	Entries     []JournalEntry `json:"entries"`
}

// CharacterJournal lists one page of a character's wallet journal.
func (s *Service) CharacterJournal(ctx context.Context, in CharacterJournalInput) (CharacterJournalOutput, error) {
	const what = "list character wallet journal"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CharacterJournalOutput{}, err
	}
	entries, totalPages, err := client.CharacterWalletJournal(ctx, in.Page)
	if err != nil {
		return CharacterJournalOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]JournalEntry, len(entries))
	for i, e := range entries {
		out[i] = journalFromCharacter(e)
	}
	return CharacterJournalOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Entries: out}, nil
}

// --- list_character_wallet_transactions ---

// CharacterTransactionsInput is list_character_wallet_transactions's input.
type CharacterTransactionsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	FromID      int64 `json:"fromId,omitempty" jsonschema:"only return transactions with a transactionId strictly less than this value; omit to start from the most recent transaction"`
}

// CharacterTransactionsOutput is list_character_wallet_transactions's result.
type CharacterTransactionsOutput struct {
	CharacterID  int32         `json:"characterId"`
	Transactions []Transaction `json:"transactions"`
}

// CharacterTransactions lists a character's market transactions, newest first.
func (s *Service) CharacterTransactions(ctx context.Context, in CharacterTransactionsInput) (CharacterTransactionsOutput, error) {
	const what = "list character wallet transactions"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CharacterTransactionsOutput{}, err
	}
	txns, err := client.CharacterWalletTransactions(ctx, in.FromID)
	if err != nil {
		return CharacterTransactionsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]Transaction, len(txns))
	for i, t := range txns {
		out[i] = transactionFromCharacter(t)
	}
	s.nameTransactions(ctx, out)
	return CharacterTransactionsOutput{CharacterID: in.CharacterID, Transactions: out}, nil
}

// --- list_corporation_wallets ---

// CorporationDivision is one wallet division's balance.
type CorporationDivision struct {
	Division   int64   `json:"division"`
	BalanceISK float64 `json:"balanceIsk"`
}

// CorporationWalletsInput is list_corporation_wallets's input.
type CorporationWalletsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

// CorporationWalletsOutput is list_corporation_wallets's result.
type CorporationWalletsOutput struct {
	CharacterID   int32                 `json:"characterId"`
	CorporationID int64                 `json:"corporationId"`
	Wallets       []CorporationDivision `json:"wallets"`
}

// CorporationWallets lists every wallet division's balance of a corporation.
func (s *Service) CorporationWallets(ctx context.Context, in CorporationWalletsInput) (CorporationWalletsOutput, error) {
	const what = "list corporation wallets"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CorporationWalletsOutput{}, err
	}
	wallets, err := client.CorporationWallets(ctx, in.CorporationID)
	if err != nil {
		return CorporationWalletsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]CorporationDivision, len(wallets))
	for i, w := range wallets {
		out[i] = CorporationDivision{Division: w.Division, BalanceISK: w.Balance}
	}
	return CorporationWalletsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Wallets: out}, nil
}

// --- list_corporation_wallet_journal ---

// CorporationJournalInput is list_corporation_wallet_journal's input.
type CorporationJournalInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Division      int64 `json:"division" jsonschema:"the wallet division number (1-7) to query -- see {{op get_corporation_divisions}} for names"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// CorporationJournalOutput is list_corporation_wallet_journal's result.
type CorporationJournalOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	Division      int64          `json:"division"`
	Page          int32          `json:"page"`
	TotalPages    int32          `json:"totalPages"`
	Entries       []JournalEntry `json:"entries"`
}

// CorporationJournal lists one page of a corporation wallet division's journal.
func (s *Service) CorporationJournal(ctx context.Context, in CorporationJournalInput) (CorporationJournalOutput, error) {
	const what = "list corporation wallet journal"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CorporationJournalOutput{}, err
	}
	entries, totalPages, err := client.CorporationWalletJournal(ctx, in.CorporationID, in.Division, in.Page)
	if err != nil {
		return CorporationJournalOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]JournalEntry, len(entries))
	for i, e := range entries {
		out[i] = journalFromCorporation(e)
	}
	return CorporationJournalOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, Division: in.Division,
		Page: pageShown(in.Page), TotalPages: totalPages, Entries: out,
	}, nil
}

// --- list_corporation_wallet_transactions ---

// CorporationTransactionsInput is list_corporation_wallet_transactions's input.
type CorporationTransactionsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Division      int64 `json:"division" jsonschema:"the wallet division number (1-7) to query -- see {{op get_corporation_divisions}} for names"`
	FromID        int64 `json:"fromId,omitempty" jsonschema:"only return transactions with a transactionId strictly less than this value; omit to start from the most recent transaction"`
}

// CorporationTransactionsOutput is list_corporation_wallet_transactions's result.
type CorporationTransactionsOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Division      int64         `json:"division"`
	Transactions  []Transaction `json:"transactions"`
}

// CorporationTransactions lists a corporation wallet division's market transactions.
func (s *Service) CorporationTransactions(ctx context.Context, in CorporationTransactionsInput) (CorporationTransactionsOutput, error) {
	const what = "list corporation wallet transactions"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CorporationTransactionsOutput{}, err
	}
	txns, err := client.CorporationWalletTransactions(ctx, in.CorporationID, in.Division, in.FromID)
	if err != nil {
		return CorporationTransactionsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]Transaction, len(txns))
	for i, t := range txns {
		out[i] = transactionFromCorporation(t)
	}
	s.nameTransactions(ctx, out)
	return CorporationTransactionsOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, Division: in.Division, Transactions: out,
	}, nil
}
