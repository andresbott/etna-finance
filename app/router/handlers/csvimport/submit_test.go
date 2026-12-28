package csvimport

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/marketdata"
)

// importHandler returns a handler with three accounts: 1 has an import profile, 2 has none, and the profile of 3 does not
// exist. Category 1 is for income, and 2 for expenses.
func importHandler(t *testing.T) *ImportHandler {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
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

	profile := csvimport.ImportProfile{
		Name: "p", CsvSeparator: ";", DateColumn: "Date", DateFormat: "02.01.2006", DescriptionColumn: "Text", AmountColumn: "Amount",
	}
	if _, err := imports.CreateProfile(t.Context(), profile); err != nil {
		t.Fatal(err)
	}
	if _, err := finance.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	for _, profileID := range []uint{1, 0, 99} {
		account := accounting.Account{Name: "a", Currency: currency.CHF, Type: accounting.CashAccountType, AccountProviderID: 1, ImportProfileID: profileID}
		if _, err := finance.CreateAccount(t.Context(), account); err != nil {
			t.Fatal(err)
		}
	}
	for _, categoryType := range []accounting.CategoryType{accounting.IncomeCategory, accounting.ExpenseCategory} {
		if _, err := finance.CreateCategory(t.Context(), accounting.CategoryData{Name: "c", Type: categoryType}, 0); err != nil {
			t.Fatal(err)
		}
	}
	return &ImportHandler{DB: db, CsvStore: imports, FinStore: finance}
}

func checkAnswer(t *testing.T, handler http.Handler, req *http.Request, wantStatus int, wantBody string) {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		t.Errorf("got status %d, want %d", rec.Code, wantStatus)
	}
	if got := strings.TrimSuffix(rec.Body.String(), "\n"); got != wantBody {
		t.Errorf("got body  %s\nwant body %s", got, wantBody)
	}
	if contentType := rec.Header().Get("Content-Type"); wantStatus == http.StatusOK && contentType != "application/json" {
		t.Errorf("got content type %q, want application/json", contentType)
	}
}

const noAccount = "none"

// parseRequest returns a request with a form. The account noAccount and an empty csv leave out their field.
func parseRequest(t *testing.T, accountID, csv string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if accountID != noAccount {
		if err := form.WriteField("accountId", accountID); err != nil {
			t.Fatal(err)
		}
	}
	if csv != "" {
		file, err := form.CreateFormFile("file", "import.csv")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, csv); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

func TestParseCSV(t *testing.T) {
	h := importHandler(t)
	if err := h.CsvStore.SetCategoryPatterns(t.Context(), 2, []csvimport.CategoryPattern{{Pattern: "Shop"}}); err != nil {
		t.Fatal(err)
	}
	stored := accounting.Expense{Description: "old", Amount: 12.5, AccountID: 1, Date: time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := h.FinStore.CreateTransaction(t.Context(), stored); err != nil {
		t.Fatal(err)
	}

	const csv = "Date;Text;Amount\n01.02.2025;Shop;-12.5\n02.02.2025;Pay;100\n"
	for _, tc := range []struct {
		name       string
		accountID  string
		csv        string
		wantStatus int
		wantBody   string
	}{
		{
			"a duplicate and a new row", "1", csv, http.StatusOK,
			`{"rows":[{"rowNumber":2,"date":"2025-02-01","description":"Shop","amount":-12.5,"type":"expense","categoryId":2,"isDuplicate":true},` +
				`{"rowNumber":3,"date":"2025-02-02","description":"Pay","amount":100,"type":"income","categoryId":0,"isDuplicate":false}]}`,
		},
		{"no account", noAccount, csv, http.StatusBadRequest, "accountId is required"},
		{"empty account, before the file", "", "", http.StatusBadRequest, "accountId is required"},
		{"bad account, before the file", "x", "", http.StatusBadRequest, `invalid accountId: strconv.ParseUint: parsing "x": invalid syntax`},
		{"negative account", "-1", csv, http.StatusBadRequest, `invalid accountId: strconv.ParseUint: parsing "-1": invalid syntax`},
		{"no file, before the account is read", "99", "", http.StatusBadRequest, "unable to get uploaded file: http: no such file"},
		{"unknown account", "99", csv, http.StatusNotFound, "unable to get account: account not found"},
		{"account without a profile", "2", csv, http.StatusBadRequest, "account has no import profile"},
		{"account with a missing profile", "3", csv, http.StatusInternalServerError, "unable to get import profile: import profile not found"},
		{"wrong columns", "1", "a;b\n1;2\n", http.StatusBadRequest, `unable to parse CSV: required column "Date" not found in headers`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAnswer(t, h.ParseCSV(), parseRequest(t, tc.accountID, tc.csv), tc.wantStatus, tc.wantBody)
		})
	}
	t.Run("no form", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader("x"))
		checkAnswer(t, h.ParseCSV(), req, http.StatusBadRequest, "unable to parse multipart form: request Content-Type isn't multipart/form-data")
	})
	t.Run("request too large", func(t *testing.T) {
		req := parseRequest(t, "1", strings.Repeat("x", 10<<20))
		checkAnswer(t, h.ParseCSV(), req, http.StatusBadRequest, "unable to parse multipart form: http: request body too large")
	})
}

