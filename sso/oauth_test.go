package sso_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/zalando/go-keyring"
	"golang.org/x/oauth2"

	goesi "github.com/fnt-eve/goesi-openapi"

	"github.com/rusher2004/new-eden-agent-toolkit/creds"
	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
	"github.com/rusher2004/new-eden-agent-toolkit/sso"
)

func TestMain(m *testing.M) {
	keyring.MockInit()
	m.Run()
}

const fakeAuthURL = "https://login.eveonline.com/v2/oauth/authorize"

// fakeOAuthConfig logs in whichever character its code names: code
// "char-<id>" returns the character in chars with that ID.
type fakeOAuthConfig struct {
	chars map[string]sso.Character
	// upstreamURL, if set, is fetched during Exchange with the context's
	// oauth2.HTTPClient, so a test can see what that client sends.
	upstreamURL string
}

func (f *fakeOAuthConfig) AuthURL(state string, scopes []string) string {
	return fakeAuthURL + "?state=" + url.QueryEscape(state)
}

func (f *fakeOAuthConfig) Exchange(ctx context.Context, code, state, expectedState string) (*oauth2.Token, *goesi.ESIJWTClaims, error) {
	if state != expectedState {
		return nil, nil, errors.New("state mismatch")
	}
	if f.upstreamURL != "" {
		client, _ := ctx.Value(oauth2.HTTPClient).(*http.Client)
		if client == nil {
			client = http.DefaultClient
		}
		resp, err := client.Get(f.upstreamURL)
		if err != nil {
			return nil, nil, err
		}
		resp.Body.Close()
	}
	c, ok := f.chars[code]
	if !ok {
		return nil, nil, errors.New("unknown code")
	}
	claims := &goesi.ESIJWTClaims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: "CHARACTER:EVE:" + strconv.Itoa(int(c.ID))},
		Name:             c.Name,
		Scopes:           goesi.StringOrArray(c.Scopes),
	}
	return &oauth2.Token{RefreshToken: "refresh-" + code}, claims, nil
}

type addResult struct {
	chars []sso.Character
	err   error
}

// session drives one ExportedAddCharacters call as the browser would.
type session struct {
	t        *testing.T
	base     string
	authURLs chan string
	result   chan addResult
	added    chan sso.Character
	client   *http.Client
}

// startSession starts an add-characters session against fake on an
// ephemeral port and waits until it is listening.
func startSession(t *testing.T, ctx context.Context, fake *fakeOAuthConfig, userAgent string) *session {
	t.Helper()
	return startSessionWithBrowser(t, ctx, fake, userAgent, nil)
}

// startSessionWithBrowser is startSession with openBrowser as the browser
// launcher, or one that records each launch's URL when it is nil.
func startSessionWithBrowser(t *testing.T, ctx context.Context, fake *fakeOAuthConfig, userAgent string, openBrowser func(rawURL string) error) *session {
	t.Helper()
	return startSessionWith(t, ctx, fake, userAgent, openBrowser, nil)
}

