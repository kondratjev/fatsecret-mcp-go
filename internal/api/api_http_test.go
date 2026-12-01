package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kondratjev/fatsecret-mcp-go/internal/auth"
	"github.com/kondratjev/fatsecret-mcp-go/internal/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type recordedCall struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   string
}

// redirectTransport sends every request to the httptest upstream, so tests
// exercise the real HTTP stack without touching the FatSecret host.
type redirectTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Scheme = rt.target.Scheme
	r.URL.Host = rt.target.Host
	return rt.base.RoundTrip(r)
}

// newUpstream starts an httptest fake for the hard-coded FatSecret URLs and
// returns the recorded calls so far.
func newUpstream(t *testing.T, handler http.HandlerFunc) func() []recordedCall {
	t.Helper()
	var mu sync.Mutex
	var calls []recordedCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, recordedCall{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.Query(),
			Header: r.Header.Clone(),
			Body:   string(body),
		})
		mu.Unlock()
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	base := original
	if base == nil {
		base = &http.Transport{}
	}
	http.DefaultTransport = &redirectTransport{target: target, base: base}
	t.Cleanup(func() { http.DefaultTransport = original })

	return func() []recordedCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]recordedCall(nil), calls...)
	}
}

func cachedServer() *Server {
	return &Server{
		clientID:       "cid",
		clientSecret:   "csecret",
		consumerKey:    "ckey",
		consumerSecret: "consumersecret",
		oauth2Access:   "cached-token",
		oauth2Expiry:   time.Now().Add(time.Hour),
		users:          map[string]*userAuth{},
	}
}

func TestPublicGET(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantFailed bool
		wantCalls  int
	}{
		{name: "success", status: 200, body: `{"food":{"food_name":"Apple"}}`, wantCalls: 1},
		{name: "api error payload is not a transport failure", status: 200, body: `{"error":{"code":"1","message":"bad"}}`, wantCalls: 1},
		{name: "non-json error retried by GET", status: 502, body: "bad gateway", wantFailed: true, wantCalls: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			s := cachedServer()
			data, failed := s.PublicGET(context.Background(), "/food/v6", map[string]string{"food_id": "1"})
			if failed != tc.wantFailed {
				t.Fatalf("failed = %v, want %v (data %v)", failed, tc.wantFailed, data)
			}
			got := calls()
			if len(got) != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", len(got), tc.wantCalls)
			}
			c := got[0]
			if c.Method != http.MethodGet || c.Path != "/rest/food/v6" {
				t.Fatalf("request = %s %s", c.Method, c.Path)
			}
			if c.Query.Get("food_id") != "1" || c.Query.Get("format") != "json" {
				t.Fatalf("query = %v", c.Query)
			}
			if h := c.Header.Get("Authorization"); h != "Bearer cached-token" {
				t.Fatalf("Authorization = %q", h)
			}
		})
	}
}

func TestPublicGETNilQuery(t *testing.T) {
	calls := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := cachedServer()
	if _, failed := s.PublicGET(context.Background(), "/food-categories/v2", nil); failed {
		t.Fatal("nil query should be allowed")
	}
	got := calls()
	if len(got) != 1 || got[0].Query.Get("format") != "json" {
		t.Fatalf("calls = %+v", got)
	}
}

func TestPublicGETWithoutCredentials(t *testing.T) {
	s := &Server{}
	data, failed := s.PublicGET(context.Background(), "/food/v6", nil)
	if !failed {
		t.Fatal("missing credentials must fail")
	}
	msg := data.(map[string]any)["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "setup_credentials") {
		t.Fatalf("error should point at setup_credentials: %q", msg)
	}
}

