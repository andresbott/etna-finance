package accounting

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/internal/marketdata"
)

type restoreFixture struct {
	store                                              *Store
	cash, inv, pension, rsu, eur, instrument, category uint
	deletedAccount, deletedInstrument                  uint
	day                                                time.Time
}

func newRestoreFixture(t *testing.T, db testdbs.TargetDb, name string) restoreFixture {
	t.Helper()
	ctx := t.Context()
	store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName(name))
	must := func(id uint, err error) uint {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f := restoreFixture{store: store, day: time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)}
	provider := must(store.CreateAccountProvider(ctx, AccountProvider{Name: "broker"}))
	account := func(name string, cur currency.Unit, accountType AccountType) uint {
		t.Helper()
		return must(store.CreateAccount(ctx, Account{AccountProviderID: provider, Name: name, Currency: cur, Type: accountType}))
	}
	f.cash = account("cash", currency.USD, CashAccountType)
	f.inv = account("stocks", currency.USD, InvestmentAccountType)
	f.pension = account("pension", currency.USD, PensionAccountType)
	f.rsu = account("rsu", currency.USD, RestrictedStockAccountType)
	f.eur = account("euro", currency.EUR, CashAccountType)
	f.instrument = must(mktStore.CreateInstrument(ctx, marketdata.Instrument{Symbol: "AAA", Name: "AAA", Currency: currency.USD}))
	f.category = must(store.CreateCategory(ctx, CategoryData{Name: "salary", Type: IncomeCategory}, 0))
	f.deletedAccount = must(store.CreateDeletedAccount(ctx))
	f.deletedInstrument = must(mktStore.CreateDeletedInstrument(ctx))
	return f
}

func (f restoreFixture) add(t *testing.T, tx Transaction) uint {
	t.Helper()
	id, err := f.store.CreateTransaction(t.Context(), tx)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f restoreFixture) buy(account uint, quantity, total float64) StockBuy {
	return StockBuy{
		Description: "buy", Date: f.day, InvestmentAccountID: account, CashAccountID: f.cash,
		InstrumentID: f.instrument, Quantity: quantity, TotalAmount: total, StockAmount: total,
	}
}

func (f restoreFixture) sell(quantity, total, fees float64) StockSell {
	return StockSell{
		Description: "sell", Date: f.day, InvestmentAccountID: f.inv, CashAccountID: f.cash,
		InstrumentID: f.instrument, Quantity: quantity, TotalAmount: total, Fees: fees,
	}
}

func (f restoreFixture) grant(account uint) StockGrant {
	return StockGrant{Description: "grant", Date: f.day, AccountID: account, InstrumentID: f.instrument, Quantity: 10, FairMarketValue: 5}
}

func (f restoreFixture) move(source, target uint, quantity float64) StockTransfer {
	return StockTransfer{Description: "move", Date: f.day, SourceAccountID: source, TargetAccountID: target, InstrumentID: f.instrument, Quantity: quantity}
}

