package accounting

import (
	"context"
	"errors"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/text/currency"
)

func TestGetCategoryReport(t *testing.T) {
	tcs := []struct {
		name      string
		startDate time.Time
		endDate   time.Time
		tenant    string
		want      CategoryReport
		wantErr   string
	}{
		{
			name:      "simple report over all time",
			startDate: getDate("2022-01-01"),
			endDate:   getDate("2022-01-30"),
			tenant:    tenant1,
			want: CategoryReport{
				Income: []CategoryReportItem{
					{
						ID: 0, Name: "unclassified", Description: "entries without any category",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1900, Count: 1}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 4, ParentID: 3, Name: "Voo", Icon: "pi-dollar",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1600, Count: 1}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 3, ParentID: 1, Name: "Stock benefits", Icon: "pi-chart-line",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 6700, Count: 5},
							currency.USD: {Value: 3500, Count: 2}, currency.CHF: {},
						},
					},
					{
						ID: 1, ParentID: 0, Name: "Salary", Icon: "pi-wallet",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 9100, Count: 7},
							currency.USD: {Value: 3500, Count: 2}, currency.CHF: {},
						},
					},
					{
						ID: 5, ParentID: 3, Name: "MSFT", Icon: "pi-microsoft",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1300, Count: 1},
							currency.USD: {Value: 3500, Count: 2}, currency.CHF: {},
						},
					},
				},
				Expenses: []CategoryReportItem{
					{
						ID: 0, Name: "unclassified", Description: "entries without any category",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 0, Count: 0}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 2, ParentID: 0, Name: "Home", Icon: "pi-home",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 4500, Count: 9}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 6, ParentID: 2, Name: "Groceries", Icon: "pi-shopping-cart",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 600, Count: 2}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 8, ParentID: 7, Name: "Electricity", Icon: "pi-bolt",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1600, Count: 2}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 7, ParentID: 2, Name: "Bills", Icon: "pi-file",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 3200, Count: 5}, currency.USD: {}, currency.CHF: {},
						},
					},
				},
			},
		},
		{
			name:      "limit results by time",
			startDate: getDate("2022-01-03"),
			endDate:   getDate("2022-01-05"),
			tenant:    tenant1,
			want: CategoryReport{
				Income: []CategoryReportItem{
					{
						ID: 0, Name: "unclassified", Description: "entries without any category",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 0, Count: 0}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 4, ParentID: 3, Name: "Voo", Icon: "pi-dollar",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 0, Count: 0}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 3, ParentID: 1, Name: "Stock benefits", Icon: "pi-chart-line",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 2500, Count: 2}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 1, ParentID: 0, Name: "Salary", Icon: "pi-wallet",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 3900, Count: 3}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 5, ParentID: 3, Name: "MSFT", Icon: "pi-microsoft",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1300, Count: 1}, currency.USD: {}, currency.CHF: {},
						},
					},
				},
				Expenses: []CategoryReportItem{
					{
						ID: 0, Name: "unclassified", Description: "entries without any category",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 0, Count: 0}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 2, ParentID: 0, Name: "Home", Icon: "pi-home",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 1200, Count: 3}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 6, ParentID: 2, Name: "Groceries", Icon: "pi-shopping-cart",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 400, Count: 1}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 8, ParentID: 7, Name: "Electricity", Icon: "pi-bolt",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 0, Count: 0}, currency.USD: {}, currency.CHF: {},
						},
					},
					{
						ID: 7, ParentID: 2, Name: "Bills", Icon: "pi-file",
						Values: map[currency.Unit]CategoryReportValues{
							currency.EUR: {Value: 800, Count: 2}, currency.USD: {}, currency.CHF: {},
						},
					},
				},
			},
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestGetCategoryReport")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, categoryReportSamples)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.ReportInOutByCategory(t.Context(), tc.startDate, tc.endDate)
					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error: %s, but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error: %s, but got %v", tc.wantErr, err.Error())
						}
					} else {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}

						// sort by name
						sort.Slice(got.Income, func(i, j int) bool {
							return got.Income[i].Name >= got.Income[j].Name
						})
						sort.Slice(got.Expenses, func(i, j int) bool {
							return got.Expenses[i].Name >= got.Expenses[j].Name
						})

						if diff := cmp.Diff(got, tc.want); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

