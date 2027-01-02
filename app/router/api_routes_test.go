package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
)

// allowAll is a guard that lets every request through.
func allowAll(next http.Handler) http.Handler { return next }

// numericIDRoutes returns a request for every route with a number as {id}. The backups and the task executions have
// another kind of ID.
func numericIDRoutes(t *testing.T, r *mux.Router) []routeRequest {
	t.Helper()
	return slices.DeleteFunc(routeRequests(t, r), func(req routeRequest) bool {
		return !strings.Contains(req.template, "{id}") ||
			slices.ContainsFunc([]string{backupPath, restorePath, tasksPath}, func(path string) bool {
				return strings.HasPrefix(req.template, "/api/v0"+path)
			})
	})
}

// The stores are empty, so a request that gets past the check of the ID panics.
func TestRoutesRefuseABadID(t *testing.T) {
	root := mux.NewRouter()
	guardedApp(t, allowAll).attachAPIV0(root.PathPrefix("/api/v0").Subrouter())

	for _, route := range numericIDRoutes(t, root) {
		for _, id := range []string{"abc", "-1", "1.5", "99999999999999999999"} {
			path := templateVar.ReplaceAllString(strings.ReplaceAll(route.template, "{id}", id), "1")
			t.Run(route.method+" "+path, func(t *testing.T) {
				rec := httptest.NewRecorder()
				root.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), route.method, path, strings.NewReader("{}")))
				if rec.Code != http.StatusBadRequest {
					t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
				}
				if got, want := rec.Body.String(), "unable to convert id to number\n"; got != want {
					t.Errorf("got body %q, want %q", got, want)
				}
			})
		}
	}
}

const testPDF = "%PDF-1.4 test"

// pdfForm returns a form with a PDF in the field "file", and its content type.
func pdfForm(t *testing.T) (body, contentType string) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	file, err := form.CreateFormFile("file", "new.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, testPDF); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String(), form.FormDataContentType()
}

