// Package papertrading holds the HTTP handlers of paper trading.
package papertrading

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"

	"github.com/andresbott/etna/internal/papertrading"
)

type Handler struct {
	Store        *papertrading.Store
	MainCurrency string
	Logger       *slog.Logger // optional
}

// requestError is a problem with the request, with a message for the user.
type requestError string

func (e requestError) Error() string { return string(e) }

// endpoint answers a request with the value to send as JSON, nil sends no content.
type endpoint func(r *http.Request) (any, error)

// Register adds the routes to r.
func (h *Handler) Register(r *mux.Router) {
	const scenario = "/scenarios/{id:[0-9]+}"
	for _, route := range []struct {
		method, path string
		run          endpoint
	}{
		{http.MethodGet, "/scenarios", h.listScenarios},
		{http.MethodPost, "/scenarios", h.createScenario},
		{http.MethodGet, "/scenarios/chart", h.chart},
		{http.MethodGet, scenario, h.getScenario},
		{http.MethodPut, scenario, h.updateScenario},
		{http.MethodDelete, scenario, h.deleteScenario},
		{http.MethodPost, scenario + "/copy", h.copyScenario},
		{http.MethodPost, scenario + "/trades", h.createTrade},
		{http.MethodPut, scenario + "/trades/{tradeId:[0-9]+}", h.updateTrade},
		{http.MethodDelete, scenario + "/trades/{tradeId:[0-9]+}", h.deleteTrade},
		{http.MethodPost, scenario + "/recurring-buys", h.createRecurringBuys},
		{http.MethodGet, "/price", h.suggestPrice},
	} {
		r.Path(route.path).Methods(route.method).Handler(h.serve(route.run))
	}
}

