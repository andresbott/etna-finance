package accounting

import (
	"slices"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/text/currency"
)

func TestCreateAccountProvider(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				input   AccountProvider
				tenant  string
				wantErr string
			}{
				{
					name:   "create valid account provider",
					tenant: tenant1,
					input:  AccountProvider{Name: "provider1", Description: "test provider"},
				},
				{
					name:   "create account provider with icon",
					tenant: tenant1,
					input:  AccountProvider{Name: "provider_with_icon", Description: "test provider", Icon: "bank-icon"},
				},
				{
					name:    "want error on empty name",
					tenant:  tenant1,
					input:   AccountProvider{Name: "", Description: "test provider"},
					wantErr: "name cannot be empty",
				},
			}

			dbCon := db.ConnDbName("TestCreateAccountProvider")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					id, err := store.CreateAccountProvider(ctx, tc.input)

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
							t.Errorf("expected valid account id, but got 0")
						}

						got, err := store.GetAccountProvider(ctx, id)
						if err != nil {
							t.Fatalf("expected account to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.input, cmpopts.IgnoreFields(AccountProvider{}, "ID", "Accounts")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}

					}
				})
			}
		})
	}
}

func TestGetAccountProvider(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				checkID uint
				want    AccountProvider
				wantErr string
			}{
				{
					name:    "get existing account provider",
					checkID: 1,
					want:    sampleAccountProviders[0],
				},
			}

			dbCon := db.ConnDbName("TestGetAccountProvider")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					got, err := store.GetAccountProvider(ctx, tc.checkID)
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

						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(AccountProvider{}, "ID")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestDeleteAccountProvider(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name         string
				deleteID     uint
				deleteTenant string
				wantErr      string
			}{
				{
					name:         "delete existing account provider",
					deleteID:     3,
					deleteTenant: tenant1,
				},
				{
					name:         "error when deleting non-existent account",
					deleteID:     9999,
					deleteTenant: tenant1,
					wantErr:      ErrAccountProviderNotFound.Error(),
				},
				{
					name:         "error when deleting while children are referenced", // expect DB constraint to prevent
					deleteID:     1,
					deleteTenant: tenant1,
					wantErr:      "account constraint violation",
				},
			}

			dbCon := db.ConnDbName("DeleteAccountProvider")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					err = store.DeleteAccountProvider(ctx, tc.deleteID)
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

						_, err := store.GetAccountProvider(ctx, tc.deleteID)
						if err == nil {
							t.Fatalf("expected NotFoundErr, but got account")
						}
					}
				})
			}
		})
	}
}