var categoryReportSamples = map[int]Transaction{
	// A bunch of expenses
	100: Expense{Description: "e1", Date: getDateTime("2022-01-01 00:00:00"), Amount: 100, AccountID: 1, CategoryID: 2},
	101: Expense{Description: "e2", Date: getDateTime("2022-01-02 00:00:00"), Amount: 200, AccountID: 1, CategoryID: 6},
	102: Expense{Description: "e3", Date: getDateTime("2022-01-03 00:00:00"), Amount: 300, AccountID: 1, CategoryID: 7},
	103: Expense{Description: "e4", Date: getDateTime("2022-01-04 00:00:00"), Amount: 400, AccountID: 1, CategoryID: 6},
	104: Expense{Description: "e5", Date: getDateTime("2022-01-05 00:00:00"), Amount: 500, AccountID: 1, CategoryID: 7},
	105: Expense{Description: "e6", Date: getDateTime("2022-01-06 00:00:00"), Amount: 600, AccountID: 1, CategoryID: 2},
	106: Expense{Description: "e7", Date: getDateTime("2022-01-07 00:00:00"), Amount: 700, AccountID: 1, CategoryID: 8},
	107: Expense{Description: "e8", Date: getDateTime("2022-01-08 00:00:00"), Amount: 800, AccountID: 1, CategoryID: 7},
	108: Expense{Description: "e9", Date: getDateTime("2022-01-09 00:00:00"), Amount: 900, AccountID: 1, CategoryID: 8},

	// A bunch of incomes
	220: Income{Description: "i1", Date: getDateTime("2022-01-01 00:00:00"), Amount: 1000, AccountID: 1, CategoryID: 1},
	221: Income{Description: "i2", Date: getDateTime("2022-01-02 00:00:00"), Amount: 1100, AccountID: 1, CategoryID: 3},
	222: Income{Description: "i3", Date: getDateTime("2022-01-03 00:00:00"), Amount: 1200, AccountID: 1, CategoryID: 3},
	223: Income{Description: "i4", Date: getDateTime("2022-01-04 00:00:00"), Amount: 1300, AccountID: 1, CategoryID: 5},
	224: Income{Description: "i5", Date: getDateTime("2022-01-05 00:00:00"), Amount: 1400, AccountID: 1, CategoryID: 1},
	225: Income{Description: "i6", Date: getDateTime("2022-01-06 00:00:00"), Amount: 1500, AccountID: 1, CategoryID: 3},
	226: Income{Description: "i7", Date: getDateTime("2022-01-07 00:00:00"), Amount: 1600, AccountID: 1, CategoryID: 4},
	227: Income{Description: "i8", Date: getDateTime("2022-01-08 00:00:00"), Amount: 1700, AccountID: 2, CategoryID: 5},
	228: Income{Description: "i9", Date: getDateTime("2022-01-09 00:00:00"), Amount: 1800, AccountID: 2, CategoryID: 5},
	229: Income{Description: "i9", Date: getDateTime("2022-01-10 00:00:00"), Amount: 1900, AccountID: 1, CategoryID: 0},

	// A bunch of Transfers
	320: Transfer{Description: "t1", Date: getDateTime("2022-01-01 00:00:00"), OriginAmount: 10, OriginAccountID: 1, TargetAmount: 11, TargetAccountID: 2},
	321: Transfer{Description: "t2", Date: getDateTime("2022-01-02 00:00:00"), OriginAmount: 20, OriginAccountID: 1, TargetAmount: 21, TargetAccountID: 2},
	322: Transfer{Description: "t3", Date: getDateTime("2022-01-03 00:00:00"), OriginAmount: 30, OriginAccountID: 1, TargetAmount: 31, TargetAccountID: 2},
	323: Transfer{Description: "t4", Date: getDateTime("2022-01-04 00:00:00"), OriginAmount: 40, OriginAccountID: 1, TargetAmount: 41, TargetAccountID: 2},
	324: Transfer{Description: "t5", Date: getDateTime("2022-01-05 00:00:00"), OriginAmount: 50, OriginAccountID: 1, TargetAmount: 51, TargetAccountID: 2},
}

