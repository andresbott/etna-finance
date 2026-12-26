package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

var _ FXClient = (*FrankfurterClient)(nil)

// The range of the tests is [frankfurterStart, frankfurterEnd), so its last day is 2025-03-05.
var (
	frankfurterStart = time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	frankfurterEnd   = time.Date(2025, 3, 6, 0, 0, 0, 0, time.UTC)
)

const frankfurterRangeBody = `[
	{"date":"2025-03-05","base":"CHF","quote":"USD","rate":1.12},
	{"date":"2025-02-28","base":"CHF","quote":"USD","rate":1.1083},
	{"date":"2025-03-03","base":"CHF","quote":"USD","rate":1.11},
	{"date":"2025-03-06","base":"CHF","quote":"USD","rate":1.13},
	{"date":"2025-03-04","base":"CHF","quote":"EUR","rate":1.05}
]`

// frankfurterServer answers every request with status and body, and records the URLs of the requests.
func frankfurterServer(t *testing.T, status int, body string) (baseURL string, requests *[]*url.URL) {
	t.Helper()
	requests = &[]*url.URL{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests = append(*requests, r.URL)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, requests
}

func TestFrankfurterClient_request(t *testing.T) {
	const pair = "base=CHF&from=2025-03-01"
	for _, tc := range []struct {
		name      string
		providers string
		end       time.Time
		want      string
	}{
		{"request", "ecb", frankfurterEnd, pair + "&providers=ecb&quotes=USD&to=2025-03-05"},
		{"no providers", "", frankfurterEnd, pair + "&quotes=USD&to=2025-03-05"},
		{"end within a day", "", frankfurterEnd.Add(time.Hour), pair + "&quotes=USD&to=2025-03-06"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL, requests := frankfurterServer(t, http.StatusOK, frankfurterRangeBody)
			client := NewFrankfurterClient(FrankfurterCfg{BaseURL: baseURL, Providers: tc.providers})
			if _, err := client.FetchDailyRates(t.Context(), "chf", "usd", frankfurterStart, tc.end); err != nil {
				t.Fatal(err)
			}
			if len(*requests) != 1 {
				t.Fatalf("got %d requests, want 1", len(*requests))
			}
			got := (*requests)[0]
			if got.Path != "/v2/rates" {
				t.Errorf("path = %q, want /v2/rates", got.Path)
			}
			if query := got.Query().Encode(); query != tc.want {
				t.Errorf("query = %q, want %q", query, tc.want)
			}
		})
	}
}

