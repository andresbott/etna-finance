package papertrading

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/papertrading"
)

// market has the instrument 1 (VWRL, CHF) with a close of 100 on 2023-01-02 and of 121 on 2024-12-30, and 2 without prices.
type market struct{ err error }

func (m market) Instrument(_ context.Context, id uint) (papertrading.Instrument, bool, error) {
	symbols := map[uint]string{1: "VWRL", 2: "SPICHA"}
	return papertrading.Instrument{ID: id, Symbol: symbols[id], Name: symbols[id], Currency: "CHF"}, symbols[id] != "", m.err
}

func (m market) Closes(_ context.Context, symbol string) ([]papertrading.Quote, error) {
	if symbol != "VWRL" {
		return nil, m.err
	}
	return []papertrading.Quote{
		{Date: time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC), Value: 100},
		{Date: time.Date(2024, 12, 30, 0, 0, 0, 0, time.UTC), Value: 121},
	}, m.err
}

func (m market) Rates(context.Context, string, string) ([]papertrading.Quote, error) {
	return nil, m.err
}

func (m market) SplitFactor(context.Context, uint) (papertrading.SplitFactor, error) {
	return func(_, _ time.Time) float64 { return 1 }, m.err
}

func newRouter(t *testing.T, m market) *mux.Router {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2024, 12, 31, 12, 0, 0, 0, time.UTC) }
	store, err := papertrading.NewStore(db, m, "CHF", papertrading.WithClock(now))
	if err != nil {
		t.Fatal(err)
	}
	r := mux.NewRouter()
	h := Handler{Store: store, MainCurrency: "CHF"}
	h.Register(r)
	return r
}

