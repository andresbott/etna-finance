package finance

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/andresbott/etna/internal/accounting"
)

type incomeExpenseResponse struct {
	Incomes  []incomeExpenseEntry `json:"income"`
	Expenses []incomeExpenseEntry `json:"expenses"`
}
type incomeExpenseEntry struct {
	ID          uint                           `json:"id"`
	ParentID    uint                           `json:"ParentId"`
	Name        string                         `json:"name"`
	Description string                         `json:"description"`
	Icon        string                         `json:"icon"`
	Values      map[string]incomeExpenseValues `json:"values"`
}
type incomeExpenseValues struct {
	Value float64 `json:"amount"`
	Count uint    `json:"count"`
}

func (h *Handler) IncomeExpenseReport() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		endDate, err := parseDateOrDefault(r.URL.Query().Get("endDate"), now)
		if err != nil {
			http.Error(w, fmt.Sprintf("unable to parse end date: %s", err), http.StatusBadRequest)
			return
		}
		startDate, err := parseDateOrDefault(r.URL.Query().Get("startDate"), endDate.AddDate(0, 0, -30))
		if err != nil {
			http.Error(w, fmt.Sprintf("unable to parse start date: %s", err), http.StatusBadRequest)
			return
		}
		// set the endDate time to midnight of the next day
		endDate = endDate.AddDate(0, 0, 1)
		endDate = time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, endDate.Location())

		// get the report
		report, err := h.Store.ReportInOutByCategory(r.Context(), startDate, endDate)
		if err != nil {
			http.Error(w, "unable to list entries: "+err.Error(), http.StatusInternalServerError)
			return
		}

		response := incomeExpenseResponse{
			Incomes:  make([]incomeExpenseEntry, len(report.Income)),
			Expenses: make([]incomeExpenseEntry, len(report.Expenses)),
		}

		for i, income := range report.Income {
			values := make(map[string]incomeExpenseValues)
			for k, v := range income.Values {
				values[k.String()] = incomeExpenseValues{
					Value: v.Value,
					Count: v.Count,
				}
			}
			response.Incomes[i] = incomeExpenseEntry{
				ID:          income.ID,
				ParentID:    income.ParentID,
				Name:        income.Name,
				Description: income.Description,
				Icon:        income.Icon,
				Values:      values,
			}
		}

		for i, expense := range report.Expenses {
			values := make(map[string]incomeExpenseValues)
			for k, v := range expense.Values {
				values[k.String()] = incomeExpenseValues{
					Value: v.Value,
					Count: v.Count,
				}
			}
			response.Expenses[i] = incomeExpenseEntry{
				ID:          expense.ID,
				ParentID:    expense.ParentID,
				Name:        expense.Name,
				Description: expense.Description,
				Icon:        expense.Icon,
				Values:      values,
			}
		}

		respJSON, err := json.Marshal(response)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

func getDateRange(startDateStr, endDateStr string, defaultStart, defaultEnd time.Time) (time.Time, time.Time, error) {
	startDate, err := parseDateOrDefault(startDateStr, defaultStart)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("unable to parse start date: %w", err)
	}

	endDate, err := parseDateOrDefault(endDateStr, defaultEnd)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("unable to parse end date: %w", err)
	}

	return startDate, endDate, nil
}

func parseDateOrDefault(dateStr string, defaultDate time.Time) (time.Time, error) {
	date := defaultDate
	if dateStr != "" {
		var err error
		date, err = time.Parse(time.DateOnly, dateStr)
		if err != nil {
			return time.Time{}, err
		}
	}
	return date, nil
}

type accountBalancesResponse struct {
	Accounts map[uint][]accountBalance `json:"accounts"`
}

type accountBalance struct {
	Date                  time.Time `json:"date"`
	NativeBalance         float64   `json:"nativeBalance"`       // in the account's own currency
	MainCurrencyBalance   float64   `json:"mainCurrencyBalance"` // in the main currency
	HasUnconvertedAmounts bool      `json:"hasUnconvertedAmounts"`
	EntryCount            uint      `json:"entryCount"`
}

