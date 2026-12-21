package finance

import (
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestFinanceHandler_IncomeExpenseReport(t *testing.T) {
	tcs := []struct {
		name       string
		userID     string
		query      string
		expectErr  string
		expectCode int
	}{
		{
			name:       "successful request with date range",
			userID:     tenant1,
			query:      "?startDate=2025-01-01&endDate=2025-12-31",
			expectCode: http.StatusOK,
		},
		// { // not testable
		//	name:       "successful request with default date range",
		//	userId:     tenant1,
		//	query:      "",
		//	expectCode: http.StatusOK,
		// },
		{
			name:       "successful request with only end date",
			userID:     tenant1,
			query:      "?endDate=2025-01-31",
			expectCode: http.StatusOK,
		},
		{
			name:       "successful request with only start date",
			userID:     tenant1,
			query:      "?startDate=2025-01-01",
			expectCode: http.StatusOK,
		},
		{
			name:       "invalid start date format",
			userID:     tenant1,
			query:      "?startDate=invalid&end_date=2025-12-31",
			expectErr:  "unable to parse start date: parsing time \"invalid\" as \"2006-01-02\": cannot parse \"invalid\" as \"2006\"",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "invalid end date format",
			userID:     tenant1,
			query:      "?startDate=2025-01-01&endDate=invalid",
			expectErr:  "unable to parse end date: parsing time \"invalid\" as \"2006-01-02\": cannot parse \"invalid\" as \"2006\"",
			expectCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/report"+tc.query, nil)
			handler := h.IncomeExpenseReport()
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

				var response incomeExpenseResponse
				err := json.NewDecoder(recorder.Body).Decode(&response)
				if err != nil {
					t.Fatal(err)
				}

				if !hasData(response) {
					t.Errorf("report did not contain any data or category icons")
				}
			}
		})
	}
}

func hasData(report incomeExpenseResponse) bool {
	hasValues := false
	hasIcons := false

	// Check incomes
	for _, income := range report.Incomes {
		if income.Icon != "" {
			hasIcons = true
		}
		for _, val := range income.Values {
			if val.Value != 0 {
				hasValues = true
			}
		}
	}

	// Check expenses
	for _, expense := range report.Expenses {
		if expense.Icon != "" {
			hasIcons = true
		}
		for _, val := range expense.Values {
			if val.Value != 0 {
				hasValues = true
			}
		}
	}

	return hasValues && hasIcons
}