// startSessionWith is startSessionWithBrowser with a hook to change the
// session's options before it starts.
func startSessionWith(t *testing.T, ctx context.Context, fake *fakeOAuthConfig, userAgent string, openBrowser func(rawURL string) error, configure func(*sso.AddOptions)) *session {
	t.Helper()
	t.Setenv("HOME", t.TempDir())

	s := &session{
		t:        t,
		authURLs: make(chan string, 8),
		result:   make(chan addResult, 1),
		added:    make(chan sso.Character, 8),
		// Don't follow redirects: tests assert on where each one points.
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	baseCh := make(chan string, 1)
	sso.SetListenForTest("127.0.0.1:0", func(base string) { baseCh <- base })
	t.Cleanup(sso.ResetListenForTest)
	if openBrowser == nil {
		openBrowser = func(rawURL string) error {
			s.authURLs <- rawURL
			return nil
		}
	}
	sso.SetOpenBrowserForTest(openBrowser)
	t.Cleanup(sso.ResetOpenBrowserForTest)

	// Cancel on cleanup so a test that fails mid-session can't leave it
	// holding the per-process lock for the tests after it.
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	lockDir := t.TempDir()
	t.Cleanup(func() { cancel(); <-done })

	go func() {
		defer close(done)
		opts := sso.AddOptions{
			Scopes:  []string{"publicData"},
			LockDir: lockDir,
			OnAdded: func(c sso.Character) error {
				s.added <- c
				return nil
			},
		}
		if configure != nil {
			configure(&opts)
		}
		chars, err := sso.ExportedAddCharacters(ctx, fake, userAgent, opts)
		s.result <- addResult{chars, err}
	}()

	select {
	case s.base = <-baseCh:
	case res := <-s.result:
		t.Fatalf("session ended before listening: %v", res.err)
	}
	return s
}

// state waits for the next browser launch and returns its OAuth2 state.
func (s *session) state() string {
	s.t.Helper()
	select {
	case raw := <-s.authURLs:
		return stateOf(s.t, raw)
	case <-time.After(5 * time.Second):
		s.t.Fatal("browser was never opened")
		return ""
	}
}

// addAnother clicks the page's "Add another character" button and returns
// the OAuth2 state of the FC login it redirects to.
func (s *session) addAnother(token string) string {
	s.t.Helper()
	resp, _ := s.post("/login", token)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, fakeAuthURL) {
		s.t.Fatalf("POST /login = %d to %q, want 303 to FC", resp.StatusCode, loc)
	}
	return stateOf(s.t, loc)
}

func stateOf(t *testing.T, authURL string) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse auth URL: %v", err)
	}
	return u.Query().Get("state")
}

func (s *session) get(path string) (*http.Response, string) {
	s.t.Helper()
	resp, err := s.client.Get(s.base + path)
	if err != nil {
		s.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatalf("read GET %s body: %v", path, err)
	}
	return resp, string(body)
}

func (s *session) post(path, token string) (*http.Response, string) {
	s.t.Helper()
	resp, err := s.client.PostForm(s.base+path, url.Values{"token": {token}})
	if err != nil {
		s.t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatalf("read POST %s body: %v", path, err)
	}
	return resp, string(body)
}

// callback plays FC redirecting the browser back with code and state.
func (s *session) callback(code, state string) *http.Response {
	s.t.Helper()
	resp, _ := s.get("/callback?" + url.Values{"code": {code}, "state": {state}}.Encode())
	return resp
}

var tokenRE = regexp.MustCompile(`data-token="([^"]+)"`)

// page loads the session page and returns its body and page token.
func (s *session) page() (body, token string) {
	s.t.Helper()
	resp, body := s.get("/")
	if resp.StatusCode != http.StatusOK {
		s.t.Fatalf("GET / status = %d, want 200", resp.StatusCode)
	}
	m := tokenRE.FindStringSubmatch(body)
	if m == nil {
		s.t.Fatalf("page has no token:\n%s", body)
	}
	return body, m[1]
}

func (s *session) wait() addResult {
	s.t.Helper()
	select {
	case res := <-s.result:
		return res
	case <-time.After(5 * time.Second):
		s.t.Fatal("session did not end")
		return addResult{}
	}
}

func pilots() *fakeOAuthConfig {
	return &fakeOAuthConfig{chars: map[string]sso.Character{
		"char-998877": {ID: 998877, Name: "Test Pilot"},
		"char-998878": {ID: 998878, Name: "Alt Pilot"},
	}}
}