func TestAccountBalanceSingle(t *testing.T) {
	tcs := []struct {
		name      string
		date      time.Time
		tenant    string
		accountID uint
		want      AccountBalance
		wantErr   string
	}{
		{
			name:      "assert over all time on account 1",
			accountID: 1,
			date:      getDate("2022-01-30"),
			tenant:    tenant1,
			want:      AccountBalance{Date: getDate("2022-01-30"), NativeBalance: 604.5, MainCurrencyBalance: 604.5, EntryCount: 5},
		},
		{
			name:      "assert over all time on account 2",
			accountID: 2,
			date:      getDate("2022-01-30"),
			tenant:    tenant1,
			want:      AccountBalance{Date: getDate("2022-01-30"), NativeBalance: 247.2, MainCurrencyBalance: 247.2, EntryCount: 5},
		},
		{
			name:      "assert account 1 at day 4",
			accountID: 1,
			date:      getDate("2022-01-04"),
			tenant:    tenant1,
			want:      AccountBalance{Date: getDate("2022-01-04"), NativeBalance: 374.5, MainCurrencyBalance: 374.5, EntryCount: 4},
		},
		{
			name:      "initial balance before any action",
			accountID: 1,
			date:      getDate("2021-01-30"),
			tenant:    tenant1,
			want:      AccountBalance{Date: getDate("2021-01-30"), NativeBalance: 0, MainCurrencyBalance: 0, EntryCount: 0},
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestAccountBalanceSingle")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			transactionSampleData(t, store, balanceSampleData)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.AccountBalanceSingle(t.Context(), tc.accountID, tc.date)
					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error: %s, but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error: %s, but got %v", tc.wantErr, err.Error())
						}
					} else {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

var balanceSampleData = map[int]Transaction{
	// series of transactions
	// income
	1: Income{Description: "i1", Date: getDateTime("2022-01-01 00:00:00"), Amount: 1000, AccountID: 1},
	// some expenses
	2: Expense{Description: "e1", Date: getDateTime("2022-01-02 00:00:00"), Amount: 100, AccountID: 1},
	3: Expense{Description: "e2", Date: getDateTime("2022-01-03 00:00:00"), Amount: 25.5, AccountID: 1},
	// transfer to another account
	4: Transfer{Description: "t1", Date: getDateTime("2022-01-04 00:00:00"), OriginAmount: 500, OriginAccountID: 1, TargetAmount: 450, TargetAccountID: 2},
	// some expenses on the other account
	5: Expense{Description: "e3", Date: getDateTime("2022-01-05 00:00:00"), Amount: 50.5, AccountID: 2},
	6: Expense{Description: "e4", Date: getDateTime("2022-01-06 00:00:00"), Amount: 12.30, AccountID: 2},
	7: Income{Description: "i2", Date: getDateTime("2022-01-07 00:00:00"), Amount: 60, AccountID: 2},
	8: Transfer{Description: "t2", Date: getDateTime("2022-01-08 00:00:00"), OriginAmount: 200, OriginAccountID: 2, TargetAmount: 230, TargetAccountID: 1},
}

func TestAccountBalance(t *testing.T) {
	tcs := []struct {
		name      string
		startDate time.Time
		endDate   time.Time
		accountID uint
		count     int
		tenant    string
		want      []AccountBalance
		wantErr   string
	}{
		{
			name:      "get 1 value with all the data",
			accountID: 1,
			endDate:   getDate("2022-01-31"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 12},
			},
		},
		{
			name:      "get 1 value with all the data with count 1",
			accountID: 1,
			endDate:   getDate("2022-01-31"),
			count:     1,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 12},
			},
		},
		{
			name:      "verify different accountId",
			accountID: 2,
			endDate:   getDate("2023-01-31"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2023-01-31"), NativeBalance: -5, MainCurrencyBalance: -5, EntryCount: 5},
			},
		},
		{
			name:      "assert initial status",
			accountID: 1,
			endDate:   getDate("2021-01-30"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2021-01-30"), NativeBalance: 0, MainCurrencyBalance: 0, EntryCount: 0},
			},
		},
		{
			name:      "get balance on specific date",
			accountID: 1,
			endDate:   getDate("2022-01-26"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-26"), NativeBalance: -70, MainCurrencyBalance: -70, EntryCount: 7},
			},
		},
		{
			name:      "get 2 start and end on count = 2",
			accountID: 1,
			startDate: getDate("2022-01-02"),
			endDate:   getDate("2022-01-31"),
			count:     2,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-02"), NativeBalance: -20, MainCurrencyBalance: -20, EntryCount: 2},
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 10},
			},
		},
		{
			name:      "get 3 items",
			accountID: 1,
			startDate: getDate("2022-01-02"),
			endDate:   getDate("2022-01-31"),
			count:     3,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-02"), NativeBalance: -20, MainCurrencyBalance: -20, EntryCount: 2},
				{Date: getDate("2022-01-16"), NativeBalance: -40, MainCurrencyBalance: -40, EntryCount: 2},
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 8},
			},
		},
		{
			name:      "get 3 items no start time",
			accountID: 1,
			endDate:   getDate("2022-01-31"),
			count:     3,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-29"), NativeBalance: -100, MainCurrencyBalance: -100, EntryCount: 10},
				{Date: getDate("2022-01-30"), NativeBalance: -110, MainCurrencyBalance: -110, EntryCount: 1},
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 1},
			},
		},

		{
			name:      "get 5 items",
			accountID: 1,
			startDate: getDate("2022-01-02"),
			endDate:   getDate("2022-01-31"),
			count:     5,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-01-02"), NativeBalance: -20, MainCurrencyBalance: -20, EntryCount: 2},
				{Date: getDate("2022-01-09"), NativeBalance: -40, MainCurrencyBalance: -40, EntryCount: 2},
				{Date: getDate("2022-01-16"), NativeBalance: -40, MainCurrencyBalance: -40, EntryCount: 0},
				{Date: getDate("2022-01-23"), NativeBalance: -40, MainCurrencyBalance: -40, EntryCount: 0},
				{Date: getDate("2022-01-31"), NativeBalance: -120, MainCurrencyBalance: -120, EntryCount: 8},
			},
		},
		{
			name:      "get same result without data",
			accountID: 1,
			startDate: getDate("2022-02-28"),
			endDate:   getDate("2022-03-05"),
			count:     4,
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2022-02-28"), NativeBalance: -230, MainCurrencyBalance: -230, EntryCount: 23},
				{Date: getDate("2022-03-02"), NativeBalance: -240, MainCurrencyBalance: -240, EntryCount: 1},
				{Date: getDate("2022-03-03"), NativeBalance: -240, MainCurrencyBalance: -240, EntryCount: 0},
				{Date: getDate("2022-03-05"), NativeBalance: -240, MainCurrencyBalance: -240, EntryCount: 0},
			},
		},
		{
			name:      "ensure negative balance",
			accountID: 3,
			endDate:   getDate("2024-01-31"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2024-01-31"), NativeBalance: -90, MainCurrencyBalance: -90, EntryCount: 2},
			},
		},
		{
			name:      "ensure positive balance",
			accountID: 4,
			endDate:   getDate("2024-01-31"),
			tenant:    tenant1,
			want: []AccountBalance{
				{Date: getDate("2024-01-31"), NativeBalance: 85, MainCurrencyBalance: 85, EntryCount: 3},
			},
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestAccountBalance")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			transactionSampleData(t, store, balanceSampleDataProgression)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.AccountBalance(t.Context(), tc.accountID, tc.count, tc.startDate, tc.endDate)
					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error: %s, but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error: %s, but got %v", tc.wantErr, err.Error())
						}
					} else {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want); diff != "" {
							t.Errorf("unexpected result (+want -got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

var balanceSampleDataProgression = map[int]Transaction{
	100: Expense{Description: "e1", Date: getDateTime("2022-01-01 00:00:00"), Amount: 10, AccountID: 1},
	101: Expense{Description: "e2", Date: getDateTime("2022-01-02 00:01:00"), Amount: 10, AccountID: 1},

	102: Expense{Description: "e3", Date: getDateTime("2022-01-03 00:00:00"), Amount: 10, AccountID: 1},
	103: Expense{Description: "e4", Date: getDateTime("2022-01-04 23:59:59"), Amount: 10, AccountID: 1},
	123: Expense{Description: "e24", Date: getDateTime("2022-01-24 00:00:00"), Amount: 10, AccountID: 1},
	124: Expense{Description: "e25", Date: getDateTime("2022-01-25 00:00:00"), Amount: 10, AccountID: 1},
	125: Expense{Description: "e26", Date: getDateTime("2022-01-26 00:00:00"), Amount: 10, AccountID: 1},
	126: Expense{Description: "e27", Date: getDateTime("2022-01-27 00:00:00"), Amount: 10, AccountID: 1},
	127: Expense{Description: "e28", Date: getDateTime("2022-01-28 00:00:00"), Amount: 10, AccountID: 1},
	128: Expense{Description: "e29", Date: getDateTime("2022-01-29 00:00:00"), Amount: 10, AccountID: 1},
	129: Expense{Description: "e30", Date: getDateTime("2022-01-30 00:00:00"), Amount: 10, AccountID: 1},
	130: Expense{Description: "e31", Date: getDateTime("2022-01-31 00:00:00"), Amount: 10, AccountID: 1},

	131: Expense{Description: "e32", Date: getDateTime("2022-02-01 00:00:00"), Amount: 10, AccountID: 1},
	132: Expense{Description: "e33", Date: getDateTime("2022-02-02 00:00:00"), Amount: 10, AccountID: 1},
	133: Expense{Description: "e34", Date: getDateTime("2022-02-03 00:00:00"), Amount: 10, AccountID: 1},
	134: Expense{Description: "e35", Date: getDateTime("2022-02-04 00:00:00"), Amount: 10, AccountID: 1},
	135: Expense{Description: "e36", Date: getDateTime("2022-02-05 00:00:00"), Amount: 10, AccountID: 1},
	136: Expense{Description: "e37", Date: getDateTime("2022-02-06 00:00:00"), Amount: 10, AccountID: 1},
	137: Expense{Description: "e38", Date: getDateTime("2022-02-07 00:00:00"), Amount: 10, AccountID: 1},
	138: Expense{Description: "e39", Date: getDateTime("2022-02-08 00:00:00"), Amount: 10, AccountID: 1},
	139: Expense{Description: "e40", Date: getDateTime("2022-02-09 00:00:00"), Amount: 10, AccountID: 1},
	157: Expense{Description: "e58", Date: getDateTime("2022-02-27 00:00:00"), Amount: 10, AccountID: 1},

	158: Expense{Description: "e59", Date: getDateTime("2022-02-28 00:00:00"), Amount: 10, AccountID: 1},
	159: Expense{Description: "e60", Date: getDateTime("2022-03-01 00:00:00"), Amount: 10, AccountID: 1},

	201: Expense{Description: "e1", Date: getDateTime("2023-01-01 00:00:00"), Amount: 10, AccountID: 2},
	202: Expense{Description: "e2", Date: getDateTime("2023-01-01 00:10:00"), Amount: 10, AccountID: 2},
	203: Income{Description: "e2", Date: getDateTime("2023-01-01 00:20:00"), Amount: 10, AccountID: 2},
	204: Transfer{Description: "e2", Date: getDateTime("2023-01-02 00:20:00"), OriginAmount: 10, OriginAccountID: 2, TargetAmount: 10, TargetAccountID: 1},
	205: Transfer{Description: "e2", Date: getDateTime("2023-01-02 00:20:00"), OriginAmount: 12, OriginAccountID: 1, TargetAmount: 15, TargetAccountID: 2},

	301: Income{Description: "i1_acc3", Date: getDateTime("2024-01-01 00:20:00"), Amount: 10, AccountID: 3},
	302: Expense{Description: "e1_acc3", Date: getDateTime("2024-01-02 00:00:00"), Amount: 100, AccountID: 3},

	401: Income{Description: "i1_acc4", Date: getDateTime("2024-01-01 00:20:00"), Amount: 100, AccountID: 4},
	402: Expense{Description: "e1_acc4", Date: getDateTime("2024-01-02 00:00:00"), Amount: 10, AccountID: 4},
	403: Expense{Description: "e1_acc4", Date: getDateTime("2024-01-03 00:00:00"), Amount: 5, AccountID: 4},
}

// setupInvestmentBalanceTest creates a broker with an investment account, buys stock, and ingests prices.
func setupInvestmentBalanceTest(ctx context.Context, t *testing.T, store *Store, mktStore *fakeMarket) (investmentAccountID, cashAccountID uint) {
	t.Helper()

	providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
	if err != nil {
		t.Fatal(err)
	}
	investmentAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Investments",
		Currency:          currency.USD,
		Type:              InvestmentAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	cashAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Cash",
		Currency:          currency.USD,
		Type:              CheckinAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}

	instrumentID := mktStore.addInstrument("TEST", currency.USD)

	// Buy 10 shares at $100 on Jan 15 (total $1000)
	_, err = store.CreateTransaction(ctx, StockBuy{
		Description:         "buy TEST",
		Date:                getDateTime("2025-01-15 10:00:00"),
		Quantity:            10,
		TotalAmount:         1000,
		StockAmount:         1000,
		InstrumentID:        instrumentID,
		InvestmentAccountID: investmentAccountID,
		CashAccountID:       cashAccountID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Ingest prices: $100 on Jan 15, $120 on Feb 1, $150 on Mar 1
	for _, pp := range []struct {
		date  string
		price float64
	}{
		{"2025-01-15", 100},
		{"2025-02-01", 120},
		{"2025-03-01", 150},
	} {
		mktStore.addPrice("TEST", getDate(pp.date), pp.price)
	}

	return investmentAccountID, cashAccountID
}

func TestAccountBalance_InvestmentMarketValue(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestInvBalance")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			investmentAccountID, cashAccountID := setupInvestmentBalanceTest(ctx, t, store, mktStore)

			t.Run("single step returns market value at date", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 {
					t.Fatalf("expected 1 result, got %d", len(got))
				}
				// 10 shares × $150 = $1500 (same currency, no FX conversion)
				want := 1500.0
				if got[0].NativeBalance != want {
					t.Errorf("got NativeBalance=%v, want %v", got[0].NativeBalance, want)
				}
			})

			t.Run("multiple steps show value evolution", func(t *testing.T) {
				// Use dates aligned with price ingestion points
				got, err := store.AccountBalance(ctx, investmentAccountID, 3, getDate("2025-01-01"), getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 3 {
					t.Fatalf("expected 3 results, got %d", len(got))
				}
				// Step 1 (Jan 1): no shares yet (bought Jan 15), value = 0
				if got[0].NativeBalance != 0 {
					t.Errorf("step 0: got NativeBalance=%v, want 0", got[0].NativeBalance)
				}
				// Step 2 (~Jan 31): 10 shares, last known price is Jan 15 = $100 → $1000
				if got[1].NativeBalance != 1000 {
					t.Errorf("step 1: got NativeBalance=%v, want 1000", got[1].NativeBalance)
				}
				// Step 3 (Mar 1): 10 shares, price at Mar 1 = $150 → $1500
				if got[2].NativeBalance != 1500 {
					t.Errorf("step 2: got NativeBalance=%v, want 1500", got[2].NativeBalance)
				}
			})

			t.Run("before any purchase returns zero", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 0, time.Time{}, getDate("2025-01-01"))
				if err != nil {
					t.Fatal(err)
				}
				if got[0].NativeBalance != 0 {
					t.Errorf("got NativeBalance=%v, want 0", got[0].NativeBalance)
				}
			})

			t.Run("a position without a price is reported and not valued at zero", func(t *testing.T) {
				instrumentID := mktStore.addInstrument("NOPRICE", currency.USD)
				if _, err := store.CreateTransaction(ctx, StockBuy{
					Description:         "buy NOPRICE",
					Date:                getDateTime("2025-01-15 10:00:00"),
					Quantity:            5,
					TotalAmount:         500,
					StockAmount:         500,
					InstrumentID:        instrumentID,
					InvestmentAccountID: investmentAccountID,
					CashAccountID:       cashAccountID,
				}); err != nil {
					t.Fatal(err)
				}
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				// Only the 10 shares of TEST × $150 have a price
				if got[0].NativeBalance != 1500 {
					t.Errorf("got NativeBalance=%v, want 1500", got[0].NativeBalance)
				}
				if !got[0].HasUnconvertedAmounts {
					t.Error("got HasUnconvertedAmounts=false, want true: NOPRICE has no price")
				}
			})
		})
	}
}

