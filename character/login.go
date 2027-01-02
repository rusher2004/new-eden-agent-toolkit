package character

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// LoginCharacter is a character the login flow knows about: one just logged
// in, or one neat already has saved.
type LoginCharacter struct {
	ID   int32
	Name string
	// Account is the user's label for the EVE account the character is on;
	// empty means unknown.
	Account string
	// Scopes are the ESI scopes the login granted, empty for a saved
	// character that wasn't logged in this session.
	Scopes []string
}

// AccountEdits saves the account grouping the user sets on the login page.
// Each call is one change; an error is shown on the page.
type AccountEdits struct {
	// Set gives a character an account label; "" makes it unassigned.
	Set func(characterID int32, label string) error
	// Rename relabels every character in an account.
	Rename func(from, to string) error
	// Delete unassigns every character in an account.
	Delete func(label string) error
}

// LoginOptions configures one browser login session.
type LoginOptions struct {
	// Scopes are the ESI scopes requested for every character.
	Scopes []string
	// OnReady is called once the login page is being served, with its address.
	OnReady func(url string)
	// OnAdded is called as each character's login completes, so it can be
	// saved while the session is still open.
	OnAdded func(LoginCharacter) error
	// SavedCharacters lists the characters neat already knows, for the
	// session page.
	SavedCharacters func() ([]LoginCharacter, error)
	// Accounts lets the user group characters by account on the session page.
	Accounts *AccountEdits
}

// loginFlow is what Accounts asks of the ESI login flow: list the scope
// groups and map their names to scopes, read what a character already
// granted, and run a browser session that logs in characters. The composition
// root implements it.
type loginFlow interface {
	// ScopeGroups lists every scope group a login can request.
	ScopeGroups() []ScopeGroupInfo
	// ScopesFor returns the scopes for the always-included basic group plus
	// groups, or an error naming an unknown group.
	ScopesFor(groups []string) ([]string, error)
	// GrantedGroups names the scope groups scopes fully cover.
	GrantedGroups(scopes []string) []string
	// GrantedScopes reads the scopes a logged-in character currently holds.
	GrantedScopes(ctx context.Context, characterID int32) ([]string, error)
	// AddCharacters runs a login session and returns every character added.
	AddCharacters(ctx context.Context, opts LoginOptions) ([]LoginCharacter, error)
}

// updater changes saved state under the config store's lock.
type updater interface {
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// accountStore is the config calls Accounts makes: read the saved characters,
// and change them.
type accountStore interface {
	loader
	updater
}

// Accounts logs characters in and out of neat and keeps what the user says
// about them: the EVE account each is on, and notes.
type Accounts struct {
	login       loginFlow
	store       accountStore
	removeCreds func(ctx context.Context, characterID int32) error
}

// NewAccounts returns an Accounts. login is the ESI login flow, and store the
// config the characters are saved to. removeCreds deletes a character's
// refresh token from the keychain and evicts its cached authenticated client
// atomically; it may wait for a token refresh under way in another neat, so it
// is never called while the store is locked.
func NewAccounts(login loginFlow, store accountStore, removeCreds func(ctx context.Context, characterID int32) error) *Accounts {
	return &Accounts{login: login, store: store, removeCreds: removeCreds}
}

// Operations wraps each method as an operation.Operation.
func (a *Accounts) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("add_character",
			"Log in EVE Online characters via ESI OAuth2. Opens the user's browser at EVE's login page; afterwards the browser shows a neat page listing their characters, where they can log in more characters before clicking Done or closing the tab. Blocks until then and returns every character added, with the scope groups each granted. "+
				"Every login grants the basic scope group plus {{in add_character.scopeGroups}}: before calling, ask the user what they'll use neat for, including whether they want their corporation's data, and pick groups from {{op list_scope_groups}} (or use only basic if they don't know). A login replaces each character's access with exactly what it requested, so to add a group to characters already logged in, either pass {{in add_character.characterId}} or list every group they should end up with; {{op list_characters}} doesn't show a character's current groups, so if you don't know them, pass {{in add_character.characterId}}. "+
				"If no browser tab opens, the user can open http://127.0.0.1:48211/ themselves while the tool waits. "+
				"To grant more groups to a character later (e.g. after a tool fails because a scope is missing), pass its {{in add_character.characterId}}: its existing scopes are kept. Check the result's warnings: they say when the user logged in as a different character, or when the character's earlier scope groups couldn't be read and may need granting again. Re-adding a known character refreshes its login.",
			operation.Write, a.Add),
		operation.New("list_scope_groups",
			"List the scope groups {{op add_character}} can grant a character: each group's name, what it lets neat do, and its ESI scopes. The basic group is always granted.",
			operation.Read, a.ScopeGroups),
		operation.New("list_characters",
			"List EVE Online characters currently logged in to neat, with the account label and notes the user gave each. Characters with the same account label are on the same EVE account and can't be logged in at the same time. Its warnings name characters whose account is unknown: ask the user and save the answer with {{op update_character_details}}.",
			operation.Read, a.List),
		operation.New("update_character_details",
			"Record what the user tells you about their characters: which EVE account each is on (an account label shared by the characters on that account), and notes on what a character is for. Also renames an account label for every character that has it. Ask about accounts whenever {{op list_characters}} or {{op add_character}} warns that one is unknown, and save notes the user gives you. Returns every value changed, old and new, so you can tell the user what was saved. Writes to ~/.neat/characters.yaml only.",
			operation.Write, a.Update),
		operation.New("remove_character",
			"Remove a logged-in EVE Online character, deleting its stored credentials.",
			operation.Write, a.Remove),
	}
}