func TestAddCharacters_LoginThenDone_ReturnsCharacterAndSavesToken(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")

	resp := s.callback("char-998877", s.state())
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("callback = %d to %q, want 303 to /", resp.StatusCode, resp.Header.Get("Location"))
	}
	if got := <-s.added; !reflect.DeepEqual(got, sso.Character{ID: 998877, Name: "Test Pilot"}) {
		t.Errorf("OnAdded got %+v", got)
	}

	body, token := s.page()
	for _, want := range []string{"Added Test Pilot.", "characters/998877/portrait", `<span class="badge">New</span>`, "Add another character", "Close this tab"} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %q", want)
		}
	}

	if again, _ := s.page(); strings.Contains(again, "Added Test Pilot.") {
		t.Error("success toast shown again on reload, want it shown once")
	}

	resp, body = s.post("/done", token)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "All set") {
		t.Errorf("POST /done = %d, body missing 'All set'", resp.StatusCode)
	}

	res := s.wait()
	if res.err != nil {
		t.Fatalf("AddCharacters error: %v", res.err)
	}
	if want := []sso.Character{{ID: 998877, Name: "Test Pilot"}}; !reflect.DeepEqual(res.chars, want) {
		t.Errorf("characters = %+v, want %+v", res.chars, want)
	}
	if got, err := creds.CharacterRefreshToken(998877); err != nil || got != "refresh-char-998877" {
		t.Errorf("saved refresh token = %q, %v; want refresh-char-998877", got, err)
	}
}

func TestAddCharacters_AddAnother_ReturnsBothCharacters(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.callback("char-998877", s.state())
	_, token := s.page()

	s.callback("char-998878", s.addAnother(token))

	body, token := s.page()
	if !strings.Contains(body, "Added Alt Pilot.") {
		t.Error("page doesn't confirm the second character")
	}
	s.post("/done", token)

	res := s.wait()
	want := []sso.Character{{ID: 998877, Name: "Test Pilot"}, {ID: 998878, Name: "Alt Pilot"}}
	if res.err != nil || !reflect.DeepEqual(res.chars, want) {
		t.Errorf("result = %+v, %v; want %+v", res.chars, res.err, want)
	}
}

func TestAddCharacters_MismatchedState_IgnoredAndRealLoginStillWorks(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	state := s.state()

	if resp := s.callback("char-998878", "forged-state"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("forged callback status = %d, want 400", resp.StatusCode)
	}
	s.callback("char-998877", state)
	_, token := s.page()
	s.post("/done", token)

	res := s.wait()
	if want := []sso.Character{{ID: 998877, Name: "Test Pilot"}}; res.err != nil || !reflect.DeepEqual(res.chars, want) {
		t.Errorf("result = %+v, %v; want %+v", res.chars, res.err, want)
	}
}

func TestAddCharacters_StateIsSingleUse(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	state := s.state()
	s.callback("char-998877", state)

	if resp := s.callback("char-998877", state); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("replayed callback status = %d, want 400", resp.StatusCode)
	}
	_, token := s.page()
	s.post("/done", token)
	s.wait()
}

func TestAddCharacters_SSOError_ShownAndReturnedWhenNothingAdded(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	state := s.state()
	s.get("/callback?" + url.Values{"error": {"access_denied"}, "state": {state}}.Encode())

	body, token := s.page()
	if !strings.Contains(body, "access_denied") {
		t.Error("page doesn't show the SSO error")
	}
	s.post("/done", token)

	res := s.wait()
	if res.err == nil || !strings.Contains(res.err.Error(), "access_denied") {
		t.Errorf("err = %v, want the SSO error", res.err)
	}
}

func TestAddCharacters_PageClosed_EndsAfterGrace(t *testing.T) {
	sso.SetTimeoutsForTest(time.Minute, time.Minute, 50*time.Millisecond)
	t.Cleanup(sso.ResetTimeoutsForTest)
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.callback("char-998877", s.state())
	_, token := s.page()

	s.post("/closed", token)

	res := s.wait()
	if want := []sso.Character{{ID: 998877, Name: "Test Pilot"}}; res.err != nil || !reflect.DeepEqual(res.chars, want) {
		t.Errorf("result = %+v, %v; want %+v", res.chars, res.err, want)
	}
}

