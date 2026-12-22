package backup

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/internal/papertrading"
)

// paperMarket knows every instrument and has no prices: a backup needs no market data.
type paperMarket struct{}

func (paperMarket) Instrument(_ context.Context, id uint) (papertrading.Instrument, bool, error) {
	return papertrading.Instrument{ID: id, Currency: "CHF"}, true, nil
}
func (paperMarket) Closes(context.Context, string) ([]papertrading.Quote, error) { return nil, nil }
func (paperMarket) Rates(context.Context, string, string) ([]papertrading.Quote, error) {
	return nil, nil
}

func (paperMarket) SplitFactor(context.Context, uint) (papertrading.SplitFactor, error) {
	return func(_, _ time.Time) float64 { return 1 }, nil
}

func paperTrade(instrumentID uint, typ papertrading.TradeType, date string, quantity float64) papertrading.Trade {
	return papertrading.Trade{InstrumentID: instrumentID, Type: typ, Date: getDate(date), Quantity: quantity, Price: 108.2}
}

func (s scheduleTestStores) addScenario(t *testing.T, name string, trades ...papertrading.Trade) {
	t.Helper()
	in := papertrading.ScenarioTrades{Scenario: papertrading.Scenario{Name: name, Description: "about " + name}, Trades: trades}
	if err := s.paper.Restore(t.Context(), in); err != nil {
		t.Fatal(err)
	}
}

type namedTrade struct {
	Scenario, Symbol, Type, Date string
	Quantity, Price              float64
}

