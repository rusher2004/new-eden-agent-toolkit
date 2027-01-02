package sso_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/creds"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/rusher2004/new-eden-agent-toolkit/sso"
)

func TestAuthenticatedClient_CachesPerCharacter(t *testing.T) {
	keyring.MockInit()
	if err := creds.SaveCharacterRefreshToken(1, "refresh-1"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}

	c1, err := sso.AuthenticatedClient(context.Background(), "client-id", 1, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("first AuthenticatedClient: %v", err)
	}
	c2, err := sso.AuthenticatedClient(context.Background(), "client-id", 1, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("second AuthenticatedClient: %v", err)
	}
	if c1 != c2 {
		t.Errorf("c1 = %p, c2 = %p, want same pointer (cache hit)", c1, c2)
	}
}

// Another neat process, such as `neat character add` in a terminal, writes
// the keychain without being able to evict this process's cached client.
func TestAuthenticatedClient_TokenReplacedByAnotherProcess_RebuildsClient(t *testing.T) {
	keyring.MockInit()
	const characterID int32 = 60
	if err := creds.SaveCharacterRefreshToken(characterID, "refresh-old"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
	before, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient before the other login: %v", err)
	}

	if err := creds.SaveCharacterRefreshToken(characterID, "refresh-new"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
	after, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient after the other login: %v", err)
	}
	if after == before {
		t.Error("got the client built from the replaced refresh token, want a new one")
	}

	again, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient again: %v", err)
	}
	if again != after {
		t.Error("the rebuilt client was not cached")
	}
}

func TestAuthenticatedClient_TokenRemovedByAnotherProcess_ReturnsError(t *testing.T) {
	keyring.MockInit()
	const characterID int32 = 61
	if err := creds.SaveCharacterRefreshToken(characterID, "refresh-61"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
	if _, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir()); err != nil {
		t.Fatalf("AuthenticatedClient before removal: %v", err)
	}
	if err := creds.DeleteCharacterRefreshToken(characterID); err != nil {
		t.Fatalf("DeleteCharacterRefreshToken: %v", err)
	}
	if _, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir()); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("err = %v, want wrapping creds.ErrNotFound", err)
	}
}

func TestAuthenticatedClient_DifferentCharactersGetDifferentClients(t *testing.T) {
	keyring.MockInit()
	if err := creds.SaveCharacterRefreshToken(2, "refresh-2"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
	if err := creds.SaveCharacterRefreshToken(3, "refresh-3"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}

	c1, err := sso.AuthenticatedClient(context.Background(), "client-id", 2, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient(2): %v", err)
	}
	c2, err := sso.AuthenticatedClient(context.Background(), "client-id", 3, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient(3): %v", err)
	}
	if c1 == c2 {
		t.Error("c1 == c2, want distinct pointers for different characters")
	}
}

func TestAuthenticatedClient_UnknownCharacter_ReturnsError(t *testing.T) {
	keyring.MockInit()
	_, err := sso.AuthenticatedClient(context.Background(), "client-id", 999, "test-agent", t.TempDir())
	if !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("err = %v, want wrapping creds.ErrNotFound", err)
	}
}

func TestRemoveCharacter_RemovesCachedEntry(t *testing.T) {
	keyring.MockInit()
	if err := creds.SaveCharacterRefreshToken(4, "refresh-4"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}

	if _, err := sso.AuthenticatedClient(context.Background(), "client-id", 4, "test-agent", t.TempDir()); err != nil {
		t.Fatalf("first AuthenticatedClient: %v", err)
	}
	if err := sso.RemoveCharacter(t.Context(), 4, t.TempDir()); err != nil {
		t.Fatalf("RemoveCharacter: %v", err)
	}

	// A fresh AuthenticatedClient call must now fail -- the credential is
	// gone, and no stale cached entry should still satisfy it.
	if _, err := sso.AuthenticatedClient(context.Background(), "client-id", 4, "test-agent", t.TempDir()); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("err = %v, want wrapping creds.ErrNotFound after RemoveCharacter", err)
	}
}