// SavedCharacter is a character logged in to neat, deliberately distinct from
// config.Character so the operations' contract doesn't leak the internal
// storage schema.
type SavedCharacter struct {
	CharacterID   int32  `json:"characterId"`
	CharacterName string `json:"characterName"`
	Account       string `json:"account,omitempty" jsonschema:"the user's label for the EVE account this character is on; characters with the same label share an account and can't be logged in at the same time; absent means unknown"`
	Notes         string `json:"notes,omitempty" jsonschema:"what the user has said about this character"`
}

func savedCharacter(c config.Character) SavedCharacter {
	return SavedCharacter{CharacterID: c.ID, CharacterName: c.Name, Account: c.Account, Notes: c.Notes}
}

// --- add_character ---

type AddInput struct {
	ScopeGroups []string `json:"scopeGroups,omitempty" jsonschema:"scope groups to grant beyond the always-included basic group, by name from {{op list_scope_groups}}; pick them from what the user says they'll use neat for, and leave empty if they don't know"`
	CharacterID int32    `json:"characterId,omitempty" jsonschema:"set when re-authorizing an existing character to grant more scope groups: its currently granted scopes are kept and {{in add_character.scopeGroups}} added to them"`
}

type AddedCharacter struct {
	CharacterID   int32    `json:"characterId"`
	CharacterName string   `json:"characterName"`
	ScopeGroups   []string `json:"scopeGroups"`
	Account       string   `json:"account,omitempty" jsonschema:"the account label the user gave this character, if any"`
}

// AddOutput is every character the user logged in during the browser session,
// in the order they were added, and warnings about a re-authorization that
// didn't go as asked.
type AddOutput struct {
	Characters []AddedCharacter `json:"characters"`
	Warnings   []string         `json:"warnings,omitempty"`
}