// TestAccountBalance_InvestmentNonUTCEndDate guards against the regression where a non-UTC
// endDate (e.g. the overview handler's default time.Now(), which is in the machine's local
// zone) caused the market-data reads to fail. The timeseries store rejects non-UTC times, and
// report.go swallowed those errors (dropping the position's market value and skipping FX
// conversion), so balances silently came out wrong. The report must normalize to UTC before
// querying the market store, so a non-UTC endDate yields the same balance as the UTC one.
func TestAccountBalance_InvestmentNonUTCEndDate(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestInvBalanceNonUTC")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			// Main currency CHF, instrument in USD, so the report must also do an FX lookup
			// (RateAt) — exercising both swallowed-error paths.
			store.mainCurrency = "CHF"

			investmentAccountID, _ := setupInvestmentBalanceTest(ctx, t, store, mktStore)

			mktStore.addRate("USD", getDate("2025-03-01"), 0.85)

			// endDate is the 2025-03-01 calendar day, but in a non-UTC zone (UTC+2 at noon),
			// matching what the handler produces from a local time.Now().
			loc := time.FixedZone("UTC+2", 2*60*60)
			nonUTCEnd := time.Date(2025, 3, 1, 12, 0, 0, 0, loc)

			got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, nonUTCEnd)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("expected 1 result, got %d", len(got))
			}
			// 10 shares × $150 = $1500 USD / 0.85 = ~1764.71 CHF — same as the UTC case.
			want := 1500.0 / 0.85
			if diff := got[0].MainCurrencyBalance - want; diff > 0.01 || diff < -0.01 {
				t.Errorf("got MainCurrencyBalance=%v, want ~%v (non-UTC endDate must match UTC result)", got[0].MainCurrencyBalance, want)
			}
			if got[0].HasUnconvertedAmounts {
				t.Error("expected HasUnconvertedAmounts=false; non-UTC endDate must not break FX conversion")
			}
		})
	}
}