// TestAuthenticatedClient_RemoveCharacter_NoResurrection guards against a
// confirmed TOCTOU: previously, a concurrent AuthenticatedClient call could
// read the still-valid refresh token and populate the cache after
// RemoveCharacter had already deleted the credential, leaving a live,
// working client cached indefinitely for a character that's supposed to be
// gone. clientCacheMu serializes AuthenticatedClient with RemoveCharacter's
// delete and eviction, so regardless of which one actually runs
// first, the outcome afterward is deterministic: the cache can never end
// up holding a client for a character whose credential is already deleted.
func TestAuthenticatedClient_RemoveCharacter_NoResurrection(t *testing.T) {
	keyring.MockInit()
	const characterID int32 = 55
	if err := creds.SaveCharacterRefreshToken(characterID, "refresh-55"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}

	lockDir := t.TempDir()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir()) //nolint:errcheck // outcome checked below regardless of which goroutine wins
	}()
	go func() {
		defer wg.Done()
		sso.RemoveCharacter(context.Background(), characterID, lockDir) //nolint:errcheck // outcome checked below regardless of which goroutine wins
	}()
	wg.Wait()

	if _, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir()); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("err = %v, want wrapping creds.ErrNotFound -- a cached client survived concurrent removal (TOCTOU not closed)", err)
	}
}

// --- token refresh ---

// tokenEndpoint answers for FC's token endpoint. A refresh with refresh token
// R returns accessToken(R), and requests records every R it was sent.
type tokenEndpoint struct {
	// expiresIn is the lifetime of each access token in seconds. oauth2 counts
	// one as expired 10 seconds early, so 1 makes every call refresh.
	expiresIn int
	// reject lists refresh tokens refused with invalid_grant.
	reject []string
	// rotate maps a refresh token to the one returned in its place.
	rotate map[string]string
	// delay is how long each answer takes.
	delay time.Duration
	// stuck leaves every request unanswered until the client gives up.
	stuck bool

	received chan string // each request's refresh token, as it arrives

	mu           sync.Mutex
	requests     []string
	active, peak int
}

// refreshUserAgent is what every refresh must be sent with.
var refreshUserAgent = sso.UserAgent("test")

const (
	requestTimeout = 5 * time.Second
	lockTimeout    = 10 * time.Second
)

// start serves e as the token endpoint for every client built afterwards,
// with request and lock as the refresh and lock timeouts.
func (e *tokenEndpoint) start(t *testing.T, request, lock time.Duration) {
	t.Helper()
	e.received = make(chan string, 16)
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refresh := r.FormValue("refresh_token")
		if got := r.Header.Get("User-Agent"); got != refreshUserAgent {
			t.Errorf("token request User-Agent = %q, want %q", got, refreshUserAgent)
		}
		e.mu.Lock()
		e.requests = append(e.requests, refresh)
		e.active++
		e.peak = max(e.peak, e.active)
		e.mu.Unlock()
		defer func() {
			e.mu.Lock()
			e.active--
			e.mu.Unlock()
		}()
		e.received <- refresh
		if e.stuck {
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		time.Sleep(e.delay)
		w.Header().Set("Content-Type", "application/json")
		if slices.Contains(e.reject, refresh) {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		next := refresh
		if r, ok := e.rotate[refresh]; ok {
			next = r
		}
		if err := json.NewEncoder(w).Encode(map[string]any{
			"access_token": accessToken(refresh), "token_type": "Bearer", "refresh_token": next, "expires_in": e.expiresIn,
		}); err != nil {
			t.Errorf("answer token request: %v", err)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	sso.SetRefreshForTest(redirectTo{target}, request, lock)
	t.Cleanup(sso.ResetRefreshForTest)
}

func (e *tokenEndpoint) seen() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.requests)
}

// waitRequest waits for a token request to arrive.
func (e *tokenEndpoint) waitRequest(t *testing.T) {
	t.Helper()
	select {
	case <-e.received:
	case <-time.After(5 * time.Second):
		t.Fatal("the token endpoint got no request")
	}
}

// redirectTo sends every request to target, whatever host it names.
type redirectTo struct{ target *url.URL }

func (r redirectTo) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host, req.Host = r.target.Scheme, r.target.Host, ""
	return http.DefaultTransport.RoundTrip(req)
}

var lastCharacter atomic.Int32

// newCharacter returns a character ID no other test uses: clients are cached
// for the life of the process, along with the endpoint they refresh from.
func newCharacter() int32 { return 1000 + lastCharacter.Add(1) }

// accessToken is the access token tokenEndpoint gives for refreshToken. It
// names it as its only scope.
func accessToken(refreshToken string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(fmt.Appendf(nil, `{"scp":[%q]}`, refreshToken)) + ".sig"
}

