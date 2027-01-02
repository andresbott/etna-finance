package cmd

import (
	"bytes"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
)

func TestInitialSettingsKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  cfgSources
		want []string
	}{
		{name: "nothing set"},
		{name: "other settings", src: cfgSources{file: "Settings: {MainCurrency: EUR, MaxAttachmentSizeMB: 5.0}"}},
		{name: "file, also with the default value", src: cfgSources{file: "Settings: {DateFormat: YYYY-MM-DD, Rsu: false}"}, want: []string{"DateFormat", "Rsu"}},
		{name: "environment", src: cfgSources{env: map[string]string{"ETNA_SETTINGS_PAPERTRADING": "true"}}, want: []string{"PaperTrading"}},
		{name: ".env file", src: cfgSources{dotEnv: map[string]string{"ETNA_SETTINGS_TAXSIMULATOR": "true"}}, want: []string{"TaxSimulator"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(cfg.InitialSettingsKeys, tc.want) {
				t.Errorf("got %v, want %v", cfg.InitialSettingsKeys, tc.want)
			}
		})
	}
}

// The templates must not set the keys: the next start would then warn about them.
func TestDefaultConfigYAMLHasNoInitialSettings(t *testing.T) {
	cfg, err := loadTestCfg(t, cfgSources{file: defaultConfigYAML})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.InitialSettingsKeys) > 0 {
		t.Errorf("the generated config sets %v", cfg.InitialSettingsKeys)
	}
	for _, key := range initialSettingsKeys {
		if !strings.Contains(defaultConfigYAML, "# "+key+":") {
			t.Errorf("the generated config does not describe %s", key)
		}
	}
}

// Only the first start reads the date format, so initSettings checks it and not the config loader.
func TestConfigLoadsABadInitialDateFormat(t *testing.T) {
	if _, err := loadTestCfg(t, cfgSources{file: "Settings: {DateFormat: hello}"}); err != nil {
		t.Errorf("got error %v, want none", err)
	}
}

func TestInitSettings(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), dbFile)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	finance, err := accounting.NewStore(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	all := AppSettings{
		DateFormat: "DD/MM/YYYY", MainCurrency: "CHF", InvestmentInstruments: true, Rsu: true, FinancialSimulator: true,
		TaxSimulator: true, PaperTrading: true, PensionSimulator: true, MortgageSimulator: true,
	}
	want := appsettings.Settings{
		DateFormat: "DD/MM/YYYY", InvestmentInstruments: true, Rsu: true, FinancialSimulator: true,
		TaxSimulator: true, PaperTrading: true, PensionSimulator: true, MortgageSimulator: true,
	}
	for _, start := range []struct {
		name     string
		cfg      AppCfg
		wantWarn bool
	}{
		{"first start takes the config", AppCfg{Settings: all, InitialSettingsKeys: []string{"DateFormat", "Rsu"}}, false},
		{"later start ignores it", AppCfg{Settings: AppSettings{DateFormat: "YYYY-MM-DD"}, InitialSettingsKeys: []string{"DateFormat", "Rsu"}}, true},
		{"later start ignores a bad value too", AppCfg{Settings: AppSettings{DateFormat: "hello"}, InitialSettingsKeys: []string{"DateFormat", "Rsu"}}, true},
		{"later start without the keys", AppCfg{Settings: AppSettings{DateFormat: "YYYY-MM-DD"}}, false},
	} {
		var out bytes.Buffer
		store, err := initSettings(db, start.cfg, finance, slog.New(slog.NewTextHandler(&out, nil)))
		if err != nil {
			t.Fatalf("%s: %v", start.name, err)
		}
		if got, err := store.Export(t.Context()); err != nil || got != want {
			t.Errorf("%s: got %+v, error %v, want %+v", start.name, got, err, want)
		}
		if warned := strings.Contains(out.String(), "level=WARN"); warned != start.wantWarn {
			t.Errorf("%s: got the log %q, want a warning: %v", start.name, out.String(), start.wantWarn)
		}
		if start.wantWarn && !strings.Contains(out.String(), "Settings.DateFormat, Settings.Rsu") {
			t.Errorf("the warning %q does not name the keys", out.String())
		}
	}
}
