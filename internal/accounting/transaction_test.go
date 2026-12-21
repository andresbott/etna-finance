package accounting

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/text/currency"
	"gorm.io/gorm"
)

// newAccountingStoreWithMarketData creates an accounting store with market data in memory, for tests that need instruments.
func newAccountingStoreWithMarketData(t *testing.T, db *gorm.DB) (*Store, *fakeMarket) {
	t.Helper()
	mktStore := newFakeMarket()
	store, err := NewStore(db, mktStore)
	if err != nil {
		t.Fatal(err)
	}
	return store, mktStore
}

func TestStore_CreateTransaction(t *testing.T) {
	tcs := []struct {
		name    string
		input   Transaction
		tenant  string
		wantErr string
	}{
		{
			name:   "create valid income",
			tenant: tenant1,
			input: Income{
				Description: "income 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  1,
				Date:        time.Now(),
			},
		},
		{
			name:   "create valid income without a category",
			tenant: tenant1,
			input: Income{
				Description: "income 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  0,
				Date:        time.Now(),
			},
		},
		{
			name:   "create valid expense",
			tenant: tenant1,
			input: Expense{
				Description: "expense 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  2,
				Date:        time.Now(),
			},
		},
		{
			name:   "create valid expense without a category",
			tenant: tenant1,
			input: Expense{
				Description: "income 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  0,
				Date:        time.Now(),
			},
		},
		{
			name:   "create valid Transfer",
			tenant: tenant1,
			input: Transfer{
				Description:     "transfer 1",
				OriginAmount:    1.1,
				OriginAccountID: 1,
				TargetAmount:    2.2,
				TargetAccountID: 2,
				Date:            time.Now(),
			},
		},
		{
			name:   "want error on empty description",
			tenant: tenant1,
			input: Expense{
				Amount:     2.5,
				AccountID:  1,
				CategoryID: 2,
				Date:       time.Now(),
			},
			wantErr: "description cannot be empty",
		},
		{
			name:   "want error on wrong category type",
			tenant: tenant1,
			input: Income{
				Description: "income 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  2,
				Date:        time.Now(),
			},
			wantErr: "incompatible category type for Income transaction",
		},
		{
			name:   "want error on zero amount",
			tenant: tenant1,
			input: Expense{
				Description: "income 1",
				AccountID:   1,
				CategoryID:  2,
				Date:        time.Now(),
			},
			wantErr: "amount cannot be zero",
		},
		{
			name:   "want error on zero date",
			tenant: tenant1,
			input: Expense{
				Description: "income 1",
				Amount:      2.5,
				AccountID:   1,
				CategoryID:  2,
			}, wantErr: "date cannot be zero",
		},
		{
			name:   "create valid balance status",
			tenant: tenant1,
			input: BalanceStatus{
				Description: "balance check",
				Amount:      1500.50,
				AccountID:   1,
				Date:        time.Now(),
			},
		},
		{
			name:   "balance status on investment account should fail",
			tenant: tenant1,
			input: BalanceStatus{
				Description: "balance check",
				Amount:      1500.50,
				AccountID:   5,
				Date:        time.Now(),
			},
			wantErr: "incompatible account type Investment for balance status transaction",
		},
		{
			name:   "balance status with zero account should fail",
			tenant: tenant1,
			input: BalanceStatus{
				Description: "balance check",
				Amount:      1500.50,
				AccountID:   0,
				Date:        time.Now(),
			},
			wantErr: "account id is required",
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestStore_CreateTransaction")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, sampleTransactions)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					id, err := store.CreateTransaction(t.Context(), tc.input)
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

						if id == 0 {
							t.Errorf("expected valid entry id, but got 0")
						}

						got, err := store.GetTransaction(t.Context(), id)
						if err != nil {
							t.Fatalf("expected entry to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.input, ignoreUnexportedTxFields...); diff != "" {
							t.Errorf("unexpected result (+want -got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestStore_GetTransaction(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name        string
				checkTenant string
				checkID     uint
				want        Transaction
				wantErr     string
			}{
				{
					name:        "get existing baseTx",
					checkTenant: tenant1,
					checkID:     2,
					want:        sampleTransactions[2],
				},
				{
					name:        "want error when reading from different tenant",
					checkTenant: tenant2,
					wantErr:     ErrTransactionNotFound.Error(),
				},
			}

			dbCon := db.ConnDbName("storeGetTransaction")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, sampleTransactions)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.GetTransaction(t.Context(), tc.checkID)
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

						if diff := cmp.Diff(got, tc.want, ignoreUnexportedTxFields...); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestStore_DeleteTransaction(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name         string
				deleteID     uint
				deleteTenant string
				wantErr      string
			}{
				{
					name:         "delete existing entry",
					deleteID:     1,
					deleteTenant: tenant1,
				},
				{
					name:         "error when deleting non-existent entry",
					deleteTenant: tenant1,
					deleteID:     9999,
					wantErr:      "transaction not found",
				},
				{
					name:         "error when deleting entry  for other tenant",
					deleteTenant: tenant2,
					wantErr:      "transaction not found",
				},
			}

			dbCon := db.ConnDbName("storeGetEntry")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, sampleTransactions)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					err := store.DeleteTransaction(t.Context(), tc.deleteID)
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

						_, err := store.GetTransaction(t.Context(), tc.deleteID)
						if err == nil {
							t.Fatalf("expected item to not exist, but got we got a baseTx")
						}

						var entries []dbEntry
						if err := store.db.Where("transaction_id = ?", tc.deleteID).Find(&entries).Error; err != nil {
							t.Fatalf("unexpected err, failed to retrieve entries: %v", err)
						}
						if len(entries) > 0 {
							t.Errorf("expected no entries, but got %d entries", len(entries))
						}

					}
				})
			}
		})
	}
}

func TestStore_UpdateIncome(t *testing.T) {
	tcs := []struct {
		name         string
		updateTenant string
		updateInput  IncomeUpdate
		txID         uint
		want         Transaction
		wantErr      string
	}{
		// ✅ Happy path cases
		{
			name:         "update description",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Description: ptr("changed")},
			want: Income{
				Description: "changed",
				Amount:      10,
				AccountID:   1,
				CategoryID:  1,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update date",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Date: ptr(getDate("2025-01-03"))},
			want: Income{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  1,
				Date:        getDate("2025-01-03"),
			},
		},
		{
			name:         "update amount",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Amount: ptr(5.5)},
			want: Income{
				Description: "description",
				Amount:      5.5,
				AccountID:   1,
				CategoryID:  1,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update account id",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{AccountID: ptr(uint(2))}, // valid CashAccountType account
			want: Income{
				Description: "description",
				Amount:      10,
				AccountID:   2,
				CategoryID:  1,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update category id",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{CategoryID: ptr(uint(3))}, // valid CashAccountType account
			want: Income{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  3,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "unset category id",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{CategoryID: ptr(uint(0))}, // valid CashAccountType account
			want: Income{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  0,
				Date:        getDate("2025-01-02"),
			},
		},

		// 🚨 Validation Errors
		{
			name:         "empty description error",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Description: ptr("")},
			wantErr:      "description cannot be empty",
		},
		{
			name:         "zero date error",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Date: ptr(time.Time{})},
			wantErr:      "date cannot be zero",
		},
		{
			name:         "zero amount error",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Amount: ptr(float64(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "zero account id error",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{AccountID: ptr(uint(0))},
			wantErr:      "account cannot be zero",
		},
		{
			name:         "non-cash account error",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{AccountID: ptr(uint(5))},
			wantErr:      "incompatible account type 'Investment' for transaction",
		},

		// 🚨 No-op
		{
			name:         "no changes",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{},
			wantErr:      ErrNoChanges.Error(),
		},

		// 🚨 Not found / Wrong tenant
		{
			name:         "non-existing transaction",
			updateTenant: tenant1,
			updateInput:  IncomeUpdate{Description: ptr("changed")},
			txID:         9999,
			wantErr:      "error updating transaction: transaction not found",
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestStore_UpdateIncome")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					in := Income{Description: "description", Amount: 10, AccountID: 1, CategoryID: 1, Date: getDate("2025-01-02")}
					id, err := store.CreateTransaction(t.Context(), in)
					if err != nil {
						t.Fatalf("failed to create baseTx: %v", err)
					}

					if tc.txID != 0 { // only overwrite if the test case sets the value
						id = tc.txID
					}

					err = store.UpdateIncome(t.Context(), tc.updateInput, id)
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

						got, err := store.GetTransaction(t.Context(), id)
						if err != nil {
							t.Fatalf("expected entry to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want, ignoreUnexportedTxFields...); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestStore_UpdateExpense(t *testing.T) {
	tcs := []struct {
		name         string
		updateTenant string
		updateInput  ExpenseUpdate
		txID         uint
		want         Transaction
		wantErr      string
	}{
		// ✅ Happy path cases
		{
			name:         "update description",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Description: ptr("changed")},
			want: Expense{
				Description: "changed",
				Amount:      10,
				AccountID:   1,
				CategoryID:  2,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update date",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Date: ptr(getDate("2025-01-03"))},
			want: Expense{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  2,
				Date:        getDate("2025-01-03"),
			},
		},
		{
			name:         "update amount",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Amount: ptr(5.5)},
			want: Expense{
				Description: "description",
				Amount:      5.5,
				AccountID:   1,
				CategoryID:  2,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update account id",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{AccountID: ptr(uint(2))}, // valid CashAccountType account
			want: Expense{
				Description: "description",
				Amount:      10,
				AccountID:   2,
				CategoryID:  2,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "update category id",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{CategoryID: ptr(uint(6))}, // valid CashAccountType account
			want: Expense{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  6,
				Date:        getDate("2025-01-02"),
			},
		},
		{
			name:         "unset category id",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{CategoryID: ptr(uint(0))}, // valid CashAccountType account
			want: Expense{
				Description: "description",
				Amount:      10,
				AccountID:   1,
				CategoryID:  0,
				Date:        getDate("2025-01-02"),
			},
		},

		// 🚨 Validation Errors
		{
			name:         "empty description error",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Description: ptr("")},
			wantErr:      "description cannot be empty",
		},
		{
			name:         "zero date error",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Date: ptr(time.Time{})},
			wantErr:      "date cannot be zero",
		},
		{
			name:         "zero amount error",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Amount: ptr(float64(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "zero account id error",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{AccountID: ptr(uint(0))},
			wantErr:      "account cannot be zero",
		},
		{
			name:         "non-cash account error",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{AccountID: ptr(uint(5))},
			wantErr:      "incompatible account type 'Investment' for transaction",
		},

		// 🚨 No-op
		{
			name:         "no changes",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{},
			wantErr:      ErrNoChanges.Error(),
		},

		// 🚨 Not found / Wrong tenant
		{
			name:         "non-existing transaction",
			updateTenant: tenant1,
			updateInput:  ExpenseUpdate{Description: ptr("changed")},
			txID:         9999,
			wantErr:      "error updating transaction: transaction not found",
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestStore_UpdateExpense")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					in := Expense{
						Description: "description", Amount: 10, AccountID: 1, CategoryID: 2,
						Date: getDate("2025-01-02"),
					}
					id, err := store.CreateTransaction(t.Context(), in)
					if err != nil {
						t.Fatalf("failed to create baseTx: %v", err)
					}

					if tc.txID != 0 { // only overwrite if the test case sets the value
						id = tc.txID
					}

					err = store.UpdateExpense(t.Context(), tc.updateInput, id)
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

						got, err := store.GetTransaction(t.Context(), id)
						if err != nil {
							t.Fatalf("expected entry to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want, ignoreUnexportedTxFields...); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestStore_CreateTransfer_SameAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestCreateTransferSameAccount")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)
			accountSampleData(t, store)

			in := Transfer{
				Description:     "self transfer",
				OriginAmount:    10,
				OriginAccountID: 1,
				TargetAmount:    10,
				TargetAccountID: 1, // same as origin
				Date:            getDate("2025-01-02"),
			}
			_, err := store.CreateTransaction(t.Context(), in)
			if err == nil {
				t.Fatal("expected error but got none")
			}
			wantErr := "origin and target account must be different"
			if err.Error() != wantErr {
				t.Errorf("expected error %q but got %q", wantErr, err.Error())
			}
		})
	}
}

func TestStore_UpdateTransfer(t *testing.T) {
	tcs := []struct {
		name         string
		updateTenant string
		updateInput  TransferUpdate
		txID         uint
		want         Transfer
		wantErr      string
	}{
		{
			name:         "update description",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{Description: ptr("changed")},
			want: Transfer{
				Description:     "changed",
				Date:            getDate("2025-01-02"),
				OriginAmount:    10,
				OriginAccountID: 1,
				TargetAmount:    11,
				TargetAccountID: 2,
			},
		},
		{
			name:         "update date",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{Date: ptr(getDate("2025-01-03"))},
			want: Transfer{
				Description:     "desc",
				Date:            getDate("2025-01-03"),
				OriginAmount:    10,
				OriginAccountID: 1,
				TargetAmount:    11,
				TargetAccountID: 2,
			},
		},
		{
			name:         "update target amount",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAmount: ptr(20.1)},
			want: Transfer{
				Description:     "desc",
				Date:            getDate("2025-01-02"),
				OriginAmount:    10,
				OriginAccountID: 1,
				TargetAmount:    20.1,
				TargetAccountID: 2,
			},
		},
		{
			name:         "update origin amount",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAmount: ptr(30.1)},
			want: Transfer{
				Description:     "desc",
				Date:            getDate("2025-01-02"),
				OriginAmount:    30.1,
				OriginAccountID: 1,
				TargetAmount:    11,
				TargetAccountID: 2,
			},
		},
		{
			name:         "update target account id",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAccountID: ptr(uint(3))}, // valid CashAccountType account
			want: Transfer{
				Description:     "desc",
				Date:            getDate("2025-01-02"),
				OriginAmount:    10,
				OriginAccountID: 1,
				TargetAmount:    11,
				TargetAccountID: 3,
			},
		},
		{
			name:         "update origin account id",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAccountID: ptr(uint(3))}, // valid CashAccountType account
			want: Transfer{
				Description:     "desc",
				Date:            getDate("2025-01-02"),
				OriginAmount:    10,
				OriginAccountID: 3,
				TargetAmount:    11,
				TargetAccountID: 2,
			},
		},

		// 🚨 Validation Errors
		{
			name:         "empty description error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{Description: ptr("")},
			wantErr:      "description cannot be empty",
		},
		{
			name:         "zero date error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{Date: ptr(time.Time{})},
			wantErr:      "date cannot be zero",
		},
		{
			name:         "zero target amount error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAmount: ptr(float64(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "zero origin amount error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAmount: ptr(float64(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "zero target account id error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAccountID: ptr(uint(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "zero origin account id error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAccountID: ptr(uint(0))},
			wantErr:      "amount cannot be zero",
		},
		{
			name:         "non-cash target account error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAccountID: ptr(uint(5))},
			wantErr:      "incompatible account type 'Investment' for transfer transaction",
		},
		{
			name:         "non-cash origin account error",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAccountID: ptr(uint(5))},
			wantErr:      "incompatible account type 'Investment' for transfer transaction",
		},
		{
			name:         "same origin and target account error (both changed)",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAccountID: ptr(uint(3)), TargetAccountID: ptr(uint(3))},
			wantErr:      "origin and target account must be different",
		},
		{
			name:         "same origin and target account error (target changed to match origin)",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{TargetAccountID: ptr(uint(1))}, // origin is 1
			wantErr:      "origin and target account must be different",
		},
		{
			name:         "same origin and target account error (origin changed to match target)",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{OriginAccountID: ptr(uint(2))}, // target is 2
			wantErr:      "origin and target account must be different",
		},

		// 🚨 No-op
		{
			name:         "no changes",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{},
			wantErr:      ErrNoChanges.Error(),
		},

		// 🚨 Not found / Wrong tenant
		{
			name:         "non-existing transaction",
			updateTenant: tenant1,
			updateInput:  TransferUpdate{Description: ptr("changed")},
			txID:         9999,
			wantErr:      "error updating transaction: transaction not found",
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestUpdateTransfer")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			accountSampleData(t, store)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					// Arrange: create base transfer
					in := Transfer{
						Description:     "desc",
						OriginAmount:    10,
						OriginAccountID: 1,
						TargetAmount:    11,
						TargetAccountID: 2,
						Date:            getDate("2025-01-02"),
					}
					id, err := store.CreateTransaction(t.Context(), in)
					if err != nil {
						t.Fatalf("failed to create baseTx: %v", err)
					}

					if tc.txID != 0 { // only overwrite if the test case sets the value
						id = tc.txID
					}

					err = store.UpdateTransfer(t.Context(), tc.updateInput, id)

					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error %s but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error %s but got %s", tc.wantErr, err.Error())
						}
						return
					}
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}

					got, err := store.GetTransaction(t.Context(), id)
					if err != nil {
						t.Fatalf("expected baseTx but got error: %v", err)
					}

					if diff := cmp.Diff(got, tc.want, ignoreUnexportedTxFields...); diff != "" {
						t.Errorf("unexpected result (-want +got):\n%s", diff)
					}
				})
			}
		})
	}
}

var listTransactionsSampleData = map[int]Transaction{
	// used in test 1
	1: Income{Description: "First Income", Amount: 1.1, AccountID: 1, Date: getDate("2025-01-01")},
	2: Expense{Description: "First expense", Amount: 2.2, AccountID: 1, Date: getDate("2025-01-02")},
	3: Transfer{Description: "First transfer", OriginAmount: 3.3, OriginAccountID: 1, TargetAmount: 4.4, TargetAccountID: 2, Date: getDate("2025-01-03")},
	// used in date based filter test
	4: Income{Description: "1", Date: getDateTime("2023-12-31 23:58:00"), Amount: 1, AccountID: 1},
	5: Income{Description: "2", Date: getDateTime("2024-01-01 00:00:00"), Amount: 1, AccountID: 1},
	6: Income{Description: "3", Date: getDateTime("2024-01-02 00:00:00"), Amount: 1, AccountID: 2},
	7: Income{Description: "4", Date: getDateTime("2024-01-03 00:00:00"), Amount: 1, AccountID: 1},
	8: Income{Description: "5", Date: getDateTime("2024-01-04 00:00:00"), Amount: 1, AccountID: 1},

	// used in filter by type
	9:  Income{Description: "i1", Date: getDate("2023-01-01"), Amount: 1.1, AccountID: 1},
	10: Expense{Description: "e1", Date: getDate("2023-01-02"), Amount: 2.2, AccountID: 1},
	11: Transfer{Description: "t1", Date: getDate("2023-01-03"), OriginAmount: 3.3, OriginAccountID: 1, TargetAmount: 4.4, TargetAccountID: 2},
	12: Income{Description: "i2", Date: getDate("2023-01-04"), Amount: 1.1, AccountID: 1},
	13: Expense{Description: "e2", Date: getDate("2023-01-05"), Amount: 2.2, AccountID: 1},
	14: Transfer{Description: "t2", Date: getDate("2023-01-06"), OriginAmount: 3.3, OriginAccountID: 2, TargetAmount: 4.4, TargetAccountID: 1},

	// used in pagination tests
	20: Income{Description: "p1", Date: getDateTime("2022-01-01 00:00:00"), Amount: 1, AccountID: 1},
	21: Income{Description: "p2", Date: getDateTime("2022-01-02 00:00:00"), Amount: 1, AccountID: 1},
	22: Income{Description: "p3", Date: getDateTime("2022-01-03 00:00:00"), Amount: 1, AccountID: 1},
	23: Income{Description: "p4", Date: getDateTime("2022-01-04 00:00:00"), Amount: 1, AccountID: 1},
	24: Income{Description: "p5", Date: getDateTime("2022-01-05 00:00:00"), Amount: 1, AccountID: 2},
	25: Income{Description: "p6", Date: getDateTime("2022-01-06 00:00:00"), Amount: 1, AccountID: 1},
	26: Income{Description: "p7", Date: getDateTime("2022-01-07 00:00:00"), Amount: 1, AccountID: 1},
	27: Income{Description: "p8", Date: getDateTime("2022-01-08 00:00:00"), Amount: 1, AccountID: 1},
	28: Income{Description: "p9", Date: getDateTime("2022-01-09 00:00:00"), Amount: 1, AccountID: 3},

	// used in category filter tests (2021 date range)
	30: Income{Description: "cat-i1", Date: getDate("2021-01-01"), Amount: 1, AccountID: 1, CategoryID: 1},
	31: Expense{Description: "cat-e1", Date: getDate("2021-01-02"), Amount: 1, AccountID: 1, CategoryID: 2},
	32: Income{Description: "cat-i2", Date: getDate("2021-01-03"), Amount: 1, AccountID: 1, CategoryID: 1},
	33: Transfer{Description: "cat-t1", Date: getDate("2021-01-04"), OriginAmount: 1, OriginAccountID: 1, TargetAmount: 1, TargetAccountID: 2},
}

