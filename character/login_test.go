package character_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/creds"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

const loginPage = "http://127.0.0.1:48211/"

// fakeLogin stands in for the ESI login flow, so no browser, network or
// OAuth2 exchange runs. Scope groups "basic", "wallet" and "mail" exist; a
// group's scope is "scope:<group>". AddCharacters reports the login page
// through opts.OnReady, then "logs in" each of chars in turn through
// opts.OnAdded, as the real session does, and records what
// opts.SavedCharacters reported after the last one.
type fakeLogin struct {
	// chars are logged in by AddCharacters. When grantRequested is set, one
	// character 42 is logged in instead, granted exactly the scopes asked for.
	chars          []character.LoginCharacter
	grantRequested bool
	addErr         error
	// granted answers GrantedScopes; nil means the character has none.
	granted func(characterID int32) ([]string, error)
	// catalog answers ScopeGroups.
	catalog []character.ScopeGroupInfo
	// served runs once the page has been reported, before anyone logs in.
	served func()
	// edit plays the user changing accounts on the login page.
	edit func(*character.AccountEdits) error

	requested  []string
	savedAfter []character.LoginCharacter
	logins     int
}

func (f *fakeLogin) ScopesFor(groups []string) ([]string, error) {
	set := map[string]bool{"scope:basic": true}
	for _, g := range groups {
		if g != "wallet" && g != "mail" {
			return nil, fmt.Errorf("unknown scope group %q", g)
		}
		set["scope:"+g] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	slices.Sort(out)
	return out, nil
}

func (f *fakeLogin) GrantedGroups(scopes []string) []string {
	var out []string
	for _, g := range []string{"basic", "wallet", "mail"} {
		if slices.Contains(scopes, "scope:"+g) {
			out = append(out, g)
		}
	}
	return out
}

func (f *fakeLogin) GrantedScopes(_ context.Context, characterID int32) ([]string, error) {
	if f.granted == nil {
		return nil, nil
	}
	return f.granted(characterID)
}

func (f *fakeLogin) ScopeGroups() []character.ScopeGroupInfo { return f.catalog }

func (f *fakeLogin) AddCharacters(_ context.Context, opts character.LoginOptions) ([]character.LoginCharacter, error) {
	f.logins++
	f.requested = opts.Scopes
	if f.addErr != nil {
		return nil, f.addErr
	}
	opts.OnReady(loginPage)
	if f.served != nil {
		f.served()
	}
	chars := f.chars
	if f.grantRequested {
		chars = []character.LoginCharacter{{ID: 42, Name: "Test Pilot", Scopes: opts.Scopes}}
	}
	for _, c := range chars {
		if err := opts.OnAdded(c); err != nil {
			return nil, err
		}
	}
	if f.edit != nil {
		if err := f.edit(opts.Accounts); err != nil {
			return nil, err
		}
	}
	saved, err := opts.SavedCharacters()
	if err != nil {
		return nil, err
	}
	f.savedAfter = saved
	return chars, nil
}

// commandWords words operations the way the CLI does.
type commandWords struct{}

func (commandWords) Op(name string) string {
	return map[string]string{
		"add_character":            "neat character add",
		"update_character_details": "neat character update",
	}[name]
}

func (commandWords) Input(_, field string) string {
	return map[string]string{
		"characterId":  "--character",
		"characterIds": "--character-ids",
		"account":      "--account",
		"notes":        "--notes",
	}[field]
}

// savedStore returns a config store in a temporary directory holding chars.
func savedStore(t *testing.T, chars ...config.Character) *config.Store {
	t.Helper()
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(config.Config{Characters: chars}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func savedCharacters(t *testing.T, store *config.Store) []config.Character {
	t.Helper()
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	return cfg.Characters
}

// accounts returns an Accounts over login and store that fails the test if
// credentials are removed.
func accounts(t *testing.T, login *fakeLogin, store *config.Store) *character.Accounts {
	t.Helper()
	return character.NewAccounts(login, store, func(_ context.Context, id int32) error {
		t.Errorf("credentials of character %d removed", id)
		return nil
	})
}

func TestAccountsOperations_NamesAndKinds(t *testing.T) {
	got := map[string]operation.Kind{}
	for _, op := range accounts(t, &fakeLogin{}, savedStore(t)).Operations() {
		got[op.Name] = op.Kind
	}
	want := map[string]operation.Kind{
		"add_character":            operation.Write,
		"list_scope_groups":        operation.Read,
		"list_characters":          operation.Read,
		"update_character_details": operation.Write,
		"remove_character":         operation.Write,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// --- list_characters ---

func TestList_Empty(t *testing.T) {
	out, err := accounts(t, &fakeLogin{}, savedStore(t)).List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Characters == nil {
		t.Error("Characters is nil, want an empty (non-nil) slice")
	}
	if len(out.Characters) != 0 {
		t.Errorf("Characters = %+v, want empty", out.Characters)
	}
}

func TestList_ReturnsKnownCharacters(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Alpha Pilot"}, config.Character{ID: 2, Name: "Beta Pilot"})
	out, err := accounts(t, &fakeLogin{}, store).List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []character.SavedCharacter{
		{CharacterID: 1, CharacterName: "Alpha Pilot"},
		{CharacterID: 2, CharacterName: "Beta Pilot"},
	}
	if !slices.Equal(out.Characters, want) {
		t.Errorf("Characters = %+v, want %+v", out.Characters, want)
	}
}

func TestList_PropagatesError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("not valid json"), 0o600); err != nil {
		t.Fatalf("os.WriteFile: %v", err)
	}
	_, err := accounts(t, &fakeLogin{}, config.NewStoreAt(path)).List(t.Context(), nil)
	if err == nil || !strings.HasPrefix(err.Error(), "load config: ") {
		t.Errorf("err = %v, want a load config error from a malformed config file", err)
	}
}

func TestList_ReturnsAccountsAndWarnsAboutUnknown(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Main", Account: "Main account", Notes: "PvP"}, config.Character{ID: 2, Name: "Alt"})
	out, err := accounts(t, &fakeLogin{}, store).List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Characters[0] != (character.SavedCharacter{CharacterID: 1, CharacterName: "Main", Account: "Main account", Notes: "PvP"}) {
		t.Errorf("character = %+v", out.Characters[0])
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Alt (2)") || !strings.Contains(out.Warnings[0], "Main account") {
		t.Errorf("warnings = %v", out.Warnings)
	}
}

func TestList_NoAccountWarningForOneCharacter(t *testing.T) {
	out, err := accounts(t, &fakeLogin{}, savedStore(t, config.Character{ID: 1, Name: "Main"})).List(t.Context(), nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if out.Warnings != nil {
		t.Errorf("warnings = %v, want none", out.Warnings)
	}
}

func TestAccountWarnings_Wording(t *testing.T) {
	cfg := config.Config{Characters: []config.Character{
		{ID: 1, Name: "Main", Account: "Main account"}, {ID: 2, Name: "Alt"}, {ID: 3, Name: "Cyno"},
	}}
	const text = "Unknown EVE account for Alt (2), Cyno (3). Characters on the same account can't be logged in at the same time, so plans that need two characters online together (a jump pilot and their cyno lighter, say) depend on it, and ESI can't tell. Ask the user which of their characters share an account and save it with %s, or point them to the account groups on neat's login page. Account labels in use: Main account."

	for name, tt := range map[string]struct {
		ctx  context.Context
		want string
	}{
		"plain names":   {t.Context(), "update_character_details"},
		"command names": {operation.WithNames(t.Context(), commandWords{}), "neat character update"},
	} {
		t.Run(name, func(t *testing.T) {
			want := []string{fmt.Sprintf(text, tt.want)}
			if got := character.AccountWarnings(tt.ctx, cfg); !slices.Equal(got, want) {
				t.Errorf("warnings = %q\nwant %q", got, want)
			}
		})
	}

	unlabelled := config.Config{Characters: []config.Character{{ID: 2, Name: "Alt"}, {ID: 3, Name: "Cyno"}}}
	if got := character.AccountWarnings(t.Context(), unlabelled); len(got) != 1 || !strings.HasSuffix(got[0], "Account labels in use: none yet.") {
		t.Errorf("warnings with no labels = %q", got)
	}
}

// --- list_scope_groups ---

func TestScopeGroups_ReturnsTheCatalog(t *testing.T) {
	catalog := []character.ScopeGroupInfo{
		{Name: "basic", Description: "Basic", Default: true, Scopes: []string{"scope:basic"}},
		{Name: "wallet", Description: "Wallet", Scopes: []string{"scope:wallet"}},
	}
	out, err := accounts(t, &fakeLogin{catalog: catalog}, savedStore(t)).ScopeGroups(t.Context(), nil)
	if err != nil {
		t.Fatalf("ScopeGroups: %v", err)
	}
	if !reflect.DeepEqual(out.Groups, catalog) {
		t.Errorf("groups = %+v, want %+v", out.Groups, catalog)
	}
}

// --- add_character ---

func TestAdd_SavesEachCharacterAndReturnsAll(t *testing.T) {
	store := savedStore(t)
	chars := []character.LoginCharacter{{ID: 42, Name: "Test Pilot"}, {ID: 43, Name: "Alt Pilot"}}
	login := &fakeLogin{chars: chars}

	out, err := accounts(t, login, store).Add(t.Context(), character.AddInput{})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	want := []character.AddedCharacter{{CharacterID: 42, CharacterName: "Test Pilot"}, {CharacterID: 43, CharacterName: "Alt Pilot"}}
	if !reflect.DeepEqual(out.Characters, want) {
		t.Errorf("Characters = %+v, want %+v", out.Characters, want)
	}
	if !reflect.DeepEqual(login.savedAfter, chars) {
		t.Errorf("SavedCharacters during the session = %+v, want %+v", login.savedAfter, chars)
	}
	wantSaved := []config.Character{{ID: 42, Name: "Test Pilot"}, {ID: 43, Name: "Alt Pilot"}}
	if got := savedCharacters(t, store); !reflect.DeepEqual(got, wantSaved) {
		t.Errorf("saved characters = %+v, want %+v", got, wantSaved)
	}
}

func TestAdd_ReAddSameCharacter_ReplacesNotDuplicates(t *testing.T) {
	store := savedStore(t)
	login := &fakeLogin{chars: []character.LoginCharacter{{ID: 42, Name: "Test Pilot"}}}
	a := accounts(t, login, store)
	if _, err := a.Add(t.Context(), character.AddInput{}); err != nil {
		t.Fatalf("first Add: %v", err)
	}
	login.chars = []character.LoginCharacter{{ID: 42, Name: "Renamed Pilot"}}
	if _, err := a.Add(t.Context(), character.AddInput{}); err != nil {
		t.Fatalf("second Add: %v", err)
	}
	if got := savedCharacters(t, store); len(got) != 1 || got[0].Name != "Renamed Pilot" {
		t.Errorf("saved characters = %+v, want exactly one updated entry", got)
	}
}

func TestAdd_PropagatesError(t *testing.T) {
	_, err := accounts(t, &fakeLogin{addErr: errBoom}, savedStore(t)).Add(t.Context(), character.AddInput{})
	if !errors.Is(err, errBoom) || err.Error() != "add character: boom" {
		t.Errorf("err = %v, want \"add character: boom\" wrapping errBoom", err)
	}
}

func TestAdd_RequestsDefaultPlusChosenGroups(t *testing.T) {
	login := &fakeLogin{grantRequested: true}
	out, err := accounts(t, login, savedStore(t)).Add(t.Context(), character.AddInput{ScopeGroups: []string{"wallet", "mail"}})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if want := []string{"scope:basic", "scope:mail", "scope:wallet"}; !slices.Equal(login.requested, want) {
		t.Errorf("requested scopes = %v, want %v", login.requested, want)
	}
	if groups := out.Characters[0].ScopeGroups; !slices.Equal(groups, []string{"basic", "wallet", "mail"}) {
		t.Errorf("reported scope groups = %v", groups)
	}
}

func TestAdd_UnknownGroup_FailsBeforeLogin(t *testing.T) {
	login := &fakeLogin{}
	if _, err := accounts(t, login, savedStore(t)).Add(t.Context(), character.AddInput{ScopeGroups: []string{"nope"}}); !errors.Is(err, operation.ErrInvalidInput) || !strings.Contains(err.Error(), "nope") {
		t.Error("unknown scope group accepted")
	}
	if login.logins != 0 {
		t.Error("login started despite an unknown scope group")
	}
}

func TestAdd_ReAuthorize_KeepsExistingScopes(t *testing.T) {
	login := &fakeLogin{grantRequested: true, granted: func(characterID int32) ([]string, error) {
		if characterID != 42 {
			t.Errorf("read scopes of character %d, want 42", characterID)
		}
		return []string{"scope:mail"}, nil
	}}
	if _, err := accounts(t, login, savedStore(t)).Add(t.Context(), character.AddInput{CharacterID: 42, ScopeGroups: []string{"wallet"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if want := []string{"scope:basic", "scope:mail", "scope:wallet"}; !slices.Equal(login.requested, want) {
		t.Errorf("requested scopes = %v, want %v", login.requested, want)
	}
}

func TestAdd_ReAuthorize_UnreadableOldScopes_RequestsOnlyChosenGroups(t *testing.T) {
	login := &fakeLogin{grantRequested: true, granted: func(int32) ([]string, error) { return nil, errors.New("refresh token revoked") }}
	if _, err := accounts(t, login, savedStore(t)).Add(t.Context(), character.AddInput{CharacterID: 42, ScopeGroups: []string{"wallet"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if want := []string{"scope:basic", "scope:wallet"}; !slices.Equal(login.requested, want) {
		t.Errorf("requested scopes = %v, want only the chosen groups %v", login.requested, want)
	}
}

func TestAdd_NoWarningsOnPlainAddOrMatchingReAuthorize(t *testing.T) {
	login := &fakeLogin{grantRequested: true, granted: func(int32) ([]string, error) { return []string{"scope:basic"}, nil }}
	a := accounts(t, login, savedStore(t))
	for _, in := range []character.AddInput{{}, {CharacterID: 42, ScopeGroups: []string{"wallet"}}} {
		out, err := a.Add(t.Context(), in)
		if err != nil {
			t.Fatalf("Add(%+v): %v", in, err)
		}
		if len(out.Warnings) != 0 {
			t.Errorf("Add(%+v) warnings = %q, want none", in, out.Warnings)
		}
	}
}

// The three warnings about a re-authorization that didn't go as asked, in the
// words an MCP client has always seen and in the CLI's.
func TestAdd_WarningsWording(t *testing.T) {
	other := []character.LoginCharacter{{ID: 43, Name: "Alt Pilot"}}
	unreadable := func(int32) ([]string, error) { return nil, errors.New("refresh token revoked") }
	const kept = "character 42 was not re-authorized: the user didn't log in as it on EVE's page. It keeps the access it already had; only its login wasn't refreshed."

	tests := []struct {
		name            string
		login           fakeLogin
		in              character.AddInput
		plain, commands []string
	}{
		{
			name:     "old scopes unreadable",
			login:    fakeLogin{grantRequested: true, granted: unreadable},
			in:       character.AddInput{CharacterID: 42, ScopeGroups: []string{"wallet"}},
			plain:    []string{"couldn't read the scope groups character 42 had already granted (refresh token revoked), so this login requested only [basic wallet]. Any other group it had before is no longer granted: ask the user whether it needs any back, and if so call add_character again with characterId 42 and those groups."},
			commands: []string{"couldn't read the scope groups character 42 had already granted (refresh token revoked), so this login requested only [basic wallet]. Any other group it had before is no longer granted: ask the user whether it needs any back, and if so call neat character add again with --character 42 and those groups."},
		},
		{
			name:     "another character logged in, no new groups",
			login:    fakeLogin{chars: other},
			in:       character.AddInput{CharacterID: 42},
			plain:    []string{kept + " Any character the user logged in instead was given character 42's scope groups. If they meant to refresh character 42, call add_character with characterId 42 again and ask them to log in as that character."},
			commands: []string{kept + " Any character the user logged in instead was given character 42's scope groups. If they meant to refresh character 42, call neat character add with --character 42 again and ask them to log in as that character."},
		},
		{
			name:     "another character logged in, new groups",
			login:    fakeLogin{chars: other},
			in:       character.AddInput{CharacterID: 42, ScopeGroups: []string{"wallet"}},
			plain:    []string{"character 42 was not re-authorized: the user didn't log in as it on EVE's page, so it still lacks [wallet]. Tell the user, and if they want to try again, call add_character with characterId 42 and ask them to log in as that character."},
			commands: []string{"character 42 was not re-authorized: the user didn't log in as it on EVE's page, so it still lacks [wallet]. Tell the user, and if they want to try again, call neat character add with --character 42 and ask them to log in as that character."},
		},
		{
			// The other logins got no groups of 42's, so nothing says they did.
			name:  "old scopes unreadable and another character logged in",
			login: fakeLogin{chars: other, granted: unreadable},
			in:    character.AddInput{CharacterID: 42},
			plain: []string{
				"couldn't read the scope groups character 42 had already granted (refresh token revoked), so this login requested only [basic]. Any other group it had before is no longer granted: ask the user whether it needs any back, and if so call add_character again with characterId 42 and those groups.",
				kept + " If they meant to refresh character 42, call add_character with characterId 42 again and ask them to log in as that character.",
			},
			commands: []string{
				"couldn't read the scope groups character 42 had already granted (refresh token revoked), so this login requested only [basic]. Any other group it had before is no longer granted: ask the user whether it needs any back, and if so call neat character add again with --character 42 and those groups.",
				kept + " If they meant to refresh character 42, call neat character add with --character 42 again and ask them to log in as that character.",
			},
		},
	}
	for _, tt := range tests {
		for _, words := range []struct {
			name string
			ctx  context.Context
			want []string
		}{
			{"plain names", t.Context(), tt.plain},
			{"command names", operation.WithNames(t.Context(), commandWords{}), tt.commands},
		} {
			t.Run(tt.name+"/"+words.name, func(t *testing.T) {
				login := tt.login
				out, err := accounts(t, &login, savedStore(t)).Add(words.ctx, tt.in)
				if err != nil {
					t.Fatalf("Add: %v", err)
				}
				if !slices.Equal(out.Warnings, words.want) {
					t.Errorf("warnings = %q\nwant %q", out.Warnings, words.want)
				}
			})
		}
	}
}

func TestAdd_ReportsLoginPage(t *testing.T) {
	var progress []string
	login := &fakeLogin{chars: []character.LoginCharacter{{ID: 42, Name: "Test Pilot"}}}
	login.served = func() {
		if len(progress) != 1 || !strings.Contains(progress[0], loginPage) {
			t.Errorf("progress before the login finished = %q, want one message with %s", progress, loginPage)
		}
	}
	ctx := operation.WithProgress(t.Context(), func(msg string) { progress = append(progress, msg) })
	if _, err := accounts(t, login, savedStore(t)).Add(ctx, character.AddInput{}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if login.logins != 1 || len(progress) != 1 {
		t.Errorf("%d logins and progress %q, want one of each", login.logins, progress)
	}
}

func TestAdd_KeepsAccountOnReAddAndWarnsAboutUnknown(t *testing.T) {
	store := savedStore(t, config.Character{ID: 42, Name: "Main", Account: "Main account", Notes: "PvP"})
	login := &fakeLogin{chars: []character.LoginCharacter{{ID: 42, Name: "Main"}, {ID: 43, Name: "New Alt"}}}
	out, err := accounts(t, login, store).Add(t.Context(), character.AddInput{})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if out.Characters[0].Account != "Main account" || out.Characters[1].Account != "" {
		t.Errorf("characters = %+v", out.Characters)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "New Alt (43)") {
		t.Errorf("warnings = %v", out.Warnings)
	}
	if got := savedCharacters(t, store); got[0].Account != "Main account" || got[0].Notes != "PvP" {
		t.Errorf("re-adding lost the account or notes: %+v", got[0])
	}
}

// Accounts the user sets on the login page are saved, and reported with the
// characters added.
func TestAdd_SavesAccountEdits(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Main", Account: "A"}, config.Character{ID: 2, Name: "Alt", Account: "B"})
	login := &fakeLogin{
		chars: []character.LoginCharacter{{ID: 42, Name: "Test Pilot"}},
		edit: func(a *character.AccountEdits) error {
			return errors.Join(a.Set(42, "A"), a.Rename("A", "Main account"), a.Delete("B"))
		},
	}
	out, err := accounts(t, login, store).Add(t.Context(), character.AddInput{})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if out.Characters[0].Account != "Main account" {
		t.Errorf("added character = %+v, want the account set on the page", out.Characters[0])
	}
	labels := map[int32]string{}
	for _, c := range savedCharacters(t, store) {
		labels[c.ID] = c.Account
	}
	if want := map[int32]string{1: "Main account", 2: "", 42: "Main account"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("saved accounts = %v, want %v", labels, want)
	}
}

// --- update_character_details ---

func TestUpdate_SetsAccountForSeveralAndReportsChanges(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Main"}, config.Character{ID: 2, Name: "Alt"}, config.Character{ID: 3, Name: "Cyno"})
	out, err := accounts(t, &fakeLogin{}, store).Update(t.Context(), character.UpdateInput{CharacterIDs: []int32{2, 3}, Account: new("Alts")})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if len(out.Changes) != 2 || out.Changes[0] != (character.FieldChange{CharacterID: 2, CharacterName: "Alt", Field: "account", Old: "", New: "Alts"}) {
		t.Errorf("changes = %+v", out.Changes)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Main (1)") || strings.Contains(out.Warnings[0], "Alt (2)") {
		t.Errorf("warnings = %v, want only Main still unknown", out.Warnings)
	}
	if got := savedCharacters(t, store); got[2].Account != "Alts" {
		t.Errorf("saved account = %q", got[2].Account)
	}
}

func TestUpdate_NotesNeedOneCharacter(t *testing.T) {
	a := accounts(t, &fakeLogin{}, savedStore(t, config.Character{ID: 1, Name: "Main"}, config.Character{ID: 2, Name: "Alt"}))
	if _, err := a.Update(t.Context(), character.UpdateInput{CharacterIDs: []int32{1, 2}, Notes: new("x")}); err == nil {
		t.Error("notes for two characters: want an error")
	}
	out, err := a.Update(t.Context(), character.UpdateInput{CharacterIDs: []int32{1}, Notes: new("carrier pilot")})
	if err != nil || len(out.Changes) != 1 || out.Changes[0].Field != "notes" || out.Changes[0].New != "carrier pilot" {
		t.Errorf("out = %+v, %v", out, err)
	}
}

func TestUpdate_RenameAccount(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Main", Account: "A"}, config.Character{ID: 2, Name: "Alt", Account: "A"})
	out, err := accounts(t, &fakeLogin{}, store).Update(t.Context(), character.UpdateInput{RenameAccount: &character.AccountRename{From: "A", To: "Main account"}})
	if err != nil || len(out.Changes) != 2 || out.Changes[1].Old != "A" || out.Changes[1].New != "Main account" {
		t.Errorf("out = %+v, %v", out, err)
	}
}

func TestUpdate_RejectsBadInput(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Main"})
	a := accounts(t, &fakeLogin{}, store)
	for name, tt := range map[string]struct {
		in   character.UpdateInput
		want string // the whole error, when its text is this package's own
	}{
		"nothing to change":   {in: character.UpdateInput{CharacterIDs: []int32{1}}, want: "update character details: give account, notes or renameAccount"},
		"no characters":       {in: character.UpdateInput{Account: new("A")}, want: "update character details: account and notes need characterIds"},
		"notes for two":       {in: character.UpdateInput{CharacterIDs: []int32{1, 1}, Notes: new("x")}, want: "update character details: notes belong to one character, but 2 were given"},
		"unknown character":   {in: character.UpdateInput{CharacterIDs: []int32{9}, Account: new("A")}, want: "update character 9: character not found"},
		"label too long":      {in: character.UpdateInput{CharacterIDs: []int32{1}, Account: new(strings.Repeat("x", config.MaxAccountLabelLength+1))}},
		"rename unused label": {in: character.UpdateInput{RenameAccount: &character.AccountRename{From: "Nope", To: "B"}}},
	} {
		_, err := a.Update(t.Context(), tt.in)
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if tt.want != "" && err.Error() != tt.want {
			t.Errorf("%s: err = %q, want %q", name, err, tt.want)
		}
	}
	if got := savedCharacters(t, store); got[0].Account != "" {
		t.Errorf("a rejected update was saved: %+v", got[0])
	}
}

func TestUpdate_ErrorsNameTheCallersInputs(t *testing.T) {
	a := accounts(t, &fakeLogin{}, savedStore(t, config.Character{ID: 1, Name: "Main"}))
	ctx := operation.WithNames(t.Context(), commandWords{})
	_, err := a.Update(ctx, character.UpdateInput{Account: new("A")})
	if want := "update character details: --account and --notes need --character-ids"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// --- remove_character ---

func TestRemove_NotFound(t *testing.T) {
	_, err := accounts(t, &fakeLogin{}, savedStore(t)).Remove(t.Context(), character.RemoveInput{CharacterID: 42})
	if !errors.Is(err, character.ErrNotFound) || err.Error() != "remove character 42: character not found" {
		t.Errorf("err = %v, want \"remove character 42\" wrapping ErrNotFound", err)
	}
}

func deleteCreds(_ context.Context, id int32) error { return creds.DeleteCharacterRefreshToken(id) }

func TestRemove_RemovesConfigAndCreds(t *testing.T) {
	keyring.MockInit()
	store := savedStore(t, config.Character{ID: 1, Name: "Alpha Pilot"}, config.Character{ID: 2, Name: "Beta Pilot"})
	if err := creds.SaveCharacterRefreshToken(1, "refresh-token-1"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}

	a := character.NewAccounts(&fakeLogin{}, store, deleteCreds)
	out, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 1})
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if out != (character.SavedCharacter{CharacterID: 1, CharacterName: "Alpha Pilot"}) {
		t.Errorf("out = %+v, want {1 Alpha Pilot}", out)
	}
	if got := savedCharacters(t, store); len(got) != 1 || got[0].ID != 2 {
		t.Errorf("saved characters = %+v, want only character 2 remaining", got)
	}
	if _, err := creds.CharacterRefreshToken(1); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("CharacterRefreshToken(1) err = %v, want wrapping creds.ErrNotFound", err)
	}
}

func TestRemove_CredentialFailureKeepsCharacter(t *testing.T) {
	store := savedStore(t, config.Character{ID: 5, Name: "Test Pilot"})
	a := character.NewAccounts(&fakeLogin{}, store, func(context.Context, int32) error { return errBoom })

	_, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 5})
	if !errors.Is(err, errBoom) || err.Error() != "remove character credentials: boom" {
		t.Errorf("err = %v, want \"remove character credentials: boom\"", err)
	}
	if got := savedCharacters(t, store); len(got) != 1 || got[0].ID != 5 {
		t.Errorf("saved characters = %+v, want character 5 kept", got)
	}
}

// unsavable applies a change but fails to save it.
type unsavable struct{ fakeLoader }

func (u unsavable) Update(change func(*config.Config) error) ([]config.Change, error) {
	if err := change(&u.cfg); err != nil {
		return nil, err
	}
	return nil, errBoom
}

// The credentials go before the config is saved, so that a failed save can't
// leave a cached client working against a deleted credential; the error then
// has to say they are gone.
func TestRemove_SaveFailureSaysCredentialsAreGone(t *testing.T) {
	store := unsavable{fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 5, Name: "Test Pilot"}}}}}
	var removed []int32
	a := character.NewAccounts(&fakeLogin{}, store, func(_ context.Context, id int32) error { removed = append(removed, id); return nil })

	_, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 5})
	if !errors.Is(err, errBoom) || err.Error() != "save config (character's credentials were already removed): boom" {
		t.Errorf("err = %v, want one saying the credentials were already removed", err)
	}
	if !slices.Equal(removed, []int32{5}) {
		t.Errorf("credentials removed for %v, want [5]", removed)
	}
}

// Deleting the credentials can wait for another neat's token refresh, so it
// must not happen while the store is locked: that would keep every other neat
// from saving. The config can change meanwhile, and that change is kept.
func TestRemove_DeletesCredentialsWithStoreUnlocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store := config.NewStoreAt(path)
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 1, Name: "Alpha"}, {ID: 2, Name: "Beta"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	other := config.NewStoreAt(path, config.WithLockTimeout(200*time.Millisecond))
	a := character.NewAccounts(&fakeLogin{}, store, func(context.Context, int32) error {
		if _, err := other.Update(func(c *config.Config) error {
			_, err := c.SetCharacterNotes(1, "leaving")
			c.UpsertCharacter(config.Character{ID: 3, Name: "Gamma"})
			return err
		}); err != nil {
			t.Errorf("save while credentials are being deleted: %v", err)
		}
		return nil
	})

	out, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 1})
	if want := (character.SavedCharacter{CharacterID: 1, CharacterName: "Alpha", Notes: "leaving"}); err != nil || out != want {
		t.Errorf("Remove = %+v, %v; want %+v", out, err, want)
	}
	if got, want := savedCharacters(t, store), []config.Character{{ID: 2, Name: "Beta"}, {ID: 3, Name: "Gamma"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("saved characters = %+v, want %+v", got, want)
	}
}

