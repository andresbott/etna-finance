package backup

import (
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/andresbott/etna/internal/accounting"
)

// history makes random stock transactions of one instrument, and edits and deletes some of them. All prices are multiples
// of 4, so that no amount needs rounding when the quantities are quarters. Quantities in tenths have rounding errors.
type history struct {
	*book
	r       *rand.Rand
	parts   float64 // 4 for quantities in quarters, 10 for tenths
	small   bool    // some quantities are 0.0001 to 0.0004, or 0.0001 more
	symbol  string
	entries []historyEntry
}

// historyEntry is a transaction with the function that edits its quantity or its notes.
type historyEntry struct {
	id   uint
	tx   accounting.Transaction
	edit func(quantity *float64, notes *string) accounting.TransactionUpdate
}

func (h *history) quantity() float64 {
	quantity := float64(1+h.r.IntN(40)) / h.parts
	if !h.small {
		return quantity
	}
	switch h.r.IntN(3) {
	case 0:
		return float64(1+h.r.IntN(4)) / 10000
	case 1:
		return quantity + 0.0001
	default:
		return quantity
	}
}

func (h *history) price() float64 { return float64(4 * (1 + h.r.IntN(9))) }

// chosenLots selects shares of random lots of an account, and often all shares.
func (h *history) chosenLots(account uint) (selections []accounting.LotSelection, sum float64) {
	h.t.Helper()
	lots, err := h.s.accounting.ListLots(h.t.Context(), accounting.ListLotsOpts{AccountID: account, InstrumentID: h.instrument})
	h.ok(err)
	some := h.r.IntN(2) == 0
	h.r.Shuffle(len(lots), func(i, j int) { lots[i], lots[j] = lots[j], lots[i] })
	for _, lot := range lots {
		if some && len(selections) == 2 {
			break
		}
		if some {
			lot.Quantity = min(lot.Quantity, h.quantity())
		}
		if lot.Quantity > 0 {
			selections = append(selections, accounting.LotSelection{LotID: lot.ID, Quantity: lot.Quantity})
			sum += lot.Quantity
		}
	}
	return selections, sum
}

// enter adds a transaction. etna refuses some of them, mostly because there are not enough shares.
func (h *history) enter(number, kind int) {
	name, date, quantity := fmt.Sprintf("%s %02d", h.symbol, number), getDate("2024-01-01").AddDate(0, 0, h.r.IntN(365)), h.quantity()
	entry := historyEntry{}
	switch kind {
	case 0, 1:
		total := quantity * h.price()
		entry.tx = accounting.StockBuy{
			Description: name, Date: date, InvestmentAccountID: h.inv, CashAccountID: h.cash, InstrumentID: h.instrument,
			Quantity: quantity, TotalAmount: total, StockAmount: total,
		}
	case 2:
		entry.tx = accounting.StockGrant{Description: name, Date: date, AccountID: h.rsu, InstrumentID: h.instrument, Quantity: quantity, FairMarketValue: h.price()}
		entry.edit = func(q *float64, n *string) accounting.TransactionUpdate {
			return accounting.StockGrantUpdate{Quantity: q, Notes: n}
		}
	case 3, 4, 5:
		accounts := []uint{h.inv, h.inv2, h.rsu}
		h.r.Shuffle(3, func(i, j int) { accounts[i], accounts[j] = accounts[j], accounts[i] })
		_, quantity = h.chosenLots(accounts[0])
		entry.tx = accounting.StockTransfer{Description: name, Date: date, SourceAccountID: accounts[0], TargetAccountID: accounts[1], InstrumentID: h.instrument, Quantity: quantity}
		entry.edit = func(q *float64, n *string) accounting.TransactionUpdate {
			return accounting.StockTransferUpdate{Quantity: q, Notes: n}
		}
	case 6, 7:
		sell := accounting.StockSell{Description: name, Date: date, InvestmentAccountID: h.inv, CashAccountID: h.cash, InstrumentID: h.instrument}
		sell.LotSelections, sell.Quantity = h.chosenLots(h.inv)
		if h.r.IntN(2) == 0 {
			sell.LotSelections = nil // the oldest lots
		}
		sell.TotalAmount = sell.Quantity * 16
		entry.tx = sell
		entry.edit = func(q *float64, n *string) accounting.TransactionUpdate {
			return accounting.StockSellUpdate{Quantity: q, Notes: n}
		}
	case 8:
		lots, _ := h.chosenLots(h.rsu)
		entry.tx = accounting.StockForfeit{Description: name, Date: date, AccountID: h.rsu, InstrumentID: h.instrument, LotSelections: lots}
		entry.edit = func(_ *float64, n *string) accounting.TransactionUpdate {
			return accounting.StockForfeitUpdate{Notes: n}
		}
	default:
		lots, _ := h.chosenLots(h.rsu)
		entry.tx = accounting.StockVest{
			Description: name, Date: date, SourceAccountID: h.rsu, TargetAccountID: h.inv, InstrumentID: h.instrument,
			VestingPrice: h.price(), CategoryID: h.category, LotSelections: lots,
		}
		entry.edit = func(_ *float64, n *string) accounting.TransactionUpdate { return accounting.StockVestUpdate{Notes: n} }
	}
	id, err := h.s.accounting.CreateTransaction(h.t.Context(), entry.tx)
	if err == nil {
		entry.id = id
		h.entries = append(h.entries, entry)
	}
}

