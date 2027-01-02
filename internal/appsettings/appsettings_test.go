package appsettings

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testData is the DataSource of the tests. The fields can change while the store runs.
type testData struct {
	usage DataUsage
	err   error
}

func (d *testData) DataUsage(context.Context) (DataUsage, error) { return d.usage, d.err }

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

// newTestStore returns a store with the initial settings.
func newTestStore(t *testing.T, initial Settings, data *testData) *Store {
	t.Helper()
	store, err := NewStore(newTestDB(t), data)
	if err != nil {
		t.Fatal(err)
	}
	if initial.DateFormat == "" {
		initial.DateFormat = "YYYY-MM-DD"
	}
	if _, err := store.Init(t.Context(), initial); err != nil {
		t.Fatal(err)
	}
	return store
}

func get(t *testing.T, store *Store) State {
	t.Helper()
	state, err := store.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestNewStoreNeedsItsDependencies(t *testing.T) {
	if _, err := NewStore(nil, &testData{}); err == nil {
		t.Error("a nil database is accepted")
	}
	if _, err := NewStore(newTestDB(t), nil); err == nil {
		t.Error("a nil data source is accepted")
	}
}

func TestInitKeepsStoredSettings(t *testing.T) {
	db := newTestDB(t)
	first := Settings{DateFormat: "DD.MM.YYYY", TaxSimulator: true}
	for i, tc := range []struct {
		initial Settings
		created bool
	}{
		{first, true},
		{Settings{DateFormat: "YYYY-MM-DD", PensionSimulator: true}, false},
	} {
		store, err := NewStore(db, &testData{})
		if err != nil {
			t.Fatal(err)
		}
		created, err := store.Init(t.Context(), tc.initial)
		if err != nil {
			t.Fatal(err)
		}
		if created != tc.created {
			t.Errorf("start %d: created = %v, want %v", i+1, created, tc.created)
		}
		if diff := cmp.Diff(first, get(t, store).Settings); diff != "" {
			t.Errorf("start %d: unexpected settings (-want +got):\n%s", i+1, diff)
		}
	}
}

func TestInitRefusesABadDateFormat(t *testing.T) {
	store, err := NewStore(newTestDB(t), &testData{})
	if err != nil {
		t.Fatal(err)
	}
	var invalid ValidationError
	if _, err := store.Init(t.Context(), Settings{DateFormat: "hello"}); !errors.As(err, &invalid) {
		t.Errorf("got error %v, want a ValidationError", err)
	}
}

func TestGetBeforeInit(t *testing.T) {
	store, err := NewStore(newTestDB(t), &testData{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(t.Context()); err == nil {
		t.Error("got no error without stored settings")
	}
}

func TestUpdateChangesOnlyTheGivenFields(t *testing.T) {
	store := newTestStore(t, Settings{TaxSimulator: true, PensionSimulator: true}, &testData{})

	state, err := store.Update(t.Context(), Update{DateFormat: ptr("DD/MM/YYYY"), TaxSimulator: ptr(false), MortgageSimulator: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{DateFormat: "DD/MM/YYYY", PensionSimulator: true, MortgageSimulator: true}
	if diff := cmp.Diff(want, state.Settings); diff != "" {
		t.Errorf("unexpected answer (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(want, get(t, store).Settings); diff != "" {
		t.Errorf("unexpected stored settings (-want +got):\n%s", diff)
	}

	if state, err = store.Update(t.Context(), Update{}); err != nil || state.Settings != want {
		t.Errorf("an empty update: got %+v, %v, want no change", state.Settings, err)
	}
}

func TestUpdateOfEveryField(t *testing.T) {
	store := newTestStore(t, Settings{}, &testData{})
	yes := ptr(true)
	state, err := store.Update(t.Context(), Update{
		DateFormat: ptr("YY/MM/DD"), InvestmentInstruments: yes, Rsu: yes, FinancialSimulator: yes, TaxSimulator: yes,
		PaperTrading: yes, PensionSimulator: yes, MortgageSimulator: yes,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{
		DateFormat: "YY/MM/DD", InvestmentInstruments: true, Rsu: true, FinancialSimulator: true, TaxSimulator: true,
		PaperTrading: true, PensionSimulator: true, MortgageSimulator: true,
	}
	if diff := cmp.Diff(want, state.Settings); diff != "" {
		t.Errorf("unexpected settings (-want +got):\n%s", diff)
	}
}

func TestUpdateRefusesABadDateFormat(t *testing.T) {
	store := newTestStore(t, Settings{}, &testData{})
	var invalid ValidationError
	if _, err := store.Update(t.Context(), Update{DateFormat: ptr("hello"), TaxSimulator: ptr(true)}); !errors.As(err, &invalid) {
		t.Errorf("got error %v, want a ValidationError", err)
	}
	if got := get(t, store).Settings; got.TaxSimulator || got.DateFormat != "YYYY-MM-DD" {
		t.Errorf("the refused update changed the settings: %+v", got)
	}
}

func TestRequiredFeaturesAreOn(t *testing.T) {
	for _, tc := range []struct {
		name            string
		stored          Settings
		usage           DataUsage
		rsu             bool
		instruments     bool
		wantRequiredFor map[string]string
	}{
		{name: "nothing needs them"},
		{
			name: "restricted stock account", usage: DataUsage{RestrictedStock: true},
			rsu: true, instruments: true,
			wantRequiredFor: map[string]string{FeatureRsu: reasonRestrictedStock, FeatureInstruments: reasonRsu},
		},
		{
			name: "vest or forfeit transactions", usage: DataUsage{VestOrForfeit: true},
			rsu: true, instruments: true,
			wantRequiredFor: map[string]string{FeatureRsu: reasonVestOrForfeit, FeatureInstruments: reasonRsu},
		},
		{
			name: "investment account", usage: DataUsage{Investment: true}, instruments: true,
			wantRequiredFor: map[string]string{FeatureInstruments: reasonInvestment},
		},
		{
			name: "RSU is on", stored: Settings{Rsu: true}, rsu: true, instruments: true,
			wantRequiredFor: map[string]string{FeatureInstruments: reasonRsu},
		},
		{
			name: "paper trading is on", stored: Settings{PaperTrading: true}, instruments: true,
			wantRequiredFor: map[string]string{FeatureInstruments: reasonPaperTrading},
		},
		{
			name: "a stored feature is required too", stored: Settings{InvestmentInstruments: true}, usage: DataUsage{Investment: true},
			instruments:     true,
			wantRequiredFor: map[string]string{FeatureInstruments: reasonInvestment},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := get(t, newTestStore(t, tc.stored, &testData{usage: tc.usage}))
			if state.Settings.Rsu != tc.rsu || state.Settings.InvestmentInstruments != tc.instruments {
				t.Errorf("got RSU %v and instruments %v, want %v and %v",
					state.Settings.Rsu, state.Settings.InvestmentInstruments, tc.rsu, tc.instruments)
			}
			if len(state.Required) != len(tc.wantRequiredFor) || (len(tc.wantRequiredFor) > 0 && !cmp.Equal(tc.wantRequiredFor, state.Required)) {
				t.Errorf("required = %v, want %v", state.Required, tc.wantRequiredFor)
			}
		})
	}
}

func TestUpdateRefusesToTurnOffARequiredFeature(t *testing.T) {
	for _, tc := range []struct {
		name    string
		stored  Settings
		usage   DataUsage
		update  Update
		feature string // empty for no error
	}{
		{"RSU with a restricted stock account", Settings{Rsu: true}, DataUsage{RestrictedStock: true}, Update{Rsu: ptr(false)}, FeatureRsu},
		{"instruments with an investment account", Settings{InvestmentInstruments: true}, DataUsage{Investment: true}, Update{InvestmentInstruments: ptr(false)}, FeatureInstruments},
		{"instruments with paper trading on", Settings{PaperTrading: true, InvestmentInstruments: true}, DataUsage{}, Update{InvestmentInstruments: ptr(false)}, FeatureInstruments},
		{"instruments together with turning paper trading on", Settings{}, DataUsage{}, Update{PaperTrading: ptr(true), InvestmentInstruments: ptr(false)}, FeatureInstruments},
		{"instruments together with paper trading", Settings{PaperTrading: true, InvestmentInstruments: true}, DataUsage{}, Update{PaperTrading: ptr(false), InvestmentInstruments: ptr(false)}, ""},
		{"another setting", Settings{Rsu: true}, DataUsage{RestrictedStock: true}, Update{TaxSimulator: ptr(true)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newTestStore(t, tc.stored, &testData{usage: tc.usage})
			before := get(t, store)
			_, err := store.Update(t.Context(), tc.update)
			if tc.feature == "" {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				return
			}
			var required *RequiredError
			if !errors.As(err, &required) {
				t.Fatalf("got error %v, want a RequiredError", err)
			}
			if required.Feature != tc.feature || required.Reason == "" {
				t.Errorf("got %+v, want the feature %s with a reason", required, tc.feature)
			}
			if diff := cmp.Diff(before, get(t, store)); diff != "" {
				t.Errorf("the refused update changed the settings (-before +after):\n%s", diff)
			}
		})
	}
}

// A feature that only another one needs goes off again with it: the stored choice of the user stays.
func TestRequiredFeatureGoesOffAgain(t *testing.T) {
	data := &testData{usage: DataUsage{Investment: true}}
	store := newTestStore(t, Settings{}, data)
	if !get(t, store).Settings.InvestmentInstruments {
		t.Fatal("instruments are off although an investment account exists")
	}
	data.usage = DataUsage{}
	if get(t, store).Settings.InvestmentInstruments {
		t.Error("instruments stay on without an investment account")
	}
}

func TestDataSourceError(t *testing.T) {
	data := &testData{}
	store := newTestStore(t, Settings{}, data)
	data.err = errors.New("no data")
	if _, err := store.Get(t.Context()); !errors.Is(err, data.err) {
		t.Errorf("Get: got error %v, want %v", err, data.err)
	}
	if _, err := store.Update(t.Context(), Update{TaxSimulator: ptr(true)}); !errors.Is(err, data.err) {
		t.Errorf("Update: got error %v, want %v", err, data.err)
	}
}

// The backup reads and writes the choices of the user, and not what the data requires.
func TestExportAndRestore(t *testing.T) {
	source := newTestStore(t, Settings{DateFormat: "DD.MM.YYYY", MortgageSimulator: true}, &testData{usage: DataUsage{RestrictedStock: true}})
	exported, err := source.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := Settings{DateFormat: "DD.MM.YYYY", MortgageSimulator: true}
	if exported != want {
		t.Errorf("exported %+v, want %+v", exported, want)
	}

	target := newTestStore(t, Settings{TaxSimulator: true}, &testData{})
	errRollback := errors.New("rollback")
	err = target.db.Transaction(func(tx *gorm.DB) error {
		if err := target.WithTx(tx).Restore(t.Context(), exported); err != nil {
			return err
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	if !get(t, target).Settings.TaxSimulator {
		t.Error("WithTx does not write in the transaction")
	}
	if err := target.Restore(t.Context(), exported); err != nil {
		t.Fatal(err)
	}
	if got := get(t, target).Settings; got != want {
		t.Errorf("restored %+v, want %+v", got, want)
	}

	var invalid ValidationError
	if err := target.Restore(t.Context(), Settings{DateFormat: "x"}); !errors.As(err, &invalid) {
		t.Errorf("got error %v, want a ValidationError", err)
	}
}

func TestValidateDateFormat(t *testing.T) {
	for format, valid := range map[string]bool{
		"YYYY-MM-DD": true, "DD/MM/YYYY": true, "MM.DD.YYYY": true, "DD-MM-YY": true, "YY/MM/DD": true,
		"": false, "2006-01-02": false, "yyyy-mm-dd": false, "YYYY-MM": false, "YYYY-DD-DD": false,
		"DD-MM-DD": false, "YYYY_MM_DD": false, "hello": false,
	} {
		if err := ValidateDateFormat(format); (err == nil) != valid {
			t.Errorf("%q: got error %v, want valid %v", format, err, valid)
		}
	}
}

func ptr[T any](v T) *T { return &v }