// Add runs a browser login session and saves each character logged in. It
// blocks until the user ends the session, reporting the login page's address
// as progress once the page is up.
func (a *Accounts) Add(ctx context.Context, in AddInput) (AddOutput, error) {
	scopes, err := a.login.ScopesFor(in.ScopeGroups)
	if err != nil {
		return AddOutput{}, operation.BadInput(fmt.Errorf("add character: %w", err))
	}
	// How a warning tells the caller to run this again for the character.
	names := operation.NamesFrom(ctx)
	addAgain, target := names.Op("add_character"), fmt.Sprintf("%s %d", names.Input("add_character", "characterId"), in.CharacterID)
	var warnings []string
	scopesKept := true
	if in.CharacterID != 0 {
		// FC replaces a token's scopes on every login rather than adding to
		// them, so a re-authorization must ask again for everything the
		// character already granted. If they can't be read (most often a
		// revoked refresh token, which this login is the fix for), go ahead,
		// but say what may have been lost.
		kept, err := a.login.GrantedScopes(ctx, in.CharacterID)
		if err != nil {
			slog.Default().WarnContext(ctx, "add_character: can't read the character's current scopes; requesting only the chosen groups", "characterId", in.CharacterID, "error", err)
			scopesKept = false
			warnings = append(warnings, fmt.Sprintf("couldn't read the scope groups character %d had already granted (%v), so this login requested only %v. Any other group it had before is no longer granted: ask the user whether it needs any back, and if so call %s again with %s and those groups.", in.CharacterID, err, a.login.GrantedGroups(scopes), addAgain, target))
		}
		scopes = union(scopes, kept)
	}

	chars, err := a.login.AddCharacters(ctx, LoginOptions{
		Scopes: scopes,
		OnReady: func(url string) {
			operation.Progress(ctx, fmt.Sprintf("Opening EVE's login page in the browser. If no browser tab opens, go to %s to log in. Waiting for the login to finish.", url))
		},
		// Save each character as its login completes, not once the session
		// ends, so the session page lists it and an abandoned session doesn't
		// lose it.
		OnAdded: func(c LoginCharacter) error {
			if _, err := a.store.Update(func(cfg *config.Config) error {
				cfg.UpsertCharacter(config.Character{ID: c.ID, Name: c.Name})
				return nil
			}); err != nil {
				return fmt.Errorf("save character: %w", err)
			}
			return nil
		},
		SavedCharacters: func() ([]LoginCharacter, error) {
			cfg, err := a.store.Load()
			if err != nil {
				return nil, fmt.Errorf("load config: %w", err)
			}
			out := make([]LoginCharacter, len(cfg.Characters))
			for i, c := range cfg.Characters {
				out[i] = LoginCharacter{ID: c.ID, Name: c.Name, Account: c.Account}
			}
			return out, nil
		},
		Accounts: accountEdits(a.store),
	})
	if err != nil {
		return AddOutput{}, fmt.Errorf("add character: %w", err)
	}

	out := AddOutput{Characters: make([]AddedCharacter, len(chars))}
	reauthorized := false
	for i, c := range chars {
		out.Characters[i] = AddedCharacter{CharacterID: c.ID, CharacterName: c.Name, ScopeGroups: a.login.GrantedGroups(c.Scopes)}
		if c.ID == in.CharacterID {
			reauthorized = true
		}
	}
	if in.CharacterID != 0 && !reauthorized {
		// Every character logged in this session was granted the target's
		// scopes, but the target itself is unchanged.
		if len(in.ScopeGroups) == 0 {
			// Only say the other logins got the target's groups when those
			// groups were read and requested.
			given := ""
			if scopesKept {
				given = fmt.Sprintf(" Any character the user logged in instead was given character %d's scope groups.", in.CharacterID)
			}
			warnings = append(warnings, fmt.Sprintf("character %d was not re-authorized: the user didn't log in as it on EVE's page. It keeps the access it already had; only its login wasn't refreshed.%s If they meant to refresh character %d, call %s with %s again and ask them to log in as that character.", in.CharacterID, given, in.CharacterID, addAgain, target))
		} else {
			warnings = append(warnings, fmt.Sprintf("character %d was not re-authorized: the user didn't log in as it on EVE's page, so it still lacks %v. Tell the user, and if they want to try again, call %s with %s and ask them to log in as that character.", in.CharacterID, in.ScopeGroups, addAgain, target))
		}
	}
	cfg, err := a.store.Load()
	if err != nil {
		return AddOutput{}, fmt.Errorf("load config: %w", err)
	}
	for i := range out.Characters {
		if c, ok := cfg.Character(out.Characters[i].CharacterID); ok {
			out.Characters[i].Account = c.Account
		}
	}
	out.Warnings = append(warnings, AccountWarnings(ctx, cfg)...)
	return out, nil
}

// accountEdits saves the account grouping the user sets on the login page.
func accountEdits(store updater) *AccountEdits {
	edit := func(change func(*config.Config) error) error {
		_, err := store.Update(change)
		return err
	}
	return &AccountEdits{
		Set: func(id int32, label string) error {
			return edit(func(c *config.Config) error { _, err := c.SetCharacterAccount(id, label); return err })
		},
		Rename: func(from, to string) error {
			return edit(func(c *config.Config) error { _, err := c.RenameAccount(from, to); return err })
		},
		Delete: func(label string) error {
			return edit(func(c *config.Config) error { _, err := c.DeleteAccount(label); return err })
		},
	}
}