func TestAccountBalance_InvestmentWithFX(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestInvBalanceFX")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			// Set main currency to CHF; instrument is in USD
			store.mainCurrency = "CHF"

			investmentAccountID, _ := setupInvestmentBalanceTest(ctx, t, store, mktStore)

			// Ingest CHF/USD FX rate: 0.90 (1 CHF = 0.90 USD, so $1 = 1/0.90 CHF)
			mktStore.addRate("USD", getDate("2025-01-01"), 0.90)
			mktStore.addRate("USD", getDate("2025-03-01"), 0.85)

			t.Run("investment value converted via FX", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				// 10 shares × $150 = $1500 USD / 0.85 rate = 1764.71 CHF
				want := 1500.0 / 0.85
				if diff := got[0].MainCurrencyBalance - want; diff > 0.01 || diff < -0.01 {
					t.Errorf("got MainCurrencyBalance=%v, want ~%v", got[0].MainCurrencyBalance, want)
				}
				if got[0].HasUnconvertedAmounts {
					t.Error("expected HasUnconvertedAmounts=false")
				}
			})

			t.Run("native value stays in the account currency", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				// The USD account holds a USD instrument: 10 shares × $150 = $1500, no FX involved.
				want := 1500.0
				if got[0].NativeBalance != want {
					t.Errorf("got NativeBalance=%v, want %v", got[0].NativeBalance, want)
				}
			})
		})
	}
}

func TestAccountBalance_CashWithFX(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestCashBalanceFX")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			store.mainCurrency = "CHF"

			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Bank"})
			if err != nil {
				t.Fatal(err)
			}
			accountID, err := store.CreateAccount(ctx, Account{
				AccountProviderID: providerID,
				Name:              "USD Savings",
				Currency:          currency.USD,
				Type:              SavingsAccountType,
			})
			if err != nil {
				t.Fatal(err)
			}

			// Deposit $1000 on Jan 15
			_, err = store.CreateTransaction(ctx, Income{
				Description: "salary",
				Date:        getDateTime("2025-01-15 10:00:00"),
				Amount:      1000,
				AccountID:   accountID,
			})
			if err != nil {
				t.Fatal(err)
			}

			// FX rates: Jan = 0.90, Mar = 0.85
			mktStore.addRate("USD", getDate("2025-01-01"), 0.90)
			mktStore.addRate("USD", getDate("2025-03-01"), 0.85)

			t.Run("cash balance uses current FX rate on full balance", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, accountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				// $1000 / 0.85 = 1176.47 CHF (converted at Mar rate, not Jan rate)
				want := 1000.0 / 0.85
				if math.Abs(got[0].MainCurrencyBalance-want) > 0.01 {
					t.Errorf("got MainCurrencyBalance=%v, want ~%v", got[0].MainCurrencyBalance, want)
				}
			})

			t.Run("native balance stays in the account currency", func(t *testing.T) {
				// Regression: the entries view used the main-currency value as the opening balance of
				// a non-main-currency account, mixing CHF into USD amounts.
				got, err := store.AccountBalanceSingle(ctx, accountID, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				if got.NativeBalance != 1000 {
					t.Errorf("got NativeBalance=%v, want 1000 (USD, unconverted)", got.NativeBalance)
				}
			})

			t.Run("multi-step reflects FX changes on full balance", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, accountID, 2, getDate("2025-01-20"), getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 2 {
					t.Fatalf("expected 2 results, got %d", len(got))
				}
				// Step 1 (Jan 20): $1000 / 0.90 = 1111.11 CHF
				wantJan := 1000.0 / 0.90
				if math.Abs(got[0].MainCurrencyBalance-wantJan) > 0.01 {
					t.Errorf("step 0: got MainCurrencyBalance=%v, want ~%v", got[0].MainCurrencyBalance, wantJan)
				}
				// Step 2 (Mar 1): $1000 / 0.85 = 1176.47 CHF
				wantMar := 1000.0 / 0.85
				if math.Abs(got[1].MainCurrencyBalance-wantMar) > 0.01 {
					t.Errorf("step 1: got MainCurrencyBalance=%v, want ~%v", got[1].MainCurrencyBalance, wantMar)
				}
				// The native balance does not move with the FX rate.
				for i, step := range got {
					if step.NativeBalance != 1000 {
						t.Errorf("step %d: got NativeBalance=%v, want 1000", i, step.NativeBalance)
					}
				}
			})
		})
	}
}