func TestUpdateAccountProvider(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name          string
				updateID      uint
				updateTenant  string
				updatePayload AccountProviderUpdatePayload
				want          AccountProvider
				wantErr       string
			}{
				{
					name:          "update existing account provider name",
					updateTenant:  tenant1,
					updateID:      1,
					updatePayload: AccountProviderUpdatePayload{Name: ptr("Updated Name")},
					want:          AccountProvider{Name: "Updated Name", Description: "provider1", Icon: "bank", Accounts: []Account{}},
				},
				{
					name:          "update description",
					updateTenant:  tenant1,
					updateID:      2,
					updatePayload: AccountProviderUpdatePayload{Description: ptr("Updated description")},
					want:          AccountProvider{Name: "provider2", Description: "Updated description", Icon: "wallet", Accounts: []Account{}},
				},
				{
					name:          "update icon",
					updateTenant:  tenant1,
					updateID:      3,
					updatePayload: AccountProviderUpdatePayload{Icon: ptr("new-icon")},
					want:          AccountProvider{Name: "provider3", Description: "provider3", Icon: "new-icon", Accounts: []Account{}},
				},
				{
					name:          "error when updating non-existent account",
					updateTenant:  tenant1,
					updateID:      9999,
					updatePayload: AccountProviderUpdatePayload{Description: ptr("Updated description")},
					wantErr:       ErrAccountProviderNotFound.Error(),
				},
			}

			dbCon := db.ConnDbName("UpdateAccountProvider")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					err = store.UpdateAccountProvider(tc.updatePayload, tc.updateID)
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

						got, err := store.GetAccountProvider(ctx, tc.updateID)
						if err != nil {
							t.Fatalf("expected account provider to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(AccountProvider{}, "ID")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestListAccountsProvider(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name        string
				checkTenant string
				preload     bool
				want        []AccountProvider
				wantErr     string
			}{
				{
					name:        "list multiple Account Providers sorted",
					checkTenant: tenant1,
					want:        sampleAccountProviders,
				},
				{
					name:        "get account provider with prefetched accounts",
					preload:     true,
					checkTenant: tenant1,
					want: []AccountProvider{
						{Name: "provider1", Description: "provider1", Icon: "bank", Accounts: []Account{
							{ID: 1, Name: "acc1", Icon: "euro", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1},
							{ID: 3, Name: "acc3", Icon: "", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1},
							{ID: 4, Name: "acc4", Icon: "savings", Currency: currency.EUR, Type: UnknownAccountType, AccountProviderID: 1},
							{ID: 5, Name: "acc5", Icon: "chart", Currency: currency.EUR, Type: InvestmentAccountType, AccountProviderID: 1},
						}},
						{Name: "provider2", Description: "provider2", Icon: "wallet", Accounts: []Account{
							{ID: 2, Name: "acc2", Icon: "dollar", Currency: currency.USD, Type: CashAccountType, AccountProviderID: 2},
						}},
						{Name: "provider3", Description: "provider3", Icon: "", Accounts: []Account{}},
						{Name: "provider4_tenant2", Description: "provider4t2", Icon: "credit", Accounts: []Account{
							{ID: 6, Name: "acc1tenant2", Icon: "foreign", Currency: currency.EUR, Type: 0, AccountProviderID: 4},
						}},
					},
				},
			}

			dbCon := db.ConnDbName("TestListAccountsProvider")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					got, err := store.ListAccountsProvider(ctx, tc.preload)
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
						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(AccountProvider{}, "ID"), cmpopts.IgnoreFields(Account{}, "ID", "Currency")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

// =======================================================================================
// Account
// =======================================================================================

func TestCreateAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name    string
				input   Account
				tenant  string
				wantErr string
			}{
				{
					name:   "create valid account",
					tenant: tenant1,
					input:  Account{Name: "Main", Currency: currency.USD, Type: InvestmentAccountType, AccountProviderID: 1},
				},
				{
					name:   "create account with icon",
					tenant: tenant1,
					input:  Account{Name: "Main with Icon", Icon: "wallet-icon", Currency: currency.USD, Type: InvestmentAccountType, AccountProviderID: 1},
				},
				{
					name:   "create account with notes",
					tenant: tenant1,
					input:  Account{Name: "Noted Account", Currency: currency.USD, Type: CashAccountType, AccountProviderID: 1, Notes: "this is a test note"},
				},
				{
					name:    "want error on empty name",
					tenant:  tenant1,
					input:   Account{Name: "", Currency: currency.USD, AccountProviderID: 1},
					wantErr: "name cannot be empty",
				},
				{
					name:    "want error on empty Provider id",
					tenant:  tenant1,
					input:   Account{Name: "sss", Currency: currency.USD},
					wantErr: "account provider id cannot be empty",
				},
				{
					name:    "want error on empty currency",
					tenant:  tenant1,
					input:   Account{Name: "Main", Currency: currency.Unit{}, Type: CashAccountType, AccountProviderID: 1},
					wantErr: "currency cannot be empty",
				},
			}

			dbCon := db.ConnDbName("TestCreateAccount")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					id, err := store.CreateAccount(ctx, tc.input)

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
							t.Errorf("expected valid account id, but got 0")
						}

						got, err := store.GetAccount(ctx, id)
						if err != nil {
							t.Fatalf("expected account to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.input, cmpopts.IgnoreFields(Account{}, "ID", "Currency")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
						// verify currency: required for all types except Unknown
						if tc.input.Type.RequiresCurrency() {
							if got.Currency != tc.input.Currency {
								t.Errorf("expected currency %s, but got %s", tc.input.Currency, got.Currency)
							}
						}
					}
				})
			}
		})
	}
}

func TestGetAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name        string
				checkID     uint
				checkTenant string
				want        Account
				wantErr     string
			}{
				{
					name:        "get existing account",
					checkID:     1,
					checkTenant: tenant1,
					want:        sampleAccounts[0],
				},
			}

			dbCon := db.ConnDbName("TestGetAccount")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					got, err := store.GetAccount(ctx, tc.checkID)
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

						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(Account{}, "ID", "Currency")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
						// verify currency
						if got.Currency != tc.want.Currency {
							t.Errorf("expected currency %s, but got %s", tc.want.Currency, got.Currency)
						}
					}
				})
			}
		})
	}
}

func TestDeleteAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name         string
				deleteID     uint
				deleteTenant string
				wantErr      string
			}{
				{
					name:         "delete existing account",
					deleteID:     1,
					deleteTenant: tenant1,
				},
				{
					name:         "error when deleting non-existent account",
					deleteTenant: tenant1,
					deleteID:     9999,
					wantErr:      ErrAccountNotFound.Error(),
				},
				{
					name:         "error when deleting account that has entries referenced",
					deleteTenant: tenant1,
					deleteID:     3,
					wantErr:      "unable to delete account: account still contains referenced transactions",
				},
			}

			dbCon := db.ConnDbName("TestDeleteAccount")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			// note: all test operates on one set of data
			accountSampleData(t, store)
			// add one entry to trigger error on delete
			_, err = store.CreateTransaction(t.Context(),
				Income{Description: "test", Amount: 1, AccountID: 3, Date: time.Now()})
			if err != nil {
				t.Fatal(err)
			}

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					err = store.DeleteAccount(ctx, tc.deleteID)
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
						_, err := store.GetAccount(ctx, tc.deleteID)
						if err == nil {
							t.Fatalf("expected NotFoundErr, but got account")
						}
					}
				})
			}
		})
	}
}

func TestUpdateAccount(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			tcs := []struct {
				name          string
				updateID      uint
				updateTenant  string
				updatePayload AccountUpdatePayload
				want          Account
				wantErr       string
			}{
				{
					name:          "update existing account name",
					updateID:      1,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Name: ptr("Updated Name")},
					want:          Account{ID: 1, Name: "Updated Name", Icon: "euro", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1},
				},
				{
					name:          "update currency",
					updateID:      2,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Currency: &currency.EUR},
					want:          Account{ID: 2, Name: "acc2", Icon: "dollar", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 2},
				},
				{
					name:          "update Type",
					updateID:      3,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Type: InvestmentAccountType},
					want:          Account{ID: 3, Name: "acc3", Icon: "", Currency: currency.EUR, Type: InvestmentAccountType, AccountProviderID: 1},
				},
				{
					name:          "update Provider Id",
					updateID:      4,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{ProviderID: ptr(uint(2))},
					want:          Account{ID: 4, Name: "acc4", Icon: "savings", Currency: currency.Unit{}, Type: 0, AccountProviderID: 2},
				},
				{
					name:          "update icon",
					updateID:      5,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Icon: ptr("new-chart-icon")},
					want:          Account{ID: 5, Name: "acc5", Icon: "new-chart-icon", Currency: currency.CHF, Type: InvestmentAccountType, AccountProviderID: 1},
				},
				{
					name:          "update notes",
					updateID:      1,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Notes: ptr("updated note")},
					want:          Account{ID: 1, Name: "Updated Name", Icon: "euro", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1, Notes: "updated note"},
				},
				{
					name:          "clear notes",
					updateID:      1,
					updateTenant:  tenant1,
					updatePayload: AccountUpdatePayload{Notes: ptr("")},
					want:          Account{ID: 1, Name: "Updated Name", Icon: "euro", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1, Notes: ""},
				},
				{
					name:          "error when updating non-existent account",
					updateTenant:  tenant1,
					updateID:      9999,
					updatePayload: AccountUpdatePayload{Name: ptr("Updated Name")},
					wantErr:       ErrAccountNotFound.Error(),
				},
			}

			dbCon := db.ConnDbName("TestUpdateAccount")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()

					err = store.UpdateAccount(t.Context(), tc.updatePayload, tc.updateID)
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

						got, err := store.GetAccount(ctx, tc.updateID)
						if err != nil {
							t.Fatalf("expected account to be found, but got error: %v", err)
						}

						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(Account{}, "ID", "Currency")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
						// verify currency
						if got.Currency != tc.want.Currency {
							t.Errorf("expected currency %s, but got %s", tc.want.Currency, got.Currency)
						}

					}
				})
			}
		})
	}
}

