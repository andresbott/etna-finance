package finance

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// The lots and the trades of portfolioHandler. A sell in February closes the first lot.
const (
	lot1 = `{"id":1,"tradeId":1,"accountId":2,"instrumentId":1,"openDate":"2025-01-10","quantity":0,"originalQty":10,"shortQty":0,"costPerShare":9.9,"costBasis":0,"status":3,"closedDate":"2025-02-10"}`
	lot2 = `{"id":2,"tradeId":3,"accountId":2,"instrumentId":2,"openDate":"2025-03-10","quantity":4,"originalQty":4,"shortQty":0,"costPerShare":10,"costBasis":40,"status":1}`
	lot3 = `{"id":3,"tradeId":4,"accountId":3,"instrumentId":1,"openDate":"2025-04-10","quantity":5,"originalQty":5,"shortQty":0,"costPerShare":20,"costBasis":100,"status":1}`

	trade1 = `{"id":1,"transactionId":1,"accountId":2,"instrumentId":1,"tradeType":1,"quantity":10,"pricePerShare":9.9,"totalAmount":99,"currency":"USD","date":"2025-01-10"}`
	trade2 = `{"id":2,"transactionId":2,"accountId":2,"instrumentId":1,"tradeType":2,"quantity":10,"pricePerShare":12,"totalAmount":120,"currency":"USD","date":"2025-02-10"}`
	trade3 = `{"id":3,"transactionId":3,"accountId":2,"instrumentId":2,"tradeType":1,"quantity":4,"pricePerShare":10,"totalAmount":40,"currency":"USD","date":"2025-03-10"}`
	trade4 = `{"id":4,"transactionId":4,"accountId":3,"instrumentId":1,"tradeType":1,"quantity":5,"pricePerShare":20,"totalAmount":100,"currency":"USD","date":"2025-04-10"}`
)

// portfolioHandler returns a handler with two investment accounts (2 and 3) and two instruments (1 and 2).
func portfolioHandler(t *testing.T) (*Handler, *gorm.DB) {
	t.Helper()
	h, db := newTestHandler(t)
	if _, err := h.Store.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	for _, accountType := range []accounting.AccountType{accounting.CashAccountType, accounting.InvestmentAccountType, accounting.InvestmentAccountType} {
		account := accounting.Account{Name: "a", Currency: currency.USD, Type: accountType, AccountProviderID: 1}
		if _, err := h.Store.CreateAccount(t.Context(), account); err != nil {
			t.Fatal(err)
		}
	}
	for _, symbol := range []string{"AAA", "BBB"} {
		instrument := marketdata.Instrument{Symbol: symbol, Name: symbol, Currency: currency.USD}
		if _, err := h.InstrumentStore.CreateInstrument(t.Context(), instrument); err != nil {
			t.Fatal(err)
		}
	}
	for _, tx := range []accounting.Transaction{
		accounting.StockBuy{Description: "b1", Date: getTime("2025-01-10 00:00:00"), InvestmentAccountID: 2, CashAccountID: 1, InstrumentID: 1, Quantity: 10, TotalAmount: 100, StockAmount: 99},
		accounting.StockSell{Description: "s1", Date: getTime("2025-02-10 00:00:00"), InvestmentAccountID: 2, CashAccountID: 1, InstrumentID: 1, Quantity: 10, TotalAmount: 120},
		accounting.StockBuy{Description: "b2", Date: getTime("2025-03-10 00:00:00"), InvestmentAccountID: 2, CashAccountID: 1, InstrumentID: 2, Quantity: 4, TotalAmount: 40, StockAmount: 40},
		accounting.StockBuy{Description: "b3", Date: getTime("2025-04-10 00:00:00"), InvestmentAccountID: 3, CashAccountID: 1, InstrumentID: 1, Quantity: 5, TotalAmount: 100, StockAmount: 100},
	} {
		if _, err := h.Store.CreateTransaction(t.Context(), tx); err != nil {
			t.Fatal(err)
		}
	}
	return h, db
}

type queryCase struct {
	query      string
	wantStatus int // 0 means 200
	want       string
}

// idQueryCases returns the bad values of the two ID filters, which the lots and the trades have in common.
func idQueryCases() []queryCase {
	const badAccount, badInstrument = "invalid accountId", "invalid instrumentId"
	return []queryCase{
		{"?accountId=x", http.StatusBadRequest, badAccount},
		{"?accountId=-1", http.StatusBadRequest, badAccount},
		{"?accountId=1.5", http.StatusBadRequest, badAccount},
		{"?accountId=99999999999999999999", http.StatusBadRequest, badAccount},
		{"?instrumentId=x", http.StatusBadRequest, badInstrument},
		{"?instrumentId=-1", http.StatusBadRequest, badInstrument},
		{"?instrumentId=x&accountId=x", http.StatusBadRequest, badAccount},
	}
}

