package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/marketdata"
)

func ptr[T any](v T) *T { return &v }

// book creates the data of one test in empty stores, through the same methods as the API.
type book struct {
	t                                          *testing.T
	s                                          scheduleTestStores
	provider, cash, inv, inv2, rsu, instrument uint
	category                                   uint
}

func newBook(t *testing.T) *book {
	t.Helper()
	return newBookIn(t, newScheduleTestStores(t, filepath.Join(t.TempDir(), "source.db")))
}

func newBookIn(t *testing.T, stores scheduleTestStores) *book {
	t.Helper()
	b := &book{t: t, s: stores}
	b.provider = b.id(b.s.accounting.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "broker"}))
	b.cash = b.account("cash", accounting.CashAccountType)
	b.inv = b.account("stocks", accounting.InvestmentAccountType)
	b.inv2 = b.account("stocks 2", accounting.InvestmentAccountType)
	b.rsu = b.account("rsu", accounting.RestrictedStockAccountType)
	b.instrument = b.newInstrument("AAA")
	b.category = b.id(b.s.accounting.CreateCategory(t.Context(), accounting.CategoryData{Name: "salary", Type: accounting.IncomeCategory}, 0))
	return b
}

func (b *book) ok(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b *book) id(id uint, err error) uint {
	b.t.Helper()
	b.ok(err)
	return id
}

func (b *book) account(name string, accountType accounting.AccountType) uint {
	b.t.Helper()
	return b.id(b.s.accounting.CreateAccount(b.t.Context(), accounting.Account{
		AccountProviderID: b.provider, Name: name, Currency: currency.USD, Type: accountType,
	}))
}

func (b *book) newInstrument(symbol string) uint {
	b.t.Helper()
	return b.id(b.s.marketdata.CreateInstrument(b.t.Context(), marketdata.Instrument{Symbol: symbol, Name: symbol, Currency: currency.USD}))
}

func (b *book) add(tx accounting.Transaction) uint {
	b.t.Helper()
	return b.id(b.s.accounting.CreateTransaction(b.t.Context(), tx))
}

func (b *book) update(id uint, change accounting.TransactionUpdate) {
	b.t.Helper()
	b.ok(b.s.accounting.UpdateTransaction(b.t.Context(), change, id))
}

func (b *book) deleteTx(id uint) {
	b.t.Helper()
	b.ok(b.s.accounting.DeleteTransaction(b.t.Context(), id))
}

func (b *book) deleteAccount(id uint) {
	b.t.Helper()
	b.ok(b.s.accounting.DeleteAccount(b.t.Context(), id))
}

func (b *book) deleteInstrument(id uint) {
	b.t.Helper()
	b.ok(b.s.marketdata.DeleteInstrument(b.t.Context(), id))
}

func (b *book) deleteCategory() {
	b.t.Helper()
	b.ok(b.s.accounting.DeleteCategoryRecursive(b.t.Context(), b.category))
}

func (b *book) updateAccount(id uint, change accounting.AccountUpdatePayload) {
	b.t.Helper()
	b.ok(b.s.accounting.UpdateAccount(b.t.Context(), change, id))
}

func (b *book) buyOf(instrument uint, name, date string, quantity, total float64) uint {
	b.t.Helper()
	return b.add(accounting.StockBuy{
		Description: name, Date: getDate(date), InvestmentAccountID: b.inv, CashAccountID: b.cash,
		InstrumentID: instrument, Quantity: quantity, TotalAmount: total, StockAmount: total,
	})
}

func (b *book) buy(name, date string, quantity, total float64) uint {
	b.t.Helper()
	return b.buyOf(b.instrument, name, date, quantity, total)
}

func (b *book) sellOf(instrument uint, name, date string, quantity, total float64, lots ...accounting.LotSelection) uint {
	b.t.Helper()
	return b.add(accounting.StockSell{
		Description: name, Date: getDate(date), InvestmentAccountID: b.inv, CashAccountID: b.cash,
		InstrumentID: instrument, Quantity: quantity, TotalAmount: total, LotSelections: lots,
	})
}

func (b *book) sell(name, date string, quantity, total float64) uint {
	b.t.Helper()
	return b.sellOf(b.instrument, name, date, quantity, total)
}

func (b *book) move(date string, quantity float64) uint {
	b.t.Helper()
	return b.moveBetween(b.inv, b.inv2, "move", date, quantity)
}

func (b *book) moveBetween(source, target uint, name, date string, quantity float64) uint {
	b.t.Helper()
	return b.add(accounting.StockTransfer{
		Description: name, Date: getDate(date), SourceAccountID: source, TargetAccountID: target,
		InstrumentID: b.instrument, Quantity: quantity,
	})
}

func (b *book) grant(name, date string, quantity float64) {
	b.t.Helper()
	b.add(accounting.StockGrant{
		Description: name, Date: getDate(date), AccountID: b.rsu, InstrumentID: b.instrument, Quantity: quantity, FairMarketValue: 5,
	})
}

// sellAroundRoundTrip moves the shares that a sell leaves to another account and back, and then sells them too, with
// an edit of the sell. Right after the buy, the sell would take the shares that the transfers need.
func (b *book) sellAroundRoundTrip(date string) {
	b.t.Helper()
	b.buy("buy", "2024-01-01", 10, 100)
	sell := b.sell("sell", date, 1, 12)
	b.moveBetween(b.inv, b.inv2, "there", "2024-03-01", 9)
	b.moveBetween(b.inv2, b.inv, "back", "2024-04-01", 9)
	b.update(sell, accounting.StockSellUpdate{Quantity: ptr(10.0), TotalAmount: ptr(120.0)})
}

// openLots selects all shares of an account.
func (b *book) openLots(account uint) []accounting.LotSelection {
	b.t.Helper()
	lots, err := b.s.accounting.ListLots(b.t.Context(), accounting.ListLotsOpts{AccountID: account})
	b.ok(err)
	var all []accounting.LotSelection
	for _, lot := range lots {
		if lot.Quantity > 0 {
			all = append(all, accounting.LotSelection{LotID: lot.ID, Quantity: lot.Quantity})
		}
	}
	return all
}

func (b *book) vest(date string) uint {
	b.t.Helper()
	return b.add(accounting.StockVest{
		Description: "vest", Date: getDate(date), SourceAccountID: b.rsu, TargetAccountID: b.inv, InstrumentID: b.instrument,
		VestingPrice: 7, CategoryID: b.category, LotSelections: b.openLots(b.rsu),
	})
}

func (b *book) forfeit(date string) uint {
	b.t.Helper()
	return b.add(accounting.StockForfeit{
		Description: "forfeit", Date: getDate(date), AccountID: b.rsu, InstrumentID: b.instrument, LotSelections: b.openLots(b.rsu),
	})
}

