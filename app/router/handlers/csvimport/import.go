// Package csvimport holds the HTTP handlers of the CSV import.
package csvimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

type ImportHandler struct {
	DB       *gorm.DB
	CsvStore *csvimport.Store
	FinStore *accounting.Store
}

// inTx runs fn with the accounting store bound to one transaction, so that fn saves everything or nothing. Inside fn, use
// only this store.
func (h *ImportHandler) inTx(ctx context.Context, fn func(ctx context.Context, fin *accounting.Store) error) error {
	return h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// This deletes nothing, but it takes the write lock, so that another request waits. The accounting store reads
		// first when it binds to tx, and in SQLite a transaction that starts with a read cannot write after another
		// connection has committed.
		if err := h.CsvStore.WithTx(tx).DeleteCategoryPatterns(ctx, nil); err != nil {
			return err
		}
		fin, err := h.FinStore.WithTx(tx, nil) // incomes and expenses need no market data
		if err != nil {
			return err
		}
		return fn(ctx, fin)
	})
}

func (h *ImportHandler) ParseCSV() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		//nolint:gosec // G120: body is bounded by http.MaxBytesReader above; gosec taint analysis does not track the r.Body reassignment
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			http.Error(w, "unable to parse multipart form: "+err.Error(), http.StatusBadRequest)
			return
		}

		accountID, err := parseAccountID(r.FormValue("accountId"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "unable to get uploaded file: "+err.Error(), http.StatusBadRequest)
			return
		}
		defer func() { _ = file.Close() }()

		// Look up account to get ImportProfileID
		account, err := h.FinStore.GetAccount(r.Context(), accountID)
		if err != nil {
			http.Error(w, "unable to get account: "+err.Error(), http.StatusNotFound)
			return
		}
		if account.ImportProfileID == 0 {
			http.Error(w, "account has no import profile", http.StatusBadRequest)
			return
		}

		// Look up profile
		profile, err := h.CsvStore.GetProfile(r.Context(), account.ImportProfileID)
		if err != nil {
			http.Error(w, "unable to get import profile: "+err.Error(), http.StatusInternalServerError)
			return
		}

		rules, err := h.loadCategoryRules(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Load existing transactions for duplicate detection
		existing, err := h.loadExistingTransactions(r, accountID)
		if err != nil {
			http.Error(w, "unable to load existing transactions: "+err.Error(), http.StatusInternalServerError)
			return
		}

		// Parse CSV
		rows, err := csvimport.Parse(file, profile, csvimport.NewMatcher(rules), existing)
		if err != nil {
			http.Error(w, "unable to parse CSV: "+err.Error(), http.StatusBadRequest)
			return
		}

		resp := map[string]any{"rows": rows}
		respJSON, err := json.Marshal(resp)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

func parseAccountID(s string) (uint, error) {
	if s == "" {
		return 0, errors.New("accountId is required")
	}
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid accountId: %w", err)
	}
	return uint(id), nil
}

func (h *ImportHandler) loadExistingTransactions(r *http.Request, accountID uint) ([]csvimport.ExistingTx, error) {
	if accountID > uint(math.MaxInt) {
		return nil, fmt.Errorf("accountID %d overflows int", accountID)
	}

	var existing []csvimport.ExistingTx

	// Paginate through all transactions to ensure complete duplicate detection
	for page := 1; ; page++ {
		opts := accounting.ListOpts{
			StartDate: time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC),
			EndDate:   time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC),
			AccountID: []int{int(accountID)},
			Limit:     accounting.MaxSearchResults,
			Page:      page,
		}

		txs, _, err := h.FinStore.ListTransactions(r.Context(), opts)
		if err != nil {
			return nil, err
		}
		if len(txs) == 0 {
			break
		}

		for _, tx := range txs {
			switch item := tx.(type) {
			case accounting.Income:
				existing = append(existing, csvimport.ExistingTx{
					Date:   item.Date.Format("2006-01-02"),
					Amount: item.Amount,
				})
			case accounting.Expense:
				existing = append(existing, csvimport.ExistingTx{
					Date:   item.Date.Format("2006-01-02"),
					Amount: -item.Amount, // CSV parser uses negative for expenses
				})
			case accounting.Transfer:
				// For transfers, include both legs if they match the account
				if item.OriginAccountID == accountID {
					existing = append(existing, csvimport.ExistingTx{
						Date:   item.Date.Format("2006-01-02"),
						Amount: -item.OriginAmount,
					})
				}
				if item.TargetAccountID == accountID {
					existing = append(existing, csvimport.ExistingTx{
						Date:   item.Date.Format("2006-01-02"),
						Amount: item.TargetAmount,
					})
				}
			}
		}
	}
	return existing, nil
}

type submitRequest struct {
	AccountID uint        `json:"accountId"`
	Rows      []submitRow `json:"rows"`
}

type submitRow struct {
	Date        string  `json:"date"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
	Type        string  `json:"type"`
	CategoryID  uint    `json:"categoryId"`
}

func (h *ImportHandler) SubmitImport() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		var req submitRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		if req.AccountID == 0 {
			http.Error(w, "accountId is required", http.StatusBadRequest)
			return
		}

		err := h.storeRows(r.Context(), req)
		if err != nil {
			var valErr accounting.ValidationError
			if errors.As(err, &valErr) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, "error creating transaction: "+err.Error(), http.StatusInternalServerError)
			return
		}

		resp := map[string]int{"created": len(req.Rows)}
		respJSON, err := json.Marshal(resp)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

// storeRows stores all rows, or nothing at all.
func (h *ImportHandler) storeRows(ctx context.Context, req submitRequest) error {
	return h.inTx(ctx, func(ctx context.Context, fin *accounting.Store) error {
		for _, row := range req.Rows {
			tx, err := row.transaction(req.AccountID)
			if err != nil {
				return err
			}
			if _, err := fin.CreateTransaction(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	})
}

// transaction returns the income or expense of a row, or a ValidationError.
func (row submitRow) transaction(accountID uint) (accounting.Transaction, error) {
	date, err := time.Parse("2006-01-02", row.Date)
	if err != nil {
		return nil, accounting.NewValidationErr(fmt.Sprintf("invalid date %q: %s", row.Date, err))
	}
	switch row.Type {
	case "income":
		return accounting.Income{
			Description: row.Description,
			Amount:      row.Amount,
			AccountID:   accountID,
			CategoryID:  row.CategoryID,
			Date:        date,
		}, nil
	case "expense":
		return accounting.Expense{
			Description: row.Description,
			Amount:      math.Abs(row.Amount),
			AccountID:   accountID,
			CategoryID:  row.CategoryID,
			Date:        date,
		}, nil
	default:
		return nil, accounting.NewValidationErr("unsupported transaction type: " + row.Type)
	}
}