// storedTransactions returns one line per transaction, the newest first.
func storedTransactions(t *testing.T, store *accounting.Store) []string {
	t.Helper()
	opts := accounting.ListOpts{StartDate: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EndDate: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), Limit: 100}
	list, _, err := store.ListTransactions(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tx := range list {
		switch tx := tx.(type) {
		case accounting.Income:
			out = append(out, fmt.Sprintf("%s income %s %g account %d category %d", tx.Date.Format(time.DateOnly), tx.Description, tx.Amount, tx.AccountID, tx.CategoryID))
		case accounting.Expense:
			out = append(out, fmt.Sprintf("%s expense %s %g account %d category %d", tx.Date.Format(time.DateOnly), tx.Description, tx.Amount, tx.AccountID, tx.CategoryID))
		default:
			t.Errorf("unexpected transaction %T", tx)
		}
	}
	return out
}

func TestSubmitImport(t *testing.T) {
	const good = `{"date":"2025-03-01","description":"good","amount":5,"type":"income"}`
	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantBody   string
		want       []string
	}{
		{
			name: "income and expenses",
			body: `{"accountId":2,"rows":[
				{"date":"2025-03-04","description":"a","amount":5.5,"type":"income","categoryId":1},
				{"date":"2025-03-03","description":"b","amount":-6.5,"type":"expense","categoryId":2},
				{"date":"2025-03-02","description":"c","amount":7,"type":"expense"},
				{"date":"2025-03-01","description":"d","amount":-8,"type":"income"}]}`,
			wantStatus: http.StatusOK, wantBody: `{"created":4}`,
			want: []string{
				"2025-03-04 income a 5.5 account 2 category 1",
				"2025-03-03 expense b 6.5 account 2 category 2",
				"2025-03-02 expense c 7 account 2 category 0",
				"2025-03-01 income d -8 account 2 category 0",
			},
		},
		{name: "no rows", body: `{"accountId":2}`, wantStatus: http.StatusOK, wantBody: `{"created":0}`},
		{name: "broken JSON", body: `{`, wantStatus: http.StatusBadRequest, wantBody: "unable to decode json: unexpected EOF"},
		{name: "no account", body: `{"rows":[` + good + `]}`, wantStatus: http.StatusBadRequest, wantBody: "accountId is required"},
		// A bad row leaves out the good rows before it too
		{
			name:       "bad date",
			body:       `{"accountId":2,"rows":[` + good + `,{"date":"01.03.2025","description":"x","amount":5,"type":"income"},` + good + `]}`,
			wantStatus: http.StatusBadRequest,
			wantBody:   `invalid date "01.03.2025": parsing time "01.03.2025" as "2006-01-02": cannot parse "01.03.2025" as "2006"`,
		},
		{
			name:       "bad type",
			body:       `{"accountId":2,"rows":[` + good + `,{"date":"2025-03-01","description":"x","amount":5,"type":"transfer"},` + good + `]}`,
			wantStatus: http.StatusBadRequest, wantBody: "unsupported transaction type: transfer",
		},
		{
			name:       "bad date before a bad type",
			body:       `{"accountId":2,"rows":[{"date":"","description":"x","amount":5,"type":"transfer"}]}`,
			wantStatus: http.StatusBadRequest, wantBody: `invalid date "": parsing time "" as "2006-01-02": cannot parse "" as "2006"`,
		},
		{
			name:       "empty description",
			body:       `{"accountId":2,"rows":[{"date":"2025-03-01","amount":5,"type":"income"}]}`,
			wantStatus: http.StatusBadRequest, wantBody: "description cannot be empty",
		},
		{
			name:       "unknown category",
			body:       `{"accountId":2,"rows":[` + good + `,{"date":"2025-03-01","description":"x","amount":5,"type":"income","categoryId":99}]}`,
			wantStatus: http.StatusInternalServerError, wantBody: "error creating transaction: error creating income: unable to get category: category not found",
		},
		{
			name:       "category of the other type",
			body:       `{"accountId":2,"rows":[` + good + `,{"date":"2025-03-01","description":"x","amount":5,"type":"income","categoryId":2}]}`,
			wantStatus: http.StatusBadRequest, wantBody: "incompatible category type for Income transaction",
		},
		{
			name:       "unknown account",
			body:       `{"accountId":99,"rows":[` + good + `]}`,
			wantStatus: http.StatusInternalServerError, wantBody: "error creating transaction: error creating income: account not found",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := importHandler(t)
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tc.body))
			checkAnswer(t, h.SubmitImport(), req, tc.wantStatus, tc.wantBody)
			if diff := cmp.Diff(tc.want, storedTransactions(t, h.FinStore)); diff != "" {
				t.Errorf("unexpected transactions (-want +got):\n%s", diff)
			}
		})
	}
	t.Run("no body", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
		req.Body = nil
		checkAnswer(t, (&ImportHandler{}).SubmitImport(), req, http.StatusBadRequest, "request had empty body")
	})
}

