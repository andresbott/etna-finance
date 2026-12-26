package cmd

import (
	"fmt"
	"net/url"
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
			"MarketDataImporters: {FXProvider: massive, Frankfurter: {BaseUrl: \"http://fx.local\", Providers: boc}, Massive: {ApiKeys: [one, two]}}\n" +
			"MarketData: {Retention: {PriceYears: 20, EpsYears: 15, FxYears: 12}}\n"}},
		{name: "environment", src: cfgSources{env: map[string]string{
			"ETNA_SERVER_BINDIP": "127.0.0.2", "ETNA_OBSERVABILITY_BINDIP": "127.0.0.3",
			"ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0": "one", "ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_1": "two",
			"ETNA_MARKETDATAIMPORTERS_FXPROVIDER": "massive", "ETNA_MARKETDATAIMPORTERS_FRANKFURTER_BASEURL": "http://fx.local",
			"ETNA_MARKETDATA_RETENTION_PRICEYEARS": "20", "ETNA_MARKETDATA_RETENTION_EPSYEARS": "15",
			"ETNA_MARKETDATA_RETENTION_FXYEARS": "12", "ETNA_MARKETDATAIMPORTERS_FRANKFURTER_PROVIDERS": "boc",
		}}},
		{name: ".env file", src: cfgSources{dotEnv: map[string]string{
			"ETNA_SERVER_BINDIP": "127.0.0.2", "ETNA_OBSERVABILITY_BINDIP": "127.0.0.3",
			"ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0": "one", "ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_1": "two",
			"ETNA_MARKETDATAIMPORTERS_FXPROVIDER": "massive", "ETNA_MARKETDATAIMPORTERS_FRANKFURTER_BASEURL": "http://fx.local",
			"ETNA_MARKETDATA_RETENTION_PRICEYEARS": "20", "ETNA_MARKETDATA_RETENTION_EPSYEARS": "15",
			"ETNA_MARKETDATA_RETENTION_FXYEARS": "12", "ETNA_MARKETDATAIMPORTERS_FRANKFURTER_PROVIDERS": "boc",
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
			if got := cfg.MarketDataImporters.FXProvider; got != "massive" {
				t.Errorf("FX provider = %q, want massive", got)
			}
			if want := (FrankfurterImporterConfig{BaseURL: "http://fx.local", Providers: "boc"}); cfg.MarketDataImporters.Frankfurter != want {
				t.Errorf("frankfurter = %+v, want %+v", cfg.MarketDataImporters.Frankfurter, want)
			}
		})
	}
}