// startESI serves an API that answers, after delay, with the Authorization
// header it was sent.
func startESI(t *testing.T, delay time.Duration) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		fmt.Fprint(w, r.Header.Get("Authorization"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type callResult struct {
	auth string
	err  error
}

// call makes one API call in the background, which needs an access token.
func call(c *http.Client, api string) <-chan callResult {
	out := make(chan callResult, 1)
	go func() {
		resp, err := c.Get(api)
		if err != nil {
			out <- callResult{err: err}
			return
		}
		body, err := io.ReadAll(resp.Body)
		out <- callResult{string(body), errors.Join(err, resp.Body.Close())}
	}()
	return out
}

// within returns what ch delivers, failing the test if that takes over limit.
func within[T any](t *testing.T, ch <-chan T, limit time.Duration, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(limit):
		t.Fatalf("%s: no result within %v", what, limit)
		panic("unreachable")
	}
}

func wantAuth(t *testing.T, got callResult, refreshToken string) {
	t.Helper()
	if want := "Bearer " + accessToken(refreshToken); got.err != nil || got.auth != want {
		t.Errorf("call = %q, %v; want %q", got.auth, got.err, want)
	}
}

func saveToken(t *testing.T, characterID int32, token string) {
	t.Helper()
	if err := creds.SaveCharacterRefreshToken(characterID, token); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
}

func wantStored(t *testing.T, characterID int32, want string) {
	t.Helper()
	if got, err := creds.CharacterRefreshToken(characterID); err != nil || got != want {
		t.Errorf("stored refresh token = %q, %v; want %q", got, err, want)
	}
}

func client(t *testing.T, characterID int32, lockDir string) *http.Client {
	t.Helper()
	c, err := sso.AuthenticatedClient(t.Context(), "client-id", characterID, refreshUserAgent, lockDir)
	if err != nil {
		t.Fatalf("AuthenticatedClient(%d): %v", characterID, err)
	}
	return c
}

// clientSoon is client, failing the test if it doesn't return promptly.
func clientSoon(t *testing.T, characterID int32, lockDir string) *http.Client {
	t.Helper()
	type built struct {
		c   *http.Client
		err error
	}
	ch := make(chan built, 1)
	go func() {
		c, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, refreshUserAgent, lockDir)
		ch <- built{c, err}
	}()
	got := within(t, ch, 2*time.Second, fmt.Sprintf("AuthenticatedClient(%d)", characterID))
	if got.err != nil {
		t.Fatalf("AuthenticatedClient(%d): %v", characterID, got.err)
	}
	return got.c
}

// twoClients returns two clients for one character with a token source each,
// as two neat processes would have. The keychain ends up holding token.
func twoClients(t *testing.T, characterID int32, token, lockDir string) (*http.Client, *http.Client) {
	t.Helper()
	saveToken(t, characterID, "before-"+token)
	first := client(t, characterID, lockDir)
	saveToken(t, characterID, token)
	second := client(t, characterID, lockDir)
	if first == second {
		t.Fatal("got one client twice, want two")
	}
	return first, second
}

// holdLock takes characterID's lock as another neat process would. The
// returned release may be called once; the test's cleanup does otherwise.
func holdLock(t *testing.T, characterID int32, lockDir string) (release func()) {
	t.Helper()
	unlock, err := filelock.Acquire(t.Context(), filepath.Join(lockDir, fmt.Sprintf("character-%d.lock", characterID)), time.Second)
	if err != nil {
		t.Fatalf("hold lock: %v", err)
	}
	once := sync.OnceFunc(func() {
		if err := unlock(); err != nil {
			t.Errorf("release lock: %v", err)
		}
	})
	t.Cleanup(once)
	return once
}

// stillWaiting fails the test if ch delivers within a moment.
func stillWaiting[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("%s finished with %v while the character's lock was held", what, v)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestRefreshUsesTokenRotatedByAnotherProcess(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200, reject: []string{"old"}}
	e.start(t, requestTimeout, lockTimeout)
	dir, api := t.TempDir(), startESI(t, 0)

	saveToken(t, id, "old")
	c := client(t, id, dir)
	saveToken(t, id, "new")

	wantAuth(t, <-call(c, api), "new")
	if got := e.seen(); !slices.Equal(got, []string{"new"}) {
		t.Errorf("token requests = %q, want one with the new token", got)
	}
	wantStored(t, id, "new")
	if client(t, id, dir) != c {
		t.Error("the client was rebuilt though it already uses the keychain's token")
	}
}

func TestRefreshPersistsRotatedToken(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1, rotate: map[string]string{"first": "second"}}
	e.start(t, requestTimeout, lockTimeout)
	dir, api := t.TempDir(), startESI(t, 0)

	saveToken(t, id, "first")
	c := client(t, id, dir)
	wantAuth(t, <-call(c, api), "first")
	wantStored(t, id, "second")
	if client(t, id, dir) != c {
		t.Error("the client was rebuilt after its own rotation")
	}
	wantAuth(t, <-call(c, api), "second")
	wantStored(t, id, "second")
	if got := e.seen(); !slices.Equal(got, []string{"first", "second"}) {
		t.Errorf("token requests = %q, want first then second", got)
	}
}