func TestFrankfurterClient_FetchDailyRates(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2025, 3, d, 0, 0, 0, 0, time.UTC) }
	for _, tc := range []struct {
		name string
		body string
		want []RatePoint
	}{
		{"filters range", frankfurterRangeBody, []RatePoint{{Time: day(3), Rate: 1.11}, {Time: day(5), Rate: 1.12}}},
		{"only earlier row", `[{"date":"2025-02-28","base":"CHF","quote":"USD","rate":1.1083}]`, nil},
		{"bad rows", `[
			{"date":"2025-03-03","quote":"USD","rate":0},
			{"date":"2025-03-04","quote":"USD","rate":-1.1},
			{"date":"2025-13-01","quote":"USD","rate":1.1},
			{"date":"2025-03-05","quote":"USD","rate":1.12}
		]`, []RatePoint{{Time: day(5), Rate: 1.12}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL, _ := frankfurterServer(t, http.StatusOK, tc.body)
			client := NewFrankfurterClient(FrankfurterCfg{BaseURL: baseURL, Providers: "ecb"})
			got, err := client.FetchDailyRates(t.Context(), "CHF", "USD", frankfurterStart, frankfurterEnd)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestFrankfurterClient_errors(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		providers string
		want      []string
		notWant   []string
	}{
		{
			name: "http error", status: http.StatusUnprocessableEntity, body: `{"status":422,"message":"invalid currency: ABC"}`,
			want: []string{"422", "invalid currency: ABC"},
		},
		{name: "rate limit without a body", status: http.StatusTooManyRequests, want: []string{"429 Too Many Requests"}},
		{name: "unauthorized", status: http.StatusUnauthorized, body: "<html>", want: []string{"401 Unauthorized"}},
		{
			name: "message with the code of another error", status: http.StatusInternalServerError, body: `{"message":"source 4290 failed"}`,
			want: []string{"500"}, notWant: []string{"429"},
		},
		{
			name: "no rates", status: http.StatusOK, body: `[]`, providers: "ecb",
			want: []string{"CHF/USD", "Frankfurter.Providers", `"ecb"`},
		},
		{name: "no blended rates", status: http.StatusOK, body: `[]`, want: []string{"CHF/USD", "Frankfurter.Providers", `""`}},
		{name: "not an array", status: http.StatusOK, body: `{}`, want: []string{"not a JSON list of rates"}},
		{
			name: "number out of range", status: http.StatusOK, body: `[{"date":"2025-03-03","quote":"USD","rate":429e999}]`,
			want: []string{"not a JSON list of rates"}, notWant: []string{"429"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			baseURL, _ := frankfurterServer(t, tc.status, tc.body)
			client := NewFrankfurterClient(FrankfurterCfg{BaseURL: baseURL, Providers: tc.providers})
			points, err := client.FetchDailyRates(t.Context(), "CHF", "USD", frankfurterStart, frankfurterEnd)
			if err == nil {
				t.Fatalf("got %v, want an error", points)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(err.Error(), notWant) {
					t.Errorf("error %q contains %q", err, notWant)
				}
			}
		})
	}
}

func TestFrankfurterClient_emptyCurrency(t *testing.T) {
	baseURL, requests := frankfurterServer(t, http.StatusOK, frankfurterRangeBody)
	client := NewFrankfurterClient(FrankfurterCfg{BaseURL: baseURL})
	for _, pair := range [][2]string{{"", "USD"}, {"CHF", ""}} {
		if _, err := client.FetchDailyRates(t.Context(), pair[0], pair[1], frankfurterStart, frankfurterEnd); err == nil {
			t.Errorf("pair %q: got no error", pair)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("got %d requests, want none", len(*requests))
	}
}

func TestNewFrankfurterClient_defaults(t *testing.T) {
	client := NewFrankfurterClient(FrankfurterCfg{})
	if client.baseURL != DefaultFrankfurterBaseURL {
		t.Errorf("base URL = %q, want %q", client.baseURL, DefaultFrankfurterBaseURL)
	}
	if client.http.Timeout != 30*time.Second {
		t.Errorf("timeout = %v, want 30s", client.http.Timeout)
	}
}

// closedPort returns a port that contains 429 and has no listener.
func closedPort(t *testing.T) int {
	t.Helper()
	for port := 42900; port < 43000; port++ {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		return port
	}
	t.Fatal("no free port that contains 429")
	return 0
}

// The tasks take an error with the text 429 for a rate limit and one with 401 for a wrong key, so the port of a
// self-hosted instance must not get into the text.
func TestFrankfurterClient_refusedConnection(t *testing.T) {
	client := NewFrankfurterClient(FrankfurterCfg{BaseURL: fmt.Sprintf("http://127.0.0.1:%d", closedPort(t))})
	_, err := client.FetchDailyRates(t.Context(), "CHF", "USD", frankfurterStart, frankfurterEnd)
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("got error %v, want a refused connection", err)
	}
	if IsRateLimit429(err) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("error %q contains the address", err)
	}
}

func TestFrankfurterClient_canceled(t *testing.T) {
	baseURL, _ := frankfurterServer(t, http.StatusOK, frankfurterRangeBody)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := NewFrankfurterClient(FrankfurterCfg{BaseURL: baseURL}).FetchDailyRates(ctx, "CHF", "USD", frankfurterStart, frankfurterEnd)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want context.Canceled", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type failingBody struct{ err error }

func (b failingBody) Read([]byte) (int, error) { return 0, b.err }
func (b failingBody) Close() error             { return nil }

// Each error goes through the request and through the read of the body.
func TestFrankfurterClient_errorTextHasNoAddress(t *testing.T) {
	addr := &net.TCPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 4290}
	for _, tc := range []struct {
		name   string
		err    error
		want   string
		wantIs error
	}{
		{
			name: "reset connection", err: &net.OpError{Op: "read", Net: "tcp", Source: addr, Addr: addr, Err: os.NewSyscallError("read", syscall.ECONNRESET)},
			want: "connection reset", wantIs: syscall.ECONNRESET,
		},
		{
			name: "nested address", err: &net.OpError{Op: "proxyconnect", Net: "tcp", Addr: addr, Err: &net.OpError{Op: "dial", Net: "tcp", Addr: addr, Err: syscall.ECONNREFUSED}},
			want: "connection refused", wantIs: syscall.ECONNREFUSED,
		},
		{
			name: "unknown host", err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "read udp 10.0.0.1:4290: refused", Name: "fx401.local", Server: "10.0.0.1:4290"}},
			want: "the host name lookup failed",
		},
		{name: "timeout", err: &net.OpError{Op: "read", Net: "tcp", Addr: addr, Err: context.DeadlineExceeded}, want: "deadline exceeded", wantIs: context.DeadlineExceeded},
		{name: "another error with an address", err: errors.New("no route to 10.0.0.1:4290"), want: "the connection failed"},
	} {
		for part, transport := range map[string]roundTripFunc{
			"request": func(*http.Request) (*http.Response, error) { return nil, tc.err },
			"body": func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: failingBody{tc.err}}, nil
			},
		} {
			t.Run(tc.name+" "+part, func(t *testing.T) {
				client := NewFrankfurterClient(FrankfurterCfg{BaseURL: "http://fx401.local:4290", HTTPClient: &http.Client{Transport: transport}})
				_, err := client.FetchDailyRates(t.Context(), "CHF", "USD", frankfurterStart, frankfurterEnd)
				if err == nil {
					t.Fatal("got no error")
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Errorf("error %q does not contain %q", err, tc.want)
				}
				for _, notWant := range []string{"401", "429", "10.0.0.1"} {
					if strings.Contains(err.Error(), notWant) {
						t.Errorf("error %q contains %q", err, notWant)
					}
				}
				if tc.wantIs != nil && !errors.Is(err, tc.wantIs) {
					t.Errorf("error %q is not %v", err, tc.wantIs)
				}
			})
		}
	}
}