// union returns the sorted, de-duplicated union of a and b.
func union(a, b []string) []string {
	set := make(map[string]bool, len(a)+len(b))
	for _, s := range a {
		set[s] = true
	}
	for _, s := range b {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// --- list_scope_groups ---

// ScopeGroupInfo describes one scope group a login can request.
type ScopeGroupInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Default     bool     `json:"default"`
	Scopes      []string `json:"scopes"`
}

type ScopeGroupsOutput struct {
	Groups []ScopeGroupInfo `json:"groups"`
}

// ScopeGroups lists the scope groups Add can grant. Its input is any, not an
// empty struct, because the two have different schemas.
func (a *Accounts) ScopeGroups(context.Context, any) (ScopeGroupsOutput, error) {
	return ScopeGroupsOutput{Groups: a.login.ScopeGroups()}, nil
}

// --- list_characters ---

type ListOutput struct {
	Characters []SavedCharacter `json:"characters"`
	Warnings   []string         `json:"warnings,omitempty"`
}

// List returns the logged-in characters. Its input is any for the reason
// ScopeGroups' is.
func (a *Accounts) List(ctx context.Context, _ any) (ListOutput, error) {
	cfg, err := a.store.Load()
	if err != nil {
		return ListOutput{}, fmt.Errorf("load config: %w", err)
	}

	out := ListOutput{Characters: make([]SavedCharacter, 0, len(cfg.Characters)), Warnings: AccountWarnings(ctx, cfg)}
	for _, c := range cfg.Characters {
		out.Characters = append(out.Characters, savedCharacter(c))
	}
	return out, nil
}

// AccountWarnings asks the agent to find out which account each unlabelled
// character is on, since plans that need two characters online at once depend
// on it and ESI can't tell. It words the operation that saves the answer as
// the adapter in ctx does.
func AccountWarnings(ctx context.Context, cfg config.Config) []string {
	missing := cfg.UnlabelledCharacters()
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, len(missing))
	for i, c := range missing {
		names[i] = fmt.Sprintf("%s (%d)", c.Name, c.ID)
	}
	labels := "none yet"
	if l := cfg.AccountLabels(); len(l) > 0 {
		labels = strings.Join(l, ", ")
	}
	return []string{fmt.Sprintf("Unknown EVE account for %s. Characters on the same account can't be logged in at the same time, so plans that need two characters online together (a jump pilot and their cyno lighter, say) depend on it, and ESI can't tell. Ask the user which of their characters share an account and save it with %s, or point them to the account groups on neat's login page. Account labels in use: %s.", strings.Join(names, ", "), operation.NamesFrom(ctx).Op("update_character_details"), labels)}
}

// --- update_character_details ---

// AccountRename renames an account label for every character that has it.
type AccountRename struct {
	From string `json:"from" jsonschema:"the account label in use now"`
	To   string `json:"to" jsonschema:"the new label; renaming onto a label already in use merges the two accounts"`
}

type UpdateInput struct {
	CharacterIDs  []int32        `json:"characterIds,omitempty" jsonschema:"the characters to update, from {{op list_characters}}"`
	Account       *string        `json:"account,omitempty" jsonschema:"account label for every character in {{in update_character_details.characterIds}}: characters with the same label share an EVE account. Any short name the user recognizes, such as 'Main' or 'Account 2'. An empty string clears it, which means unknown"`
	Notes         *string        `json:"notes,omitempty" jsonschema:"replaces the notes of the one character in {{in update_character_details.characterIds}}: what the user says the character is for or can do. An empty string clears them"`
	RenameAccount *AccountRename `json:"renameAccount,omitempty" jsonschema:"rename an account label for every character that has it"`
}

// FieldChange is one value an update changed.
type FieldChange struct {
	CharacterID   int32  `json:"characterId"`
	CharacterName string `json:"characterName"`
	Field         string `json:"field"`
	Old           string `json:"old"`
	New           string `json:"new"`
}

// UpdateOutput reports every value changed and the characters as saved
// afterwards.
type UpdateOutput struct {
	Changes    []FieldChange    `json:"changes"`
	Characters []SavedCharacter `json:"characters"`
	Warnings   []string         `json:"warnings,omitempty"`
}

