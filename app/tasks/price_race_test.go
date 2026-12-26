package tasks

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

// racingClient stores a candle of AAA while the task waits for its answer, like a Stooq import at the same time does. The
// answer has another candle of the same day, five hours later.
type racingClient struct {
	store  *marketdata.Store
	candle marketdata.PricePoint
}

func (c racingClient) FetchDailyPrices(ctx context.Context, symbol string, _, _ time.Time) ([]importer.PricePoint, error) {
	if symbol != "AAA" {
		return nil, nil
	}
	if err := c.store.IngestPrice(ctx, symbol, c.candle); err != nil {
		return nil, err
	}
	return []importer.PricePoint{{Time: c.candle.Time.Add(5 * time.Hour), Open: 9, High: 11, Low: 8, Close: 10, Volume: 5}}, nil
}

func TestPriceTasks_KeepADayStoredDuringTheFetch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		newTask func(store *marketdata.Store, client importer.Client) func(context.Context) error
		wantLog string
	}{
		{
			name: "import",
			newTask: func(store *marketdata.Store, client importer.Client) func(context.Context) error {
				return NewFinancialImportTaskFn(store, client, nil, nil)
			},
			wantLog: "INFO financial import: skip AAA — no new points (fetched 1, all already stored)",
		},
		{
			name: "backfill",
			newTask: func(store *marketdata.Store, client importer.Client) func(context.Context) error {
				return NewFinancialBackfillTaskFn(store, nil, client, nil, nil)
			},
			wantLog: "INFO financial backfill: skip AAA batch — no new points (fetched 1)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				env := newImportEnv(t, importCase{})
				candle := marketdata.PricePoint{Time: day("1999-12-30"), Open: 2, High: 4, Low: 1, Close: 3, Volume: 7}
				if err := env.run(t, 0, tc.newTask(env.store, racingClient{store: env.store, candle: candle})); err != nil {
					t.Fatal(err)
				}
				got, err := env.store.PriceHistory(t.Context(), "AAA", time.Time{}, time.Time{})
				if err != nil {
					t.Fatal(err)
				}
				want := []marketdata.PriceRecord{{Symbol: "AAA", Time: candle.Time, Open: 2, High: 4, Low: 1, Close: 3, Volume: 7}}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("stored prices mismatch (-want +got):\n%s", diff)
				}
				if !slices.Contains(env.lines, tc.wantLog) {
					t.Errorf("got log lines %q, want %q in them", env.lines, tc.wantLog)
				}
			})
		})
	}
}