func TestStore_ListTransactions(t *testing.T) {
	tcs := []struct {
		name   string
		tenant string

		opts    ListOpts
		want    []Transaction
		wantErr string
	}{
		{
			name:   "list basic transactions",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2025-01-01"),
				EndDate:   getDate("2025-01-04"),
			},
			want: []Transaction{
				listTransactionsSampleData[3], listTransactionsSampleData[2], listTransactionsSampleData[1],
			},
		},
		{
			name:   "filter by date",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2024-01-01"),
				EndDate:   getDate("2024-01-03"),
			},
			want: []Transaction{
				listTransactionsSampleData[7], listTransactionsSampleData[6], listTransactionsSampleData[5],
			},
		},
		{
			name:   "filter by type income",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2023-01-01"),
				EndDate:   getDate("2023-12-31"),
				Types:     []TxType{IncomeTransaction},
			},
			want: []Transaction{
				listTransactionsSampleData[4], listTransactionsSampleData[12], listTransactionsSampleData[9],
			},
		},
		{
			name:   "filter by type income and expense",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2023-01-01"),
				EndDate:   getDate("2023-12-31"),
				Types:     []TxType{IncomeTransaction, ExpenseTransaction},
			},
			want: []Transaction{
				listTransactionsSampleData[4], listTransactionsSampleData[13], listTransactionsSampleData[12],
				listTransactionsSampleData[10], listTransactionsSampleData[9],
			},
		},
		{
			name:   "limit the responses",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				Limit:     2, Page: 1,
			},
			want: []Transaction{
				listTransactionsSampleData[28], listTransactionsSampleData[27],
			},
		},
		{
			name:   "limit the responses page 2",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				Limit:     2, Page: 2,
			},
			want: []Transaction{
				listTransactionsSampleData[26], listTransactionsSampleData[25],
			},
		},
		{
			name:   "limit the responses last page",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				Limit:     7, Page: 2,
			},
			want: []Transaction{
				listTransactionsSampleData[21], listTransactionsSampleData[20],
			},
		},
		{
			name:   "limit the responses to several accounts",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2025-01-04"),
				AccountID: []int{2, 3},
				Types:     []TxType{IncomeTransaction, ExpenseTransaction},
			},
			want: []Transaction{
				listTransactionsSampleData[6],
				listTransactionsSampleData[28],
				listTransactionsSampleData[24],
			},
		},
		{
			name:   "limit the responses to single account id and type transfer",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2025-01-04"),
				AccountID: []int{2},
				Types:     []TxType{TransferTransaction},
			},
			want: []Transaction{
				listTransactionsSampleData[3],
				listTransactionsSampleData[14],
				listTransactionsSampleData[11],
			},
		},
		{
			name:   "limit the responses to single account id",
			tenant: tenant1,
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2025-01-04"),
				AccountID: []int{2},
			},
			want: []Transaction{
				listTransactionsSampleData[3],
				listTransactionsSampleData[6],
				listTransactionsSampleData[14],
				listTransactionsSampleData[11],
				listTransactionsSampleData[24],
			},
		},
		{
			name:   "filter by single category",
			tenant: tenant1,
			opts: ListOpts{
				StartDate:   getDate("2021-01-01"),
				EndDate:     getDate("2021-12-31"),
				CategoryIDs: []uint{1},
			},
			want: []Transaction{
				listTransactionsSampleData[32], listTransactionsSampleData[30],
			},
		},
		{
			name:   "filter by multiple categories",
			tenant: tenant1,
			opts: ListOpts{
				StartDate:   getDate("2021-01-01"),
				EndDate:     getDate("2021-12-31"),
				CategoryIDs: []uint{1, 2},
			},
			want: []Transaction{
				listTransactionsSampleData[32], listTransactionsSampleData[31], listTransactionsSampleData[30],
			},
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListTransactions")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store)
			// note, to optimize the test, we execute all tests on a common set of pre created transactions
			transactionSampleData(t, store, listTransactionsSampleData)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, _, err := store.ListTransactions(t.Context(), tc.opts)

					if tc.wantErr != "" {
						if err == nil {
							t.Fatalf("expected error %s but got none", tc.wantErr)
						}
						if err.Error() != tc.wantErr {
							t.Errorf("expected error %s but got %s", tc.wantErr, err.Error())
						}
						return
					}
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if diff := cmp.Diff(got, tc.want, ignoreUnexportedAndIDs...); diff != "" {
						t.Errorf("unexpected result (-got +want):\n%s", diff)
					}
				})
			}
		})
	}
}

func TestStore_ListTransactions_HasAttachment(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListTxAttachment")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)
			accountSampleData(t, store)

			id1, err := store.CreateTransaction(t.Context(), Income{
				Description: "with attachment", Amount: 1, AccountID: 1, Date: getDate("2025-06-01"),
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = store.CreateTransaction(t.Context(), Income{
				Description: "without attachment", Amount: 1, AccountID: 1, Date: getDate("2025-06-02"),
			})
			if err != nil {
				t.Fatal(err)
			}

			// Set attachment_id directly
			store.db.Model(&dbTransaction{}).Where("id = ?", id1).Update("attachment_id", 999)

			hasAttachment := true
			got, _, err := store.ListTransactions(t.Context(), ListOpts{
				StartDate:     getDate("2025-06-01"),
				EndDate:       getDate("2025-06-30"),
				HasAttachment: &hasAttachment,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("expected 1 result, got %d", len(got))
			}
			if income := txAs[Income](t, got[0]); income.Description != "with attachment" {
				t.Errorf("expected 'with attachment', got %q", income.Description)
			}
		})
	}
}

func TestStore_ListTransactions_Search(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListTxSearch")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)
			accountSampleData(t, store)

			if _, err := store.CreateTransaction(t.Context(), Income{
				Description: "Grocery shopping", Amount: 50, AccountID: 1, Date: getDate("2025-07-01"),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.CreateTransaction(t.Context(), Income{
				Description: "Salary deposit", Notes: "monthly grocery allowance", Amount: 100, AccountID: 1, Date: getDate("2025-07-02"),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.CreateTransaction(t.Context(), Income{
				Description: "Gas station", Amount: 30, AccountID: 1, Date: getDate("2025-07-03"),
			}); err != nil {
				t.Fatal(err)
			}

			tcs := []struct {
				name   string
				search string
				want   int
			}{
				{"match description", "grocery", 2},
				{"match notes", "allowance", 1},
				{"case insensitive", "GROCERY", 2},
				{"partial match", "gro", 2},
				{"no match", "xyz", 0},
				{"empty search returns all", "", 3},
			}

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, _, err := store.ListTransactions(t.Context(), ListOpts{
						StartDate: getDate("2025-07-01"),
						EndDate:   getDate("2025-07-31"),
						Search:    tc.search,
					})
					if err != nil {
						t.Fatal(err)
					}
					if len(got) != tc.want {
						t.Errorf("search %q: expected %d results, got %d", tc.search, tc.want, len(got))
					}
				})
			}
		})
	}
}

func TestStore_PriorPageBalance(t *testing.T) {
	// Uses the same sample data as TestStore_ListTransactions (pagination entries 20-28).
	// 2022 range entries (DESC): p9(acct3) p8(acct1) p7(acct1) p6(acct1) p5(acct2) p4(acct1) p3(acct1) p2(acct1) p1(acct1)
	// When filtered to account 1 (7 txs): p8 p7 p6 p4 p3 p2 p1

	tcs := []struct {
		name      string
		opts      ListOpts
		accountID uint
		want      float64
	}{
		{
			name: "page 1, all older entries for account 1",
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				AccountID: []int{1},
				Limit:     2, Page: 1,
			},
			accountID: 1,
			want:      5, // 5 income entries of amount 1 on older pages
		},
		{
			name: "page 2, older entries for account 1",
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				AccountID: []int{1},
				Limit:     2, Page: 2,
			},
			accountID: 1,
			want:      3, // 3 income entries of amount 1 on older pages
		},
		{
			name: "last page, no older entries",
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				AccountID: []int{1},
				Limit:     2, Page: 4,
			},
			accountID: 1,
			want:      0, // last page, no older entries
		},
		{
			name: "page 1 with large limit, no older entries",
			opts: ListOpts{
				StartDate: getDate("2022-01-01"),
				EndDate:   getDate("2022-12-31"),
				AccountID: []int{1},
				Limit:     100, Page: 1,
			},
			accountID: 1,
			want:      0, // all entries fit on page 1
		},
	}

	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestPriorPageBalance")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store)
			transactionSampleData(t, store, listTransactionsSampleData)

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					got, err := store.PriorPageBalance(t.Context(), tc.opts, tc.accountID)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if got != tc.want {
						t.Errorf("PriorPageBalance = %v, want %v", got, tc.want)
					}
				})
			}
		})
	}
}

var ignoreUnexportedTxFields = []cmp.Option{
	cmpopts.IgnoreUnexported(Income{}),
	cmpopts.IgnoreUnexported(Expense{}),
	cmpopts.IgnoreUnexported(Transfer{}),
	cmpopts.IgnoreUnexported(StockBuy{}),
	cmpopts.IgnoreUnexported(StockSell{}),
	cmpopts.IgnoreUnexported(StockGrant{}),
	cmpopts.IgnoreUnexported(StockTransfer{}),
	cmpopts.IgnoreUnexported(BalanceStatus{}),
	cmpopts.IgnoreFields(BalanceStatus{}, "ID"),
}

var ignoreUnexportedAndIDs = []cmp.Option{
	cmpopts.IgnoreUnexported(Income{}),
	cmpopts.IgnoreUnexported(Expense{}),
	cmpopts.IgnoreUnexported(Transfer{}),
	cmpopts.IgnoreFields(Income{}, "ID"),
	cmpopts.IgnoreFields(Expense{}, "ID"),
	cmpopts.IgnoreFields(Transfer{}, "ID"),
}

// setupStockBuySellTest creates provider, investment account, cash account and instrument for stock buy/sell tests.
func setupStockBuySellTest(ctx context.Context, t *testing.T, store *Store, mktStore *fakeMarket) (investmentAccountID, cashAccountID, instrumentID uint) {
	t.Helper()
	providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
	if err != nil {
		t.Fatal(err)
	}
	investmentAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Broker account",
		Currency:          currency.USD,
		Type:              InvestmentAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	cashAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Checking",
		Currency:          currency.USD,
		Type:              CheckinAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	instrumentID = mktStore.addInstrument("AAPL", currency.USD)
	return investmentAccountID, cashAccountID, instrumentID
}

func verifyStockBuyResult(t *testing.T, got Transaction, want StockBuy, investmentAccountID, cashAccountID uint) {
	t.Helper()
	gotStockBuy, ok := got.(StockBuy)
	if !ok {
		t.Fatalf("expected StockBuy, got %T", got)
	}
	if gotStockBuy.Quantity != want.Quantity || gotStockBuy.TotalAmount != want.TotalAmount {
		t.Errorf("got StockBuy Quantity=%v TotalAmount=%v, want Quantity=%v TotalAmount=%v",
			gotStockBuy.Quantity, gotStockBuy.TotalAmount, want.Quantity, want.TotalAmount)
	}
	if gotStockBuy.InvestmentAccountID != investmentAccountID || gotStockBuy.CashAccountID != cashAccountID {
		t.Errorf("got StockBuy InvestmentAccountID=%v CashAccountID=%v, want %v %v",
			gotStockBuy.InvestmentAccountID, gotStockBuy.CashAccountID, investmentAccountID, cashAccountID)
	}
}

func verifyStockSellResult(t *testing.T, got Transaction, want StockSell, investmentAccountID, cashAccountID uint) {
	t.Helper()
	gotStockSell, ok := got.(StockSell)
	if !ok {
		t.Fatalf("expected StockSell, got %T", got)
	}
	if gotStockSell.Quantity != want.Quantity || gotStockSell.TotalAmount != want.TotalAmount {
		t.Errorf("got StockSell Quantity=%v TotalAmount=%v, want Quantity=%v TotalAmount=%v",
			gotStockSell.Quantity, gotStockSell.TotalAmount, want.Quantity, want.TotalAmount)
	}
	if want.PricePerShare != 0 && math.Abs(gotStockSell.PricePerShare-want.PricePerShare) > 0.0001 {
		t.Errorf("got StockSell PricePerShare=%v, want %v", gotStockSell.PricePerShare, want.PricePerShare)
	}
	if gotStockSell.InvestmentAccountID != investmentAccountID || gotStockSell.CashAccountID != cashAccountID {
		t.Errorf("got StockSell InvestmentAccountID=%v CashAccountID=%v, want %v %v",
			gotStockSell.InvestmentAccountID, gotStockSell.CashAccountID, investmentAccountID, cashAccountID)
	}
	if gotStockSell.CostBasis <= 0 {
		t.Errorf("got StockSell CostBasis=%v, want positive", gotStockSell.CostBasis)
	}
	if math.Abs(gotStockSell.CostBasis+gotStockSell.RealizedGainLoss+gotStockSell.Fees-gotStockSell.TotalAmount) > 0.01 {
		t.Errorf("invariant violated: costBasis+realizedGainLoss+fees=%v != totalAmount=%v",
			gotStockSell.CostBasis+gotStockSell.RealizedGainLoss+gotStockSell.Fees, gotStockSell.TotalAmount)
	}
}

func TestStore_CreateStockBuy_CreateStockSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeCreateStock"))
			investmentAccountID, cashAccountID, instrumentID := setupStockBuySellTest(ctx, t, store, mktStore)

			buy := StockBuy{
				Description:         "Buy AAPL",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: investmentAccountID,
				CashAccountID:       cashAccountID,
				InstrumentID:        instrumentID,
				Quantity:            10,
				TotalAmount:         1500.0,
				StockAmount:         1850.0,
			}
			buyID, err := store.CreateStockBuy(ctx, buy)
			if err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			if buyID == 0 {
				t.Fatal("expected non-zero transaction id")
			}
			gotBuy, err := store.GetTransaction(ctx, buyID)
			if err != nil {
				t.Fatalf("GetTransaction(buy): %v", err)
			}
			verifyStockBuyResult(t, gotBuy, buy, investmentAccountID, cashAccountID)

			sell := StockSell{
				Description:         "Sell AAPL",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: investmentAccountID,
				CashAccountID:       cashAccountID,
				InstrumentID:        instrumentID,
				Quantity:            3,
				PricePerShare:       156.0,
				TotalAmount:         465.0,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			if sellID == 0 {
				t.Fatal("expected non-zero transaction id")
			}
			gotSell, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction(sell): %v", err)
			}
			verifyStockSellResult(t, gotSell, sell, investmentAccountID, cashAccountID)

			list, _, err := store.ListTransactions(ctx, ListOpts{
				StartDate: getDate("2025-02-01"),
				EndDate:   getDate("2025-02-28"),
				Types:     []TxType{StockBuyTransaction, StockSellTransaction},
				Limit:     10,
			})
			if err != nil {
				t.Fatalf("ListTransactions: %v", err)
			}
			if len(list) != 2 {
				t.Errorf("ListTransactions: got %d stock transactions, want 2", len(list))
			}
		})
	}
}

func TestStore_CreateStockSell_costAverage(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeCostAvg"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy := StockBuy{
				Description:         "Buy 10 @ 1500",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1500,
				StockAmount:         1500,
			}
			if _, err := store.CreateStockBuy(ctx, buy); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell := StockSell{
				Description:         "Sell 4",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            4,
				TotalAmount:         700,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			s := txAs[StockSell](t, got)
			if s.CostBasis != 600 {
				t.Errorf("costBasis got %v want 600 (4/10 * 1500)", s.CostBasis)
			}
			if s.RealizedGainLoss != 100 {
				t.Errorf("realizedGainLoss got %v want 100", s.RealizedGainLoss)
			}
		})
	}
}

func TestStore_CreateStockSell_realizedLoss(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeLoss"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy := StockBuy{
				Description:         "Buy 10 @ 1000",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1000,
				StockAmount:         1000,
			}
			if _, err := store.CreateStockBuy(ctx, buy); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell := StockSell{
				Description:         "Sell 5 @ 400",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            5,
				TotalAmount:         400,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			s := txAs[StockSell](t, got)
			if s.CostBasis != 500 {
				t.Errorf("costBasis got %v want 500", s.CostBasis)
			}
			if s.RealizedGainLoss != -100 {
				t.Errorf("realizedGainLoss got %v want -100", s.RealizedGainLoss)
			}
		})
	}
}

func TestStore_CreateStockSell_fullCloseReopen(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeFullClose"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy1 := StockBuy{
				Description:         "Buy 10",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1000,
				StockAmount:         1000,
			}
			if _, err := store.CreateStockBuy(ctx, buy1); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sellAll := StockSell{
				Description:         "Sell all 10",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         900,
			}
			if _, err := store.CreateStockSell(ctx, sellAll); err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			buy2 := StockBuy{
				Description:         "Buy 5 @ 200",
				Date:                getDate("2025-02-03"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            5,
				TotalAmount:         200,
				StockAmount:         200,
			}
			if _, err := store.CreateStockBuy(ctx, buy2); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell2 := StockSell{
				Description:         "Sell 2",
				Date:                getDate("2025-02-04"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            2,
				TotalAmount:         100,
			}
			sellID, err := store.CreateStockSell(ctx, sell2)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			s := txAs[StockSell](t, got)
			if s.CostBasis != 80 {
				t.Errorf("costBasis got %v want 80 (2/5 * 200), full close should reset cost basis", s.CostBasis)
			}
		})
	}
}

func TestStore_CreateStockSell_insufficientQuantity(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeInsufficient"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy := StockBuy{
				Description:         "Buy 3",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            3,
				TotalAmount:         300,
				StockAmount:         300,
			}
			if _, err := store.CreateStockBuy(ctx, buy); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell := StockSell{
				Description:         "Sell 5",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            5,
				TotalAmount:         500,
			}
			_, err := store.CreateStockSell(ctx, sell)
			if err == nil {
				t.Fatal("expected error for insufficient quantity")
			}
			if !strings.Contains(err.Error(), "insufficient") && !strings.Contains(err.Error(), "quantity") {
				t.Errorf("error should mention insufficient quantity, got: %v", err)
			}
		})
	}
}

func TestStore_CreateStockSell_breakEven(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeBreakEven"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy := StockBuy{
				Description:         "Buy 10 @ 1000",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1000,
				StockAmount:         1000,
			}
			if _, err := store.CreateStockBuy(ctx, buy); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell := StockSell{
				Description:         "Sell 5 @ 500 (exact cost)",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            5,
				TotalAmount:         500,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			s := txAs[StockSell](t, got)
			if s.CostBasis != 500 {
				t.Errorf("costBasis got %v want 500", s.CostBasis)
			}
			if s.RealizedGainLoss != 0 {
				t.Errorf("realizedGainLoss got %v want 0 (break-even)", s.RealizedGainLoss)
			}
			var entries []dbEntry
			if err := store.db.WithContext(ctx).Where("transaction_id = ?", sellID).Find(&entries).Error; err != nil {
				t.Fatalf("query entries: %v", err)
			}
			if len(entries) != 2 {
				t.Errorf("break-even sell should have 2 entries (no P&L), got %d", len(entries))
			}
		})
	}
}

func TestStore_CreateStockSell_withFees(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeFees"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buy := StockBuy{
				Description:         "Buy 10 @ 1000",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1000,
				StockAmount:         1000,
			}
			if _, err := store.CreateStockBuy(ctx, buy); err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}
			sell := StockSell{
				Description:         "Sell 5 @ 600 gross, fees 10",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            5,
				TotalAmount:         600,
				Fees:                10,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			s := txAs[StockSell](t, got)
			if s.CostBasis != 500 {
				t.Errorf("costBasis got %v want 500", s.CostBasis)
			}
			if s.RealizedGainLoss != 90 {
				t.Errorf("realizedGainLoss got %v want 90 (600-500-10)", s.RealizedGainLoss)
			}
			if s.Fees != 10 {
				t.Errorf("fees got %v want 10", s.Fees)
			}
			var entries []dbEntry
			store.db.WithContext(ctx).Where("transaction_id = ?", sellID).Find(&entries)
			if len(entries) != 4 {
				t.Errorf("sell with gain and fees should have 4 entries, got %d", len(entries))
			}
		})
	}
}

// setupStockGrantTransferTest creates provider, unvested account, investment account and instrument for stock grant and transfer tests.
func TestStore_UpdateStockBuy(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockBuy"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)

			buy := StockBuy{
				Description:         "Buy AAPL",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1500.0,
				StockAmount:         1850.0,
			}
			buyID, err := store.CreateStockBuy(ctx, buy)
			if err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}

			// Update description
			err = store.UpdateStockBuy(ctx, StockBuyUpdate{Description: ptr("Updated Buy")}, buyID)
			if err != nil {
				t.Fatalf("UpdateStockBuy description: %v", err)
			}
			got, err := store.GetTransaction(ctx, buyID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotBuy, ok := got.(StockBuy)
			if !ok {
				t.Fatalf("expected StockBuy, got %T", got)
			}
			if gotBuy.Description != "Updated Buy" {
				t.Errorf("expected description 'Updated Buy', got %q", gotBuy.Description)
			}

			// Update quantity
			err = store.UpdateStockBuy(ctx, StockBuyUpdate{Quantity: ptr(20.0)}, buyID)
			if err != nil {
				t.Fatalf("UpdateStockBuy quantity: %v", err)
			}
			got, err = store.GetTransaction(ctx, buyID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotBuy = txAs[StockBuy](t, got)
			if gotBuy.Quantity != 20 {
				t.Errorf("expected quantity 20, got %v", gotBuy.Quantity)
			}

			// Validation error: empty description
			err = store.UpdateStockBuy(ctx, StockBuyUpdate{Description: ptr("")}, buyID)
			if err == nil {
				t.Fatal("expected error for empty description")
			}

			// Validation error: zero quantity
			err = store.UpdateStockBuy(ctx, StockBuyUpdate{Quantity: ptr(0.0)}, buyID)
			if err == nil {
				t.Fatal("expected error for zero quantity")
			}

			// Validation error: non-existent transaction
			err = store.UpdateStockBuy(ctx, StockBuyUpdate{Description: ptr("x")}, 99999)
			if err == nil {
				t.Fatal("expected error for non-existent transaction")
			}
		})
	}
}

func TestStore_UpdateStockSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockSell"))
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)

			// First create a buy to have lots available for selling
			_, err := store.CreateStockBuy(ctx, StockBuy{
				Description:         "Buy AAPL",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1500.0,
				StockAmount:         1850.0,
			})
			if err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}

			sell := StockSell{
				Description:         "Sell AAPL",
				Date:                getDate("2025-02-02"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            3,
				TotalAmount:         465.0,
			}
			sellID, err := store.CreateStockSell(ctx, sell)
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// Update description
			err = store.UpdateStockSell(ctx, StockSellUpdate{Description: ptr("Updated Sell")}, sellID)
			if err != nil {
				t.Fatalf("UpdateStockSell description: %v", err)
			}
			got, err := store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotSell, ok := got.(StockSell)
			if !ok {
				t.Fatalf("expected StockSell, got %T", got)
			}
			if gotSell.Description != "Updated Sell" {
				t.Errorf("expected description 'Updated Sell', got %q", gotSell.Description)
			}

			// Validation error: empty description
			err = store.UpdateStockSell(ctx, StockSellUpdate{Description: ptr("")}, sellID)
			if err == nil {
				t.Fatal("expected error for empty description")
			}

			// Validation error: non-existent transaction
			err = store.UpdateStockSell(ctx, StockSellUpdate{Description: ptr("x")}, 99999)
			if err == nil {
				t.Fatal("expected error for non-existent transaction")
			}

			// Regression: updating a sell must restore lot quantities first so the
			// recreated sell can allocate from the same lots without "insufficient quantity".
			qty := 5.0
			err = store.UpdateStockSell(ctx, StockSellUpdate{Quantity: &qty, TotalAmount: ptr(775.0)}, sellID)
			if err != nil {
				t.Fatalf("UpdateStockSell quantity change (lot restore regression): %v", err)
			}
			got, err = store.GetTransaction(ctx, sellID)
			if err != nil {
				t.Fatalf("GetTransaction after qty change: %v", err)
			}
			gotSell, ok = got.(StockSell)
			if !ok {
				t.Fatalf("expected StockSell, got %T", got)
			}
			if gotSell.Quantity != 5 {
				t.Errorf("expected quantity 5, got %v", gotSell.Quantity)
			}
		})
	}
}

