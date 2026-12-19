package finance

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/accounting"
)

func TestFinanceHandler_CreateTx(t *testing.T) {
	tcs := []struct {
		name       string
		userId     string
		payload    io.Reader
		expectErr  string
		expectCode int
	}{
		{
			name:       "successful request",
			userId:     tenant1,
			payload:    bytes.NewBuffer([]byte(`{"description":"Salary", "Amount":1000.0, "date":"2024-01-01T00:00:00Z", "type":"income", "AccountId":1, "categoryId":0}`)),
			expectCode: http.StatusOK,
		},
		{
			name:       "empty payload",
			userId:     tenant1,
			payload:    nil,
			expectErr:  "request had empty body",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "malformed payload",
			userId:     tenant1,
			payload:    bytes.NewBuffer([]byte(`{"description":"Salary"`)),
			expectErr:  "unable to decode json: unexpected EOF",
			expectCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "/api/entries", tc.payload)
			handler := h.CreateTx()
			handler.ServeHTTP(recorder, req)

			if tc.expectErr != "" {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
				}
				respText, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(string(respText), "\n")
				if got != tc.expectErr {
					t.Errorf("unexpected error message: got \"%s\" want \"%v\"", got, tc.expectErr)
				}
			} else {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
					t.Errorf("response body: %s", recorder.Body)
					return
				}

				entry := transactionPayload{}
				err := json.NewDecoder(recorder.Body).Decode(&entry)
				if err != nil {
					t.Fatal(err)
				}
				if entry.Id == 0 {
					t.Error("returned entry id is empty")
				}
				_, err = h.Store.GetTransaction(t.Context(), entry.Id)
				if err != nil {
					t.Errorf("unexpected error in transaction store: %v", err)
				}
			}
		})
	}
}

func TestFinanceHandler_UpdateTx(t *testing.T) {
	tcs := []struct {
		name       string
		userId     string
		entryId    uint
		payload    io.Reader
		expectErr  string
		expectCode int
	}{
		{
			name:       "successful request",
			userId:     tenant1,
			entryId:    1,
			payload:    bytes.NewBuffer([]byte(`{"description":"Updated Salary", "amount":2000.5}`)),
			expectCode: http.StatusOK,
		},
		{
			name:       "empty payload",
			userId:     tenant1,
			entryId:    1,
			payload:    nil,
			expectErr:  "request had empty body",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "malformed payload",
			userId:     tenant1,
			entryId:    1,
			payload:    bytes.NewBuffer([]byte(`{"description":"Updated Salary"`)),
			expectErr:  "unable to decode json: unexpected EOF",
			expectCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodPut, "/api/entries/"+strconv.FormatUint(uint64(tc.entryId), 10), tc.payload)
			handler := h.UpdateTx(tc.entryId)
			handler.ServeHTTP(recorder, req)

			if tc.expectErr != "" {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
				}
				respText, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(string(respText), "\n")
				if got != tc.expectErr {
					t.Errorf("unexpected error message: got \"%s\" want \"%v\"", got, tc.expectErr)
				}
			} else {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
					t.Errorf("response body: %s", recorder.Body)
					return
				}
			}
		})
	}
}

func TestFinanceHandler_DeleteTx(t *testing.T) {
	tcs := []struct {
		name       string
		userId     string
		entryId    uint
		expectErr  string
		expectCode int
	}{
		{
			name:       "successful request",
			userId:     tenant1,
			entryId:    1,
			expectCode: http.StatusOK,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/entries/"+strconv.FormatUint(uint64(tc.entryId), 10), nil)
			handler := h.DeleteTx(tc.entryId)
			handler.ServeHTTP(recorder, req)

			if tc.expectErr != "" {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
				}
				respText, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(string(respText), "\n")
				if got != tc.expectErr {
					t.Errorf("unexpected error message: got \"%s\" want \"%v\"", got, tc.expectErr)
				}
			} else {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
					t.Errorf("response body: %s", recorder.Body)
					return
				}
			}
		})
	}
}

