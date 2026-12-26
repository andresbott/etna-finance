package tasks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
	"github.com/andresbott/etna/internal/taskrunner"
)

// The import tasks run in a synctest bubble, so a wait of an hour takes no time. The clock of a bubble starts on Saturday,
// 2000-01-01, at midnight UTC. The import of 7 days then covers Sunday, 1999-12-26, to Saturday, with five trading days.
var lastWeek = []string{"1999-12-27", "1999-12-28", "1999-12-29", "1999-12-30", "1999-12-31"}

func day(s string) time.Time {
	d, err := time.Parse(dateFmt, s)
	if err != nil {
		panic(err)
	}
	return d
}

// answer is what the fake service returns to one request: the points of some days, or an error.
type answer struct {
	takes time.Duration
	days  []string
	err   error
}

// importCase is one run of an import task against a fake service.
type importCase struct {
	name    string
	stored  []string            // the days that AAA and CHF/EUR already have, with the value 1
	answers map[string][]answer // by symbol or currency, in order; the last one repeats. The values are 10
	damage  func(db *gorm.DB)   // breaks the database before the task starts
	timeout time.Duration       // of the context of the task, 0 for none
	runs    int                 // how often the task runs, 0 for once

	want       []string            // the requests and the log lines, in order
	wantErr    string              // of the last run
	wantStored map[string][]string // by symbol or currency: the days with their value
}

// importEnv is the store, the fake service and the task log of one case. It writes down each request and each log line.
type importEnv struct {
	store   *marketdata.Store
	answers map[string][]answer
	start   time.Time

	mu      sync.Mutex
	running bool // the log lines of the runner itself do not count
	lines   []string
}

func (e *importEnv) add(line string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		e.lines = append(e.lines, line)
	}
}

func (e *importEnv) setRunning(running bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running = running
}

// Append makes the environment the log sink of the task runner.
func (e *importEnv) Append(_ context.Context, _ uuid.UUID, level, msg string) error {
	e.add(level + " " + msg)
	return nil
}

func (e *importEnv) next(key, request string) ([]string, error) {
	e.add(fmt.Sprintf("fetch %s after %v", request, time.Since(e.start)))
	all := e.answers[key]
	if len(all) == 0 {
		return nil, nil
	}
	if len(all) > 1 {
		e.answers[key] = all[1:]
	}
	time.Sleep(all[0].takes)
	return all[0].days, all[0].err
}

func (e *importEnv) FetchDailyPrices(_ context.Context, symbol string, start, end time.Time) ([]importer.PricePoint, error) {
	days, err := e.next(symbol, fmt.Sprintf("%s %s to %s", symbol, start.Format(dateFmt), end.Format(dateFmt)))
	var out []importer.PricePoint
	for _, d := range days {
		out = append(out, importer.PricePoint{Time: day(d), Open: 9, High: 11, Low: 8, Close: 10, Volume: 5})
	}
	return out, err
}

func (e *importEnv) FetchDailyRates(_ context.Context, main, secondary string, start, end time.Time) ([]importer.RatePoint, error) {
	days, err := e.next(secondary, fmt.Sprintf("%s/%s %s to %s", main, secondary, start.Format(dateFmt), end.Format(dateFmt)))
	var out []importer.RatePoint
	for _, d := range days {
		out = append(out, importer.RatePoint{Time: day(d), Rate: 10})
	}
	return out, err
}

func (e *importEnv) FetchEPS(_ context.Context, symbol string) ([]importer.EPSPoint, error) {
	days, err := e.next(symbol, symbol)
	var out []importer.EPSPoint
	for _, d := range days {
		out = append(out, importer.EPSPoint{Time: day(d), Basic: 10, Diluted: 9})
	}
	return out, err
}

