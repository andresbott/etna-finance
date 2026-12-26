package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andresbott/etna/internal/marketdata"
)

func TestServerCfgAddr(t *testing.T) {
	tests := []struct {
		name   string
		bindIP string
		want   string
	}{
		{name: "empty listens on all interfaces", bindIP: "", want: ":8085"},
		{name: "ipv4", bindIP: "192.168.1.10", want: "192.168.1.10:8085"},
		{name: "ipv6", bindIP: "::1", want: "[::1]:8085"},
		{name: "ipv6 in brackets", bindIP: "[::1]", want: "[::1]:8085"},
		{name: "host name", bindIP: "localhost", want: "localhost:8085"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (serverCfg{BindIP: tt.bindIP, Port: 8085}).Addr(); got != tt.want {
				t.Errorf("Addr() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateSettings(t *testing.T) {
	valid := AppSettings{
		DateFormat:            "YYYY-MM-DD",
		MainCurrency:          "CHF",
		AdditionalCurrencies:  nil,
		InvestmentInstruments: false,
		Rsu:                   false,
	}

	tests := []struct {
		name    string
		modify  func(AppSettings) AppSettings
		wantErr bool
	}{
		{
			name:    "valid defaults",
			modify:  func(s AppSettings) AppSettings { return s },
			wantErr: false,
		},
		// Date format
		{
			name:    "valid date DD/MM/YYYY",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "DD/MM/YYYY"; return s },
			wantErr: false,
		},
		{
			name:    "valid date MM.DD.YYYY",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "MM.DD.YYYY"; return s },
			wantErr: false,
		},
		{
			name:    "valid date DD-MM-YY",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "DD-MM-YY"; return s },
			wantErr: false,
		},
		{
			name:    "valid date YY/MM/DD",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "YY/MM/DD"; return s },
			wantErr: false,
		},
		{
			name:    "invalid date format empty",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = ""; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format go style",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "2006-01-02"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format lowercase",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "yyyy-mm-dd"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format missing day",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "YYYY-MM"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format missing month",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "YYYY-DD-DD"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format missing year",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "DD-MM-DD"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format bad separator",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "YYYY_MM_DD"; return s },
			wantErr: true,
		},
		{
			name:    "invalid date format random string",
			modify:  func(s AppSettings) AppSettings { s.DateFormat = "hello"; return s },
			wantErr: true,
		},
		// Currencies (MainCurrency is implicit; AdditionalCurrencies must not repeat it)
		{
			name:    "valid multiple additional currencies",
			modify:  func(s AppSettings) AppSettings { s.AdditionalCurrencies = []string{"USD", "EUR"}; return s },
			wantErr: false,
		},
		{
			name:    "invalid main currency lowercase",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "chf"; return s },
			wantErr: true,
		},
		{
			name:    "invalid main currency too short",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "CH"; return s },
			wantErr: true,
		},
		{
			name:    "invalid main currency too long",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "CHFF"; return s },
			wantErr: true,
		},
		{
			name:    "invalid main currency with numbers",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "CH1"; return s },
			wantErr: true,
		},
		{
			name:    "invalid main currency empty string",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = ""; return s },
			wantErr: true,
		},
		{
			name:    "valid empty additional currencies",
			modify:  func(s AppSettings) AppSettings { s.AdditionalCurrencies = []string{}; return s },
			wantErr: false,
		},
		{
			name: "invalid additional contains main currency",
			modify: func(s AppSettings) AppSettings {
				s.AdditionalCurrencies = []string{"CHF", "EUR"}
				return s
			},
			wantErr: true,
		},
		{
			name:    "invalid one bad currency in additional",
			modify:  func(s AppSettings) AppSettings { s.AdditionalCurrencies = []string{"bad", "EUR"}; return s },
			wantErr: true,
		},
		{
			name:    "invalid main currency format",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "usd"; return s },
			wantErr: true,
		},
		// ISO 4217 specific: valid format but not a real currency
		{
			name:    "invalid main currency not in ISO 4217",
			modify:  func(s AppSettings) AppSettings { s.MainCurrency = "ZZZ"; return s },
			wantErr: true,
		},
		{
			name:    "valid historical currency BAM",
			modify:  func(s AppSettings) AppSettings { s.AdditionalCurrencies = []string{"BAM"}; return s },
			wantErr: false,
		},
		{
			name:    "valid additional JPY and GBP",
			modify:  func(s AppSettings) AppSettings { s.AdditionalCurrencies = []string{"JPY", "GBP"}; return s },
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tt.modify(valid)
			err := validateSettings(s)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateSettings() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// The config library takes a key from the field name or from the config tag. The keys are in the config files of the
// users, so a rename of a field must not change them.
func TestConfigKeyNames(t *testing.T) {
	tests := []struct {
		name string
		src  cfgSources
	}{
		{name: "config file", src: cfgSources{file: "Server: {BindIp: 127.0.0.2}\nObservability: {BindIp: 127.0.0.3}\n" +
			"MarketDataImporters: {Massive: {ApiKeys: [one, two]}}\n" +
			"MarketData: {Retention: {PriceYears: 20, EpsYears: 15, FxYears: 12}}\n"}},
		{name: "environment", src: cfgSources{env: map[string]string{
			"ETNA_SERVER_BINDIP": "127.0.0.2", "ETNA_OBSERVABILITY_BINDIP": "127.0.0.3",
			"ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0": "one", "ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_1": "two",
			"ETNA_MARKETDATA_RETENTION_PRICEYEARS": "20", "ETNA_MARKETDATA_RETENTION_EPSYEARS": "15",
			"ETNA_MARKETDATA_RETENTION_FXYEARS": "12",
		}}},
		{name: ".env file", src: cfgSources{dotEnv: map[string]string{
			"ETNA_SERVER_BINDIP": "127.0.0.2", "ETNA_OBSERVABILITY_BINDIP": "127.0.0.3",
			"ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0": "one", "ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_1": "two",
			"ETNA_MARKETDATA_RETENTION_PRICEYEARS": "20", "ETNA_MARKETDATA_RETENTION_EPSYEARS": "15",
			"ETNA_MARKETDATA_RETENTION_FXYEARS": "12",
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, tt.src)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{cfg.Server.Addr(), cfg.Obs.Addr()}
			got = append(got, cfg.MarketDataImporters.Massive.APIKeys...)
			if want := []string{"127.0.0.2:8085", "127.0.0.3:9090", "one", "two"}; !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
			if want := (RetentionCfg{PriceYears: 20, EPSYears: 15, FXYears: 12}); cfg.MarketData.Retention != want {
				t.Errorf("retention = %+v, want %+v", cfg.MarketData.Retention, want)
			}
		})
	}
}

func TestRetentionConfig(t *testing.T) {
	const year = 365 * 24 * time.Hour
	valid := []struct {
		name string
		file string
		want marketdata.Retention
	}{
		{name: "defaults", want: marketdata.Retention{Price: 10 * year, EPS: 10 * year, FX: 10 * year}},
		{
			name: "one key", file: "MarketData: {Retention: {PriceYears: 40}}",
			want: marketdata.Retention{Price: 40 * year, EPS: 10 * year, FX: 10 * year},
		},
		{
			name: "limits", file: "MarketData: {Retention: {PriceYears: 100, EpsYears: 1, FxYears: 100}}",
			want: marketdata.Retention{Price: 100 * year, EPS: year, FX: 100 * year},
		},
	}
	for _, tt := range valid {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, cfgSources{file: tt.file})
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.MarketData.Retention.toRetention()
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("retention = %+v, want %+v", got, tt.want)
			}
		})
	}

	for key, env := range map[string]string{
		"PriceYears": "ETNA_MARKETDATA_RETENTION_PRICEYEARS",
		"EpsYears":   "ETNA_MARKETDATA_RETENTION_EPSYEARS",
		"FxYears":    "ETNA_MARKETDATA_RETENTION_FXYEARS",
	} {
		for _, years := range []int{0, -1, 101} {
			t.Run(fmt.Sprintf("%s %d is refused", key, years), func(t *testing.T) {
				_, err := loadTestCfg(t, cfgSources{file: fmt.Sprintf("MarketData: {Retention: {%s: %d}}", key, years)})
				if err == nil {
					t.Fatal("the config loads, want an error")
				}
				if want := "MarketData.Retention." + key + " (" + env + ")"; !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			})
		}
	}
}