// A restore accepts what later changes make possible. A new entry with the same content is still refused.
func TestCreateTransactionStaysStrict(t *testing.T) {
	onDeletedInstrument := func(tx StockBuy, id uint) StockBuy { tx.InstrumentID = id; return tx }
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestCreateTransactionStaysStrict")
			f.add(t, f.buy(f.inv, 10, 100))
			grant := f.add(t, f.grant(f.rsu))
			lots, err := f.store.ListLots(t.Context(), ListLotsOpts{AccountID: f.rsu})
			if err != nil || len(lots) != 1 {
				t.Fatalf("got lots %v of grant %d and error %v, want one lot", lots, grant, err)
			}
			selection := []LotSelection{{LotID: lots[0].ID, Quantity: 10}}
			bought, err := f.store.ListLots(t.Context(), ListLotsOpts{AccountID: f.inv})
			if err != nil || len(bought) != 1 {
				t.Fatalf("got lots %v and error %v, want the one of the buy", bought, err)
			}
			sellOf := func(quantity, chosen float64) StockSell {
				sell := f.sell(quantity, 120, 0)
				sell.LotSelections = []LotSelection{{LotID: bought[0].ID, Quantity: chosen}}
				return sell
			}
			tooMany := []LotSelection{{LotID: lots[0].ID, Quantity: 10.0002}}
			noShares := []LotSelection{{LotID: lots[0].ID, Quantity: 0}}
			earlyMove := f.move(f.inv, f.pension, 1)
			earlyMove.Date = f.day.AddDate(0, -1, 0)

			tcs := []struct {
				name string
				tx   Transaction
			}{
				{"buy in a deleted account", f.buy(f.deletedAccount, 1, 10)},
				{"buy in no account", f.buy(0, 1, 10)},
				{"buy of a deleted instrument", onDeletedInstrument(f.buy(f.inv, 1, 10), f.deletedInstrument)},
				{"buy of no instrument", onDeletedInstrument(f.buy(f.inv, 1, 10), 0)},
				{"buy in a restricted stock account", f.buy(f.rsu, 1, 10)},
				{"buy with cash of another currency", StockBuy{Description: "buy", Date: f.day, InvestmentAccountID: f.inv, CashAccountID: f.eur, InstrumentID: f.instrument, Quantity: 1, TotalAmount: 10, StockAmount: 10}},
				{"sell of more than the position", f.sell(10.00005, 120, 0)},
				{"sell of more than the chosen shares", sellOf(5.0002, 5)},
				{"sell of less than the chosen shares", sellOf(5, 5.0002)},
				{"sell of more than the chosen lot has", sellOf(10.0002, 10.0002)},
				{"vest of more than the chosen lot has", StockVest{Description: "vest", Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, VestingPrice: 7, CategoryID: f.category, LotSelections: tooMany}},
				{"forfeit of more than the chosen lot has", StockForfeit{Description: "forfeit", Date: f.day, AccountID: f.rsu, InstrumentID: f.instrument, LotSelections: tooMany}},
				{"sell with fees equal to the total", f.sell(1, 12, 12)},
				{"grant to a deleted account", f.grant(f.deletedAccount)},
				{"transfer to the same account", f.move(f.inv, f.inv, 1)},
				{"transfer dated before its shares", earlyMove},
				{"transfer to a deleted account", f.move(f.inv, f.deletedAccount, 1)},
				{"vest without a category", StockVest{Description: "vest", Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, VestingPrice: 7, LotSelections: selection}},
				{"vest of 0 shares", StockVest{Description: "vest", Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, VestingPrice: 7, CategoryID: f.category, LotSelections: noShares}},
				{"forfeit of 0 shares", StockForfeit{Description: "forfeit", Date: f.day, AccountID: f.rsu, InstrumentID: f.instrument, LotSelections: noShares}},
				{"forfeit in a deleted account", StockForfeit{Description: "forfeit", Date: f.day, AccountID: f.deletedAccount, InstrumentID: f.instrument, LotSelections: selection}},
				{"income in a pension account", Income{Description: "income", Amount: 1, AccountID: f.pension, Date: f.day}},
				{"income without a description", Income{Amount: 1, AccountID: f.cash, Date: f.day}},
				{"income in a deleted account", Income{Description: "income", Amount: 1, AccountID: f.deletedAccount, Date: f.day}},
			}
			_, before, err := f.store.ListTransactions(t.Context(), ListOpts{EndDate: f.day.AddDate(1, 0, 0)})
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					if id, err := f.store.CreateTransaction(t.Context(), tc.tx); err == nil {
						t.Errorf("created transaction %d, want an error", id)
					}
				})
			}
			_, after, err := f.store.ListTransactions(t.Context(), ListOpts{EndDate: f.day.AddDate(1, 0, 0)})
			if err != nil {
				t.Fatal(err)
			}
			if before != after {
				t.Errorf("got %d transactions after the refused ones, want %d", after, before)
			}

			if _, err := f.store.CreateAccountProvider(t.Context(), AccountProvider{}); err == nil {
				t.Error("created a provider without a name")
			}
			if _, err := f.store.CreateAccount(t.Context(), Account{Name: "a", Currency: currency.USD, Type: CashAccountType}); err == nil {
				t.Error("created an account without a provider")
			}
			if _, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Currency: currency.USD, Type: CashAccountType}); err == nil {
				t.Error("created an account without a name")
			}
			if _, err := f.store.CreateCategory(t.Context(), CategoryData{Type: IncomeCategory}, 0); err == nil {
				t.Error("created a category without a name")
			}
		})
	}
}