func TestStore_ConvertAmount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestConvertAmount")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			store.mainCurrency = "CHF"

			// Rates are stored against the main currency: CHF/X = how many X per 1 CHF.
			for _, r := range []struct {
				secondary string
				rate      float64
			}{
				{"USD", 0.80},
				{"EUR", 0.95},
			} {
				mktStore.addRate(r.secondary, getDate("2025-01-01"), r.rate)
			}

			tcs := []struct {
				name            string
				from            string
				to              string
				want            float64
				wantUnconverted bool
			}{
				{name: "same currency is not converted", from: "USD", to: "USD", want: 100},
				{name: "to the main currency", from: "USD", to: "CHF", want: 100 / 0.80},
				{name: "from the main currency", from: "CHF", to: "USD", want: 100 * 0.80},
				{name: "between two other currencies via the main currency", from: "EUR", to: "USD", want: 100 / 0.95 * 0.80},
				{name: "missing source rate keeps the original amount", from: "GBP", to: "CHF", want: 100, wantUnconverted: true},
				{name: "missing target rate keeps the original amount", from: "USD", to: "GBP", want: 100, wantUnconverted: true},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, unconverted := store.convertAmount(ctx, 100, tc.from, tc.to, getDate("2025-03-01"))
					if math.Abs(got-tc.want) > 0.0001 {
						t.Errorf("got %v, want %v", got, tc.want)
					}
					if unconverted != tc.wantUnconverted {
						t.Errorf("got unconverted=%v, want %v", unconverted, tc.wantUnconverted)
					}
				})
			}

			t.Run("no main currency configured keeps the original amount", func(t *testing.T) {
				store.mainCurrency = ""
				got, unconverted := store.convertAmount(ctx, 100, "USD", "EUR", getDate("2025-03-01"))
				if got != 100 || unconverted {
					t.Errorf("got (%v, %v), want (100, false)", got, unconverted)
				}
			})
		})
	}
}

func TestAccountBalance_InvestmentAfterPartialSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestInvPartialSell")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()

			investmentAccountID, cashAccountID := setupInvestmentBalanceTest(ctx, t, store, mktStore)

			// Sell 4 shares on Feb 15 at $120 each
			_, err := store.CreateTransaction(ctx, StockSell{
				Description:         "sell TEST",
				Date:                getDateTime("2025-02-15 10:00:00"),
				Quantity:            4,
				PricePerShare:       120,
				TotalAmount:         480,
				InstrumentID:        1, // TEST instrument
				InvestmentAccountID: investmentAccountID,
				CashAccountID:       cashAccountID,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Run("value reflects remaining shares after sell", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-03-01"))
				if err != nil {
					t.Fatal(err)
				}
				// 6 remaining shares × $150 = $900
				want := 900.0
				if got[0].NativeBalance != want {
					t.Errorf("got NativeBalance=%v, want %v", got[0].NativeBalance, want)
				}
			})

			t.Run("value before sell shows all shares", func(t *testing.T) {
				got, err := store.AccountBalance(ctx, investmentAccountID, 1, time.Time{}, getDate("2025-02-01"))
				if err != nil {
					t.Fatal(err)
				}
				// 10 shares × $120 = $1200
				want := 1200.0
				if got[0].NativeBalance != want {
					t.Errorf("got NativeBalance=%v, want %v", got[0].NativeBalance, want)
				}
			})
		})
	}
}

