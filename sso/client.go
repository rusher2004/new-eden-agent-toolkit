package sso

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	goesi "github.com/fnt-eve/goesi-openapi"
	"golang.org/x/oauth2"

	"github.com/rusher2004/new-eden-agent-toolkit/creds"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
)

// cachedClient is one character's authenticated client and the token
// source behind it, which GrantedScopes reads the current token from.
type cachedClient struct {
	client *http.Client
	source *persistingTokenSource
}

var (
	clientCacheMu sync.Mutex
	clientCache   = map[int32]cachedClient{}
)

// AuthenticatedClient returns an authenticated, auto-refreshing HTTP client
// for characterID, suitable for making real ESI API calls. The first call
// for a given character builds and caches the client; later calls for the
// same character reuse it — its token source (persistingTokenSource)
// refreshes the access token only when it actually expires, so callers never
// need to check expiry themselves. lockDir is the directory of the
// per-character lock files those refreshes take; building the client takes
// none.
//
// Reuse depends on the keychain still holding the refresh token the cached
// client was built from. Another neat process (`neat character add` or
// `remove` in a terminal while `neat mcp` runs) can replace or delete it
// without being able to evict this process's cache, so every call compares
// the two: a replaced token means a new client, and with it the newly
// granted scopes; a deleted one means an error wrapping creds.ErrNotFound.
//
// The token source's context is deliberately detached from ctx's
// cancellation (see refreshContext): the source keeps the context it's given
// at construction time and reuses it for every future refresh, not just the
// call that built the client. Since ctx here is the triggering MCP request's
// context, and the MCP framework cancels that context as soon as that
// request's response is written, using it directly would make every refresh
// after the first one fail with "context canceled" — permanently breaking
// the cached client for the rest of the process's life. Confirmed by direct
// reproduction before this fix, and confirmed fixed after it.
//
// Holding clientCacheMu across the entire body (including the keychain
// read) also makes this function atomic with respect to RemoveCharacter:
// the two can never interleave, so a concurrent RemoveCharacter can't have
// its keychain delete "beaten" by a stale-but-still-valid read here that
// would otherwise repopulate the cache for a character that's supposed to
// be gone.
func AuthenticatedClient(ctx context.Context, clientID string, characterID int32, userAgent, lockDir string) (*http.Client, error) {
	clientCacheMu.Lock()
	defer clientCacheMu.Unlock()

	if c, ok := clientCache[characterID]; ok {
		current, err := c.source.matchesKeychain()
		if err != nil {
			return nil, fmt.Errorf("check cached client for character %d: %w", characterID, err)
		}
		if current {
			return c.client, nil
		}
		delete(clientCache, characterID)
	}

	refreshToken, err := creds.CharacterRefreshToken(characterID)
	if err != nil {
		return nil, fmt.Errorf("load refresh token for character %d: %w", characterID, err)
	}

	// No JWKS keyfunc needed: this path never verifies/parses JWT claims,
	// only golang.org/x/oauth2's own refresh-token grant flow.
	cfg, err := goesi.NewConfig(clientID, RedirectURI, nil)
	if err != nil {
		return nil, fmt.Errorf("build ESI OAuth2 config: %w", err)
	}

	source := &persistingTokenSource{
		characterID:  characterID,
		lockDir:      lockDir,
		cfg:          cfg,
		ctx:          refreshContext(ctx, userAgent),
		refreshToken: refreshToken,
		lastSaved:    refreshToken,
	}
	// Not oauth2.NewClient, which puts a token source of its own in front of
	// this one and holds its mutex through a refresh: requests behind a stuck
	// refresh would queue there, outside the character lock's timeout.
	client := &http.Client{Transport: &oauth2.Transport{
		Source: source,
		Base:   userAgentClient(userAgent).Transport,
	}}

	clientCache[characterID] = cachedClient{client: client, source: source}
	return client, nil
}

// tokenRequestTimeout bounds one token refresh. oauth2 may send a failed
// token request a second time with the client ID in another place, and the
// limit covers both. Overridable in tests.
var tokenRequestTimeout = 30 * time.Second

// characterLockTimeout is how long to wait for a character's lock. It is
// longer than tokenRequestTimeout, so one stuck refresh ends before the next
// in line gives up. Overridable in tests.
var characterLockTimeout = 45 * time.Second

// tokenTransport sends token refreshes; nil is http.DefaultTransport.
// Overridable in tests, which answer for FC's token endpoint.
var tokenTransport http.RoundTripper

