package marketdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

const (
	maxStooqUpload = 20 << 20
	maxStooqErrors = 20 // broken rows listed in a preview
	stooqSamples   = 3  // sample days at each end of the file
)

type stooqSplitPayload struct {
	Date string  `json:"date"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

type stooqDayPayload struct {
	Date   string `json:"date"`
	Exists bool   `json:"exists"`
}

type stooqErrorPayload struct {
	Line int    `json:"line"`
	Msg  string `json:"msg"`
}

type stooqPreviewPayload struct {
	Ticker          string               `json:"ticker"`
	First           string               `json:"first"`
	Last            string               `json:"last"`
	RetentionStart  string               `json:"retentionStart"`
	Splits          []stooqSplitPayload  `json:"splits"`
	SkippedSplits   []stooqSplitPayload  `json:"skippedSplits"`
	Days            []stooqDayPayload    `json:"days"`
	ExistingOutside []string             `json:"existingOutside"`
	Samples         []priceCreatePayload `json:"samples"`
	Errors          []stooqErrorPayload  `json:"errors"`
	ErrorCount      int                  `json:"errorCount"`
}

// mapSlice converts each item. The result is never nil, so that an empty list is [] in JSON.
func mapSlice[T, P any](items []T, convert func(T) P) []P {
	out := make([]P, len(items))
	for i, item := range items {
		out[i] = convert(item)
	}
	return out
}

func toStooqPreviewPayload(p marketdata.StooqPreview) stooqPreviewPayload {
	formatDay := func(t time.Time) string { return t.Format(timeLayout) }
	toSplit := func(s marketdata.Split) stooqSplitPayload {
		return stooqSplitPayload{Date: formatDay(s.Date), From: s.From, To: s.To}
	}
	return stooqPreviewPayload{
		Ticker:         p.Ticker,
		First:          formatDay(p.First),
		Last:           formatDay(p.Last),
		RetentionStart: formatDay(p.RetentionStart),
		Splits:         mapSlice(p.Splits, toSplit),
		SkippedSplits:  mapSlice(p.SkippedSplits, toSplit),
		Days: mapSlice(p.Days, func(d marketdata.StooqDay) stooqDayPayload {
			return stooqDayPayload{Date: formatDay(d.Point.Time), Exists: d.Exists}
		}),
		ExistingOutside: mapSlice(p.ExistingOutside, formatDay),
		Samples: mapSlice(stooqSampleDays(p), func(d marketdata.StooqDay) priceCreatePayload {
			pt := d.Point
			return priceCreatePayload{Time: formatDay(pt.Time), Open: pt.Open, High: pt.High, Low: pt.Low, Close: pt.Close, Volume: pt.Volume}
		}),
		Errors: mapSlice(p.Errors[:min(len(p.Errors), maxStooqErrors)], func(e importer.StooqRowError) stooqErrorPayload {
			return stooqErrorPayload{Line: e.Line, Msg: e.Msg}
		}),
		ErrorCount: len(p.Errors),
	}
}

// stooqSampleDays returns the first and the last days that can be imported, each day once.
func stooqSampleDays(p marketdata.StooqPreview) []marketdata.StooqDay {
	var days []marketdata.StooqDay
	for _, d := range p.Days {
		if !d.Exists && !d.Point.Time.Before(p.RetentionStart) {
			days = append(days, d)
		}
	}
	if len(days) <= 2*stooqSamples {
		return days
	}
	return slices.Concat(days[:stooqSamples], days[len(days)-stooqSamples:])
}

// stooqUpload reads the uploaded file of the form. It answers the error itself and reports false when the caller must
// stop. The caller closes the file.
func stooqUpload(w http.ResponseWriter, r *http.Request) (multipart.File, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxStooqUpload)
	//nolint:gosec // G120: body is bounded by http.MaxBytesReader above; gosec taint analysis does not track the r.Body reassignment
	if err := r.ParseMultipartForm(maxStooqUpload); err != nil {
		http.Error(w, "unable to parse multipart form: "+err.Error(), http.StatusBadRequest)
		return nil, false
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "unable to get uploaded file: "+err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return file, true
}

// requiredRange parses the two dates of a range. It answers the error itself and reports false when the caller must stop.
func requiredRange(w http.ResponseWriter, startValue, endValue string) (start, end time.Time, ok bool) {
	if startValue == "" || endValue == "" {
		http.Error(w, "start and end dates are required", http.StatusBadRequest)
		return time.Time{}, time.Time{}, false
	}
	start, err := time.Parse(timeLayout, startValue)
	if err != nil {
		http.Error(w, "invalid start date: "+err.Error(), http.StatusBadRequest)
		return time.Time{}, time.Time{}, false
	}
	end, err = time.Parse(timeLayout, endValue)
	if err != nil {
		http.Error(w, "invalid end date: "+err.Error(), http.StatusBadRequest)
		return time.Time{}, time.Time{}, false
	}
	return start, end, true
}

// writePriceRangeError answers an error of the Stooq import or of the range delete.
func writePriceRangeError(w http.ResponseWriter, action string, err error) {
	var verr marketdata.ValidationError
	if errors.As(err, &verr) || errors.Is(err, importer.ErrStooqFormat) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Error(w, fmt.Sprintf("unable to %s: %s", action, err.Error()), http.StatusInternalServerError)
}

// writeStooqResult answers the result of a store call with a Stooq file.
func writeStooqResult(w http.ResponseWriter, action string, body any, found bool, err error) {
	if err != nil {
		writePriceRangeError(w, action, err)
		return
	}
	if !found {
		http.Error(w, "instrument not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		http.Error(w, "error encoding JSON: "+err.Error(), http.StatusInternalServerError)
	}
}

// PreviewStooq tells what an import of the uploaded Stooq file would do, without storing anything.
func (h *Handler) PreviewStooq(symbol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, ok := stooqUpload(w, r)
		if !ok {
			return
		}
		defer func() { _ = file.Close() }()

		preview, found, err := h.Store.PreviewStooq(r.Context(), symbol, file)
		writeStooqResult(w, "preview the Stooq file", toStooqPreviewPayload(preview), found, err)
	})
}

// ImportStooq stores the days of the uploaded Stooq file that have no price yet. The form fields "start" and "end"
// (YYYY-MM-DD, both included) bound the range.
func (h *Handler) ImportStooq(symbol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, ok := stooqUpload(w, r)
		if !ok {
			return
		}
		defer func() { _ = file.Close() }()
		start, end, ok := requiredRange(w, r.FormValue("start"), r.FormValue("end"))
		if !ok {
			return
		}

		added, found, err := h.Store.ImportStooq(r.Context(), symbol, file, start, end)
		writeStooqResult(w, "import the Stooq file", map[string]int{"added": added}, found, err)
	})
}

// DeletePrices deletes the prices of a date range. The query parameters "start" and "end" (YYYY-MM-DD, both included)
// are required.
func (h *Handler) DeletePrices(symbol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := h.instrumentID(w, r, symbol); !ok {
			return
		}
		query := r.URL.Query()
		start, end, ok := requiredRange(w, query.Get("start"), query.Get("end"))
		if !ok {
			return
		}
		if err := h.Store.DeletePricesInRange(r.Context(), symbol, start, end); err != nil {
			writePriceRangeError(w, "delete the prices", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
