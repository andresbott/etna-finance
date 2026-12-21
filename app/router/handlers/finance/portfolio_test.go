package finance

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/text/currency"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/marketdata"
)

// The lots and the trades of portfolioHandler. A sell in February closes the first lot.
const (
	lot1 = `{"id":1,"tradeId":1,"accountId":2,"instrumentId":1,"openDate":"2025-01-10","quantity":0,"originalQty":10,"costPerShare":9.9,"costBasis":0,"status":3,"closedDate":"2025-02-10"}`
	lot2 = `{"id":2,"tradeId":3,"accountId":2,"instrumentId":2,"openDate":"2025-03-10","quantity":4,"originalQty":4,"costPerShare":10,"costBasis":40,"status":1}`
	lot3 = `{"id":3,"tradeId":4,"accountId":3,"instrumentId":1,"openDate":"2025-04-10","quantity":5,"originalQty":5,"costPerShare":20,"costBasis":100,"status":1}`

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