func TestStore_UpdateStockGrant(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockGrant"))
			grantAccountID, _, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			grant := StockGrant{
				Description:  "RSU grant",
				Date:         getDate("2025-03-01"),
				AccountID:    grantAccountID,
				InstrumentID: instrumentID,
				Quantity:     100,
			}
			grantID, err := store.CreateStockGrant(ctx, grant)
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Update description
			err = store.UpdateStockGrant(ctx, StockGrantUpdate{Description: ptr("Updated Grant")}, grantID)
			if err != nil {
				t.Fatalf("UpdateStockGrant: %v", err)
			}
			got, err := store.GetTransaction(ctx, grantID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotGrant, ok := got.(StockGrant)
			if !ok {
				t.Fatalf("expected StockGrant, got %T", got)
			}
			if gotGrant.Description != "Updated Grant" {
				t.Errorf("expected description 'Updated Grant', got %q", gotGrant.Description)
			}

			// Update quantity
			err = store.UpdateStockGrant(ctx, StockGrantUpdate{Quantity: ptr(200.0)}, grantID)
			if err != nil {
				t.Fatalf("UpdateStockGrant quantity: %v", err)
			}
			got, err = store.GetTransaction(ctx, grantID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotGrant = txAs[StockGrant](t, got)
			if gotGrant.Quantity != 200 {
				t.Errorf("expected quantity 200, got %v", gotGrant.Quantity)
			}

			// Validation error: empty description
			err = store.UpdateStockGrant(ctx, StockGrantUpdate{Description: ptr("")}, grantID)
			if err == nil {
				t.Fatal("expected error for empty description")
			}

			// Validation error: non-existent transaction
			err = store.UpdateStockGrant(ctx, StockGrantUpdate{Description: ptr("x")}, 99999)
			if err == nil {
				t.Fatal("expected error for non-existent transaction")
			}
		})
	}
}

func TestStore_UpdateStockTransfer(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockXfer"))

			// Create two investment accounts for transfer.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
			if err != nil {
				t.Fatal(err)
			}
			invA, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment A", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			invB, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment B", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			instrumentID := mktStore.addInstrument("RSU", currency.USD)

			// First create a grant so there are lots to transfer
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:  "RSU grant",
				Date:         getDate("2025-03-01"),
				AccountID:    invA,
				InstrumentID: instrumentID,
				Quantity:     100,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			transfer := StockTransfer{
				Description:     "transfer shares",
				Date:            getDate("2025-03-15"),
				SourceAccountID: invA,
				TargetAccountID: invB,
				InstrumentID:    instrumentID,
				Quantity:        50,
			}
			transferID, err := store.CreateStockTransfer(ctx, transfer)
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Update description
			err = store.UpdateStockTransfer(ctx, StockTransferUpdate{Description: ptr("Updated Transfer")}, transferID)
			if err != nil {
				t.Fatalf("UpdateStockTransfer: %v", err)
			}
			got, err := store.GetTransaction(ctx, transferID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotTransfer, ok := got.(StockTransfer)
			if !ok {
				t.Fatalf("expected StockTransfer, got %T", got)
			}
			if gotTransfer.Description != "Updated Transfer" {
				t.Errorf("expected description 'Updated Transfer', got %q", gotTransfer.Description)
			}

			// Validation error: empty description
			err = store.UpdateStockTransfer(ctx, StockTransferUpdate{Description: ptr("")}, transferID)
			if err == nil {
				t.Fatal("expected error for empty description")
			}

			// Validation error: non-existent transaction
			err = store.UpdateStockTransfer(ctx, StockTransferUpdate{Description: ptr("x")}, 99999)
			if err == nil {
				t.Fatal("expected error for non-existent transaction")
			}
		})
	}
}

func TestStore_UpdateTransaction(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateTxDispatch"))
			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store)

			// Create an income transaction
			incomeID, err := store.CreateTransaction(ctx, Income{
				Description: "salary",
				Amount:      1000,
				AccountID:   1,
				CategoryID:  1,
				Date:        getDate("2025-01-01"),
			})
			if err != nil {
				t.Fatalf("CreateTransaction income: %v", err)
			}

			// Update income via UpdateTransaction dispatcher
			err = store.UpdateTransaction(ctx, IncomeUpdate{Description: ptr("updated salary")}, incomeID)
			if err != nil {
				t.Fatalf("UpdateTransaction income: %v", err)
			}
			got, _ := store.GetTransaction(ctx, incomeID)
			if income, ok := got.(Income); !ok || income.Description != "updated salary" {
				t.Errorf("expected income with description 'updated salary', got %+v", got)
			}

			// Create an expense transaction (CategoryID 2 = "Home" = ExpenseCategory)
			expenseID, err := store.CreateTransaction(ctx, Expense{
				Description: "groceries",
				Amount:      50,
				AccountID:   1,
				CategoryID:  2,
				Date:        getDate("2025-01-02"),
			})
			if err != nil {
				t.Fatalf("CreateTransaction expense: %v", err)
			}

			// Update expense via UpdateTransaction dispatcher
			err = store.UpdateTransaction(ctx, ExpenseUpdate{Description: ptr("updated groceries")}, expenseID)
			if err != nil {
				t.Fatalf("UpdateTransaction expense: %v", err)
			}
			got, _ = store.GetTransaction(ctx, expenseID)
			if expense, ok := got.(Expense); !ok || expense.Description != "updated groceries" {
				t.Errorf("expected expense with description 'updated groceries', got %+v", got)
			}

			// Test stock buy via UpdateTransaction dispatcher
			invID, cashID, instID := setupStockBuySellTest(ctx, t, store, mktStore)
			buyID, err := store.CreateStockBuy(ctx, StockBuy{
				Description:         "Buy shares",
				Date:                getDate("2025-02-01"),
				InvestmentAccountID: invID,
				CashAccountID:       cashID,
				InstrumentID:        instID,
				Quantity:            10,
				TotalAmount:         1500.0,
				StockAmount:         1850.0,
			})
			if err != nil {
				t.Fatalf("CreateStockBuy: %v", err)
			}

			err = store.UpdateTransaction(ctx, StockBuyUpdate{Description: ptr("Updated buy")}, buyID)
			if err != nil {
				t.Fatalf("UpdateTransaction stock buy: %v", err)
			}
			got, _ = store.GetTransaction(ctx, buyID)
			if sb, ok := got.(StockBuy); !ok || sb.Description != "Updated buy" {
				t.Errorf("expected stock buy with description 'Updated buy', got %+v", got)
			}

			// Test invalid update type
			err = store.UpdateTransaction(ctx, EmptyTransactionUpdate{}, incomeID)
			if err == nil {
				t.Fatal("expected error for invalid transaction update type")
			}
		})
	}
}

func setupStockGrantTransferTest(ctx context.Context, t *testing.T, store *Store, mktStore *fakeMarket) (grantAccountID, investmentAccountID, instrumentID uint) {
	t.Helper()
	providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
	if err != nil {
		t.Fatal(err)
	}
	grantAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "RSU Unvested",
		Currency:          currency.USD,
		Type:              RestrictedStockAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	investmentAccountID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Broker vested",
		Currency:          currency.USD,
		Type:              InvestmentAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}
	instrumentID = mktStore.addInstrument("RSU", currency.USD)
	return grantAccountID, investmentAccountID, instrumentID
}

func verifyStockGrantResult(t *testing.T, got Transaction, want StockGrant) {
	t.Helper()
	gotStockGrant, ok := got.(StockGrant)
	if !ok {
		t.Fatalf("expected StockGrant, got %T", got)
	}
	if gotStockGrant.Quantity != want.Quantity || gotStockGrant.AccountID != want.AccountID {
		t.Errorf("got StockGrant Quantity=%v AccountID=%v, want Quantity=%v AccountID=%v",
			gotStockGrant.Quantity, gotStockGrant.AccountID, want.Quantity, want.AccountID)
	}
}

func verifyStockTransferResult(t *testing.T, got Transaction, want StockTransfer) {
	t.Helper()
	gotStockTransfer, ok := got.(StockTransfer)
	if !ok {
		t.Fatalf("expected StockTransfer, got %T", got)
	}
	if gotStockTransfer.Quantity != want.Quantity || gotStockTransfer.SourceAccountID != want.SourceAccountID || gotStockTransfer.TargetAccountID != want.TargetAccountID {
		t.Errorf("got StockTransfer Quantity=%v Source=%v Target=%v, want Quantity=%v Source=%v Target=%v",
			gotStockTransfer.Quantity, gotStockTransfer.SourceAccountID, gotStockTransfer.TargetAccountID,
			want.Quantity, want.SourceAccountID, want.TargetAccountID)
	}
}

func TestStore_CreateStockGrant_CreateStockTransfer(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeCreateStockGrantTransfer"))

			// Create two investment accounts for transfer.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
			if err != nil {
				t.Fatal(err)
			}
			invA, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment A", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			invB, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment B", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			instrumentID := mktStore.addInstrument("RSU", currency.USD)

			grant := StockGrant{
				Description:  "RSU grant",
				Date:         getDate("2025-03-01"),
				AccountID:    invA,
				InstrumentID: instrumentID,
				Quantity:     100,
			}
			grantID, err := store.CreateStockGrant(ctx, grant)
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}
			if grantID == 0 {
				t.Fatal("expected non-zero transaction id")
			}
			gotGrant, err := store.GetTransaction(ctx, grantID)
			if err != nil {
				t.Fatalf("GetTransaction(grant): %v", err)
			}
			verifyStockGrantResult(t, gotGrant, grant)

			transfer := StockTransfer{
				Description:     "transfer to brokerage B",
				Date:            getDate("2025-03-15"),
				SourceAccountID: invA,
				TargetAccountID: invB,
				InstrumentID:    instrumentID,
				Quantity:        50,
			}
			transferID, err := store.CreateStockTransfer(ctx, transfer)
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}
			if transferID == 0 {
				t.Fatal("expected non-zero transaction id")
			}
			gotTransfer, err := store.GetTransaction(ctx, transferID)
			if err != nil {
				t.Fatalf("GetTransaction(transfer): %v", err)
			}
			verifyStockTransferResult(t, gotTransfer, transfer)

			list, _, err := store.ListTransactions(ctx, ListOpts{
				StartDate: getDate("2025-03-01"),
				EndDate:   getDate("2025-03-31"),
				Types:     []TxType{StockGrantTransaction, StockTransferTransaction},
				Limit:     10,
			})
			if err != nil {
				t.Fatalf("ListTransactions: %v", err)
			}
			if len(list) != 2 {
				t.Errorf("ListTransactions: got %d grant/transfer transactions, want 2", len(list))
			}
		})
	}
}

func TestStore_CreateStockBuy_validationErrors(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			dbCon := db.ConnDbName("storeCreateStockValidation")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			providerID, _ := store.CreateAccountProvider(ctx, AccountProvider{Name: "p"})
			accountID, _ := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "inv", Currency: currency.USD, Type: InvestmentAccountType})
			instrumentID := mktStore.addInstrument("X", currency.USD)

			cashAccountID, _ := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "cash", Currency: currency.USD, Type: CashAccountType})

			tcs := []struct {
				name    string
				input   StockBuy
				wantErr string
			}{
				{"investment account must be Investment", StockBuy{Description: "x", Date: getDate("2025-01-01"), InvestmentAccountID: cashAccountID, CashAccountID: cashAccountID, InstrumentID: instrumentID, Quantity: 1, TotalAmount: 1, StockAmount: 1}, "Investment"},
				{"cash account must be Cash/Checkin/Savings", StockBuy{Description: "x", Date: getDate("2025-01-01"), InvestmentAccountID: accountID, CashAccountID: accountID, InstrumentID: instrumentID, Quantity: 1, TotalAmount: 1, StockAmount: 1}, "Cash, Checkin or Savings"},
				{"instrument not found", StockBuy{Description: "x", Date: getDate("2025-01-01"), InvestmentAccountID: accountID, CashAccountID: cashAccountID, InstrumentID: 99999, Quantity: 1, TotalAmount: 1, StockAmount: 1}, "instrument not found"},
				{"quantity must be positive", StockBuy{Description: "x", Date: getDate("2025-01-01"), InvestmentAccountID: accountID, CashAccountID: cashAccountID, InstrumentID: instrumentID, Quantity: 0, TotalAmount: 1, StockAmount: 1}, "quantity must be positive"},
				{"total amount must be positive", StockBuy{Description: "x", Date: getDate("2025-01-01"), InvestmentAccountID: accountID, CashAccountID: cashAccountID, InstrumentID: instrumentID, Quantity: 1, TotalAmount: 0, StockAmount: 1}, "total amount must be positive"},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					_, err := store.CreateStockBuy(ctx, tc.input)
					if err == nil {
						t.Fatalf("expected error containing %q", tc.wantErr)
					}
					if err.Error() != tc.wantErr && !strings.Contains(err.Error(), tc.wantErr) {
						t.Errorf("got error %v", err)
					}
				})
			}
		})
	}
}

var sampleTransactions = map[int]Transaction{
	1: Income{
		Description: "First Income", Amount: 1.1, AccountID: 1, CategoryID: 1,
		Date: getDate("2025-01-01"),
	},
	2: Expense{
		Description: "First expense", Amount: 2.2, AccountID: 1, CategoryID: 2,
		Date: getDate("2025-01-02"),
	},
	3: Transfer{
		Description: "First transfer", OriginAmount: 3.3, OriginAccountID: 1,
		TargetAmount: 4.4, TargetAccountID: 2, Date: getDate("2025-01-03"),
	},
	4: Income{
		Description: "income without category", Amount: 1.1, AccountID: 1, CategoryID: 0,
		Date: getDate("2025-01-04"),
	},
	5: Expense{
		Description: "expense without category", Amount: 1.1, AccountID: 1, CategoryID: 0,
		Date: getDate("2025-01-05"),
	},
}

func transactionSampleData(t *testing.T, store *Store, data map[int]Transaction) {
	t.Helper()
	// =========================================
	// create accounts providers
	// =========================================

	accProviderID, err := store.CreateAccountProvider(t.Context(), AccountProvider{Name: "p1"})
	if err != nil {
		t.Fatalf("error creating provider 1: %v", err)
	}
	// =========================================
	// create accounts
	// =========================================
	Accs := []Account{
		{AccountProviderID: accProviderID, Name: "acc1", Currency: currency.EUR, Type: CashAccountType},
		{AccountProviderID: accProviderID, Name: "acc2", Currency: currency.USD, Type: CashAccountType},
		{AccountProviderID: accProviderID, Name: "acc3", Currency: currency.CHF, Type: CashAccountType},
		{AccountProviderID: accProviderID, Name: "acc4", Currency: currency.CHF, Type: CashAccountType},
		{AccountProviderID: accProviderID, Name: "acc5", Currency: currency.EUR, Type: InvestmentAccountType},
	}
	for _, acc := range Accs {
		_, err = store.CreateAccount(t.Context(), acc)
		if err != nil {
			t.Fatalf("error creating account 1: %v", err)
		}
	}
	// =========================================
	// Create Transactions
	// =========================================

	// transform the map into a sorted array to have predictable test results
	var dataKeys []int
	for k := range data {
		dataKeys = append(dataKeys, k)
	}
	sort.Ints(dataKeys)

	dataAr := make([]Transaction, len(data))
	for i, k := range dataKeys {
		dataAr[i] = data[k]
	}

	for _, tx := range dataAr {
		_, err = store.CreateTransaction(t.Context(), tx)
		if err != nil {
			t.Fatalf("error creating account: %v", err)
		}
	}
}

func TestStore_BalanceStatus_RoundTrip(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("balanceStatusRoundTrip")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, sampleTransactions)

			input := BalanceStatus{
				Description: "March statement balance",
				Amount:      2500.75,
				AccountID:   1,
				Date:        getDate("2025-03-01"),
			}

			id, err := store.CreateTransaction(t.Context(), input)
			if err != nil {
				t.Fatalf("unexpected error creating balance status: %v", err)
			}
			if id == 0 {
				t.Fatal("expected valid id, got 0")
			}

			got, err := store.GetTransaction(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error getting balance status: %v", err)
			}

			bs, ok := got.(BalanceStatus)
			if !ok {
				t.Fatalf("expected BalanceStatus, got %T", got)
			}

			if bs.ID != id {
				t.Errorf("expected Id=%d, got %d", id, bs.ID)
			}
			if bs.Description != input.Description {
				t.Errorf("expected Description=%q, got %q", input.Description, bs.Description)
			}
			if bs.Amount != input.Amount {
				t.Errorf("expected Amount=%f, got %f", input.Amount, bs.Amount)
			}
			if bs.AccountID != input.AccountID {
				t.Errorf("expected AccountID=%d, got %d", input.AccountID, bs.AccountID)
			}
			if !bs.Date.Equal(input.Date) {
				t.Errorf("expected Date=%v, got %v", input.Date, bs.Date)
			}
		})
	}
}

func TestStore_UpdateBalanceStatus(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("updateBalanceStatus")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			categorySampleData(t, store, sampleCategories)
			transactionSampleData(t, store, sampleTransactions)

			input := BalanceStatus{
				Description: "original balance",
				Amount:      1000.00,
				AccountID:   1,
				Date:        getDate("2025-03-01"),
			}

			id, err := store.CreateTransaction(t.Context(), input)
			if err != nil {
				t.Fatalf("unexpected error creating balance status: %v", err)
			}

			newDesc := "updated balance"
			newAmount := 2000.50
			err = store.UpdateTransaction(t.Context(), BalanceStatusUpdate{
				Description: &newDesc,
				Amount:      &newAmount,
			}, id)
			if err != nil {
				t.Fatalf("unexpected error updating balance status: %v", err)
			}

			got, err := store.GetTransaction(t.Context(), id)
			if err != nil {
				t.Fatalf("unexpected error getting balance status: %v", err)
			}

			bs, ok := got.(BalanceStatus)
			if !ok {
				t.Fatalf("expected BalanceStatus, got %T", got)
			}

			if bs.Description != newDesc {
				t.Errorf("expected Description=%q, got %q", newDesc, bs.Description)
			}
			if bs.Amount != newAmount {
				t.Errorf("expected Amount=%f, got %f", newAmount, bs.Amount)
			}
			// Unchanged fields should remain
			if bs.AccountID != input.AccountID {
				t.Errorf("expected AccountID=%d, got %d", input.AccountID, bs.AccountID)
			}
		})
	}
}

func TestStore_BalanceStatus_DoesNotAffectBalance(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestBalanceStatusDoesNotAffectBalance")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			accountSampleData(t, store)
			ctx := t.Context()

			// Create an income entry: amount=1000, accountID=1, date 2025-01-15
			_, err := store.CreateTransaction(ctx, Income{
				Description: "salary",
				Amount:      1000,
				AccountID:   1,
				Date:        getDate("2025-01-15"),
			})
			if err != nil {
				t.Fatalf("unexpected error creating income: %v", err)
			}

			// Get balance before balance status
			balBefore, err := store.AccountBalanceSingle(ctx, 1, getDate("2025-12-31"))
			if err != nil {
				t.Fatalf("unexpected error getting balance: %v", err)
			}

			// Create a balance status: amount=5000, accountID=1, date 2025-06-15
			_, err = store.CreateTransaction(ctx, BalanceStatus{
				Description: "bank statement",
				Amount:      5000,
				AccountID:   1,
				Date:        getDate("2025-06-15"),
			})
			if err != nil {
				t.Fatalf("unexpected error creating balance status: %v", err)
			}

			// Get balance after balance status
			balAfter, err := store.AccountBalanceSingle(ctx, 1, getDate("2025-12-31"))
			if err != nil {
				t.Fatalf("unexpected error getting balance after: %v", err)
			}

			if balBefore.NativeBalance != balAfter.NativeBalance {
				t.Errorf("balance changed after adding balance status: before=%f, after=%f", balBefore.NativeBalance, balAfter.NativeBalance)
			}
		})
	}
}

func TestStore_PriorPageBalance_ExcludesBalanceStatus(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestPriorPageBalanceExcludesBalanceStatus")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)

			accountSampleData(t, store)
			ctx := t.Context()

			// Create 5 income entries: amount=100 each, accountID=1
			for i := 1; i <= 5; i++ {
				_, err := store.CreateTransaction(ctx, Income{
					Description: fmt.Sprintf("income %d", i),
					Amount:      100,
					AccountID:   1,
					Date:        getDate(fmt.Sprintf("2025-01-0%d", i)),
				})
				if err != nil {
					t.Fatalf("unexpected error creating income %d: %v", i, err)
				}
			}

			// Create a balance status: amount=9999, accountID=1, date 2025-01-03
			_, err := store.CreateTransaction(ctx, BalanceStatus{
				Description: "bank statement",
				Amount:      9999,
				AccountID:   1,
				Date:        getDate("2025-01-03"),
			})
			if err != nil {
				t.Fatalf("unexpected error creating balance status: %v", err)
			}

			// Transactions sorted DESC by date, then by ID:
			// income Jan 5 (100), income Jan 4 (100), balance status Jan 3 (9999), income Jan 3 (100), income Jan 2 (100), income Jan 1 (100)
			// Page 1 (limit=2) shows: income Jan 5 + income Jan 4
			// Prior balance = sum of remaining income entries = 100 + 100 + 100 = 300
			opts := ListOpts{
				StartDate: getDate("2025-01-01"),
				EndDate:   getDate("2025-12-31"),
				AccountID: []int{1},
				Limit:     2,
				Page:      1,
			}

			got, err := store.PriorPageBalance(ctx, opts, 1)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			want := 300.0
			if got != want {
				t.Errorf("PriorPageBalance = %v, want %v (balance status amount should not contribute)", got, want)
			}
		})
	}
}