// driftedLot leaves one lot of 0.8999999999999999 shares in an account: it takes 0.2 of 0.9 shares and gives them back.
func (b *book) driftedLot(account uint) accounting.LotSelection {
	b.t.Helper()
	if account == b.rsu {
		b.grant("shares", "2024-01-01", 0.9)
		b.deleteTx(b.add(accounting.StockForfeit{
			Description: "undone", Date: getDate("2024-01-02"), AccountID: b.rsu, InstrumentID: b.instrument,
			LotSelections: []accounting.LotSelection{{LotID: b.openLots(b.rsu)[0].LotID, Quantity: 0.2}},
		}))
	} else {
		b.buy("shares", "2024-01-01", 0.9, 90)
		b.deleteTx(b.sell("undone", "2024-01-02", 0.2, 25))
	}
	lots := b.openLots(account)
	if len(lots) != 1 || lots[0].Quantity >= 0.9 {
		b.t.Fatalf("got the lots %v, want one with a rounding error", lots)
	}
	return lots[0]
}

// labels gives every ID a name that is the same before and after a restore.
type labels struct {
	known map[uint]string
	lost  string // the kind of the IDs that the stores do not list
	seen  map[uint]string
}

func (l labels) of(id uint) string {
	if id == 0 {
		return "none"
	}
	if name, ok := l.known[id]; ok {
		return name
	}
	if l.seen[id] == "" {
		l.seen[id] = fmt.Sprintf("%s %d", l.lost, len(l.seen)+1)
	}
	return l.seen[id]
}

// bookState is everything that a user sees, with names instead of IDs. Each item is one line.
type bookState struct {
	Accounts, Transactions, Positions, Lots, Trades, Returns, Categories, Rules, Instruments, Prices []string
}

// readState returns the state of the stores. The descriptions of the transactions must be unique.
func (s scheduleTestStores) readState(t *testing.T) bookState {
	t.Helper()
	ctx := t.Context()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var state bookState

	providers := labels{known: map[uint]string{}, lost: "provider", seen: map[uint]string{}}
	providerList, err := s.accounting.ListAccountsProvider(ctx, false)
	check(err)
	for _, p := range providerList {
		providers.known[p.ID] = "provider:" + p.Name
	}
	accounts := labels{known: map[uint]string{}, lost: "deleted account", seen: map[uint]string{}}
	accountList, err := s.accounting.ListAccounts(ctx)
	check(err)
	for _, a := range accountList {
		accounts.known[a.ID] = "account:" + a.Name
		balance, err := s.accounting.AccountBalanceSingle(ctx, a.ID, getDate("2030-01-01"))
		check(err)
		provider := "unknown"
		if name, ok := providers.known[a.AccountProviderID]; ok {
			provider = name
		}
		state.Accounts = append(state.Accounts, fmt.Sprintf("%q %s %s of %s: %.6f", a.Name, a.Type, a.Currency, provider, balance.NativeBalance))
	}
	instruments := labels{known: map[uint]string{}, lost: "deleted instrument", seen: map[uint]string{}}
	instrumentList, err := s.marketdata.ListInstruments(ctx)
	check(err)
	for _, i := range instrumentList {
		instruments.known[i.ID] = i.Symbol
		state.Instruments = append(state.Instruments, fmt.Sprintf("%s %q %s", i.Symbol, i.Name, i.Currency))
	}
	categories := labels{known: map[uint]string{}, lost: "deleted category", seen: map[uint]string{}}
	categoryList, err := s.accounting.ListDescendantCategories(ctx, 0, -1, accounting.IncomeCategory)
	check(err)
	for _, c := range categoryList {
		categories.known[c.ID] = "category:" + c.Name
	}

	txs, _, err := s.accounting.ListTransactions(ctx, accounting.ListOpts{EndDate: dataFuture(), Limit: 100})
	check(err)
	slices.SortFunc(txs, func(a, b accounting.Transaction) int { return strings.Compare(describe(t, a), describe(t, b)) })
	descriptions := map[uint]string{}
	for _, tx := range txs {
		v1, err := txToV1(tx)
		check(err)
		descriptions[v1.ID] = v1.Description
		category := "none" // a deleted category can keep its ID in a row, but the app shows none
		if name, ok := categories.known[v1.CategoryID]; ok {
			category = name
		}
		ids := fmt.Sprintf("account %s, investment %s, cash %s, source %s, target %s, instrument %s, category %s",
			accounts.of(v1.AccountID), accounts.of(v1.InvestmentAccountID), accounts.of(v1.CashAccountID),
			accounts.of(v1.SourceAccountID), accounts.of(v1.TargetAccountID), instruments.of(v1.InstrumentID), category)
		gain := ""
		if sell, ok := tx.(accounting.StockSell); ok {
			gain = fmt.Sprintf(", cost %.6f, gain %.6f", sell.CostBasis, sell.RealizedGainLoss)
		}
		v1.ID, v1.AccountID, v1.InvestmentAccountID, v1.CashAccountID, v1.SourceAccountID = 0, 0, 0, 0, 0
		v1.TargetAccountID, v1.InstrumentID, v1.CategoryID = 0, 0, 0
		state.Transactions = append(state.Transactions, fmt.Sprintf("%+v: %s%s", v1, ids, gain))
	}

	positions, err := s.accounting.ListAllPositions(ctx)
	check(err)
	for _, p := range positions {
		state.Positions = append(state.Positions, fmt.Sprintf("%s %s: %.6f shares, cost %.6f, average %.6f",
			accounts.of(p.AccountID), instruments.of(p.InstrumentID), p.Quantity, p.CostBasis, p.AvgCost))
	}
	trades, err := s.accounting.ListTrades(ctx, accounting.ListTradesOpts{})
	check(err)
	tradeNames := map[uint]string{}
	for _, trade := range trades {
		tradeNames[trade.ID] = descriptions[trade.TransactionID]
		state.Trades = append(state.Trades, fmt.Sprintf("%q type %d %s %s %s: %v shares, price %.6f, total %.6f",
			descriptions[trade.TransactionID], trade.TradeType, trade.Date.Format("2006-01-02"), accounts.of(trade.AccountID),
			instruments.of(trade.InstrumentID), trade.Quantity, trade.PricePerShare, trade.TotalAmount))
	}
	lots, err := s.accounting.ListLots(ctx, accounting.ListLotsOpts{})
	check(err)
	for _, lot := range lots {
		closed := "open"
		if lot.ClosedDate != nil {
			closed = lot.ClosedDate.Format("2006-01-02")
		}
		state.Lots = append(state.Lots, fmt.Sprintf("%q %s %s %s: %.6f of %.6f shares, cost %.6f at %.6f, status %d, closed %s",
			tradeNames[lot.TradeID], lot.OpenDate.Format("2006-01-02"), accounts.of(lot.AccountID), instruments.of(lot.InstrumentID),
			lot.Quantity, lot.OriginalQty, lot.CostBasis, lot.CostPerShare, lot.Status, closed))
	}
	returns, err := s.accounting.ListInstrumentReturns(ctx)
	check(err)
	for _, r := range returns {
		name := instruments.of(r.InstrumentID)
		r.InstrumentID = 0
		state.Returns = append(state.Returns, fmt.Sprintf("%s: invested %.6f, proceeds %.6f, gain %.6f, holds %.6f for %.6f, from %s to %s", name,
			r.TotalInvested, r.RealizedProceeds, r.RealizedGL, r.CurrentQuantity, r.CurrentCostBasis,
			r.FirstTradeDate.Format("2006-01-02"), r.LastTradeDate.Format("2006-01-02")))
	}
	report, err := s.accounting.ReportInOutByCategory(ctx, getDate("2000-01-01"), getDate("2030-01-01"))
	check(err)
	for _, item := range slices.Concat(report.Income, report.Expenses) {
		state.Categories = append(state.Categories, fmt.Sprintf("%q: %v", item.Name, item.Values))
	}
	state.Rules = s.readRules(t, categories)
	state.Prices = s.readPrices(t)
	for _, list := range [][]string{
		state.Accounts, state.Transactions, state.Positions, state.Lots, state.Trades,
		state.Returns, state.Categories, state.Rules, state.Instruments, state.Prices,
	} {
		slices.Sort(list)
	}
	return state
}