func TestAddCharacters_PageClosedDuringLogin_KeepsWaitingForCallback(t *testing.T) {
	sso.SetTimeoutsForTest(time.Minute, time.Minute, 50*time.Millisecond)
	t.Cleanup(sso.ResetTimeoutsForTest)
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.callback("char-998877", s.state())
	_, token := s.page()

	// "Add another" navigates the page to FC, firing the close beacon.
	second := s.addAnother(token)
	s.post("/closed", token)
	time.Sleep(150 * time.Millisecond)

	if resp := s.callback("char-998878", second); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback after beacon = %d, want 303", resp.StatusCode)
	}
	_, token = s.page()
	s.post("/done", token)
	if res := s.wait(); len(res.chars) != 2 {
		t.Errorf("characters = %+v, want both", res.chars)
	}
}

func TestAddCharacters_PageIdle_Ends(t *testing.T) {
	sso.SetTimeoutsForTest(time.Minute, 100*time.Millisecond, time.Minute)
	t.Cleanup(sso.ResetTimeoutsForTest)
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.callback("char-998877", s.state())

	if res := s.wait(); res.err != nil || len(res.chars) != 1 {
		t.Errorf("result = %+v, %v; want the one character", res.chars, res.err)
	}
}

func TestAddCharacters_NoCallback_TimesOut(t *testing.T) {
	sso.SetTimeoutsForTest(100*time.Millisecond, time.Minute, time.Minute)
	t.Cleanup(sso.ResetTimeoutsForTest)
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.state()

	res := s.wait()
	if res.err == nil || !strings.Contains(res.err.Error(), "timed out") {
		t.Errorf("err = %v, want a timeout", res.err)
	}
}

func TestAddCharacters_ContextCancelled_ReturnsAndFreesForRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := startSession(t, ctx, pilots(), "test-agent")
	s.state()
	cancel()
	if res := s.wait(); !errors.Is(res.err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", res.err)
	}

	retry := startSession(t, context.Background(), pilots(), "test-agent")
	retry.callback("char-998877", retry.state())
	_, token := retry.page()
	retry.post("/done", token)
	if res := retry.wait(); res.err != nil {
		t.Errorf("retry err = %v", res.err)
	}
}

// A login cancelled after a character was saved still reports the
// cancellation, and says which characters are already saved, so the user does
// not run it again for them.
func TestAddCharacters_CancelAfterSavingNamesSavedCharacters(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := startSession(t, ctx, pilots(), "test-agent")
	// The callback answers (303) only after the session recorded the
	// character, which happens after OnAdded returned, so the cancel below
	// can't come first.
	resp := s.callback("char-998877", s.state())
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback = %d, want 303 once the character is recorded", resp.StatusCode)
	}
	<-s.added
	cancel()

	res := s.wait()
	if !errors.Is(res.err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", res.err)
	}
	l, err := net.Listen("tcp", strings.TrimPrefix(s.base, "http://"))
	if err != nil {
		t.Fatalf("callback address still taken after cancel: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("close listener: %v", err)
	}
	if res.chars != nil {
		t.Errorf("chars = %+v, want none on a cancelled login", res.chars)
	}
	for _, want := range []string{"Test Pilot", "998877", "already saved"} {
		if !strings.Contains(res.err.Error(), want) {
			t.Errorf("err = %q, want it to name %q", res.err, want)
		}
	}
}

