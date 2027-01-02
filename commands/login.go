package commands

import (
	"context"
	"fmt"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/sso"
)

// ssoLogin is the ESI login flow as character.Accounts sees it. It carries the
// ESI client ID, User-Agent and lock directory that sso's functions take, and
// converts between character's login types and sso's.
type ssoLogin struct {
	clientID  string
	userAgent string
	lockDir   string
}

func (ssoLogin) ScopesFor(groups []string) ([]string, error) { return sso.ScopesFor(groups) }

func (ssoLogin) GrantedGroups(scopes []string) []string { return sso.GrantedGroups(scopes) }

func (l ssoLogin) GrantedScopes(ctx context.Context, characterID int32) ([]string, error) {
	return sso.GrantedScopes(ctx, l.clientID, characterID, l.userAgent, l.lockDir)
}

// ScopeGroups lists every group a login can request, marking the always
// granted one.
func (ssoLogin) ScopeGroups() []character.ScopeGroupInfo {
	out := make([]character.ScopeGroupInfo, len(sso.ScopeGroups))
	for i, g := range sso.ScopeGroups {
		out[i] = character.ScopeGroupInfo{Name: g.Name, Description: g.Description, Default: g.Name == sso.DefaultScopeGroup, Scopes: g.Scopes}
	}
	return out
}

// removeCredentials deletes a character's refresh token and its cached client.
func (l ssoLogin) removeCredentials(ctx context.Context, characterID int32) error {
	return sso.RemoveCharacter(ctx, characterID, l.lockDir)
}

func (l ssoLogin) AddCharacters(ctx context.Context, opts character.LoginOptions) ([]character.LoginCharacter, error) {
	ssoOpts := sso.AddOptions{Scopes: opts.Scopes, LockDir: l.lockDir, OnReady: opts.OnReady}
	if opts.OnAdded != nil {
		ssoOpts.OnAdded = func(c sso.Character) error { return opts.OnAdded(loginCharacter(c)) }
	}
	if opts.SavedCharacters != nil {
		ssoOpts.SavedCharacters = func() ([]sso.Character, error) {
			saved, err := opts.SavedCharacters()
			if err != nil {
				return nil, fmt.Errorf("list saved characters for the login page: %w", err)
			}
			out := make([]sso.Character, len(saved))
			for i, c := range saved {
				out[i] = sso.Character(c)
			}
			return out, nil
		}
	}
	if a := opts.Accounts; a != nil {
		ssoOpts.Accounts = &sso.AccountEditor{Set: a.Set, Rename: a.Rename, Delete: a.Delete}
	}
	chars, err := sso.AddCharacters(ctx, l.clientID, l.userAgent, ssoOpts)
	if err != nil {
		return nil, fmt.Errorf("log in characters: %w", err)
	}
	out := make([]character.LoginCharacter, len(chars))
	for i, c := range chars {
		out[i] = loginCharacter(c)
	}
	return out, nil
}

// loginCharacter converts sso's character to character's; the two have the same
// fields, so the conversion fails to compile if either one changes.
func loginCharacter(c sso.Character) character.LoginCharacter { return character.LoginCharacter(c) }
