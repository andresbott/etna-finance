package finance

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	"github.com/andresbott/etna/internal/accounting"
)

type positionPayload struct {
	ID           uint    `json:"id"`
	AccountID    uint    `json:"accountId"`
	InstrumentID uint    `json:"instrumentId"`
	Quantity     float64 `json:"quantity"`
	CostBasis    float64 `json:"costBasis"`
	AvgCost      float64 `json:"avgCost"`
	// ShortAfterSplit is true when a split change left a disposal or transfer with more shares than its lot had.
	ShortAfterSplit bool `json:"shortAfterSplit"`
}

type lotPayload struct {
	ID           uint    `json:"id"`
	TradeID      uint    `json:"tradeId"`
	AccountID    uint    `json:"accountId"`
	InstrumentID uint    `json:"instrumentId"`
	OpenDate     string  `json:"openDate"`
	Quantity     float64 `json:"quantity"`
	OriginalQty  float64 `json:"originalQty"`
	ShortQty     float64 `json:"shortQty"`
	CostPerShare float64 `json:"costPerShare"`
	CostBasis    float64 `json:"costBasis"`
	Status       int     `json:"status"`
	ClosedDate   *string `json:"closedDate,omitempty"`
}

type tradePayload struct {
	ID            uint    `json:"id"`
	TransactionID uint    `json:"transactionId"`
	AccountID     uint    `json:"accountId"`
	InstrumentID  uint    `json:"instrumentId"`
	TradeType     int     `json:"tradeType"`
	Quantity      float64 `json:"quantity"`
	PricePerShare float64 `json:"pricePerShare"`
	TotalAmount   float64 `json:"totalAmount"`
	Currency      string  `json:"currency"`
	Date          string  `json:"date"`
}

func toLotPayload(l accounting.Lot) lotPayload {
	lp := lotPayload{
		ID:           l.ID,
		TradeID:      l.TradeID,
		AccountID:    l.AccountID,
		InstrumentID: l.InstrumentID,
		OpenDate:     l.OpenDate.Format("2006-01-02"),
		Quantity:     l.Quantity,
		OriginalQty:  l.OriginalQty,
		ShortQty:     l.ShortQty,
		CostPerShare: l.CostPerShare,
		CostBasis:    l.CostBasis,
		Status:       int(l.Status),
	}
	if l.ClosedDate != nil {
		s := l.ClosedDate.Format("2006-01-02")
		lp.ClosedDate = &s
	}
	return lp
}

func (h *Handler) ListPositions() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var opts accounting.ListPositionsOpts

		if accountIDStr := r.URL.Query().Get("accountId"); accountIDStr != "" {
			id, err := strconv.ParseUint(accountIDStr, 10, 64)
			if err != nil {
				http.Error(w, "invalid accountId", http.StatusBadRequest)
				return
			}
			opts.AccountID = uint(id)
		}

		positions, err := h.Store.ListPositions(r.Context(), opts)
		if err != nil {
			http.Error(w, "error listing positions: "+err.Error(), http.StatusInternalServerError)
			return
		}

		payload := make([]positionPayload, len(positions))
		for i, p := range positions {
			payload[i] = positionPayload{
				ID:              p.ID,
				AccountID:       p.AccountID,
				InstrumentID:    p.InstrumentID,
				Quantity:        p.Quantity,
				CostBasis:       p.CostBasis,
				AvgCost:         p.AvgCost,
				ShortAfterSplit: p.ShortAfterSplit,
			}
		}

		respJSON, err := json.Marshal(map[string]any{"items": payload})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

func (h *Handler) GetPositionDetail() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		accountID, err := strconv.ParseUint(vars["accountId"], 10, 64)
		if err != nil {
			http.Error(w, "invalid accountId", http.StatusBadRequest)
			return
		}
		instrumentID, err := strconv.ParseUint(vars["instrumentId"], 10, 64)
		if err != nil {
			http.Error(w, "invalid instrumentId", http.StatusBadRequest)
			return
		}

		pos, err := h.Store.GetPosition(r.Context(), uint(accountID), uint(instrumentID))
		if err != nil {
			http.Error(w, "error getting position: "+err.Error(), http.StatusNotFound)
			return
		}

		// Also fetch lots for detail
		openStatus := accounting.LotOpen
		today := time.Now() // the lots are in today's shares, like the position
		lots, err := h.Store.ListLots(r.Context(), accounting.ListLotsOpts{
			AsOf:         &today,
			AccountID:    uint(accountID),
			InstrumentID: uint(instrumentID),
			Status:       &openStatus,
		})
		if err != nil {
			http.Error(w, "error listing lots: "+err.Error(), http.StatusInternalServerError)
			return
		}

		lotPayloads := make([]lotPayload, len(lots))
		for i, l := range lots {
			lotPayloads[i] = toLotPayload(l)
		}

		resp := map[string]any{
			"position": positionPayload{
				ID:              pos.ID,
				AccountID:       pos.AccountID,
				InstrumentID:    pos.InstrumentID,
				Quantity:        pos.Quantity,
				CostBasis:       pos.CostBasis,
				AvgCost:         pos.AvgCost,
				ShortAfterSplit: pos.ShortAfterSplit,
			},
			"lots": lotPayloads,
		}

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

