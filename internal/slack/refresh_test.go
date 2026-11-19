package slack

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSlack accepts only the given xoxc token and counts calls.
func fakeSlack(t *testing.T, validToken string, calls *int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("token") != validToken {
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_auth"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"user":"me"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func browserClient(srv *httptest.Server, token string) *Client {
	c := NewClient(Auth{Type: AuthBrowser, XoxcToken: token, XoxdCookie: "d"}, srv.URL)
	c.httpClient = srv.Client()
	return c
}

func TestAPI_RefreshesOnInvalidAuthAndRetries(t *testing.T) {
	var calls, refreshes int32
	srv := fakeSlack(t, "xoxc-new", &calls)
	c := browserClient(srv, "xoxc-old")
	c.SetAuthRefresher(func() (Auth, error) {
		atomic.AddInt32(&refreshes, 1)
		return Auth{Type: AuthBrowser, XoxcToken: "xoxc-new", XoxdCookie: "d"}, nil
	})

	resp, err := c.API("auth.test", nil)
	if err != nil {
		t.Fatalf("API: %v", err)
	}
	if resp["user"] != "me" {
		t.Errorf("resp = %v", resp)
	}
	if refreshes != 1 || calls != 2 {
		t.Errorf("refreshes=%d calls=%d, want 1 and 2", refreshes, calls)
	}
	// The fresh token sticks: no more refreshes.
	if _, err := c.API("auth.test", nil); err != nil || refreshes != 1 {
		t.Errorf("second call: err=%v refreshes=%d", err, refreshes)
	}
}

func TestAPI_RefreshCooldownStopsLoops(t *testing.T) {
	var calls, refreshes int32
	srv := fakeSlack(t, "never-valid", &calls)
	c := browserClient(srv, "xoxc-old")
	c.SetAuthRefresher(func() (Auth, error) {
		atomic.AddInt32(&refreshes, 1)
		return Auth{Type: AuthBrowser, XoxcToken: "still-bad", XoxdCookie: "d"}, nil
	})

	for range 3 {
		_, err := c.API("auth.test", nil)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.Code != "invalid_auth" {
			t.Fatalf("want invalid_auth APIError, got %v", err)
		}
	}
	if refreshes != 1 {
		t.Errorf("refreshes = %d, want 1 within cooldown", refreshes)
	}

	// After the cooldown a later rotation can be recovered again.
	c.lastRefresh = time.Now().Add(-refreshCooldown - time.Second)
	_, _ = c.API("auth.test", nil)
	if refreshes != 2 {
		t.Errorf("refreshes = %d after cooldown, want 2", refreshes)
	}
}

func TestAPI_NoRefreshForOtherErrors(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error":"channel_not_found"}`))
	}))
	defer srv.Close()
	c := browserClient(srv, "xoxc")
	called := false
	c.SetAuthRefresher(func() (Auth, error) { called = true; return Auth{}, nil })

	_, err := c.API("conversations.info", nil)
	if err == nil || !strings.Contains(err.Error(), "Slack API error: channel_not_found") {
		t.Errorf("err = %v", err)
	}
	if called {
		t.Error("refresher called for a non-auth error")
	}
}

func TestAPI_RefreshFailureReturnsOriginalError(t *testing.T) {
	var calls int32
	srv := fakeSlack(t, "xoxc-new", &calls)
	c := browserClient(srv, "xoxc-old")
	c.SetAuthRefresher(func() (Auth, error) { return Auth{}, errors.New("Slack Desktop not found") })

	_, err := c.API("auth.test", nil)
	if err == nil || !strings.Contains(err.Error(), "invalid_auth") {
		t.Errorf("err = %v, want invalid_auth", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (no retry)", calls)
	}
}
