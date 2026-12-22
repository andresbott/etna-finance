package marketdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
)

type splitPayload struct {
	ID     uint    `json:"id"`
	Date   string  `json:"date"`
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Source string  `json:"source"`
}

// splitInput is the body of a create or an update.
type splitInput struct {
	Date string  `json:"date"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

func (p splitInput) toSplit(instrumentID uint) (marketdata.Split, error) {
	t, err := time.Parse(timeLayout, p.Date)
	if err != nil {
		return marketdata.Split{}, err
	}
	return marketdata.Split{InstrumentID: instrumentID, Date: t, From: p.From, To: p.To}, nil
}

// wantsReal reports whether the request asks for the stored values, without the split adjustment.
func wantsReal(r *http.Request) bool {
	return r.URL.Query().Get("real") == "true"
}

// instrumentID resolves the symbol of the path. It answers the error itself and reports false when the caller must stop.
func (h *Handler) instrumentID(w http.ResponseWriter, r *http.Request, symbol string) (uint, bool) {
	if symbol == "" {
		http.Error(w, "symbol is required", http.StatusBadRequest)
		return 0, false
	}
	id, found, err := h.Store.InstrumentIDBySymbol(r.Context(), symbol)
	if err != nil {
		http.Error(w, "unable to find the instrument: "+err.Error(), http.StatusInternalServerError)
		return 0, false
	}
	if !found {
		http.Error(w, "instrument not found", http.StatusNotFound)
		return 0, false
	}
	return id, true
}

// ListSplits returns the active splits of the instrument with the symbol.
func (h *Handler) ListSplits(symbol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := h.instrumentID(w, r, symbol)
		if !ok {
			return
		}
		splits, err := h.Store.ListSplits(r.Context(), id)
		if err != nil {
			http.Error(w, "unable to list splits: "+err.Error(), http.StatusInternalServerError)
			return
		}
		out := make([]splitPayload, len(splits))
		for i, s := range splits {
			out[i] = splitPayload{ID: s.ID, Date: s.Date.Format(timeLayout), From: s.From, To: s.To, Source: string(s.Source)}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(out); err != nil {
			http.Error(w, "error encoding JSON: "+err.Error(), http.StatusInternalServerError)
		}
	})
}

// decodeSplit reads the body of a create or an update. It answers the error itself and reports false when the caller
// must stop.
func (h *Handler) decodeSplit(w http.ResponseWriter, r *http.Request, instrumentID uint) (marketdata.Split, bool) {
	if r.Body == nil {
		http.Error(w, "request had empty body", http.StatusBadRequest)
		return marketdata.Split{}, false
	}
	var in splitInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "unable to decode json: "+err.Error(), http.StatusBadRequest)
		return marketdata.Split{}, false
	}
	split, err := in.toSplit(instrumentID)
	if err != nil {
		http.Error(w, "invalid date: "+err.Error(), http.StatusBadRequest)
		return marketdata.Split{}, false
	}
	return split, true
}

// writeSplitError answers an error of a split write.
func writeSplitError(w http.ResponseWriter, action string, err error) {
	var verr marketdata.ValidationError
	switch {
	case errors.As(err, &verr):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, marketdata.ErrRecordNotFound):
		http.Error(w, "split not found", http.StatusNotFound)
	default:
		http.Error(w, fmt.Sprintf("unable to %s split: %s", action, err.Error()), http.StatusInternalServerError)
	}
}

// splitsChanged runs the recalculation after a split write. It answers the error itself and reports false on failure.
func (h *Handler) splitsChanged(ctx context.Context, w http.ResponseWriter, instrumentID uint) bool {
	if h.OnSplitsChanged == nil {
		return true
	}
	if err := h.OnSplitsChanged(ctx, instrumentID); err != nil {
		http.Error(w, "split saved, but the recalculation failed: "+err.Error(), http.StatusInternalServerError)
		return false
	}
	return true
}

// CreateSplit stores a split entered by a user.
func (h *Handler) CreateSplit(symbol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		instrumentID, ok := h.instrumentID(w, r, symbol)
		if !ok {
			return
		}
		split, ok := h.decodeSplit(w, r, instrumentID)
		if !ok {
			return
		}
		id, err := h.Store.CreateSplit(r.Context(), split)
		if err != nil {
			writeSplitError(w, "create", err)
			return
		}
		if !h.splitsChanged(r.Context(), w, instrumentID) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]uint{"id": id})
	})
}

// ownedSplit checks that the split belongs to the instrument of the symbol. It answers the error itself and reports
// false when the caller must stop.
func (h *Handler) ownedSplit(w http.ResponseWriter, r *http.Request, instrumentID, id uint) bool {
	split, found, err := h.Store.GetSplit(r.Context(), id)
	if err != nil {
		http.Error(w, "unable to get split: "+err.Error(), http.StatusInternalServerError)
		return false
	}
	if !found || split.InstrumentID != instrumentID {
		http.Error(w, "split not found", http.StatusNotFound)
		return false
	}
	return true
}

// UpdateSplit changes a split of the symbol.
func (h *Handler) UpdateSplit(symbol string, id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		instrumentID, ok := h.instrumentID(w, r, symbol)
		if !ok || !h.ownedSplit(w, r, instrumentID, id) {
			return
		}
		split, ok := h.decodeSplit(w, r, instrumentID)
		if !ok {
			return
		}
		if err := h.Store.UpdateSplit(r.Context(), id, split); err != nil {
			writeSplitError(w, "update", err)
			return
		}
		if h.splitsChanged(r.Context(), w, instrumentID) {
			w.WriteHeader(http.StatusOK)
		}
	})
}

// DeleteSplit deletes a split of the symbol.
func (h *Handler) DeleteSplit(symbol string, id uint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		instrumentID, ok := h.instrumentID(w, r, symbol)
		if !ok || !h.ownedSplit(w, r, instrumentID, id) {
			return
		}
		if err := h.Store.DeleteSplit(r.Context(), id); err != nil {
			writeSplitError(w, "delete", err)
			return
		}
		if h.splitsChanged(r.Context(), w, instrumentID) {
			w.WriteHeader(http.StatusOK)
		}
	})
}
