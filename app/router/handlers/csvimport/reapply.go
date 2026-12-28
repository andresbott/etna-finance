package csvimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
)

// ReapplyRow represents a single transaction row in the reapply preview response.
type ReapplyRow struct {
	TransactionID       uint    `json:"transactionId"`
	TransactionType     string  `json:"transactionType"`
	Description         string  `json:"description"`
	Date                string  `json:"date"`
	Amount              float64 `json:"amount"`
	AccountID           uint    `json:"accountId"`
	AccountName         string  `json:"accountName"`
	CurrentCategoryID   uint    `json:"currentCategoryId"`
	CurrentCategoryName string  `json:"currentCategoryName"`
	NewCategoryID       uint    `json:"newCategoryId"`
	NewCategoryName     string  `json:"newCategoryName"`
	Changed             bool    `json:"changed"`
	Conflict            string  `json:"conflict,omitempty"` // why the rules cannot settle the category, for the user
}

type categoryRulesPreviewRequest struct {
	AdhocRule  *adhocRuleInput `json:"adhocRule"`
	CategoryID uint            `json:"categoryId"` // keeps only the transactions that match this category, 0 keeps all
}

type adhocRuleInput struct {
	CategoryID uint   `json:"categoryId"`
	Pattern    string `json:"pattern"`
	IsRegex    bool   `json:"isRegex"`
}

// rule checks the input and returns the rule of its category with only the ad-hoc pattern.
func (in adhocRuleInput) rule(categories []csvimport.CategoryRule) (csvimport.CategoryRule, error) {
	if in.CategoryID == 0 {
		return csvimport.CategoryRule{}, errors.New("adhocRule.categoryId must be non-zero")
	}
	if in.Pattern == "" {
		return csvimport.CategoryRule{}, errors.New("adhocRule.pattern must not be empty")
	}
	if in.IsRegex {
		if _, err := regexp.Compile(in.Pattern); err != nil {
			return csvimport.CategoryRule{}, fmt.Errorf("adhocRule.pattern is not a valid regex: %w", err)
		}
	}
	for _, rule := range categories {
		if rule.CategoryID == in.CategoryID {
			rule.Patterns = []csvimport.CategoryPattern{{Pattern: in.Pattern, IsRegex: in.IsRegex}}
			return rule, nil
		}
	}
	return csvimport.CategoryRule{}, errors.New("adhocRule.categoryId does not exist")
}

// rulesPreview finds the transactions that the category rules change or cannot settle.
type rulesPreview struct {
	matcher    *csvimport.Matcher
	only       *csvimport.Matcher // when set, the preview leaves out the transactions without a match here
	accounts   map[uint]accounting.Account
	categories map[uint]string // the paths by ID, such as "Food / Other"
}

// newRulesPreview loads what a preview needs, for the ad-hoc rule or for all stored patterns. With an error it returns the
// HTTP status for it.
func (h *ImportHandler) newRulesPreview(ctx context.Context, req categoryRulesPreviewRequest) (rulesPreview, int, error) {
	rules, err := h.loadCategoryRules(ctx)
	if err != nil {
		return rulesPreview{}, http.StatusInternalServerError, err
	}
	categories := make(map[uint]string, len(rules))
	for _, rule := range rules {
		categories[rule.CategoryID] = rule.CategoryPath
	}
	if req.AdhocRule != nil {
		rule, err := req.AdhocRule.rule(rules)
		if err != nil {
			return rulesPreview{}, http.StatusBadRequest, err
		}
		rules = []csvimport.CategoryRule{rule}
	}
	var only *csvimport.Matcher
	if req.CategoryID != 0 {
		i := slices.IndexFunc(rules, func(rule csvimport.CategoryRule) bool { return rule.CategoryID == req.CategoryID })
		if i < 0 {
			return rulesPreview{}, http.StatusBadRequest, errors.New("categoryId does not exist")
		}
		only = csvimport.NewMatcher(rules[i : i+1])
	}
	accounts, err := h.FinStore.ListAccountsMap(ctx)
	if err != nil {
		return rulesPreview{}, http.StatusInternalServerError, fmt.Errorf("unable to list accounts: %w", err)
	}
	return rulesPreview{matcher: csvimport.NewMatcher(rules), only: only, accounts: accounts, categories: categories}, 0, nil
}