// A login cancelled while a character is still being saved waits for the save
// and names that character too.
func TestAddCharacters_CancelWhileSavingNamesTheCharacter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	saving, release := make(chan struct{}), make(chan struct{})
	s := startSessionWith(t, ctx, pilots(), "test-agent", nil, func(o *sso.AddOptions) {
		o.OnAdded = func(sso.Character) error {
			close(saving)
			<-release
			return nil
		}
	})
	state := s.state()
	answered := make(chan error, 1)
	go func() {
		resp, err := s.client.Get(s.base + "/callback?" + url.Values{"code": {"char-998877"}, "state": {state}}.Encode())
		if err == nil {
			err = resp.Body.Close()
		}
		answered <- err
	}()
	select {
	case <-saving:
	case err := <-answered:
		t.Fatalf("callback answered before saving: %v", err)
	}
	cancel()
	// Give the session time to notice the cancel before the save completes.
	time.Sleep(50 * time.Millisecond)
	close(release)

	res := s.wait()
	if !errors.Is(res.err, context.Canceled) || !strings.Contains(res.err.Error(), "already saved: Test Pilot (998877)") {
		t.Errorf("err = %v, want a cancel naming Test Pilot (998877) as already saved", res.err)
	}
	if err := <-answered; err != nil {
		t.Errorf("callback: %v", err)
	}
}

// OnReady tells the user where the login page is, so the page must answer by
// the time it runs.
func TestAddCharacters_OnReadyRunsAfterListening(t *testing.T) {
	type visit struct {
		url    string
		status int
		err    error
	}
	visits := make(chan visit, 2)
	s := startSessionWith(t, context.Background(), pilots(), "test-agent", nil, func(o *sso.AddOptions) {
		o.OnReady = func(pageURL string) {
			v := visit{url: pageURL}
			resp, err := http.Get(pageURL)
			if err != nil {
				v.err = err
			} else {
				v.status, v.err = resp.StatusCode, resp.Body.Close()
			}
			visits <- v
		}
	})
	s.state() // the browser opens after OnReady returned

	select {
	case v := <-visits:
		if v.err != nil || v.status != http.StatusOK || v.url != s.base+"/" {
			t.Errorf("page at %q from OnReady = %d, %v; want 200 at %s/", v.url, v.status, v.err, s.base)
		}
	default:
		t.Error("the browser opened before OnReady ran")
	}

	_, token := s.page()
	s.post("/done", token)
	s.wait()
	if len(visits) != 0 {
		t.Error("OnReady ran more than once")
	}
}

func TestAddCharacters_CancelReleasesPort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := startSession(t, ctx, pilots(), "test-agent")
	s.state()
	s.page() // leaves the browser's connection open

	cancel()
	if res := s.wait(); !errors.Is(res.err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", res.err)
	}
	l, err := net.Listen("tcp", strings.TrimPrefix(s.base, "http://"))
	if err != nil {
		t.Fatalf("callback address still taken after cancel: %v", err)
	}
	if err := l.Close(); err != nil {
		t.Errorf("close listener: %v", err)
	}
}

func TestAddCharacters_SecondCallWhileFirstOpen_Fails(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.state()

	_, err := sso.ExportedAddCharacters(context.Background(), pilots(), "test-agent", sso.AddOptions{})
	if !errors.Is(err, sso.ErrAddCharacterInProgress) {
		t.Errorf("err = %v, want ErrAddCharacterInProgress", err)
	}

	_, token := s.page()
	s.post("/done", token)
	s.wait()
}

func TestAddCharacters_BrowserLaunchFails_PageStillReachable(t *testing.T) {
	s := startSessionWithBrowser(t, context.Background(), pilots(), "test-agent", func(string) error {
		return errors.New("no display")
	})

	_, token := s.page()
	s.callback("char-998877", s.addAnother(token))
	_, token = s.page()
	s.post("/done", token)

	res := s.wait()
	if want := []sso.Character{{ID: 998877, Name: "Test Pilot"}}; res.err != nil || !reflect.DeepEqual(res.chars, want) {
		t.Errorf("result = %+v, %v; want %+v", res.chars, res.err, want)
	}
}