func TestStore_ListTransactions_CombinedFilters(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListTxCombined")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)
			categorySampleData(t, store, sampleCategories)
			accountSampleData(t, store)

			if _, err := store.CreateTransaction(t.Context(), Income{
				Description: "Grocery income", Amount: 1, AccountID: 1, CategoryID: 1, Date: getDate("2025-08-01"),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.CreateTransaction(t.Context(), Expense{
				Description: "Grocery expense", Amount: 1, AccountID: 1, CategoryID: 2, Date: getDate("2025-08-02"),
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := store.CreateTransaction(t.Context(), Income{
				Description: "Salary", Amount: 1, AccountID: 1, CategoryID: 1, Date: getDate("2025-08-03"),
			}); err != nil {
				t.Fatal(err)
			}

			got, _, err := store.ListTransactions(t.Context(), ListOpts{
				StartDate:   getDate("2025-08-01"),
				EndDate:     getDate("2025-08-31"),
				CategoryIDs: []uint{1},
				Search:      "grocery",
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Errorf("expected 1 result, got %d", len(got))
			}
		})
	}
}

func TestStore_PriorPageBalance_IgnoresNewFilters(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestPriorBalNewFilters")
			store, _ := newAccountingStoreWithMarketData(t, dbCon)
			accountSampleData(t, store)

			for i := 1; i <= 3; i++ {
				if _, err := store.CreateTransaction(t.Context(), Income{
					Description: fmt.Sprintf("income %d", i),
					Amount:      10,
					AccountID:   1,
					CategoryID:  0,
					Date:        getDate(fmt.Sprintf("2025-09-%02d", i)),
				}); err != nil {
					t.Fatal(err)
				}
			}

			hasAttachment := true
			baseOpts := ListOpts{
				StartDate: getDate("2025-09-01"),
				EndDate:   getDate("2025-09-30"),
				AccountID: []int{1},
				Limit:     1, Page: 1,
			}
			basePrior, err := store.PriorPageBalance(t.Context(), baseOpts, 1)
			if err != nil {
				t.Fatal(err)
			}

			filteredOpts := ListOpts{
				StartDate: getDate("2025-09-01"),
				EndDate:   getDate("2025-09-30"),
				AccountID: []int{1},
				Limit:     1, Page: 1,
				CategoryIDs:   []uint{999},
				HasAttachment: &hasAttachment,
				Search:        "nonexistent",
			}
			filteredPrior, err := store.PriorPageBalance(t.Context(), filteredOpts, 1)
			if err != nil {
				t.Fatal(err)
			}

			if basePrior != filteredPrior {
				t.Errorf("PriorPageBalance should ignore new filters: base=%f filtered=%f", basePrior, filteredPrior)
			}
		})
	}
}

// TestStore_BalanceConsistentAcrossDateRanges verifies that the account balance
// is deterministic regardless of the date-range window chosen.  Concretely it
// checks the invariant:
//
//	AccountBalanceSingle(splitDate) + entries(splitDate+1 … endDate) == AccountBalanceSingle(endDate)
//
// This catches two classes of bugs:
//  1. Stock-sell P&L entries (gain/loss/fees) double-counting cash flow.
//  2. Date-boundary overlap between the opening-balance query and the entries list.
func TestStore_BalanceConsistentAcrossDateRanges(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestBalanceConsistent")
			store, mktStore := newAccountingStoreWithMarketData(t, dbCon)
			accountSampleData(t, store)
			ctx := t.Context()

			// Account 1 = cash EUR, Account 5 = investment CHF.
			// We need matching currencies, so create a CHF cash account and
			// a CHF instrument for stock buy/sell.
			chfCashID, err := store.CreateAccount(ctx, Account{
				Name: "CHF Cash", Currency: currency.CHF,
				Type: CashAccountType, AccountProviderID: 1,
			})
			if err != nil {
				t.Fatalf("create CHF cash account: %v", err)
			}
			instID := mktStore.addInstrument("TST", currency.CHF)
			investmentAccID := uint(5) // acc5, investment CHF

			// --- Build a transaction history on chfCashID ---
			// Jan: salary income
			if _, err := store.CreateTransaction(ctx, Income{
				Description: "salary jan", Amount: 5000,
				AccountID: chfCashID, Date: getDate("2025-01-15"),
			}); err != nil {
				t.Fatal(err)
			}
			// Feb: expense
			if _, err := store.CreateTransaction(ctx, Expense{
				Description: "rent feb", Amount: 1500,
				AccountID: chfCashID, Date: getDate("2025-02-01"),
			}); err != nil {
				t.Fatal(err)
			}
			// Mar: buy stock (cash leaves account)
			if _, err := store.CreateTransaction(ctx, StockBuy{
				Description: "buy TST", TotalAmount: 1000, StockAmount: 1000,
				Quantity: 10, InstrumentID: instID,
				InvestmentAccountID: investmentAccID, CashAccountID: chfCashID,
				Date: getDate("2025-03-01"),
			}); err != nil {
				t.Fatal(err)
			}
			// Apr: sell stock with gain (cash enters account)
			if _, err := store.CreateTransaction(ctx, StockSell{
				Description: "sell TST", TotalAmount: 1500,
				Quantity: 10, InstrumentID: instID,
				InvestmentAccountID: investmentAccID, CashAccountID: chfCashID,
				Date: getDate("2025-04-01"),
			}); err != nil {
				t.Fatal(err)
			}
			// May: transfer out
			if _, err := store.CreateTransaction(ctx, Transfer{
				Description: "transfer out", OriginAmount: 500, TargetAmount: 500,
				OriginAccountID: chfCashID, TargetAccountID: 1,
				Date: getDate("2025-05-01"),
			}); err != nil {
				t.Fatal(err)
			}

			// Expected cash balance at 2025-12-31:
			// +5000 (income) -1500 (expense) -1000 (buy) +1500 (sell net) -500 (transfer) = 3500
			// The sell net cash = TotalAmount - fees = 1500 - 0 = 1500.

			endDate := getDate("2025-12-31")
			finalBalance, err := store.AccountBalanceSingle(ctx, chfCashID, endDate)
			if err != nil {
				t.Fatalf("final balance: %v", err)
			}

			// Verify the final balance is correct.
			wantBalance := 3500.0
			if math.Abs(finalBalance.NativeBalance-wantBalance) > 0.01 {
				t.Fatalf("final balance = %v, want %v", finalBalance.NativeBalance, wantBalance)
			}

			// Now verify the split invariant for various split dates.
			splitDates := []string{
				"2025-01-01", // before any entries
				"2025-01-15", // on an entry date (income)
				"2025-02-15", // between entries
				"2025-03-01", // on stock buy date
				"2025-04-01", // on stock sell date (the critical case)
				"2025-05-01", // on transfer date
				"2025-06-01", // after all entries
			}

			for _, sd := range splitDates {
				t.Run("split_"+sd, func(t *testing.T) {
					splitDate := getDate(sd)
					splitBal, err := store.AccountBalanceSingle(ctx, chfCashID, splitDate)
					if err != nil {
						t.Fatalf("balance at %s: %v", sd, err)
					}

					// Sum entries AFTER splitDate up to endDate.
					nextDay := splitDate.AddDate(0, 0, 1)
					remainder, err := store.sumBalanceEntries(ctx, sumEntriesOpts{
						startDate:  nextDay,
						endDate:    endDate,
						accountIDs: []uint{chfCashID},
						entryTypes: balanceEntryTypes,
					})
					if err != nil {
						t.Fatalf("sum entries after %s: %v", sd, err)
					}

					got := splitBal.NativeBalance + remainder.Sum
					if math.Abs(got-finalBalance.NativeBalance) > 0.01 {
						t.Errorf("balance(%s) + entries(%s..%s) = %v, want %v (balance(%s)=%v, entries=%v)",
							sd, sd, "2025-12-31", got, finalBalance.NativeBalance,
							sd, splitBal.NativeBalance, remainder.Sum)
					}
				})
			}
		})
	}
}

// setupCreateStockVest creates a grant and vest, returning the vest ID and category ID for verification.
func setupCreateStockVest(ctx context.Context, t *testing.T, store *Store, unvestedID, investmentID, instrumentID uint) (vestID uint, categoryID uint) {
	t.Helper()
	_, err := store.CreateStockGrant(ctx, StockGrant{
		Description:     "RSU Grant 100 shares",
		Date:            getDate("2025-01-15"),
		AccountID:       unvestedID,
		InstrumentID:    instrumentID,
		Quantity:        100,
		FairMarketValue: 50.0,
	})
	if err != nil {
		t.Fatalf("CreateStockGrant: %v", err)
	}

	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots: %v", err)
	}
	if len(lots) != 1 {
		t.Fatalf("expected 1 lot in unvested account, got %d", len(lots))
	}
	lotID := lots[0].ID

	categoryID, err = store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}

	vestID, err = store.CreateStockVest(ctx, StockVest{
		Description:     "Vest 60 shares",
		Date:            getDate("2025-06-15"),
		SourceAccountID: unvestedID,
		TargetAccountID: investmentID,
		InstrumentID:    instrumentID,
		VestingPrice:    75.0,
		CategoryID:      categoryID,
		LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
	})
	if err != nil {
		t.Fatalf("CreateStockVest: %v", err)
	}
	if vestID == 0 {
		t.Fatal("expected non-zero transaction id")
	}
	return vestID, categoryID
}

func verifyStockVestGetTransaction(ctx context.Context, t *testing.T, store *Store, vestID, unvestedID, investmentID, instrumentID, categoryID uint) {
	t.Helper()
	got, err := store.GetTransaction(ctx, vestID)
	if err != nil {
		t.Fatalf("GetTransaction: %v", err)
	}
	gotVest, ok := got.(StockVest)
	if !ok {
		t.Fatalf("expected StockVest, got %T", got)
	}
	if gotVest.SourceAccountID != unvestedID {
		t.Errorf("SourceAccountID: got %d, want %d", gotVest.SourceAccountID, unvestedID)
	}
	if gotVest.TargetAccountID != investmentID {
		t.Errorf("TargetAccountID: got %d, want %d", gotVest.TargetAccountID, investmentID)
	}
	if gotVest.InstrumentID != instrumentID {
		t.Errorf("InstrumentID: got %d, want %d", gotVest.InstrumentID, instrumentID)
	}
	if gotVest.VestingPrice != 75.0 {
		t.Errorf("VestingPrice: got %v, want 75", gotVest.VestingPrice)
	}
	if gotVest.CategoryID != categoryID {
		t.Errorf("CategoryID: got %d, want %d", gotVest.CategoryID, categoryID)
	}
	if gotVest.Description != "Vest 60 shares" {
		t.Errorf("Description: got %q, want %q", gotVest.Description, "Vest 60 shares")
	}
}

func verifyStockVestLots(ctx context.Context, t *testing.T, store *Store, unvestedID, investmentID, instrumentID uint) {
	t.Helper()
	targetLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots(target): %v", err)
	}
	if len(targetLots) != 1 {
		t.Fatalf("expected 1 lot in target account, got %d", len(targetLots))
	}
	if targetLots[0].CostPerShare != 75.0 {
		t.Errorf("target lot CostPerShare: got %v, want 75", targetLots[0].CostPerShare)
	}
	if targetLots[0].Quantity != 60 {
		t.Errorf("target lot Quantity: got %v, want 60", targetLots[0].Quantity)
	}

	sourceLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots(source): %v", err)
	}
	totalRemaining := 0.0
	for _, l := range sourceLots {
		totalRemaining += l.Quantity
	}
	if totalRemaining != 40 {
		t.Errorf("source remaining quantity: got %v, want 40", totalRemaining)
	}
}

func verifyStockVestListTransactions(ctx context.Context, t *testing.T, store *Store, vestID, unvestedID, investmentID, instrumentID, categoryID uint) {
	t.Helper()
	list, count, err := store.ListTransactions(ctx, ListOpts{
		StartDate: getDate("2025-06-01"),
		EndDate:   getDate("2025-06-30"),
		Types:     []TxType{StockVestTransaction},
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("ListTransactions: %v", err)
	}
	if count != 1 {
		t.Fatalf("ListTransactions count: got %d, want 1", count)
	}
	if len(list) != 1 {
		t.Fatalf("ListTransactions len: got %d, want 1", len(list))
	}
	listedVest, ok := list[0].(StockVest)
	if !ok {
		t.Fatalf("expected StockVest from ListTransactions, got %T", list[0])
	}
	if listedVest.ID != vestID {
		t.Errorf("ListTransactions Id: got %d, want %d", listedVest.ID, vestID)
	}
	if listedVest.Description != "Vest 60 shares" {
		t.Errorf("ListTransactions Description: got %q, want %q", listedVest.Description, "Vest 60 shares")
	}
	if listedVest.SourceAccountID != unvestedID {
		t.Errorf("ListTransactions SourceAccountID: got %d, want %d", listedVest.SourceAccountID, unvestedID)
	}
	if listedVest.TargetAccountID != investmentID {
		t.Errorf("ListTransactions TargetAccountID: got %d, want %d", listedVest.TargetAccountID, investmentID)
	}
	if listedVest.InstrumentID != instrumentID {
		t.Errorf("ListTransactions InstrumentID: got %d, want %d", listedVest.InstrumentID, instrumentID)
	}
	if listedVest.VestingPrice != 75.0 {
		t.Errorf("ListTransactions VestingPrice: got %v, want 75", listedVest.VestingPrice)
	}
	if listedVest.CategoryID != categoryID {
		t.Errorf("ListTransactions CategoryID: got %d, want %d", listedVest.CategoryID, categoryID)
	}
}

func TestStore_CreateStockVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeCreateStockVest"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			vestID, categoryID := setupCreateStockVest(ctx, t, store, unvestedID, investmentID, instrumentID)

			t.Run("verify GetTransaction", func(t *testing.T) {
				verifyStockVestGetTransaction(ctx, t, store, vestID, unvestedID, investmentID, instrumentID, categoryID)
			})
			t.Run("verify lots", func(t *testing.T) {
				verifyStockVestLots(ctx, t, store, unvestedID, investmentID, instrumentID)
			})
			t.Run("verify ListTransactions", func(t *testing.T) {
				verifyStockVestListTransactions(ctx, t, store, vestID, unvestedID, investmentID, instrumentID, categoryID)
			})
		})
	}
}

func TestStore_UpdateStockVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockVest"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// 1. Create a grant (100 shares, FMV $50)
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// 2. List lots to get the lot ID
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			if len(lots) != 1 {
				t.Fatalf("expected 1 lot in unvested account, got %d", len(lots))
			}
			lotID := lots[0].ID

			// 3. Create income category
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// 4. Create StockVest (60 shares at $75)
			vest := StockVest{
				Description:     "Vest 60 shares",
				Date:            getDate("2025-06-15"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 60},
				},
			}
			vestID, err := store.CreateStockVest(ctx, vest)
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// 5. Update: change vesting price to $80
			newPrice := 80.0
			err = store.UpdateStockVest(ctx, StockVestUpdate{
				VestingPrice: &newPrice,
			}, vestID)
			if err != nil {
				t.Fatalf("UpdateStockVest: %v", err)
			}

			// 6. Verify via GetTransaction that VestingPrice is now $80
			got, err := store.GetTransaction(ctx, vestID)
			if err != nil {
				t.Fatalf("GetTransaction after update: %v", err)
			}
			gotVest, ok := got.(StockVest)
			if !ok {
				t.Fatalf("expected StockVest, got %T", got)
			}
			if gotVest.VestingPrice != 80.0 {
				t.Errorf("VestingPrice: got %v, want 80", gotVest.VestingPrice)
			}

			// 7. Verify target lot costPerShare is $80
			targetLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after update: %v", err)
			}
			if len(targetLots) != 1 {
				t.Fatalf("expected 1 lot in target account, got %d", len(targetLots))
			}
			if targetLots[0].CostPerShare != 80.0 {
				t.Errorf("target lot CostPerShare: got %v, want 80", targetLots[0].CostPerShare)
			}
		})
	}
}

// setupVestAndDelete creates a grant, vests, verifies the vest, then deletes the vest.
func setupVestAndDelete(ctx context.Context, t *testing.T, store *Store, unvestedID, investmentID, instrumentID uint) {
	t.Helper()
	vestID, _ := setupCreateStockVest(ctx, t, store, unvestedID, investmentID, instrumentID)

	srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots(source) before delete: %v", err)
	}
	srcTotal := 0.0
	for _, l := range srcLots {
		srcTotal += l.Quantity
	}
	if srcTotal != 40 {
		t.Fatalf("source lots before delete: got %v, want 40", srcTotal)
	}

	if err := store.DeleteTransaction(ctx, vestID); err != nil {
		t.Fatalf("DeleteTransaction: %v", err)
	}
}

func verifyDeleteVestSourceLots(ctx context.Context, t *testing.T, store *Store, unvestedID, instrumentID uint) {
	t.Helper()
	srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots(source) after delete: %v", err)
	}
	if len(srcLots) != 1 {
		t.Fatalf("expected 1 source lot after delete, got %d", len(srcLots))
	}
	if srcLots[0].Quantity != 100 {
		t.Errorf("source lot Quantity after delete: got %v, want 100", srcLots[0].Quantity)
	}
	if srcLots[0].CostPerShare != 50.0 {
		t.Errorf("source lot CostPerShare after delete: got %v, want 50", srcLots[0].CostPerShare)
	}
	if srcLots[0].Status != LotOpen {
		t.Errorf("source lot Status after delete: got %v, want %v (Open)", srcLots[0].Status, LotOpen)
	}
}

func verifyDeleteVestPositions(ctx context.Context, t *testing.T, store *Store, unvestedID, investmentID, instrumentID uint) {
	t.Helper()
	srcPos, err := store.GetPosition(ctx, unvestedID, instrumentID)
	if err != nil {
		t.Fatalf("GetPosition(source) after delete: %v", err)
	}
	if srcPos.Quantity != 100 {
		t.Errorf("source position Quantity: got %v, want 100", srcPos.Quantity)
	}
	targetPositions, err := store.ListPositions(ctx, ListPositionsOpts{AccountID: investmentID})
	if err != nil {
		t.Fatalf("ListPositions(target) after delete: %v", err)
	}
	for _, p := range targetPositions {
		if p.InstrumentID == instrumentID && p.Quantity != 0 {
			t.Errorf("target position Quantity: got %v, want 0", p.Quantity)
		}
	}
}

func TestDeleteStockVest_RestoresSourceLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeDeleteVestRestore"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			setupVestAndDelete(ctx, t, store, unvestedID, investmentID, instrumentID)

			t.Run("verify source lots restored", func(t *testing.T) {
				verifyDeleteVestSourceLots(ctx, t, store, unvestedID, instrumentID)
			})
			t.Run("verify target lots removed", func(t *testing.T) {
				targetLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
				if err != nil {
					t.Fatalf("ListLots(target) after delete: %v", err)
				}
				if len(targetLots) != 0 {
					t.Errorf("expected 0 target lots after delete, got %d", len(targetLots))
				}
			})
			t.Run("verify positions", func(t *testing.T) {
				verifyDeleteVestPositions(ctx, t, store, unvestedID, investmentID, instrumentID)
			})
		})
	}
}

func TestUpdateStockVest_BlockedWhenSharesSold(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateVestBlocked"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// We also need a cash account for the sell
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Cash Broker"})
			if err != nil {
				t.Fatalf("CreateAccountProvider: %v", err)
			}
			cashID, err := store.CreateAccount(ctx, Account{
				AccountProviderID: providerID,
				Name:              "Cash",
				Currency:          currency.USD,
				Type:              CheckinAccountType,
			})
			if err != nil {
				t.Fatalf("CreateAccount(cash): %v", err)
			}

			// 1. Create grant (100 shares, FMV $50) in unvested account
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// 2. List lots to get lot ID
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			if len(lots) != 1 {
				t.Fatalf("expected 1 lot in unvested account, got %d", len(lots))
			}
			lotID := lots[0].ID

			// 3. Create income category
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// 4. Vest 60 shares at $75
			vest := StockVest{
				Description:     "Vest 60 shares",
				Date:            getDate("2025-06-15"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 60},
				},
			}
			vestID, err := store.CreateStockVest(ctx, vest)
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// 5. Sell 20 of the vested shares
			_, err = store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 20 vested shares",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: investmentID,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            20,
				TotalAmount:         2000, // $100/share
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// 6. Try to UpdateStockVest — should return an error
			newPrice := 80.0
			err = store.UpdateStockVest(ctx, StockVestUpdate{
				VestingPrice: &newPrice,
			}, vestID)
			if err == nil {
				t.Fatal("expected error when updating vest with sold shares, got nil")
			}
			var validationErr ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected ValidationError, got %T: %v", err, err)
			}
			if !strings.Contains(string(validationErr), "some vested shares have been sold") {
				t.Errorf("unexpected error message: %q", validationErr)
			}

			// 7. Verify all lots remain unchanged
			// Source: should still be 40
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			srcTotal := 0.0
			for _, l := range srcLots {
				srcTotal += l.Quantity
			}
			if srcTotal != 40 {
				t.Errorf("source lots after blocked update: got %v, want 40", srcTotal)
			}

			// Target: should still be 40 (60 vested - 20 sold)
			targetLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			targetTotal := 0.0
			for _, l := range targetLots {
				targetTotal += l.Quantity
			}
			if targetTotal != 40 {
				t.Errorf("target lots after blocked update: got %v, want 40", targetTotal)
			}
		})
	}
}

func TestUpdateStockVest_RejectsInvalidMerge(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("vestUpdateInvalid"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// Create a grant (100 shares, FMV $50) in the unvested account.
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// List lots to get the lot ID.
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			if len(lots) != 1 {
				t.Fatalf("expected 1 lot, got %d", len(lots))
			}
			lotID := lots[0].ID

			// Create an income category.
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// Create a valid vest.
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60 shares",
				Date:            getDate("2025-06-15"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Try to update with VestingPrice = 0 — should be rejected.
			zeroPrice := 0.0
			err = store.UpdateStockVest(ctx, StockVestUpdate{
				VestingPrice: &zeroPrice,
			}, vestID)
			if err == nil {
				t.Fatal("expected validation error for VestingPrice=0, got nil")
			}
			var validationErr ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected ValidationError for VestingPrice=0, got %T: %v", err, err)
			}
			if !strings.Contains(string(validationErr), "vesting price") {
				t.Errorf("unexpected error message for VestingPrice=0: %q", validationErr)
			}

			// Try to update with SourceAccountID = TargetAccountID — should be rejected.
			err = store.UpdateStockVest(ctx, StockVestUpdate{
				SourceAccountID: &investmentID,
			}, vestID)
			if err == nil {
				t.Fatal("expected validation error for same source/target, got nil")
			}
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected ValidationError for same source/target, got %T: %v", err, err)
			}
			if !strings.Contains(string(validationErr), "source and target must be different") {
				t.Errorf("unexpected error message for same source/target: %q", validationErr)
			}
		})
	}
}

