package backup

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andresbott/etna/internal/appsettings"
)

// noFeatureData says that no data needs a feature.
type noFeatureData struct{}

func (noFeatureData) DataUsage(context.Context) (appsettings.DataUsage, error) {
	return appsettings.DataUsage{}, nil
}

func (s scheduleTestStores) setSettings(t *testing.T, in appsettings.Settings) {
	t.Helper()
	if err := s.settings.Restore(t.Context(), in); err != nil {
		t.Fatal(err)
	}
}

func (s scheduleTestStores) checkSettings(t *testing.T, want appsettings.Settings) {
	t.Helper()
	got, err := s.settings.Export(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got the settings %+v, want %+v", got, want)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	// two sets that together turn every feature on once, so a mixed up field shows
	for _, want := range []appsettings.Settings{
		{DateFormat: "DD.MM.YYYY", InvestmentInstruments: true, FinancialSimulator: true, PaperTrading: true, MortgageSimulator: true},
		{DateFormat: "MM/DD/YY", Rsu: true, FinancialSimulator: true, TaxSimulator: true},
		{DateFormat: "YYYY-MM-DD", Rsu: true, PensionSimulator: true, PaperTrading: true},
	} {
		source := newRestoreTarget(t)
		source.setSettings(t, want)
		target := newRestoreTarget(t)
		target.setSettings(t, appsettings.Settings{DateFormat: "YY-MM-DD", TaxSimulator: true})
		if err := target.restoreFile(t, source.backup(t)); err != nil {
			t.Fatal(err)
		}
		target.checkSettings(t, want)
	}
}

// A backup without settings is from an older version, or from stores without settings.
func TestRestoreWithoutSettingsKeepsThem(t *testing.T) {
	s := newRestoreTarget(t)
	stores := s.stores()
	stores.Settings = nil
	withoutStore := filepath.Join(t.TempDir(), "backup.zip")
	if err := ExportToFile(t.Context(), stores, withoutStore); err != nil {
		t.Fatal(err)
	}
	want := appsettings.Settings{DateFormat: "DD/MM/YYYY", PensionSimulator: true}
	for name, file := range map[string]string{"old backup": oldBackup, "no store": withoutStore} {
		t.Run(name, func(t *testing.T) {
			target := newRestoreTarget(t)
			target.setSettings(t, want)
			if err := target.restoreFile(t, file); err != nil {
				t.Fatal(err)
			}
			target.checkSettings(t, want)
		})
	}
	if err := Import(t.Context(), stores, s.backup(t), nil); err != nil {
		t.Errorf("import of settings without a store: %v", err)
	}
}

func TestRestoreRefusesABadDateFormat(t *testing.T) {
	content, err := json.Marshal(settingsV1{DateFormat: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	target := newRestoreTarget(t)
	entries := slices.DeleteFunc(readZipEntries(t, target.backup(t)), func(e zipEntry) bool { return e.name == settingsFile })
	file := writeTestZip(t, zipBytes(t, append(entries, zipEntry{name: settingsFile, content: content})))
	before := target.snapshot(t)
	if err := target.restoreFile(t, file); !errors.Is(err, ErrInvalidBackup) || !strings.Contains(err.Error(), "date format") {
		t.Errorf("got error %v, want an ErrInvalidBackup about the date format", err)
	}
	target.checkUnchanged(t, before)
}

func TestRestoreSettingsDatabaseError(t *testing.T) {
	source := newRestoreTarget(t)
	source.setSettings(t, appsettings.Settings{DateFormat: "DD.MM.YYYY", TaxSimulator: true})
	file := source.backup(t)
	target := newRestoreTarget(t)
	before := target.snapshot(t)
	target.mustExec(t, "CREATE TRIGGER test_fail BEFORE UPDATE ON app_settings BEGIN SELECT RAISE(ABORT, 'forced failure'); END")
	err := target.restoreFile(t, file)
	target.mustExec(t, "DROP TRIGGER test_fail")
	if err == nil || !strings.Contains(err.Error(), "forced failure") || errors.Is(err, ErrInvalidBackup) {
		t.Errorf("got error %v, want the forced failure", err)
	}
	target.checkUnchanged(t, before)
}
