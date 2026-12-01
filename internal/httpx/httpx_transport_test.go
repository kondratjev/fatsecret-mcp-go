package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func swapDefaultTransport(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = rt
	t.Cleanup(func() { http.DefaultTransport = old })
}

func shortRetryDelays(t *testing.T) {
	t.Helper()
	old := httpRetryDelays
	httpRetryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { httpRetryDelays = old })
}

func TestResilientFetchTransportErrors(t *testing.T) {
	shortRetryDelays(t)

	tests := []struct {
		name        string
		method      string
		err         error
		wantAttempt int32
		wantMessage string
	}{
		{name: "get timeout retries", method: http.MethodGet, err: context.DeadlineExceeded, wantAttempt: 3, wantMessage: "timed out after"},
		{name: "post timeout never retries", method: http.MethodPost, err: context.DeadlineExceeded, wantAttempt: 1, wantMessage: "timed out after"},
		{name: "get transport error retries", method: http.MethodGet, err: errors.New("boom"), wantAttempt: 3, wantMessage: "boom"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			swapDefaultTransport(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
				attempts.Add(1)
				return nil, tc.err
			}))
			req, err := http.NewRequest(tc.method, "https://example.com/x", nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = ResilientFetch(req)
			if err == nil {
				t.Fatal("expected an error")
			}
			if attempts.Load() != tc.wantAttempt {
				t.Fatalf("attempts = %d, want %d", attempts.Load(), tc.wantAttempt)
			}
			if !strings.Contains(err.Error(), tc.wantMessage) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantMessage)
			}
		})
	}
}

func TestErrorClassification(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantTimeout   bool
		wantTransient bool
	}{
		{name: "deadline", err: context.DeadlineExceeded, wantTimeout: true, wantTransient: true},
		{name: "dns", err: &net.DNSError{Err: "no such host", Name: "example.com"}, wantTransient: true},
		{name: "op error", err: &net.OpError{Op: "dial", Err: errors.New("refused")}, wantTransient: true},
		{name: "plain", err: errors.New("bad input")},
		{name: "nil", err: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTimeout(tc.err); got != tc.wantTimeout {
				t.Fatalf("isTimeout = %v, want %v", got, tc.wantTimeout)
			}
			if got := isTransient(tc.err); got != tc.wantTransient {
				t.Fatalf("isTransient = %v, want %v", got, tc.wantTransient)
			}
		})
	}
}
