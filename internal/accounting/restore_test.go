package accounting

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"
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
			selection := []LotSelection{{LotID: lots[0].Id, Quantity: 10}}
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
				{"sell with fees equal to the total", f.sell(1, 12, 12)},
				{"grant to a deleted account", f.grant(f.deletedAccount)},
				{"transfer to the same account", f.move(f.inv, f.inv, 1)},
				{"transfer dated before its shares", earlyMove},
				{"transfer to a deleted account", f.move(f.inv, f.deletedAccount, 1)},
				{"vest without a category", StockVest{Description: "vest", Date: f.day, SourceAccountID: f.rsu, TargetAccountID: f.inv, InstrumentID: f.instrument, VestingPrice: 7, LotSelections: selection}},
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
				id, err := f.store.RestoreTransaction(t.Context(), tc.tx)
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
			noVest, noForfeit, noGrant := vest, forfeit, f.grant(f.rsu)
			noVest.TargetAccountID, noForfeit.Quantity, noGrant.Quantity = 0, 0, -1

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
				{"forfeit without shares", noForfeit, "quantity must be positive"},
				{"sell of too many shares", f.sell(11, 12, 0), "not enough lots: need 1 more shares"},
				{"transfer of too many shares", f.move(f.inv, f.rsu, 12), "not enough lots: need 2 more shares"},
				{"vest without a grant", vest, "not enough lots: need 1 more shares"},
				{"forfeit without a grant", forfeit, "not enough lots: need 1 more shares"},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					_, err := f.store.RestoreTransaction(t.Context(), tc.tx)
					var invalid ErrValidation
					if !errors.As(err, &invalid) || !strings.Contains(err.Error(), tc.want) {
						t.Errorf("got error %v, want an ErrValidation with %q", err, tc.want)
					}
				})
			}
			if _, err := f.store.RestoreTransaction(t.Context(), EmptyTransaction{}); err == nil {
				t.Error("restored an unknown type, want an error")
			}
			_, count, err := f.store.ListTransactions(t.Context(), ListOpts{EndDate: f.day.AddDate(1, 0, 0)})
			if err != nil || count != 1 {
				t.Errorf("got %d transactions and error %v, want only the buy", count, err)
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