func checkQueries(t *testing.T, handler http.Handler, cases []queryCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			if tc.wantStatus == 0 {
				tc.wantStatus = http.StatusOK
			}
			checkAnswer(t, handler, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/"+tc.query, nil), tc.wantStatus, tc.want)
		})
	}
}

func TestListLots(t *testing.T) {
	h, db := portfolioHandler(t)
	const badDate = "invalid beforeDate"
	checkQueries(t, h.ListLots(), append(idQueryCases(), []queryCase{
		{"", 0, `{"items":[` + lot1 + `,` + lot2 + `,` + lot3 + `]}`},
		{"?accountId=&instrumentId=&beforeDate=", 0, `{"items":[` + lot1 + `,` + lot2 + `,` + lot3 + `]}`},
		{"?accountId=0&instrumentId=0", 0, `{"items":[` + lot1 + `,` + lot2 + `,` + lot3 + `]}`},
		{"?accountId=2", 0, `{"items":[` + lot1 + `,` + lot2 + `]}`},
		{"?accountId=3", 0, `{"items":[` + lot3 + `]}`},
		{"?accountId=1", 0, `{"items":[]}`},
		{"?instrumentId=1", 0, `{"items":[` + lot1 + `,` + lot3 + `]}`},
		{"?instrumentId=2", 0, `{"items":[` + lot2 + `]}`},
		{"?accountId=2&instrumentId=1", 0, `{"items":[` + lot1 + `]}`},
		{"?beforeDate=2025-03-10", 0, `{"items":[` + lot1 + `,` + lot2 + `]}`},
		{"?beforeDate=2025-03-09", 0, `{"items":[` + lot1 + `]}`},
		{"?beforeDate=x", http.StatusBadRequest, badDate},
		{"?beforeDate=%202025-03-10", http.StatusBadRequest, badDate},
		{"?beforeDate=x&instrumentId=x", http.StatusBadRequest, "invalid instrumentId"},
	}...))

	closeDB(t, db)
	checkQueries(t, h.ListLots(), []queryCase{{"", http.StatusInternalServerError, "error listing lots: sql: database is closed"}})
}

func TestListPortfolioTrades(t *testing.T) {
	h, db := portfolioHandler(t)
	checkQueries(t, h.ListPortfolioTrades(), append(idQueryCases(), []queryCase{
		{"", 0, `{"items":[` + trade1 + `,` + trade2 + `,` + trade3 + `,` + trade4 + `]}`},
		{"?accountId=&instrumentId=&startDate=&endDate=", 0, `{"items":[` + trade1 + `,` + trade2 + `,` + trade3 + `,` + trade4 + `]}`},
		{"?accountId=3", 0, `{"items":[` + trade4 + `]}`},
		{"?accountId=1", 0, `{"items":[]}`},
		{"?instrumentId=2", 0, `{"items":[` + trade3 + `]}`},
		{"?accountId=2&instrumentId=1", 0, `{"items":[` + trade1 + `,` + trade2 + `]}`},
		{"?startDate=2025-02-10", 0, `{"items":[` + trade2 + `,` + trade3 + `,` + trade4 + `]}`},
		{"?endDate=2025-02-10", 0, `{"items":[` + trade1 + `,` + trade2 + `]}`},
		{"?startDate=%202025-02-10&endDate=2025-03-10%20", 0, `{"items":[` + trade2 + `,` + trade3 + `]}`},
		{"?startDate=x", http.StatusBadRequest, "invalid startDate"},
		{"?endDate=x", http.StatusBadRequest, "invalid endDate"},
		{"?endDate=x&startDate=x", http.StatusBadRequest, "invalid startDate"},
		{"?startDate=x&instrumentId=x", http.StatusBadRequest, "invalid instrumentId"},
	}...))

	closeDB(t, db)
	checkQueries(t, h.ListPortfolioTrades(), []queryCase{{"", http.StatusInternalServerError, "error listing trades: sql: database is closed"}})
}