func TestRestoreTransaction(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestRestoreTransaction")
			deleted, noInstrument := f.deletedAccount, f.deletedInstrument
			later := f.day.AddDate(0, 1, 0)
			// Each stock position is of the deleted instrument. All sells and moves are dated before the shares.
			tcs := []struct {
				name string
				tx   Transaction
			}{
				{"income without description or amount", Income{AccountID: f.pension, Date: f.day}},
				{"expense without description or amount", Expense{AccountID: f.pension, Date: f.day}},
				{"transfer to the same account", Transfer{OriginAccountID: f.inv, TargetAccountID: f.inv, OriginAmount: 1, TargetAmount: 1, Date: f.day}},
				{"balance status", BalanceStatus{AccountID: f.rsu, Amount: 1, Date: f.day}},
				{"revaluation", Revaluation{AccountID: f.cash, Amount: 1, Balance: 2, Date: f.day}},
				{"buy", StockBuy{Date: later, InvestmentAccountID: deleted, CashAccountID: f.eur, InstrumentID: noInstrument, Quantity: 10, TotalAmount: 100, StockAmount: 100}},
				{"sell", StockSell{Date: f.day, InvestmentAccountID: deleted, CashAccountID: f.eur, InstrumentID: noInstrument, Quantity: 4, TotalAmount: 60, Fees: 60}},
				{"stock transfer", StockTransfer{Date: f.day, SourceAccountID: deleted, TargetAccountID: f.inv, InstrumentID: noInstrument, Quantity: 2}},
				{"grant", StockGrant{Date: later, AccountID: f.rsu, InstrumentID: noInstrument, Quantity: 5, FairMarketValue: 2}},
				{"vest", StockVest{Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: noInstrument, Quantity: 3, VestingPrice: 7}},
				{"forfeit", StockForfeit{Date: f.day, AccountID: f.rsu, InstrumentID: noInstrument, Quantity: 1}},
				{"sell of all shares and a rounding error", StockSell{Date: f.day, InvestmentAccountID: deleted, CashAccountID: f.cash, InstrumentID: noInstrument, Quantity: 4.00005, TotalAmount: 50}},
			}
			var last uint
			for _, tc := range tcs {
				id, err := f.store.RestoreTransaction(t.Context(), tc.tx, nil)
				if err != nil {
					t.Fatalf("%s: %v", tc.name, err)
				}
				last = id
			}

			got := map[uint][2]float64{}
			positions, err := f.store.ListAllPositions(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range positions {
				if p.InstrumentID != noInstrument {
					t.Errorf("unexpected position %+v", p)
				}
				got[p.AccountID] = [2]float64{p.Quantity, p.CostBasis}
			}
			// stocks: 2 moved shares at 10 and 3 vested ones at 7. rsu: 1 of 5 granted shares at 2.
			want := map[uint][2]float64{f.inv: {5, 41}, f.rsu: {1, 2}}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("unexpected positions (-want +got):\n%s", diff)
			}

			tx, err := f.store.GetTransaction(t.Context(), last)
			if err != nil {
				t.Fatal(err)
			}
			sell, ok := tx.(StockSell)
			if !ok {
				t.Fatalf("got %T, want a StockSell", tx)
			}
			if sell.Quantity != 4.00005 || sell.CostBasis != 40 || sell.RealizedGainLoss != 10 {
				t.Errorf("got quantity %v, cost %v and gain %v, want 4.00005, 40 and 10", sell.Quantity, sell.CostBasis, sell.RealizedGainLoss)
			}
		})
	}
}

func TestRestoreTransactionErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestRestoreTransactionErrors")
			f.add(t, f.buy(f.inv, 10, 100))
			noInstrument := f.sell(1, 12, 0)
			noInstrument.InstrumentID = 0
			vest := StockVest{Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, Quantity: 1}
			forfeit := StockForfeit{Date: f.day, AccountID: f.rsu, InstrumentID: f.instrument, Quantity: 1}
			noVest, negativeVest, negativeForfeit, noGrant := vest, vest, forfeit, f.grant(f.rsu)
			noVest.TargetAccountID, negativeVest.Quantity, negativeForfeit.Quantity, noGrant.Quantity = 0, -5, -1e-12, -1

			tcs := []struct {
				name string
				tx   Transaction
				want string
			}{
				{"income without an account", Income{Date: f.day}, "account id is required"},
				{"buy without an account", f.buy(0, 1, 10), "account id is required"},
				{"sell without an instrument", noInstrument, "instrument id is required"},
				{"sell without shares", f.sell(0, 0, 0), "quantity must be positive"},
				{"grant of a negative quantity", noGrant, "quantity must be positive"},
				{"transfer without a target", f.move(f.inv, 0, 1), "account id is required"},
				{"vest without a target", noVest, "account id is required"},
				{"vest of a negative quantity", negativeVest, "quantity must not be negative"},
				{"forfeit of a negative quantity", negativeForfeit, "quantity must not be negative"},
				{"transfer without shares", f.move(f.inv, f.rsu, 0), "quantity must be positive"},
				{"sell of too many shares", f.sell(11, 12, 0), "not enough lots: need 1 more shares"},
				{"sell of more than the tolerance", f.sell(10.0002, 12, 0), "not enough lots"},
				{"transfer of too many shares", f.move(f.inv, f.rsu, 12), "not enough lots: need 2 more shares"},
				{"vest without a grant", vest, "not enough lots: need 1 more shares"},
				{"forfeit without a grant", forfeit, "not enough lots: need 1 more shares"},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					_, err := f.store.RestoreTransaction(t.Context(), tc.tx, nil)
					var invalid ValidationError
					if !errors.As(err, &invalid) || !strings.Contains(err.Error(), tc.want) {
						t.Errorf("got error %v, want a ValidationError with %q", err, tc.want)
					}
				})
			}
			if _, err := f.store.RestoreTransaction(t.Context(), EmptyTransaction{}, nil); err == nil {
				t.Error("restored an unknown type, want an error")
			}
			_, count, err := f.store.ListTransactions(t.Context(), ListOpts{EndDate: f.day.AddDate(1, 0, 0)})
			if err != nil || count != 1 {
				t.Errorf("got %d transactions and error %v, want only the buy", count, err)
			}
		})
	}
}

// etna stores these when a vest or forfeit is edited, or when a transaction takes the rest of a lot after a rounding error.
func TestRestoreTransactionWithoutShares(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestRestoreTransactionWithoutShares")
			const rest = 8e-17
			gone := []UsedLot{{OpenDate: f.day, CostPerShare: 5, Quantity: rest}}
			vest := StockVest{Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, VestingPrice: 7}
			forfeit := StockForfeit{Date: f.day, AccountID: f.rsu, InstrumentID: f.instrument}
			restVest, restForfeit := vest, forfeit
			restVest.Quantity, restForfeit.Quantity = rest, rest
			for _, tc := range []struct {
				name string
				tx   Transaction
				used []UsedLot
			}{
				{"vest of 0 shares", vest, nil},
				{"forfeit of 0 shares", forfeit, nil},
				{"vest of a rounding error", restVest, nil},
				{"forfeit of a rounding error", restForfeit, gone},
				{"transfer of a rounding error", f.move(f.inv, f.pension, rest), gone},
				{"sell of a rounding error", f.sell(rest, 1, 0), nil},
				{"sell of a rounding error from a lost lot", f.sell(rest, 1, 0), gone},
			} {
				if _, err := f.store.RestoreTransaction(t.Context(), tc.tx, tc.used); err != nil {
					t.Errorf("%s: %v", tc.name, err)
				}
			}
			positions, err := f.store.ListAllPositions(t.Context())
			if err != nil || len(positions) != 0 {
				t.Errorf("got the positions %v and error %v, want none", positions, err)
			}
		})
	}
}

