package importer

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// massiveClientForServer returns a MassiveClient whose shared HTTP client is pointed at srv.
// Retries are disabled so error-path tests fail fast instead of backing off.
func massiveClientForServer(srv *httptest.Server) *MassiveClient {
	c := NewMassiveClient("test-key")
	c.rest.HTTP.SetBaseURL(srv.URL)
	c.rest.HTTP.SetRetryCount(0)
	return c
}

func TestMassiveClient_FetchDailyPrices(t *testing.T) {
	ts := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	t.Run("returns candles and skips entries without a timestamp", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/v2/aggs/ticker/") {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			// Second result has no "t": it must be skipped (zero timestamp).
			writeJSON(w, `{"results":[`+
				`{"t":`+millis(ts)+`,"o":98,"h":101,"l":97,"c":100,"v":1000},`+
				`{"o":1,"c":2}`+
				`]}`)
		}))
		defer srv.Close()

		got, err := massiveClientForServer(srv).FetchDailyPrices(context.Background(), "AAPL", ts, ts.AddDate(0, 0, 1))
		if err != nil {
			t.Fatalf("FetchDailyPrices: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d points, want 1 (zero-timestamp entry skipped)", len(got))
		}
		p := got[0]
		if !p.Time.Equal(ts) || p.Open != 98 || p.High != 101 || p.Low != 97 || p.Close != 100 || p.Volume != 1000 {
			t.Errorf("unexpected point: %+v", p)
		}
	})

	t.Run("propagates API errors", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"status":"ERROR"}`, http.StatusInternalServerError)
		}))
		defer srv.Close()

		if _, err := massiveClientForServer(srv).FetchDailyPrices(context.Background(), "AAPL", ts, ts); err == nil {
			t.Fatal("expected error from 500 response")
		}
	})
}

func TestMassiveClient_FetchDailyRates(t *testing.T) {
	ts := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)

	t.Run("requires both currencies", func(t *testing.T) {
		c := NewMassiveClient("test-key")
		if _, err := c.FetchDailyRates(context.Background(), "", "USD", ts, ts); err == nil {
			t.Error("expected error when main currency is empty")
		}
		if _, err := c.FetchDailyRates(context.Background(), "CHF", "", ts, ts); err == nil {
			t.Error("expected error when secondary currency is empty")
		}
	})

	t.Run("returns close as the rate for the forex ticker", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, "C:CHFUSD") {
				t.Errorf("expected forex ticker C:CHFUSD in path, got %s", r.URL.Path)
			}
			writeJSON(w, `{"results":[{"t":`+millis(ts)+`,"c":1.12},{"c":9.9}]}`)
		}))
		defer srv.Close()

		got, err := massiveClientForServer(srv).FetchDailyRates(context.Background(), "chf", "usd", ts, ts.AddDate(0, 0, 1))
		if err != nil {
			t.Fatalf("FetchDailyRates: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d rates, want 1 (zero-timestamp entry skipped)", len(got))
		}
		if !got[0].Time.Equal(ts) || got[0].Rate != 1.12 {
			t.Errorf("unexpected rate: %+v", got[0])
		}
	})
}

func TestMassiveClient_GetTickerDetails(t *testing.T) {
	t.Run("requires a symbol", func(t *testing.T) {
		c := NewMassiveClient("test-key")
		if _, err := c.GetTickerDetails(context.Background(), ""); err == nil {
			t.Error("expected error when symbol is empty")
		}
	})

	t.Run("maps results and prefixes notes with the exchange", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.Contains(r.URL.Path, "/v3/reference/tickers/AAPL") {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			writeJSON(w, `{"results":{"name":"Apple Inc.","currency_name":"usd","type":"CS","primary_exchange":"XNAS","description":"Maker of phones."}}`)
		}))
		defer srv.Close()

		got, err := massiveClientForServer(srv).GetTickerDetails(context.Background(), "aapl")
		if err != nil {
			t.Fatalf("GetTickerDetails: %v", err)
		}
		want := TickerDetails{
			Name:     "Apple Inc.",
			Currency: "USD",
			Type:     "CS",
			Exchange: "XNAS",
			Notes:    "XNAS — Maker of phones.",
			Found:    true,
		}
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	})

	t.Run("treats 404 as a clean not-found", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"status":"NOT_FOUND"}`, http.StatusNotFound)
		}))
		defer srv.Close()

		got, err := massiveClientForServer(srv).GetTickerDetails(context.Background(), "NOPE")
		if err != nil {
			t.Fatalf("expected nil error for unknown ticker, got %v", err)
		}
		if got.Found {
			t.Errorf("expected Found=false, got %+v", got)
		}
	})

	t.Run("surfaces other errors", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"status":"ERROR"}`, http.StatusInternalServerError)
		}))
		defer srv.Close()

		if _, err := massiveClientForServer(srv).GetTickerDetails(context.Background(), "AAPL"); err == nil {
			t.Fatal("expected error from 500 response")
		}
	})
}

func TestMassiveClient_FetchEPS(t *testing.T) {
	t.Run("requires a symbol", func(t *testing.T) {
		c := NewMassiveClient("test-key")
		if _, err := c.FetchEPS(context.Background(), ""); err == nil {
			t.Error("expected error when symbol is empty")
		}
	})

	t.Run("extracts EPS from quarterly filings", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/vX/reference/financials") {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			writeJSON(w, `{"results":[{"filing_date":"2025-02-01","fiscal_period":"Q1","fiscal_year":"2025","financials":{"income_statement":{"basic_earnings_per_share":{"value":6.42},"diluted_earnings_per_share":{"value":6.38}}}}]}`)
		}))
		defer srv.Close()

		got, err := massiveClientForServer(srv).FetchEPS(context.Background(), "AAPL")
		if err != nil {
			t.Fatalf("FetchEPS: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("got %d points, want 1", len(got))
		}
		want := EPSPoint{
			Symbol: "AAPL", FiscalPeriod: "Q1", FiscalYear: "2025",
			Time:  time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC),
			Basic: 6.42, Diluted: 6.38,
		}
		if got[0] != want {
			t.Errorf("got %+v, want %+v", got[0], want)
		}
	})

	t.Run("returns ErrNoFinancials when the provider has none", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, `{"results":[]}`)
		}))
		defer srv.Close()

		_, err := massiveClientForServer(srv).FetchEPS(context.Background(), "AAPL")
		if !errors.Is(err, ErrNoFinancials) {
			t.Fatalf("expected ErrNoFinancials, got %v", err)
		}
	})
}

// writeJSON sends body as an application/json response. The Massive client (resty) only
// auto-unmarshals when the Content-Type is JSON, so the header is required.
func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(body))
}

// millis renders t as a Unix-millisecond integer literal for embedding in JSON fixtures.
func millis(t time.Time) string {
	return strconv.FormatInt(t.UnixMilli(), 10)
}

func TestMassiveFetchSplits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/reference/splits" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("ticker"); got != "AAPL" {
			t.Errorf("got ticker %q, want AAPL", got)
		}
		writeJSON(w, `{"results":[`+
			`{"execution_date":"2020-08-31","split_from":1,"split_to":4,"ticker":"AAPL"},`+
			`{"execution_date":"2999-01-01","split_from":1,"split_to":2,"ticker":"AAPL"}`+
			`]}`)
	}))
	defer srv.Close()

	got, err := massiveClientForServer(srv).FetchSplits(context.Background(), "AAPL")
	if err != nil {
		t.Fatalf("FetchSplits: %v", err)
	}
	want := []SplitPoint{{Date: time.Date(2020, 8, 31, 0, 0, 0, 0, time.UTC), From: 1, To: 4}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %+v, want %+v (a future split is dropped)", got, want)
	}

	if _, err := NewMassiveClient("k").FetchSplits(context.Background(), ""); err == nil {
		t.Error("expected error for an empty symbol")
	}
}

func TestMassiveFetchSplits_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"status":"NOT_AUTHORIZED"}`, http.StatusForbidden)
	}))
	defer srv.Close()
	if _, err := massiveClientForServer(srv).FetchSplits(context.Background(), "AAPL"); err == nil {
		t.Fatal("expected error from 403 response")
	}
}