// call sends a request to the API and returns the status and the body of the answer.
func call(t *testing.T, api http.Handler, method, path, body, contentType string) (int, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, "/api/v0"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// financeAPI returns the API with the data of initialState, in a new database.
func financeAPI(t *testing.T) *mux.Router {
	t.Helper()
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	market, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	finance, err := accounting.NewStore(db, adapter.MarketData(market))
	if err != nil {
		t.Fatal(err)
	}
	imports, err := csvimport.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filestore.New(db, filepath.Join(dir, "attachments"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	app := &MainAppHandler{
		authGuard: allowAll, db: db, finStore: finance, marketStore: market, csvImportStore: imports, attachmentStore: files,
		settings: newSettings(t, db, appsettings.Settings{InvestmentInstruments: true}),
	}
	root := mux.NewRouter()
	app.attachAPIV0(root.PathPrefix("/api/v0").Subrouter())

	pdf, pdfType := pdfForm(t)
	for _, req := range []struct{ path, body, contentType string }{
		{"/fin/provider", `{"name":"p1"}`, ""},
		{"/fin/provider", `{"name":"p2"}`, ""},
		{"/fin/provider", `{"name":"p3"}`, ""},
		{"/fin/account", `{"name":"a1","providerId":1,"type":"cash","currency":"CHF"}`, ""},
		{"/fin/account", `{"name":"a2","providerId":2,"type":"cash","currency":"CHF"}`, ""},
		{"/fin/account", `{"name":"a3","providerId":2,"type":"cash","currency":"CHF"}`, ""},
		{"/fin/category/income", `{"name":"i1"}`, ""},
		{"/fin/category/income", `{"name":"i2"}`, ""},
		{"/fin/category/expense", `{"name":"e3"}`, ""},
		{"/fin/category/expense", `{"name":"e4"}`, ""},
		{"/fin/instrument", `{"name":"s1","symbol":"AAA","currency":"CHF","type":"ETF","exchange":"SIX"}`, ""},
		{"/fin/instrument", `{"name":"s2","symbol":"BBB","currency":"CHF","type":"ETF","exchange":"SIX"}`, ""},
		{"/fin/entries", `{"type":"income","description":"t1","Amount":1,"accountId":1,"date":"2025-01-03"}`, ""},
		{"/fin/entries", `{"type":"income","description":"t2","Amount":2,"accountId":1,"date":"2025-01-02"}`, ""},
		{"/fin/entries", `{"type":"income","description":"t3","Amount":3,"accountId":1,"date":"2025-01-01"}`, ""},
		{"/fin/entries/2/attachment", pdf, pdfType},
	} {
		if status, body := call(t, root, http.MethodPost, req.path, req.body, req.contentType); status != http.StatusOK {
			t.Fatalf("POST %s: got %d %s", req.path, status, body)
		}
	}
	// two manual splits of AAA, made with the store: their dates are in the past
	for _, date := range []string{"2025-01-02", "2025-01-03"} {
		day, err := time.Parse("2006-01-02", date)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := market.CreateSplit(t.Context(), marketdata.Split{InstrumentID: 1, Date: day, From: 1, To: 2}); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// initialState is the state of a new financeAPI.
func initialState() map[string]string {
	return map[string]string{
		"providers":   "1:p1 2:p2 3:p3",
		"accounts":    "1:a1 2:a2 3:a3",
		"income":      "1:i1 2:i2",
		"expense":     "3:e3 4:e4",
		"instruments": "1:s1 2:s2",
		"entries":     "1:t1 2:t2+file 3:t3",
		"splits":      "1:2025-01-02 2:2025-01-03",
	}
}

// financeState reads the ID and the name of everything that the API stores.
func financeState(t *testing.T, api http.Handler) map[string]string {
	t.Helper()
	type item struct {
		ID           uint   `json:"id"`
		Name         string `json:"name"`
		Description  string `json:"description"`
		AttachmentID *uint  `json:"attachmentId"`
		Accounts     []item `json:"accounts"`
	}
	list := func(path string) []item {
		status, body := call(t, api, http.MethodGet, path, "", "")
		var out struct {
			Items []item `json:"items"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || status != http.StatusOK {
			t.Fatalf("GET %s: got %d %s, error %v", path, status, body, err)
		}
		return out.Items
	}
	format := func(items []item) string {
		slices.SortFunc(items, func(a, b item) int { return int(a.ID) - int(b.ID) })
		var out []string
		for _, i := range items {
			out = append(out, fmt.Sprintf("%d:%s", i.ID, i.Name))
		}
		return strings.Join(out, " ")
	}

	providers := list("/fin/provider")
	var accounts []item
	for _, p := range providers {
		accounts = append(accounts, p.Accounts...)
	}
	entries := list("/fin/entries?startDate=2025-01-01&endDate=2025-12-31")
	for i, e := range entries {
		entries[i].Name = e.Description
		if e.AttachmentID != nil {
			entries[i].Name += "+file"
		}
	}
	return map[string]string{
		"providers":   format(providers),
		"accounts":    format(accounts),
		"income":      format(list("/fin/category/income")),
		"expense":     format(list("/fin/category/expense")),
		"instruments": format(list("/fin/instrument")),
		"entries":     format(entries),
		"splits":      splitsState(t, api),
	}
}

// Every route of the finance API with an ID reaches its own handler, and the handler gets the ID of the path.
func TestFinanceRoutesWithAnID(t *testing.T) {
	pdf, pdfType := pdfForm(t)
	const rename = `{"name":"new","description":"new"}`
	cases := []struct {
		method, template string
		id               string
		body             string
		contentType      string
		wantBody         string            // a part of the answer
		wantState        map[string]string // the changes to initialState
	}{
		{method: "PUT", template: "/fin/provider/{id}", id: "2", body: rename, wantState: map[string]string{"providers": "1:p1 2:new 3:p3"}},
		{method: "DELETE", template: "/fin/provider/{id}", id: "3", wantState: map[string]string{"providers": "1:p1 2:p2"}},
		{method: "PUT", template: "/fin/account/{id}", id: "2", body: rename, wantState: map[string]string{"accounts": "1:a1 2:new 3:a3"}},
		{method: "DELETE", template: "/fin/account/{id}", id: "3", wantState: map[string]string{"accounts": "1:a1 2:a2"}},
		{method: "PUT", template: "/fin/category/income/{id}", id: "2", body: rename, wantState: map[string]string{"income": "1:i1 2:new"}},
		{method: "DELETE", template: "/fin/category/income/{id}", id: "2", wantState: map[string]string{"income": "1:i1"}},
		{method: "PUT", template: "/fin/category/expense/{id}", id: "4", body: rename, wantState: map[string]string{"expense": "3:e3 4:new"}},
		{method: "DELETE", template: "/fin/category/expense/{id}", id: "4", wantState: map[string]string{"expense": "3:e3"}},
		{method: "GET", template: "/fin/entries/{id}", id: "2", wantBody: `"description":"t2"`},
		{method: "PUT", template: "/fin/entries/{id}", id: "3", body: rename, wantState: map[string]string{"entries": "1:t1 2:t2+file 3:new"}},
		{method: "DELETE", template: "/fin/entries/{id}", id: "3", wantState: map[string]string{"entries": "1:t1 2:t2+file"}},
		{method: "POST", template: "/fin/entries/{id}/attachment", id: "3", body: pdf, contentType: pdfType, wantBody: `"originalName":"new.pdf"`, wantState: map[string]string{"entries": "1:t1 2:t2+file 3:t3+file"}},
		{method: "GET", template: "/fin/entries/{id}/attachment", id: "2", wantBody: testPDF},
		{method: "DELETE", template: "/fin/entries/{id}/attachment", id: "2", wantState: map[string]string{"entries": "1:t1 2:t2 3:t3"}},
		{method: "GET", template: "/fin/instrument/{id}", id: "2", wantBody: `"symbol":"BBB"`},
		{method: "PUT", template: "/fin/instrument/{id}", id: "2", body: `{"name":"new"}`, wantState: map[string]string{"instruments": "1:s1 2:new"}},
		{method: "DELETE", template: "/fin/instrument/{id}", id: "2", wantState: map[string]string{"instruments": "1:s1"}},
		{method: "PUT", template: "/fin/marketdata/{symbol}/splits/{id}", id: "2", body: `{"date":"2025-01-05","from":1,"to":3}`, wantState: map[string]string{"splits": "1:2025-01-02 2:2025-01-05"}},
		{method: "DELETE", template: "/fin/marketdata/{symbol}/splits/{id}", id: "2", wantState: map[string]string{"splits": "1:2025-01-02"}},
	}

	var got, want []string
	for _, tc := range cases {
		got = append(got, tc.method+" /api/v0"+tc.template)
	}
	for _, route := range numericIDRoutes(t, financeAPI(t)) {
		if strings.HasPrefix(route.template, "/api/v0/fin/") {
			want = append(want, route.method+" "+route.template)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the cases do not cover the routes (-routes +cases):\n%s", diff)
	}

	for _, tc := range cases {
		t.Run(tc.method+" "+tc.template, func(t *testing.T) {
			api := financeAPI(t)
			status, body := call(t, api, tc.method, strings.NewReplacer("{id}", tc.id, "{symbol}", "AAA").Replace(tc.template), tc.body, tc.contentType)
			if status != http.StatusOK || !strings.Contains(body, tc.wantBody) {
				t.Errorf("got %d %q, want 200 with %q", status, body, tc.wantBody)
			}
			state := initialState()
			maps.Copy(state, tc.wantState)
			if diff := cmp.Diff(state, financeState(t, api)); diff != "" {
				t.Errorf("unexpected state (-want +got):\n%s", diff)
			}
		})
	}
}

// The fixed path is next to the route with an ID. Without a provider of details, the lookup answers 204.
func TestInstrumentLookupIsNoID(t *testing.T) {
	status, body := call(t, financeAPI(t), http.MethodGet, "/fin/instrument/lookup?symbol=AAA", "", "")
	if status != http.StatusNoContent {
		t.Errorf("got %d %q, want 204", status, body)
	}
}

// stooqForm returns a form with a Stooq file of the days and the range from the first to the last one, and its content
// type.
func stooqForm(t *testing.T, days ...time.Time) (body, contentType string) {
	t.Helper()
	var file strings.Builder
	file.WriteString("<TICKER>,<PER>,<DATE>,<TIME>,<OPEN>,<HIGH>,<LOW>,<CLOSE>,<VOL>,<OPENINT>\n")
	for _, day := range days {
		file.WriteString("AAA.US,D," + day.Format("20060102") + ",000000,10,10,10,10,100,0\n")
	}
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, err := form.CreateFormFile("file", "aaa.us.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, file.String()); err != nil {
		t.Fatal(err)
	}
	for name, day := range map[string]time.Time{"start": days[0], "end": days[len(days)-1]} {
		if err := form.WriteField(name, day.Format(time.DateOnly)); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String(), form.FormDataContentType()
}

// The routes of the Stooq import and of the range delete are next to the ones with a {date}.
func TestStooqAndPriceRangeRoutes(t *testing.T) {
	api := financeAPI(t)
	const prices = "/fin/marketdata/AAA/prices"
	today := time.Now().UTC().Truncate(24 * time.Hour)
	days := make([]time.Time, 4)
	for i := range days {
		days[i] = today.AddDate(0, 0, i-5)
	}
	form, formType := stooqForm(t, days...)

	storedDays := func() []string {
		status, body := call(t, api, http.MethodGet, prices, "", "")
		var out struct {
			Items []struct {
				Time string `json:"time"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil || status != http.StatusOK {
			t.Fatalf("GET prices: got %d %s, error %v", status, body, err)
		}
		stored := []string{}
		for _, i := range out.Items {
			stored = append(stored, i.Time)
		}
		return stored
	}
	date := func(i int) string { return days[i].Format(time.DateOnly) }

	steps := []struct {
		name, method, path, body string
		wantStatus               int
		wantBody                 string // a part of the answer
		wantDays                 []string
	}{
		{"preview", http.MethodPost, prices + "/stooq/preview", form, http.StatusOK, `"ticker":"AAA.US"`, []string{}},
		{"import", http.MethodPost, prices + "/stooq", form, http.StatusOK, `{"added":4}`, []string{date(0), date(1), date(2), date(3)}},
		{"delete one day", http.MethodDelete, prices + "/" + date(1), "", http.StatusOK, "", []string{date(0), date(2), date(3)}},
		{"delete a range", http.MethodDelete, prices + "?start=" + date(2) + "&end=" + date(3), "", http.StatusNoContent, "", []string{date(0)}},
	}
	for _, step := range steps {
		status, body := call(t, api, step.method, step.path, step.body, formType)
		if status != step.wantStatus || !strings.Contains(body, step.wantBody) {
			t.Fatalf("%s: got %d %q, want %d with %q", step.name, status, body, step.wantStatus, step.wantBody)
		}
		if diff := cmp.Diff(step.wantDays, storedDays()); diff != "" {
			t.Fatalf("%s: unexpected days (-want +got):\n%s", step.name, diff)
		}
	}
}

// splitsState reads the ID and the date of the splits of AAA.
func splitsState(t *testing.T, api http.Handler) string {
	t.Helper()
	status, body := call(t, api, http.MethodGet, "/fin/marketdata/AAA/splits", "", "")
	var items []struct {
		ID   uint   `json:"id"`
		Date string `json:"date"`
	}
	if err := json.Unmarshal([]byte(body), &items); err != nil || status != http.StatusOK {
		t.Fatalf("GET splits: got %d %s, error %v", status, body, err)
	}
	var out []string
	for _, i := range items {
		out = append(out, fmt.Sprintf("%d:%s", i.ID, i.Date))
	}
	return strings.Join(out, " ")
}
