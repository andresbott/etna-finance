package router

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/gorilla/mux"
)

const userHeader = "Remote-User"

// proxyCfg trusts 10.0.0.0/8 and ::1 to set the user header.
func proxyCfg() AuthCfg {
	return AuthCfg{
		Method:     AuthProxy,
		UserHeader: userHeader,
		TrustedProxies: []netip.Prefix{
			netip.MustParsePrefix("10.0.0.0/8"),
			netip.MustParsePrefix("::1/128"),
		},
	}
}

// guardedApi attaches the API behind the guard of cfg to a bare router.
func guardedApi(t *testing.T, cfg AuthCfg) http.Handler {
	t.Helper()
	guard, err := newAuthGuard(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	root := mux.NewRouter()
	if err := guardedApp(guard).attachApiV0(root.PathPrefix("/api/v0").Subrouter()); err != nil {
		t.Fatal(err)
	}
	return root
}

// request calls the handler as the given peer and returns the status and the trimmed body.
func request(h http.Handler, method, path, remoteAddr string, headers map[string]string) (int, string) {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = remoteAddr
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func TestAuthNone(t *testing.T) {
	api := guardedApi(t, AuthCfg{Method: AuthNone})

	for name, headers := range map[string]map[string]string{
		"no header":                 nil,
		"the client sends a header": {userHeader: "mallory"},
	} {
		t.Run(name, func(t *testing.T) {
			status, body := request(api, http.MethodGet, "/api/v0/me", "192.168.1.50:41000", headers)
			if status != http.StatusOK || body != `{"subject":"admin"}` {
				t.Errorf("got %d %s, want 200 with the subject admin", status, body)
			}
		})
	}

	t.Run("an unknown path reaches the fallback", func(t *testing.T) {
		status, body := request(api, http.MethodGet, "/api/v0/nope", "192.168.1.50:41000", nil)
		if status != http.StatusBadRequest || body != "wrong api call" {
			t.Errorf("got %d %s, want 400 wrong api call", status, body)
		}
	})
}

func TestAuthProxy(t *testing.T) {
	api := guardedApi(t, proxyCfg())

	tcs := []struct {
		name       string
		path       string // default /api/v0/me
		remoteAddr string
		headers    map[string]string
		wantUser   string // empty: expect 401
	}{
		{name: "trusted peer", remoteAddr: "10.0.0.5:41000", headers: map[string]string{userHeader: "alice"}, wantUser: "alice"},
		{name: "trusted ipv6 peer", remoteAddr: "[::1]:41000", headers: map[string]string{userHeader: "alice"}, wantUser: "alice"},
		{name: "trusted ipv4 peer in ipv6 form", remoteAddr: "[::ffff:10.0.0.5]:41000", headers: map[string]string{userHeader: "alice"}, wantUser: "alice"},
		{
			name: "forwarded headers do not remove the trust of the peer", remoteAddr: "10.0.0.5:41000",
			headers: map[string]string{userHeader: "alice", "X-Forwarded-For": "192.168.1.50", "X-Real-Ip": "192.168.1.50"}, wantUser: "alice",
		},

		{name: "trusted peer without the header", remoteAddr: "10.0.0.5:41000"},
		{name: "trusted peer with an empty header", remoteAddr: "10.0.0.5:41000", headers: map[string]string{userHeader: ""}},
		{name: "trusted peer with another user header", remoteAddr: "10.0.0.5:41000", headers: map[string]string{"X-User-Auth": "alice", "X-Forwarded-User": "alice"}},
		{name: "untrusted peer", remoteAddr: "192.168.1.50:41000", headers: map[string]string{userHeader: "alice"}},
		{name: "untrusted ipv6 peer", remoteAddr: "[fd00::5]:41000", headers: map[string]string{userHeader: "alice"}},
		{
			name: "untrusted peer that claims a trusted address", remoteAddr: "192.168.1.50:41000",
			headers: map[string]string{
				userHeader: "alice", "X-Forwarded-For": "10.0.0.5", "X-Real-Ip": "10.0.0.5",
				"Forwarded": "for=10.0.0.5", "X-Client-Ip": "10.0.0.5", "True-Client-Ip": "10.0.0.5",
			},
		},
		{name: "peer without a readable address", remoteAddr: "@", headers: map[string]string{userHeader: "alice"}},
		{name: "settings without the header", path: "/api/v0/settings", remoteAddr: "10.0.0.5:41000"},
		{name: "unknown path without the header", path: "/api/v0/nope", remoteAddr: "10.0.0.5:41000"},
		{name: "unknown path from an untrusted peer", path: "/api/v0/nope", remoteAddr: "192.168.1.50:41000", headers: map[string]string{userHeader: "alice"}},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if path == "" {
				path = "/api/v0/me"
			}
			wantStatus, wantBody := http.StatusUnauthorized, "Unauthorized"
			if tc.wantUser != "" {
				wantStatus, wantBody = http.StatusOK, `{"subject":"`+tc.wantUser+`"}`
			}
			status, body := request(api, http.MethodGet, path, tc.remoteAddr, tc.headers)
			if status != wantStatus || body != wantBody {
				t.Errorf("got %d %s, want %d %s", status, body, wantStatus, wantBody)
			}
		})
	}
}

