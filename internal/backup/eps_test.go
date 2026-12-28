package backup

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/marketdata"
)

func epsPoint(date string, basic, diluted float64) marketdata.EPSPoint {
	return marketdata.EPSPoint{Time: getDate(date), Basic: basic, Diluted: diluted}
}

// addEPS stores EPS values as the API does: it creates the series for any symbol.
func (s scheduleTestStores) addEPS(t *testing.T, symbol string, points ...marketdata.EPSPoint) {
	t.Helper()
	if err := s.marketdata.RegisterEPSSeries(t.Context(), symbol); err != nil {
		t.Fatal(err)
	}
	if err := s.marketdata.IngestEPSBulk(t.Context(), symbol, points); err != nil {
		t.Fatal(err)
	}
}

// eps returns the stored values of the symbols, without the adjustment for splits.
func (s scheduleTestStores) eps(t *testing.T, symbols ...string) []marketdata.EPSRecord {
	t.Helper()
	var all []marketdata.EPSRecord
	for _, symbol := range symbols {
		records, err := s.marketdata.EPSHistory(t.Context(), symbol, time.Time{}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, records...)
	}
	return all
}

func TestBackupRoundTrip_EPS(t *testing.T) {
	b := newBook(t)
	ctx := t.Context()
	stock := func(symbol string) uint {
		return b.id(b.s.marketdata.CreateInstrument(ctx, marketdata.Instrument{Symbol: symbol, Name: symbol, Currency: currency.USD, Type: "stock"}))
	}
	split := stock("SPLIT")
	b.id(b.s.marketdata.CreateSplit(ctx, marketdata.Split{InstrumentID: split, Date: getDate("2024-06-01"), From: 1, To: 10}))
	b.s.addEPS(t, "SPLIT", epsPoint("2024-03-31", 20, 19.5), epsPoint("2024-06-30", -2.1, -2.1), epsPoint("2024-09-30", 0, 0))
	b.s.addEPS(t, "AAA", epsPoint("2024-03-31", 1.5, 1.4)) // entered by hand for an instrument without a type
	gone := stock("GONE")
	b.s.addEPS(t, "GONE", epsPoint("2023-12-31", 3, 2.9))
	b.deleteInstrument(gone)
	stock("EMPTY")

	symbols := []string{"AAPL", "SPLIT", "AAA", "GONE", "EMPTY"} // the target has values of AAPL, which must go
	want := b.s.eps(t, symbols...)
	if len(want) != 5 {
		t.Fatalf("got the values %+v, want 5", want)
	}

	target := newRestoreTarget(t)
	if len(target.eps(t, "AAPL")) == 0 {
		t.Fatal("the target has no EPS values before the restore")
	}
	source := b.s
	for _, round := range []string{"first", "second"} {
		if err := target.restoreFile(t, source.backup(t)); err != nil {
			t.Fatalf("%s restore: %v", round, err)
		}
		if diff := cmp.Diff(want, target.eps(t, symbols...)); diff != "" {
			t.Errorf("the %s restore changed the EPS values (-original +restored):\n%s", round, diff)
		}
		source = target
	}

	// The restored split still adjusts the values
	adjusted, err := target.marketdata.AdjustedEPSHistory(ctx, "SPLIT", time.Time{}, time.Time{})
	if err != nil || len(adjusted) != 3 || adjusted[0].Basic != 2 {
		t.Errorf("got the adjusted values %+v and error %v, want 2 as the first one", adjusted, err)
	}
	instruments, err := target.marketdata.ListInstruments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, inst := range instruments {
		if inst.Symbol == "GONE" {
			t.Error("the deleted instrument is back")
		}
	}
	if err := target.marketdata.IngestEPS(ctx, "EMPTY", epsPoint("2024-03-31", 1, 1)); err != nil {
		t.Errorf("the restored stock without values takes no value: %v", err)
	}
}

func TestImport_NoEPSFile(t *testing.T) {
	s := newRestoreTarget(t)
	if err := s.restoreFile(t, oldBackup); err != nil {
		t.Fatal(err)
	}
	if got := s.eps(t, "AAPL"); len(got) != 0 {
		t.Errorf("got the EPS values %+v, want none: the backup has none", got)
	}
}

func TestImportDamagedEPS(t *testing.T) {
	const valid = `{"symbol":"AAPL","time":"2024-03-31T00:00:00Z","basic":1.5,"diluted":1.4}`
	s := newRestoreTarget(t)
	before := s.snapshot(t)
	for _, tc := range []struct {
		name, content, wantText string
	}{
		{"cut off", `[` + valid, "failed to decode eps_history.json"},
		{"value that is no number", `[{"symbol":"AAPL","time":"2024-03-31T00:00:00Z","basic":"x","diluted":1}]`, "failed to decode eps_history.json"},
		{"value that is too large", `[{"symbol":"AAPL","time":"2024-03-31T00:00:00Z","basic":1e999,"diluted":1}]`, "failed to decode eps_history.json"},
		{"time that is no time", `[{"symbol":"AAPL","time":"2024-03-99","basic":1,"diluted":1}]`, "failed to decode eps_history.json"},
		{"no symbol", `[` + valid + `,{"time":"2024-03-31T00:00:00Z","basic":1,"diluted":1}]`, "EPS value 2 has no symbol"},
		{"no time", `[{"symbol":"AAPL","basic":1,"diluted":1}]`, "EPS value 1 of AAPL has no time"},
		{"no basic value", `[{"symbol":"AAPL","time":"2024-03-31T00:00:00Z","diluted":1}]`, "EPS value 1 of AAPL lacks the basic or the diluted value"},
		{"no diluted value", `[{"symbol":"AAPL","time":"2024-03-31T00:00:00Z","basic":1}]`, "EPS value 1 of AAPL lacks the basic or the diluted value"},
		{"two values at the same time", `[` + valid + `,{"symbol":"AAPL","time":"2024-03-31T02:00:00+02:00","basic":2,"diluted":2}]`, "AAPL has two EPS values at 2024-03-31T00:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := append(readZipEntries(t, oldBackup), zipEntry{name: epsHistoryFile, content: []byte(tc.content)})
			err := s.restoreFile(t, writeTestZip(t, zipBytes(t, entries)))
			if !errors.Is(err, ErrInvalidBackup) || !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("got error %v, want an ErrInvalidBackup with %q", err, tc.wantText)
			}
			s.checkUnchanged(t, before)
		})
	}
}
