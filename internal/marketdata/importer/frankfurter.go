package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// DefaultFrankfurterBaseURL is the public Frankfurter API. It needs no API key.
const DefaultFrankfurterBaseURL = "https://api.frankfurter.dev"

const (
	frankfurterTimeout    = 30 * time.Second
	frankfurterMaxBody    = 10 << 20 // 10 MiB
	frankfurterDateLayout = "2006-01-02"
)

// errFrankfurterNoRows is returned for an answer without any row. Frankfurter gives it for a currency that the provider
// does not publish, and for an unknown provider.
var errFrankfurterNoRows = errors.New("no rates")

// FrankfurterCfg configures a FrankfurterClient.
type FrankfurterCfg struct {
	BaseURL    string       // without a trailing slash; empty means DefaultFrankfurterBaseURL
	Providers  string       // provider keys, separated by commas, e.g. "ecb"; empty means the blended rates of all providers
	HTTPClient *http.Client // nil means a client with a timeout of 30 seconds
}

// FrankfurterClient fetches daily exchange rates from the Frankfurter API (https://frankfurter.dev).
type FrankfurterClient struct {
	baseURL   string
	providers string
	http      *http.Client
}

func NewFrankfurterClient(cfg FrankfurterCfg) *FrankfurterClient {
	c := &FrankfurterClient{baseURL: cfg.BaseURL, providers: cfg.Providers, http: cfg.HTTPClient}
	if c.baseURL == "" {
		c.baseURL = DefaultFrankfurterBaseURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: frankfurterTimeout}
	}
	return c
}

// FetchDailyRates implements FXClient. It returns the rates of the days in [start, end), at 00:00 UTC, as
// "1 main = x secondary". A day without a rate, such as a weekend, has no point.
func (c *FrankfurterClient) FetchDailyRates(ctx context.Context, main, secondary string, start, end time.Time) ([]RatePoint, error) {
	if main == "" || secondary == "" {
		return nil, errors.New("frankfurter: main and secondary currency are required")
	}
	main, secondary = strings.ToUpper(main), strings.ToUpper(secondary)

	query := url.Values{
		"base":   {main},
		"quotes": {secondary},
		"from":   {start.UTC().Format(frankfurterDateLayout)},
		"to":     {end.UTC().Add(-time.Nanosecond).Format(frankfurterDateLayout)}, // to is inclusive, end is not
	}
	if c.providers != "" {
		query.Set("providers", c.providers)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v2/rates?"+query.Encode(), http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("frankfurter: %w", withoutAddress(err))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("frankfurter: %w", withoutAddress(err))
	}
	defer func() { _ = resp.Body.Close() }()

	body := io.LimitReader(resp.Body, frankfurterMaxBody)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, frankfurterStatusError(resp.StatusCode, body)
	}
	points, err := parseFrankfurterRates(body, secondary, start, end)
	if errors.Is(err, errFrankfurterNoRows) {
		return nil, fmt.Errorf("frankfurter: %w for %s/%s with Frankfurter.Providers %q: the provider is unknown or does not publish the pair",
			err, main, secondary, c.providers)
	}
	if err != nil {
		return nil, fmt.Errorf("frankfurter: %w", err)
	}
	return points, nil
}

// parseFrankfurterRates reads a JSON list of rates. It skips a row of another quote, with a bad date or rate, or outside
// [start, end): Frankfurter starts a range with the last earlier rate if the first day has none.
func parseFrankfurterRates(r io.Reader, quote string, start, end time.Time) ([]RatePoint, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, withoutAddress(err)
	}
	var rows []struct {
		Date  string  `json:"date"`
		Quote string  `json:"quote"`
		Rate  float64 `json:"rate"`
	}
	if json.Unmarshal(data, &rows) != nil {
		// Without the JSON error: it can quote a number of the answer, see hasStatusCode.
		return nil, errors.New("the answer is not a JSON list of rates")
	}
	if len(rows) == 0 {
		return nil, errFrankfurterNoRows
	}

	firstDay := start.UTC().Truncate(24 * time.Hour)
	var points []RatePoint
	for _, row := range rows {
		day, err := time.Parse(frankfurterDateLayout, row.Date)
		if err != nil || day.Before(firstDay) || !day.Before(end) {
			continue
		}
		if !strings.EqualFold(row.Quote, quote) || !isFinite(row.Rate) || row.Rate <= 0 {
			continue
		}
		points = append(points, RatePoint{Time: day, Rate: row.Rate})
	}
	slices.SortFunc(points, func(a, b RatePoint) int { return a.Time.Compare(b.Time) })
	return points, nil
}

// frankfurterStatusError returns an error with the status code and the message of Frankfurter, if there is one.
func frankfurterStatusError(code int, body io.Reader) error {
	text := fmt.Sprintf("frankfurter: %d %s", code, http.StatusText(code))
	var answer struct {
		Message string `json:"message"`
	}
	if json.NewDecoder(body).Decode(&answer) == nil && answer.Message != "" && !hasStatusCode(answer.Message) {
		text += ": " + answer.Message
	}
	return errors.New(text)
}

// hasStatusCode reports whether a text would look like a rate limit or a wrong API key or login. The callers search
// the whole text of an error for these codes, so only an answer with such a status may have them.
func hasStatusCode(text string) bool {
	return strings.Contains(text, "401") || strings.Contains(text, "429")
}

// withoutAddress reduces a connection error to its cause. The outer errors print the URL, host and port, and a port such
// as 4290 would look like a status code, see hasStatusCode.
func withoutAddress(err error) error {
	for _, ctxErr := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, ctxErr) {
			return ctxErr
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return errors.New("the host name lookup failed")
	}
	var urlErr *url.Error
	for errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}
	var opErr *net.OpError
	for errors.As(err, &opErr) && opErr.Err != nil {
		err = opErr.Err
	}
	if hasStatusCode(err.Error()) {
		return errors.New("the connection failed")
	}
	return err
}