// paperTrades returns all trades with the names in place of the IDs. A deleted instrument has no symbol.
func (s scheduleTestStores) paperTrades(t *testing.T) []namedTrade {
	t.Helper()
	instruments, err := s.marketdata.ListInstruments(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	symbols := map[uint]string{}
	for _, inst := range instruments {
		symbols[inst.ID] = inst.Symbol
	}
	scenarios, err := s.paper.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []namedTrade
	for _, sc := range scenarios {
		if sc.Scenario.Description != "about "+sc.Scenario.Name {
			t.Errorf("scenario %q has the description %q", sc.Scenario.Name, sc.Scenario.Description)
		}
		for _, tr := range sc.Trades {
			out = append(out, namedTrade{
				sc.Scenario.Name, symbols[tr.InstrumentID], string(tr.Type), tr.Date.Format(time.DateOnly), tr.Quantity, tr.Price,
			})
		}
	}
	return out
}

func (s scheduleTestStores) backup(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(t.Context(), s.stores(), path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPaperTradingRoundTrip(t *testing.T) {
	b := newBook(t)
	b.deleteInstrument(b.newInstrument("GONE")) // a gap, so that the restore gives BBB another ID
	other := b.newInstrument("BBB")
	b.s.addScenario(t, "one", paperTrade(b.instrument, papertrading.Buy, "2024-01-10", 500/108.2), paperTrade(other, papertrading.Buy, "2024-01-11", 1))
	// more shares than held: a later split can cause it, and the backup must restore
	b.s.addScenario(t, "two", paperTrade(other, papertrading.Buy, "2024-01-10", 1), paperTrade(other, papertrading.Sell, "2024-01-12", 5))
	want := b.s.paperTrades(t)
	if len(want) != 4 {
		t.Fatalf("got %+v, want 4 trades", want)
	}

	target := newRestoreTarget(t) // with an old scenario
	if err := target.restoreFile(t, b.s.backup(t)); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, target.paperTrades(t)); diff != "" {
		t.Errorf("the restore changed the trades (-original +restored):\n%s", diff)
	}
}

func TestPaperTradingRestore_DeletedInstrument(t *testing.T) {
	b := newBook(t)
	onlyPaper := b.newInstrument("BBB")
	b.buy("buy", "2020-08-24", 1, 300)
	b.s.addScenario(t, "one", paperTrade(b.instrument, papertrading.Buy, "2024-01-10", 1),
		paperTrade(onlyPaper, papertrading.Buy, "2024-01-10", 1), paperTrade(onlyPaper, papertrading.Buy, "2024-01-11", 1))
	b.deleteInstrument(b.instrument)
	b.deleteInstrument(onlyPaper)

	target := newRestoreTarget(t)
	if err := target.restoreFile(t, b.s.backup(t)); err != nil {
		t.Fatal(err)
	}
	scenarios, err := target.paper.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	positions, err := target.accounting.ListAllPositions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 1 || len(scenarios[0].Trades) != 3 || len(positions) != 1 {
		t.Fatalf("got %+v and positions %+v, want 3 trades and a position", scenarios, positions)
	}
	ids := []uint{}
	for _, tr := range scenarios[0].Trades {
		ids = append(ids, tr.InstrumentID)
	}
	if ids[0] != positions[0].InstrumentID || ids[1] == ids[0] || ids[1] == 0 || ids[2] != ids[1] {
		t.Errorf("got the instruments %v, want the one %d of the position, then twice another one", ids, positions[0].InstrumentID)
	}
}

func TestPaperTradingRestore_OldBackup(t *testing.T) {
	target := newRestoreTarget(t)
	if err := target.restoreFile(t, oldBackup); err != nil {
		t.Fatal(err)
	}
	if got := target.paperTrades(t); len(got) != 0 {
		t.Errorf("got %+v, want no trades", got)
	}
}

func TestPaperTradingWithoutStore(t *testing.T) {
	s := newRestoreTarget(t)
	stores := s.stores()
	stores.PaperTrading = nil
	path := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(t.Context(), stores, path); err != nil {
		t.Fatal(err)
	}
	if err := Import(t.Context(), stores, path, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLoadBackup_PaperTrading(t *testing.T) {
	valid := func() scenarioV1 {
		return scenarioV1{Name: "a", Trades: []paperTradeV1{{InstrumentID: 1, Type: "buy", Date: "2024-01-10", Quantity: 1, Price: 100}}}
	}
	change := func(edit func(tr *paperTradeV1)) []scenarioV1 {
		sc := valid()
		edit(&sc.Trades[0])
		return []scenarioV1{sc}
	}
	for _, tc := range []struct {
		name      string
		scenarios []scenarioV1
		wantText  string // empty for no error
	}{
		{"valid", []scenarioV1{valid()}, ""},
		{"unknown type", change(func(tr *paperTradeV1) { tr.Type = "gift" }), `the unknown type "gift"`},
		{"quantity 0", change(func(tr *paperTradeV1) { tr.Quantity = 0 }), "the invalid quantity 0"},
		{"price too large", change(func(tr *paperTradeV1) { tr.Price = 1e13 }), "the invalid price 1e+13"},
		{"bad date", change(func(tr *paperTradeV1) { tr.Date = "2024-01-10T00:00:00Z" }), "the invalid date"},
		{"date before 1900", change(func(tr *paperTradeV1) { tr.Date = "0201-01-10" }), "the invalid date"},
		{"date in the future", change(func(tr *paperTradeV1) { tr.Date = "2999-01-10" }), "the invalid date"},
		{"no instrument", change(func(tr *paperTradeV1) { tr.InstrumentID = 0 }), "no instrument"},
		{"empty name", []scenarioV1{{}}, "scenario 1 has no name"},
		{"duplicate name", []scenarioV1{valid(), valid()}, `two scenarios have the name "a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content, err := json.Marshal(tc.scenarios)
			if err != nil {
				t.Fatal(err)
			}
			entries := append(readZipEntries(t, oldBackup), zipEntry{name: paperTradingFile, content: content})
			zipFile := writeTestZip(t, zipBytes(t, entries))
			target := newRestoreTarget(t)
			before := target.snapshot(t)
			err = target.restoreFile(t, zipFile)
			if tc.wantText == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidBackup) || !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("got error %v, want an ErrInvalidBackup with %q", err, tc.wantText)
			}
			target.checkUnchanged(t, before)
		})
	}
}