// call sends a request and decodes the answer. It fails the test on another status.
func call(t *testing.T, r http.Handler, method, path, body string, wantStatus int) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	if rec.Code != wantStatus {
		t.Fatalf("%s %s: got status %d (%s), want %d", method, path, rec.Code, strings.TrimSpace(rec.Body.String()), wantStatus)
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		return map[string]any{"text": strings.TrimSpace(rec.Body.String())}
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

const buyVWRL = `{"instrumentId":1,"type":"buy","date":"2023-01-01","quantity":10,"price":100}`

// get returns a value of nested JSON, such as "items.0.name".
func get(t *testing.T, v any, path string) any {
	t.Helper()
	for key := range strings.SplitSeq(path, ".") {
		switch node := v.(type) {
		case map[string]any:
			value, ok := node[key]
			if !ok {
				t.Fatalf("no key %q of %q in %v", key, path, node)
			}
			v = value
		case []any:
			var i int
			if _, err := fmt.Sscanf(key, "%d", &i); err != nil || i >= len(node) {
				t.Fatalf("no index %q of %q in %v", key, path, node)
			}
			v = node[i]
		default:
			t.Fatalf("no key %q of %q in %v", key, path, v)
		}
	}
	return v
}

func assertJSON(t *testing.T, got map[string]any, want map[string]any) {
	t.Helper()
	for path, value := range want {
		if v := get(t, got, path); v != value {
			t.Errorf("%s: got %v, want %v", path, v, value)
		}
	}
}

func TestScenarioLifecycle(t *testing.T) {
	r := newRouter(t, market{})
	created := call(t, r, http.MethodPost, "/scenarios", `{"name":"World","description":"d"}`, http.StatusOK)
	assertJSON(t, created, map[string]any{"id": 1.0, "name": "World", "description": "d"})
	trade := call(t, r, http.MethodPost, "/scenarios/1/trades", buyVWRL, http.StatusOK)
	assertJSON(t, trade, map[string]any{
		"id": 1.0, "instrumentId": 1.0, "type": "buy", "date": "2023-01-01", "quantity": 10.0, "price": 100.0, "amount": 1000.0,
	})

	report := call(t, r, http.MethodGet, "/scenarios/1", "", http.StatusOK)
	assertJSON(t, report, map[string]any{
		"name": "World", "totals.invested": 1000.0, "totals.value": 1210.0, "totals.return": 210.0, "totals.currency": "CHF",
		"totals.proceeds": 0.0,
		"trades.0.symbol": "VWRL", "trades.0.currency": "CHF", "trades.0.amount": 1000.0,
		"instruments.0.symbol": "VWRL", "instruments.0.name": "VWRL", "instruments.0.currency": "CHF",
		"instruments.0.invested": 1000.0, "instruments.0.unrealized": 210.0, "instruments.0.quantity": 10.0,
		"instruments.0.costBasis": 1000.0, "instruments.0.lastPrice": 121.0, "instruments.0.lastPriceDate": "2024-12-30",
		"instruments.0.firstTrade": "2023-01-01", "instruments.0.problem": nil,
		"instruments.0.lots.0.openDate": "2023-01-01", "instruments.0.lots.0.originalQty": 10.0, "instruments.0.lots.0.gain": 210.0,
	})
	if rate, ok := get(t, report, "instruments.0.annualizedMain").(float64); !ok || rate < 9.999 || rate > 10.001 {
		t.Errorf("annualizedMain: got %v, want 10", rate)
	}

	call(t, r, http.MethodPut, "/scenarios/1", `{"description":"new"}`, http.StatusOK)
	list := call(t, r, http.MethodGet, "/scenarios", "", http.StatusOK)
	assertJSON(t, list, map[string]any{"items.0.name": "World", "items.0.description": "new", "items.0.totals.value": 1210.0})

	chart := call(t, r, http.MethodGet, "/scenarios/chart", "", http.StatusOK)
	assertJSON(t, chart, map[string]any{
		"items.0.scenarioId": 1.0, "items.0.name": "World",
		"items.0.points.1.date": "2023-02-28", "items.0.points.1.returnPct": nil, "items.0.points.23.date": "2024-12-31",
	})

	copied := call(t, r, http.MethodPost, "/scenarios/1/copy", `{"name":"b","description":"","replace":[]}`, http.StatusOK)
	assertJSON(t, copied, map[string]any{"id": 2.0, "name": "b"})
	call(t, r, http.MethodDelete, "/scenarios/2", "", http.StatusNoContent)
	call(t, r, http.MethodGet, "/scenarios/2", "", http.StatusNotFound)
}

func TestUpdateTrade_KeepsFieldsThatAreNotSent(t *testing.T) {
	r := newRouter(t, market{})
	call(t, r, http.MethodPost, "/scenarios", `{"name":"a"}`, http.StatusOK)
	call(t, r, http.MethodPost, "/scenarios/1/trades", buyVWRL, http.StatusOK)
	got := call(t, r, http.MethodPut, "/scenarios/1/trades/1", `{"price":90}`, http.StatusOK)
	assertJSON(t, got, map[string]any{"price": 90.0, "quantity": 10.0, "date": "2023-01-01", "type": "buy", "instrumentId": 1.0})
	got = call(t, r, http.MethodPut, "/scenarios/1/trades/1", `{"date":"2023-02-01"}`, http.StatusOK)
	assertJSON(t, got, map[string]any{"price": 90.0, "date": "2023-02-01"})
	call(t, r, http.MethodDelete, "/scenarios/1/trades/1", "", http.StatusNoContent)
	call(t, r, http.MethodDelete, "/scenarios/1/trades/1", "", http.StatusNotFound)
}

func TestProblemsInTheAnswer(t *testing.T) {
	r := newRouter(t, market{})
	call(t, r, http.MethodPost, "/scenarios", `{"name":"a"}`, http.StatusOK)
	call(t, r, http.MethodPost, "/scenarios/1/trades", strings.Replace(buyVWRL, `"instrumentId":1`, `"instrumentId":2`, 1), http.StatusOK)
	got := call(t, r, http.MethodGet, "/scenarios/1", "", http.StatusOK)
	assertJSON(t, got, map[string]any{
		"totals": nil, "problems.0.code": "no_price", "problems.0.symbol": "SPICHA", "problems.0.instrumentId": 2.0,
		"problems.0.currency": "CHF", "problems.0.date": nil, "instruments.0.problem.code": "no_price",
		"instruments.0.lastPriceDate": nil,
	})
}

func TestRecurringBuysAndPrice(t *testing.T) {
	r := newRouter(t, market{})
	call(t, r, http.MethodPost, "/scenarios", `{"name":"a"}`, http.StatusOK)
	got := call(t, r, http.MethodPost, "/scenarios/1/recurring-buys",
		`{"instrumentId":1,"amount":500,"start":"2023-01-01","end":"2023-01-20","interval":"monthly"}`, http.StatusOK)
	assertJSON(t, got, map[string]any{"created": 1.0})

	got = call(t, r, http.MethodGet, "/price?instrumentId=1&date=2023-01-05", "", http.StatusOK)
	assertJSON(t, got, map[string]any{"price": 100.0, "date": "2023-01-02"})
	got = call(t, r, http.MethodGet, "/price?instrumentId=1&date=2023-06-05", "", http.StatusOK)
	assertJSON(t, got, map[string]any{"price": nil, "date": nil})
}

func TestBadRequests(t *testing.T) {
	r := newRouter(t, market{})
	call(t, r, http.MethodPost, "/scenarios", `{"name":"a"}`, http.StatusOK)
	call(t, r, http.MethodPost, "/scenarios/1/trades", buyVWRL, http.StatusOK)
	for _, tc := range []struct{ name, method, path, body, want string }{
		{"validation", http.MethodPost, "/scenarios", `{"name":""}`, "name cannot be empty"},
		{"invalid JSON", http.MethodPost, "/scenarios", `{`, "invalid JSON"},
		{"invalid date", http.MethodPost, "/scenarios/1/trades", strings.Replace(buyVWRL, "2023-01-01", "01.01.2023", 1), "invalid date"},
		{"invalid date in update", http.MethodPut, "/scenarios/1/trades/1", `{"date":"x"}`, "invalid date"},
		{
			"oversold", http.MethodPost, "/scenarios/1/trades",
			`{"instrumentId":1,"type":"sell","date":"2023-03-01","quantity":11,"price":100}`,
			"cannot sell more shares of VWRL than held on 2023-03-01",
		},
		{
			"missing price", http.MethodPost, "/scenarios/1/recurring-buys",
			`{"instrumentId":2,"amount":500,"start":"2023-01-01","end":"2023-02-01","interval":"monthly"}`, "no price for SPICHA",
		},
		{"invalid instrument in price", http.MethodGet, "/price?instrumentId=x&date=2023-01-05", "", "invalid instrumentId"},
		{"invalid date in price", http.MethodGet, "/price?instrumentId=1&date=x", "", "invalid date"},
		{
			"same instrument replaced twice", http.MethodPost, "/scenarios/1/copy",
			`{"name":"b","replace":[{"from":1,"to":2},{"from":1,"to":3}]}`, "twice",
		},
	} {
		got := call(t, r, tc.method, tc.path, tc.body, http.StatusBadRequest)
		if text := fmt.Sprint(got["text"]); !strings.Contains(text, tc.want) {
			t.Errorf("%s: got %q, want %q in it", tc.name, text, tc.want)
		}
	}
	call(t, r, http.MethodPut, "/scenarios/9", `{"name":"x"}`, http.StatusNotFound)
	call(t, r, http.MethodPost, "/scenarios/9/trades", buyVWRL, http.StatusNotFound)
}

func TestServerErrorHidesTheCause(t *testing.T) {
	r := newRouter(t, market{err: errors.New("secret detail")})
	call(t, r, http.MethodPost, "/scenarios", `{"name":"a"}`, http.StatusOK)
	got := call(t, r, http.MethodPost, "/scenarios/1/trades", buyVWRL, http.StatusInternalServerError)
	if text := fmt.Sprint(got["text"]); strings.Contains(text, "secret") {
		t.Errorf("the answer tells the cause: %q", text)
	}
}