// row returns the preview of an income or expense, and false when the rules leave the transaction as it is.
func (p rulesPreview) row(tx accounting.Transaction) (ReapplyRow, bool) {
	var row ReapplyRow
	switch item := tx.(type) {
	case accounting.Income:
		row = ReapplyRow{
			TransactionID: item.ID, TransactionType: csvimport.TypeIncome, Description: item.Description,
			Date: item.Date.Format("2006-01-02"), Amount: item.Amount, AccountID: item.AccountID, CurrentCategoryID: item.CategoryID,
		}
	case accounting.Expense:
		row = ReapplyRow{
			TransactionID: item.ID, TransactionType: csvimport.TypeExpense, Description: item.Description,
			Date: item.Date.Format("2006-01-02"), Amount: item.Amount, AccountID: item.AccountID, CurrentCategoryID: item.CategoryID,
		}
	default:
		return ReapplyRow{}, false
	}

	if p.only != nil && p.only.Match(row.Description, row.TransactionType).CategoryID == 0 {
		return ReapplyRow{}, false
	}
	match := p.matcher.Match(row.Description, row.TransactionType)
	row.Conflict = match.Conflict
	row.Changed = match.CategoryID != 0 && match.CategoryID != row.CurrentCategoryID
	if !row.Changed && row.Conflict == "" {
		return ReapplyRow{}, false
	}
	row.AccountName = p.accounts[row.AccountID].Name
	row.CurrentCategoryName = p.categories[row.CurrentCategoryID]
	row.NewCategoryID = match.CategoryID
	row.NewCategoryName = p.categories[match.CategoryID]
	return row, true
}

// collectPreviewRows goes through all income and expense transactions. It returns the conflicts before the changes.
func (h *ImportHandler) collectPreviewRows(ctx context.Context, preview rulesPreview) ([]ReapplyRow, error) {
	conflicts, changes := []ReapplyRow{}, []ReapplyRow{}
	for page := 1; ; page++ {
		opts := accounting.ListOpts{
			StartDate: time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC),
			EndDate:   time.Date(3000, 1, 1, 0, 0, 0, 0, time.UTC),
			Types:     []accounting.TxType{accounting.IncomeTransaction, accounting.ExpenseTransaction},
			Limit:     accounting.MaxSearchResults,
			Page:      page,
		}
		txs, _, err := h.FinStore.ListTransactions(ctx, opts)
		if err != nil {
			return nil, fmt.Errorf("unable to list transactions: %w", err)
		}
		if len(txs) == 0 {
			break
		}
		for _, tx := range txs {
			row, ok := preview.row(tx)
			switch {
			case !ok:
			case row.Conflict != "":
				conflicts = append(conflicts, row)
			default:
				changes = append(changes, row)
			}
		}
	}
	return append(conflicts, changes...), nil
}

// CategoryRulesPreview returns an http.Handler that previews the effect of re-applying
// category matching rules to all existing income and expense transactions.
func (h *ImportHandler) CategoryRulesPreview() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		var req categoryRulesPreviewRequest
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
				http.Error(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
				return
			}
		}

		preview, status, err := h.newRulesPreview(ctx, req)
		if err != nil {
			http.Error(w, err.Error(), status)
			return
		}

		rows, err := h.collectPreviewRows(ctx, preview)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		respJSON, err := json.Marshal(rows)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

// reapplySubmitItem represents a single transaction category update request.
type reapplySubmitItem struct {
	TransactionID   uint   `json:"transactionId"`
	TransactionType string `json:"transactionType"`
	NewCategoryID   uint   `json:"newCategoryId"`
}

// update returns the change of the category, or a ValidationError.
func (item reapplySubmitItem) update() (accounting.TransactionUpdate, error) {
	switch item.TransactionType {
	case "expense":
		return accounting.ExpenseUpdate{CategoryID: &item.NewCategoryID}, nil
	case "income":
		return accounting.IncomeUpdate{CategoryID: &item.NewCategoryID}, nil
	default:
		return nil, accounting.NewValidationErr("unsupported transaction type: " + item.TransactionType)
	}
}

// CategoryRulesSubmit returns an http.Handler that applies category changes to transactions.
func (h *ImportHandler) CategoryRulesSubmit() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var items []reapplySubmitItem
		if err := json.NewDecoder(r.Body).Decode(&items); err != nil {
			http.Error(w, "invalid request body: "+err.Error(), http.StatusBadRequest)
			return
		}

		err := h.inTx(r.Context(), func(ctx context.Context, fin *accounting.Store) error {
			for _, item := range items {
				update, err := item.update()
				if err != nil {
					return err
				}
				if err := fin.UpdateTransaction(ctx, update, item.TransactionID); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			var valErr accounting.ValidationError
			if errors.As(err, &valErr) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		resp, _ := json.Marshal(map[string]int{"updated": len(items)})
		_, _ = w.Write(resp)
	})
}