func TestNewAuthGuardRefusesIncompleteConfig(t *testing.T) {
	trusted := proxyCfg().TrustedProxies
	tcs := []struct {
		name string
		cfg  AuthCfg
	}{
		{name: "no method", cfg: AuthCfg{}},
		{name: "unknown method", cfg: AuthCfg{Method: "oidc"}},
		{name: "proxy without a user header", cfg: AuthCfg{Method: AuthProxy, TrustedProxies: trusted}},
		{name: "proxy without trusted proxies", cfg: AuthCfg{Method: AuthProxy, UserHeader: userHeader}},
		{name: "proxy with an empty list", cfg: AuthCfg{Method: AuthProxy, UserHeader: userHeader, TrustedProxies: []netip.Prefix{}}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			if guard, err := newAuthGuard(tc.cfg, slog.New(slog.DiscardHandler)); err == nil || guard != nil {
				t.Errorf("got guard set: %t, err: %v, want only an error", guard != nil, err)
			}
			if _, err := New(Cfg{Auth: tc.cfg, FinStore: &accounting.Store{}, MarketStore: &marketdata.Store{}}); err == nil {
				t.Error("New accepted the config")
			}
		})
	}
}

// TestFullRouter checks the routes next to the API. New registers a global metric, so it
// can succeed only once per test process: keep every check of the full router in this test.
func TestFullRouter(t *testing.T) {
	app, err := New(Cfg{
		Auth:        proxyCfg(),
		Logger:      slog.New(slog.DiscardHandler),
		FinStore:    &accounting.Store{},
		MarketStore: &marketdata.Store{},
	})
	if err != nil {
		t.Fatal(err)
	}
	const trusted, untrusted = "10.0.0.5:41000", "192.168.1.50:41000"
	alice := map[string]string{userHeader: "alice"}

	t.Run("only the web UI is outside the guard", func(t *testing.T) {
		for _, r := range routeRequests(t, app.router) {
			if strings.Trim(r.template, "/") == "" {
				if r.method != http.MethodGet {
					t.Errorf("the web UI accepts %s", r.method)
				}
				continue
			}
			if status, _ := request(app, r.method, r.path, untrusted, alice); status != http.StatusUnauthorized {
				t.Errorf("%s %s from an untrusted peer: got status %d, want 401", r.method, r.path, status)
			}
			if status, _ := request(app, r.method, r.path, trusted, nil); status != http.StatusUnauthorized {
				t.Errorf("%s %s without a user: got status %d, want 401", r.method, r.path, status)
			}
		}
	})

	t.Run("login and logout are gone", func(t *testing.T) {
		for _, path := range []string{"/auth/login", "/auth/logout"} {
			if status, _ := request(app, http.MethodPost, path, trusted, alice); status != http.StatusMethodNotAllowed {
				t.Errorf("POST %s: got status %d, want 405", path, status)
			}
		}
	})

	t.Run("me", func(t *testing.T) {
		status, body := request(app, http.MethodGet, "/api/v0/me", trusted, alice)
		if status != http.StatusOK || body != `{"subject":"alice"}` {
			t.Errorf("got %d %s, want 200 with the subject alice", status, body)
		}
	})

	// temporary, see AuthStatusHandler
	t.Run("auth status bridge", func(t *testing.T) {
		status, body := request(app, http.MethodGet, "/auth/status", trusted, alice)
		if status != http.StatusOK || body != `{"username":"alice","logged-in":true}` {
			t.Errorf("got %d %s, want 200 with the user name alice", status, body)
		}
	})
}