// newImportEnv returns the environment of a case, with a database of its own: the stocks AAA and BBB and the pair CHF/EUR.
func newImportEnv(t *testing.T, tc importCase) *importEnv {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if conn, err := db.DB(); err == nil {
			_ = conn.Close()
		}
	})
	store, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, symbol := range []string{"AAA", "BBB"} {
		if _, err := store.CreateInstrument(ctx, marketdata.Instrument{Symbol: symbol, Name: symbol, Currency: currency.USD, Type: "Stock"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.RegisterPair(ctx, "CHF", "EUR"); err != nil {
		t.Fatal(err)
	}
	var prices []marketdata.PricePoint
	var rates []marketdata.RatePoint
	var eps []marketdata.EPSPoint
	for _, d := range tc.stored {
		prices = append(prices, marketdata.PricePoint{Time: day(d), Open: 1, High: 1, Low: 1, Close: 1, Volume: 1})
		rates = append(rates, marketdata.RatePoint{Time: day(d), Rate: 1})
		eps = append(eps, marketdata.EPSPoint{Time: day(d), Basic: 1, Diluted: 1})
	}
	if err := errors.Join(
		store.IngestPricesBulk(ctx, "AAA", prices), store.IngestRatesBulk(ctx, "CHF", "EUR", rates), store.IngestEPSBulk(ctx, "AAA", eps),
	); err != nil {
		t.Fatal(err)
	}
	if tc.damage != nil {
		tc.damage(db)
	}
	return &importEnv{store: store, answers: tc.answers, start: time.Now()}
}

// run runs a task in a task runner, like the server does, and returns its error.
func (e *importEnv) run(t *testing.T, timeout time.Duration, task func(context.Context) error) error {
	t.Helper()
	runner, err := taskrunner.NewRunner(taskrunner.Cfg{LogSink: e})
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	runner.RegisterTask(func(ctx context.Context) error {
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		e.setRunning(true)
		err := task(ctx)
		e.setRunning(false)
		result <- err
		return err
	}, "import", 0)
	runner.Start()
	if _, err := runner.AddRun("import"); err != nil {
		t.Fatal(err)
	}
	err = <-result
	_ = runner.Shutdown(t.Context())
	return err
}

// readStored returns the stored days of a symbol or currency, with their value.
type readStored func(ctx context.Context, store *marketdata.Store, key string) ([]string, error)

func storedPrices(ctx context.Context, store *marketdata.Store, symbol string) ([]string, error) {
	records, err := store.PriceHistory(ctx, symbol, time.Time{}, time.Time{})
	var out []string
	for _, r := range records {
		out = append(out, fmt.Sprintf("%s %v", r.Time.UTC().Format(dateFmt), r.Close))
	}
	return out, err
}

func storedRates(ctx context.Context, store *marketdata.Store, secondary string) ([]string, error) {
	records, err := store.RateHistory(ctx, "CHF", secondary, time.Time{}, time.Time{})
	var out []string
	for _, r := range records {
		out = append(out, fmt.Sprintf("%s %v", r.Time.UTC().Format(dateFmt), r.Rate))
	}
	return out, err
}

func storedEPS(ctx context.Context, store *marketdata.Store, symbol string) ([]string, error) {
	records, err := store.EPSHistory(ctx, symbol, time.Time{}, time.Time{})
	var out []string
	for _, r := range records {
		out = append(out, fmt.Sprintf("%s %v", r.Time.UTC().Format(dateFmt), r.Basic))
	}
	return out, err
}

// testImport runs each case in its own bubble and compares the requests, the log, the error and the stored data.
func testImport(t *testing.T, cases []importCase, newTask func(*importEnv) func(context.Context) error, read readStored) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				env := newImportEnv(t, tc)
				var err error
				for range max(tc.runs, 1) {
					err = env.run(t, tc.timeout, newTask(env))
				}
				got := ""
				if err != nil {
					got = err.Error()
				}
				if got != tc.wantErr {
					t.Errorf("got error %q, want %q", got, tc.wantErr)
				}
				if !slices.Equal(env.lines, tc.want) {
					t.Errorf("got requests and log lines:\n%q\nwant:\n%q", env.lines, tc.want)
				}
				for key, want := range tc.wantStored {
					if got, err := read(t.Context(), env.store, key); err != nil || !slices.Equal(got, want) {
						t.Errorf("got stored days %q of %s (error %v), want %q", got, key, err, want)
					}
				}
			})
		})
	}
}

// testLogger runs a task with a logger, and compares the lines of the logger. Every line must name the task.
func testLogger(t *testing.T, tc importCase, taskName string, newTask func(*importEnv, *slog.Logger) func(context.Context) error) {
	t.Helper()
	t.Run(tc.name, func(t *testing.T) {
		var out bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		}}))
		synctest.Test(t, func(t *testing.T) {
			env := newImportEnv(t, tc)
			_ = env.run(t, 0, newTask(env, logger)) // testImport checks the error
		})
		want := strings.ReplaceAll(strings.Join(tc.want, "\n"), "TASK", "component=tasks task="+taskName) + "\n"
		if out.String() != want {
			t.Errorf("got the lines:\n%s\nwant:\n%s", out.String(), want)
		}
	})
}

// failWrites lets every insert fail.
func failWrites(db *gorm.DB) {
	_ = db.Callback().Create().Before("gorm:create").Register("test:refuse", func(tx *gorm.DB) { _ = tx.AddError(errors.New("write failed")) })
}

// failRead lets one query fail: the n-th after the start of the task.
func failRead(n int) func(db *gorm.DB) {
	return func(db *gorm.DB) {
		_ = db.Callback().Query().Before("gorm:query").Register("test:refuse", func(tx *gorm.DB) {
			if n--; n == 0 {
				_ = tx.AddError(errors.New("read failed"))
			}
		})
	}
}

// weekdays returns the days from Monday to Friday, from first up to last.
func weekdays(first, last string) []string {
	var out []string
	for d := day(first); !d.After(day(last)); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append(out, d.Format(dateFmt))
		}
	}
	return out
}

// withValue returns the stored form of some days.
func withValue(value string, days []string) []string {
	out := make([]string, len(days))
	for i, d := range days {
		out[i] = d + " " + value
	}
	return out
}

func TestImportTasks_storeAndClient(t *testing.T) {
	const (
		noStore    = "market data store is required"
		noImporter = "no market data importer configured — set API key via ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0 or config file"
		noFX       = `no FX importer configured — set MarketDataImporters.FXProvider to "frankfurter", or set a Massive API key via ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0`
	)
	store := newImportEnv(t, importCase{}).store
	client := &importEnv{}
	pairs := []string{"EUR"}
	for _, tc := range []struct {
		name string
		task func(context.Context) error
		want string
	}{
		{"financial import without a store", NewFinancialImportTaskFn(nil, client, nil, nil), noStore},
		{"financial import without a client", NewFinancialImportTaskFn(store, nil, nil, nil), noImporter},
		{"financial backfill without a store", NewFinancialBackfillTaskFn(nil, nil, client, nil, nil), noStore},
		{"financial backfill without a client", NewFinancialBackfillTaskFn(store, nil, nil, nil, nil), noImporter},
		{"fx import without a store", NewFXImportTaskFn(nil, "CHF", pairs, client), noStore},
		{"fx import without a client", NewFXImportTaskFn(store, "CHF", pairs, nil), noFX},
		{"fx backfill without a store", NewFXBackfillTaskFn(nil, nil, "CHF", pairs, client), noStore},
		{"fx backfill without a client", NewFXBackfillTaskFn(store, nil, "CHF", pairs, nil), noFX},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.task(t.Context()); err == nil || err.Error() != tc.want {
				t.Errorf("got error %v, want %q", err, tc.want)
			}
		})
	}
}
