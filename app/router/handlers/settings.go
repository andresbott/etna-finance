package handlrs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/andresbott/etna/internal/appsettings"
)

// AppSettings holds the settings that only the config file can change.
type AppSettings struct {
	MainCurrency        string   `json:"mainCurrency"`
	Currencies          []string `json:"currencies"`
	MaxAttachmentSizeMB float64  `json:"maxAttachmentSizeMB"`
	Version             string   `json:"version"`
}

// settingsPayload is the answer of GET and PATCH /settings.
type settingsPayload struct {
	AppSettings
	DateFormat            string `json:"dateFormat"`
	InvestmentInstruments bool   `json:"investmentInstruments"`
	Rsu                   bool   `json:"rsu"`
	FinancialSimulator    bool   `json:"financialSimulator"`
	TaxSimulator          bool   `json:"taxSimulator"`
	PaperTrading          bool   `json:"paperTrading"`
	PensionSimulator      bool   `json:"pensionSimulator"`
	MortgageSimulator     bool   `json:"mortgageSimulator"`
	// Required maps each feature that cannot be turned off now to the reason.
	Required map[string]string `json:"required,omitempty"`
	// MarketDataSymbols are the symbols with prices. It is missing if the lookup fails.
	MarketDataSymbols []string `json:"marketDataSymbols,omitempty"`
}

// settingsPatch is the payload of PATCH /settings. A missing field stays as it is.
type settingsPatch struct {
	DateFormat            *string `json:"dateFormat"`
	InvestmentInstruments *bool   `json:"investmentInstruments"`
	Rsu                   *bool   `json:"rsu"`
	FinancialSimulator    *bool   `json:"financialSimulator"`
	TaxSimulator          *bool   `json:"taxSimulator"`
	PaperTrading          *bool   `json:"paperTrading"`
	PensionSimulator      *bool   `json:"pensionSimulator"`
	MortgageSimulator     *bool   `json:"mortgageSimulator"`
}

// SettingsHandler serves the settings of the config file together with the ones that the user can change.
type SettingsHandler struct {
	Config  AppSettings
	Store   *appsettings.Store
	Symbols func(ctx context.Context) ([]string, error)
	Logger  *slog.Logger // optional
}

func (h SettingsHandler) Get() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state, err := h.Store.Get(r.Context())
		if err != nil {
			h.serverError(w, r, "failed to read the settings", err)
			return
		}
		h.write(w, r, state)
	})
}

func (h SettingsHandler) Patch() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var patch settingsPatch
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
		decoder.DisallowUnknownFields() // a setting of the config file must not look saved
		if err := decoder.Decode(&patch); err != nil {
			http.Error(w, "unable to decode the settings: "+err.Error(), http.StatusBadRequest)
			return
		}
		state, err := h.Store.Update(r.Context(), appsettings.Update(patch))
		var invalid appsettings.ValidationError
		var required *appsettings.RequiredError
		switch {
		case errors.As(err, &invalid):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.As(err, &required):
			http.Error(w, err.Error(), http.StatusConflict)
		case err != nil:
			h.serverError(w, r, "failed to save the settings", err)
		default:
			h.write(w, r, state)
		}
	})
}

func (h SettingsHandler) write(w http.ResponseWriter, r *http.Request, state appsettings.State) {
	s := state.Settings
	payload := settingsPayload{
		AppSettings: h.Config, DateFormat: s.DateFormat, InvestmentInstruments: s.InvestmentInstruments, Rsu: s.Rsu,
		FinancialSimulator: s.FinancialSimulator, TaxSimulator: s.TaxSimulator, PaperTrading: s.PaperTrading,
		PensionSimulator: s.PensionSimulator, MortgageSimulator: s.MortgageSimulator, Required: state.Required,
	}
	if symbols, err := h.Symbols(r.Context()); err == nil {
		payload.MarketDataSymbols = symbols
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, "failed to encode settings", http.StatusInternalServerError)
	}
}

func (h SettingsHandler) serverError(w http.ResponseWriter, r *http.Request, text string, err error) {
	if h.Logger != nil {
		h.Logger.ErrorContext(r.Context(), text, slog.String("component", "settings"), slog.String("error", err.Error()))
	}
	http.Error(w, text, http.StatusInternalServerError)
}
