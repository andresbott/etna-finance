package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

// fakeSplitsClient answers FetchSplits by symbol and writes each request into the log of the environment.
type fakeSplitsClient struct {
	env     *importEnv
	points  map[string][]importer.SplitPoint
	errs    map[string]error
	onFetch func() // called on each fetch, if set
}

func (f *fakeSplitsClient) FetchSplits(_ context.Context, symbol string) ([]importer.SplitPoint, error) {
	f.env.add("fetch splits " + symbol)
	if f.onFetch != nil {
		f.onFetch()
	}
	return f.points[symbol], f.errs[symbol]
}

// changes collects the calls of the onChange function.
type changes struct{ ids []uint }

func (c *changes) fn(_ context.Context, id uint) error {
	c.ids = append(c.ids, id)
	return nil
}

var splitOf4 = []importer.SplitPoint{{Date: day("1999-06-01"), From: 1, To: 4}}

// runSplitSync runs syncSplits in a task runner, as the server does, and returns its error.
func runSplitSync(t *testing.T, env *importEnv, client importer.SplitsClient, onChange SplitsChangedFunc) error {
	t.Helper()
	return env.run(t, 0, func(ctx context.Context) error { return syncSplits(ctx, env.store, client, onChange) })
}

func TestSyncSplits_CallsOnChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		client := &fakeSplitsClient{env: env, points: map[string][]importer.SplitPoint{"AAA": splitOf4}}
		var got changes
		if err := runSplitSync(t, env, client, got.fn); err != nil {
			t.Fatal(err)
		}
		insts, _ := env.store.ListInstruments(t.Context())
		aaa := insts[0].ID
		if insts[0].Symbol != "AAA" || !slices.Equal(got.ids, []uint{aaa}) {
			t.Errorf("onChange got %v, want once with the ID %d of AAA", got.ids, aaa)
		}
		stored, err := env.store.ListSplits(t.Context(), aaa)
		if err != nil || len(stored) != 1 || stored[0].From != 1 || stored[0].To != 4 || !stored[0].Date.Equal(day("1999-06-01")) {
			t.Errorf("got stored splits %+v (error %v)", stored, err)
		}
	})
}

// The recompute runs on every sync for each instrument with splits, also when nothing changed, so that a recompute that
// failed or never ran is done again. An instrument without splits is not recomputed.
func TestSyncSplits_RecomputesEveryRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		client := &fakeSplitsClient{env: env, points: map[string][]importer.SplitPoint{"AAA": splitOf4}}
		var got changes
		for range 2 {
			if err := runSplitSync(t, env, client, got.fn); err != nil {
				t.Fatal(err)
			}
		}
		insts, _ := env.store.ListInstruments(t.Context())
		aaa := insts[0].ID
		if !slices.Equal(got.ids, []uint{aaa, aaa}) {
			t.Errorf("onChange got %v, want AAA (ID %d) on both runs", got.ids, aaa)
		}
		if n := slices.Index(env.lines, "INFO splits sync: AAA — splits changed"); n < 0 || slices.Contains(env.lines[n+1:], env.lines[n]) {
			t.Errorf("got log lines %q, want the change logged on the first run only", env.lines)
		}
	})
}

// An instrument with a stored split is recomputed also when the fetch of its splits fails.
func TestSyncSplits_RecomputesAfterFetchError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		insts, _ := env.store.ListInstruments(t.Context())
		aaa := insts[0].ID
		if _, err := env.store.CreateSplit(t.Context(), marketdata.Split{InstrumentID: aaa, Date: day("1999-06-01"), From: 1, To: 2}); err != nil {
			t.Fatal(err)
		}
		client := &fakeSplitsClient{env: env, errs: map[string]error{"AAA": errors.New("HTTP 403 not authorized")}}
		var got changes
		if err := runSplitSync(t, env, client, got.fn); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.ids, []uint{aaa}) {
			t.Errorf("onChange got %v, want AAA (ID %d)", got.ids, aaa)
		}
	})
}

// A cancelled sync stops: it does not log the instruments that remain as failed.
func TestSyncSplits_StopsWhenCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		var cancel context.CancelFunc
		client := &fakeSplitsClient{env: env, errs: map[string]error{"AAA": context.Canceled}}
		client.onFetch = func() { cancel() }
		err := env.run(t, 0, func(ctx context.Context) error {
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			return syncSplits(ctx, env.store, client, nil)
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("got error %v, want context.Canceled", err)
		}
		for _, l := range env.lines {
			if strings.Contains(l, "BBB") {
				t.Errorf("got log lines %q, want nothing of BBB", env.lines)
				break
			}
		}
	})
}