// The used lots of a sell can differ from its quantity by up to LotQtyEpsilon. The restore must take the lots.
func TestRestoreSellTakesUsedLotsExactly(t *testing.T) {
	tcs := []struct {
		name           string
		quantity, used float64
		want           map[float64]float64
		wantCost       float64
	}{
		{"closes the lot", 9.99995, 10, map[float64]float64{2000: 10}, 10000},
		{"closes the lot, with the whole tolerance", 9.9999, 10, map[float64]float64{2000: 10}, 10000},
		{"takes less than its quantity", 10.0001, 10, map[float64]float64{2000: 10}, 10000},
		{"takes more than the lot has", 10.0001, 10.0001, map[float64]float64{2000: 10}, 10000.1},
	}
	for _, db := range testdbs.DBs() {
		for _, tc := range tcs {
			t.Run(db.DbType()+"/"+tc.name, func(t *testing.T) {
				f := newRestoreFixture(t, db, "exactlots"+strings.NewReplacer(" ", "", ",", "").Replace(tc.name))
				f.add(t, f.buy(f.inv, 10, 10000))
				f.add(t, f.buy(f.inv, 10, 20000))
				used := []UsedLot{{OpenDate: f.day, CostPerShare: 1000, Quantity: tc.used}}
				id, err := f.store.RestoreTransaction(t.Context(), f.sell(tc.quantity, 12000, 0), used)
				if err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(tc.want, f.lotsOf(t, f.inv)); diff != "" {
					t.Errorf("unexpected lots (-want +got):\n%s", diff)
				}
				tx, err := f.store.GetTransaction(t.Context(), id)
				if err != nil {
					t.Fatal(err)
				}
				if sell := txAs[StockSell](t, tx); sell.CostBasis != tc.wantCost {
					t.Errorf("got the cost %v, want %v", sell.CostBasis, tc.wantCost)
				}
			})
		}
	}
}

func TestTakeShares(t *testing.T) {
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	// Lots with the same cost are equal
	lot := func(cost, quantity float64) UsedLot {
		return UsedLot{OpenDate: day, CostPerShare: cost, Quantity: quantity}
	}
	list := func(lots ...UsedLot) []UsedLot { return lots }
	tcs := []struct {
		name     string
		lots     []UsedLot
		quantity float64
		used     []UsedLot
		isSell   bool
		want     []LotShares
		wantOK   bool
	}{
		{"the oldest lots", list(lot(1, 5), lot(2, 5)), 7, nil, false, []LotShares{{0, 5}, {1, 2}}, true},
		{"a sell leaves small lots", list(lot(1, 0.0001), lot(2, 5), lot(3, 0.0001)), 5.0002, nil, true, []LotShares{{1, 5}}, true},
		{"a sell of the tolerance takes nothing", list(lot(1, 5)), 0.0001, nil, true, nil, true},
		{"other transactions take small lots", list(lot(1, 0.0001), lot(2, 5)), 5.0001, nil, false, []LotShares{{0, 0.0001}, {1, 5}}, true},
		{"the equal lot with exactly the used shares", list(lot(1, 5), lot(1, 2)), 2, list(lot(1, 2)), true, []LotShares{{1, 2}}, true},
		{"the equal lot with enough shares", list(lot(1, 1), lot(1, 5)), 2, list(lot(1, 2)), true, []LotShares{{1, 2}}, true},
		{"the equal lot with a little less", list(lot(1, 1), lot(1, 1.9999)), 2, list(lot(1, 2)), true, []LotShares{{1, 2}}, true},
		{"several equal lots", list(lot(1, 1), lot(2, 9), lot(1, 1)), 2, list(lot(1, 2)), true, []LotShares{{0, 1}, {2, 1}}, true},
		{"the tolerance from a used lot without shares", list(lot(1, 0), lot(2, 5)), 0.0001, list(lot(1, 0.0001)), true, []LotShares{{0, 0.0001}}, true},
		{"nothing more from a lot that it has emptied", list(lot(1, 5), lot(2, 5)), 10.0001, list(lot(1, 5), lot(1, 0.0001), lot(2, 5)), false, []LotShares{{0, 5}, {1, 5}}, true},
		{"the tolerance from an equal lot without shares", list(lot(1, 5), lot(1, 0)), 5.0001, list(lot(1, 5), lot(1, 0.0001)), false, []LotShares{{0, 5}, {1, 0.0001}}, true},
		{"the tolerance without a used lot and without shares", list(lot(1, 0)), 0.0001, nil, true, nil, false},
		{"more than the tolerance from a used lot without shares", list(lot(1, 0)), 0.0002, list(lot(1, 0.0002)), true, nil, false},
		{"too many shares", list(lot(1, 5)), 5.0002, nil, true, nil, false},
		{"too many shares of a used lot", list(lot(1, 5)), 5.0002, list(lot(1, 5.0002)), true, nil, false},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.lots)
			got, ok := TakeShares(tc.lots, tc.quantity, tc.used, tc.isSell)
			if ok != tc.wantOK {
				t.Fatalf("got %v and the shares %v, want %v", ok, got, tc.wantOK)
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateApprox(0, 1e-12)); ok && diff != "" {
				t.Errorf("unexpected shares (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(before, tc.lots); diff != "" {
				t.Errorf("the lots of the caller changed (-before +after):\n%s", diff)
			}
		})
	}
}