// Update saves account labels and notes, all of them or, on any error, none.
func (a *Accounts) Update(ctx context.Context, in UpdateInput) (UpdateOutput, error) {
	input := func(field string) string {
		return operation.NamesFrom(ctx).Input("update_character_details", field)
	}
	if in.Account == nil && in.Notes == nil && in.RenameAccount == nil {
		return UpdateOutput{}, operation.BadInput(fmt.Errorf("update character details: give %s, %s or %s", input("account"), input("notes"), input("renameAccount")))
	}
	if (in.Account != nil || in.Notes != nil) && len(in.CharacterIDs) == 0 {
		return UpdateOutput{}, operation.BadInput(fmt.Errorf("update character details: %s and %s need %s", input("account"), input("notes"), input("characterIds")))
	}
	if in.Notes != nil && len(in.CharacterIDs) != 1 {
		return UpdateOutput{}, operation.BadInput(fmt.Errorf("update character details: notes belong to one character, but %d were given", len(in.CharacterIDs)))
	}
	var cfg config.Config
	before := map[int32]config.Character{}
	if _, err := a.store.Update(func(c *config.Config) error {
		for _, ch := range c.Characters {
			before[ch.ID] = ch
		}
		for _, id := range in.CharacterIDs {
			if _, ok := before[id]; !ok {
				return fmt.Errorf("update character %d: %w", id, ErrNotFound)
			}
		}
		if r := in.RenameAccount; r != nil {
			if _, err := c.RenameAccount(r.From, r.To); err != nil {
				return fmt.Errorf("rename account: %w", err)
			}
		}
		for _, id := range in.CharacterIDs {
			if in.Account != nil {
				if _, err := c.SetCharacterAccount(id, *in.Account); err != nil {
					return fmt.Errorf("set account: %w", err)
				}
			}
			if in.Notes != nil {
				if _, err := c.SetCharacterNotes(id, *in.Notes); err != nil {
					return fmt.Errorf("set notes: %w", err)
				}
			}
		}
		cfg = *c
		return nil
	}); err != nil {
		return UpdateOutput{}, err
	}

	out := UpdateOutput{Changes: []FieldChange{}, Characters: make([]SavedCharacter, 0, len(cfg.Characters)), Warnings: AccountWarnings(ctx, cfg)}
	for _, c := range cfg.Characters {
		out.Characters = append(out.Characters, savedCharacter(c))
		old := before[c.ID]
		if old.Account != c.Account {
			out.Changes = append(out.Changes, FieldChange{CharacterID: c.ID, CharacterName: c.Name, Field: "account", Old: old.Account, New: c.Account})
		}
		if old.Notes != c.Notes {
			out.Changes = append(out.Changes, FieldChange{CharacterID: c.ID, CharacterName: c.Name, Field: "notes", Old: old.Notes, New: c.Notes})
		}
	}
	return out, nil
}

// --- remove_character ---

type RemoveInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to remove"`
}

// errNothingRemoved ends Remove's first store update, which only looks the
// character up, so that nothing is saved. Users see its text only when that
// update then fails to unlock the store.
var errNothingRemoved = errors.New("nothing was removed")

// Remove forgets a character. Its credentials go first, so a failure there
// keeps the character saved, and a failure to save the config afterwards says
// they are already gone.
//
// Deleting the credentials waits for the character's own lock, which another
// neat may hold for as long as a token refresh takes, so it happens between two
// updates rather than inside one: waiting inside would keep every other neat
// from saving anything. The first update finds the character and proves the
// config can be read and locked before anything is deleted.
//
// If the same character is logged in again after its credentials are deleted and
// before the second update, that login's refresh token stays in the keychain
// with no saved character. Logging it in again and then removing it clears it.
func (a *Accounts) Remove(ctx context.Context, in RemoveInput) (SavedCharacter, error) {
	find := func(cfg *config.Config) (int, error) {
		idx := slices.IndexFunc(cfg.Characters, func(c config.Character) bool { return c.ID == in.CharacterID })
		if idx == -1 {
			return 0, fmt.Errorf("remove character %d: %w", in.CharacterID, ErrNotFound)
		}
		return idx, nil
	}
	if _, err := a.store.Update(func(cfg *config.Config) error {
		if _, err := find(cfg); err != nil {
			return err
		}
		return errNothingRemoved
	}); err != errNothingRemoved {
		// Not errors.Is alone: a failure to unlock the store comes joined to it.
		if errors.Is(err, errNothingRemoved) {
			return SavedCharacter{}, fmt.Errorf("remove character %d: found it, but couldn't unlock the saved characters afterwards: %w", in.CharacterID, err)
		}
		return SavedCharacter{}, err
	}

	if err := a.removeCreds(ctx, in.CharacterID); err != nil {
		return SavedCharacter{}, fmt.Errorf("remove character credentials: %w", err)
	}

	var removed config.Character
	if _, err := a.store.Update(func(cfg *config.Config) error {
		idx, err := find(cfg)
		if err != nil {
			return err
		}
		removed = cfg.Characters[idx]
		cfg.Characters = slices.Delete(cfg.Characters, idx, idx+1)
		return nil
	}); err != nil {
		// Another neat finished removing it in the meantime.
		if errors.Is(err, ErrNotFound) {
			return SavedCharacter{}, err
		}
		return SavedCharacter{}, fmt.Errorf("save config (character's credentials were already removed): %w", err)
	}
	return savedCharacter(removed), nil
}