func TestFinanceHandler_ListTx(t *testing.T) {
	tcs := []struct {
		name             string
		userId           string
		query            string
		expectErr        string
		expectCode       int
		expectItemsCount int
	}{
		{
			name:             "successful request with date range",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05",
			expectCode:       http.StatusOK,
			expectItemsCount: 5,
		},
		{
			name:             "successful request with default date range",
			userId:           tenant1,
			query:            "",
			expectCode:       http.StatusOK,
			expectItemsCount: 1,
		},
		{
			name:             "successful request with only start date",
			userId:           tenant1,
			query:            "?startDate=2025-01-16",
			expectCode:       http.StatusOK,
			expectItemsCount: 5,
		},
		{
			name:             "successful request with only end date",
			userId:           tenant1,
			query:            "?endDate=3026-01-03", // intentionally sing a date in the fare future
			expectCode:       http.StatusOK,
			expectItemsCount: 1,
		},
		{
			name:       "invalid start date format",
			userId:     tenant1,
			query:      "?startDate=invalid&endDate=2024-12-31",
			expectErr:  "unable to parse start date: parsing time \"invalid\" as \"2006-01-02\": cannot parse \"invalid\" as \"2006\"",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "invalid end date format",
			userId:     tenant1,
			query:      "?startDate=2024-01-01&endDate=invalid",
			expectErr:  "unable to parse end date: parsing time \"invalid\" as \"2006-01-02\": cannot parse \"invalid\" as \"2006\"",
			expectCode: http.StatusBadRequest,
		},
		{
			name:             "successful request with single accountId",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&accountIds=1",
			expectCode:       http.StatusOK,
			expectItemsCount: 3,
		},
		{
			name:             "successful request with multiple accountIds",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&accountIds=1,2",
			expectCode:       http.StatusOK,
			expectItemsCount: 5,
		},
		{
			name:             "filter by types expense",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&types=expense",
			expectCode:       http.StatusOK,
			expectItemsCount: 5,
		},
		{
			name:             "filter by types income",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-31&types=income",
			expectCode:       http.StatusOK,
			expectItemsCount: 1,
		},
		{
			name:             "filter by types investment group",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&types=investment",
			expectCode:       http.StatusOK,
			expectItemsCount: 0,
		},
		{
			name:             "filter by search text",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&search=e1",
			expectCode:       http.StatusOK,
			expectItemsCount: 1,
		},
		{
			name:             "filter by hasAttachment",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&hasAttachment=true",
			expectCode:       http.StatusOK,
			expectItemsCount: 0,
		},
		{
			name:             "search too long truncated to 100",
			userId:           tenant1,
			query:            "?startDate=2025-01-01&endDate=2025-01-05&search=" + strings.Repeat("a", 150),
			expectCode:       http.StatusOK,
			expectItemsCount: 0,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/entries"+tc.query, nil)
			handler := h.ListTx()
			handler.ServeHTTP(recorder, req)

			if tc.expectErr != "" {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
				}
				respText, err := io.ReadAll(recorder.Body)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(string(respText), "\n")
				if got != tc.expectErr {
					t.Errorf("unexpected error message: got \"%s\" want \"%v\"", got, tc.expectErr)
				}
			} else {
				if status := recorder.Code; status != tc.expectCode {
					t.Errorf("handler returned wrong status code: got %v want %v", status, tc.expectCode)
					t.Errorf("response body: %s", recorder.Body)
					return
				}

				var response listEntriesResponse
				err := json.NewDecoder(recorder.Body).Decode(&response)
				if err != nil {
					t.Fatal(err)
				}
				if len(response.Items) != tc.expectItemsCount {
					t.Errorf("unexpected items count: got %d, want %d", len(response.Items), tc.expectItemsCount)
				}
			}
		})
	}
}

func TestExpandTypeGroups(t *testing.T) {
	tcs := []struct {
		name  string
		input []string
		want  []accounting.TxType
	}{
		{"single type", []string{"income"}, []accounting.TxType{accounting.IncomeTransaction}},
		{"investment expands to 5", []string{"investment"}, []accounting.TxType{
			accounting.StockBuyTransaction, accounting.StockSellTransaction,
			accounting.StockGrantTransaction, accounting.StockTransferTransaction,
			accounting.StockVestTransaction, accounting.StockForfeitTransaction,
		}},
		{"mixed groups", []string{"income", "investment"}, []accounting.TxType{
			accounting.IncomeTransaction,
			accounting.StockBuyTransaction, accounting.StockSellTransaction,
			accounting.StockGrantTransaction, accounting.StockTransferTransaction,
			accounting.StockVestTransaction, accounting.StockForfeitTransaction,
		}},
		{"unknown ignored", []string{"bogus"}, nil},
		{"empty input", []string{}, nil},
		{"case insensitive", []string{"INCOME", "Investment"}, []accounting.TxType{
			accounting.IncomeTransaction,
			accounting.StockBuyTransaction, accounting.StockSellTransaction,
			accounting.StockGrantTransaction, accounting.StockTransferTransaction,
			accounting.StockVestTransaction, accounting.StockForfeitTransaction,
		}},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			got := expandTypeGroups(tc.input)
			if diff := cmp.Diff(got, tc.want); diff != "" {
				t.Errorf("unexpected result (-got +want):\n%s", diff)
			}
		})
	}
}