// SetRefreshForTest makes token refreshes go through transport and overrides
// how long a refresh, and a wait for a character's lock, may take.
func SetRefreshForTest(transport http.RoundTripper, request, lock time.Duration) {
	tokenTransport, tokenRequestTimeout, characterLockTimeout = transport, request, lock
}

// ResetRefreshForTest restores the real token transport and timeouts.
func ResetRefreshForTest() {
	tokenTransport, tokenRequestTimeout, characterLockTimeout = nil, 30*time.Second, 45*time.Second
}

// lockCharacter takes the lock on characterID's refresh token, which every
// neat process holds while it refreshes, replaces or deletes that token. It
// is a file in lockDir, and waiting for it longer than characterLockTimeout
// fails with an error wrapping filelock.ErrTimeout.
//
// The lock always comes before clientCacheMu and a source's mu: waiting for
// it while holding either would stall every other character's calls behind
// this one's refresh.
func lockCharacter(ctx context.Context, lockDir string, characterID int32) (release func() error, err error) {
	if lockDir == "" {
		return nil, fmt.Errorf("lock login of character %d: no lock directory given", characterID)
	}
	release, err = filelock.Acquire(ctx, filepath.Join(lockDir, fmt.Sprintf("character-%d.lock", characterID)), characterLockTimeout)
	if err != nil {
		return nil, fmt.Errorf("lock login of character %d: %w", characterID, err)
	}
	return release, nil
}

// releaseInto releases a character's lock in a defer, adding any failure to
// the function's own error.
func releaseInto(err *error, characterID int32, release func() error) {
	if rerr := release(); rerr != nil {
		*err = errors.Join(*err, fmt.Errorf("release login of character %d: %w", characterID, rerr))
	}
}

// refreshContext builds the context a character's token refreshes run in. It
// carries the HTTP client they are sent with via oauth2.HTTPClient but
// deliberately drops ctx's own cancellation — see AuthenticatedClient's doc
// comment for why that matters.
func refreshContext(ctx context.Context, userAgent string) context.Context {
	client := &http.Client{Transport: &userAgentTransport{userAgent: userAgent, base: tokenTransport}}
	return context.WithValue(context.WithoutCancel(ctx), oauth2.HTTPClient, client)
}

// persistingTokenSource supplies one character's access tokens. It keeps the
// last one until it expires, then refreshes it under the character's lock, so
// that no two neat processes refresh the same character at once, and saves
// the refresh token to creds if FC returned a different one. ESI's own SSO
// docs describe refresh tokens as reusable indefinitely, which suggests FC
// does not do this in practice, but if it did, an unsaved token would leave
// the character failing with invalid_grant in every other process and after
// a restart.
type persistingTokenSource struct {
	characterID int32
	lockDir     string
	cfg         *goesi.Config
	ctx         context.Context // from refreshContext

	// mu guards the fields below. AuthenticatedClient waits for it while
	// holding clientCacheMu, so it is never held while waiting for the
	// character's lock or for the token endpoint.
	mu           sync.Mutex
	token        *oauth2.Token // the last one fetched, nil before the first
	refreshToken string        // what the next refresh sends
	lastSaved    string        // what the keychain held when last read or saved
}

// matchesKeychain reports whether the keychain still holds the refresh token
// this source last loaded or saved. It holds mu across the keychain read, so
// a rotation Token is persisting at the same time can't be mistaken for
// another process's login.
func (s *persistingTokenSource) matchesKeychain() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, err := creds.CharacterRefreshToken(s.characterID)
	if err != nil {
		return false, err
	}
	return stored == s.lastSaved, nil
}

// Token returns the current access token, refreshing it first if it has
// expired. A valid one needs neither the character's lock nor the keychain.
// oauth2.TokenSource gives Token no context, so its waits ignore the caller's
// cancellation.
func (s *persistingTokenSource) Token() (tok *oauth2.Token, err error) {
	if tok := s.validToken(); tok != nil {
		return tok, nil
	}
	release, err := lockCharacter(context.Background(), s.lockDir, s.characterID)
	if err != nil {
		return nil, err
	}
	defer releaseInto(&err, s.characterID, release)
	// Another goroutine may have refreshed it while this one waited.
	if tok := s.validToken(); tok != nil {
		return tok, nil
	}

	// So may another process: read which refresh token is current, and stop
	// if the character was removed, rather than bring its token back.
	stored, err := creds.CharacterRefreshToken(s.characterID)
	if err != nil {
		return nil, fmt.Errorf("re-read refresh token before refreshing: %w", err)
	}
	ctx, cancel := context.WithTimeout(s.ctx, tokenRequestTimeout)
	defer cancel()
	tok, err = s.cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: s.adopt(stored)}).Token()
	if err != nil {
		return nil, err
	}
	s.keep(tok)
	return tok, nil
}