// A store that can't be locked fails the removal before any credential goes.
func TestRemove_LockedStoreKeepsCredentials(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := config.NewStoreAt(path).Save(config.Config{Characters: []config.Character{{ID: 1, Name: "Alpha"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	release, err := filelock.Acquire(t.Context(), filepath.Join(dir, "config.lock"), time.Second)
	if err != nil {
		t.Fatalf("hold config.lock: %v", err)
	}
	store := config.NewStoreAt(path, config.WithLockTimeout(100*time.Millisecond))
	// accounts fails the test if credentials are removed.
	_, removeErr := accounts(t, &fakeLogin{}, store).Remove(t.Context(), character.RemoveInput{CharacterID: 1})
	if err := release(); err != nil {
		t.Fatalf("release config.lock: %v", err)
	}
	if want := "lock saved state: wait for lock " + filepath.Join(dir, "config.lock") + ": timed out waiting for lock"; !errors.Is(removeErr, filelock.ErrTimeout) || removeErr.Error() != want {
		t.Errorf("err = %v, want %q", removeErr, want)
	}
	if got, want := savedCharacters(t, store), []config.Character{{ID: 1, Name: "Alpha"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("saved characters = %+v, want %+v", got, want)
	}
}

// Another neat that removes the character first wins, as when the whole
// removal held the store's lock.
func TestRemove_RemovedByAnotherMeanwhile(t *testing.T) {
	store := savedStore(t, config.Character{ID: 1, Name: "Alpha"})
	a := character.NewAccounts(&fakeLogin{}, store, func(context.Context, int32) error {
		_, err := store.Update(func(c *config.Config) error { c.Characters = nil; return nil })
		return err
	})
	out, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 1})
	if !errors.Is(err, character.ErrNotFound) || err.Error() != "remove character 1: character not found" || out != (character.SavedCharacter{}) {
		t.Errorf("Remove = %+v, %v; want \"remove character 1: character not found\"", out, err)
	}
}

// stuckLock applies a change but fails to unlock afterwards, as config.Store
// reports it: joined to the change's own error.
type stuckLock struct{ fakeLoader }

func (s stuckLock) Update(change func(*config.Config) error) ([]config.Change, error) {
	return nil, errors.Join(change(&s.cfg), errBoom)
}

func TestRemove_UnlockFailureKeepsCredentials(t *testing.T) {
	store := stuckLock{fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 5, Name: "Test Pilot"}}}}}
	a := character.NewAccounts(&fakeLogin{}, store, func(_ context.Context, id int32) error {
		t.Errorf("credentials of character %d removed", id)
		return nil
	})

	_, err := a.Remove(t.Context(), character.RemoveInput{CharacterID: 5})
	if want := "remove character 5: found it, but couldn't unlock the saved characters afterwards: nothing was removed\nboom"; !errors.Is(err, errBoom) || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}