func (s scheduleTestStores) readRules(t *testing.T, categories labels) (lines []string) {
	t.Helper()
	rules, err := s.csvimport.ListCategoryRuleGroups(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		category := "none"
		if name, ok := categories.known[rule.CategoryID]; ok {
			category = name
		}
		lines = append(lines, fmt.Sprintf("%q: %s, %d patterns", rule.Name, category, len(rule.Patterns)))
	}
	return lines
}

func (s scheduleTestStores) readPrices(t *testing.T) (lines []string) {
	t.Helper()
	symbols, err := s.marketdata.ListPriceSymbols(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, symbol := range symbols {
		prices, err := s.marketdata.PriceHistory(t.Context(), symbol, getDate("2000-01-01"), getDate("2030-01-01"))
		if err != nil {
			t.Fatal(err)
		}
		for _, price := range prices {
			lines = append(lines, fmt.Sprintf("%s %s: %v", symbol, price.Time.Format("2006-01-02"), price.Close))
		}
	}
	return lines
}

func describe(t *testing.T, tx accounting.Transaction) string {
	t.Helper()
	v1, err := txToV1(tx)
	if err != nil {
		t.Fatal(err)
	}
	return v1.Description
}

// checkRestores exports the stores, restores the backup into stores with other data, and compares the states. Then
// it does the same with a backup of the restored data. It returns the stores of the first restore. The category
// report must be the same too, unless wantCategories has another one.
func checkRestores(t *testing.T, source scheduleTestStores, wantCategories ...string) scheduleTestStores {
	t.Helper()
	want := source.readState(t)
	if len(wantCategories) > 0 {
		want.Categories = wantCategories
	}
	var first scheduleTestStores
	for i, round := range []string{"first", "second"} {
		zipFile := filepath.Join(t.TempDir(), "backup.zip")
		if err := ExportToFile(t.Context(), source.stores(), zipFile); err != nil {
			t.Fatalf("%s backup: %v", round, err)
		}
		target := newScheduleTestStores(t, filepath.Join(t.TempDir(), "target.db"))
		if i == 0 {
			target = newRestoreTarget(t)
		}
		if err := target.restoreFile(t, zipFile); err != nil {
			t.Fatalf("%s restore: %v", round, err)
		}
		if diff := cmp.Diff(want, target.readState(t)); diff != "" {
			t.Errorf("the %s restore changed the data (-original +restored):\n%s", round, diff)
		}
		if i == 0 {
			first = target
		}
		source = target
	}
	return first
}

// The app allows all these states, but not all of them as a new entry.
func TestRestoreKeepsStoredState(t *testing.T) {
	tcs := []struct {
		name  string
		setup func(b *book)
		// The report leaves out the amounts of a deleted category. The restore sets category 0, so they count again.
		wantCategories []string
	}{
		{name: "all stock transactions", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.sell("sell", "2024-02-01", 4, 48)
			b.move("2024-02-02", 3)
			b.grant("grant", "2024-01-01", 3)
			b.vest("2024-02-01")
			b.grant("grant 2", "2024-03-01", 2)
			b.forfeit("2024-03-02")
		}},
		{name: "account deleted: buy", setup: func(b *book) { b.buy("buy", "2024-01-01", 10, 100); b.deleteAccount(b.inv) }},
		{name: "account deleted: grant", setup: func(b *book) { b.grant("grant", "2024-01-01", 10); b.deleteAccount(b.rsu) }},
		{name: "account deleted: transfer source", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.move("2024-02-01", 10)
			b.deleteAccount(b.inv)
		}},
		{name: "account deleted: vest source", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			b.vest("2024-02-01")
			b.deleteAccount(b.rsu)
		}},
		{name: "account deleted: forfeit", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			b.forfeit("2024-02-01")
			b.deleteAccount(b.rsu)
		}},
		{name: "two accounts deleted", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.move("2024-02-01", 4)
			b.deleteAccount(b.inv)
			b.deleteAccount(b.inv2)
		}},
		{name: "instrument deleted: buy", setup: func(b *book) { b.buy("buy", "2024-01-01", 10, 100); b.deleteInstrument(b.instrument) }},
		{name: "instrument deleted: buy and sell", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.sell("sell", "2024-02-01", 10, 120)
			b.deleteInstrument(b.instrument)
		}},
		{name: "instrument deleted: prices", setup: func(b *book) {
			b.ok(b.s.marketdata.IngestPrice(b.t.Context(), "AAA", marketdata.PricePoint{Time: getDate("2024-01-01"), Open: 1, High: 1, Low: 1, Close: 1, Volume: 1}))
			b.deleteInstrument(b.instrument)
		}},
		{name: "category deleted: income", setup: func(b *book) {
			b.add(accounting.Income{Description: "income", Amount: 1, AccountID: b.cash, CategoryID: b.category, Date: getDate("2024-01-01")})
			b.deleteCategory()
		}, wantCategories: []string{`"unclassified": map[USD:{0 0}]`, `"unclassified": map[USD:{1 1}]`}},
		{name: "category deleted: vest", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			b.vest("2024-02-01")
			b.deleteCategory()
		}, wantCategories: []string{`"unclassified": map[USD:{0 0}]`, `"unclassified": map[USD:{70 1}]`}},
		{name: "category deleted: rule", setup: func(b *book) {
			b.id(b.s.csvimport.CreateCategoryRuleGroup(b.t.Context(), csvimport.CategoryRuleGroup{
				Name: "rule", CategoryID: b.category, Patterns: []csvimport.CategoryRulePattern{{Pattern: "x"}},
			}))
			b.deleteCategory()
		}},
		{name: "sell dated before its buy", setup: func(b *book) {
			b.buy("buy", "2024-02-01", 10, 100)
			b.sell("sell", "2024-01-01", 10, 120)
		}},
		{name: "transfer dated before its buy", setup: func(b *book) {
			b.buy("buy", "2024-02-01", 10, 100)
			b.move("2024-01-01", 10)
		}},
		{name: "vest dated before its grant", setup: func(b *book) {
			b.grant("grant", "2024-02-01", 10)
			b.vest("2024-01-01")
		}},
		{name: "older buy entered after the sell", setup: func(b *book) {
			b.buy("buy", "2024-03-01", 10, 100)
			b.sell("sell", "2024-04-01", 10, 120)
			b.buy("older buy", "2024-01-01", 10, 50)
		}},
		{name: "sell dated before a round trip, and edited after it", setup: func(b *book) { b.sellAroundRoundTrip("2024-02-01") }},
		{name: "sell dated after a round trip, and edited after it", setup: func(b *book) { b.sellAroundRoundTrip("2024-06-01") }},
		{name: "note of a sell edited after an older buy", setup: func(b *book) {
			b.buy("buy", "2024-03-01", 10, 100)
			sell := b.sell("sell", "2024-04-01", 10, 120)
			b.buy("older buy", "2024-01-01", 10, 50)
			b.update(sell, accounting.StockSellUpdate{Notes: ptr("typo")})
		}},
		{name: "note of the first of two sells edited", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.buy("buy 2", "2024-02-01", 10, 200)
			sell := b.sell("sell", "2024-03-01", 10, 150)
			b.sell("sell 2", "2024-04-01", 10, 300)
			b.update(sell, accounting.StockSellUpdate{Notes: ptr("typo")})
		}},
		{name: "transfer edited in a round trip", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			move := b.move("2024-03-01", 1)
			b.moveBetween(b.inv, b.rsu, "there", "2024-03-02", 9)
			b.moveBetween(b.rsu, b.inv, "back", "2024-03-03", 9)
			b.update(move, accounting.StockTransferUpdate{Quantity: ptr(10.0)})
		}},
		{name: "lots chosen by hand", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.buy("buy 2", "2024-02-01", 10, 200)
			b.sellOf(b.instrument, "sell", "2024-03-01", 10, 300, b.openLots(b.inv)[1])
			b.grant("grant", "2024-01-01", 5)
			b.grant("grant 2", "2024-02-01", 5)
			b.grant("grant 3", "2024-03-01", 5)
			b.add(accounting.StockForfeit{
				Description: "forfeit", Date: getDate("2024-04-01"), AccountID: b.rsu, InstrumentID: b.instrument, LotSelections: b.openLots(b.rsu)[2:],
			})
			b.add(accounting.StockVest{
				Description: "vest", Date: getDate("2024-04-01"), SourceAccountID: b.rsu, TargetAccountID: b.inv2, InstrumentID: b.instrument,
				VestingPrice: 7, CategoryID: b.category, LotSelections: b.openLots(b.rsu)[1:],
			})
		}},
		{name: "vested shares chosen by hand", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.grant("grant", "2024-01-01", 10)
			b.vest("2024-02-01")
			b.sellOf(b.instrument, "sell", "2024-03-01", 10, 300, b.openLots(b.inv)[1])
		}},
		{name: "vest of 0.1 and 0.2 shares", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 0.1)
			b.grant("grant 2", "2024-01-01", 0.2)
			b.vest("2024-02-01")
		}},
		{name: "sell of slightly more than the lot has", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			lot := b.openLots(b.inv)[0].LotID
			b.sellOf(b.instrument, "sell", "2024-02-01", 10.00005, 100, accounting.LotSelection{LotID: lot, Quantity: 10.00005})
		}},
		{name: "sell of slightly less than the lot has", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.sellOf(b.instrument, "sell", "2024-02-01", 9.99995, 120, b.openLots(b.inv)[0])
		}},
		{name: "vest of 0 shares of a lot", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			lot := b.openLots(b.rsu)[0].LotID
			b.update(b.vest("2024-02-01"), accounting.StockVestUpdate{LotSelections: []accounting.LotSelection{{LotID: lot, Quantity: 0}}})
		}},
		{name: "vest of 0 shares edited when no shares are left", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			lot := b.openLots(b.rsu)[0].LotID
			vest := b.vest("2024-02-01")
			b.update(vest, accounting.StockVestUpdate{LotSelections: []accounting.LotSelection{{LotID: lot, Quantity: 0}}})
			b.forfeit("2024-03-01")
			b.update(vest, accounting.StockVestUpdate{Notes: ptr("typo")})
		}},
		{name: "forfeit of 0 shares of a lot", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			lot := b.openLots(b.rsu)[0].LotID
			b.update(b.forfeit("2024-02-01"), accounting.StockForfeitUpdate{LotSelections: []accounting.LotSelection{{LotID: lot, Quantity: 0}}})
		}},
		{name: "forfeit of a float remainder", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 0.8)
			for i, quantity := range []float64{0.7, 0.1} {
				b.add(accounting.StockVest{
					Description: fmt.Sprint("vest ", i), Date: getDate("2024-02-01"), SourceAccountID: b.rsu, TargetAccountID: b.inv, InstrumentID: b.instrument,
					VestingPrice: 7, CategoryID: b.category, LotSelections: []accounting.LotSelection{{LotID: b.openLots(b.rsu)[0].LotID, Quantity: quantity}},
				})
			}
			b.forfeit("2024-03-01") // 8e-17 shares
		}},
		{name: "sell of a float remainder", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 0.8, 80)
			b.sell("sell", "2024-02-01", 0.7, 90)
			b.sell("sell 2", "2024-02-02", 0.1, 20)
			rest := b.openLots(b.inv)[0] // 8e-17 shares
			b.sellOf(b.instrument, "sell 3", "2024-02-03", rest.Quantity, 1, rest)
		}},
		{name: "sell of a lot with a rounding error", setup: func(b *book) {
			b.sell("sell", "2024-02-01", b.driftedLot(b.inv).Quantity, 100)
		}},
		{name: "sell of a chosen lot with a rounding error", setup: func(b *book) {
			lot := b.driftedLot(b.inv)
			b.sellOf(b.instrument, "sell", "2024-02-01", lot.Quantity, 100, lot)
		}},
		{name: "transfer of a lot with a rounding error", setup: func(b *book) { b.move("2024-02-01", b.driftedLot(b.inv).Quantity) }},
		{name: "vest of a lot with a rounding error", setup: func(b *book) { b.driftedLot(b.rsu); b.vest("2024-02-01") }},
		{name: "forfeit of a lot with a rounding error", setup: func(b *book) { b.driftedLot(b.rsu); b.forfeit("2024-02-01") }},
		{name: "sell of the tolerance from a float remainder", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 0.8, 80)
			b.sell("sell", "2024-02-01", 0.7, 90)
			b.sell("sell 2", "2024-02-02", 0.1, 20)
			lot := b.openLots(b.inv)[0].LotID // has 8e-17 shares
			b.sellOf(b.instrument, "sell 3", "2024-02-03", 0.0001, 1, accounting.LotSelection{LotID: lot, Quantity: 0.0001})
		}},
		{name: "buy moved to a restricted stock account", setup: func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.update(buy, accounting.StockBuyUpdate{InvestmentAccountID: &b.rsu})
		}},
		{name: "transfer to the same account", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.update(b.move("2024-02-01", 10), accounting.StockTransferUpdate{TargetAccountID: &b.inv})
		}},
		{name: "fees equal to the total", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.update(b.sell("sell", "2024-02-01", 10, 120), accounting.StockSellUpdate{Fees: ptr(120.0)})
		}},
		{name: "account type changed", setup: func(b *book) {
			b.add(accounting.Income{Description: "income", Amount: 1, AccountID: b.cash, Date: getDate("2024-01-01")})
			b.updateAccount(b.cash, accounting.AccountUpdatePayload{Type: accounting.PensionAccountType})
		}},
		{name: "account currency changed", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.updateAccount(b.cash, accounting.AccountUpdatePayload{Currency: &currency.EUR})
		}},
		{name: "instrument currency changed", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			b.ok(b.s.marketdata.UpdateInstrument(b.t.Context(), b.instrument, marketdata.InstrumentUpdatePayload{Currency: ptr("EUR")}))
		}},
		{name: "account without a name", setup: func(b *book) { b.updateAccount(b.cash, accounting.AccountUpdatePayload{Name: ptr("")}) }},
		{name: "account with an unknown provider", setup: func(b *book) {
			b.updateAccount(b.cash, accounting.AccountUpdatePayload{ProviderID: ptr(uint(999))})
		}},
		{name: "provider without a name", setup: func(b *book) {
			b.ok(b.s.accounting.UpdateAccountProvider(accounting.AccountProviderUpdatePayload{Name: ptr("")}, b.provider))
		}},
		{name: "category without a name", setup: func(b *book) {
			b.ok(b.s.accounting.UpdateCategory(b.t.Context(), b.category, accounting.CategoryData{Type: accounting.IncomeCategory}))
		}},
		{name: "vest without a description", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 10)
			b.update(b.vest("2024-02-01"), accounting.StockVestUpdate{Description: ptr("")})
		}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			tc.setup(b)
			checkRestores(t, b.s, tc.wantCategories...)
		})
	}
}