func TestCreateStockVest_RejectsZeroQuantity(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("vestZeroQty"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// Create a grant (100 shares, FMV $50) in the unvested account.
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// List lots to get the lot ID.
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			if len(lots) != 1 {
				t.Fatalf("expected 1 lot, got %d", len(lots))
			}
			lotID := lots[0].ID

			// Create an income category.
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// Try to create a vest with a LotSelection of quantity 0.
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Zero quantity vest",
				Date:            getDate("2025-06-15"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 0}},
			})
			if err == nil {
				t.Fatal("expected validation error for zero quantity, got nil")
			}
			var validationErr ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("expected ValidationError for zero quantity, got %T: %v", err, err)
			}
			if !strings.Contains(string(validationErr), "total vesting quantity must be greater than 0") {
				t.Errorf("unexpected error message: %q", validationErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// RSU Lifecycle Edge-Case Tests
// ---------------------------------------------------------------------------

// rsuTestSetup is a helper that creates unvested + investment + cash accounts,
// an instrument, and an income category. It returns all IDs needed for RSU tests.
func rsuTestSetup(ctx context.Context, t *testing.T, store *Store, mktStore *fakeMarket) (
	unvestedID, investmentID, cashID, instrumentID, categoryID uint,
) {
	t.Helper()
	unvestedID, investmentID, instrumentID = setupStockGrantTransferTest(ctx, t, store, mktStore)

	// Create a cash account for sells
	providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Cash Provider"})
	if err != nil {
		t.Fatal(err)
	}
	cashID, err = store.CreateAccount(ctx, Account{
		AccountProviderID: providerID,
		Name:              "Checking",
		Currency:          currency.USD,
		Type:              CheckinAccountType,
	})
	if err != nil {
		t.Fatal(err)
	}

	categoryID, err = store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return
}

// sumLotQuantity returns the total quantity across all lots returned by ListLots.
func sumLotQuantity(t *testing.T, lots []Lot) float64 {
	t.Helper()
	total := 0.0
	for _, l := range lots {
		total += l.Quantity
	}
	return total
}

// TestRSU_Scenario1_DeleteGrantAfterVest verifies that deleting a grant
// that has already been partially vested is blocked to prevent orphaned
// vested lots in the investment account.
func TestRSU_Scenario1_DeleteGrantAfterVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario1"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100 shares at FMV $50
			grantID, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Get the lot ID for vesting
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60 shares at $75
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Delete the grant -- should be blocked because lots have been vested
			err = store.DeleteTransaction(ctx, grantID)
			if err == nil {
				t.Fatal("expected error when deleting grant with vested lots, got nil")
			}

			// Verify data is still consistent: unvested=40, investment=60
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 40 {
				t.Errorf("source lots after blocked delete: got %v, want 40", got)
			}

			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 60 {
				t.Errorf("target lots after blocked delete: got %v, want 60", got)
			}
		})
	}
}

// TestRSU_Scenario2_UpdateGrantAfterVest verifies that editing a grant's
// quantity below the already-vested amount is blocked.
func TestRSU_Scenario2_UpdateGrantAfterVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario2"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100 shares
			grantID, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60 shares
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Try to reduce grant to 50 shares -- should fail since 60 already vested
			newQty := 50.0
			err = store.UpdateStockGrant(ctx, StockGrantUpdate{Quantity: &newQty}, grantID)
			if err == nil {
				t.Fatal("expected error when reducing grant below vested amount, got nil")
			}

			// Verify data is still consistent
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 40 {
				t.Errorf("source lots after blocked update: got %v, want 40", got)
			}
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 60 {
				t.Errorf("target lots after blocked update: got %v, want 60", got)
			}
		})
	}
}

// TestRSU_Scenario3_DeleteVestThenGrant verifies the full cleanup:
// grant 100, vest all 100, delete vest, delete grant -> all lots gone.
func TestRSU_Scenario3_DeleteVestThenGrant(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario3"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			grantID, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 100",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 100}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Delete the vest
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}

			// Source lot should be back to 100
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source) after vest delete: %v", err)
			}
			if len(srcLots) != 1 || srcLots[0].Quantity != 100 {
				t.Fatalf("source lots after vest delete: got qty=%v, want 100", sumLotQuantity(t, srcLots))
			}

			// No target lots
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after vest delete: %v", err)
			}
			if len(tgtLots) != 0 {
				t.Errorf("expected 0 target lots, got %d", len(tgtLots))
			}

			// Now delete the grant
			if err := store.DeleteTransaction(ctx, grantID); err != nil {
				t.Fatalf("DeleteTransaction(grant): %v", err)
			}

			// No lots anywhere
			allSrcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source) after grant delete: %v", err)
			}
			if len(allSrcLots) != 0 {
				t.Errorf("expected 0 source lots after full cleanup, got %d", len(allSrcLots))
			}

			// Positions should be zero
			srcPositions, err := store.ListPositions(ctx, ListPositionsOpts{AccountID: unvestedID})
			if err != nil {
				t.Fatalf("ListPositions(source): %v", err)
			}
			for _, p := range srcPositions {
				if p.InstrumentID == instrumentID && p.Quantity != 0 {
					t.Errorf("source position qty: got %v, want 0", p.Quantity)
				}
			}
		})
	}
}

// TestRSU_Scenario4_DeleteGrantAfterVestAndSell verifies that deleting a grant
// after vest and sell is blocked because it would orphan both vested and sold lots.
func TestRSU_Scenario4_DeleteGrantAfterVestAndSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario4"))
			unvestedID, investmentID, cashID, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100 shares
			grantID, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60 shares
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Sell 30 shares
			_, err = store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 30",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: investmentID,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            30,
				TotalAmount:         3000,
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// Delete the grant -- should be blocked
			err = store.DeleteTransaction(ctx, grantID)
			if err == nil {
				t.Fatal("expected error when deleting grant with vested+sold lots, got nil")
			}

			// Verify data is still consistent
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 40 {
				t.Errorf("source lots: got %v, want 40", got)
			}

			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 30 {
				t.Errorf("target lots: got %v, want 30 (60 vested - 30 sold)", got)
			}
		})
	}
}

// TestRSU_DeleteVestWithOrphanedDisposal verifies that an orphaned lot disposal
// (one whose sell_trade_id references a trade that no longer exists) does not
// permanently block deletion of the vest. Such orphans can be left behind when a
// sell is not fully cascaded; the deletion guard must ignore them.
func TestRSU_DeleteVestWithOrphanedDisposal(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuOrphanDisposal"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100
			if _, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			}); err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}

			// Vest 60
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: srcLots[0].ID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Find the vest's target lot and attach an orphaned disposal whose
			// sell_trade_id points to a non-existent trade.
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil || len(tgtLots) == 0 {
				t.Fatalf("ListLots(target): %v (n=%d)", err, len(tgtLots))
			}
			if err := store.db.WithContext(ctx).Create(&dbLotDisposal{
				LotID:       tgtLots[0].ID,
				SellTradeID: 99999, // does not reference any existing trade
				Quantity:    10,
				Proceeds:    1000,
				RealizedGL:  250,
				Date:        getDate("2025-07-01"),
			}).Error; err != nil {
				t.Fatalf("create orphan disposal: %v", err)
			}

			// The orphan must not block deletion of the vest.
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}

			// Source lots restored to 100, target lots gone.
			srcLots, err = store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source) after vest delete: %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 100 {
				t.Errorf("source lots after vest delete: got %v, want 100", got)
			}
			tgtLots, err = store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after vest delete: %v", err)
			}
			if len(tgtLots) != 0 {
				t.Errorf("expected 0 target lots after vest delete, got %d", len(tgtLots))
			}
		})
	}
}

// TestRSU_DeleteVestWithDustDisposal verifies that a negligible (dust) disposal left
// on a vest's target lot — e.g. a ~1e-15 share allocation from floating-point
// accumulation during FIFO sell allocation — does not block deletion of the vest,
// even though its sell trade still exists.
func TestRSU_DeleteVestWithDustDisposal(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuDustDisposal"))
			unvestedID, investmentID, cashID, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			if _, err := store.CreateStockGrant(ctx, StockGrant{
				Description: "RSU Grant 100", Date: getDate("2025-01-01"),
				AccountID: unvestedID, InstrumentID: instrumentID, Quantity: 100, FairMarketValue: 50.0,
			}); err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}

			// Vest A → the lot we will try to delete.
			vestA, err := store.CreateStockVest(ctx, StockVest{
				Description: "Vest A 30", Date: getDate("2025-06-01"),
				SourceAccountID: unvestedID, TargetAccountID: investmentID, InstrumentID: instrumentID,
				VestingPrice: 75.0, CategoryID: categoryID,
				LotSelections: []LotSelection{{LotID: srcLots[0].ID, Quantity: 30}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest A: %v", err)
			}
			lotsAfterA, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil || len(lotsAfterA) != 1 {
				t.Fatalf("ListLots after vest A: %v (n=%d)", err, len(lotsAfterA))
			}
			lotA := lotsAfterA[0].ID

			// Vest B → a separate lot, the one an actual sell will consume.
			if _, err := store.CreateStockVest(ctx, StockVest{
				Description: "Vest B 30", Date: getDate("2025-06-15"),
				SourceAccountID: unvestedID, TargetAccountID: investmentID, InstrumentID: instrumentID,
				VestingPrice: 80.0, CategoryID: categoryID,
				LotSelections: []LotSelection{{LotID: srcLots[0].ID, Quantity: 30}},
			}); err != nil {
				t.Fatalf("CreateStockVest B: %v", err)
			}
			var lotB uint
			lotsAfterB, _ := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			for _, l := range lotsAfterB {
				if l.ID != lotA {
					lotB = l.ID
				}
			}

			// A real, still-existing sell that consumes lot B (not lot A).
			sellID, err := store.CreateStockSell(ctx, StockSell{
				Description: "Sell 30", Date: getDate("2025-07-01"),
				InvestmentAccountID: investmentID, CashAccountID: cashID, InstrumentID: instrumentID,
				Quantity: 30, TotalAmount: 3000,
				LotSelections: []LotSelection{{LotID: lotB, Quantity: 30}},
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			var sellTrade dbTrade
			if err := store.db.WithContext(ctx).Where("transaction_id = ? AND trade_type = ?", sellID, SellTrade).First(&sellTrade).Error; err != nil {
				t.Fatalf("find sell trade: %v", err)
			}

			// Inject a dust disposal on lot A referencing the live sell trade — the
			// kind of residual FIFO allocation that currently blocks vest deletion.
			if err := store.db.WithContext(ctx).Create(&dbLotDisposal{
				LotID:       lotA,
				SellTradeID: sellTrade.ID,
				Quantity:    7.105427357601002e-15,
				Date:        getDate("2025-07-01"),
			}).Error; err != nil {
				t.Fatalf("create dust disposal: %v", err)
			}

			// The dust disposal must not block deletion of vest A, even though the
			// sell trade it references still exists.
			if err := store.DeleteTransaction(ctx, vestA); err != nil {
				t.Fatalf("DeleteTransaction(vest A): %v", err)
			}
		})
	}
}

// TestRSU_Scenario5_DeleteSellThenVest verifies the full restoration chain:
// grant 100, vest 60, sell 30, delete sell, delete vest -> source lot = 100.
func TestRSU_Scenario5_DeleteSellThenVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario5"))
			unvestedID, investmentID, cashID, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Sell 30
			sellID, err := store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 30",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: investmentID,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            30,
				TotalAmount:         3000,
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// Delete the sell
			if err := store.DeleteTransaction(ctx, sellID); err != nil {
				t.Fatalf("DeleteTransaction(sell): %v", err)
			}

			// After sell delete: target lots should be back to 60
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after sell delete: %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 60 {
				t.Errorf("target lots after sell delete: got %v, want 60", got)
			}

			// Delete the vest
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}

			// After vest delete: source should be 100, no target lots
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source) after vest delete: %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 100 {
				t.Errorf("source lots after vest delete: got %v, want 100", got)
			}

			tgtLots, err = store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after vest delete: %v", err)
			}
			if len(tgtLots) != 0 {
				t.Errorf("expected 0 target lots after vest delete, got %d (qty=%v)", len(tgtLots), sumLotQuantity(t, tgtLots))
			}

			// Source position should be 100
			srcPos, err := store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition(source): %v", err)
			}
			if srcPos.Quantity != 100 {
				t.Errorf("source position: got %v, want 100", srcPos.Quantity)
			}
		})
	}
}

// TestRSU_Scenario7_MultiGrantVest verifies that vesting from multiple grants
// handles lot selection correctly.
func TestRSU_Scenario7_MultiGrantVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario7"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant A: 50 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant A",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        50,
				FairMarketValue: 40.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant A: %v", err)
			}

			// Grant B: 50 shares
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant B",
				Date:            getDate("2025-02-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        50,
				FairMarketValue: 45.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant B: %v", err)
			}

			// Get lot IDs
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			if len(lots) != 2 {
				t.Fatalf("expected 2 lots, got %d", len(lots))
			}
			// lots are ordered by open_date ASC
			lotAID := lots[0].ID
			lotBID := lots[1].ID

			// Vest 70 shares from both grants: 50 from A, 20 from B
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 70",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections: []LotSelection{
					{LotID: lotAID, Quantity: 50},
					{LotID: lotBID, Quantity: 20},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Verify source: Grant A lot should be closed (0), Grant B lot should have 30
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			totalSrc := sumLotQuantity(t, srcLots)
			if totalSrc != 30 {
				t.Errorf("source lots total: got %v, want 30", totalSrc)
			}

			// Verify target: should have 70 shares at $75/share
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			totalTgt := sumLotQuantity(t, tgtLots)
			if totalTgt != 70 {
				t.Errorf("target lots total: got %v, want 70", totalTgt)
			}
			// All target lots should have CostPerShare = 75
			for _, l := range tgtLots {
				if l.CostPerShare != 75.0 {
					t.Errorf("target lot %d CostPerShare: got %v, want 75", l.ID, l.CostPerShare)
				}
			}

			// Verify positions
			srcPos, err := store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition(source): %v", err)
			}
			if srcPos.Quantity != 30 {
				t.Errorf("source position: got %v, want 30", srcPos.Quantity)
			}
			tgtPos, err := store.GetPosition(ctx, investmentID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition(target): %v", err)
			}
			if tgtPos.Quantity != 70 {
				t.Errorf("target position: got %v, want 70", tgtPos.Quantity)
			}
		})
	}
}

// TestRSU_Scenario8_DeleteVestFromMultiGrant verifies that deleting a vest
// that drew from multiple grants correctly restores BOTH source grants.
func TestRSU_Scenario8_DeleteVestFromMultiGrant(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario8"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant A: 50 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant A",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        50,
				FairMarketValue: 40.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant A: %v", err)
			}

			// Grant B: 50 shares
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant B",
				Date:            getDate("2025-02-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        50,
				FairMarketValue: 45.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant B: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotAID := lots[0].ID
			lotBID := lots[1].ID

			// Vest 70 from both
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 70",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections: []LotSelection{
					{LotID: lotAID, Quantity: 50},
					{LotID: lotBID, Quantity: 20},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Delete the vest
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}

			// Source: both lots should be fully restored
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source) after delete: %v", err)
			}
			// Sort by open_date to get A first
			sort.Slice(srcLots, func(i, j int) bool { return srcLots[i].OpenDate.Before(srcLots[j].OpenDate) })

			if len(srcLots) < 2 {
				t.Fatalf("expected at least 2 source lots, got %d", len(srcLots))
			}

			// Grant A lot should be 50
			if srcLots[0].Quantity != 50 {
				t.Errorf("Grant A lot after delete: got %v, want 50", srcLots[0].Quantity)
			}
			if srcLots[0].Status != LotOpen {
				t.Errorf("Grant A lot status: got %v, want Open", srcLots[0].Status)
			}

			// Grant B lot should be 50
			if srcLots[1].Quantity != 50 {
				t.Errorf("Grant B lot after delete: got %v, want 50", srcLots[1].Quantity)
			}
			if srcLots[1].Status != LotOpen {
				t.Errorf("Grant B lot status: got %v, want Open", srcLots[1].Status)
			}

			// No target lots
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target) after delete: %v", err)
			}
			if len(tgtLots) != 0 {
				t.Errorf("expected 0 target lots, got %d", len(tgtLots))
			}
		})
	}
}

// TestRSU_Scenario10_DeleteVestAfterSell verifies that deleting a vest
// when some vested shares have been sold is blocked.
func TestRSU_Scenario10_DeleteVestAfterSell(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario10"))
			unvestedID, investmentID, cashID, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Sell 30
			_, err = store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 30",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: investmentID,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            30,
				TotalAmount:         3000,
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// Delete the vest -- should be blocked because some vested shares were sold
			err = store.DeleteTransaction(ctx, vestID)
			if err == nil {
				t.Fatal("expected error when deleting vest with sold shares, got nil")
			}

			// Verify data is still consistent: source=40, target=30 (60-30 sold)
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 40 {
				t.Errorf("source lots: got %v, want 40", got)
			}

			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 30 {
				t.Errorf("target lots: got %v, want 30", got)
			}
		})
	}
}

// TestRSU_Scenario11_UpdateVestPrice verifies that updating the vesting price
// also updates the income entry amount.
func TestRSU_Scenario11_UpdateVestPrice(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario11"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60 at $75 => income = 60 * 75 = $4500
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Verify income entry before update
			var entriesBefore []dbEntry
			if err := store.db.Where("transaction_id = ? AND entry_type = ?", vestID, stockVestIncomeEntry).Find(&entriesBefore).Error; err != nil {
				t.Fatalf("query entries: %v", err)
			}
			if len(entriesBefore) != 1 {
				t.Fatalf("expected 1 income entry, got %d", len(entriesBefore))
			}
			if entriesBefore[0].Amount != 4500 {
				t.Errorf("income entry before update: got %v, want 4500", entriesBefore[0].Amount)
			}

			// Update vesting price to $80 => income should be 60 * 80 = $4800
			newPrice := 80.0
			if err := store.UpdateStockVest(ctx, StockVestUpdate{VestingPrice: &newPrice}, vestID); err != nil {
				t.Fatalf("UpdateStockVest: %v", err)
			}

			// Verify income entry after update
			var entriesAfter []dbEntry
			if err := store.db.Where("transaction_id = ? AND entry_type = ?", vestID, stockVestIncomeEntry).Find(&entriesAfter).Error; err != nil {
				t.Fatalf("query entries after update: %v", err)
			}
			if len(entriesAfter) != 1 {
				t.Fatalf("expected 1 income entry after update, got %d", len(entriesAfter))
			}
			if entriesAfter[0].Amount != 4800 {
				t.Errorf("income entry after update: got %v, want 4800", entriesAfter[0].Amount)
			}

			// Verify target lot cost per share updated
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if len(tgtLots) != 1 {
				t.Fatalf("expected 1 target lot, got %d", len(tgtLots))
			}
			if tgtLots[0].CostPerShare != 80 {
				t.Errorf("target lot CostPerShare: got %v, want 80", tgtLots[0].CostPerShare)
			}
		})
	}
}

// TestRSU_Scenario12_DeleteVestCleansIncomeEntry verifies that deleting a vest
// also removes the income entry.
func TestRSU_Scenario12_DeleteVestCleansIncomeEntry(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario12"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Delete the vest
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}

			// Verify no income entries remain for this transaction
			var entries []dbEntry
			if err := store.db.Where("transaction_id = ?", vestID).Find(&entries).Error; err != nil {
				t.Fatalf("query entries: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("expected 0 entries after vest delete, got %d", len(entries))
			}

			// Verify the transaction itself is deleted
			_, err = store.GetTransaction(ctx, vestID)
			if err == nil {
				t.Error("expected transaction not found, got nil error")
			}
		})
	}
}

// TestRSU_Scenario13_TwoVestsFromSameGrant verifies that two sequential vests
// from the same grant lot correctly see the reduced quantity.
func TestRSU_Scenario13_TwoVestsFromSameGrant(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuScenario13"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 30 shares at $70
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 30",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    70.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 30}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest(1): %v", err)
			}

			// Vest 40 more shares at $80 (from same lot, now has 70 remaining)
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 40",
				Date:            getDate("2025-09-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    80.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 40}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest(2): %v", err)
			}

			// Source should have 30 remaining (100 - 30 - 40)
			srcLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(source): %v", err)
			}
			if got := sumLotQuantity(t, srcLots); got != 30 {
				t.Errorf("source lots: got %v, want 30", got)
			}

			// Target should have 70 total (30 + 40) in 2 lots
			tgtLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots(target): %v", err)
			}
			if got := sumLotQuantity(t, tgtLots); got != 70 {
				t.Errorf("target lots: got %v, want 70", got)
			}
			if len(tgtLots) != 2 {
				t.Errorf("expected 2 target lots (one per vest), got %d", len(tgtLots))
			}

			// Verify different cost bases
			sort.Slice(tgtLots, func(i, j int) bool { return tgtLots[i].Quantity < tgtLots[j].Quantity })
			if tgtLots[0].CostPerShare != 70.0 || tgtLots[0].Quantity != 30 {
				t.Errorf("first vest lot: CostPerShare=%v Qty=%v, want 70/30", tgtLots[0].CostPerShare, tgtLots[0].Quantity)
			}
			if tgtLots[1].CostPerShare != 80.0 || tgtLots[1].Quantity != 40 {
				t.Errorf("second vest lot: CostPerShare=%v Qty=%v, want 80/40", tgtLots[1].CostPerShare, tgtLots[1].Quantity)
			}

			// Trying to vest 40 more should fail (only 30 remaining)
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest too many",
				Date:            getDate("2025-12-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    90.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 40}},
			})
			if err == nil {
				t.Fatal("expected error when vesting more than available, got nil")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Second pass RSU tests (TestRSU2_*)
// ---------------------------------------------------------------------------

// TestRSU2_DeleteStockTransferRestoresSourceLots verifies that deleting a
// StockTransfer restores the consumed source lots (bug: previously source
// lots were never restored on transfer deletion).
func TestRSU2_DeleteStockTransferRestoresSourceLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2DeleteTransfer"))

			// Create two investment accounts for transfer.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
			if err != nil {
				t.Fatal(err)
			}
			invA, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment A", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			invB, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment B", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			instrumentID := mktStore.addInstrument("RSU", currency.USD)

			// Grant 100 shares into investment A
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       invA,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Transfer 60 from invA to invB
			transferID, err := store.CreateStockTransfer(ctx, StockTransfer{
				Description:     "Transfer 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: invA,
				TargetAccountID: invB,
				InstrumentID:    instrumentID,
				Quantity:        60,
			})
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Verify: invA=40, invB=60
			srcLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: invA, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 40 {
				t.Fatalf("before delete: source lots = %v, want 40", got)
			}
			tgtLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: invB, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, tgtLots); got != 60 {
				t.Fatalf("before delete: target lots = %v, want 60", got)
			}

			// Delete the transfer
			if err := store.DeleteTransaction(ctx, transferID); err != nil {
				t.Fatalf("DeleteTransaction(transfer): %v", err)
			}

			// Source should be back to 100
			srcLots, _ = store.ListLots(ctx, ListLotsOpts{AccountID: invA, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 100 {
				t.Errorf("after delete: source lots = %v, want 100", got)
			}

			// Target should be 0
			tgtLots, _ = store.ListLots(ctx, ListLotsOpts{AccountID: invB, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, tgtLots); got != 0 {
				t.Errorf("after delete: target lots = %v, want 0", got)
			}

			// Positions should match lots
			srcPos, _ := store.GetPosition(ctx, invA, instrumentID)
			if srcPos.Quantity != 100 {
				t.Errorf("after delete: source position = %v, want 100", srcPos.Quantity)
			}
		})
	}
}