func TestAddCharacters_PortInUse_Fails(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer busy.Close()
	sso.SetListenForTest(busy.Addr().String(), func(string) {})
	t.Cleanup(sso.ResetListenForTest)
	sso.SetOpenBrowserForTest(func(string) error {
		t.Error("browser opened despite the port being taken")
		return nil
	})
	t.Cleanup(sso.ResetOpenBrowserForTest)

	_, err = sso.ExportedAddCharacters(context.Background(), pilots(), "test-agent", sso.AddOptions{})
	if err == nil || !strings.Contains(err.Error(), busy.Addr().String()) {
		t.Errorf("err = %v, want a listen error naming the port", err)
	}
}

func TestAddCharacters_RejectsForeignHostHeader(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.state()

	req, err := http.NewRequest(http.MethodGet, s.base+"/", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Host = "rebound.example:48211"
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("status = %d, want 421", resp.StatusCode)
	}

	_, token := s.page()
	s.post("/done", token)
	s.wait()
}

func TestAddCharacters_PostWithoutToken_Rejected(t *testing.T) {
	s := startSession(t, context.Background(), pilots(), "test-agent")
	s.state()

	for _, path := range []string{"/login", "/done", "/ping", "/closed"} {
		if resp, _ := s.post(path, "wrong"); resp.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s with a bad token = %d, want 403", path, resp.StatusCode)
		}
	}

	_, token := s.page()
	s.post("/done", token)
	s.wait()
}

func TestAddCharacters_InjectsUserAgentIntoExchangeContext(t *testing.T) {
	var gotUserAgent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserAgent = r.Header.Get("User-Agent")
	}))
	t.Cleanup(upstream.Close)

	fake := pilots()
	fake.upstreamURL = upstream.URL
	s := startSession(t, context.Background(), fake, "neat/test-ua-check")
	s.callback("char-998877", s.state())
	_, token := s.page()
	s.post("/done", token)
	if res := s.wait(); res.err != nil {
		t.Fatalf("AddCharacters error: %v", res.err)
	}
	if gotUserAgent != "neat/test-ua-check" {
		t.Errorf("upstream received User-Agent = %q, want %q", gotUserAgent, "neat/test-ua-check")
	}
}

// TestAddCharacters_ReAdd_EvictsCachedClient guards against re-adding a
// character (e.g. after FC revoked its refresh token) leaving
// AuthenticatedClient's cached client -- built around the old, dead token
// -- in place. The new token must be persisted AND the cache entry evicted,
// so the next AuthenticatedClient call rebuilds from the new token instead
// of failing with "invalid_grant" until the process restarts.
func TestAddCharacters_ReAdd_EvictsCachedClient(t *testing.T) {
	const characterID = 998877
	s := startSession(t, context.Background(), pilots(), "test-agent")
	state := s.state()

	if err := creds.SaveCharacterRefreshToken(characterID, "old-dead-token"); err != nil {
		t.Fatalf("SaveCharacterRefreshToken: %v", err)
	}
	stale, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient before re-add: %v", err)
	}

	s.callback("char-998877", state)
	_, token := s.page()
	s.post("/done", token)
	if res := s.wait(); res.err != nil {
		t.Fatalf("AddCharacters: %v", res.err)
	}

	if got, err := creds.CharacterRefreshToken(characterID); err != nil || got != "refresh-char-998877" {
		t.Errorf("persisted refresh token = %q, %v; want refresh-char-998877", got, err)
	}
	fresh, err := sso.AuthenticatedClient(context.Background(), "client-id", characterID, "test-agent", t.TempDir())
	if err != nil {
		t.Fatalf("AuthenticatedClient after re-add: %v", err)
	}
	if fresh == stale {
		t.Error("AuthenticatedClient returned the stale cached client after re-add, want a fresh one built from the new token")
	}
}