func (h *Handler) AccountBalance() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startDate, err := parseDateOrDefault(r.URL.Query().Get("startDate"), time.Time{})
		if err != nil {
			http.Error(w, fmt.Sprintf("unable to parse start date: %s", err), http.StatusBadRequest)
			return
		}
		now := time.Now()
		endDate, err := parseDateOrDefault(r.URL.Query().Get("endDate"), now)
		if err != nil {
			http.Error(w, fmt.Sprintf("unable to parse end date: %s", err), http.StatusBadRequest)
			return
		}

		// calculate the steps
		steps, err := parseSteps(r.URL.Query().Get("steps"))
		if err != nil {
			http.Error(w, "unable to parse query parameter 'steps': "+err.Error(), http.StatusBadRequest)
			return
		}

		accountIDs := r.URL.Query().Get("accountIds")
		ids := strings.Split(accountIDs, ",")

		response := accountBalancesResponse{
			Accounts: map[uint][]accountBalance{},
		}
		for _, accountID := range ids {
			id, err := strconv.ParseUint(accountID, 10, 64)
			if err != nil {
				http.Error(w, "unable to parse query parameter 'accountIds': "+err.Error(), http.StatusBadRequest)
				return
			}

			data, err := h.Store.AccountBalance(r.Context(), uint(id), steps, startDate, endDate)
			if err != nil {
				if errors.Is(err, accounting.ErrAccountNotFound) {
					http.Error(w, fmt.Sprintf("account id not found: %d", id), http.StatusBadRequest)
					return
				}
				http.Error(w, "unable to get account balance: "+err.Error(), http.StatusInternalServerError)
				return
			}
			response.Accounts[uint(id)] = transformAccountBalance(data)
		}

		respJSON, err := json.Marshal(response)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

// parseSteps returns the number of steps of a report, or 0 for an empty text.
func parseSteps(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.Atoi(s)
}

func transformAccountBalance(in []accounting.AccountBalance) []accountBalance {
	out := make([]accountBalance, len(in))
	for i := range in {
		out[i] = accountBalance{
			Date:                  in[i].Date,
			NativeBalance:         in[i].NativeBalance,
			MainCurrencyBalance:   in[i].MainCurrencyBalance,
			HasUnconvertedAmounts: in[i].HasUnconvertedAmounts,
			EntryCount:            in[i].EntryCount,
		}
	}
	return out
}

type monthlyIncomeResponse struct {
	Months []monthlyIncomeEntry `json:"months"`
}

type monthlyIncomeEntry struct {
	Month                 string  `json:"month"` // formatted as 2006-01
	Amount                float64 `json:"amount"`
	HasUnconvertedAmounts bool    `json:"hasUnconvertedAmounts"`
}

// MonthlyIncomeReport returns the income per calendar month of the given accounts.
func (h *Handler) MonthlyIncomeReport() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startDate, endDate, ids, err := parseMonthlyIncomeQuery(r.URL.Query())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		data, err := h.Store.MonthlyIncome(r.Context(), ids, startDate, endDate)
		if err != nil {
			if errors.Is(err, accounting.ErrAccountNotFound) {
				http.Error(w, fmt.Sprintf("account id not found: %d", h.firstMissingAccount(r, ids)), http.StatusBadRequest)
				return
			}
			http.Error(w, "unable to get monthly income: "+err.Error(), http.StatusInternalServerError)
			return
		}

		response := monthlyIncomeResponse{Months: make([]monthlyIncomeEntry, len(data))}
		for i, m := range data {
			response.Months[i] = monthlyIncomeEntry{
				Month:                 m.Month.Format("2006-01"),
				Amount:                m.Amount,
				HasUnconvertedAmounts: m.HasUnconvertedAmounts,
			}
		}
		respJSON, err := json.Marshal(response)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

// firstMissingAccount returns the first id of the list that is no account, the store error does not name it.
func (h *Handler) firstMissingAccount(r *http.Request, ids []uint) uint {
	for _, id := range ids {
		if _, err := h.Store.GetAccount(r.Context(), id); errors.Is(err, accounting.ErrAccountNotFound) {
			return id
		}
	}
	return 0
}

// parseMonthlyIncomeQuery reads the required dates and the optional account ids of the monthly income report.
func parseMonthlyIncomeQuery(query url.Values) (startDate, endDate time.Time, ids []uint, err error) {
	for _, name := range []string{"startDate", "endDate"} {
		if query.Get(name) == "" {
			return startDate, endDate, nil, fmt.Errorf("missing query parameter '%s'", name)
		}
	}
	// time.Parse returns UTC dates, which the store uses to bucket the months
	startDate, err = time.Parse(time.DateOnly, query.Get("startDate"))
	if err != nil {
		return startDate, endDate, nil, fmt.Errorf("unable to parse start date: %w", err)
	}
	endDate, err = time.Parse(time.DateOnly, query.Get("endDate"))
	if err != nil {
		return startDate, endDate, nil, fmt.Errorf("unable to parse end date: %w", err)
	}
	if endDate.Before(startDate) {
		return startDate, endDate, nil, errors.New("end date must be after start date")
	}
	raw := query.Get("accountIds")
	if raw == "" {
		return startDate, endDate, nil, nil
	}
	for part := range strings.SplitSeq(raw, ",") {
		id, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return startDate, endDate, nil, fmt.Errorf("unable to parse query parameter 'accountIds': %w", err)
		}
		ids = append(ids, uint(id))
	}
	return startDate, endDate, ids, nil
}
