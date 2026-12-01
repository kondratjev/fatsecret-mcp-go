package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// redirectTransport sends the fixed OAuth1 endpoints to a local stub.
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

func stubOAuth1(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	original := http.DefaultTransport
	base := original
	if rt, ok := original.(*redirectTransport); ok {
		base = rt.base
	}
	if base == nil {
		base = &http.Transport{}
	}
	http.DefaultTransport = &redirectTransport{target: target, base: base}
	t.Cleanup(func() { http.DefaultTransport = original })
	return srv
}

func TestRequestToken(t *testing.T) {
	tests := []struct {
		name      string
		handler   http.HandlerFunc
		wantToken string
		wantErr   string
	}{
		{
			name: "post success",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/oauth/request_token" {
					http.NotFound(w, r)
					return
				}
				if got := r.URL.Query().Get("oauth_callback"); got != "oob" {
					t.Errorf("oauth_callback = %q", got)
				}
				if r.URL.Query().Get("oauth_signature") == "" {
					t.Error("request not signed")
				}
				_, _ = w.Write([]byte("oauth_token=rt&oauth_token_secret=rs&oauth_callback_confirmed=true"))
			},
			wantToken: "rt",
		},
		{
			name: "get fallback after rejected post",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					w.WriteHeader(http.StatusMethodNotAllowed)
				case http.MethodGet:
					_, _ = w.Write([]byte("oauth_token=gt&oauth_token_secret=gs"))
				default:
					http.NotFound(w, r)
				}
			},
			wantToken: "gt",
		},
		{
			name: "both methods fail",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantErr: "OAuth1 request failed: 500",
		},
		{
			name: "incomplete response",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte("oauth_token=only"))
			},
			wantErr: "invalid OAuth1 response",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stubOAuth1(t, tc.handler)
			token, secret, link, err := RequestToken(OAuth1Credentials{ConsumerKey: "ck", ConsumerSecret: "cs"})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if token != tc.wantToken || secret == "" {
				t.Fatalf("token = %q secret = %q", token, secret)
			}
			wantLink := "https://authentication.fatsecret.com/oauth/authorize?oauth_token=" + tc.wantToken
			if link != wantLink {
				t.Fatalf("link = %q, want %q", link, wantLink)
			}
		})
	}
}

func TestAccessToken(t *testing.T) {
	srv := stubOAuth1(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/access_token" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if q.Get("oauth_verifier") != "v1" || q.Get("oauth_token") != "rt" {
			t.Errorf("query = %v", q)
		}
		if q.Get("oauth_signature") == "" {
			t.Error("request not signed")
		}
		_, _ = w.Write([]byte("oauth_token=at&oauth_token_secret=as"))
	}))
	_ = srv

	token, secret, err := AccessToken(
		OAuth1Credentials{ConsumerKey: "ck", ConsumerSecret: "cs"},
		"rt", "rs", "v1",
	)
	if err != nil {
		t.Fatal(err)
	}
	if token != "at" || secret != "as" {
		t.Fatalf("token = %q secret = %q", token, secret)
	}

	stubOAuth1(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	if _, _, err := AccessToken(OAuth1Credentials{}, "rt", "rs", "v1"); err == nil ||
		!strings.Contains(err.Error(), "OAuth1 request failed: 401") {
		t.Fatalf("error = %v", err)
	}
}

func TestBuildOAuth1Params(t *testing.T) {
	creds := OAuth1Credentials{
		ConsumerKey: "ck", ConsumerSecret: "cs",
		AccessToken: "at", AccessTokenSecret: "as",
	}
	params := BuildOAuth1Params("GET", "https://example.com/x", creds, map[string]string{"date": "123"})
	for _, key := range []string{"oauth_consumer_key", "oauth_nonce", "oauth_signature_method", "oauth_timestamp", "oauth_version", "oauth_token", "oauth_signature", "date"} {
		if params[key] == "" {
			t.Errorf("missing %q: %v", key, params)
		}
	}
	if params["oauth_consumer_key"] != "ck" || params["date"] != "123" || params["oauth_token"] != "at" {
		t.Fatalf("params = %v", params)
	}

	unsigned := BuildOAuth1Params("GET", "https://example.com/x", OAuth1Credentials{ConsumerKey: "ck", ConsumerSecret: "cs"}, nil)
	if _, ok := unsigned["oauth_token"]; ok {
		t.Fatalf("oauth_token must be omitted without a user token: %v", unsigned)
	}

	signed := signedURL("GET", "https://example.com/x", creds, map[string]string{"date": "123"})
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("date") != "123" || q.Get("oauth_signature") == "" {
		t.Fatalf("signed url = %s", signed)
	}
}

func TestNonceIsRandomHex(t *testing.T) {
	seen := map[string]bool{}
	for range 20 {
		n := nonce()
		if len(n) != 32 || strings.Trim(n, "0123456789abcdef") != "" {
			t.Fatalf("nonce = %q", n)
		}
		if seen[n] {
			t.Fatalf("duplicate nonce %q", n)
		}
		seen[n] = true
	}
}

func TestReadOAuth1Result(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string
	}{
		{name: "non-2xx", status: http.StatusBadGateway, body: "upstream", wantErr: "OAuth1 request failed: 502 upstream"},
		{name: "missing secret", status: http.StatusOK, body: "oauth_token=only", wantErr: "invalid OAuth1 response"},
		{name: "missing token", status: http.StatusOK, body: "oauth_token_secret=only", wantErr: "invalid OAuth1 response"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: tc.status,
				Body:       http.NoBody,
			}
			resp.Body = readCloser(tc.body)
			_, _, err := readOAuth1Result(resp)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}

	resp := &http.Response{StatusCode: http.StatusOK, Body: readCloser("oauth_token=t&oauth_token_secret=s")}
	token, secret, err := readOAuth1Result(resp)
	if err != nil || token != "t" || secret != "s" {
		t.Fatalf("token = %q secret = %q err = %v", token, secret, err)
	}
}

type stringReadCloser struct{ *strings.Reader }

func (stringReadCloser) Close() error { return nil }

func readCloser(s string) stringReadCloser { return stringReadCloser{strings.NewReader(s)} }