// The config store's lock is taken in OnAdded, so the character's must be free
// again by then: waiting for one while holding the other could deadlock.
func TestAddCharacters_ReleasesCharacterLockBeforeOnAdded(t *testing.T) {
	dir := t.TempDir()
	s := startSessionWith(t, t.Context(), pilots(), "test-agent", nil, func(o *sso.AddOptions) {
		o.LockDir = dir
		o.OnAdded = func(c sso.Character) error {
			release, err := filelock.Acquire(t.Context(), filepath.Join(dir, "character-998877.lock"), 100*time.Millisecond)
			if err != nil {
				return err
			}
			return release()
		}
	})
	s.callback("char-998877", s.state())
	_, token := s.page()
	s.post("/done", token)
	if res := s.wait(); res.err != nil || len(res.chars) != 1 {
		t.Errorf("result = %+v, %v; want the character added", res.chars, res.err)
	}
}

// A login waits for a refresh of the same character, and gives up with the old
// token still in place.
func TestAddCharacters_CharacterLockTimeout(t *testing.T) {
	const characterID = 998877
	sso.SetRefreshForTest(nil, time.Second, 100*time.Millisecond)
	t.Cleanup(sso.ResetRefreshForTest)
	saveToken(t, characterID, "old")
	dir := t.TempDir()
	holdLock(t, characterID, dir)
	s := startSessionWith(t, t.Context(), pilots(), "test-agent", nil, func(o *sso.AddOptions) { o.LockDir = dir })
	s.callback("char-998877", s.state())
	_, token := s.page()
	s.post("/done", token)
	if res := s.wait(); !errors.Is(res.err, filelock.ErrTimeout) {
		t.Errorf("result = %+v, %v; want an error wrapping filelock.ErrTimeout", res.chars, res.err)
	}
	wantStored(t, characterID, "old")
}

func TestAddCharacters_RequestsScopesAndRecordsGranted(t *testing.T) {
	fake := pilots()
	granted := []string{"publicData", "esi-skills.read_skills.v1"}
	fake.chars["char-998879"] = sso.Character{ID: 998879, Name: "Scoped Pilot", Scopes: granted}
	t.Setenv("HOME", t.TempDir())

	authURLs := make(chan string, 1)
	baseCh := make(chan string, 1)
	sso.SetListenForTest("127.0.0.1:0", func(base string) { baseCh <- base })
	t.Cleanup(sso.ResetListenForTest)
	sso.SetOpenBrowserForTest(func(rawURL string) error { authURLs <- rawURL; return nil })
	t.Cleanup(sso.ResetOpenBrowserForTest)

	var gotScopes []string
	recordingFake := &scopeRecordingConfig{fakeOAuthConfig: fake, scopes: &gotScopes}
	result := make(chan addResult, 1)
	lockDir := t.TempDir()
	go func() {
		chars, err := sso.ExportedAddCharacters(context.Background(), recordingFake, "test-agent", sso.AddOptions{Scopes: granted, LockDir: lockDir})
		result <- addResult{chars, err}
	}()
	s := &session{t: t, base: <-baseCh, authURLs: authURLs, result: result,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}

	s.callback("char-998879", s.state())
	_, token := s.page()
	s.post("/done", token)
	res := s.wait()

	if !reflect.DeepEqual(gotScopes, granted) {
		t.Errorf("requested scopes = %v, want %v", gotScopes, granted)
	}
	if res.err != nil || len(res.chars) != 1 || !reflect.DeepEqual(res.chars[0].Scopes, granted) {
		t.Errorf("result = %+v, %v; want the character with its granted scopes", res.chars, res.err)
	}
}

// scopeRecordingConfig records the scopes each AuthURL call requests.
type scopeRecordingConfig struct {
	*fakeOAuthConfig
	scopes *[]string
}

func (c *scopeRecordingConfig) AuthURL(state string, scopes []string) string {
	if state != "" {
		*c.scopes = scopes
	}
	return c.fakeOAuthConfig.AuthURL(state, scopes)
}