func TestNormalizeMarketDataImporters(t *testing.T) {
	const (
		baseURL     = "https://api.frankfurter.dev"
		defaultInfo = "FX rates: frankfurter (https://api.frankfurter.dev, providers: ecb)"
		blendedInfo = "FX rates: frankfurter (https://api.frankfurter.dev, blended rates)"
	)
	withPassword := (&url.URL{Scheme: "https", User: url.UserPassword("etna", "test"), Host: "fx.local"}).String()
	// Each case changes the defaults.
	for _, tc := range []struct {
		name     string
		modify   func(*MarketDataImportersCfg)
		want     FrankfurterImporterConfig
		provider string
		info     string
	}{
		{
			name: "defaults", modify: func(*MarketDataImportersCfg) {},
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb"}, info: defaultInfo,
		},
		{
			name: "empty provider", modify: func(c *MarketDataImportersCfg) { c.FXProvider = " " },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb"}, info: defaultInfo,
		},
		{
			name: "massive", modify: func(c *MarketDataImportersCfg) { c.FXProvider = " Massive " },
			provider: "massive", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb"}, info: "FX rates: massive",
		},
		{
			name: "own instance", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.BaseURL = " http://fx.local:8080/ " },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: "http://fx.local:8080", Providers: "ecb"},
			info: "FX rates: frankfurter (http://fx.local:8080, providers: ecb)",
		},
		{
			name: "own instance with a password", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.BaseURL = withPassword },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: withPassword, Providers: "ecb"},
			info: "FX rates: frankfurter (https://etna:xxxxx@fx.local, providers: ecb)",
		},
		{
			name: "empty base URL", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.BaseURL = "" },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb"}, info: defaultInfo,
		},
		{
			name: "no providers", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.Providers = "" },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL}, info: blendedInfo,
		},
		{
			name: "blank providers", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.Providers = " " },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL}, info: blendedInfo,
		},
		{
			name: "providers with spaces", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.Providers = " ecb " },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb"}, info: defaultInfo,
		},
		{
			name: "several providers with spaces and empty keys", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.Providers = " ecb, boc ,, " },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL, Providers: "ecb,boc"},
			info: "FX rates: frankfurter (https://api.frankfurter.dev, providers: ecb,boc)",
		},
		{
			name: "only commas and spaces", modify: func(c *MarketDataImportersCfg) { c.Frankfurter.Providers = " , ," },
			provider: "frankfurter", want: FrankfurterImporterConfig{BaseURL: baseURL}, info: blendedInfo,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := defaultCfg.MarketDataImporters
			tc.modify(&c)
			info, err := normalizeMarketDataImporters(&c)
			if err != nil {
				t.Fatal(err)
			}
			if c.FXProvider != tc.provider {
				t.Errorf("FX provider = %q, want %q", c.FXProvider, tc.provider)
			}
			if c.Frankfurter != tc.want {
				t.Errorf("frankfurter = %+v, want %+v", c.Frankfurter, tc.want)
			}
			if info != tc.info {
				t.Errorf("info = %q, want %q", info, tc.info)
			}
		})
	}
}