func (h *Handler) serve(run endpoint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer, err := run(r)
		if err != nil {
			h.sendError(w, r, err)
			return
		}
		if answer == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, err := json.Marshal(answer)
		if err != nil {
			h.sendError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}

func (h *Handler) sendError(w http.ResponseWriter, r *http.Request, err error) {
	var (
		request      requestError
		validation   papertrading.ValidationError
		oversold     *papertrading.OversoldError
		missingPrice *papertrading.MissingPriceError
		missingRate  *papertrading.MissingRateError
	)
	switch {
	case errors.Is(err, papertrading.ErrScenarioNotFound), errors.Is(err, papertrading.ErrTradeNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.As(err, &request), errors.As(err, &validation), errors.As(err, &oversold),
		errors.As(err, &missingPrice), errors.As(err, &missingRate):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		if h.Logger != nil {
			h.Logger.ErrorContext(r.Context(), "paper trading request failed",
				slog.String("component", "papertrading"), slog.String("error", err.Error()))
		}
		http.Error(w, "the paper trading request failed, see the server log", http.StatusInternalServerError)
	}
}

func decode[T any](r *http.Request) (T, error) {
	var in T
	if r.Body == nil {
		return in, requestError("the request has no body")
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		return in, requestError("invalid JSON: " + err.Error())
	}
	return in, nil
}

func parseDate(s string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, requestError("invalid date " + strconv.Quote(s))
	}
	return d, nil
}

// pathID returns an ID of the path. The route only matches digits, so only a number that is too large fails.
func pathID(r *http.Request, name string) (uint, error) {
	id, err := strconv.ParseUint(mux.Vars(r)[name], 10, 32)
	if err != nil {
		return 0, requestError("invalid " + name)
	}
	return uint(id), nil
}

func (h *Handler) listScenarios(r *http.Request) (any, error) {
	reports, err := h.Store.ListReports(r.Context())
	if err != nil {
		return nil, err
	}
	items := make([]scenarioPayload, len(reports))
	for i, report := range reports {
		items[i] = toScenario(report, h.MainCurrency)
	}
	return map[string]any{"items": items}, nil
}

func (h *Handler) chart(r *http.Request) (any, error) {
	lines, err := h.Store.Chart(r.Context())
	if err != nil {
		return nil, err
	}
	return map[string]any{"items": toChart(lines)}, nil
}

func (h *Handler) reportOf(r *http.Request, id uint) (any, error) {
	report, err := h.Store.Report(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return toReport(report, h.MainCurrency), nil
}

func (h *Handler) getScenario(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return h.reportOf(r, id)
}

func (h *Handler) createScenario(r *http.Request) (any, error) {
	in, err := decode[scenarioInput](r)
	if err != nil {
		return nil, err
	}
	sc, err := h.Store.CreateScenario(r.Context(), valueOf(in.Name), valueOf(in.Description))
	if err != nil {
		return nil, err
	}
	return h.reportOf(r, sc.ID)
}

func valueOf[T any](v *T) T {
	if v == nil {
		var zero T
		return zero
	}
	return *v
}

func (h *Handler) updateScenario(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := decode[scenarioInput](r)
	if err != nil {
		return nil, err
	}
	if _, err := h.Store.UpdateScenario(r.Context(), id, papertrading.ScenarioUpdate{Name: in.Name, Description: in.Description}); err != nil {
		return nil, err
	}
	return h.reportOf(r, id)
}

func (h *Handler) deleteScenario(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return nil, h.Store.DeleteScenario(r.Context(), id)
}

func (h *Handler) copyScenario(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := decode[copyInput](r)
	if err != nil {
		return nil, err
	}
	replace := map[uint]uint{}
	for _, pair := range in.Replace {
		if _, ok := replace[pair.From]; ok {
			return nil, requestError("an instrument cannot be replaced twice")
		}
		replace[pair.From] = pair.To
	}
	sc, err := h.Store.CopyScenario(r.Context(), id, papertrading.CopyRequest{Name: in.Name, Description: in.Description, Replace: replace})
	if err != nil {
		return nil, err
	}
	return h.reportOf(r, sc.ID)
}

// toUpdate converts the sent fields.
func (in tradeInput) toUpdate() (papertrading.TradeUpdate, error) {
	out := papertrading.TradeUpdate{InstrumentID: in.InstrumentID, Quantity: in.Quantity, Price: in.Price}
	if in.Type != nil {
		t := papertrading.TradeType(*in.Type)
		out.Type = &t
	}
	if in.Date != nil {
		date, err := parseDate(*in.Date)
		if err != nil {
			return papertrading.TradeUpdate{}, err
		}
		out.Date = &date
	}
	return out, nil
}

// tradeRequest reads the scenario ID and the sent fields of a trade.
func tradeRequest(r *http.Request) (uint, papertrading.TradeUpdate, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return 0, papertrading.TradeUpdate{}, err
	}
	in, err := decode[tradeInput](r)
	if err != nil {
		return 0, papertrading.TradeUpdate{}, err
	}
	u, err := in.toUpdate()
	return id, u, err
}

// tradeAnswer has no symbol and currency: the scenario has them.
func tradeAnswer(t papertrading.Trade, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return toTrade(t, papertrading.Instrument{}), nil
}

func (h *Handler) createTrade(r *http.Request) (any, error) {
	id, u, err := tradeRequest(r)
	if err != nil {
		return nil, err
	}
	return tradeAnswer(h.Store.CreateTrade(r.Context(), id, papertrading.Trade{
		InstrumentID: valueOf(u.InstrumentID), Type: valueOf(u.Type), Date: valueOf(u.Date),
		Quantity: valueOf(u.Quantity), Price: valueOf(u.Price),
	}))
}

func (h *Handler) updateTrade(r *http.Request) (any, error) {
	tradeID, err := pathID(r, "tradeId")
	if err != nil {
		return nil, err
	}
	id, u, err := tradeRequest(r)
	if err != nil {
		return nil, err
	}
	return tradeAnswer(h.Store.UpdateTrade(r.Context(), id, tradeID, u))
}

func (h *Handler) deleteTrade(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	tradeID, err := pathID(r, "tradeId")
	if err != nil {
		return nil, err
	}
	return nil, h.Store.DeleteTrade(r.Context(), id, tradeID)
}

func (h *Handler) createRecurringBuys(r *http.Request) (any, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	in, err := decode[recurringInput](r)
	if err != nil {
		return nil, err
	}
	start, err := parseDate(in.Start)
	if err != nil {
		return nil, err
	}
	end, err := parseDate(in.End)
	if err != nil {
		return nil, err
	}
	created, err := h.Store.CreateRecurringBuys(r.Context(), id, papertrading.RecurringBuy{
		InstrumentID: in.InstrumentID, Amount: in.Amount, Start: start, End: end, Interval: papertrading.Interval(in.Interval),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": len(created)}, nil
}

func (h *Handler) suggestPrice(r *http.Request) (any, error) {
	instrumentID, err := strconv.ParseUint(r.URL.Query().Get("instrumentId"), 10, 32)
	if err != nil {
		return nil, requestError("invalid instrumentId")
	}
	date, err := parseDate(r.URL.Query().Get("date"))
	if err != nil {
		return nil, err
	}
	q, found, err := h.Store.SuggestPrice(r.Context(), uint(instrumentID), date)
	if err != nil {
		return nil, err
	}
	if !found {
		return pricePayload{}, nil
	}
	return pricePayload{Price: &q.Value, Date: optionalDate(q.Date)}, nil
}