// etna leaves a rounding error such as 8e-17 shares in a lot, and shows an open lot and a position for it. The restore
// closes such a lot, also when a later transaction took the rounding error.
func TestRestoreClosesEmptyLots(t *testing.T) {
	// Each of these leaves a rounding error in the first lot
	sellAll := func(b *book) {
		b.buy("buy", "2024-01-01", 0.8, 80)
		b.sell("sell", "2024-02-01", 0.7, 90)
		b.sell("sell 2", "2024-02-02", 0.1, 20)
	}
	vestAll := func(b *book) {
		b.grant("grant", "2024-01-01", 0.8)
		for i, quantity := range []float64{0.7, 0.1} {
			b.add(accounting.StockVest{
				Description: fmt.Sprint("vest ", i), Date: getDate("2024-02-01"), SourceAccountID: b.rsu, TargetAccountID: b.inv, InstrumentID: b.instrument,
				VestingPrice: 7, CategoryID: b.category, LotSelections: []accounting.LotSelection{{LotID: b.openLots(b.rsu)[0].LotID, Quantity: quantity}},
			})
		}
	}
	moveAll := func(b *book) {
		b.buy("buy", "2024-01-01", 0.8, 80)
		b.moveBetween(b.inv, b.inv2, "move 1", "2024-02-01", 0.7)
		b.moveBetween(b.inv, b.inv2, "move 2", "2024-02-02", 0.1)
	}
	const vested = "account:stocks AAA: 0.800000 shares, cost 5.600000, average 7.000000"
	const moved = "account:stocks 2 AAA: 0.800000 shares, cost 80.000000, average 100.000000"
	tcs := []struct {
		name  string
		setup func(b *book)
		want  []string // the positions after the restore
	}{
		{"left by sells", sellAll, nil},
		{"left by vests", vestAll, []string{vested}},
		{"left by transfers", moveAll, []string{moved}},
		{"moved after the sells", func(b *book) { sellAll(b); b.move("2024-03-01", b.openLots(b.inv)[0].Quantity) }, nil},
		{"moved twice", func(b *book) {
			sellAll(b)
			b.move("2024-03-01", b.openLots(b.inv)[0].Quantity)
			b.moveBetween(b.inv2, b.inv, "back", "2024-03-02", b.openLots(b.inv2)[0].Quantity)
		}, nil},
		{"vested after the vests", func(b *book) { vestAll(b); b.vest("2024-03-01") }, []string{vested}},
		{"moved after other shares came", func(b *book) {
			sellAll(b)
			rest := b.openLots(b.inv)[0].Quantity
			b.buy("buy 2", "2024-03-01", 5, 50)
			b.move("2024-03-02", rest)
		}, []string{"account:stocks AAA: 5.000000 shares, cost 50.000000, average 10.000000"}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			tc.setup(b)
			if b.s.emptyLots(t) == 0 {
				t.Fatal("etna left no rounding error, so the case tests nothing")
			}
			zipFile := filepath.Join(t.TempDir(), "backup.zip")
			b.ok(ExportToFile(t.Context(), b.s.stores(), zipFile))
			target := newRestoreTarget(t)
			b.ok(target.restoreFile(t, zipFile))
			if empty := target.emptyLots(t); empty != 0 {
				t.Errorf("got %d open lots and positions without shares", empty)
			}
			if diff := cmp.Diff(tc.want, target.readState(t).Positions); diff != "" {
				t.Errorf("unexpected positions after the restore (-want +got):\n%s", diff)
			}
			checkRestores(t, target) // from here on nothing changes any more
		})
	}
}