// The store closes a lot when it has no shares left, so a transaction cannot take the last 0.0001 from it again.
func TestRestoreTakesFromAnEmptiedLotOnce(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestRestoreTakesFromAnEmptiedLotOnce")
			tcs := []struct {
				name string
				tx   Transaction
			}{
				{"sell", f.sell(10.0001, 200, 0)},
				{"transfer", f.move(f.inv, f.pension, 10.0001)},
				{"vest", StockVest{Date: f.day, SourceAccountID: f.inv, TargetAccountID: f.pension, InstrumentID: f.instrument, Quantity: 10.0001, VestingPrice: 30, CategoryID: f.category}},
				{"forfeit", StockForfeit{Date: f.day, AccountID: f.inv, InstrumentID: f.instrument, Quantity: 10.0001}},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					f.add(t, f.buy(f.inv, 5, 50))
					f.add(t, f.buy(f.inv, 5, 100))
					used := []UsedLot{{f.day, 10, 5}, {f.day, 10, 0.0001}, {f.day, 20, 5}}
					if _, err := f.store.RestoreTransaction(t.Context(), tc.tx, used); err != nil {
						t.Fatal(err)
					}
					lots, err := f.store.ListLots(t.Context(), ListLotsOpts{})
					if err != nil {
						t.Fatal(err)
					}
					for _, lot := range lots {
						if lot.Status != LotClosed && (lot.AccountID == f.inv || lot.Quantity <= 0) {
							t.Errorf("got the open lot %+v, want none without shares and none in the source account", lot)
						}
					}
				})
			}
		})
	}
}

func TestCreateDeletedAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestCreateDeletedAccount")
			if _, err := f.store.GetAccount(t.Context(), f.deletedAccount); !errors.Is(err, ErrAccountNotFound) {
				t.Errorf("got error %v, want %v", err, ErrAccountNotFound)
			}
			accounts, err := f.store.ListAccountsMap(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := accounts[f.deletedAccount]; ok || len(accounts) != 5 {
				t.Errorf("got the accounts %v, want the 5 others", accounts)
			}
			second, err := f.store.CreateDeletedAccount(t.Context())
			if err != nil || second == f.deletedAccount {
				t.Errorf("got ID %d and error %v for a second one, want a new ID", second, err)
			}
		})
	}
}

// lotsOf returns the quantities of the open lots of an account by their cost per share.
func (f restoreFixture) lotsOf(t *testing.T, account uint) map[float64]float64 {
	t.Helper()
	lots, err := f.store.ListLots(t.Context(), ListLotsOpts{AccountID: account})
	if err != nil {
		t.Fatal(err)
	}
	open := map[float64]float64{}
	for _, lot := range lots {
		if lot.Quantity > 0 {
			open[lot.CostPerShare] += lot.Quantity
		}
	}
	return open
}

