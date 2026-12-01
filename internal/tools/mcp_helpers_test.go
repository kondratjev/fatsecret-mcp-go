package tools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/kondratjev/fatsecret-mcp-go/internal/api"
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

// redirectTransport points every FatSecret URL at the local fake upstream.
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

type fakeAPI struct {
	t         *testing.T
	mu        sync.Mutex
	history   []recordedCall
	overrides map[string]http.HandlerFunc
	allow     map[string]bool // optional OAuth2 scopes; nil grants all
}

const foodResponse = `{"food":{"food_id":"123","food_name":"Test Food","food_type":"generic","servings":{"serving":[` +
	`{"serving_id":"10","serving_description":"100 g","measurement_description":"g",` +
	`"metric_serving_amount":"100","metric_serving_unit":"g","number_of_units":"1","is_default":"1",` +
	`"calories":"100","protein":"5","fat":"2","carbohydrate":"10","vitamin_a":"99","food_url":"https://example.com/food"}]}}}`

const dayEntriesResponse = `{"food_entries":{"food_entry":[{"food_entry_id":"9001","meal":"lunch",` +
	`"calories":"250","protein":"10","fat":"5","carbohydrate":"30"}]}}`

const searchV6Response = `{"foods_search":{"total_results":"1","results":{"food":[` +
	`{"food_id":"123","food_name":"Test Food","servings":{"serving":[` +
	`{"serving_id":"10","serving_description":"100 g","calories":"100","protein":"5",` +
	`"fat":"2","carbohydrate":"10","vitamin_a":"99","food_url":"https://example.com/food"}]}}]}}}`

func newFakeAPI(t *testing.T, allowedScopes map[string]bool) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, overrides: map[string]http.HandlerFunc{}, allow: allowedScopes}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)

	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	base := original
	if rt, ok := original.(*redirectTransport); ok {
		// Later fakes win: skip redirect chains from earlier fakes in the same test.
		base = rt.base
	}
	if base == nil {
		base = &http.Transport{}
	}
	http.DefaultTransport = &redirectTransport{target: target, base: base}
	t.Cleanup(func() { http.DefaultTransport = original })

	oldURL := auth.OAuth2TokenURL
	auth.OAuth2TokenURL = srv.URL + "/oauth2/token"
	t.Cleanup(func() { auth.OAuth2TokenURL = oldURL })
	return f
}

func (f *fakeAPI) override(method, path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.overrides[method+" "+path] = h
}

func (f *fakeAPI) fail(method, path string, status int, body string) {
	f.override(method, path, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.history = append(f.history, recordedCall{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  r.URL.Query(),
		Header: r.Header.Clone(),
		Body:   string(body),
	})
	override := f.overrides[r.Method+" "+r.URL.Path]
	allow := f.allow
	f.mu.Unlock()

	r.Body = io.NopCloser(strings.NewReader(string(body)))
	if override != nil {
		override(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/oauth2/token":
		_ = r.ParseForm()
		scope := r.Form.Get("scope")
		for _, s := range strings.Fields(scope) {
			if s != "basic" && allow != nil && !allow[s] {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_scope"}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":86400}`))
	case "/oauth/request_token":
		_, _ = w.Write([]byte(`oauth_token=rt&oauth_token_secret=rs&oauth_callback_confirmed=true`))
	case "/oauth/access_token":
		_, _ = w.Write([]byte(`oauth_token=at&oauth_token_secret=as&user_id=1`))
	case "/rest/food/v6":
		if r.URL.Query().Get("food_id") == "999" {
			_, _ = w.Write([]byte(`{"error":{"code":"1","message":"Invalid food id"}}`))
			return
		}
		_, _ = w.Write([]byte(foodResponse))
	case "/rest/foods/search/v6":
		_, _ = w.Write([]byte(searchV6Response))
	case "/rest/foods/search/v1":
		_, _ = w.Write([]byte(`{"foods_search":{"total_results":"1","results":{"food":[{"food_id":"123","food_name":"Test Food"}]}}}`))
	case "/rest/food-entries/v2":
		_, _ = w.Write([]byte(dayEntriesResponse))
	case "/rest/food-entries/v1":
		_, _ = w.Write([]byte(`{"food_entry_id":"9001","success":1}`))
	default:
		_, _ = w.Write([]byte(`{"ok":true}`))
	}
}

func (f *fakeAPI) calls() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedCall(nil), f.history...)
}

func (f *fakeAPI) callsFor(method, path string) []recordedCall {
	var out []recordedCall
	for _, c := range f.calls() {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeAPI) lastCall(t *testing.T, method, path string) recordedCall {
	t.Helper()
	got := f.callsFor(method, path)
	if len(got) == 0 {
		t.Fatalf("no %s %s call; calls: %+v", method, path, f.calls())
	}
	return got[len(got)-1]
}

type testServerOptions struct {
	creds          bool
	profileTokens  bool
	requireConfirm bool
	namedTokens    map[string]config.ProfileTokens
}

// newTestServer builds a server with an isolated HOME and no ambient FatSecret
// configuration, then registers every tool.
func newTestServer(t *testing.T, o testServerOptions) *api.Server {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	for _, k := range []string{
		"FATSECRET_CLIENT_ID", "FATSECRET_CLIENT_SECRET", "FATSECRET_CONSUMER_SECRET",
	} {
		t.Setenv(k, "")
	}
	if o.requireConfirm {
		t.Setenv("FATSECRET_REQUIRE_CONFIRM", "1")
	} else {
		t.Setenv("FATSECRET_REQUIRE_CONFIRM", "")
	}
	if o.creds {
		t.Setenv("FATSECRET_CLIENT_ID", "cid")
		t.Setenv("FATSECRET_CLIENT_SECRET", "client-secret-value")
		t.Setenv("FATSECRET_CONSUMER_SECRET", "consumer-secret-value")
	}
	if o.profileTokens {
		if err := config.SaveProfileTokens("", config.ProfileTokens{AccessToken: "at", AccessTokenSecret: "as"}); err != nil {
			t.Fatal(err)
		}
	}
	for user, tokens := range o.namedTokens {
		if err := config.SaveProfileTokens(user, tokens); err != nil {
			t.Fatal(err)
		}
	}
	ms := mcp.NewServer(&mcp.Implementation{Name: "fatsecret-test", Version: "test"}, nil)
	s := api.New(ms)
	RegisterAll(s)
	return s
}

func connectSession(t *testing.T, s *api.Server) *mcp.ClientSession {
	t.Helper()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := s.MCP().Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		_ = serverSession.Wait()
	})
	return session
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil {
		t.Fatal("nil result")
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	t.Fatal("result has no text content")
	return ""
}

func resultJSON(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal([]byte(resultText(t, res)), &data); err != nil {
		t.Fatalf("result is not a JSON object: %v (%s)", err, resultText(t, res))
	}
	return data
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return res, resultJSON(t, res)
}

func errorMessage(t *testing.T, data map[string]any) string {
	t.Helper()
	e, ok := data["error"].(map[string]any)
	if !ok {
		t.Fatalf("result has no error object: %v", data)
	}
	msg, _ := e["message"].(string)
	return msg
}