// etna's own edit or deletion of a buy, and its edit of a transfer, leave positions that do not match the transactions.
// The restore calculates them again from the transactions.
func TestRestoreCalculatesPositionsAgain(t *testing.T) {
	type result struct {
		Positions []string
		Gain      float64 // of the only sell
	}
	tcs := []struct {
		name        string
		setup       func(b *book)
		source, got result
	}{
		{
			name: "first buy deleted after the sell",
			setup: func(b *book) {
				buy := b.buy("buy", "2024-01-01", 10, 100)
				b.buy("buy 2", "2024-02-01", 10, 80)
				b.sell("sell", "2024-03-01", 10, 150)
				b.deleteTx(buy)
			},
			source: result{[]string{"account:stocks AAA: 10.000000 shares, cost 80.000000, average 8.000000"}, 50},
			got:    result{nil, 70},
		},
		{
			name: "note of the first buy edited after the sell",
			setup: func(b *book) {
				buy := b.buy("buy", "2024-01-01", 10, 100)
				b.buy("buy 2", "2024-02-01", 10, 80)
				b.sell("sell", "2024-03-01", 10, 150)
				b.update(buy, accounting.StockBuyUpdate{Notes: ptr("typo")})
			},
			source: result{[]string{"account:stocks AAA: 20.000000 shares, cost 180.000000, average 9.000000"}, 50},
			got:    result{[]string{"account:stocks AAA: 10.000000 shares, cost 80.000000, average 8.000000"}, 50},
		},
		{
			name: "note of a transfer edited",
			setup: func(b *book) {
				b.buy("buy", "2024-01-01", 10, 100)
				b.buy("buy 2", "2024-02-01", 10, 200)
				b.sell("sell", "2024-03-01", 10, 150)
				b.update(b.move("2024-04-01", 10), accounting.StockTransferUpdate{Notes: ptr("typo")})
			},
			source: result{[]string{"account:stocks 2 AAA: 10.000000 shares, cost 100.000000, average 10.000000"}, 50},
			got:    result{[]string{"account:stocks 2 AAA: 10.000000 shares, cost 200.000000, average 20.000000"}, 50},
		},
		{
			// The moved shares keep the date and cost of the buy that does not exist any more
			name: "buy deleted after the transfer of its shares",
			setup: func(b *book) {
				buy := b.buy("buy", "2024-01-01", 10, 100)
				b.move("2024-02-01", 10)
				b.deleteTx(buy)
				b.buy("buy 2", "2024-03-01", 10, 80)
				b.add(accounting.StockSell{
					Description: "sell", Date: getDate("2024-04-01"), InvestmentAccountID: b.inv2, CashAccountID: b.cash,
					InstrumentID: b.instrument, Quantity: 10, TotalAmount: 150,
				})
			},
			source: result{[]string{"account:stocks AAA: 10.000000 shares, cost 80.000000, average 8.000000"}, 50},
			got:    result{nil, 70},
		},
		{
			// The sell takes 2 shares of the deleted buy and 5 of the third one. The third one stays as chosen.
			name: "buy deleted after a sell of chosen shares in another account",
			setup: func(b *book) {
				buy := b.buy("buy", "2024-01-01", 10, 100)
				b.buy("buy 2", "2024-02-01", 10, 200)
				b.buy("buy 3", "2024-03-01", 10, 300)
				b.move("2024-04-01", 30)
				lots := b.openLots(b.inv2)
				lots[0].Quantity, lots[2].Quantity = 2, 5
				b.add(accounting.StockSell{
					Description: "sell", Date: getDate("2024-05-01"), InvestmentAccountID: b.inv2, CashAccountID: b.cash, InstrumentID: b.instrument,
					Quantity: 7, TotalAmount: 500, LotSelections: []accounting.LotSelection{lots[0], lots[2]},
				})
				b.deleteTx(buy)
				b.buy("buy 4", "2024-06-01", 10, 400)
			},
			source: result{[]string{
				"account:stocks 2 AAA: 23.000000 shares, cost 430.000000, average 18.700000",
				"account:stocks AAA: 10.000000 shares, cost 400.000000, average 40.000000",
			}, 330},
			got: result{[]string{"account:stocks 2 AAA: 23.000000 shares, cost 710.000000, average 30.870000"}, 310},
		},
		{
			// etna accepts this selection, and takes 15 shares for a sell of 10
			name: "negative quantity in a selection of lots",
			setup: func(b *book) {
				b.buy("buy", "2024-01-01", 20, 200)
				lot := b.openLots(b.inv)[0].LotID
				b.sellOf(b.instrument, "sell", "2024-02-01", 10, 150, accounting.LotSelection{LotID: lot, Quantity: 15}, accounting.LotSelection{LotID: lot, Quantity: -5})
			},
			source: result{[]string{"account:stocks AAA: 5.000000 shares, cost 50.000000, average 10.000000"}, 0},
			got:    result{[]string{"account:stocks AAA: 10.000000 shares, cost 100.000000, average 10.000000"}, 50},
		},
	}
	read := func(t *testing.T, s scheduleTestStores) result {
		t.Helper()
		state := result{Positions: s.readState(t).Positions}
		txs, _, err := s.accounting.ListTransactions(t.Context(), accounting.ListOpts{EndDate: dataFuture(), Types: []accounting.TxType{accounting.StockSellTransaction}})
		if err != nil || len(txs) != 1 {
			t.Fatalf("got the sells %v and error %v, want one", txs, err)
		}
		sell, ok := txs[0].(accounting.StockSell)
		if !ok {
			t.Fatalf("got a transaction of type %T, want a sell", txs[0])
		}
		state.Gain = sell.RealizedGainLoss
		return state
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			tc.setup(b)
			if diff := cmp.Diff(tc.source, read(t, b.s)); diff != "" {
				t.Errorf("unexpected state before the backup (-want +got):\n%s", diff)
			}
			zipFile := filepath.Join(t.TempDir(), "backup.zip")
			b.ok(ExportToFile(t.Context(), b.s.stores(), zipFile))
			target := newRestoreTarget(t)
			b.ok(target.restoreFile(t, zipFile))
			if diff := cmp.Diff(tc.got, read(t, target)); diff != "" {
				t.Errorf("unexpected state after the restore (-want +got):\n%s", diff)
			}
			checkRestores(t, target) // from here on nothing changes any more
		})
	}
}