// The value of an account comes from the shares that its lots had at that date.
func TestAccountBalance_InvestmentPositionsAtDate(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "positionsAtDate")
			date := func(days int) time.Time { return f.day.AddDate(0, 0, days) }
			other := f.market.addInstrument("BBB", currency.EUR)
			f.store.mainCurrency = "CHF"
			f.market.addRate("USD", f.day, 2)
			f.market.addRate("EUR", f.day, 4)
			f.market.addPrice("AAA", f.day, 10)
			f.market.addPrice("BBB", date(2), 8)

			// Two lots of one instrument and one of the other, which has no price on the first two days
			second, sell := f.buy(f.inv, 5, 50), f.sell(6.5, 100, 0)
			second.Date, sell.Date = date(1).Add(10*time.Hour), date(3).Add(10*time.Hour) // a balance counts the whole day
			f.add(t, f.buy(f.inv, 4, 40))
			f.add(t, second)
			if err := f.store.db.Create(&dbLot{AccountID: f.inv, InstrumentID: other, OpenDate: f.day, Quantity: 10, OriginalQty: 10, Status: LotOpen}).Error; err != nil {
				t.Fatal(err)
			}
			f.add(t, sell)

			tcs := []struct {
				name string
				day  int
				want AccountBalance
			}{
				{"before the first lot", -1, AccountBalance{}},
				{"one lot, and one without a price", 0, AccountBalance{NativeBalance: 40, MainCurrencyBalance: 20, HasUnconvertedAmounts: true}},
				{"two lots, and one without a price", 1, AccountBalance{NativeBalance: 90, MainCurrencyBalance: 45, HasUnconvertedAmounts: true}},
				// 10 shares at 8 EUR are 20 CHF, or 40 USD
				{"all lots, before the sell", 2, AccountBalance{NativeBalance: 130, MainCurrencyBalance: 65}},
				{"on the day of the sell", 3, AccountBalance{NativeBalance: 65, MainCurrencyBalance: 32.5}},
				{"after the sell", 4, AccountBalance{NativeBalance: 65, MainCurrencyBalance: 32.5}},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := f.store.AccountBalance(t.Context(), f.inv, 0, time.Time{}, date(tc.day))
					if err != nil || len(got) != 1 {
						t.Fatalf("got the balances %v and error %v, want one balance", got, err)
					}
					tc.want.Date = date(tc.day)
					if diff := cmp.Diff(tc.want, got[0]); diff != "" {
						t.Errorf("unexpected balance (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

// A position without one of its two rates keeps the amount in the currency of the instrument, and the balance says so.
func TestAccountBalance_PositionWithoutARate(t *testing.T) {
	tcs := []struct {
		name  string
		rates map[string]float64
		want  AccountBalance
	}{
		{"no rate of the account currency", map[string]float64{"EUR": 4}, AccountBalance{NativeBalance: 80, MainCurrencyBalance: 20, HasUnconvertedAmounts: true}},
		{"no rate of the instrument currency", map[string]float64{"USD": 2}, AccountBalance{NativeBalance: 80, MainCurrencyBalance: 80, HasUnconvertedAmounts: true}},
		{"both rates", map[string]float64{"EUR": 4, "USD": 2}, AccountBalance{NativeBalance: 40, MainCurrencyBalance: 20}},
	}
	for _, db := range testdbs.DBs() {
		for _, tc := range tcs {
			t.Run(db.DbType()+"/"+tc.name, func(t *testing.T) {
				f := newRestoreFixture(t, db, "positionWithoutARate "+tc.name)
				f.store.mainCurrency = "CHF"
				for cur, rate := range tc.rates {
					f.market.addRate(cur, f.day, rate)
				}
				instrument := f.market.addInstrument("BBB", currency.EUR)
				f.market.addPrice("BBB", f.day, 8)
				if err := f.store.db.Create(&dbLot{AccountID: f.inv, InstrumentID: instrument, OpenDate: f.day, Quantity: 10, OriginalQty: 10, Status: LotOpen}).Error; err != nil {
					t.Fatal(err)
				}
				got, err := f.store.AccountBalanceSingle(t.Context(), f.inv, f.day)
				if err != nil {
					t.Fatal(err)
				}
				tc.want.Date = f.day
				if diff := cmp.Diff(tc.want, got); diff != "" {
					t.Errorf("unexpected balance (-want +got):\n%s", diff)
				}
			})
		}
	}
}

// monthlyIncomeAccounts are the accounts booked by setupMonthlyIncome.
type monthlyIncomeAccounts struct {
	chf, usd, broker, gbp uint
}

// setupMonthlyIncome books the entries of TestMonthlyIncome.
func setupMonthlyIncome(ctx context.Context, t *testing.T, store *Store, mktStore *fakeMarket) monthlyIncomeAccounts {
	t.Helper()
	providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Bank"})
	if err != nil {
		t.Fatal(err)
	}
	newAccount := func(name string, cur currency.Unit, typ AccountType) uint {
		t.Helper()
		id, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: name, Currency: cur, Type: typ})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	accs := monthlyIncomeAccounts{
		chf:    newAccount("CHF checking", currency.CHF, CheckinAccountType),
		usd:    newAccount("USD checking", currency.USD, CheckinAccountType),
		broker: newAccount("Broker", currency.CHF, InvestmentAccountType),
		gbp:    newAccount("GBP checking", currency.GBP, CheckinAccountType),
	}
	accRSU := newAccount("RSU", currency.CHF, RestrictedStockAccountType)

	mktStore.addRate("USD", getDate("2025-01-01"), 0.80)

	book := func(item Transaction) {
		t.Helper()
		if _, err := store.CreateTransaction(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	income := func(acc uint, amount float64, date string) {
		t.Helper()
		book(Income{Description: "income", Date: getDateTime(date), Amount: amount, AccountID: acc})
	}
	income(accs.chf, 1000, "2025-01-15 10:00:00")
	income(accs.chf, 1000, "2025-02-15 10:00:00")
	book(Expense{Description: "rent", Date: getDateTime("2025-02-20 10:00:00"), Amount: 300, AccountID: accs.chf})
	book(Transfer{
		Description: "move", Date: getDateTime("2025-02-25 10:00:00"),
		OriginAccountID: accs.chf, OriginAmount: 200, TargetAccountID: accs.usd, TargetAmount: 250,
	})
	income(accs.usd, 500, "2025-02-10 10:00:00")
	income(accs.chf, 100, "2025-12-31 23:30:00")
	income(accs.chf, 999, "2026-01-01 00:00:00")
	income(accs.gbp, 50, "2025-04-10 10:00:00")

	// RSU vest of 100 shares at 20 = 2000 on 2025-03-05
	instrumentID := mktStore.addInstrument("RSU", currency.CHF)
	if _, err := store.CreateStockGrant(ctx, StockGrant{
		Description: "grant", Date: getDate("2025-01-02"), AccountID: accRSU,
		InstrumentID: instrumentID, Quantity: 100, FairMarketValue: 10,
	}); err != nil {
		t.Fatal(err)
	}
	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: accRSU, InstrumentID: instrumentID})
	if err != nil || len(lots) != 1 {
		t.Fatalf("ListLots: %v, %d lots", err, len(lots))
	}
	categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
	if err != nil {
		t.Fatal(err)
	}
	book(StockVest{
		Description: "vest", Date: getDateTime("2025-03-05 10:00:00"), SourceAccountID: accRSU, TargetAccountID: accs.broker,
		InstrumentID: instrumentID, VestingPrice: 20, CategoryID: categoryID,
		LotSelections: []LotSelection{{LotID: lots[0].ID, Quantity: 100}},
	})
	return accs
}

// checkMonthlyIncomeAll checks the income of 2025 of all the accounts of setupMonthlyIncome.
func checkMonthlyIncomeAll(t *testing.T, got []MonthlyIncome) {
	t.Helper()
	approx := func(got, want float64) bool { return math.Abs(got-want) < 0.01 }
	if len(got) != 12 {
		t.Fatalf("got %d months, want 12", len(got))
	}
	if !got[0].Month.Equal(getDate("2025-01-01")) || got[0].Amount != 1000 {
		t.Errorf("got Jan %+v, want 2025-01-01 / 1000", got[0])
	}
	if !approx(got[1].Amount, 1625) {
		t.Errorf("got Feb %v, want 1625", got[1].Amount)
	}
	if !approx(got[2].Amount, 2000) {
		t.Errorf("got Mar %v, want 2000 (vest)", got[2].Amount)
	}
	for i := 3; i <= 10; i++ {
		if got[i].Amount != 0 {
			t.Errorf("got month %d amount %v, want 0", i, got[i].Amount)
		}
	}
	if got[11].Amount != 100 {
		t.Errorf("got Dec %v, want 100", got[11].Amount)
	}
	for _, m := range got {
		if m.HasUnconvertedAmounts {
			t.Errorf("month %v unexpectedly unconverted", m.Month)
		}
	}
}

func TestMonthlyIncome(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestMonthlyIncome")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()
			store.mainCurrency = "CHF"
			accs := setupMonthlyIncome(ctx, t, store, mktStore)
			accA, accB, accC, accD := accs.chf, accs.usd, accs.broker, accs.gbp

			start, end := getDate("2025-01-01"), getDate("2025-12-31")

			t.Run("all accounts", func(t *testing.T) {
				got, err := store.MonthlyIncome(ctx, []uint{accA, accB, accC}, start, end)
				if err != nil {
					t.Fatal(err)
				}
				checkMonthlyIncomeAll(t, got)
			})

			t.Run("only account A", func(t *testing.T) {
				got, err := store.MonthlyIncome(ctx, []uint{accA}, start, end)
				if err != nil {
					t.Fatal(err)
				}
				if got[1].Amount != 1000 {
					t.Errorf("got Feb %v, want 1000", got[1].Amount)
				}
			})

			t.Run("no accounts is zero-filled", func(t *testing.T) {
				got, err := store.MonthlyIncome(ctx, nil, start, end)
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 12 || got[0].Amount != 0 {
					t.Errorf("got %d months, first %+v", len(got), got[0])
				}
			})

			t.Run("unknown account", func(t *testing.T) {
				_, err := store.MonthlyIncome(ctx, []uint{9999}, start, end)
				if !errors.Is(err, ErrAccountNotFound) {
					t.Errorf("got %v, want ErrAccountNotFound", err)
				}
			})

			t.Run("end before start", func(t *testing.T) {
				if _, err := store.MonthlyIncome(ctx, []uint{accA}, end, start); err == nil {
					t.Error("expected an error")
				}
			})

			t.Run("missing rate", func(t *testing.T) {
				got, err := store.MonthlyIncome(ctx, []uint{accD}, start, end)
				if err != nil {
					t.Fatal(err)
				}
				if !got[3].HasUnconvertedAmounts || got[3].Amount != 50 {
					t.Errorf("got Apr %+v, want unconverted 50", got[3])
				}
				if got[0].HasUnconvertedAmounts {
					t.Errorf("Jan has no income and must not be flagged")
				}
			})
		})
	}
}