// While one request saves its rows, the others wait for the write lock instead of failing.
func TestSubmit_Parallel(t *testing.T) {
	h := importHandler(t)
	// The same settings as in app/cmd/server.go
	sqlDB, err := h.DB.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(10)
	if err := h.DB.Exec("PRAGMA journal_mode=WAL").Error; err != nil {
		t.Fatal(err)
	}
	const row = `{"date":"2025-03-01","description":"a","amount":5,"type":"income"}`
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`{"accountId":2,"rows":[`+row+`]}`))
	checkAnswer(t, h.SubmitImport(), req, http.StatusOK, `{"created":1}`)

	const requests, rows = 10, 5
	importBody := `{"accountId":2,"rows":[` + strings.Repeat(row+",", rows-1) + row + `]}`
	const update = `[{"transactionId":1,"transactionType":"income","newCategoryId":1}]`
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			<-start
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(importBody))
			checkAnswer(t, h.SubmitImport(), req, http.StatusOK, fmt.Sprintf(`{"created":%d}`, rows))
		})
		wg.Go(func() {
			<-start
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(update))
			checkAnswer(t, h.CategoryRulesSubmit(), req, http.StatusOK, `{"updated":1}`)
		})
	}
	close(start)
	wg.Wait()

	if got, want := len(storedTransactions(t, h.FinStore)), 1+requests*rows; got != want {
		t.Errorf("got %d transactions, want %d", got, want)
	}
}

func TestCategoryRulesSubmit_AllOrNothing(t *testing.T) {
	const good = `{"transactionId":1,"transactionType":"income","newCategoryId":1}`
	for _, tc := range []struct {
		name       string
		bad        string
		wantStatus int
		wantBody   string
	}{
		{"bad type", `{"transactionId":1,"transactionType":"transfer","newCategoryId":1}`, http.StatusBadRequest, "unsupported transaction type: transfer"},
		{"category of the other type", `{"transactionId":1,"transactionType":"income","newCategoryId":2}`, http.StatusBadRequest, "incompatible category type for transaction"},
		{"unknown transaction", `{"transactionId":99,"transactionType":"income","newCategoryId":1}`, http.StatusInternalServerError, "error updating transaction: transaction entry not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := importHandler(t)
			stored := accounting.Income{Description: "a", Amount: 5, AccountID: 2, Date: time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)}
			if _, err := h.FinStore.CreateTransaction(t.Context(), stored); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(`[`+good+`,`+tc.bad+`]`))
			checkAnswer(t, h.CategoryRulesSubmit(), req, tc.wantStatus, tc.wantBody)
			want := []string{"2025-03-01 income a 5 account 2 category 0"}
			if diff := cmp.Diff(want, storedTransactions(t, h.FinStore)); diff != "" {
				t.Errorf("unexpected transactions (-want +got):\n%s", diff)
			}
		})
	}
}
