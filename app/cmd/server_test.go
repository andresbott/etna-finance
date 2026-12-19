package cmd

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andresbott/etna/app/router"
)

func TestStartupLog(t *testing.T) {
	tcs := []struct {
		name string
		log  func(l *slog.Logger)
		want []string // parts of the one line that is visible at the level info
	}{
		{
			name: "none names the address and the key that changes it",
			log:  func(l *slog.Logger) { logAuthMethod(l, router.AuthCfg{Method: router.AuthNone}, "127.0.0.1:8085") },
			want: []string{"level=INFO", "method=none", "addr=127.0.0.1:8085", "Server.BindIp"},
		},
		{
			name: "proxy names the header and the ranges",
			log: func(l *slog.Logger) {
				logAuthMethod(l, router.AuthCfg{Method: router.AuthProxy, UserHeader: "Remote-User", TrustedProxies: prefixes("10.0.0.5/32", "::1/128")}, ":8085")
			},
			want: []string{"level=INFO", "method=proxy", "userHeader=Remote-User", "10.0.0.5/32, ::1/128"},
		},
		{
			name: "loader warnings stay warnings",
			log: func(l *slog.Logger) {
				logConfigMsgs(l, []Msg{{Level: "debug", Msg: "hidden"}, {Level: "warn", Msg: "careful"}})
			},
			want: []string{"level=WARN", "careful"},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			tc.log(slog.New(slog.NewTextHandler(&out, nil)))
			if strings.Count(out.String(), "\n") != 1 {
				t.Errorf("got %q, want one line", out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(out.String(), want) {
					t.Errorf("log line %q does not contain %q", out.String(), want)
				}
			}
		})
	}
}

func TestInitDataDirLeavesSessionsAlone(t *testing.T) {
	t.Run("a new data directory gets no sessions directory", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "data")
		if err := initDataDir(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "sessions")); !os.IsNotExist(err) {
			t.Errorf("sessions directory exists or cannot be checked, err = %v", err)
		}
		for _, want := range []string{backupsDir, attachmentsDir} {
			if info, err := os.Stat(filepath.Join(dir, want)); err != nil || !info.IsDir() {
				t.Errorf("directory %s is missing, err = %v", want, err)
			}
		}
	})

	t.Run("old session files stay", func(t *testing.T) {
		dir := t.TempDir()
		session := filepath.Join(dir, "sessions", "session_ABC")
		if err := os.Mkdir(filepath.Dir(session), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(session, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := initDataDir(dir); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(session) //nolint:gosec // G304: the path is inside the test's temporary directory
		if err != nil || string(got) != "old" {
			t.Errorf("session file = %q, %v, want it unchanged", got, err)
		}
	})
}

func TestServeHTTPStopDuringStart(t *testing.T) {
	serve := func(t *testing.T, addr string) error {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		srv := &http.Server{Addr: addr, ReadHeaderTimeout: time.Second}
		return serveHTTP(ctx, srv, slog.New(slog.DiscardHandler), "test")
	}

	t.Run("an address needs no lookup, so the server stops cleanly", func(t *testing.T) {
		if err := serve(t, "127.0.0.1:0"); err != nil {
			t.Errorf("got error %v, want none", err)
		}
	})

	t.Run("the lookup of a host name is cancelled", func(t *testing.T) {
		if err := serve(t, "etna.invalid:0"); !errors.Is(err, context.Canceled) {
			t.Errorf("got error %v, want %v", err, context.Canceled)
		}
	})
}