func TestNormalizeMarketDataImporters_refused(t *testing.T) {
	const urlKey = "MarketDataImporters.Frankfurter.BaseUrl (ETNA_MARKETDATAIMPORTERS_FRANKFURTER_BASEURL)"
	for _, tc := range []struct {
		name string
		file string
		want []string
	}{
		{
			name: "unknown provider", file: "FXProvider: yahoo",
			want: []string{"MarketDataImporters.FXProvider (ETNA_MARKETDATAIMPORTERS_FXPROVIDER)", "frankfurter, massive"},
		},
		{name: "URL without a scheme", file: "Frankfurter: {BaseUrl: api.frankfurter.dev}", want: []string{urlKey}},
		{name: "URL with another scheme", file: `Frankfurter: {BaseUrl: "ftp://x"}`, want: []string{urlKey}},
		{name: "URL without a host", file: `Frankfurter: {BaseUrl: "http://:8080"}`, want: []string{urlKey}},
		{name: "URL that does not parse", file: `Frankfurter: {BaseUrl: "http://fx.local:port"}`, want: []string{urlKey}},
		{name: "URL with a query", file: `Frankfurter: {BaseUrl: "http://fx.local?a=b"}`, want: []string{urlKey, "query"}},
		{name: "URL with an empty query", file: `Frankfurter: {BaseUrl: "http://fx.local/?"}`, want: []string{urlKey, "query"}},
		{name: "URL with a fragment", file: `Frankfurter: {BaseUrl: "http://fx.local/#f"}`, want: []string{urlKey, "fragment"}},
		{name: "URL with an empty fragment", file: `Frankfurter: {BaseUrl: "http://fx.local#"}`, want: []string{urlKey, "fragment"}},
		{name: "URL with an @ in the path", file: `Frankfurter: {BaseUrl: "http://fx.local/a@b"}`, want: []string{urlKey, "@ in the path"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestCfg(t, cfgSources{file: "MarketDataImporters: {" + tc.file + "}"})
			if err == nil {
				t.Fatal("the config loads, want an error")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

// A refused base URL can hold a password, also in a form that url.URL.Redacted does not find.
func TestNormalizeMarketDataImporters_hidesPassword(t *testing.T) {
	const password = "hidden"
	for _, tc := range []struct {
		name string
		url  string
	}{
		{name: "another scheme", url: "ftp://u:" + password + "@fx.local"},
		{name: "no scheme", url: "u:" + password + "@fx.local"},
		{name: "no host", url: "http://u:" + password + "@:8080"},
		{name: "does not parse", url: "http://u:" + password + "%pw@fx.local"},
		{name: "query", url: "http://u:" + password + "@fx.local?a=b"},
		{name: "fragment", url: "http://u:" + password + "@fx.local#f"},
		{name: "slash in the password", url: "http://u:12/" + password + "@fx.local"},
		{name: "slash in the password and an encoded @", url: "http://u:12/" + password + "%40fx.local"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := defaultCfg.MarketDataImporters
			c.Frankfurter.BaseURL = tc.url
			_, err := normalizeMarketDataImporters(&c)
			if err == nil {
				t.Fatal("the URL is accepted, want an error")
			}
			if strings.Contains(err.Error(), password) {
				t.Errorf("error %q contains the password", err)
			}
		})
	}
}

// The generated config file has the keys of the exchange rate source, with the default values.
func TestDefaultConfigYAMLFX(t *testing.T) {
	const line = "\n  FXProvider: frankfurter\n"
	if !strings.Contains(defaultConfigYAML, line) {
		t.Fatalf("the generated config does not contain %q", line)
	}
	for provider, file := range map[string]string{
		"frankfurter": defaultConfigYAML,
		"massive":     strings.Replace(defaultConfigYAML, line, "\n  FXProvider: massive\n", 1),
	} {
		t.Run(provider, func(t *testing.T) {
			cfg, err := loadTestCfg(t, cfgSources{file: file})
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.MarketDataImporters.FXProvider; got != provider {
				t.Errorf("FX provider = %q, want %q", got, provider)
			}
			if want := (FrankfurterImporterConfig{BaseURL: "https://api.frankfurter.dev", Providers: "ecb"}); cfg.MarketDataImporters.Frankfurter != want {
				t.Errorf("frankfurter = %+v, want %+v", cfg.MarketDataImporters.Frankfurter, want)
			}
		})
	}
	// The built-in defaults hide a missing key, so look for these two in the text.
	for _, line := range []string{"\n    BaseUrl: \"https://api.frankfurter.dev\"\n", "\n    Providers: \"ecb\"\n"} {
		if !strings.Contains(defaultConfigYAML, line) {
			t.Errorf("the generated config does not contain %q", line)
		}
	}
}

// The config library ignores an empty environment variable, so a blank one has to select the blended rates.
func TestFrankfurterProvidersSources(t *testing.T) {
	const key = "ETNA_MARKETDATAIMPORTERS_FRANKFURTER_PROVIDERS"
	for _, tc := range []struct {
		name string
		src  cfgSources
		want string
	}{
		{name: "not set", want: "ecb"},
		{name: "empty in the file", src: cfgSources{file: `MarketDataImporters: {Frankfurter: {Providers: ""}}`}, want: ""},
		{name: "YAML list in the file is ignored", src: cfgSources{file: `MarketDataImporters: {Frankfurter: {Providers: [boc, fed]}}`}, want: "ecb"},
		{name: "blank in the environment", src: cfgSources{env: map[string]string{key: " "}}, want: ""},
		{name: "empty in the environment", src: cfgSources{env: map[string]string{key: ""}}, want: "ecb"},
		{name: "quoted blank in .env", src: cfgSources{dotEnv: map[string]string{key: `" "`}}, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.MarketDataImporters.Frankfurter.Providers; got != tc.want {
				t.Errorf("providers = %q, want %q", got, tc.want)
			}
			source := "providers: " + tc.want
			if tc.want == "" {
				source = "blended rates"
			}
			if want := (Msg{Level: "info", Msg: "FX rates: frankfurter (https://api.frankfurter.dev, " + source + ")"}); !slices.Contains(cfg.Msgs, want) {
				t.Errorf("messages %v do not contain %v", cfg.Msgs, want)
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
