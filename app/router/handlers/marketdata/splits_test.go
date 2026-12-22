package marketdata

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/marketdata"
)

type splitFixture struct {
	h     *Handler
	store *marketdata.Store
	calls []uint
}

func newSplitFixture(t *testing.T, db testdbs.TargetDb, name string, symbols ...string) *splitFixture {
	t.Helper()
	store, err := marketdata.NewStore(db.ConnDbName(name))
	if err != nil {
		t.Fatal(err)
	}
	for _, sym := range symbols {
		if _, err := store.CreateInstrument(t.Context(), marketdata.Instrument{Symbol: sym, Currency: currency.USD, Type: marketdata.StockInstrumentType}); err != nil {
			t.Fatal(err)
		}
	}
	f := &splitFixture{store: store}
	f.h = &Handler{Store: store, OnSplitsChanged: func(_ context.Context, id uint) error {
		f.calls = append(f.calls, id)
		return nil
	}}
	return f
}

func do(t *testing.T, h http.Handler, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSplitsCRUD(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "HandlerSplitsCRUD", "AAA")

			rec := do(t, f.h.CreateSplit("AAA"), http.MethodPost, `{"date":"2024-06-10","from":1,"to":10}`)
			if rec.Code != http.StatusCreated {
				t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
			}
			var created struct {
				ID uint `json:"id"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == 0 {
				t.Fatalf("create body %q: %v", rec.Body.String(), err)
			}

			rec = do(t, f.h.ListSplits("AAA"), http.MethodGet, "")
			want := `[{"id":1,"date":"2024-06-10","from":1,"to":10,"source":"manual"}]`
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
				t.Fatalf("list: %d %s", rec.Code, got)
			}

			rec = do(t, f.h.UpdateSplit("AAA", created.ID), http.MethodPut, `{"date":"2024-06-11","from":2,"to":3}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
			}
			rec = do(t, f.h.ListSplits("AAA"), http.MethodGet, "")
			want = `[{"id":1,"date":"2024-06-11","from":2,"to":3,"source":"manual"}]`
			if got := strings.TrimSpace(rec.Body.String()); got != want {
				t.Fatalf("list after update: %s", got)
			}

			rec = do(t, f.h.DeleteSplit("AAA", created.ID), http.MethodDelete, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
			}
			rec = do(t, f.h.ListSplits("AAA"), http.MethodGet, "")
			if got := strings.TrimSpace(rec.Body.String()); got != `[]` {
				t.Fatalf("list after delete: %s", got)
			}
			if len(f.calls) != 3 {
				t.Errorf("OnSplitsChanged called %d times, want 3 (one per write)", len(f.calls))
			}
		})
	}
}

func TestSplitsErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "HandlerSplitsErrors", "AAA", "BBB")
			future := time.Now().AddDate(0, 0, 3).Format(timeLayout)
			id, err := f.store.CreateSplit(ctx, marketdata.Split{InstrumentID: 1, Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), From: 1, To: 2})
			if err != nil {
				t.Fatal(err)
			}

			cases := []struct {
				name    string
				handler http.Handler
				method  string
				body    string
				want    int
			}{
				{"future date", f.h.CreateSplit("AAA"), http.MethodPost, `{"date":"` + future + `","from":1,"to":2}`, http.StatusBadRequest},
				{"bad json", f.h.CreateSplit("AAA"), http.MethodPost, `{`, http.StatusBadRequest},
				{"bad date", f.h.CreateSplit("AAA"), http.MethodPost, `{"date":"x","from":1,"to":2}`, http.StatusBadRequest},
				{"unknown symbol create", f.h.CreateSplit("NOPE"), http.MethodPost, `{"date":"2024-01-01","from":1,"to":2}`, http.StatusNotFound},
				{"unknown symbol list", f.h.ListSplits("NOPE"), http.MethodGet, "", http.StatusNotFound},
				{"other symbol update", f.h.UpdateSplit("BBB", id), http.MethodPut, `{"date":"2024-01-03","from":1,"to":2}`, http.StatusNotFound},
				{"other symbol delete", f.h.DeleteSplit("BBB", id), http.MethodDelete, "", http.StatusNotFound},
				{"unknown split update", f.h.UpdateSplit("AAA", 999), http.MethodPut, `{"date":"2024-01-03","from":1,"to":2}`, http.StatusNotFound},
				{"unknown split delete", f.h.DeleteSplit("AAA", 999), http.MethodDelete, "", http.StatusNotFound},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if rec := do(t, tc.handler, tc.method, tc.body); rec.Code != tc.want {
						t.Errorf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
					}
				})
			}
			if len(f.calls) != 0 {
				t.Errorf("OnSplitsChanged called %d times for failed writes", len(f.calls))
			}
		})
	}
}