// TestRSU2_UpdateStockTransferRestoresSourceLots verifies that updating a
// StockTransfer (e.g. changing quantity) correctly restores source lots
// and reapplies the transfer.
func TestRSU2_UpdateStockTransferRestoresSourceLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2UpdateTransfer"))

			// Create two investment accounts for transfer.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
			if err != nil {
				t.Fatal(err)
			}
			invA, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment A", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			invB, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment B", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			instrumentID := mktStore.addInstrument("RSU", currency.USD)

			// Grant 100 into investment A
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       invA,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Transfer 60 from invA to invB
			transferID, err := store.CreateStockTransfer(ctx, StockTransfer{
				Description:     "Transfer 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: invA,
				TargetAccountID: invB,
				InstrumentID:    instrumentID,
				Quantity:        60,
			})
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Update transfer quantity from 60 to 30
			newQty := 30.0
			err = store.UpdateStockTransfer(ctx, StockTransferUpdate{Quantity: &newQty}, transferID)
			if err != nil {
				t.Fatalf("UpdateStockTransfer: %v", err)
			}

			// Source should be 70 (100-30), target should be 30
			srcLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: invA, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 70 {
				t.Errorf("after update: source lots = %v, want 70", got)
			}
			tgtLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: invB, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, tgtLots); got != 30 {
				t.Errorf("after update: target lots = %v, want 30", got)
			}
		})
	}
}

// TestRSU2_VestCategoryMustBeIncome verifies that creating a vest with an
// expense category is rejected.
func TestRSU2_VestCategoryMustBeIncome(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2VestCategory"))
			unvestedID, investmentID, _, instrumentID, _ := rsuTestSetup(ctx, t, store, mktStore)

			// Create an expense category
			expenseCatID, err := store.CreateCategory(ctx, CategoryData{Name: "Expense Cat", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// Grant 100
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			lotID := lots[0].ID

			// Try to vest with expense category - should fail
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 50",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      expenseCatID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 50}},
			})
			if err == nil {
				t.Fatal("expected error when vesting with expense category, got nil")
			}
			if !strings.Contains(err.Error(), "income category") {
				t.Errorf("expected income category error, got: %v", err)
			}
		})
	}
}

// TestRSU2_DeleteVestBlockedWhenSharesTransferred verifies that deleting
// a vest is blocked when vested shares have been moved by a downstream
// StockTransfer (not just sells).
func TestRSU2_DeleteVestBlockedWhenSharesTransferred(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2VestTransferGuard"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Create a second investment account
			providerID, _ := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker2"})
			investmentID2, err := store.CreateAccount(ctx, Account{
				AccountProviderID: providerID,
				Name:              "Second Investment",
				Currency:          currency.USD,
				Type:              InvestmentAccountType,
			})
			if err != nil {
				t.Fatalf("CreateAccount: %v", err)
			}

			// Grant 100
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			lotID := lots[0].ID

			// Vest 50 to investment
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 50",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 50}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Transfer 25 from investment to investmentID2
			_, err = store.CreateStockTransfer(ctx, StockTransfer{
				Description:     "Transfer 25",
				Date:            getDate("2025-07-01"),
				SourceAccountID: investmentID,
				TargetAccountID: investmentID2,
				InstrumentID:    instrumentID,
				Quantity:        25,
			})
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Try to delete the vest - should be blocked because shares were transferred
			err = store.DeleteTransaction(ctx, vestID)
			if err == nil {
				t.Fatal("expected error when deleting vest with transferred shares, got nil")
			}
			if !strings.Contains(err.Error(), "downstream") {
				t.Errorf("expected downstream error, got: %v", err)
			}

			// Verify data is still consistent
			srcLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 50 {
				t.Errorf("source lots = %v, want 50", got)
			}
		})
	}
}

// TestRSU2_DeleteTransferBlockedWhenSharesSold verifies that deleting a
// StockTransfer is blocked when transferred lots have been sold.
func TestRSU2_DeleteTransferBlockedWhenSharesSold(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2TransferSellGuard"))

			// Create two investment accounts + cash account for sells.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker"})
			if err != nil {
				t.Fatal(err)
			}
			invA, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment A", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			invB, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Investment B", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			cashID, err := store.CreateAccount(ctx, Account{AccountProviderID: providerID, Name: "Checking", Currency: currency.USD, Type: CheckinAccountType})
			if err != nil {
				t.Fatal(err)
			}
			instrumentID := mktStore.addInstrument("RSU", currency.USD)

			// Grant 100 into investment A
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       invA,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Transfer 60 from invA to invB
			transferID, err := store.CreateStockTransfer(ctx, StockTransfer{
				Description:     "Transfer 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: invA,
				TargetAccountID: invB,
				InstrumentID:    instrumentID,
				Quantity:        60,
			})
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Sell 20 from invB
			_, err = store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 20",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: invB,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            20,
				TotalAmount:         2000,
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}

			// Try to delete the transfer - should be blocked because shares were sold
			err = store.DeleteTransaction(ctx, transferID)
			if err == nil {
				t.Fatal("expected error when deleting transfer with sold shares, got nil")
			}
		})
	}
}

// TestRSU2_VestLotInstrumentMismatch verifies that vestLots rejects lots
// whose instrument doesn't match the vest instrument.
func TestRSU2_VestLotInstrumentMismatch(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2LotInstrument"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Create a second instrument
			instrumentID2 := mktStore.addInstrument("OTHER", currency.USD)

			// Grant 100 of instrument 1
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant Inst1",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant(inst1): %v", err)
			}

			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			lotIDInst1 := lots[0].ID

			// Try to vest using instrument 2 but selecting lots from instrument 1
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Cross-instrument vest",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID2,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotIDInst1, Quantity: 50}},
			})
			if err == nil {
				t.Fatal("expected error when vesting with mismatched instrument, got nil")
			}
			if !strings.Contains(err.Error(), "instrument") {
				t.Errorf("expected instrument mismatch error, got: %v", err)
			}
		})
	}
}

// TestRSU2_TwoVestsDeleteFirstRestoresCorrectly verifies that when two
// vests come from the same grant, deleting the first one restores exactly
// the right number of shares (scenario 15).
func TestRSU2_TwoVestsDeleteFirstRestoresCorrectly(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2TwoVestsDelete"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Grant 100
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			lotID := lots[0].ID

			// Vest A: 30 shares
			vestA, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest A 30",
				Date:            getDate("2025-03-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    60.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 30}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest A: %v", err)
			}

			// Vest B: 40 shares
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest B 40",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 40}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest B: %v", err)
			}

			// Verify: source=30, target=70
			srcLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 30 {
				t.Fatalf("after both vests: source = %v, want 30", got)
			}

			// Delete vest A
			if err := store.DeleteTransaction(ctx, vestA); err != nil {
				t.Fatalf("DeleteTransaction(vestA): %v", err)
			}

			// Source should be 60 (30 restored from vest A, 40 still vested by B)
			srcLots, _ = store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 60 {
				t.Errorf("after delete vest A: source = %v, want 60", got)
			}
			// Target should be 40 (only vest B remains)
			tgtLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, tgtLots); got != 40 {
				t.Errorf("after delete vest A: target = %v, want 40", got)
			}
		})
	}
}

// TestRSU2_GrantTransferVestDelete verifies the complex sequence:
// Grant 100 to unvested, Vest 50 to investment A, Transfer 30 from A to B, delete transfer.
// Transfer deletion should succeed because the transferred lots haven't been sold.
func TestRSU2_GrantTransferVestDelete(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2GrantTransferVest"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Create a second investment account for the transfer target.
			providerID, err := store.CreateAccountProvider(ctx, AccountProvider{Name: "Broker2"})
			if err != nil {
				t.Fatal(err)
			}
			investmentB, err := store.CreateAccount(ctx, Account{
				AccountProviderID: providerID,
				Name:              "Investment B",
				Currency:          currency.USD,
				Type:              InvestmentAccountType,
			})
			if err != nil {
				t.Fatal(err)
			}

			// Grant 100 to unvested
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// Vest 50 from unvested to investment A
			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if len(lots) == 0 || sumLotQuantity(t, lots) != 100 {
				t.Fatalf("expected 100 unvested shares, got %v", sumLotQuantity(t, lots))
			}
			lotID := lots[0].ID

			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 50",
				Date:            getDate("2025-03-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 50}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Transfer 30 from investment A to investment B
			transferID, err := store.CreateStockTransfer(ctx, StockTransfer{
				Description:     "Transfer 30",
				Date:            getDate("2025-06-01"),
				SourceAccountID: investmentID,
				TargetAccountID: investmentB,
				InstrumentID:    instrumentID,
				Quantity:        30,
			})
			if err != nil {
				t.Fatalf("CreateStockTransfer: %v", err)
			}

			// Try to delete the transfer - it should succeed because the
			// transferred lots haven't been sold or further transferred
			err = store.DeleteTransaction(ctx, transferID)
			if err != nil {
				t.Fatalf("DeleteTransaction(transfer): expected success, got %v", err)
			}

			// After deleting transfer: unvested=50, investmentA=50, investmentB=0
			srcLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, srcLots); got != 50 {
				t.Errorf("unvested = %v, want 50", got)
			}
			invALots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: investmentID, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, invALots); got != 50 {
				t.Errorf("investmentA = %v, want 50", got)
			}
			invBLots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: investmentB, InstrumentID: instrumentID})
			if got := sumLotQuantity(t, invBLots); got != 0 {
				t.Errorf("investmentB = %v, want 0", got)
			}
		})
	}
}

// TestRSU2_UpdateVestCategoryValidation verifies that updating a vest
// to an expense category is rejected.
func TestRSU2_UpdateVestCategoryValidation(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsu2UpdateVestCat"))
			unvestedID, investmentID, _, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Create an expense category
			expenseCatID, err := store.CreateCategory(ctx, CategoryData{Name: "Expense Cat", Type: ExpenseCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// Grant 100
			_, err = store.CreateStockGrant(ctx, StockGrant{
				Description:     "Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			lots, _ := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			lotID := lots[0].ID

			// Create vest with valid income category
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 50",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 50}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// Try to update vest to expense category - should fail
			err = store.UpdateStockVest(ctx, StockVestUpdate{CategoryID: &expenseCatID}, vestID)
			if err == nil {
				t.Fatal("expected error when updating vest to expense category, got nil")
			}
			if !strings.Contains(err.Error(), "income category") {
				t.Errorf("expected income category error, got: %v", err)
			}
		})
	}
}

// TestRSU_PositionConsistency verifies that after create/delete/update sequences,
// dbPosition always matches the sum of open/partial lots.
func TestRSU_PositionConsistency(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("rsuPositionConsistency"))
			unvestedID, investmentID, cashID, instrumentID, categoryID := rsuTestSetup(ctx, t, store, mktStore)

			// Helper to check position matches lots
			checkConsistency := func(label string) {
				t.Helper()
				for _, accID := range []uint{unvestedID, investmentID} {
					lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: accID, InstrumentID: instrumentID})
					if err != nil {
						t.Fatalf("%s: ListLots(%d): %v", label, accID, err)
					}
					lotQty := 0.0
					lotCost := 0.0
					for _, l := range lots {
						if l.Status != LotClosed {
							lotQty += l.Quantity
							lotCost += l.CostBasis
						}
					}
					pos, err := store.GetPosition(ctx, accID, instrumentID)
					if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
						t.Fatalf("%s: GetPosition(%d): %v", label, accID, err)
					}
					if math.Abs(pos.Quantity-lotQty) > 0.001 {
						t.Errorf("%s: account %d position.Quantity=%v != lots sum=%v", label, accID, pos.Quantity, lotQty)
					}
					if math.Abs(pos.CostBasis-roundMoney(lotCost)) > 0.01 {
						t.Errorf("%s: account %d position.CostBasis=%v != lots sum=%v", label, accID, pos.CostBasis, roundMoney(lotCost))
					}
				}
			}

			// Grant 100
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100",
				Date:            getDate("2025-01-01"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}
			checkConsistency("after grant")

			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// Vest 60
			vestID, err := store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60",
				Date:            getDate("2025-06-01"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections:   []LotSelection{{LotID: lotID, Quantity: 60}},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}
			checkConsistency("after vest")

			// Sell 30
			sellID, err := store.CreateStockSell(ctx, StockSell{
				Description:         "Sell 30",
				Date:                getDate("2025-07-01"),
				InvestmentAccountID: investmentID,
				CashAccountID:       cashID,
				InstrumentID:        instrumentID,
				Quantity:            30,
				TotalAmount:         3000,
			})
			if err != nil {
				t.Fatalf("CreateStockSell: %v", err)
			}
			checkConsistency("after sell")

			// Delete sell
			if err := store.DeleteTransaction(ctx, sellID); err != nil {
				t.Fatalf("DeleteTransaction(sell): %v", err)
			}
			checkConsistency("after delete sell")

			// Delete vest
			if err := store.DeleteTransaction(ctx, vestID); err != nil {
				t.Fatalf("DeleteTransaction(vest): %v", err)
			}
			checkConsistency("after delete vest")
		})
	}
}

// ---------------------------------------------------------------------------
// Stock Forfeit Tests
// ---------------------------------------------------------------------------

// setupCreateStockForfeit creates a grant and forfeits 40 shares, returning the forfeit ID and lot ID.
func setupCreateStockForfeit(ctx context.Context, t *testing.T, store *Store, unvestedID, instrumentID uint) (forfeitID uint, lotID uint) {
	t.Helper()
	_, err := store.CreateStockGrant(ctx, StockGrant{
		Description:     "RSU Grant 100 shares",
		Date:            getDate("2025-01-15"),
		AccountID:       unvestedID,
		InstrumentID:    instrumentID,
		Quantity:        100,
		FairMarketValue: 50.0,
	})
	if err != nil {
		t.Fatalf("CreateStockGrant: %v", err)
	}

	lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots: %v", err)
	}
	if len(lots) != 1 {
		t.Fatalf("expected 1 lot in unvested account, got %d", len(lots))
	}
	lotID = lots[0].ID

	forfeitID, err = store.CreateStockForfeit(ctx, StockForfeit{
		Description:   "Forfeit 40 shares",
		Date:          getDate("2025-06-15"),
		AccountID:     unvestedID,
		InstrumentID:  instrumentID,
		LotSelections: []LotSelection{{LotID: lotID, Quantity: 40}},
	})
	if err != nil {
		t.Fatalf("CreateStockForfeit: %v", err)
	}
	if forfeitID == 0 {
		t.Fatal("expected non-zero transaction id")
	}
	return forfeitID, lotID
}

func verifyStockForfeitGetTransaction(ctx context.Context, t *testing.T, store *Store, forfeitID, unvestedID, instrumentID, lotID uint) {
	t.Helper()
	got, err := store.GetTransaction(ctx, forfeitID)
	if err != nil {
		t.Fatalf("GetTransaction: %v", err)
	}
	gotForfeit, ok := got.(StockForfeit)
	if !ok {
		t.Fatalf("expected StockForfeit, got %T", got)
	}
	if gotForfeit.AccountID != unvestedID {
		t.Errorf("AccountID: got %d, want %d", gotForfeit.AccountID, unvestedID)
	}
	if gotForfeit.InstrumentID != instrumentID {
		t.Errorf("InstrumentID: got %d, want %d", gotForfeit.InstrumentID, instrumentID)
	}
	if gotForfeit.Quantity != 40 {
		t.Errorf("Quantity: got %v, want 40", gotForfeit.Quantity)
	}
	if gotForfeit.Description != "Forfeit 40 shares" {
		t.Errorf("Description: got %q, want %q", gotForfeit.Description, "Forfeit 40 shares")
	}
	if len(gotForfeit.LotSelections) != 1 {
		t.Fatalf("LotSelections: got %d, want 1", len(gotForfeit.LotSelections))
	}
	if gotForfeit.LotSelections[0].LotID != lotID || gotForfeit.LotSelections[0].Quantity != 40 {
		t.Errorf("LotSelections[0]: got {%d, %v}, want {%d, 40}", gotForfeit.LotSelections[0].LotID, gotForfeit.LotSelections[0].Quantity, lotID)
	}
}

func verifyStockForfeitLotsAndPosition(ctx context.Context, t *testing.T, store *Store, unvestedID, instrumentID uint) {
	t.Helper()
	sourceLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
	if err != nil {
		t.Fatalf("ListLots: %v", err)
	}
	totalRemaining := 0.0
	for _, l := range sourceLots {
		totalRemaining += l.Quantity
	}
	if totalRemaining != 60 {
		t.Errorf("remaining quantity: got %v, want 60", totalRemaining)
	}
	pos, err := store.GetPosition(ctx, unvestedID, instrumentID)
	if err != nil {
		t.Fatalf("GetPosition: %v", err)
	}
	if pos.Quantity != 60 {
		t.Errorf("position quantity: got %v, want 60", pos.Quantity)
	}
}

func verifyStockForfeitListTransactions(ctx context.Context, t *testing.T, store *Store, forfeitID, unvestedID, instrumentID uint) {
	t.Helper()
	list, count, err := store.ListTransactions(ctx, ListOpts{
		StartDate: getDate("2025-06-01"),
		EndDate:   getDate("2025-06-30"),
		Types:     []TxType{StockForfeitTransaction},
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("ListTransactions: %v", err)
	}
	if count != 1 {
		t.Fatalf("ListTransactions count: got %d, want 1", count)
	}
	if len(list) != 1 {
		t.Fatalf("ListTransactions len: got %d, want 1", len(list))
	}
	listedForfeit, ok := list[0].(StockForfeit)
	if !ok {
		t.Fatalf("expected StockForfeit from ListTransactions, got %T", list[0])
	}
	if listedForfeit.ID != forfeitID {
		t.Errorf("ListTransactions Id: got %d, want %d", listedForfeit.ID, forfeitID)
	}
	if listedForfeit.AccountID != unvestedID {
		t.Errorf("ListTransactions AccountID: got %d, want %d", listedForfeit.AccountID, unvestedID)
	}
	if listedForfeit.InstrumentID != instrumentID {
		t.Errorf("ListTransactions InstrumentID: got %d, want %d", listedForfeit.InstrumentID, instrumentID)
	}
	if listedForfeit.Quantity != 40 {
		t.Errorf("ListTransactions Quantity: got %v, want 40", listedForfeit.Quantity)
	}
}

func TestStore_CreateStockForfeit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeCreateStockForfeit"))
			unvestedID, _, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			forfeitID, lotID := setupCreateStockForfeit(ctx, t, store, unvestedID, instrumentID)

			t.Run("verify GetTransaction", func(t *testing.T) {
				verifyStockForfeitGetTransaction(ctx, t, store, forfeitID, unvestedID, instrumentID, lotID)
			})
			t.Run("verify lots and position", func(t *testing.T) {
				verifyStockForfeitLotsAndPosition(ctx, t, store, unvestedID, instrumentID)
			})
			t.Run("verify ListTransactions", func(t *testing.T) {
				verifyStockForfeitListTransactions(ctx, t, store, forfeitID, unvestedID, instrumentID)
			})
		})
	}
}

func TestStore_CreateStockForfeit_PartialVest(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeForfeitPartialVest"))
			unvestedID, investmentID, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// 1. Grant 100 shares at FMV $50
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// 2. Get lot ID
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// 3. Create income category
			categoryID, err := store.CreateCategory(ctx, CategoryData{Name: "RSU Income", Type: IncomeCategory}, 0)
			if err != nil {
				t.Fatalf("CreateCategory: %v", err)
			}

			// 4. Vest 60 shares at $75
			_, err = store.CreateStockVest(ctx, StockVest{
				Description:     "Vest 60 shares",
				Date:            getDate("2025-03-15"),
				SourceAccountID: unvestedID,
				TargetAccountID: investmentID,
				InstrumentID:    instrumentID,
				VestingPrice:    75.0,
				CategoryID:      categoryID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 60},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockVest: %v", err)
			}

			// 5. Verify 40 shares remaining in unvested
			unvestedLots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots (unvested): %v", err)
			}
			unvestedQty := 0.0
			for _, l := range unvestedLots {
				unvestedQty += l.Quantity
			}
			if unvestedQty != 40 {
				t.Fatalf("unvested quantity after vest: got %v, want 40", unvestedQty)
			}

			// 6. Forfeit remaining 40 shares
			_, err = store.CreateStockForfeit(ctx, StockForfeit{
				Description:  "Forfeit remaining",
				Date:         getDate("2025-06-15"),
				AccountID:    unvestedID,
				InstrumentID: instrumentID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 40},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockForfeit: %v", err)
			}

			// 7. Verify 0 shares in unvested
			unvestedPos, err := store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				// Position with 0 shares may not exist
				unvestedPos = Position{Quantity: 0}
			}
			if unvestedPos.Quantity != 0 {
				t.Errorf("unvested position after forfeit: got %v, want 0", unvestedPos.Quantity)
			}

			// 8. Verify 60 shares still in investment (vest was not affected)
			investmentPos, err := store.GetPosition(ctx, investmentID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition (investment): %v", err)
			}
			if investmentPos.Quantity != 60 {
				t.Errorf("investment position: got %v, want 60", investmentPos.Quantity)
			}
		})
	}
}