func TestPublicGETTransportError(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network down")
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	s := cachedServer()
	data, failed := s.PublicGET(context.Background(), "/food/v6", nil)
	if !failed {
		t.Fatal("transport error must fail")
	}
	msg := data.(map[string]any)["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "network down") {
		t.Fatalf("message = %q", msg)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPostPublicJSON(t *testing.T) {
	calls := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := cachedServer()
	data, failed := s.PostPublicJSON(context.Background(), "/feedback/v1", map[string]any{"issue_type_id": 1})
	if failed {
		t.Fatalf("unexpected failure: %v", data)
	}
	got := calls()
	if len(got) != 1 {
		t.Fatalf("calls = %d", len(got))
	}
	c := got[0]
	if c.Method != http.MethodPost || c.Path != "/rest/feedback/v1" {
		t.Fatalf("request = %s %s", c.Method, c.Path)
	}
	if ct := c.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if h := c.Header.Get("Authorization"); h != "Bearer cached-token" {
		t.Fatalf("Authorization = %q", h)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(c.Body), &body); err != nil {
		t.Fatalf("body %q: %v", c.Body, err)
	}
	if body["issue_type_id"] != 1.0 {
		t.Fatalf("body = %v", body)
	}
}

func TestPostPublicJSONWithoutCredentials(t *testing.T) {
	s := &Server{}
	if _, failed := s.PostPublicJSON(context.Background(), "/feedback/v1", nil); !failed {
		t.Fatal("missing credentials must fail")
	}
}

func TestProfileRequestSignsWithUserTokens(t *testing.T) {
	calls := newUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"food_entries":{}}`))
	})
	s := cachedServer()
	s.users[""] = &userAuth{accessToken: "user-token", accessTokenSecret: "user-secret"}

	ctx := context.Background()
	if _, failed := s.ProfileRequest(ctx, http.MethodGet, "/food-entries/v2", map[string]string{"date": "123"}); failed {
		t.Fatal("signed request should succeed")
	}
	got := calls()
	if len(got) != 1 {
		t.Fatalf("calls = %d", len(got))
	}
	c := got[0]
	if c.Method != http.MethodGet || c.Path != "/rest/food-entries/v2" {
		t.Fatalf("request = %s %s", c.Method, c.Path)
	}
	if c.Query.Get("date") != "123" || c.Query.Get("format") != "json" {
		t.Fatalf("query = %v", c.Query)
	}
	if c.Query.Get("oauth_consumer_key") != "ckey" || c.Query.Get("oauth_token") != "user-token" {
		t.Fatalf("OAuth1 params missing: %v", c.Query)
	}
	if c.Query.Get("oauth_signature") == "" {
		t.Fatal("request is not signed")
	}
	if h := c.Header.Get("Authorization"); h != "" {
		t.Fatalf("profile requests must not send a bearer token, got %q", h)
	}
}

func TestProfileRequestAuthErrors(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		server  *Server
		ctx     context.Context
		wantMsg string
	}{
		{
			name:    "no api credentials",
			server:  &Server{},
			ctx:     ctx,
			wantMsg: "API credentials not configured",
		},
		{
			name:    "default user not authenticated",
			server:  cachedServer(),
			ctx:     ctx,
			wantMsg: "not authenticated for profile access",
		},
		{
			name: "named user not authenticated",
			server: func() *Server {
				s := cachedServer()
				s.users[""] = &userAuth{accessToken: "default-token", accessTokenSecret: "default-secret"}
				return s
			}(),
			ctx:     WithUser(ctx, "ghost"),
			wantMsg: `user "ghost" is not authenticated`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, failed := tc.server.ProfileRequest(tc.ctx, http.MethodGet, "/profile/v1", nil)
			if !failed {
				t.Fatal("request should fail")
			}
			msg := data.(map[string]any)["error"].(map[string]any)["message"].(string)
			if !strings.Contains(msg, tc.wantMsg) {
				t.Fatalf("message = %q, want substring %q", msg, tc.wantMsg)
			}
		})
	}
}

func TestProfileRequestTransportError(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network down")
	})
	t.Cleanup(func() { http.DefaultTransport = original })

	s := cachedServer()
	s.users[""] = &userAuth{accessToken: "t", accessTokenSecret: "s"}
	data, failed := s.ProfileRequest(context.Background(), http.MethodGet, "/profile/v1", nil)
	if !failed || !strings.Contains(data.(map[string]any)["error"].(map[string]any)["message"].(string), "network down") {
		t.Fatalf("transport error not mapped: %v", data)
	}
}

func TestEncodeQuery(t *testing.T) {
	got := encodeQuery(map[string]string{"b": "2", "a": "x y", "c": "a&b"})
	want := "a=x+y&b=2&c=a%26b"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := encodeQuery(nil); got != "" {
		t.Fatalf("nil map should encode empty, got %q", got)
	}
}

func TestNewLoadsConfigAndProfiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{"FATSECRET_CLIENT_ID", "FATSECRET_CLIENT_SECRET", "FATSECRET_CONSUMER_SECRET"} {
		t.Setenv(k, "")
	}
	if err := config.Save(map[string]string{
		"clientId": "file-id", "clientSecret": "file-secret", "consumerSecret": "file-consumer",
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveProfileTokens("", config.ProfileTokens{AccessToken: "at", AccessTokenSecret: "as"}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveProfileTokens("alice", config.ProfileTokens{AccessToken: "alice-at", AccessTokenSecret: "alice-as"}); err != nil {
		t.Fatal(err)
	}

	ms := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	s := New(ms)
	if !s.HasAPI() {
		t.Fatal("file credentials not loaded")
	}
	if key, secret := s.ConsumerCredentials(); key != "file-id" || secret != "file-consumer" {
		t.Fatalf("consumer credentials = %q %q", key, secret)
	}
	if s.MCP() != ms {
		t.Fatal("MCP() should expose the wrapped server")
	}
	ctx := context.Background()
	if !s.HasProfileTokens(ctx) {
		t.Fatal("default profile tokens not loaded")
	}
	if !s.HasProfileTokens(WithUser(ctx, "alice")) {
		t.Fatal("alice tokens not loaded")
	}
	if s.HasProfileTokens(WithUser(ctx, "ghost")) {
		t.Fatal("unknown user must have no tokens")
	}

	t.Setenv("FATSECRET_CLIENT_ID", "env-id")
	envServer := New(ms)
	if key, _ := envServer.ConsumerCredentials(); key != "env-id" {
		t.Fatalf("env should override file client id, got %q", key)
	}

	envServer.SetCredentials("new-id", "new-secret", "new-consumer")
	if envServer.HasProfileTokens(ctx) || envServer.HasProfileTokens(WithUser(ctx, "alice")) {
		t.Fatal("SetCredentials must clear all stored user tokens")
	}
	if key, secret := envServer.ConsumerCredentials(); key != "new-id" || secret != "new-consumer" {
		t.Fatalf("credentials not replaced: %q %q", key, secret)
	}
}

func TestGetOAuth2TokenFetchAndCache(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var mu sync.Mutex
	var scopes []string
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		scopes = append(scopes, r.Form.Get("scope"))
		mu.Unlock()
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":86400}`))
	}))
	t.Cleanup(tokenSrv.Close)
	oldURL := auth.OAuth2TokenURL
	auth.OAuth2TokenURL = tokenSrv.URL
	t.Cleanup(func() { auth.OAuth2TokenURL = oldURL })

	s := &Server{clientID: "id", clientSecret: "secret", consumerSecret: "consumer", users: map[string]*userAuth{}}
	tok, err := s.GetOAuth2Token(context.Background())
	if err != nil || tok != "tok" {
		t.Fatalf("first fetch: %q %v", tok, err)
	}
	if _, err := s.GetOAuth2Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	firstCount := len(scopes)
	mu.Unlock()
	if firstCount != 1 {
		t.Fatalf("cached token should be reused, token calls = %d", firstCount)
	}

	// Expiry forces a refresh that asks only for the already-known scope.
	s.mu.Lock()
	s.oauth2Expiry = time.Now().Add(-time.Minute)
	s.mu.Unlock()
	if _, err := s.GetOAuth2Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(scopes) != 2 || !strings.Contains(scopes[1], "premier") {
		t.Fatalf("refresh scopes = %v", scopes)
	}
	mu.Unlock()
}