// A vest books VestingPrice x Quantity in the currency of the instrument, whatever the currency of the account.
func TestMonthlyIncomeVestInInstrumentCurrency(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestMonthlyIncomeVestInstrumentCurrency")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			ctx := t.Context()
			store.mainCurrency = "CHF"
			mktStore.addRate("USD", getDate("2025-01-01"), 0.80)

			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Bank"})
			if err != nil {
				t.Fatal(err)
			}
			newAccount := func(name string, cur currency.Unit, typ AccountType) uint {
				t.Helper()
				id, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: name, Currency: cur, Type: typ})
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			// the grant needs the currency of the instrument, the vest does not check the target account
			rsu := newAccount("RSU", currency.USD, RestrictedStockAccountType)
			broker := newAccount("Broker", currency.CHF, InvestmentAccountType)

			instrumentID := mktStore.addInstrument("USDCO", currency.USD)
			if _, err := store.CreateStockGrant(ctx, StockGrant{
				Description: "grant", Date: getDate("2025-01-02"), AccountID: rsu,
				InstrumentID: instrumentID, Quantity: 100, FairMarketValue: 10,
			}); err != nil {
				t.Fatal(err)
			}
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: rsu, InstrumentID: instrumentID})
			if err != nil || len(lots) != 1 {
				t.Fatalf("ListLots: %v, %d lots", err, len(lots))
			}
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatal(err)
			}
			// 100 shares at 20 USD = 2000 USD = 2500 CHF at the rate of 0.80
			if _, err := store.CreateTransaction(ctx, StockVest{
				Description: "vest", Date: getDateTime("2025-03-05 10:00:00"), SourceAccountID: rsu, TargetAccountID: broker,
				InstrumentID: instrumentID, VestingPrice: 20, CategoryID: categoryID,
				LotSelections: []LotSelection{{LotID: lots[0].ID, Quantity: 100}},
			}); err != nil {
				t.Fatal(err)
			}

			got, err := store.MonthlyIncome(ctx, []uint{broker}, getDate("2025-01-01"), getDate("2025-12-31"))
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got[2].Amount-2500) > 0.01 || got[2].HasUnconvertedAmounts {
				t.Errorf("got Mar %+v, want 2500 converted", got[2])
			}
		})
	}
}