func TestSplitsRecalculationFailure(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "HandlerSplitsRecalcFail", "AAA")
			f.h.OnSplitsChanged = func(context.Context, uint) error { return errors.New("boom") }
			id, err := f.store.CreateSplit(t.Context(), marketdata.Split{InstrumentID: 1, Date: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), From: 1, To: 2})
			if err != nil {
				t.Fatal(err)
			}
			cases := []struct {
				name    string
				handler http.Handler
				method  string
				body    string
			}{
				{"create", f.h.CreateSplit("AAA"), http.MethodPost, `{"date":"2024-06-10","from":1,"to":10}`},
				{"update", f.h.UpdateSplit("AAA", id), http.MethodPut, `{"date":"2024-01-03","from":1,"to":3}`},
				{"delete", f.h.DeleteSplit("AAA", id), http.MethodDelete, ""},
			}
			for _, tc := range cases {
				rec := do(t, tc.handler, tc.method, tc.body)
				if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "split saved, but the recalculation failed: boom") {
					t.Errorf("%s: got %d %s", tc.name, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

func TestPricesAdjustedByDefault(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "HandlerSplitsPrices", "AAA")
			day := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
			if err := f.store.IngestPrice(ctx, "AAA", marketdata.PricePoint{Time: day, Open: 100, High: 100, Low: 100, Close: 100, Volume: 5}); err != nil {
				t.Fatal(err)
			}
			if err := f.store.IngestEPS(ctx, "AAA", marketdata.EPSPoint{Time: day, Basic: 10, Diluted: 10}); err != nil {
				t.Fatal(err)
			}
			if _, err := f.store.CreateSplit(ctx, marketdata.Split{InstrumentID: 1, Date: day.AddDate(0, 0, 5), From: 1, To: 10}); err != nil {
				t.Fatal(err)
			}

			closeOf := func(h http.Handler) float64 {
				rec := do(t, h, http.MethodGet, "")
				var resp struct {
					Items []pricePayload `json:"items"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Items) != 1 {
					t.Fatalf("body %s: %v", rec.Body.String(), err)
				}
				return resp.Items[0].Close
			}
			realReq := func(h http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.URL.RawQuery = "real=true"
					h.ServeHTTP(w, r)
				})
			}
			if got := closeOf(f.h.ListPrices("AAA")); got != 10 {
				t.Errorf("adjusted close = %v, want 10", got)
			}
			if got := closeOf(realReq(f.h.ListPrices("AAA"))); got != 100 {
				t.Errorf("real close = %v, want 100", got)
			}

			var latest pricePayload
			_ = json.Unmarshal(do(t, f.h.LatestPrice("AAA"), http.MethodGet, "").Body.Bytes(), &latest)
			if latest.Close != 10 {
				t.Errorf("latest adjusted close = %v, want 10", latest.Close)
			}

			var eps epsPayload
			_ = json.Unmarshal(do(t, f.h.LatestEPS("AAA"), http.MethodGet, "").Body.Bytes(), &eps)
			if eps.EPSBasic != 1 {
				t.Errorf("latest adjusted eps = %v, want 1", eps.EPSBasic)
			}
			var epsList struct {
				Items []epsPayload `json:"items"`
			}
			_ = json.Unmarshal(do(t, f.h.ListEPS("AAA"), http.MethodGet, "").Body.Bytes(), &epsList)
			if len(epsList.Items) != 1 || epsList.Items[0].EPSBasic != 1 {
				t.Errorf("adjusted eps list = %+v", epsList.Items)
			}
			_ = json.Unmarshal(do(t, realReq(f.h.ListEPS("AAA")), http.MethodGet, "").Body.Bytes(), &epsList)
			if len(epsList.Items) != 1 || epsList.Items[0].EPSBasic != 10 {
				t.Errorf("real eps list = %+v", epsList.Items)
			}
		})
	}
}