func TestSyncSplits_FetchErrorContinues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		client := &fakeSplitsClient{
			env:    env,
			points: map[string][]importer.SplitPoint{"BBB": splitOf4},
			errs:   map[string]error{"AAA": errors.New("HTTP 403 not authorized")},
		}
		var got changes
		if err := runSplitSync(t, env, client, got.fn); err != nil {
			t.Fatalf("a failed fetch must not fail the sync: %v", err)
		}
		want := []string{
			"fetch splits AAA",
			"ERROR splits sync: skip AAA — fetch failed: HTTP 403 not authorized",
			"fetch splits BBB",
			"INFO splits sync: BBB — splits changed",
		}
		if !slices.Equal(env.lines, want) {
			t.Errorf("got log lines:\n%q\nwant:\n%q", env.lines, want)
		}
		insts, _ := env.store.ListInstruments(t.Context())
		stored, _ := env.store.ListSplits(t.Context(), insts[1].ID)
		if len(stored) != 1 || !slices.Equal(got.ids, []uint{insts[1].ID}) {
			t.Errorf("BBB: stored %+v, onChange %v", stored, got.ids)
		}
	})
}

func TestSyncSplits_DropsBadRatios(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		bad := []importer.SplitPoint{
			{Date: day("1999-06-01"), From: 0, To: 4},
			{Date: day("1999-06-02"), From: 4, To: 0},
			{Date: day("1999-06-03"), From: 2, To: 2},
		}
		client := &fakeSplitsClient{env: env, points: map[string][]importer.SplitPoint{"AAA": bad}}
		var got changes
		if err := runSplitSync(t, env, client, got.fn); err != nil {
			t.Fatal(err)
		}
		insts, _ := env.store.ListInstruments(t.Context())
		stored, _ := env.store.ListSplits(t.Context(), insts[0].ID)
		if len(stored) != 0 || len(got.ids) != 0 {
			t.Errorf("bad ratios were stored: %+v, onChange %v", stored, got.ids)
		}
	})
}

func TestSyncSplits_OnChangeErrorIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		client := &fakeSplitsClient{env: env, points: map[string][]importer.SplitPoint{"AAA": splitOf4}}
		fail := func(context.Context, uint) error { return errors.New("recompute broke") }
		if err := runSplitSync(t, env, client, fail); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(env.lines, "ERROR splits sync: AAA — recompute failed: recompute broke") {
			t.Errorf("got log lines %q, want the recompute failure", env.lines)
		}
	})
}

func TestSyncSplits_NilClientSkips(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		if err := runSplitSync(t, env, nil, nil); err != nil {
			t.Fatal(err)
		}
		if len(env.lines) != 0 {
			t.Errorf("got log lines %q, want none", env.lines)
		}
	})
}

func TestSyncSplits_ListInstrumentsFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{damage: failRead(1)})
		client := &fakeSplitsClient{env: env}
		err := runSplitSync(t, env, client, nil)
		if err == nil || err.Error() != "list instruments: read failed" {
			t.Errorf("got error %v", err)
		}
	})
}

func TestFinancialImport_SyncsSplitsBeforePrices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{answers: map[string][]answer{"AAA": {{days: lastWeek[:1]}}}})
		splits := &fakeSplitsClient{env: env}
		task := NewFinancialImportTaskFn(env.store, env, splits, nil)
		if err := env.run(t, 0, task); err != nil {
			t.Fatal(err)
		}
		var calls []string
		for _, l := range env.lines {
			if len(l) > 5 && l[:5] == "fetch" {
				calls = append(calls, l)
			}
		}
		want := []string{
			"fetch splits AAA", "fetch splits BBB",
			fmt.Sprintf("fetch AAA 1999-12-26 to 2000-01-02 after %v", time.Duration(0)),
			fmt.Sprintf("fetch BBB 1999-12-26 to 2000-01-02 after %v", time.Duration(0)),
		}
		if !slices.Equal(calls, want) {
			t.Errorf("got call order %q, want %q", calls, want)
		}
	})
}

func TestFinancialBackfill_SyncsSplitsBeforePrices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := newImportEnv(t, importCase{})
		splits := &fakeSplitsClient{env: env}
		task := NewFinancialBackfillTaskFn(env.store, nil, env, splits, nil)
		if err := env.run(t, 0, task); err != nil {
			t.Fatal(err)
		}
		if len(env.lines) < 3 || env.lines[1] != "fetch splits AAA" || env.lines[2] != "fetch splits BBB" {
			t.Errorf("got lines %q, want the split fetches right after the start line", env.lines)
		}
	})
}