func TestListAccounts(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			allAccounts := slices.Concat(sampleAccounts, sampleAccounts2)
			tcs := []struct {
				name string

				checkTenant string
				want        []Account
				wantErr     string
			}{
				{
					name:        "list all accounts sorted",
					checkTenant: tenant1,
					want:        allAccounts,
				},
			}

			dbCon := db.ConnDbName("ListAccounts")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}

			accountSampleData(t, store) // note: test operates on one set of data

			for _, tc := range tcs {
				t.Run(tc.name, func(t *testing.T) {
					ctx := t.Context()
					got, err := store.ListAccounts(ctx)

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

						if diff := cmp.Diff(got, tc.want, cmpopts.IgnoreFields(Account{}, "ID", "Currency")); diff != "" {
							t.Errorf("unexpected result (-want +got):\n%s", diff)
						}
					}
				})
			}
		})
	}
}

func TestListAccountsByCurrency(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListAccByCurrency")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store)

			ctx := t.Context()
			got, err := store.ListAccountsByCurrency(ctx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			// Expect 4 currency groups: EUR, USD, CHF, and empty (for UnknownAccountType)
			if len(got) != 4 {
				t.Fatalf("expected 4 currency groups, got %d", len(got))
			}

			// EUR accounts: acc1, acc3 (2 accounts with CashAccountType that store EUR)
			eurAccounts := got[currency.EUR]
			if len(eurAccounts) != 2 {
				t.Errorf("expected 2 EUR accounts, got %d", len(eurAccounts))
			}

			// USD accounts: acc2 (1 account)
			usdAccounts := got[currency.USD]
			if len(usdAccounts) != 1 {
				t.Errorf("expected 1 USD account, got %d", len(usdAccounts))
			}

			// CHF accounts: acc5 (1 account)
			chfAccounts := got[currency.CHF]
			if len(chfAccounts) != 1 {
				t.Errorf("expected 1 CHF account, got %d", len(chfAccounts))
			}

			// Empty currency accounts: acc4 (UnknownAccountType) and acc1tenant2 (Type 0)
			emptyAccounts := got[currency.Unit{}]
			if len(emptyAccounts) != 2 {
				t.Errorf("expected 2 accounts with empty currency, got %d", len(emptyAccounts))
			}
		})
	}
}