// A split of the instrument changes the shares of the lots before it: today by default, or on the asOf date.
func TestListLots_AsOf(t *testing.T) {
	h, _ := portfolioHandler(t)
	split := marketdata.Split{InstrumentID: 1, Date: getTime("2025-02-01 00:00:00"), From: 1, To: 2}
	if _, err := h.InstrumentStore.CreateSplit(t.Context(), split); err != nil {
		t.Fatal(err)
	}
	lot1Split := `{"id":1,"tradeId":1,"accountId":2,"instrumentId":1,"openDate":"2025-01-10","quantity":0,"originalQty":20,"shortQty":0,"costPerShare":4.95,"costBasis":0,"status":3,"closedDate":"2025-02-10"}`
	checkQueries(t, h.ListLots(), []queryCase{
		{"?accountId=2&instrumentId=1", 0, `{"items":[` + lot1Split + `]}`},
		{"?accountId=2&instrumentId=1&asOf=2025-03-01", 0, `{"items":[` + lot1Split + `]}`},
		{"?accountId=2&instrumentId=1&asOf=2025-01-20", 0, `{"items":[` + lot1 + `]}`},
		{"?accountId=2&instrumentId=1&asOf=x", http.StatusBadRequest, "invalid asOf"},
	})
}

// body returns the answer of a handler, which must be 200.
func body(t *testing.T, handler http.Handler, req *http.Request) string {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d %s, want 200", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func detailRequest(t *testing.T, accountID, instrumentID string) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	return mux.SetURLVars(req, map[string]string{"accountId": accountID, "instrumentId": instrumentID})
}

// The position detail has its lots in today's shares, like the position: a 1 → 2 split after the buy doubles them.
func TestGetPositionDetail_LotsInTodaysShares(t *testing.T) {
	h, _ := portfolioHandler(t)
	split := marketdata.Split{InstrumentID: 1, Date: getTime("2025-05-01 00:00:00"), From: 1, To: 2}
	if _, err := h.InstrumentStore.CreateSplit(t.Context(), split); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.RecomputeSplitUnits(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	got := body(t, h.GetPositionDetail(), detailRequest(t, "3", "1"))
	wantPosition := `"position":{"id":4,"accountId":3,"instrumentId":1,"quantity":10,"costBasis":100,"avgCost":10,"shortAfterSplit":false}`
	wantLot := `"lots":[{"id":3,"tradeId":4,"accountId":3,"instrumentId":1,"openDate":"2025-04-10","quantity":10,"originalQty":10,"shortQty":0,"costPerShare":10,"costBasis":100,"status":1}]`
	if !strings.Contains(got, wantPosition) || !strings.Contains(got, wantLot) {
		t.Errorf("got %s\nwant %s and %s", got, wantPosition, wantLot)
	}
}

// A sell of 50 shares after a 1 → 10 split that is then deleted takes more than the 5 shares of the lot: the position,
// the position detail, the lot and the sell all show it.
func TestShortAfterSplitFields(t *testing.T) {
	h, _ := portfolioHandler(t)
	ctx := t.Context()
	splitID, err := h.InstrumentStore.CreateSplit(ctx, marketdata.Split{InstrumentID: 1, Date: getTime("2025-05-01 00:00:00"), From: 1, To: 10})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Store.RecomputeSplitUnits(ctx, 1); err != nil {
		t.Fatal(err)
	}
	sell := accounting.StockSell{Description: "s2", Date: getTime("2025-05-10 00:00:00"), InvestmentAccountID: 3, CashAccountID: 1, InstrumentID: 1, Quantity: 50, TotalAmount: 500}
	sellID, err := h.Store.CreateTransaction(ctx, sell)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.InstrumentStore.DeleteSplit(ctx, splitID); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.RecomputeSplitUnits(ctx, 1); err != nil {
		t.Fatal(err)
	}

	req := func() *http.Request { return httptest.NewRequestWithContext(ctx, http.MethodGet, "/?accountId=3", nil) }
	const flag = `"shortAfterSplit":true`
	if got := body(t, h.ListPositions(), req()); !strings.Contains(got, `"accountId":3,"instrumentId":1,"quantity":0,"costBasis":0,"avgCost":0,`+flag) {
		t.Errorf("position list: got %s", got)
	}
	got := body(t, h.GetPositionDetail(), detailRequest(t, "3", "1"))
	if !strings.Contains(got, `"avgCost":0,`+flag+`}`) {
		t.Errorf("position detail: got %s", got)
	}
	if got := body(t, h.ListLots(), req()); !strings.Contains(got, `"shortQty":45`) {
		t.Errorf("lots: got %s", got)
	}
	if got := body(t, h.GetTx(sellID), req()); !strings.Contains(got, flag) {
		t.Errorf("sell: got %s", got)
	}
	listReq := httptest.NewRequestWithContext(ctx, http.MethodGet, "/?startDate=2025-05-10&endDate=2025-05-10&types=stocksell", nil)
	if got := body(t, h.ListTx(), listReq); !strings.Contains(got, fmt.Sprintf(`"id":%d,`, sellID)) || !strings.Contains(got, flag) {
		t.Errorf("transaction list: got %s", got)
	}
}