func TestDeleteStockForfeit_RestoresLots(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeDeleteStockForfeit"))
			unvestedID, _, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// 1. Grant 100 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// 2. Get lot ID
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// 3. Forfeit 40 shares
			forfeitID, err := store.CreateStockForfeit(ctx, StockForfeit{
				Description:  "Forfeit 40 shares",
				Date:         getDate("2025-06-15"),
				AccountID:    unvestedID,
				InstrumentID: instrumentID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 40},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockForfeit: %v", err)
			}

			// 4. Verify 60 shares remaining
			pos, err := store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition: %v", err)
			}
			if pos.Quantity != 60 {
				t.Errorf("position after forfeit: got %v, want 60", pos.Quantity)
			}

			// 5. Delete the forfeit
			err = store.DeleteTransaction(ctx, forfeitID)
			if err != nil {
				t.Fatalf("DeleteTransaction: %v", err)
			}

			// 6. Verify 100 shares restored
			pos, err = store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition after delete: %v", err)
			}
			if pos.Quantity != 100 {
				t.Errorf("position after delete: got %v, want 100", pos.Quantity)
			}

			// 7. Verify lot is fully restored
			lotsAfter, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots after delete: %v", err)
			}
			if len(lotsAfter) != 1 {
				t.Fatalf("expected 1 lot, got %d", len(lotsAfter))
			}
			if lotsAfter[0].Quantity != 100 {
				t.Errorf("lot quantity after delete: got %v, want 100", lotsAfter[0].Quantity)
			}
			if lotsAfter[0].Status != LotOpen {
				t.Errorf("lot status after delete: got %v, want LotOpen", lotsAfter[0].Status)
			}
		})
	}
}

func TestStore_UpdateStockForfeit(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			ctx := t.Context()
			store, mktStore := newAccountingStoreWithMarketData(t, db.ConnDbName("storeUpdateStockForfeit"))
			unvestedID, _, instrumentID := setupStockGrantTransferTest(ctx, t, store, mktStore)

			// 1. Grant 100 shares
			_, err := store.CreateStockGrant(ctx, StockGrant{
				Description:     "RSU Grant 100 shares",
				Date:            getDate("2025-01-15"),
				AccountID:       unvestedID,
				InstrumentID:    instrumentID,
				Quantity:        100,
				FairMarketValue: 50.0,
			})
			if err != nil {
				t.Fatalf("CreateStockGrant: %v", err)
			}

			// 2. Get lot ID
			lots, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots: %v", err)
			}
			lotID := lots[0].ID

			// 3. Forfeit 40 shares
			forfeitID, err := store.CreateStockForfeit(ctx, StockForfeit{
				Description:  "Forfeit 40 shares",
				Date:         getDate("2025-06-15"),
				AccountID:    unvestedID,
				InstrumentID: instrumentID,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 40},
				},
			})
			if err != nil {
				t.Fatalf("CreateStockForfeit: %v", err)
			}

			// 4. Verify 60 remaining
			pos, err := store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition: %v", err)
			}
			if pos.Quantity != 60 {
				t.Errorf("position after initial forfeit: got %v, want 60", pos.Quantity)
			}

			// 5. Update to forfeit only 30 shares
			newDesc := "Forfeit 30 shares"
			err = store.UpdateTransaction(ctx, StockForfeitUpdate{
				Description: &newDesc,
				LotSelections: []LotSelection{
					{LotID: lotID, Quantity: 30},
				},
			}, forfeitID)
			if err != nil {
				t.Fatalf("UpdateTransaction: %v", err)
			}

			// 6. Verify 70 shares remaining
			pos, err = store.GetPosition(ctx, unvestedID, instrumentID)
			if err != nil {
				t.Fatalf("GetPosition after update: %v", err)
			}
			if pos.Quantity != 70 {
				t.Errorf("position after update: got %v, want 70", pos.Quantity)
			}

			// 7. Verify via GetTransaction
			got, err := store.GetTransaction(ctx, forfeitID)
			if err != nil {
				t.Fatalf("GetTransaction: %v", err)
			}
			gotForfeit, ok := got.(StockForfeit)
			if !ok {
				t.Fatalf("expected StockForfeit, got %T", got)
			}
			if gotForfeit.Description != "Forfeit 30 shares" {
				t.Errorf("Description: got %q, want %q", gotForfeit.Description, "Forfeit 30 shares")
			}
			if gotForfeit.Quantity != 30 {
				t.Errorf("Quantity: got %v, want 30", gotForfeit.Quantity)
			}

			// 8. Verify lot state
			lotsAfter, err := store.ListLots(ctx, ListLotsOpts{AccountID: unvestedID, InstrumentID: instrumentID})
			if err != nil {
				t.Fatalf("ListLots after update: %v", err)
			}
			totalQty := 0.0
			for _, l := range lotsAfter {
				totalQty += l.Quantity
			}
			if totalQty != 70 {
				t.Errorf("lots total quantity after update: got %v, want 70", totalQty)
			}
		})
	}
}

// updateCase is one update of a stock transaction, or one that the store refuses.
type updateCase[T Transaction] struct {
	name    string
	input   TransactionUpdate
	change  func(tx *T) // what the update changes in the stored transaction
	wantErr string      // the text of a refused update
	wantIs  error       // the cause, for an error that is not a ValidationError
}

// checkUpdates runs every update on a new copy of tx. A field that was not sent, and every field of a refused update, stays.
func checkUpdates[T Transaction](t *testing.T, f restoreFixture, tx T, tcs []updateCase[T]) {
	t.Helper()
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			id := f.add(t, tx)
			want := f.get(t, id)
			if tc.change != nil {
				stored := txAs[T](t, want)
				tc.change(&stored)
				want = stored
			}
			err := f.store.UpdateTransaction(t.Context(), tc.input, id)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				checkRefused(t, err, tc.wantErr, tc.wantIs)
			}
			if diff := cmp.Diff(want, f.get(t, id), ignoreUnexportedTxFields...); diff != "" {
				t.Errorf("unexpected transaction (-want +got):\n%s", diff)
			}
		})
	}
}

// checkRefused checks the text of an error, and that it is a ValidationError or has the given cause: the handlers choose
// the status code by it.
func checkRefused(t *testing.T, err error, want string, cause error) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Fatalf("got error %v, want %q", err, want)
	}
	var invalid ValidationError
	if got := errors.As(err, &invalid); got != (cause == nil) {
		t.Errorf("got a ValidationError: %v, want %v", got, cause == nil)
	}
	if cause != nil && !errors.Is(err, cause) {
		t.Errorf("got error %v, want the cause %v", err, cause)
	}
}

func (f restoreFixture) get(t *testing.T, id uint) Transaction {
	t.Helper()
	tx, err := f.store.GetTransaction(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}

func (f restoreFixture) savings(t *testing.T) uint {
	t.Helper()
	id, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Name: "savings", Currency: currency.USD, Type: SavingsAccountType})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// badField is a field of an update with a value that the store refuses.
type badField[U TransactionUpdate] struct {
	set     func(u *U)
	wantErr string
}

// checkOrderOfChecks sends every bad field together with all the later ones: the error is always the one of the first field.
func checkOrderOfChecks[U TransactionUpdate](t *testing.T, f restoreFixture, tx Transaction, fields []badField[U]) {
	t.Helper()
	id := f.add(t, tx)
	for i, first := range fields {
		var input U
		for _, field := range fields[i:] {
			field.set(&input)
		}
		checkRefused(t, f.store.UpdateTransaction(t.Context(), input, id), first.wantErr, nil)
	}
}

var errMarketDown = errors.New("market data is down")

// brokenMarket is market data that cannot read one instrument.
type brokenMarket struct {
	MarketData
	broken uint
}

func (m brokenMarket) GetInstrument(ctx context.Context, id uint) (Instrument, error) {
	if id == m.broken {
		return Instrument{}, errMarketDown
	}
	return m.MarketData.GetInstrument(ctx, id)
}

// breakInstrument returns the ID of an instrument that the store cannot read.
func (f restoreFixture) breakInstrument() uint {
	id := f.market.addInstrument("DOWN", currency.USD)
	f.store.marketData = brokenMarket{MarketData: f.market, broken: id}
	return id
}

func TestStore_UpdateStockBuy_fields(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "updateStockBuyFields")
			savings, other, broken := f.savings(t), f.market.addInstrument("BBB", currency.USD), f.breakInstrument()
			buy := f.buy(f.inv, 10, 100)
			buy.Notes = "note"
			later := f.day.AddDate(0, 0, 3)

			checkUpdates(t, f, buy, []updateCase[StockBuy]{
				{name: "nothing", input: StockBuyUpdate{}},
				{name: "description", input: StockBuyUpdate{Description: ptr("new")}, change: func(tx *StockBuy) { tx.Description = "new" }},
				{name: "notes", input: StockBuyUpdate{Notes: ptr("new")}, change: func(tx *StockBuy) { tx.Notes = "new" }},
				{name: "empty notes", input: StockBuyUpdate{Notes: ptr("")}, change: func(tx *StockBuy) { tx.Notes = "" }},
				{name: "date", input: StockBuyUpdate{Date: &later}, change: func(tx *StockBuy) { tx.Date = later }},
				{name: "investment account", input: StockBuyUpdate{InvestmentAccountID: &f.rsu}, change: func(tx *StockBuy) { tx.InvestmentAccountID = f.rsu }},
				{name: "instrument", input: StockBuyUpdate{InstrumentID: &other}, change: func(tx *StockBuy) { tx.InstrumentID = other }},
				{name: "cash account", input: StockBuyUpdate{CashAccountID: &savings}, change: func(tx *StockBuy) { tx.CashAccountID = savings }},
				{name: "quantity", input: StockBuyUpdate{Quantity: ptr(0.0001)}, change: func(tx *StockBuy) { tx.Quantity = 0.0001 }},
				{name: "total amount", input: StockBuyUpdate{TotalAmount: ptr(120.5)}, change: func(tx *StockBuy) { tx.TotalAmount = 120.5 }},
				{name: "stock amount", input: StockBuyUpdate{StockAmount: ptr(99.5)}, change: func(tx *StockBuy) { tx.StockAmount = 99.5 }},

				{name: "unknown investment account", input: StockBuyUpdate{InvestmentAccountID: ptr(uint(999))}, wantErr: "error updating stock buy: account not found", wantIs: ErrAccountNotFound},
				{name: "investment account of a wrong type", input: StockBuyUpdate{InvestmentAccountID: &f.cash}, wantErr: "investment account must be Investment or RestrictedStock"},
				{name: "deleted instrument", input: StockBuyUpdate{InstrumentID: &f.deletedInstrument}, wantErr: "instrument not found"},
				{name: "no market data", input: StockBuyUpdate{InstrumentID: &broken}, wantErr: "error updating stock buy: market data is down", wantIs: errMarketDown},
				{name: "unknown cash account", input: StockBuyUpdate{CashAccountID: ptr(uint(999))}, wantErr: "error updating stock buy: account not found", wantIs: ErrAccountNotFound},
				{name: "cash account of a wrong type", input: StockBuyUpdate{CashAccountID: &f.pension}, wantErr: "cash account must be Cash, Checkin, Savings or Lent"},
				{name: "negative quantity", input: StockBuyUpdate{Quantity: ptr(-1.0)}, wantErr: "quantity must be positive"},
				{name: "negative total amount", input: StockBuyUpdate{TotalAmount: ptr(-1.0)}, wantErr: "total amount must be positive"},
				{name: "negative stock amount", input: StockBuyUpdate{StockAmount: ptr(-1.0)}, wantErr: "stock amount must be positive"},
			})
			checkOrderOfChecks(t, f, buy, []badField[StockBuyUpdate]{
				{func(u *StockBuyUpdate) { u.Description = ptr("") }, "description cannot be empty"},
				{func(u *StockBuyUpdate) { u.Date = &time.Time{} }, "date cannot be zero"},
				{func(u *StockBuyUpdate) { u.InvestmentAccountID = ptr(uint(0)) }, "investment account is required"},
				{func(u *StockBuyUpdate) { u.InstrumentID = ptr(uint(0)) }, "instrument is required"},
				{func(u *StockBuyUpdate) { u.CashAccountID = ptr(uint(0)) }, "cash account is required"},
				{func(u *StockBuyUpdate) { u.Quantity = ptr(0.0) }, "quantity must be positive"},
				{func(u *StockBuyUpdate) { u.TotalAmount = ptr(0.0) }, "total amount must be positive"},
				{func(u *StockBuyUpdate) { u.StockAmount = ptr(0.0) }, "stock amount must be positive"},
			})
		})
	}
}

func TestStore_UpdateStockSell_fields(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "updateStockSellFields")
			savings, other, broken := f.savings(t), f.market.addInstrument("BBB", currency.USD), f.breakInstrument()
			// lots 1 and 2 at 10, lot 3 of the other instrument at 20, and lot 4 in the other account at 5
			f.add(t, f.buy(f.inv, 1000, 10000))
			f.add(t, f.buy(f.inv, 1000, 10000))
			otherBuy := f.buy(f.inv, 10, 200)
			otherBuy.InstrumentID = other
			f.add(t, otherBuy)
			f.add(t, f.grant(f.rsu))
			sell := f.sell(2, 50, 1)
			sell.Notes = "note"
			later := f.day.AddDate(0, 0, 3)

			checkUpdates(t, f, sell, []updateCase[StockSell]{
				{name: "nothing", input: StockSellUpdate{}},
				{name: "description", input: StockSellUpdate{Description: ptr("new")}, change: func(tx *StockSell) { tx.Description = "new" }},
				{name: "notes", input: StockSellUpdate{Notes: ptr("new")}, change: func(tx *StockSell) { tx.Notes = "new" }},
				{name: "empty notes", input: StockSellUpdate{Notes: ptr("")}, change: func(tx *StockSell) { tx.Notes = "" }},
				{name: "date", input: StockSellUpdate{Date: &later}, change: func(tx *StockSell) { tx.Date = later }},
				{name: "investment account", input: StockSellUpdate{InvestmentAccountID: &f.rsu}, change: func(tx *StockSell) {
					tx.InvestmentAccountID, tx.CostBasis, tx.RealizedGainLoss = f.rsu, 10, 39
					tx.LotSelections = []LotSelection{{LotID: 4, Quantity: 2}}
				}},
				{name: "cash account", input: StockSellUpdate{CashAccountID: &savings}, change: func(tx *StockSell) { tx.CashAccountID = savings }},
				{name: "instrument", input: StockSellUpdate{InstrumentID: &other}, change: func(tx *StockSell) {
					tx.InstrumentID, tx.CostBasis, tx.RealizedGainLoss = other, 40, 9
					tx.LotSelections = []LotSelection{{LotID: 3, Quantity: 2}}
				}},
				// the price per share stays, also when it does not fit the new quantity or amount
				{name: "quantity", input: StockSellUpdate{Quantity: ptr(3.0)}, change: func(tx *StockSell) {
					tx.Quantity, tx.CostBasis, tx.RealizedGainLoss = 3, 30, 19
					tx.LotSelections = []LotSelection{{LotID: 1, Quantity: 3}}
				}},
				{name: "price per share", input: StockSellUpdate{PricePerShare: ptr(26.0)}, change: func(tx *StockSell) { tx.PricePerShare = 26 }},
				{name: "price per share of 0", input: StockSellUpdate{PricePerShare: ptr(0.0), TotalAmount: ptr(60.0)}, change: func(tx *StockSell) {
					tx.PricePerShare, tx.TotalAmount, tx.RealizedGainLoss = 30, 60, 39
				}},
				{name: "total amount", input: StockSellUpdate{TotalAmount: ptr(60.0)}, change: func(tx *StockSell) { tx.TotalAmount, tx.RealizedGainLoss = 60, 39 }},
				{name: "fees", input: StockSellUpdate{Fees: ptr(2.5)}, change: func(tx *StockSell) { tx.Fees, tx.RealizedGainLoss = 2.5, 27.5 }},
				{name: "no fees", input: StockSellUpdate{Fees: ptr(0.0)}, change: func(tx *StockSell) { tx.Fees, tx.RealizedGainLoss = 0, 30 }},
				{name: "lot selections", input: StockSellUpdate{LotSelections: []LotSelection{{LotID: 2, Quantity: 2}}}, change: func(tx *StockSell) {
					tx.LotSelections = []LotSelection{{LotID: 2, Quantity: 2}}
				}},

				{name: "unknown investment account", input: StockSellUpdate{InvestmentAccountID: ptr(uint(999))}, wantErr: "error updating stock sell: account not found", wantIs: ErrAccountNotFound},
				{name: "investment account of a wrong type", input: StockSellUpdate{InvestmentAccountID: &f.cash}, wantErr: "investment account must be Investment or RestrictedStock"},
				{name: "unknown cash account", input: StockSellUpdate{CashAccountID: ptr(uint(999))}, wantErr: "error updating stock sell: account not found", wantIs: ErrAccountNotFound},
				{name: "cash account of a wrong type", input: StockSellUpdate{CashAccountID: &f.pension}, wantErr: "cash account must be Cash, Checkin, Savings or Lent"},
				{name: "deleted instrument", input: StockSellUpdate{InstrumentID: &f.deletedInstrument}, wantErr: "instrument not found"},
				{name: "no market data", input: StockSellUpdate{InstrumentID: &broken}, wantErr: "error updating stock sell: market data is down", wantIs: errMarketDown},
				{name: "negative quantity", input: StockSellUpdate{Quantity: ptr(-1.0)}, wantErr: "quantity must be positive"},
				{name: "negative total amount", input: StockSellUpdate{TotalAmount: ptr(-1.0)}, wantErr: "total amount must be positive"},
				{name: "other total of the lots", input: StockSellUpdate{LotSelections: []LotSelection{{LotID: 2, Quantity: 2.0002}}}, wantErr: "manual lot allocation total (2.0002) does not equal sell quantity (2.0000)"},
			})
			checkOrderOfChecks(t, f, sell, []badField[StockSellUpdate]{
				{func(u *StockSellUpdate) { u.Description = ptr("") }, "description cannot be empty"},
				{func(u *StockSellUpdate) { u.Date = &time.Time{} }, "date cannot be zero"},
				{func(u *StockSellUpdate) { u.InvestmentAccountID = ptr(uint(0)) }, "investment account is required"},
				{func(u *StockSellUpdate) { u.CashAccountID = ptr(uint(0)) }, "cash account is required"},
				{func(u *StockSellUpdate) { u.InstrumentID = ptr(uint(0)) }, "instrument is required"},
				{func(u *StockSellUpdate) { u.Quantity = ptr(0.0) }, "quantity must be positive"},
				{func(u *StockSellUpdate) { u.TotalAmount = ptr(0.0) }, "total amount must be positive"},
				{func(u *StockSellUpdate) { u.Fees = ptr(-0.01) }, "fees cannot be negative"},
			})
		})
	}
}

func TestStore_UpdateStockGrant_fields(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "updateStockGrantFields")
			other, broken := f.market.addInstrument("BBB", currency.USD), f.breakInstrument()
			grant := f.grant(f.rsu)
			grant.Notes = "note"
			later := f.day.AddDate(0, 0, 3)

			checkUpdates(t, f, grant, []updateCase[StockGrant]{
				{name: "nothing", input: StockGrantUpdate{}},
				{name: "description", input: StockGrantUpdate{Description: ptr("new")}, change: func(tx *StockGrant) { tx.Description = "new" }},
				{name: "notes", input: StockGrantUpdate{Notes: ptr("new")}, change: func(tx *StockGrant) { tx.Notes = "new" }},
				{name: "empty notes", input: StockGrantUpdate{Notes: ptr("")}, change: func(tx *StockGrant) { tx.Notes = "" }},
				{name: "date", input: StockGrantUpdate{Date: &later}, change: func(tx *StockGrant) { tx.Date = later }},
				{name: "account", input: StockGrantUpdate{AccountID: &f.inv}, change: func(tx *StockGrant) { tx.AccountID = f.inv }},
				{name: "instrument", input: StockGrantUpdate{InstrumentID: &other}, change: func(tx *StockGrant) { tx.InstrumentID = other }},
				{name: "quantity", input: StockGrantUpdate{Quantity: ptr(0.25)}, change: func(tx *StockGrant) { tx.Quantity = 0.25 }},
				{name: "fair market value", input: StockGrantUpdate{FairMarketValue: ptr(7.5)}, change: func(tx *StockGrant) { tx.FairMarketValue = 7.5 }},
				{name: "fair market value of 0", input: StockGrantUpdate{FairMarketValue: ptr(0.0)}, change: func(tx *StockGrant) { tx.FairMarketValue = 0 }},

				{name: "unknown account", input: StockGrantUpdate{AccountID: ptr(uint(999))}, wantErr: "error updating stock grant: account not found", wantIs: ErrAccountNotFound},
				{name: "account of a wrong type", input: StockGrantUpdate{AccountID: &f.cash}, wantErr: "account must be Investment or RestrictedStock"},
				{name: "deleted instrument", input: StockGrantUpdate{InstrumentID: &f.deletedInstrument}, wantErr: "instrument not found"},
				{name: "no market data", input: StockGrantUpdate{InstrumentID: &broken}, wantErr: "error updating stock grant: market data is down", wantIs: errMarketDown},
				{name: "negative quantity", input: StockGrantUpdate{Quantity: ptr(-1.0)}, wantErr: "quantity must be positive"},
			})
			checkOrderOfChecks(t, f, grant, []badField[StockGrantUpdate]{
				{func(u *StockGrantUpdate) { u.Description = ptr("") }, "description cannot be empty"},
				{func(u *StockGrantUpdate) { u.Date = &time.Time{} }, "date cannot be zero"},
				{func(u *StockGrantUpdate) { u.AccountID = ptr(uint(0)) }, "account is required"},
				{func(u *StockGrantUpdate) { u.InstrumentID = ptr(uint(0)) }, "instrument is required"},
				{func(u *StockGrantUpdate) { u.Quantity = ptr(0.0) }, "quantity must be positive"},
				{func(u *StockGrantUpdate) { u.FairMarketValue = ptr(-0.01) }, "fair market value cannot be negative"},
			})
		})
	}
}