// withoutShareSources returns a copy of a backup in the format of an older etna.
func withoutShareSources(t *testing.T, zipFile string) string {
	t.Helper()
	return writeTestZip(t, editJSON(t, zipFile, transactionsFile, func(txs []TransactionV1) []TransactionV1 {
		for i := range txs {
			txs[i].StockOrder, txs[i].Lots = 0, nil
		}
		return txs
	}))
}

// etna accepts a difference of 0.0001 shares for each chosen lot and for the sum of a sell, and leaves a lot of 0.0001
// shares when it takes the oldest lots. The restore must accept all of that.
func TestRestoreAcceptsTheTolerance(t *testing.T) {
	part := func(lot accounting.LotSelection, quantity float64) accounting.LotSelection {
		lot.Quantity = quantity
		return lot
	}
	sellWithSmallLot := func(quantity float64) func(b *book) {
		return func(b *book) {
			b.buy("buy", "2024-01-01", quantity, 100)
			b.buy("buy 2", "2024-01-02", 0.0001, 1)
			b.sell("sell", "2024-02-01", quantity+0.0001, 120)
		}
	}
	vestLots := func(b *book, name string, lots ...accounting.LotSelection) {
		b.add(accounting.StockVest{
			Description: name, Date: getDate("2024-03-01"), SourceAccountID: b.rsu, TargetAccountID: b.inv, InstrumentID: b.instrument,
			VestingPrice: 7, CategoryID: b.category, LotSelections: lots,
		})
	}
	threeGrants := func(b *book) []accounting.LotSelection {
		for i := range 3 {
			b.grant(fmt.Sprint("grant ", i), fmt.Sprintf("2024-01-0%d", i+1), 5)
		}
		lots := b.openLots(b.rsu)
		for i := range lots {
			lots[i].Quantity = 5.0001
		}
		return lots
	}
	tcs := []struct {
		name  string
		setup func(b *book)
		// An older backup lacks the chosen lots, so it cannot tell these sells from sells of too many shares, or of other lots
		needsLots bool
	}{
		{name: "sell of 2 shares and a lot of the tolerance", setup: sellWithSmallLot(2)},
		{name: "sell of 3.5 shares and a lot of the tolerance", setup: sellWithSmallLot(3.5)},
		{name: "sell of 100 shares and a lot of the tolerance", setup: sellWithSmallLot(100)},
		{name: "sell of the tolerance from a float remainder", setup: func(b *book) {
			b.buy("buy", "2024-01-01", 0.8, 80)
			b.sell("sell", "2024-02-01", 0.7, 90)
			b.sell("sell 2", "2024-02-02", 0.1, 20)
			b.sellOf(b.instrument, "sell 3", "2024-02-03", 0.0001, 1, part(b.openLots(b.inv)[0], 0.0001))
		}},
		{name: "vest of the tolerance from a float remainder", setup: func(b *book) {
			b.grant("grant", "2024-01-01", 0.8)
			for i, quantity := range []float64{0.7, 0.1, 0.0001} {
				vestLots(b, fmt.Sprint("vest ", i), part(b.openLots(b.rsu)[0], quantity))
			}
		}},
		{name: "sell of the tolerance from a remainder that only etna has", needsLots: true, setup: func(b *book) {
			b.buy("buy", "2024-01-01", 0.9, 90)
			b.deleteTx(b.sell("undone", "2024-01-02", 0.3, 35)) // gives back a little more than 0.3 shares
			b.sell("sell", "2024-02-01", 0.9, 100)
			b.sellOf(b.instrument, "sell 2", "2024-02-02", 0.0001, 1, part(b.openLots(b.inv)[0], 0.0001))
		}},
		{name: "sell that leaves several small lots, and sells of them", needsLots: true, setup: func(b *book) {
			for i := range 3 {
				b.buy(fmt.Sprint("small ", i), fmt.Sprintf("2024-01-0%d", i+1), 0.0001, 1)
			}
			b.buy("buy", "2024-01-04", 5, 100)
			b.sell("sell", "2024-02-01", 5.0003, 120)
			for i, lot := range b.openLots(b.inv) {
				b.sellOf(b.instrument, fmt.Sprint("sell ", i), "2024-02-02", lot.Quantity, 2, lot)
			}
		}},
		{name: "sells of the tolerance more than their lots, and then of the others", needsLots: true, setup: func(b *book) {
			for i := range 4 {
				b.buy(fmt.Sprint("buy ", i), fmt.Sprintf("2024-01-0%d", i+1), 5, 100)
			}
			for i := range 3 {
				b.sellOf(b.instrument, fmt.Sprint("sell ", i), "2024-02-01", 5.0001, 120, part(b.openLots(b.inv)[0], 5.0001))
			}
			b.sell("sell the others", "2024-02-02", 5, 120)
		}},
		{name: "sell of more than the chosen lots, which are more than the lot has", needsLots: true, setup: func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			b.sellOf(b.instrument, "sell", "2024-02-01", 10.00018, 120, part(b.openLots(b.inv)[0], 10.00009))
		}},
		{name: "vest of the tolerance more than each lot", needsLots: true, setup: func(b *book) { vestLots(b, "vest", threeGrants(b)...) }},
		{name: "forfeit of the tolerance more than each lot", needsLots: true, setup: func(b *book) {
			b.add(accounting.StockForfeit{
				Description: "forfeit", Date: getDate("2024-03-01"), AccountID: b.rsu, InstrumentID: b.instrument, LotSelections: threeGrants(b),
			})
		}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			tc.setup(b)
			t.Run("with lots", func(t *testing.T) { checkRestores(t, b.s) })
			if tc.needsLots {
				return
			}
			t.Run("without lots", func(t *testing.T) {
				zipFile := filepath.Join(t.TempDir(), "backup.zip")
				if err := ExportToFile(t.Context(), b.s.stores(), zipFile); err != nil {
					t.Fatal(err)
				}
				target := newRestoreTarget(t)
				if err := target.restoreFile(t, withoutShareSources(t, zipFile)); err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(b.s.readState(t), target.readState(t)); diff != "" {
					t.Errorf("the restore changed the data (-original +restored):\n%s", diff)
				}
			})
		})
	}
}