func TestMassiveFetchDailyPrices_Unadjusted(t *testing.T) {
	ts := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("adjusted"); got != "false" {
			t.Errorf("got adjusted=%q, want false", got)
		}
		writeJSON(w, `{"results":[]}`)
	}))
	defer srv.Close()
	if _, err := massiveClientForServer(srv).FetchDailyPrices(context.Background(), "AAPL", ts, ts); err != nil {
		t.Fatal(err)
	}
}

func TestSplitsPool_Rotates(t *testing.T) {
	bad := fakeSplits{err: errors.New("boom")}
	good := fakeSplits{points: []SplitPoint{{From: 1, To: 2}}}
	pool, err := NewSplitsPool(bad, good)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pool.FetchSplits(context.Background(), "AAPL")
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v; want the second client's answer", got, err)
	}
	if _, err := NewSplitsPool(); err == nil {
		t.Error("expected error without clients")
	}
	if _, err := NewSplitsPool(nil); err == nil {
		t.Error("expected error for a nil client")
	}
	failing, _ := NewSplitsPool(bad)
	if _, err := failing.FetchSplits(context.Background(), "AAPL"); err == nil {
		t.Error("expected the error of the only client")
	}
	if _, err := NewMassiveSplitsPool(nil); err == nil {
		t.Error("expected error without keys")
	}
	if _, err := NewMassiveSplitsPool([]string{""}); err == nil {
		t.Error("expected error for an empty key")
	}
	if _, err := NewMassiveSplitsPool([]string{"k"}); err != nil {
		t.Error(err)
	}
}

type fakeSplits struct {
	points []SplitPoint
	err    error
}

func (f fakeSplits) FetchSplits(context.Context, string) ([]SplitPoint, error) {
	return f.points, f.err
}