func (h *Handler) ListLots() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var opts accounting.ListLotsOpts
		var err error
		opts.AccountID, err = queryID(r, "accountId")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		opts.InstrumentID, err = queryID(r, "instrumentId")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if s := r.URL.Query().Get("beforeDate"); s != "" {
			t, err := time.Parse("2006-01-02", s)
			if err != nil {
				http.Error(w, "invalid beforeDate", http.StatusBadRequest)
				return
			}
			opts.BeforeDate = &t
		}

		// the lots are in the shares of asOf, which is today without the parameter
		asOf := time.Now()
		if s := r.URL.Query().Get("asOf"); s != "" {
			t, err := time.Parse("2006-01-02", s)
			if err != nil {
				http.Error(w, "invalid asOf", http.StatusBadRequest)
				return
			}
			asOf = t
		}
		opts.AsOf = &asOf

		lots, err := h.Store.ListLots(r.Context(), opts)
		if err != nil {
			http.Error(w, "error listing lots: "+err.Error(), http.StatusInternalServerError)
			return
		}

		payload := make([]lotPayload, len(lots))
		for i, l := range lots {
			payload[i] = toLotPayload(l)
		}

		respJSON, err := json.Marshal(map[string]any{"items": payload})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

func (h *Handler) ListPortfolioTrades() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var opts accounting.ListTradesOpts
		var err error
		opts.AccountID, err = queryID(r, "accountId")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		opts.InstrumentID, err = queryID(r, "instrumentId")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		// Parse optional date range
		if s := r.URL.Query().Get("startDate"); s != "" {
			startDate, err := parseDateParam(s)
			if err != nil {
				http.Error(w, "invalid startDate", http.StatusBadRequest)
				return
			}
			opts.StartDate = startDate
		}
		if s := r.URL.Query().Get("endDate"); s != "" {
			endDate, err := parseDateParam(s)
			if err != nil {
				http.Error(w, "invalid endDate", http.StatusBadRequest)
				return
			}
			opts.EndDate = endDate
		}

		trades, err := h.Store.ListTrades(r.Context(), opts)
		if err != nil {
			http.Error(w, "error listing trades: "+err.Error(), http.StatusInternalServerError)
			return
		}

		payload := make([]tradePayload, len(trades))
		for i, t := range trades {
			payload[i] = tradePayload{
				ID:            t.ID,
				TransactionID: t.TransactionID,
				AccountID:     t.AccountID,
				InstrumentID:  t.InstrumentID,
				TradeType:     int(t.TradeType),
				Quantity:      t.Quantity,
				PricePerShare: t.PricePerShare,
				TotalAmount:   t.TotalAmount,
				Currency:      t.Currency,
				Date:          t.Date.Format("2006-01-02"),
			}
		}

		respJSON, err := json.Marshal(map[string]any{"items": payload})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

type instrumentReturnPayload struct {
	InstrumentID     uint    `json:"instrumentId"`
	TotalInvested    float64 `json:"totalInvested"`
	RealizedProceeds float64 `json:"realizedProceeds"`
	RealizedGL       float64 `json:"realizedGL"`
	CurrentQuantity  float64 `json:"currentQuantity"`
	CurrentCostBasis float64 `json:"currentCostBasis"`
	FirstTradeDate   string  `json:"firstTradeDate"`
	LastTradeDate    string  `json:"lastTradeDate"`
}

func (h *Handler) ListInstrumentReturns() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		returns, err := h.Store.ListInstrumentReturns(r.Context())
		if err != nil {
			http.Error(w, "error listing instrument returns: "+err.Error(), http.StatusInternalServerError)
			return
		}

		payload := make([]instrumentReturnPayload, len(returns))
		for i, ret := range returns {
			payload[i] = instrumentReturnPayload{
				InstrumentID:     ret.InstrumentID,
				TotalInvested:    ret.TotalInvested,
				RealizedProceeds: ret.RealizedProceeds,
				RealizedGL:       ret.RealizedGL,
				CurrentQuantity:  ret.CurrentQuantity,
				CurrentCostBasis: ret.CurrentCostBasis,
				FirstTradeDate:   ret.FirstTradeDate.Format("2006-01-02"),
				LastTradeDate:    ret.LastTradeDate.Format("2006-01-02"),
			}
		}

		respJSON, err := json.Marshal(map[string]any{"items": payload})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respJSON)
	})
}

func parseDateParam(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	return time.Parse("2006-01-02", s)
}

// queryID returns the ID of a query parameter, or 0 without one.
func queryID(r *http.Request, name string) (uint, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return 0, nil
	}
	id, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s", name) // the answer does not tell the cause
	}
	return uint(id), nil
}