// A backup of an older etna does not tell how the transactions got their shares. When the order by ID gets stuck, the
// order by date, which that etna used, can still work.
func TestRestoreWithoutShareSources(t *testing.T) {
	b := newBook(t)
	b.sellAroundRoundTrip("2024-06-01")
	want := b.s.readState(t)
	zipFile := filepath.Join(t.TempDir(), "backup.zip")
	b.ok(ExportToFile(t.Context(), b.s.stores(), zipFile))
	target := newRestoreTarget(t)
	b.ok(target.restoreFile(t, withoutShareSources(t, zipFile)))
	if diff := cmp.Diff(want, target.readState(t)); diff != "" {
		t.Errorf("the restore changed the data (-original +restored):\n%s", diff)
	}
}

// Two deleted instruments in one account must not share their lots: the cost of each sell comes from its own buy.
func TestRestoreKeepsDeletedInstrumentsApart(t *testing.T) {
	b := newBook(t)
	other := b.newInstrument("BBB")
	b.buy("buy a", "2024-01-01", 10, 100)
	b.buyOf(other, "buy b", "2024-01-02", 10, 700)
	b.sellOf(other, "sell b", "2024-02-01", 10, 750)
	b.sell("sell a", "2024-02-02", 4, 60)
	b.deleteInstrument(b.instrument)
	b.deleteInstrument(other)

	restored := checkRestores(t, b.s)

	instruments, err := restored.marketdata.ListInstruments(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(instruments) != 0 {
		t.Errorf("got the instruments %+v, want none: they are deleted", instruments)
	}
	// A new instrument with an old symbol must not take over the transactions
	id, err := restored.marketdata.CreateInstrument(t.Context(), marketdata.Instrument{Symbol: "AAA", Name: "new", Currency: currency.USD})
	if err != nil {
		t.Fatal(err)
	}
	returns, err := restored.accounting.ListInstrumentReturns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range returns {
		if r.InstrumentID == id {
			t.Errorf("the new instrument has the old trades: %+v", r)
		}
	}
}

func TestExportReportsMissingShares(t *testing.T) {
	tcs := []struct {
		name  string
		setup func(b *book)
		want  []string
	}{
		{"buy deleted after the sell", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.sell("my sell", "2024-02-01", 10, 120)
			b.deleteTx(buy)
		}, []string{`transaction 2 (stocksell, 2024-02-01, "my sell") needs 10 shares, but there are only 0`}},
		{"buy reduced after the sell", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.sell("my sell", "2024-02-01", 10, 120)
			b.update(buy, accounting.StockBuyUpdate{Quantity: ptr(5.0)})
		}, []string{`transaction 2 (stocksell, 2024-02-01, "my sell") needs 10 shares, but there are only 5`}},
		{"buy moved to another account after the sell", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.sell("my sell", "2024-02-01", 10, 120)
			b.update(buy, accounting.StockBuyUpdate{InvestmentAccountID: &b.inv2})
		}, []string{`transaction 2 (stocksell, 2024-02-01, "my sell") needs 10 shares, but there are only 0`}},
		{"shares sold twice, because an edit of the buy gave them back", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.sell("first sell", "2024-02-01", 10, 120)
			b.update(buy, accounting.StockBuyUpdate{Notes: ptr("typo")})
			b.sell("my sell", "2024-03-01", 10, 120)
		}, []string{`transaction 3 (stocksell, 2024-03-01, "my sell") needs 10 shares, but there are only 0`}},
		{"sell moved to an account without shares", func(b *book) {
			b.buy("buy", "2024-01-01", 10, 100)
			lots := b.openLots(b.inv)
			sell := b.sell("my sell", "2024-02-01", 10, 120)
			b.update(sell, accounting.StockSellUpdate{InvestmentAccountID: &b.inv2, LotSelections: lots})
		}, []string{`transaction 2 (stocksell, 2024-02-01, "my sell") needs 10 shares, but there are only 0`}},
		{"buy deleted after the transfer and the sell", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.move("2024-02-01", 10)
			b.deleteTx(buy)
			b.buy("enough", "2024-03-01", 2, 20)
			b.sell("good sell", "2024-03-02", 2, 20)
		}, []string{`transaction 2 (stocktransfer, 2024-02-01, "move") needs 10 shares, but there are only 0`}},
		{"buy deleted after the transfer and a sell in the target account", func(b *book) {
			buy := b.buy("buy", "2024-01-01", 10, 100)
			b.move("2024-02-01", 10)
			b.add(accounting.StockSell{
				Description: "my sell", Date: getDate("2024-03-01"), InvestmentAccountID: b.inv2, CashAccountID: b.cash,
				InstrumentID: b.instrument, Quantity: 10, TotalAmount: 120,
			})
			b.deleteTx(buy)
		}, []string{
			`transaction 2 (stocktransfer, 2024-02-01, "move") needs 10 shares, but there are only 0`,
			`transaction 3 (stocksell, 2024-03-01, "my sell") needs 10 shares, but there are only 0`,
		}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			tc.setup(b)
			zipFile := filepath.Join(t.TempDir(), "backup.zip")
			err := ExportToFile(t.Context(), b.s.stores(), zipFile)
			var incomplete *IncompleteError
			if !errors.As(err, &incomplete) {
				t.Fatalf("got error %v, want an IncompleteError", err)
			}
			var got []string
			for _, m := range incomplete.MissingShares {
				got = append(got, m.String())
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected missing shares (-want +got):\n%s", diff)
			}
			want := fmt.Sprintf("the backup %s was written, but it cannot be restored: %s. %s", zipFile, strings.Join(tc.want, "; "), MissingSharesHint)
			if err.Error() != want {
				t.Errorf("got error  %q\nwant error %q", err, want)
			}
			if data, err := readFromZip(zipFile); err != nil || len(data.Transactions) == 0 {
				t.Errorf("the zip has %d transactions and the error %v, want all data", len(data.Transactions), err)
			}

			target := newRestoreTarget(t)
			before := target.snapshot(t)
			err = target.restoreFile(t, zipFile)
			if !errors.Is(err, ErrInvalidBackup) || !strings.Contains(err.Error(), tc.want[0]) {
				t.Errorf("got error %v, want %v with %q", err, ErrInvalidBackup, tc.want[0])
			}
			target.checkUnchanged(t, before)
		})
	}
}