func TestStore_UpdateStockTransfer_fields(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "updateStockTransferFields")
			other, broken := f.market.addInstrument("BBB", currency.USD), f.breakInstrument()
			secondInv, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Name: "more stocks", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			for _, account := range []uint{f.inv, secondInv} {
				f.add(t, f.buy(account, 1000, 10000))
			}
			otherBuy := f.buy(f.inv, 10, 200)
			otherBuy.InstrumentID = other
			f.add(t, otherBuy)
			move := f.move(f.inv, f.rsu, 2)
			move.Notes = "note"
			later := f.day.AddDate(0, 0, 3)

			checkUpdates(t, f, move, []updateCase[StockTransfer]{
				{name: "nothing", input: StockTransferUpdate{}},
				{name: "description", input: StockTransferUpdate{Description: ptr("new")}, change: func(tx *StockTransfer) { tx.Description = "new" }},
				{name: "notes", input: StockTransferUpdate{Notes: ptr("new")}, change: func(tx *StockTransfer) { tx.Notes = "new" }},
				{name: "empty notes", input: StockTransferUpdate{Notes: ptr("")}, change: func(tx *StockTransfer) { tx.Notes = "" }},
				{name: "date", input: StockTransferUpdate{Date: &later}, change: func(tx *StockTransfer) { tx.Date = later }},
				{name: "source account", input: StockTransferUpdate{SourceAccountID: &secondInv}, change: func(tx *StockTransfer) { tx.SourceAccountID = secondInv }},
				{name: "target account", input: StockTransferUpdate{TargetAccountID: &secondInv}, change: func(tx *StockTransfer) { tx.TargetAccountID = secondInv }},
				{name: "instrument", input: StockTransferUpdate{InstrumentID: &other}, change: func(tx *StockTransfer) { tx.InstrumentID = other }},
				{name: "quantity", input: StockTransferUpdate{Quantity: ptr(0.1)}, change: func(tx *StockTransfer) { tx.Quantity = 0.1 }},

				{name: "unknown source account", input: StockTransferUpdate{SourceAccountID: ptr(uint(999))}, wantErr: "error updating stock transfer: account not found", wantIs: ErrAccountNotFound},
				{name: "source account of a wrong type", input: StockTransferUpdate{SourceAccountID: &f.cash}, wantErr: "source account must be Investment or RestrictedStock"},
				{name: "unknown target account", input: StockTransferUpdate{TargetAccountID: ptr(uint(999))}, wantErr: "error updating stock transfer: account not found", wantIs: ErrAccountNotFound},
				{name: "target account of a wrong type", input: StockTransferUpdate{TargetAccountID: &f.cash}, wantErr: "target account must be Investment or RestrictedStock"},
				{name: "deleted instrument", input: StockTransferUpdate{InstrumentID: &f.deletedInstrument}, wantErr: "instrument not found"},
				{name: "no market data", input: StockTransferUpdate{InstrumentID: &broken}, wantErr: "error updating stock transfer: market data is down", wantIs: errMarketDown},
				{name: "negative quantity", input: StockTransferUpdate{Quantity: ptr(-1.0)}, wantErr: "quantity must be positive"},
			})
			checkOrderOfChecks(t, f, move, []badField[StockTransferUpdate]{
				{func(u *StockTransferUpdate) { u.Description = ptr("") }, "description cannot be empty"},
				{func(u *StockTransferUpdate) { u.Date = &time.Time{} }, "date cannot be zero"},
				{func(u *StockTransferUpdate) { u.SourceAccountID = ptr(uint(0)) }, "source account is required"},
				{func(u *StockTransferUpdate) { u.TargetAccountID = ptr(uint(0)) }, "target account is required"},
				{func(u *StockTransferUpdate) { u.InstrumentID = ptr(uint(0)) }, "instrument is required"},
				{func(u *StockTransferUpdate) { u.Quantity = ptr(0.0) }, "quantity must be positive"},
			})
		})
	}
}

// entryOf is an entry without its IDs and dates.
type entryOf struct {
	AccountID uint
	Amount    float64
	Type      entryType
}

// entriesOf returns the stored entries of a transaction in the order in which the store wrote them.
func (f restoreFixture) entriesOf(t *testing.T, id uint) []entryOf {
	t.Helper()
	var stored []dbEntry
	if err := f.store.db.WithContext(t.Context()).Where("transaction_id = ?", id).Order("id").Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	entries := make([]entryOf, len(stored))
	for i, e := range stored {
		entries[i] = entryOf{e.AccountID, e.Amount, e.EntryType}
	}
	return entries
}

// A gain or loss of one cent is an entry too. The cash entry has the amount after the fees, and all fees are in cents.
func TestStockSellEntries(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f := newRestoreFixture(t, db, "stockSellEntries")
			f.add(t, f.buy(f.inv, 100, 1000))
			granted := f.grant(f.rsu)
			granted.FairMarketValue = 0
			f.add(t, granted)

			tcs := []struct {
				name string
				sell StockSell
				want []entryOf
			}{
				{"a gain of one cent", f.sell(1, 10.01, 0), []entryOf{{f.cash, 10.01, stockCashInEntry}, {f.cash, 0.01, incomeEntry}, {f.inv, -10, stockSellEntry}}},
				{"no gain", f.sell(1, 10, 0), []entryOf{{f.cash, 10, stockCashInEntry}, {f.inv, -10, stockSellEntry}}},
				{"a loss of one cent", f.sell(1, 9.99, 0), []entryOf{{f.cash, 9.99, stockCashInEntry}, {f.cash, -0.01, expenseEntry}, {f.inv, -10, stockSellEntry}}},
				{"a gain of less than a cent", f.sell(1, 10.004, 0), []entryOf{{f.cash, 10.004, stockCashInEntry}, {f.inv, -10, stockSellEntry}}},
				{"fees and a gain", f.sell(0.25, 4, 0.5), []entryOf{{f.cash, 3.5, stockCashInEntry}, {f.cash, 1, incomeEntry}, {f.cash, -0.5, expenseEntry}, {f.inv, -2.5, stockSellEntry}}},
				{"fees of one cent take the gain", f.sell(1, 10.01, 0.01), []entryOf{{f.cash, 10, stockCashInEntry}, {f.cash, -0.01, expenseEntry}, {f.inv, -10, stockSellEntry}}},
				{"fees of three decimals", f.sell(1, 12.5, 1.254), []entryOf{{f.cash, 11.25, stockCashInEntry}, {f.cash, 1.25, incomeEntry}, {f.cash, -1.25, expenseEntry}, {f.inv, -10, stockSellEntry}}},
				{"fees of less than a cent", f.sell(1, 12.5, 0.004), []entryOf{{f.cash, 12.5, stockCashInEntry}, {f.cash, 2.5, incomeEntry}, {f.inv, -10, stockSellEntry}}},
			}
			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					created := f.add(t, tc.sell)
					if diff := cmp.Diff(tc.want, f.entriesOf(t, created), cmpopts.EquateApprox(0, 1e-9)); diff != "" {
						t.Errorf("unexpected entries of the new sell (-want +got):\n%s", diff)
					}
					updated := f.add(t, f.sell(2, 70, 3))
					update := StockSellUpdate{Quantity: &tc.sell.Quantity, TotalAmount: &tc.sell.TotalAmount, Fees: &tc.sell.Fees}
					if err := f.store.UpdateTransaction(t.Context(), update, updated); err != nil {
						t.Fatal(err)
					}
					if diff := cmp.Diff(tc.want, f.entriesOf(t, updated), cmpopts.EquateApprox(0, 1e-9)); diff != "" {
						t.Errorf("unexpected entries of the updated sell (-want +got):\n%s", diff)
					}
				})
			}

			// Shares without a cost have no entry for the cost. A new sell takes them from an investment account only.
			id := f.add(t, f.sell(2, 30, 0))
			if err := f.store.UpdateTransaction(t.Context(), StockSellUpdate{InvestmentAccountID: &f.rsu}, id); err != nil {
				t.Fatal(err)
			}
			want := []entryOf{{f.cash, 30, stockCashInEntry}, {f.cash, 30, incomeEntry}}
			if diff := cmp.Diff(want, f.entriesOf(t, id)); diff != "" {
				t.Errorf("unexpected entries of shares without a cost (-want +got):\n%s", diff)
			}
		})
	}
}

// lotOf is a lot without its IDs and dates.
type lotOf struct {
	AccountID                         uint
	Quantity, CostPerShare, CostBasis float64
	Status                            LotStatus
}

// shares holds all lots, and the quantity of every position that has shares.
type shares struct {
	Lots      []lotOf
	Positions map[uint]float64 // by account
}

func (f restoreFixture) shares(t *testing.T) shares {
	t.Helper()
	lots, err := f.store.ListLots(t.Context(), ListLotsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	positions, err := f.store.ListAllPositions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := shares{Positions: map[uint]float64{}}
	for _, l := range lots {
		got.Lots = append(got.Lots, lotOf{l.AccountID, l.Quantity, l.CostPerShare, l.CostBasis, l.Status})
	}
	for _, p := range positions {
		got.Positions[p.AccountID] += p.Quantity
	}
	return got
}

// newLotsFixture adds three lots of 10 shares: at 5 and at 6 in the rsu account, and at 7 in a second one. Their IDs are
// 1 to 3.
func newLotsFixture(t *testing.T, db testdbs.TargetDb, name string) (f restoreFixture, rsu2 uint) {
	t.Helper()
	f = newRestoreFixture(t, db, name)
	rsu2, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Name: "more rsu", Currency: currency.USD, Type: RestrictedStockAccountType})
	if err != nil {
		t.Fatal(err)
	}
	for i, account := range []uint{f.rsu, f.rsu, rsu2} {
		grant := f.grant(account)
		grant.Date, grant.FairMarketValue = f.day.AddDate(0, 0, i), float64(5+i)
		f.add(t, grant)
	}
	return f, rsu2
}

func (f restoreFixture) vest(lots ...LotSelection) StockVest {
	return StockVest{
		Description: "vest", Date: f.day.AddDate(0, 1, 0), SourceAccountID: f.rsu, TargetAccountID: f.inv,
		InstrumentID: f.instrument, VestingPrice: 20, CategoryID: f.category, LotSelections: lots,
	}
}

func (f restoreFixture) forfeit(lots ...LotSelection) StockForfeit {
	return StockForfeit{Description: "forfeit", Date: f.day.AddDate(0, 1, 0), AccountID: f.rsu, InstrumentID: f.instrument, LotSelections: lots}
}

func TestStore_UpdateStockVest_lots(t *testing.T) {
	tcs := []struct {
		name       string
		lots       []LotSelection
		input      func(f restoreFixture, rsu2 uint) StockVestUpdate
		want       func(f restoreFixture, rsu2 uint) shares
		wantChosen []LotSelection
		wantIncome float64
	}{
		{
			name:  "without lot selections, the selected lots stay",
			lots:  []LotSelection{{LotID: 2, Quantity: 4}},
			input: func(restoreFixture, uint) StockVestUpdate { return StockVestUpdate{VestingPrice: ptr(30.0)} },
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 10, 5, 50, LotOpen}, {f.rsu, 6, 6, 36, LotPartial}, {rsu2, 10, 7, 70, LotOpen}, {f.inv, 4, 30, 120, LotOpen}},
					map[uint]float64{f.rsu: 16, rsu2: 10, f.inv: 4},
				}
			},
			wantChosen: []LotSelection{{LotID: 2, Quantity: 4}},
			wantIncome: 120,
		},
		{
			name:  "with an empty list of lots, the same quantity from the oldest lots",
			lots:  []LotSelection{{LotID: 2, Quantity: 10}, {LotID: 1, Quantity: 2.5}},
			input: func(restoreFixture, uint) StockVestUpdate { return StockVestUpdate{LotSelections: []LotSelection{}} },
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 0, 5, 0, LotClosed}, {f.rsu, 7.5, 6, 45, LotPartial}, {rsu2, 10, 7, 70, LotOpen}, {f.inv, 10, 20, 200, LotOpen}, {f.inv, 2.5, 20, 50, LotOpen}},
					map[uint]float64{f.rsu: 7.5, rsu2: 10, f.inv: 12.5},
				}
			},
			wantChosen: []LotSelection{{LotID: 1, Quantity: 10}, {LotID: 2, Quantity: 2.5}},
			wantIncome: 250,
		},
		{
			name: "to another source account, the old lots get their shares back",
			lots: []LotSelection{{LotID: 1, Quantity: 10}, {LotID: 2, Quantity: 4}},
			input: func(_ restoreFixture, rsu2 uint) StockVestUpdate {
				return StockVestUpdate{SourceAccountID: &rsu2, LotSelections: []LotSelection{{LotID: 3, Quantity: 0.1}}}
			},
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 10, 5, 50, LotOpen}, {f.rsu, 10, 6, 60, LotOpen}, {rsu2, 9.9, 7, 69.3, LotPartial}, {f.inv, 0.1, 20, 2, LotOpen}},
					map[uint]float64{f.rsu: 20, rsu2: 9.9, f.inv: 0.1},
				}
			},
			wantChosen: []LotSelection{{LotID: 3, Quantity: 0.1}},
			wantIncome: 2,
		},
		{
			name: "to another source account with an empty list of lots",
			lots: []LotSelection{{LotID: 2, Quantity: 4}},
			input: func(_ restoreFixture, rsu2 uint) StockVestUpdate {
				return StockVestUpdate{SourceAccountID: &rsu2, LotSelections: []LotSelection{}}
			},
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 10, 5, 50, LotOpen}, {f.rsu, 10, 6, 60, LotOpen}, {rsu2, 6, 7, 42, LotPartial}, {f.inv, 4, 20, 80, LotOpen}},
					map[uint]float64{f.rsu: 20, rsu2: 6, f.inv: 4},
				}
			},
			wantChosen: []LotSelection{{LotID: 3, Quantity: 4}},
			wantIncome: 80,
		},
	}
	for _, db := range testdbs.DBs() {
		for i, tc := range tcs {
			t.Run(db.DbType()+"/"+tc.name, func(t *testing.T) {
				f, rsu2 := newLotsFixture(t, db, fmt.Sprint("updateStockVestLots", i))
				id := f.add(t, f.vest(tc.lots...))
				if err := f.store.UpdateTransaction(t.Context(), tc.input(f, rsu2), id); err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(tc.want(f, rsu2), f.shares(t)); diff != "" {
					t.Errorf("unexpected shares (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(tc.wantChosen, txAs[StockVest](t, f.get(t, id)).LotSelections); diff != "" {
					t.Errorf("unexpected lot selections (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff([]entryOf{{f.inv, tc.wantIncome, stockVestIncomeEntry}}, f.entriesOf(t, id)); diff != "" {
					t.Errorf("unexpected entries (-want +got):\n%s", diff)
				}
			})
		}

		t.Run(db.DbType()+"/to another target account", func(t *testing.T) {
			f, rsu2 := newLotsFixture(t, db, "updateStockVestTarget")
			inv2, err := f.store.CreateAccount(t.Context(), Account{AccountProviderID: 1, Name: "more stocks", Currency: currency.USD, Type: InvestmentAccountType})
			if err != nil {
				t.Fatal(err)
			}
			id := f.add(t, f.vest(LotSelection{LotID: 1, Quantity: 4}))
			if err := f.store.UpdateTransaction(t.Context(), StockVestUpdate{TargetAccountID: &inv2}, id); err != nil {
				t.Fatal(err)
			}
			want := map[uint]float64{f.rsu: 16, rsu2: 10, inv2: 4}
			if diff := cmp.Diff(want, f.shares(t).Positions); diff != "" {
				t.Errorf("unexpected positions (-want +got):\n%s", diff)
			}
		})
	}
}

func TestStore_UpdateStockForfeit_lots(t *testing.T) {
	tcs := []struct {
		name       string
		lots       []LotSelection
		input      func(f restoreFixture, rsu2 uint) StockForfeitUpdate
		want       func(f restoreFixture, rsu2 uint) shares
		wantChosen []LotSelection
	}{
		{
			name:  "without lot selections, the selected lots stay",
			lots:  []LotSelection{{LotID: 2, Quantity: 4}},
			input: func(restoreFixture, uint) StockForfeitUpdate { return StockForfeitUpdate{Notes: ptr("new")} },
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 10, 5, 50, LotOpen}, {f.rsu, 6, 6, 36, LotPartial}, {rsu2, 10, 7, 70, LotOpen}},
					map[uint]float64{f.rsu: 16, rsu2: 10},
				}
			},
			wantChosen: []LotSelection{{LotID: 2, Quantity: 4}},
		},
		{
			name: "with an empty list of lots, the same quantity from the oldest lots",
			lots: []LotSelection{{LotID: 2, Quantity: 10}, {LotID: 1, Quantity: 2.5}},
			input: func(restoreFixture, uint) StockForfeitUpdate {
				return StockForfeitUpdate{LotSelections: []LotSelection{}}
			},
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 0, 5, 0, LotClosed}, {f.rsu, 7.5, 6, 45, LotPartial}, {rsu2, 10, 7, 70, LotOpen}},
					map[uint]float64{f.rsu: 7.5, rsu2: 10},
				}
			},
			wantChosen: []LotSelection{{LotID: 1, Quantity: 10}, {LotID: 2, Quantity: 2.5}},
		},
		{
			name: "in another account, the old lots get their shares back",
			lots: []LotSelection{{LotID: 1, Quantity: 10}, {LotID: 2, Quantity: 4}},
			input: func(_ restoreFixture, rsu2 uint) StockForfeitUpdate {
				return StockForfeitUpdate{AccountID: &rsu2, LotSelections: []LotSelection{{LotID: 3, Quantity: 0.1}}}
			},
			want: func(f restoreFixture, rsu2 uint) shares {
				return shares{
					[]lotOf{{f.rsu, 10, 5, 50, LotOpen}, {f.rsu, 10, 6, 60, LotOpen}, {rsu2, 9.9, 7, 69.3, LotPartial}},
					map[uint]float64{f.rsu: 20, rsu2: 9.9},
				}
			},
			wantChosen: []LotSelection{{LotID: 3, Quantity: 0.1}},
		},
	}
	for _, db := range testdbs.DBs() {
		for i, tc := range tcs {
			t.Run(db.DbType()+"/"+tc.name, func(t *testing.T) {
				f, rsu2 := newLotsFixture(t, db, fmt.Sprint("updateStockForfeitLots", i))
				id := f.add(t, f.forfeit(tc.lots...))
				if err := f.store.UpdateTransaction(t.Context(), tc.input(f, rsu2), id); err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(tc.want(f, rsu2), f.shares(t)); diff != "" {
					t.Errorf("unexpected shares (-want +got):\n%s", diff)
				}
				if diff := cmp.Diff(tc.wantChosen, txAs[StockForfeit](t, f.get(t, id)).LotSelections); diff != "" {
					t.Errorf("unexpected lot selections (-want +got):\n%s", diff)
				}
			})
		}
	}
}

// tables holds every row that a transaction can write.
type tables struct {
	Transactions []dbTransaction
	Entries      []dbEntry
	Trades       []dbTrade
	Lots         []dbLot
	Disposals    []dbLotDisposal
	Positions    []dbPosition
}

func (f restoreFixture) tables(t *testing.T) tables {
	t.Helper()
	var got tables
	for _, rows := range []any{&got.Transactions, &got.Entries, &got.Trades, &got.Lots, &got.Disposals, &got.Positions} {
		if err := f.store.db.WithContext(t.Context()).Order("id").Find(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	return got
}

// Every change of a transaction writes several rows. When one of the writes fails, none of them may stay.
func TestChangesRollBack(t *testing.T) {
	errWrite := errors.New("cannot write")
	tcs := []struct {
		name   string
		tx     func(f restoreFixture) Transaction
		change func(f restoreFixture, rsu2 uint) TransactionUpdate // nil deletes the transaction
		writes int                                                 // at least this many writes
	}{
		{"update of an income", func(f restoreFixture) Transaction {
			return Income{Description: "income", Amount: 1, AccountID: f.cash, CategoryID: f.category, Date: f.day}
		}, func(restoreFixture, uint) TransactionUpdate { return IncomeUpdate{Notes: ptr("new"), Amount: ptr(2.0)} }, 2},
		{"update of a transfer", func(f restoreFixture) Transaction {
			return Transfer{Description: "transfer", OriginAccountID: f.cash, TargetAccountID: f.pension, OriginAmount: 1, TargetAmount: 1, Date: f.day}
		}, func(restoreFixture, uint) TransactionUpdate {
			return TransferUpdate{Notes: ptr("new"), OriginAmount: ptr(2.0), TargetAmount: ptr(2.0)}
		}, 3},
		{"update of a sell", func(f restoreFixture) Transaction { return f.sell(2, 50, 1) }, func(restoreFixture, uint) TransactionUpdate { return StockSellUpdate{Quantity: ptr(3.0)} }, 10},
		{"update of a stock transfer", func(f restoreFixture) Transaction { return f.move(f.inv, f.rsu, 2) }, func(_ restoreFixture, rsu2 uint) TransactionUpdate {
			return StockTransferUpdate{TargetAccountID: &rsu2}
		}, 10},
		{"update of a vest", func(f restoreFixture) Transaction { return f.vest(LotSelection{LotID: 1, Quantity: 4}) }, func(restoreFixture, uint) TransactionUpdate {
			return StockVestUpdate{LotSelections: []LotSelection{{LotID: 2, Quantity: 3}}}
		}, 10},
		{"update of a forfeit", func(f restoreFixture) Transaction { return f.forfeit(LotSelection{LotID: 1, Quantity: 4}) }, func(restoreFixture, uint) TransactionUpdate {
			return StockForfeitUpdate{LotSelections: []LotSelection{{LotID: 2, Quantity: 3}}}
		}, 10},
		{"delete of a sell", func(f restoreFixture) Transaction { return f.sell(2, 50, 1) }, nil, 6},
		{"delete of a vest", func(f restoreFixture) Transaction { return f.vest(LotSelection{LotID: 1, Quantity: 4}) }, nil, 10},
	}
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			f, rsu2 := newLotsFixture(t, db, "changesRollBack")
			f.add(t, f.buy(f.inv, 100, 1000))

			var count, failAt int
			fail := func(tx *gorm.DB) {
				if count++; count == failAt {
					_ = tx.AddError(errWrite)
				}
			}
			callback := f.store.db.Callback()
			if err := errors.Join(
				callback.Create().Before("gorm:create").Register("fail", fail),
				callback.Update().Before("gorm:update").Register("fail", fail),
				callback.Delete().Before("gorm:delete").Register("fail", fail),
			); err != nil {
				t.Fatal(err)
			}

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					failAt = 0
					id := f.add(t, tc.tx(f))
					run := func() error { return f.store.DeleteTransaction(t.Context(), id) }
					if tc.change != nil {
						run = func() error { return f.store.UpdateTransaction(t.Context(), tc.change(f, rsu2), id) }
					}
					before := f.tables(t)
					writes := 0
					for {
						count, failAt = 0, writes+1
						err := run()
						if count < failAt {
							if err != nil {
								t.Fatalf("got error %v without a failed write", err)
							}
							break
						}
						if !errors.Is(err, errWrite) {
							t.Errorf("write %d failed, but the error is %v", failAt, err)
						}
						if diff := cmp.Diff(before, f.tables(t)); diff != "" {
							t.Fatalf("write %d failed, but the tables changed (-before +after):\n%s", failAt, diff)
						}
						writes++
					}
					if writes < tc.writes {
						t.Errorf("got %d writes, want at least %d", writes, tc.writes)
					}
				})
			}
		})
	}
}
