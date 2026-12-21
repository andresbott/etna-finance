// Package finance holds the HTTP handlers for accounts, categories, transactions, instruments, the portfolio and the reports.
package finance

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

type Handler struct {
	Store           *accounting.Store
	InstrumentStore *marketdata.Store
	FileStore       *filestore.Store
	Reference       importer.ReferenceClient
}

type accountProviderPayload struct {
	ID          uint             `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Icon        string           `json:"icon"`
	Accounts    []accountPayload `json:"accounts"`
}

// isValidationError tells if the store refused the input of the client.
func isValidationError(err error) bool {
	var target accounting.ValidationError
	return errors.As(err, &target)
}

func (h *Handler) CreateAccountProvider() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		payload := accountProviderPayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		account := accounting.AccountProvider{
			Name:        payload.Name,
			Description: payload.Description,
			Icon:        payload.Icon,
		}

		accID, err := h.Store.CreateAccountProvider(r.Context(), account)
		if err != nil {
			if isValidationError(err) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, "unable to Store account in DB: "+err.Error(), http.StatusInternalServerError)
			return
		}

		account.ID = accID
		respJSON, err := json.Marshal(account)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

type accountProviderUpdatePayload struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
}

func (h *Handler) UpdateAccountProvider(id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		payload := accountProviderUpdatePayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		item := accounting.AccountProviderUpdatePayload{
			Name:        payload.Name,
			Description: payload.Description,
			Icon:        payload.Icon,
		}

		err = h.Store.UpdateAccountProvider(item, id)
		if err != nil {
			switch {
			case isValidationError(err):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, accounting.ErrAccountProviderNotFound):
				http.Error(w, "unable to update account provider in DB: "+err.Error(), http.StatusNotFound)
				return
			case errors.Is(err, accounting.ErrNoChanges):
				http.Error(w, "no changes applied", http.StatusBadRequest)
				return
			default:
				http.Error(w, "unable to update account provider in DB: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

func (h *Handler) DeleteAccountProvider(id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h.Store.DeleteAccountProvider(r.Context(), id)
		if err != nil {
			switch {
			case errors.Is(err, accounting.ErrAccountProviderNotFound):
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			case errors.Is(err, accounting.ErrAccountConstraintViolation):
				http.Error(w, "unable to delete account provider: "+err.Error(), http.StatusConflict)
				return
			default:
				http.Error(w, "unable to delete account provider: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

type listResponse struct {
	Items []accountProviderPayload `json:"items"`
}

func (h *Handler) ListAccountProviders() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error

		providers, err := h.Store.ListAccountsProvider(r.Context(), true)
		if err != nil {
			http.Error(w, "unable to update account: "+err.Error(), http.StatusInternalServerError)
			return
		}

		outputItems := make([]accountProviderPayload, len(providers))
		for i, b := range providers {

			accounts := make([]accountPayload, len(b.Accounts))
			for j, account := range b.Accounts {
				currencyStr := account.Currency.String()
				accounts[j] = accountPayload{
					ID:              account.ID,
					Name:            account.Name,
					Icon:            account.Icon,
					Notes:           account.Notes,
					Currency:        currencyStr,
					Type:            strings.ToLower(account.Type.String()),
					ImportProfileID: account.ImportProfileID,
					Favorite:        account.Favorite,
				}
			}

			provider := accountProviderPayload{
				ID:          b.ID,
				Name:        b.Name,
				Description: b.Description,
				Icon:        b.Icon,
				Accounts:    accounts,
			}
			outputItems[i] = provider
		}

		output := listResponse{
			Items: outputItems,
		}

		respJSON, err := json.Marshal(output)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)

		w.WriteHeader(http.StatusOK)
	})
}

// =======================================================================================
// Account
// =======================================================================================

type accountPayload struct {
	ID              uint   `json:"id"`
	ProviderID      uint   `json:"providerId,omitempty"`
	Name            string `json:"name"`
	Icon            string `json:"icon"`
	Notes           string `json:"notes"`
	Currency        string `json:"currency"`
	Type            string `json:"type"` // enum of type
	ImportProfileID uint   `json:"importProfileId,omitempty"`
	Favorite        bool   `json:"favorite"`
}

func (h *Handler) CreateAccount() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		payload := accountPayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		t := parseAccountType(payload.Type)
		if t == accounting.UnknownAccountType {
			http.Error(w, "unable to parse account type: "+payload.Type, http.StatusBadRequest)
			return
		}

		account := accounting.Account{
			Name:              payload.Name,
			Icon:              payload.Icon,
			Notes:             payload.Notes,
			AccountProviderID: payload.ProviderID,
			Type:              t,
			ImportProfileID:   payload.ImportProfileID,
			Favorite:          payload.Favorite,
		}
		if t.RequiresCurrency() {
			cur, err := currency.ParseISO(payload.Currency)
			if err != nil {
				http.Error(w, "unable to parse currency: "+err.Error(), http.StatusBadRequest)
				return
			}
			account.Currency = cur
		}
		// Investment/RestrictedStock: ignore any currency in the request

		accID, err := h.Store.CreateAccount(r.Context(), account)
		if err != nil {
			if isValidationError(err) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			http.Error(w, "unable to Store account in DB: "+err.Error(), http.StatusInternalServerError)
			return
		}

		currencyStr := ""
		if account.Type.RequiresCurrency() {
			currencyStr = account.Currency.String()
		}
		responsePayload := accountPayload{
			ID:              accID,
			Name:            account.Name,
			Icon:            account.Icon,
			Notes:           account.Notes,
			Currency:        currencyStr,
			Type:            strings.ToLower(account.Type.String()),
			ImportProfileID: account.ImportProfileID,
			Favorite:        account.Favorite,
		}

		respJSON, err := json.Marshal(responsePayload)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

type accountUpdatePayload struct {
	ID              uint    `json:"id"`
	Name            *string `json:"name"`
	Icon            *string `json:"icon"`
	Notes           *string `json:"notes"`
	Currency        *string `json:"currency"`
	Type            string  `json:"type"`
	ProviderID      *uint   `json:"providerId"`
	ImportProfileID *uint   `json:"importProfileId"`
	Favorite        *bool   `json:"favorite"`
}

func (h *Handler) UpdateAccount(id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			http.Error(w, "request had empty body", http.StatusBadRequest)
			return
		}

		payload := accountUpdatePayload{}
		err := json.NewDecoder(r.Body).Decode(&payload)
		if err != nil {
			http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
			return
		}

		cur, ok := h.updatedCurrency(w, r, id, payload)
		if !ok {
			return
		}
		account := accounting.AccountUpdatePayload{
			Name:            payload.Name,
			Icon:            payload.Icon,
			Notes:           payload.Notes,
			ProviderID:      payload.ProviderID,
			ImportProfileID: payload.ImportProfileID,
			Favorite:        payload.Favorite,
			Currency:        cur,
		}

		if payload.Type != "" {
			t := parseAccountType(payload.Type)
			if t == accounting.UnknownAccountType {
				http.Error(w, "unable to parse account type: "+err.Error(), http.StatusBadRequest)
				return
			}
			account.Type = t
		}

		err = h.Store.UpdateAccount(r.Context(), account, id)
		if err != nil {
			switch {
			case isValidationError(err):
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			case errors.Is(err, accounting.ErrAccountNotFound):
				http.Error(w, "unable to update account in DB: "+err.Error(), http.StatusNotFound)
				return
			default:
				http.Error(w, "unable to update account in DB: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

// updatedCurrency returns the new currency of an account, or nil when there is none to set: the request has no currency,
// or the account has the unknown type, the only one without a currency. The type is the one of the request, or else the one
// of the account. On an error it writes the answer and returns false.
func (h *Handler) updatedCurrency(w http.ResponseWriter, r *http.Request, id uint, payload accountUpdatePayload) (*currency.Unit, bool) {
	if payload.Currency == nil {
		return nil, true
	}
	targetType := parseAccountType(payload.Type)
	if targetType == accounting.UnknownAccountType {
		current, err := h.Store.GetAccount(r.Context(), id)
		if err != nil {
			http.Error(w, "unable to get account: "+err.Error(), http.StatusInternalServerError)
			return nil, false
		}
		targetType = current.Type
	}
	if !targetType.RequiresCurrency() {
		return nil, true
	}
	cur, err := currency.ParseISO(*payload.Currency)
	if err != nil {
		http.Error(w, "unable to parse currency: "+err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return &cur, true
}

func (h *Handler) DeleteAccount(id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h.Store.DeleteAccount(r.Context(), id)
		if err != nil {
			switch {
			case errors.Is(err, accounting.ErrAccountNotFound):
				http.Error(w, err.Error(), http.StatusNotFound)
			case errors.Is(err, accounting.ErrAccountContainsEntries):
				http.Error(w, err.Error(), http.StatusBadRequest)
			default:
				http.Error(w, "unable to delete account: "+err.Error(), http.StatusInternalServerError)
			}
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

const (
	cashAccountStr            = "cash"
	checkinAccountStr         = "checkin"
	savingsAccountStr         = "savings"
	investmentAccountStr      = "investment"
	restrictedstockAccountStr = "restrictedstock"
	lentAccountStr            = "lent"
	pensionAccountStr         = "pension"
	prepaidexpenseAccountStr  = "prepaidexpense"
)

func parseAccountType(in string) accounting.AccountType {
	in = strings.TrimSpace(in)
	in = strings.ToLower(in)
	switch in {
	case cashAccountStr:
		return accounting.CashAccountType
	case checkinAccountStr:
		return accounting.CheckinAccountType
	case savingsAccountStr:
		return accounting.SavingsAccountType
	case investmentAccountStr:
		return accounting.InvestmentAccountType
	case restrictedstockAccountStr:
		return accounting.RestrictedStockAccountType
	case lentAccountStr:
		return accounting.LentAccountType
	case pensionAccountStr:
		return accounting.PensionAccountType
	case prepaidexpenseAccountStr:
		return accounting.PrepaidExpenseAccountType
	default:
		return accounting.UnknownAccountType
	}
}