func TestRestoreTransactionUsedLots(t *testing.T) {
	// Each position has 10 shares at 10, then 10 at 20, then 10 at 30, one day apart
	lot := func(f restoreFixture, number int, quantity float64) UsedLot {
		return UsedLot{OpenDate: f.day.AddDate(0, 0, number), CostPerShare: float64(number * 10), Quantity: quantity}
	}
	tcs := []struct {
		name     string
		used     func(f restoreFixture) []UsedLot
		quantity float64
		want     map[float64]float64 // the shares that stay, by cost per share
		wantCost float64             // the cost of the shares that are taken
	}{
		{"no used lots", func(restoreFixture) []UsedLot { return nil }, 12, map[float64]float64{20: 8, 30: 10}, 140},
		{"used lots", func(f restoreFixture) []UsedLot { return []UsedLot{lot(f, 3, 10), lot(f, 2, 2)} }, 12, map[float64]float64{10: 10, 20: 8}, 340},
		{"one lot used twice", func(f restoreFixture) []UsedLot { return []UsedLot{lot(f, 3, 4), lot(f, 3, 6)} }, 10, map[float64]float64{10: 10, 20: 10}, 300},
		{"one lot used twice for more than it has", func(f restoreFixture) []UsedLot { return []UsedLot{lot(f, 3, 8), lot(f, 3, 8)} }, 16, map[float64]float64{10: 4, 20: 10}, 360},
		{"too few used lots", func(f restoreFixture) []UsedLot { return []UsedLot{lot(f, 3, 5)} }, 12, map[float64]float64{10: 3, 20: 10, 30: 5}, 220},
		{"a used lot has too few shares", func(f restoreFixture) []UsedLot { return []UsedLot{lot(f, 3, 12)} }, 12, map[float64]float64{10: 8, 20: 10}, 320},
		{"a used lot with another date", func(f restoreFixture) []UsedLot {
			gone := lot(f, 3, 10)
			gone.OpenDate = f.day
			return []UsedLot{gone}
		}, 10, map[float64]float64{20: 10, 30: 10}, 100},
		{"a used lot with another cost", func(f restoreFixture) []UsedLot {
			gone := lot(f, 3, 10)
			gone.CostPerShare = 1
			return []UsedLot{gone, lot(f, 2, 2)}
		}, 12, map[float64]float64{20: 8, 30: 10}, 140},
		{"a rounding error more than all shares", func(f restoreFixture) []UsedLot {
			return []UsedLot{lot(f, 3, 10), lot(f, 1, 10), lot(f, 2, 10.00005)}
		}, 30.00005, map[float64]float64{}, 600},
		{"a rounding error less than a lot", func(f restoreFixture) []UsedLot {
			return []UsedLot{lot(f, 3, 9.999999999999998)}
		}, 9.999999999999998, map[float64]float64{10: 10, 20: 10}, 300},
	}
	kinds := []struct {
		name string
		// tx takes the shares from the account
		tx func(f restoreFixture, quantity float64) (tx Transaction, account, target uint)
	}{
		{"sell", func(f restoreFixture, quantity float64) (Transaction, uint, uint) {
			return f.sell(quantity, 1000, 0), f.inv, 0
		}},
		{"transfer", func(f restoreFixture, quantity float64) (Transaction, uint, uint) {
			return f.move(f.inv, f.pension, quantity), f.inv, f.pension
		}},
		{"vest", func(f restoreFixture, quantity float64) (Transaction, uint, uint) {
			return StockVest{Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.pension, InstrumentID: f.instrument, Quantity: quantity, VestingPrice: 7}, f.rsu, 0
		}},
		{"forfeit", func(f restoreFixture, quantity float64) (Transaction, uint, uint) {
			return StockForfeit{Date: f.day, AccountID: f.rsu, InstrumentID: f.instrument, Quantity: quantity}, f.rsu, 0
		}},
	}
	approx := cmpopts.EquateApprox(0, LotQtyEpsilon)
	for _, db := range testdbs.DBs() {
		for _, kind := range kinds {
			for _, tc := range tcs {
				t.Run(db.DbType()+"/"+kind.name+"/"+tc.name, func(t *testing.T) {
					f := newRestoreFixture(t, db, "usedlots"+strings.ReplaceAll(kind.name+tc.name, " ", ""))
					tx, account, target := kind.tx(f, tc.quantity)
					for number := range 3 {
						grant := f.grant(account)
						grant.Date, grant.FairMarketValue = f.day.AddDate(0, 0, number+1), float64(number+1)*10
						f.add(t, grant)
					}
					id, err := f.store.RestoreTransaction(t.Context(), tx, tc.used(f))
					if err != nil {
						t.Fatal(err)
					}
					if diff := cmp.Diff(tc.want, f.lotsOf(t, account), approx); diff != "" {
						t.Errorf("unexpected lots (-want +got):\n%s", diff)
					}
					if target != 0 {
						cost := 0.0
						for costPerShare, quantity := range f.lotsOf(t, target) {
							cost += costPerShare * quantity
						}
						if diff := cmp.Diff(tc.wantCost, cost, approx); diff != "" {
							t.Errorf("unexpected cost of the moved shares (-want +got):\n%s", diff)
						}
					}
					stored, err := f.store.GetTransaction(t.Context(), id)
					if err != nil {
						t.Fatal(err)
					}
					if sell, ok := stored.(StockSell); ok && sell.CostBasis != tc.wantCost {
						t.Errorf("got the cost %v, want %v", sell.CostBasis, tc.wantCost)
					}
				})
			}
		}
	}
}

