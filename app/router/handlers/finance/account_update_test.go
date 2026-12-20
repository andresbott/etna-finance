package finance

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// newTestHandler returns a handler with empty stores in a database of its own.
func newTestHandler(t *testing.T) (*Handler, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDB(t, db) })
	market, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	store, err := accounting.NewStore(db, adapter.MarketData(market))
	if err != nil {
		t.Fatal(err)
	}
	return &Handler{Store: store, InstrumentStore: market}, db
}

// closeDB closes the database. A test also does it early, to make every query fail.
func closeDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
}

// checkAnswer sends a request to the handler and compares the answer.
func checkAnswer(t *testing.T, handler http.Handler, req *http.Request, wantStatus int, wantBody string) {
	t.Helper()
	rec := &statusRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, req)
	if rec.Code != wantStatus || len(rec.statuses) > 1 {
		t.Errorf("got status %d (all: %v), want only %d", rec.Code, rec.statuses, wantStatus)
	}
	if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != wantBody {
		t.Errorf("got body  %s\nwant body %s", got, wantBody)
	}
	if wantStatus == http.StatusOK && wantBody != "" && rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("got content type %q, want application/json", rec.Header().Get("Content-Type"))
	}
}

func TestUpdateAccountFields(t *testing.T) {
	const badCurrency = "unable to parse currency: currency: tag is not well-formed"
	cases := []struct {
		name       string
		id         uint // 0 means the cash account
		body       string
		wantStatus int
		wantBody   string
		want       func(a *accounting.Account) // the changes of the account
	}{
		{name: "name", body: `{"name":"new"}`, want: func(a *accounting.Account) { a.Name = "new" }},
		{name: "icon", body: `{"icon":"new"}`, want: func(a *accounting.Account) { a.Icon = "new" }},
		{name: "notes", body: `{"notes":"new"}`, want: func(a *accounting.Account) { a.Notes = "new" }},
		{name: "provider", body: `{"providerId":2}`, want: func(a *accounting.Account) { a.AccountProviderID = 2 }},
		{name: "import profile", body: `{"importProfileId":6}`, want: func(a *accounting.Account) { a.ImportProfileID = 6 }},
		{name: "favorite", body: `{"favorite":false}`, want: func(a *accounting.Account) { a.Favorite = false }},
		{name: "empty values", body: `{"icon":"","notes":"","importProfileId":0}`, want: func(a *accounting.Account) {
			a.Icon, a.Notes, a.ImportProfileID = "", "", 0
		}},
		{name: "type", body: `{"type":" Savings"}`, want: func(a *accounting.Account) { a.Type = accounting.SavingsAccountType }},
		{name: "currency", body: `{"currency":"eur"}`, want: func(a *accounting.Account) { a.Currency = currency.EUR }},
		{name: "currency and type", body: `{"currency":"EUR","type":"investment"}`, want: func(a *accounting.Account) {
			a.Currency, a.Type = currency.EUR, accounting.InvestmentAccountType
		}},
		{name: "bad currency", body: `{"name":"new","currency":"nope"}`, wantStatus: http.StatusBadRequest, wantBody: badCurrency},
		{name: "empty currency", body: `{"currency":""}`, wantStatus: http.StatusBadRequest, wantBody: badCurrency},
		{name: "bad currency and type", body: `{"currency":"nope","type":"cash"}`, wantStatus: http.StatusBadRequest, wantBody: badCurrency},
		{name: "no field", body: `{}`, wantStatus: http.StatusInternalServerError, wantBody: "unable to update account in DB: no changes were performed"},
		{name: "unknown account", id: 99, body: `{"name":"new"}`, wantStatus: http.StatusNotFound, wantBody: "unable to update account in DB: account not found"},
		// without a type, the currency needs the type of the account, and this lookup has another status
		{name: "unknown account with a currency", id: 99, body: `{"currency":"EUR"}`, wantStatus: http.StatusInternalServerError, wantBody: "unable to get account: account not found"},
		{name: "unknown account with a bad currency", id: 99, body: `{"currency":"nope"}`, wantStatus: http.StatusInternalServerError, wantBody: "unable to get account: account not found"},
		{name: "unknown account with a currency and a type", id: 99, body: `{"currency":"EUR","type":"cash"}`, wantStatus: http.StatusNotFound, wantBody: "unable to update account in DB: account not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := newTestHandler(t)
			for _, name := range []string{"p1", "p2"} {
				if _, err := h.Store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: name}); err != nil {
					t.Fatal(err)
				}
			}
			want := accounting.Account{
				AccountProviderID: 1, Name: "old", Icon: "icon", Notes: "notes",
				Currency: currency.USD, Type: accounting.CashAccountType, ImportProfileID: 5, Favorite: true,
			}
			id, err := h.Store.CreateAccount(t.Context(), want)
			if err != nil {
				t.Fatal(err)
			}
			want.ID = id
			if tc.want != nil {
				tc.want(&want)
				tc.wantStatus = http.StatusOK
			}

			target := id
			if tc.id != 0 {
				target = tc.id
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(tc.body))
			checkAnswer(t, h.UpdateAccount(target), req, tc.wantStatus, tc.wantBody)

			got, err := h.Store.GetAccount(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("got account  %+v\nwant account %+v", got, want)
			}
		})
	}
}

// Only an account with the unknown type has no currency: every other type requires one.
func TestUpdateAccountWithoutACurrency(t *testing.T) {
	h, _ := newTestHandler(t)
	if _, err := h.Store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	id, err := h.Store.CreateAccount(t.Context(), accounting.Account{Name: "old", AccountProviderID: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, cur := range []string{"EUR", "nope"} {
		body := `{"name":"` + cur + `","currency":"` + cur + `"}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(body))
		checkAnswer(t, h.UpdateAccount(id), req, http.StatusOK, "")
		got, err := h.Store.GetAccount(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if want := (accounting.Account{ID: id, Name: cur, AccountProviderID: 1}); got != want {
			t.Errorf("got account  %+v\nwant account %+v", got, want)
		}
	}
}

// statusRecorder keeps every status that a handler writes. The embedded recorder keeps only the first one.
type statusRecorder struct {
	*httptest.ResponseRecorder
	statuses []int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.statuses = append(r.statuses, status)
	r.ResponseRecorder.WriteHeader(status)
}

// The store returns no validation error for an update today, so the database returns it here.
func TestUpdateAnswersAValidationErrorOnce(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	store, err := accounting.NewStore(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	refuse := func(tx *gorm.DB) { _ = tx.AddError(accounting.ValidationError("refused")) }
	if err := db.Callback().Update().Before("gorm:update").Register("test:refuse", refuse); err != nil {
		t.Fatal(err)
	}
	h := Handler{Store: store}

	for name, handler := range map[string]http.Handler{
		"account provider": h.UpdateAccountProvider(1),
		"account":          h.UpdateAccount(1),
	} {
		t.Run(name, func(t *testing.T) {
			rec := &statusRecorder{ResponseRecorder: httptest.NewRecorder()}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(`{"name":"new"}`))
			handler.ServeHTTP(rec, req)
			if want := []int{http.StatusBadRequest}; !slices.Equal(rec.statuses, want) {
				t.Errorf("got statuses %v, want %v", rec.statuses, want)
			}
			if got := rec.Body.String(); got != "refused\n" {
				t.Errorf("got body %q, want %q", got, "refused\n")
			}
		})
	}
}