// validToken returns the last access token if it hasn't expired, else nil.
func (s *persistingTokenSource) validToken() *oauth2.Token {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token.Valid() {
		return s.token
	}
	return nil
}

// adopt switches to the keychain's refresh token if another process replaced
// it, and returns the one to refresh with. The two can also differ because an
// earlier save failed; then this source's own is the newer one and stays.
func (s *persistingTokenSource) adopt(stored string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if stored != s.lastSaved {
		s.refreshToken, s.lastSaved = stored, stored
	}
	return s.refreshToken
}

// keep records a freshly fetched token and saves its refresh token if it is
// not the one in the keychain.
func (s *persistingTokenSource) keep(tok *oauth2.Token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = tok
	if tok.RefreshToken != "" {
		s.refreshToken = tok.RefreshToken
	}
	if s.refreshToken == s.lastSaved {
		return
	}
	// Best-effort: a failure here doesn't invalidate the access token
	// we're about to return (still perfectly usable for this process's
	// remaining lifetime), and Token()'s only return channel has no way
	// to report a side-effect failure without also failing the
	// (successful) primary result. This source keeps the new token and
	// tries to save again after its next refresh. Until a save succeeds,
	// every other neat process, and this one after a restart, reads the old
	// token from the keychain.
	if saveErr := creds.SaveCharacterRefreshToken(s.characterID, s.refreshToken); saveErr == nil {
		s.lastSaved = s.refreshToken
	}
}

// replaceCharacterRefreshToken persists a freshly-issued refresh token for
// characterID and evicts any cached authenticated client for it, holding
// the character's lock and then clientCacheMu across both steps. Without the
// eviction, re-adding a character whose old refresh token FC had revoked
// would save the new token to the keychain while AuthenticatedClient kept
// returning the cached client still built around the dead one — every ESI
// call for that character would keep failing with "invalid_grant" until the
// process restarted. Holding the mutex across the keychain write (same as
// RemoveCharacter) means a concurrent AuthenticatedClient call either sees
// the old cache entry before the swap or rebuilds from the new token after
// it, never caches a client built from the old token after eviction. The
// lock keeps a refresh already under way, here or in another process, from
// saving over the new token.
func replaceCharacterRefreshToken(ctx context.Context, characterID int32, refreshToken, lockDir string) (err error) {
	release, err := lockCharacter(ctx, lockDir, characterID)
	if err != nil {
		return fmt.Errorf("save refresh token for character %d: %w", characterID, err)
	}
	defer releaseInto(&err, characterID, release)
	clientCacheMu.Lock()
	defer clientCacheMu.Unlock()

	if err := creds.SaveCharacterRefreshToken(characterID, refreshToken); err != nil {
		return fmt.Errorf("save refresh token for character %d: %w", characterID, err)
	}
	delete(clientCache, characterID)
	return nil
}

// RemoveCharacter deletes characterID's refresh token from the keychain and
// evicts any cached authenticated client for it, atomically with respect to
// AuthenticatedClient (both hold clientCacheMu across their entire keychain
// operation). This closes a TOCTOU where a concurrent AuthenticatedClient
// call could read the still-valid refresh token and populate the cache
// after the credential was already deleted, leaving a live, working client
// cached indefinitely for a character that's supposed to be gone.
//
// It first takes the character's lock in lockDir, so a refresh in any neat
// process finishes before the token is deleted and can't save it again
// afterwards. That wait can last characterLockTimeout, so callers must not
// hold the config store's lock. A cancelled ctx ends it with nothing deleted.
func RemoveCharacter(ctx context.Context, characterID int32, lockDir string) (err error) {
	release, err := lockCharacter(ctx, lockDir, characterID)
	if err != nil {
		return fmt.Errorf("delete refresh token for character %d: %w", characterID, err)
	}
	defer releaseInto(&err, characterID, release)
	clientCacheMu.Lock()
	defer clientCacheMu.Unlock()

	if err := creds.DeleteCharacterRefreshToken(characterID); err != nil {
		return fmt.Errorf("delete refresh token for character %d: %w", characterID, err)
	}
	delete(clientCache, characterID)
	return nil
}