func TestListShareSources(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "TestListShareSources")
			later := f.day.AddDate(0, 0, 1)
			target, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Name: "stocks 2", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}

			income := f.add(t, Income{Description: "income", Amount: 1, AccountID: f.cash, Date: f.day})
			buy := f.add(t, f.buy(f.inv, 10, 100))
			secondBuy := f.buy(f.inv, 10, 200)
			secondBuy.Date = later
			buy2 := f.add(t, secondBuy)
			sell := f.add(t, f.sell(4, 60, 0))
			move := f.move(f.inv, target, 8)
			move.Date = later
			moved := f.add(t, move)
			grant := f.add(t, f.grant(f.rsu))
			granted, err := f.store.ListLots(t.Context(), ListLotsOpts{AccountID: f.rsu})
			if err != nil || len(granted) != 1 {
				t.Fatalf("got lots %v and error %v, want the one of the grant", granted, err)
			}
			vested := f.add(t, StockVest{
				Description: "vest", Date: later, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument,
				VestingPrice: 7, CategoryID: f.category, LotSelections: []LotSelection{{LotID: granted[0].ID, Quantity: 6}},
			})
			forfeited := f.add(t, StockForfeit{
				Description: "forfeit", Date: later, AccountID: f.rsu, InstrumentID: f.instrument,
				LotSelections: []LotSelection{{LotID: granted[0].ID, Quantity: 4}},
			})
			notes := "typo"
			if err := f.store.UpdateTransaction(t.Context(), StockSellUpdate{Notes: &notes}, sell); err != nil {
				t.Fatal(err)
			}

			check := func(wantOrder []uint, want map[uint][]UsedLot) {
				t.Helper()
				sources, err := f.store.ListShareSources(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if source, ok := sources[income]; ok {
					t.Errorf("got the source %v for an income, want none", source)
				}
				order := slices.SortedFunc(maps.Keys(sources), func(a, b uint) int {
					return int(sources[a].Order) - int(sources[b].Order)
				})
				if diff := cmp.Diff(wantOrder, order); diff != "" {
					t.Errorf("unexpected order (-want +got):\n%s", diff)
				}
				got := map[uint][]UsedLot{}
				for id, source := range sources {
					if len(source.Lots) > 0 {
						got[id] = source.Lots
					}
				}
				if diff := cmp.Diff(want, got); diff != "" {
					t.Errorf("unexpected lots (-want +got):\n%s", diff)
				}
			}
			check([]uint{buy, buy2, moved, grant, vested, forfeited, sell}, map[uint][]UsedLot{
				sell:      {{f.day, 10, 4}},
				moved:     {{f.day, 10, 6}, {later, 20, 2}},
				vested:    {{f.day, 5, 6}},
				forfeited: {{f.day, 5, 4}},
			})

			// The lots of a deleted buy are gone, but the moved shares keep its date and cost
			if err := f.store.DeleteTransaction(t.Context(), buy); err != nil {
				t.Fatal(err)
			}
			check([]uint{buy2, moved, grant, vested, forfeited, sell}, map[uint][]UsedLot{
				moved:     {{f.day, 10, 6}, {later, 20, 2}},
				vested:    {{f.day, 5, 6}},
				forfeited: {{f.day, 5, 4}},
			})

			// A vest without its lots must not name the lots that it created
			if err := f.store.db.Where("1 = 1").Delete(&dbLotDisposal{}).Error; err != nil {
				t.Fatal(err)
			}
			check([]uint{buy2, moved, grant, vested, forfeited, sell}, map[uint][]UsedLot{
				moved: {{f.day, 10, 6}, {later, 20, 2}},
			})
		})
	}
}