// The way out that the error describes must work: delete the transactions, the last one first, then enter or correct the
// purchase, then enter the transactions again.
func TestMissingSharesHintWorks(t *testing.T) {
	sellMoved := func(b *book) uint {
		return b.add(accounting.StockSell{
			Description: "sell", Date: getDate("2024-03-01"), InvestmentAccountID: b.inv2, CashAccountID: b.cash,
			InstrumentID: b.instrument, Quantity: 10, TotalAmount: 120,
		})
	}
	tcs := []struct {
		name  string
		spoil func(b *book, buy, sell uint, lots []accounting.LotSelection)
		undo  func(b *book, buy uint)
	}{
		{
			"buy deleted",
			func(b *book, buy, _ uint, _ []accounting.LotSelection) { b.deleteTx(buy) },
			func(b *book, _ uint) { b.buy("buy", "2024-01-01", 10, 100) },
		},
		{
			"buy reduced",
			func(b *book, buy, _ uint, _ []accounting.LotSelection) {
				b.update(buy, accounting.StockBuyUpdate{Quantity: ptr(5.0)})
			},
			func(b *book, buy uint) { b.update(buy, accounting.StockBuyUpdate{Quantity: ptr(10.0)}) },
		},
		{
			"sell moved to an account without shares",
			func(b *book, _, sell uint, lots []accounting.LotSelection) {
				b.update(sell, accounting.StockSellUpdate{InvestmentAccountID: &b.inv, LotSelections: lots})
			},
			func(_ *book, _ uint) {}, // the purchase is right
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			b := newBook(t)
			buy := b.buy("buy", "2024-01-01", 10, 100)
			move := b.move("2024-02-01", 10)
			lots := b.openLots(b.inv2)
			sell := sellMoved(b)
			want := b.s.readState(t)
			tc.spoil(b, buy, sell, lots)
			err := ExportToFile(t.Context(), b.s.stores(), filepath.Join(t.TempDir(), "backup.zip"))
			if err == nil || !strings.Contains(err.Error(), MissingSharesHint) {
				t.Fatalf("got error %v, want the hint", err)
			}

			b.deleteTx(sell)
			b.deleteTx(move)
			tc.undo(b, buy)
			b.move("2024-02-01", 10)
			sellMoved(b)
			if diff := cmp.Diff(want, b.s.readState(t)); diff != "" {
				t.Errorf("the way out gives another state than before the problem (-want +got):\n%s", diff)
			}
			checkRestores(t, b.s)
		})
	}
}

func TestExportReportsMissingSharesAndAttachments(t *testing.T) {
	b := newBook(t)
	buy := b.buy("buy", "2024-01-01", 10, 100)
	sell := b.sell("my sell", "2024-02-01", 10, 120)
	b.deleteTx(buy)
	attachment := b.s.addAttachment(t, "lost.jpg")
	b.ok(b.s.accounting.SetAttachmentID(t.Context(), sell, &attachment))
	path, err := b.s.filestore.GetFilePath(t.Context(), attachment)
	b.ok(err)
	b.ok(os.Remove(path))

	err = ExportToFile(t.Context(), b.s.stores(), filepath.Join(t.TempDir(), "backup.zip"))
	if err == nil {
		t.Fatal("got no error")
	}
	for _, want := range []string{"it cannot be restored: transaction 2 ", MissingSharesHint, "it is incomplete: attachment 1 ", MissingAttachmentHint} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("got error %q, want it to contain %q", err, want)
		}
	}
}