func TestGetOAuth2TokenUpstreamError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"boom"}`))
	}))
	t.Cleanup(tokenSrv.Close)
	oldURL := auth.OAuth2TokenURL
	auth.OAuth2TokenURL = tokenSrv.URL
	t.Cleanup(func() { auth.OAuth2TokenURL = oldURL })

	s := &Server{clientID: "id", clientSecret: "secret", consumerSecret: "consumer", users: map[string]*userAuth{}}
	_, err := s.GetOAuth2Token(context.Background())
	if err == nil || !strings.Contains(err.Error(), "OAuth2 token request failed: 500") {
		t.Fatalf("error = %v", err)
	}
	if s.oauth2Access != "" {
		t.Fatal("failed fetch must not cache a token")
	}
}

func TestEnsureScope(t *testing.T) {
	s := cachedServer()
	s.oauth2Scope = "basic premier"
	if err := s.EnsureScope(context.Background(), "premier", "Premier foods"); err != nil {
		t.Fatalf("granted scope rejected: %v", err)
	}
	err := s.EnsureScope(context.Background(), "nlp", "Natural language processing")
	if err == nil {
		t.Fatal("missing scope accepted")
	}
	if !strings.Contains(err.Error(), "Natural language processing is not enabled") ||
		!strings.Contains(err.Error(), "granted scopes: basic premier") {
		t.Fatalf("error = %q", err)
	}

	noCreds := &Server{}
	if err := noCreds.EnsureScope(context.Background(), "premier", "Premier foods"); err == nil {
		t.Fatal("missing credentials should fail")
	}
}

func TestEnsureProfileAuth(t *testing.T) {
	ctx := context.Background()
	withTokens := cachedServer()
	withTokens.users[""] = &userAuth{accessToken: "t", accessTokenSecret: "s"}

	tests := []struct {
		name    string
		server  *Server
		ctx     context.Context
		wantErr bool
	}{
		{name: "authenticated", server: withTokens, ctx: ctx},
		{name: "no credentials", server: &Server{}, ctx: ctx, wantErr: true},
		{name: "default user missing", server: cachedServer(), ctx: ctx, wantErr: true},
		{name: "named user missing", server: cachedServer(), ctx: WithUser(ctx, "bob"), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.server.ensureProfileAuth(tc.ctx)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
