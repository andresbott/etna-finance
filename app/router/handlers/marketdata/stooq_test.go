package marketdata

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/marketdata"
)

const stooqHeader = "<TICKER>,<PER>,<DATE>,<TIME>,<OPEN>,<HIGH>,<LOW>,<CLOSE>,<VOL>,<OPENINT>\n"

// daysAgo returns the UTC day n days before today.
func daysAgo(n int) time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -n)
}

func isoDay(t time.Time) string { return t.Format(timeLayout) }

// stooqRow returns a row with one price for all four columns and a volume of 100.
func stooqRow(day time.Time, price float64) string {
	return fmt.Sprintf("AAA.US,D,%s,000000,%[2]v,%[2]v,%[2]v,%[2]v,100,0\n", day.Format("20060102"), price)
}

// stooqDays returns a file with a row for each of the days, in the given order, with the price 10.
func stooqDays(days ...int) string {
	var out strings.Builder
	out.WriteString(stooqHeader)
	for _, n := range days {
		out.WriteString(stooqRow(daysAgo(n), 10))
	}
	return out.String()
}

// upload sends a form with the file and the fields. An empty file is left out of the form.
func upload(t *testing.T, h http.Handler, file string, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	if file != "" {
		part, err := form.CreateFormFile("file", "aaa.us.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, file); err != nil {
			t.Fatal(err)
		}
	}
	for name, value := range fields {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodePreview(t *testing.T, rec *httptest.ResponseRecorder) stooqPreviewPayload {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	var out stooqPreviewPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (f *splitFixture) addPrice(ctx context.Context, t *testing.T, symbol string, at time.Time, price float64) {
	t.Helper()
	p := marketdata.PricePoint{Time: at, Open: price, High: price, Low: price, Close: price, Volume: 1}
	if err := f.store.IngestPrice(ctx, symbol, p); err != nil {
		t.Fatal(err)
	}
}

// closes returns the stored prices of the symbol as "date=close".
func (f *splitFixture) closes(ctx context.Context, t *testing.T, symbol string) []string {
	t.Helper()
	recs, err := f.store.PriceHistory(ctx, symbol, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range recs {
		out = append(out, fmt.Sprintf("%s=%v", isoDay(r.Time.UTC()), r.Close))
	}
	return out
}

func TestPreviewStooqHandler(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "HandlerStooqPreview", "AAA", "BBB")
			for _, n := range []int{25, 10} {
				if _, err := f.store.CreateSplit(ctx, marketdata.Split{InstrumentID: 1, Date: daysAgo(n), From: 1, To: 2}); err != nil {
					t.Fatal(err)
				}
			}
			f.addPrice(ctx, t, "AAA", daysAgo(24), 7)
			f.addPrice(ctx, t, "AAA", daysAgo(5), 7)

			t.Run("all fields", func(t *testing.T) {
				old := time.Now().UTC().AddDate(-11, 0, 0)
				file := stooqHeader + stooqRow(old, 1) + stooqRow(daysAgo(26), 10) + "broken\n" +
					stooqRow(daysAgo(24), 20) + stooqRow(daysAgo(20), 30)
				got := decodePreview(t, upload(t, f.h.PreviewStooq("AAA"), file, nil))

				if len(got.Errors) != 1 || got.Errors[0].Line != 4 || got.Errors[0].Msg == "" {
					t.Errorf("errors = %+v, want one of line 4 with a message", got.Errors)
				}
				got.Errors = nil
				want := stooqPreviewPayload{
					Ticker:         "AAA.US",
					First:          isoDay(old),
					Last:           isoDay(daysAgo(20)),
					RetentionStart: isoDay(f.store.PriceRetentionStart(time.Now())),
					Splits:         []stooqSplitPayload{{Date: isoDay(daysAgo(25)), From: 1, To: 2}},
					SkippedSplits:  []stooqSplitPayload{{Date: isoDay(daysAgo(10)), From: 1, To: 2}},
					Days: []stooqDayPayload{
						{Date: isoDay(old)},
						{Date: isoDay(daysAgo(26))},
						{Date: isoDay(daysAgo(24)), Exists: true},
						{Date: isoDay(daysAgo(20))},
					},
					ExistingOutside: []string{isoDay(daysAgo(5))},
					// neither the day before the retention nor the existing one
					Samples: []priceCreatePayload{
						{Time: isoDay(daysAgo(26)), Open: 20, High: 20, Low: 20, Close: 20, Volume: 50},
						{Time: isoDay(daysAgo(20)), Open: 30, High: 30, Low: 30, Close: 30, Volume: 100},
					},
					ErrorCount: 1,
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("unexpected preview (-want +got):\n%s", diff)
				}
				if got := f.closes(t.Context(), t, "AAA"); len(got) != 2 {
					t.Errorf("the preview stored prices: %v", got)
				}
			})

			t.Run("empty lists", func(t *testing.T) {
				old := stooqHeader + stooqRow(time.Now().UTC().AddDate(-11, 0, 0), 1)
				rec := upload(t, f.h.PreviewStooq("BBB"), old, nil)
				if ct := rec.Header().Get("Content-Type"); rec.Code != http.StatusOK || ct != "application/json" {
					t.Fatalf("got %d with the content type %q", rec.Code, ct)
				}
				for _, list := range []string{"splits", "skippedSplits", "existingOutside", "samples", "errors"} {
					if want := `"` + list + `":[]`; !strings.Contains(rec.Body.String(), want) {
						t.Errorf("no %s in %s", want, rec.Body.String())
					}
				}
			})

			t.Run("error limit", func(t *testing.T) {
				got := decodePreview(t, upload(t, f.h.PreviewStooq("BBB"), stooqDays(3)+strings.Repeat("broken\n", 25), nil))
				if len(got.Errors) != 20 || got.ErrorCount != 25 {
					t.Errorf("got %d errors and the count %d, want 20 and 25", len(got.Errors), got.ErrorCount)
				}
				if got.Errors[0].Line != 3 {
					t.Errorf("first error is of line %d, want 3", got.Errors[0].Line)
				}
			})

			t.Run("sample limit", func(t *testing.T) {
				got := decodePreview(t, upload(t, f.h.PreviewStooq("BBB"), stooqDays(9, 8, 7, 6, 5, 4, 3, 2), nil))
				var days []string
				for _, s := range got.Samples {
					days = append(days, s.Time)
				}
				var want []string
				for _, n := range []int{9, 8, 7, 4, 3, 2} {
					want = append(want, isoDay(daysAgo(n)))
				}
				if diff := cmp.Diff(want, days); diff != "" {
					t.Errorf("unexpected samples (-want +got):\n%s", diff)
				}
			})
		})
	}
}

func TestPreviewStooqHandlerErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newSplitFixture(t, db, "HandlerStooqPreviewErrors", "AAA")
			tooBig := stooqDays(3) + strings.Repeat("\n", 20<<20)
			cases := []struct {
				name, symbol, file string
				want               int
			}{
				{"unknown symbol", "NOPE", stooqDays(3), http.StatusNotFound},
				{"other format", "AAA", "Date,Open,High,Low,Close\n2026-01-02,1,1,1,1\n", http.StatusBadRequest},
				{"no file", "AAA", "", http.StatusBadRequest},
				{"too big", "AAA", tooBig, http.StatusBadRequest},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if rec := upload(t, f.h.PreviewStooq(tc.symbol), tc.file, nil); rec.Code != tc.want {
						t.Errorf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
					}
				})
			}
			t.Run("no multipart body", func(t *testing.T) {
				if rec := do(t, f.h.PreviewStooq("AAA"), http.MethodPost, stooqDays(3)); rec.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
				}
			})
		})
	}
}

func TestImportStooqHandler(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "HandlerStooqImport", "AAA")
			f.addPrice(ctx, t, "AAA", daysAgo(4), 7)
			start, end := isoDay(daysAgo(5)), isoDay(daysAgo(3))
			file := stooqDays(6, 5, 4, 3, 2)

			cases := []struct {
				name, symbol, start, end string
				want                     int
			}{
				{"unknown symbol", "NOPE", start, end, http.StatusNotFound},
				{"no start", "AAA", "", end, http.StatusBadRequest},
				{"no end", "AAA", start, "", http.StatusBadRequest},
				{"bad start", "AAA", "x", end, http.StatusBadRequest},
				{"bad end", "AAA", start, "2026-13-01", http.StatusBadRequest},
				{"start before the retention", "AAA", "1998-01-01", end, http.StatusBadRequest},
				{"end before start", "AAA", end, start, http.StatusBadRequest},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					rec := upload(t, f.h.ImportStooq(tc.symbol), file, map[string]string{"start": tc.start, "end": tc.end})
					if rec.Code != tc.want {
						t.Errorf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
					}
				})
			}
			t.Run("no file", func(t *testing.T) {
				rec := upload(t, f.h.ImportStooq("AAA"), "", map[string]string{"start": start, "end": end})
				if rec.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
				}
			})
			if diff := cmp.Diff([]string{isoDay(daysAgo(4)) + "=7"}, f.closes(ctx, t, "AAA")); diff != "" {
				t.Fatalf("a refused import changed the prices (-want +got):\n%s", diff)
			}

			rec := upload(t, f.h.ImportStooq("AAA"), file, map[string]string{"start": start, "end": end})
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != `{"added":2}` {
				t.Fatalf("import: %d %s", rec.Code, got)
			}
			want := []string{start + "=10", isoDay(daysAgo(4)) + "=7", end + "=10"}
			if diff := cmp.Diff(want, f.closes(ctx, t, "AAA")); diff != "" {
				t.Errorf("unexpected prices (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDeletePricesHandler(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			f := newSplitFixture(t, db, "HandlerDeletePrices", "AAA", "BBB")
			for _, n := range []int{5, 4, 3, 2} {
				f.addPrice(ctx, t, "AAA", daysAgo(n), 1)
			}
			f.addPrice(ctx, t, "BBB", daysAgo(4), 1)
			start, end := isoDay(daysAgo(4)), isoDay(daysAgo(3))

			del := func(t *testing.T, symbol, start, end string) *httptest.ResponseRecorder {
				t.Helper()
				query := url.Values{}
				if start != "" {
					query.Set("start", start)
				}
				if end != "" {
					query.Set("end", end)
				}
				req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/?"+query.Encode(), http.NoBody)
				rec := httptest.NewRecorder()
				f.h.DeletePrices(symbol).ServeHTTP(rec, req)
				return rec
			}

			cases := []struct {
				name, symbol, start, end string
				want                     int
			}{
				{"unknown symbol", "NOPE", start, end, http.StatusNotFound},
				{"no start", "AAA", "", end, http.StatusBadRequest},
				{"no end", "AAA", start, "", http.StatusBadRequest},
				{"bad start", "AAA", "x", end, http.StatusBadRequest},
				{"bad end", "AAA", start, "x", http.StatusBadRequest},
				{"end before start", "AAA", end, start, http.StatusBadRequest},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if rec := del(t, tc.symbol, tc.start, tc.end); rec.Code != tc.want {
						t.Errorf("status = %d, want %d; body = %s", rec.Code, tc.want, rec.Body.String())
					}
				})
			}
			if got := f.closes(ctx, t, "AAA"); len(got) != 4 {
				t.Fatalf("a refused delete changed the prices: %v", got)
			}

			if rec := del(t, "AAA", start, end); rec.Code != http.StatusNoContent {
				t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
			}
			want := []string{isoDay(daysAgo(5)) + "=1", isoDay(daysAgo(2)) + "=1"}
			if diff := cmp.Diff(want, f.closes(ctx, t, "AAA")); diff != "" {
				t.Errorf("unexpected prices (-want +got):\n%s", diff)
			}
			if got := f.closes(ctx, t, "BBB"); len(got) != 1 {
				t.Errorf("the prices of BBB changed: %v", got)
			}
		})
	}
}
