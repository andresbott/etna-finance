package backup

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestOrderTransactions(t *testing.T) {
	const account, other, instrument = 1, 2, 5
	tx := func(id uint, txType, date string, quantity float64) TransactionV1 {
		v1 := TransactionV1{Id: id, Type: txType, Date: getDate(date), Quantity: quantity, InstrumentID: instrument}
		switch txType {
		case txTypeStockBuy, txTypeStockSell:
			v1.InvestmentAccountID = account
		case txTypeStockGrant, txTypeStockForfeit:
			v1.AccountID = account
		case txTypeStockTransfer, txTypeStockVest:
			v1.SourceAccountID, v1.TargetAccountID = account, other
		}
		return v1
	}
	buy := func(id uint, quantity float64) TransactionV1 { return tx(id, txTypeStockBuy, "2024-01-01", quantity) }
	sell := func(id uint, quantity float64) TransactionV1 { return tx(id, txTypeStockSell, "2024-01-02", quantity) }
	back := func(id uint, quantity float64) TransactionV1 {
		v1 := tx(id, txTypeStockTransfer, "2024-01-02", quantity)
		v1.SourceAccountID, v1.TargetAccountID = other, account
		return v1
	}
	order := func(v1 TransactionV1, order uint) TransactionV1 { v1.StockOrder = order; return v1 }
	dated := func(v1 TransactionV1, date string) TransactionV1 { v1.Date = getDate(date); return v1 }
	otherInstrument := func(v1 TransactionV1) TransactionV1 { v1.InstrumentID++; return v1 }

	tcs := []struct {
		name        string
		txs         []TransactionV1
		want        []uint
		wantMissing map[uint]float64 // the available shares for each ID
	}{
		{name: "none"},
		{
			name: "by ID, not by date",
			txs:  []TransactionV1{tx(3, txTypeStockBuy, "2020-01-01", 1), sell(2, 1), buy(1, 1)},
			want: []uint{1, 2, 3},
		},
		{
			name: "a sell waits for its shares",
			txs:  []TransactionV1{sell(1, 10), buy(2, 4), buy(3, 6), buy(4, 1)},
			want: []uint{2, 3, 1, 4},
		},
		{
			name: "a waiting transfer brings the shares of another waiting one",
			txs:  []TransactionV1{back(1, 5), tx(2, txTypeStockTransfer, "2024-01-01", 5), buy(3, 5), sell(4, 5)},
			want: []uint{3, 2, 1, 4},
		},
		{
			name: "vest and forfeit take from the grants",
			txs:  []TransactionV1{tx(1, txTypeStockVest, "2024-01-01", 2), tx(2, txTypeStockForfeit, "2024-01-01", 1), tx(3, txTypeStockGrant, "2024-01-01", 3)},
			want: []uint{3, 1, 2},
		},
		{
			name: "sums with rounding errors",
			txs:  []TransactionV1{buy(1, 0.1), buy(2, 0.2), sell(3, 0.3), buy(4, 10), sell(5, 10.00005)},
			want: []uint{1, 2, 3, 4, 5},
		},
		{
			name:        "more than the rounding",
			txs:         []TransactionV1{buy(1, 10), sell(2, 10.001)},
			want:        []uint{1},
			wantMissing: map[uint]float64{2: 10},
		},
		{
			name:        "the shares of another instrument do not count",
			txs:         []TransactionV1{otherInstrument(buy(1, 10)), sell(2, 5)},
			want:        []uint{1},
			wantMissing: map[uint]float64{2: 0},
		},
		{
			name:        "the shares of another account do not count",
			txs:         []TransactionV1{buy(1, 10), tx(2, txTypeStockTransfer, "2024-01-01", 8), sell(3, 5)},
			want:        []uint{1, 2},
			wantMissing: map[uint]float64{3: 2},
		},
		{
			name: "by stock order, not by ID",
			txs:  []TransactionV1{order(buy(1, 9), 1), order(sell(2, 1), 5), order(tx(3, txTypeStockTransfer, "2024-01-02", 1), 4), order(tx(4, txTypeStockForfeit, "2024-01-02", 1), 2)},
			want: []uint{1, 4, 3, 2},
		},
		{
			name: "an edited buy stays before the sells that were entered after it",
			txs:  []TransactionV1{order(buy(1, 1), 9), order(buy(2, 1), 2), order(sell(3, 1), 3), order(buy(4, 1), 4)},
			want: []uint{1, 2, 3, 4},
		},
		{
			name: "a buy comes before a sell that was edited after it",
			txs:  []TransactionV1{order(buy(1, 1), 1), order(sell(2, 1), 4), order(buy(3, 1), 3), order(buy(4, 1), 5)},
			want: []uint{1, 3, 2, 4},
		},
		{
			name: "other transactions keep their place",
			txs: []TransactionV1{
				order(buy(1, 2), 1), {Id: 2, Type: txTypeIncome, AccountID: account}, order(sell(3, 1), 5),
				{Id: 4, Type: txTypeRevaluation, AccountID: account}, order(sell(5, 1), 3),
			},
			want: []uint{1, 2, 5, 4, 3},
		},
		{
			name: "by date when the order by ID gets stuck",
			txs:  []TransactionV1{buy(1, 10), dated(sell(2, 10), "2024-06-01"), dated(back(3, 9), "2024-03-01"), tx(4, txTypeStockTransfer, "2024-02-01", 9)},
			want: []uint{1, 4, 3, 2},
		},
		{
			name:        "the order by ID when the one by date gets stuck too",
			txs:         []TransactionV1{buy(1, 10), dated(sell(2, 10), "2024-06-01"), dated(back(3, 9), "2024-03-01"), tx(4, txTypeStockTransfer, "2024-02-01", 9), dated(sell(5, 1), "2024-07-01")},
			want:        []uint{1, 2},
			wantMissing: map[uint]float64{3: 0, 4: 0, 5: 0},
		},
		{
			name: "transactions without an account are left out",
			txs:  []TransactionV1{{Id: 1, Type: txTypeIncome}, {Id: 2, Type: txTypeIncome, AccountID: account}},
			want: []uint{2},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			ordered, missing := orderTransactions(tc.txs)
			var got []uint
			for _, v1 := range ordered {
				got = append(got, v1.Id)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("unexpected order (-want +got):\n%s", diff)
			}
			var gotMissing map[uint]float64
			for _, m := range missing {
				if gotMissing == nil {
					gotMissing = map[uint]float64{}
				}
				gotMissing[m.Transaction.Id] = m.Available
			}
			if diff := cmp.Diff(tc.wantMissing, gotMissing); diff != "" {
				t.Errorf("unexpected missing shares (-want +got):\n%s", diff)
			}
		})
	}
}