func TestRefreshesOfOneCharacterAreSerialized(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200, delay: 100 * time.Millisecond}
	e.start(t, requestTimeout, lockTimeout)
	api := startESI(t, 0)
	a, b := twoClients(t, id, "shared", t.TempDir())

	first, second := call(a, api), call(b, api)
	wantAuth(t, <-first, "shared")
	wantAuth(t, <-second, "shared")
	if got := e.seen(); !slices.Equal(got, []string{"shared", "shared"}) {
		t.Errorf("token requests = %q, want one from each source", got)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.peak != 1 {
		t.Errorf("%d token requests at once, want 1", e.peak)
	}
}

// Calls that wait behind one source's refresh use the token it got.
func TestConcurrentCallsShareOneRefresh(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200, delay: 100 * time.Millisecond}
	e.start(t, requestTimeout, lockTimeout)
	api := startESI(t, 0)
	saveToken(t, id, "shared")
	c := client(t, id, t.TempDir())

	var calls []<-chan callResult
	for range 5 {
		calls = append(calls, call(c, api))
	}
	for _, ch := range calls {
		wantAuth(t, <-ch, "shared")
	}
	if got := e.seen(); !slices.Equal(got, []string{"shared"}) {
		t.Errorf("token requests = %q, want one", got)
	}
}

func TestRemoveCharacterWaitsForRefresh(t *testing.T) {
	keyring.MockInit()
	id, other := newCharacter(), newCharacter()
	dir := t.TempDir()
	saveToken(t, id, "mine")
	saveToken(t, other, "other")
	release := holdLock(t, id, dir)

	removed := make(chan error, 1)
	go func() { removed <- sso.RemoveCharacter(context.Background(), id, dir) }()
	stillWaiting(t, removed, "RemoveCharacter")
	wantStored(t, id, "mine")
	clientSoon(t, other, dir)

	release()
	if err := within(t, removed, 5*time.Second, "RemoveCharacter"); err != nil {
		t.Errorf("RemoveCharacter: %v", err)
	}
	if _, err := creds.CharacterRefreshToken(id); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("stored refresh token err = %v, want creds.ErrNotFound", err)
	}
}

func TestRemoveCharacter_CancelledWhileWaitingKeepsToken(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	dir := t.TempDir()
	saveToken(t, id, "mine")
	holdLock(t, id, dir)

	ctx, cancel := context.WithCancel(t.Context())
	removed := make(chan error, 1)
	go func() { removed <- sso.RemoveCharacter(ctx, id, dir) }()
	stillWaiting(t, removed, "RemoveCharacter")
	cancel()
	if err := within(t, removed, 5*time.Second, "RemoveCharacter"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	wantStored(t, id, "mine")
}

func TestRefreshAfterRemovalFails(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200}
	e.start(t, requestTimeout, lockTimeout)
	dir, api := t.TempDir(), startESI(t, 0)
	saveToken(t, id, "mine")
	c := client(t, id, dir)
	release := holdLock(t, id, dir)

	result := call(c, api)
	stillWaiting(t, result, "the refresh")
	if err := creds.DeleteCharacterRefreshToken(id); err != nil {
		t.Fatalf("DeleteCharacterRefreshToken: %v", err)
	}
	// Besides the check, this takes the source's mutex after the delete, which
	// orders the delete before the refresh's read for the race detector: the
	// mock keychain is a plain map, and a file lock is invisible to it.
	if _, err := sso.AuthenticatedClient(t.Context(), "client-id", id, refreshUserAgent, dir); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("AuthenticatedClient while the refresh waits: err = %v, want creds.ErrNotFound", err)
	}
	release()

	if got := within(t, result, 5*time.Second, "the refresh"); !errors.Is(got.err, creds.ErrNotFound) {
		t.Errorf("call = %q, %v; want an error wrapping creds.ErrNotFound", got.auth, got.err)
	}
	if got := e.seen(); len(got) != 0 {
		t.Errorf("token requests = %q, want none", got)
	}
	if got, err := creds.CharacterRefreshToken(id); !errors.Is(err, creds.ErrNotFound) {
		t.Errorf("stored refresh token = %q, %v; want none", got, err)
	}
}