func TestListAccountsMap(t *testing.T) {
	for _, db := range testdbs.DBs() {
		t.Run(db.DbType(), func(t *testing.T) {
			dbCon := db.ConnDbName("TestListAccountsMap")
			store, err := NewStore(dbCon, nil)
			if err != nil {
				t.Fatal(err)
			}
			accountSampleData(t, store)

			ctx := t.Context()
			got, err := store.ListAccountsMap(ctx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			allAccounts := slices.Concat(sampleAccounts, sampleAccounts2)
			if len(got) != len(allAccounts) {
				t.Fatalf("expected %d accounts in map, got %d", len(allAccounts), len(got))
			}

			// Verify each account ID exists in the map and name matches
			for _, acc := range allAccounts {
				mapAcc, ok := got[acc.ID]
				if !ok {
					t.Errorf("expected account ID %d to be in map", acc.ID)
					continue
				}
				if mapAcc.Name != acc.Name {
					t.Errorf("account ID %d: expected name %q, got %q", acc.ID, acc.Name, mapAcc.Name)
				}
			}
		})
	}
}

func TestAccountTypeString(t *testing.T) {
	tcs := []struct {
		input AccountType
		want  string
	}{
		{UnknownAccountType, "Unknown"},
		{CashAccountType, "Cash"},
		{CheckinAccountType, "Checkin"},
		{SavingsAccountType, "Savings"},
		{InvestmentAccountType, "Investment"},
		{RestrictedStockAccountType, "RestrictedStock"},
		{AccountType(99), "Unknown"}, // unknown value falls to default
	}

	for _, tc := range tcs {
		t.Run(tc.want, func(t *testing.T) {
			got := tc.input.String()
			if got != tc.want {
				t.Errorf("AccountType(%d).String() = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

var sampleAccountProviders = []AccountProvider{
	{Name: "provider1", Description: "provider1", Icon: "bank", Accounts: []Account{}},             // 1
	{Name: "provider2", Description: "provider2", Icon: "wallet", Accounts: []Account{}},           // 2
	{Name: "provider3", Description: "provider3", Icon: "", Accounts: []Account{}},                 // 3 does not have accounts
	{Name: "provider4_tenant2", Description: "provider4t2", Icon: "credit", Accounts: []Account{}}, // 4 tenant2
}

var sampleAccounts = []Account{
	{ID: 1, Name: "acc1", Icon: "euro", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1},
	{ID: 2, Name: "acc2", Icon: "dollar", Currency: currency.USD, Type: CashAccountType, AccountProviderID: 2},
	{ID: 3, Name: "acc3", Icon: "", Currency: currency.EUR, Type: CashAccountType, AccountProviderID: 1},
	{ID: 4, Name: "acc4", Icon: "savings", Currency: currency.EUR, Type: UnknownAccountType, AccountProviderID: 1},
	{ID: 5, Name: "acc5", Icon: "chart", Currency: currency.CHF, Type: InvestmentAccountType, AccountProviderID: 1},
}

var sampleAccounts2 = []Account{
	{ID: 6, Name: "acc1tenant2", Icon: "foreign", Currency: currency.EUR, Type: 0, AccountProviderID: 4},
}

func accountSampleData(t *testing.T, store *Store) {
	t.Helper()
	ctx := t.Context()
	// =========================================
	// create accounts providers
	// =========================================

	provider1, err := store.CreateAccountProvider(ctx, sampleAccountProviders[0])
	if err != nil {
		t.Fatalf("error creating provider 1: %v", err)
	}
	provider2, err := store.CreateAccountProvider(ctx, sampleAccountProviders[1])
	if err != nil {
		t.Fatalf("error creating provider 2: %v", err)
	}
	provider3, err := store.CreateAccountProvider(ctx, sampleAccountProviders[2])
	if err != nil {
		t.Fatalf("error creating provider 2: %v", err)
	}
	_ = provider3

	provider4, err := store.CreateAccountProvider(ctx, sampleAccountProviders[3])
	if err != nil {
		t.Fatalf("error creating provider 2: %v", err)
	}

	// =========================================
	// create accounts
	// =========================================

	acc := sampleAccounts[0]
	acc.AccountProviderID = provider1
	account1, err := store.CreateAccount(ctx, acc)
	if err != nil {
		t.Fatalf("error creating account 1: %v", err)
	}
	_ = account1

	acc = sampleAccounts[1]
	acc.AccountProviderID = provider2
	account2, err := store.CreateAccount(ctx, acc)
	if err != nil {
		t.Fatalf("error creating account 2: %v", err)
	}
	_ = account2

	for i := 2; i < len(sampleAccounts); i++ {
		acc = sampleAccounts[i]
		acc.AccountProviderID = provider1
		_, err = store.CreateAccount(ctx, acc)
		if err != nil {
			t.Fatalf("error creating account 1: %v", err)
		}
	}
	for i := range sampleAccounts2 {
		acc2 := sampleAccounts2[i]
		acc2.AccountProviderID = provider4
		_, err := store.CreateAccount(ctx, acc2)
		if err != nil {
			t.Fatalf("error creating account 1: %v", err)
		}
	}
}