func TestFinanceHandler_AccountBalance(t *testing.T) {
	tcs := []struct {
		name       string
		userID     string
		query      string
		expectErr  string
		expectCode int
		wantValue  map[uint][]float64
	}{
		{
			name:       "successful request with one account",
			userID:     tenant1,
			query:      "?accountIds=1",
			expectCode: http.StatusOK,
			wantValue: map[uint][]float64{
				1: {-80},
			},
		},
		{
			name:       "successful request with two accounts",
			userID:     tenant1,
			query:      "?accountIds=1,2",
			expectCode: http.StatusOK,
			wantValue: map[uint][]float64{
				1: {-80},
				2: {-26},
			},
		},
		{
			name:       "successful request with accounts and steps",
			userID:     tenant1,
			query:      "?accountIds=1,2&steps=3",
			expectCode: http.StatusOK,
			wantValue: map[uint][]float64{
				1: {-79, -79, -80},
				2: {-26, -26, -26},
			},
		},
		{
			name:       "successful request with accounts and steps and end date",
			userID:     tenant1,
			query:      "?accountIds=1,2&steps=5&endDate=2025-01-15",
			expectCode: http.StatusOK,
			wantValue: map[uint][]float64{
				1: {-39, -49, -59, -69, -79},
				2: {-26, -26, -26, -26, -26},
			},
		},

		{
			name:       "successful request with accounts and dates",
			userID:     tenant1,
			query:      "?accountIds=1,2&steps=3&endDate=2025-01-15&startDate=2025-01-03",
			expectCode: http.StatusOK,
			wantValue: map[uint][]float64{
				1: {-3, -29, -79},
				2: {-3, -16, -26},
			},
		},
		{
			name:       "empty steps",
			query:      "?accountIds=1&steps=&endDate=2025-01-15",
			expectCode: http.StatusOK,
			wantValue:  map[uint][]float64{1: {-79}},
		},
		{
			name:       "steps that are no number",
			query:      "?accountIds=1&steps=x",
			expectErr:  `unable to parse query parameter 'steps': strconv.Atoi: parsing "x": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "steps with a unit",
			query:      "?accountIds=1&steps=2x",
			expectErr:  `unable to parse query parameter 'steps': strconv.Atoi: parsing "2x": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad steps before a bad account",
			query:      "?accountIds=x&steps=x",
			expectErr:  `unable to parse query parameter 'steps': strconv.Atoi: parsing "x": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad end date before bad steps",
			query:      "?steps=x&endDate=x",
			expectErr:  `unable to parse end date: parsing time "x" as "2006-01-02": cannot parse "x" as "2006"`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad start date before a bad end date",
			query:      "?startDate=x&endDate=y",
			expectErr:  `unable to parse start date: parsing time "x" as "2006-01-02": cannot parse "x" as "2006"`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "no account",
			query:      "",
			expectErr:  `unable to parse query parameter 'accountIds': strconv.ParseUint: parsing "": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad account after a good one",
			query:      "?accountIds=1,x",
			expectErr:  `unable to parse query parameter 'accountIds': strconv.ParseUint: parsing "x": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "unknown account",
			query:      "?accountIds=1,99",
			expectErr:  "account id not found: 99",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "end date before the start date",
			query:      "?accountIds=1&startDate=2025-01-02&endDate=2025-01-01",
			expectErr:  "unable to get account balance: end date must be after start date",
			expectCode: http.StatusInternalServerError,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/report"+tc.query, nil)
			handler := h.AccountBalance()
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

				var response accountBalancesResponse
				err := json.NewDecoder(recorder.Body).Decode(&response)
				if err != nil {
					t.Fatal(err)
				}

				// verify all values given in the want
				for key, values := range tc.wantValue {
					gotVals := make([]float64, len(response.Accounts[key]))
					for i, val := range response.Accounts[key] {
						gotVals[i] = val.NativeBalance
					}
					if diff := cmp.Diff(values, gotVals); diff != "" {
						t.Errorf("unexpected value for account id %d (+want -got):\n%s", key, diff)
					}
				}
			}
		})
	}
}

// TestFinanceHandler_AccountBalanceKeys locks the field names the frontend reads: every balance point says
// which currency each value is in, so callers cannot mix the account currency with the main currency.
func TestFinanceHandler_AccountBalanceKeys(t *testing.T) {
	h, end := SampleHandler(t)
	defer end()

	recorder := httptest.NewRecorder()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/report?accountIds=1", nil)
	h.AccountBalance().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("handler returned wrong status code: got %v want %v, body: %s", recorder.Code, http.StatusOK, recorder.Body)
	}

	var response struct {
		Accounts map[string][]map[string]any `json:"accounts"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	points := response.Accounts["1"]
	if len(points) != 1 {
		t.Fatalf("expected 1 balance point, got %d", len(points))
	}

	want := []string{"date", "entryCount", "hasUnconvertedAmounts", "mainCurrencyBalance", "nativeBalance"}
	if diff := cmp.Diff(want, slices.Sorted(maps.Keys(points[0]))); diff != "" {
		t.Errorf("unexpected response keys (-want +got):\n%s", diff)
	}
}

func TestMonthlyIncomeReport(t *testing.T) {
	type month struct {
		Month  string
		Amount float64
	}
	tcs := []struct {
		name       string
		query      string
		expectErr  string
		expectCode int
		wantMonths []month
	}{
		{
			name:       "two months",
			query:      "?accountIds=1&startDate=2025-01-01&endDate=2025-02-28",
			expectCode: http.StatusOK,
			wantMonths: []month{{"2025-01", 10}, {"2025-02", 0}},
		},
		{
			name:       "no accounts returns zero filled months",
			query:      "?startDate=2025-01-01&endDate=2025-02-28",
			expectCode: http.StatusOK,
			wantMonths: []month{{"2025-01", 0}, {"2025-02", 0}},
		},
		{
			name:       "missing startDate",
			query:      "?accountIds=1&endDate=2025-02-28",
			expectErr:  "missing query parameter 'startDate'",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "missing endDate",
			query:      "?accountIds=1&startDate=2025-01-01",
			expectErr:  "missing query parameter 'endDate'",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad startDate",
			query:      "?accountIds=1&startDate=x&endDate=2025-02-28",
			expectErr:  `unable to parse start date: parsing time "x" as "2006-01-02": cannot parse "x" as "2006"`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "reversed range",
			query:      "?accountIds=1&startDate=2025-02-01&endDate=2025-01-01",
			expectErr:  "end date must be after start date",
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "bad accountIds",
			query:      "?accountIds=1,x&startDate=2025-01-01&endDate=2025-02-28",
			expectErr:  `unable to parse query parameter 'accountIds': strconv.ParseUint: parsing "x": invalid syntax`,
			expectCode: http.StatusBadRequest,
		},
		{
			name:       "unknown account",
			query:      "?accountIds=1,99&startDate=2025-01-01&endDate=2025-02-28",
			expectErr:  "account id not found: 99",
			expectCode: http.StatusBadRequest,
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			h, end := SampleHandler(t)
			defer end()

			recorder := httptest.NewRecorder()
			req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "/api/report"+tc.query, nil)
			h.MonthlyIncomeReport().ServeHTTP(recorder, req)

			if recorder.Code != tc.expectCode {
				t.Fatalf("wrong status code: got %v want %v, body: %s", recorder.Code, tc.expectCode, recorder.Body)
			}
			if tc.expectErr != "" {
				got := strings.TrimSuffix(recorder.Body.String(), "\n")
				if got != tc.expectErr {
					t.Errorf("unexpected error message: got %q want %q", got, tc.expectErr)
				}
				return
			}

			body := recorder.Body.Bytes()
			var response struct {
				Months []struct {
					Month                 string  `json:"month"`
					Amount                float64 `json:"amount"`
					HasUnconvertedAmounts bool    `json:"hasUnconvertedAmounts"`
				} `json:"months"`
			}
			if err := json.Unmarshal(body, &response); err != nil {
				t.Fatal(err)
			}
			// The flag must be on the wire for every month, also when it is false
			var raw struct {
				Months []map[string]any `json:"months"`
			}
			if err := json.Unmarshal(body, &raw); err != nil {
				t.Fatal(err)
			}
			for _, m := range raw.Months {
				if v, ok := m["hasUnconvertedAmounts"]; !ok || v != false {
					t.Errorf("hasUnconvertedAmounts: got %v (present %v), want false", v, ok)
				}
			}
			got := make([]month, len(response.Months))
			for i, m := range response.Months {
				got[i] = month{m.Month, m.Amount}
			}
			if diff := cmp.Diff(tc.wantMonths, got); diff != "" {
				t.Errorf("unexpected months (-want +got):\n%s", diff)
			}
		})
	}
}