func TestRefreshWithUnreadableKeychainFails(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200}
	e.start(t, requestTimeout, lockTimeout)
	saveToken(t, id, "mine")
	c := client(t, id, t.TempDir())

	errLocked := errors.New("keychain locked")
	keyring.MockInitWithError(errLocked)
	if got := <-call(c, startESI(t, 0)); !errors.Is(got.err, errLocked) {
		t.Errorf("call = %q, %v; want an error wrapping the keychain's", got.auth, got.err)
	}
	if got := e.seen(); len(got) != 0 {
		t.Errorf("token requests = %q, want none", got)
	}
}

func TestStuckRefreshTimesOutWaiters(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	const request = 3 * time.Second
	e := &tokenEndpoint{stuck: true}
	e.start(t, request, 500*time.Millisecond)
	api := startESI(t, 0)
	a, b := twoClients(t, id, "mine", t.TempDir())

	start := time.Now()
	first := call(a, api)
	e.waitRequest(t)
	if got := within(t, call(b, api), request, "the waiting call"); !errors.Is(got.err, filelock.ErrTimeout) {
		t.Errorf("waiting call = %q, %v; want an error wrapping filelock.ErrTimeout", got.auth, got.err)
	}
	if got := within(t, first, 3*request, "the stuck call"); !errors.Is(got.err, context.DeadlineExceeded) {
		t.Errorf("stuck call = %q, %v; want context.DeadlineExceeded", got.auth, got.err)
	}
	// oauth2 tries a failed request twice; the limit covers both.
	if took := time.Since(start); took < request || took >= 2*request {
		t.Errorf("the stuck refresh took %v, want about %v", took, request)
	}
	if got := e.seen(); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("token requests = %q, want only the stuck one", got)
	}
	wantStored(t, id, "mine")
}

// The limit on a refresh is not one on the ESI calls made with its token.
func TestESICallOutlastsRefreshTimeout(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200}
	e.start(t, 300*time.Millisecond, lockTimeout)
	saveToken(t, id, "mine")
	c := client(t, id, t.TempDir())
	if c.Timeout != 0 {
		t.Errorf("client timeout = %v, want none", c.Timeout)
	}
	wantAuth(t, <-call(c, startESI(t, 600*time.Millisecond)), "mine")
}

func TestValidTokenNeedsNoLock(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	e := &tokenEndpoint{expiresIn: 1200}
	e.start(t, requestTimeout, lockTimeout)
	dir, api := t.TempDir(), startESI(t, 0)
	saveToken(t, id, "mine")
	c := client(t, id, dir)
	wantAuth(t, <-call(c, api), "mine")

	holdLock(t, id, dir)
	wantAuth(t, within(t, call(c, api), 2*time.Second, "a call with a valid token"), "mine")
	type granted struct {
		scopes []string
		err    error
	}
	ch := make(chan granted, 1)
	go func() {
		scopes, err := sso.GrantedScopes(context.Background(), "client-id", id, refreshUserAgent, dir)
		ch <- granted{scopes, err}
	}()
	if got := within(t, ch, 2*time.Second, "GrantedScopes"); got.err != nil || !slices.Equal(got.scopes, []string{"mine"}) {
		t.Errorf("GrantedScopes = %q, %v; want [mine]", got.scopes, got.err)
	}
	if got := e.seen(); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("token requests = %q, want only the first call's", got)
	}
}

func TestStuckRefreshDoesNotStallOtherCharacters(t *testing.T) {
	keyring.MockInit()
	id, other := newCharacter(), newCharacter()
	e := &tokenEndpoint{stuck: true}
	e.start(t, 3*time.Second, lockTimeout)
	dir := t.TempDir()
	saveToken(t, id, "mine")
	saveToken(t, other, "other")
	c := client(t, id, dir)

	stuck := call(c, startESI(t, 0))
	e.waitRequest(t)
	if clientSoon(t, id, dir) != c {
		t.Error("the stuck character's client was rebuilt")
	}
	clientSoon(t, other, dir)
	select {
	case got := <-stuck:
		t.Errorf("the refresh ended early: %q, %v", got.auth, got.err)
	default:
	}
	if got := within(t, stuck, 10*time.Second, "the stuck call"); got.err == nil {
		t.Errorf("stuck call = %q, want an error", got.auth)
	}
}

func TestNoLockDirectoryIsAnError(t *testing.T) {
	keyring.MockInit()
	id := newCharacter()
	saveToken(t, id, "mine")
	err := sso.RemoveCharacter(t.Context(), id, "")
	if want := fmt.Sprintf("delete refresh token for character %d: lock login of character %[1]d: no lock directory given", id); err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
	wantStored(t, id, "mine")
}