// change edits or deletes a transaction. etna refuses it when later transactions need the shares. Without all, it only
// takes a sell or a forfeit.
func (h *history) change(all bool) {
	entries := slices.DeleteFunc(slices.Clone(h.entries), func(entry historyEntry) bool {
		switch entry.tx.(type) {
		case accounting.StockBuy: // can leave too few shares for a restore
			return true
		case accounting.StockSell, accounting.StockForfeit:
			return false
		default:
			return !all
		}
	})
	if len(entries) == 0 {
		return
	}
	entry, quantity, notes := entries[h.r.IntN(len(entries))], h.quantity(), fmt.Sprint("note ", h.r.IntN(100))
	switch h.r.IntN(6) {
	case 0:
		_ = h.s.accounting.DeleteTransaction(h.t.Context(), entry.id)
	case 1, 2:
		_ = h.s.accounting.UpdateTransaction(h.t.Context(), entry.edit(&quantity, nil), entry.id)
	default:
		_ = h.s.accounting.UpdateTransaction(h.t.Context(), entry.edit(nil, &notes), entry.id)
	}
}

// readHoldings returns the open lots and the gains of all sells. Equal lots are added up, because it does not matter
// which one of them a transaction used.
func (s scheduleTestStores) readHoldings(t *testing.T) map[string]float64 {
	t.Helper()
	instruments, err := s.marketdata.ListInstruments(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	symbols := map[uint]string{}
	for _, i := range instruments {
		symbols[i.ID] = i.Symbol
	}
	accounts, err := s.accounting.ListAccountsMap(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	holdings := map[string]float64{}
	lots, err := s.accounting.ListLots(t.Context(), accounting.ListLotsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, lot := range lots {
		if lot.Quantity > 0 {
			holdings[fmt.Sprintf("%s: %s, %s at %v", symbols[lot.InstrumentID], accounts[lot.AccountID].Name, lot.OpenDate.Format("2006-01-02"), lot.CostPerShare)] += lot.Quantity
		}
	}
	opts := accounting.ListOpts{EndDate: dataFuture(), Types: []accounting.TxType{accounting.StockSellTransaction}, Limit: accounting.MaxSearchResults}
	sells, total, err := s.accounting.ListTransactions(t.Context(), opts)
	if err != nil || int(total) != len(sells) {
		t.Fatalf("got %d of %d sells and error %v", len(sells), total, err)
	}
	for _, tx := range sells {
		sell, ok := tx.(accounting.StockSell)
		if !ok {
			t.Fatalf("got a transaction of type %T, want a sell", tx)
		}
		holdings["gain of "+sell.Description] = sell.RealizedGainLoss
	}
	return holdings
}

// roundingError is larger than any error of adding up the quantities of a history, and smaller than any quantity.
const roundingError = 1e-9

// emptyLots counts the open lots and the positions that have a rounding error instead of shares.
func (s scheduleTestStores) emptyLots(t *testing.T) (count int) {
	t.Helper()
	lots, err := s.accounting.ListLots(t.Context(), accounting.ListLotsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, lot := range lots {
		if lot.Status != accounting.LotClosed && lot.Quantity < roundingError {
			count++
		}
	}
	positions, err := s.accounting.ListAllPositions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range positions {
		if p.Quantity < roundingError {
			count++
		}
	}
	return count
}

// checkShares makes sure that the positions have the shares that the transactions leave, and no empty lots.
func (s scheduleTestStores) checkShares(t *testing.T, tolerance float64) {
	t.Helper()
	trades, err := s.accounting.ListTrades(t.Context(), accounting.ListTradesOpts{})
	if err != nil {
		t.Fatal(err)
	}
	positions, err := s.accounting.ListAllPositions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	shares := map[uint]float64{}
	for _, trade := range trades {
		switch trade.TradeType {
		case accounting.BuyTrade, accounting.GrantTrade:
			shares[trade.InstrumentID] += trade.Quantity
		case accounting.SellTrade, accounting.ForfeitTrade:
			shares[trade.InstrumentID] -= trade.Quantity
		case accounting.TransferOutTrade, accounting.TransferInTrade:
			// a transfer moves shares between accounts, so the total stays the same
		}
	}
	for _, p := range positions {
		shares[p.InstrumentID] -= p.Quantity
	}
	for instrument, difference := range shares {
		if math.Abs(difference) > tolerance {
			t.Errorf("the positions of instrument %d lack %v shares", instrument, difference)
		}
	}
	if empty := s.emptyLots(t); empty != 0 {
		t.Errorf("got %d open lots and positions without shares", empty)
	}
}

// addHistories adds one history for each seed. Each one has its own instrument, so that one backup has all of them.
func (b *book) addHistories(parts float64, small, changeAll bool, seeds ...uint64) {
	b.t.Helper()
	for _, seed := range seeds {
		h := history{book: b, r: rand.New(rand.NewPCG(seed, 0)), parts: parts, small: small, symbol: fmt.Sprintf("SEED%d", seed)} //nolint:gosec // a test needs repeatable numbers
		b.instrument = b.newInstrument(h.symbol)
		h.enter(0, 0)
		h.enter(1, 2)
		for number := range 14 {
			if what := h.r.IntN(14); what < 10 {
				h.enter(number+2, what)
			} else {
				h.change(changeAll)
			}
		}
	}
}

// Random histories find combinations of transactions and edits that nobody thinks of. The seeds are fixed, so a failure
// repeats. They are the most useful ones of 250, because each history takes 0.3 s with the race detector.
func TestRestoreRandomHistories(t *testing.T) {
	// Without waiting for the disk, the test is faster
	stores := func(t *testing.T, name string) scheduleTestStores {
		t.Helper()
		return newScheduleTestStores(t, "file:"+filepath.Join(t.TempDir(), name)+"?_pragma=journal_mode(MEMORY)&_pragma=synchronous(0)")
	}
	restore := func(t *testing.T, source, target scheduleTestStores, tolerance float64) map[string]float64 {
		t.Helper()
		zipFile := filepath.Join(t.TempDir(), "backup.zip")
		if err := ExportToFile(t.Context(), source.stores(), zipFile); err != nil {
			t.Fatal(err)
		}
		if err := target.restoreFile(t, zipFile); err != nil {
			t.Fatal(err)
		}
		target.checkShares(t, tolerance)
		return target.readHoldings(t)
	}

	// The first two seeds fail with the order by ID, the other two when a buy does not come before a sell that was
	// edited after it, and all of them without the used lots.
	t.Run("sells and forfeits changed", func(t *testing.T) {
		b := newBookIn(t, stores(t, "source.db"))
		b.addHistories(4, false, false, 7, 103, 225, 248)
		if diff := cmp.Diff(b.s.readHoldings(t), restore(t, b.s, stores(t, "target.db"), 0)); diff != "" {
			t.Errorf("the restore changed the data (-original +restored):\n%s", diff)
		}
	})

	// A restored lot keeps a rounding error that its original does not have with the first seed. With the second one, etna
	// itself leaves such lots.
	t.Run("quantities in tenths", func(t *testing.T) {
		b := newBookIn(t, stores(t, "source.db"))
		b.addHistories(10, false, false, 12, 222)
		if b.s.emptyLots(t) == 0 {
			t.Error("etna left no rounding errors in its lots, so the seeds test too little")
		}
		isEmpty := func(_ string, shares float64) bool { return math.Abs(shares) < roundingError }
		diff := cmp.Diff(b.s.readHoldings(t), restore(t, b.s, stores(t, "target.db"), roundingError),
			cmpopts.EquateApprox(0, roundingError), cmpopts.IgnoreMapEntries(isEmpty))
		if diff != "" {
			t.Errorf("the restore changed the data (-original +restored):\n%s", diff)
		}
	})

	// etna accepts differences of 0.0001 shares, and a sell leaves small lots. When the backup and the restore compare more
	// strictly than etna, the backup of the second seed reports missing shares, and the restore of the others fails.
	t.Run("quantities of 0.0001", func(t *testing.T) {
		b := newBookIn(t, stores(t, "source.db"))
		b.addHistories(4, true, false, 86, 261, 328)
		// The small differences add up, so the positions do not match the trades exactly
		got := restore(t, b.s, stores(t, "target.db"), 0.001)
		isEmpty := func(_ string, shares float64) bool { return math.Abs(shares) < roundingError }
		diff := cmp.Diff(b.s.readHoldings(t), got, cmpopts.EquateApprox(0, roundingError), cmpopts.IgnoreMapEntries(isEmpty))
		if diff != "" {
			t.Errorf("the restore changed the data (-original +restored):\n%s", diff)
		}
	})

	// etna shows wrong lots after these changes, so the restore has to correct them. After that, nothing may change.
	t.Run("all but buys changed", func(t *testing.T) {
		b, target := newBookIn(t, stores(t, "source.db")), stores(t, "target.db")
		b.addHistories(4, false, true, 10, 57)
		first := restore(t, b.s, target, 0)
		if cmp.Equal(b.s.readHoldings(t), first) {
			t.Error("the restore corrected nothing, so the seeds test too little")
		}
		if diff := cmp.Diff(first, restore(t, target, target, 0)); diff != "" {
			t.Errorf("the second restore changed the data (-first +second):\n%s", diff)
		}
	})
}
