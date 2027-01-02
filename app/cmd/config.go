package cmd

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-bumbu/config"
	"golang.org/x/text/currency"

	"github.com/andresbott/etna/app/router"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
)

type AppCfg struct {
	Server              serverCfg
	Obs                 serverCfg `config:"Observability"`
	Auth                authConfig
	Env                 Env
	Settings            AppSettings
	MarketData          MarketDataCfg
	MarketDataImporters MarketDataImportersCfg
	Msgs                []Msg
	DataDir             string
	// InitialSettingsKeys are the keys of initialSettingsKeys that the config sets, see initSettings.
	InitialSettingsKeys []string
}

// MarketDataCfg holds the settings of the stored market data.
type MarketDataCfg struct {
	Retention RetentionCfg
}

// RetentionCfg is how many years the market data is kept. The cleanup deletes older data.
type RetentionCfg struct {
	PriceYears int
	EPSYears   int `config:"EpsYears"` // the tag keeps the config key EpsYears
	FXYears    int `config:"FxYears"`  // the tag keeps the config key FxYears
}

// maxRetentionYears keeps the retention far below the 292 years where a time.Duration overflows. An overflow could wrap
// to a short retention, and the next cleanup would delete data.
const maxRetentionYears = 100

// toRetention checks the years and converts them for the market data store. A year has 365 days.
func (c RetentionCfg) toRetention() (marketdata.Retention, error) {
	for _, v := range []struct {
		key   string
		years int
	}{
		{key: "MarketData.Retention.PriceYears (ETNA_MARKETDATA_RETENTION_PRICEYEARS)", years: c.PriceYears},
		{key: "MarketData.Retention.EpsYears (ETNA_MARKETDATA_RETENTION_EPSYEARS)", years: c.EPSYears},
		{key: "MarketData.Retention.FxYears (ETNA_MARKETDATA_RETENTION_FXYEARS)", years: c.FXYears},
	} {
		if v.years < 1 || v.years > maxRetentionYears {
			return marketdata.Retention{}, fmt.Errorf("%s is %d: must be a whole number of years from 1 to %d", v.key, v.years, maxRetentionYears)
		}
	}
	const year = 365 * 24 * time.Hour
	return marketdata.Retention{
		Price: time.Duration(c.PriceYears) * year,
		EPS:   time.Duration(c.EPSYears) * year,
		FX:    time.Duration(c.FXYears) * year,
	}, nil
}

// The values of MarketDataImportersCfg.FXProvider.
const (
	FXProviderFrankfurter = "frankfurter"
	FXProviderMassive     = "massive"
)

// MarketDataImportersCfg holds the sources of external market data. Massive serves the stock data (prices, ticker
// details, EPS and splits), and FXProvider chooses the source of the exchange rates.
type MarketDataImportersCfg struct {
	FXProvider  string // frankfurter | massive, empty means frankfurter, see normalizeMarketDataImporters
	Frankfurter FrankfurterImporterConfig
	Massive     MarketDataImporterConfig
}

// FrankfurterImporterConfig holds the settings of the Frankfurter API. It needs no API key.
type FrankfurterImporterConfig struct {
	BaseURL   string `config:"BaseUrl"` // the tag keeps the config key BaseUrl
	Providers string // Frankfurter provider keys, separated by commas; empty means the blended rates of all providers
}

// MarketDataImporterConfig holds per-importer settings (e.g. API keys).
type MarketDataImporterConfig struct {
	APIKeys []string `config:"ApiKeys"` // the tag keeps the config key ApiKeys
}

// AppSettings is the section Settings. The keys of initialSettingsKeys are only initial values: the user changes these
// settings in the UI.
type AppSettings struct {
	MainCurrency         string
	AdditionalCurrencies []string // currencies to track; main currency is implicit, do not repeat
	MaxAttachmentSizeMB  float64  // max upload size in MB; 0 = default (10 MB)

	DateFormat            string
	InvestmentInstruments bool
	Rsu                   bool
	FinancialSimulator    bool
	TaxSimulator          bool
	PaperTrading          bool
	PensionSimulator      bool
	MortgageSimulator     bool
}

// initialSettingsKeys are the keys of the section Settings that Etna reads only on the first start.
var initialSettingsKeys = []string{
	"DateFormat", "InvestmentInstruments", "Rsu", "FinancialSimulator", "TaxSimulator", "PaperTrading", "PensionSimulator",
	"MortgageSimulator",
}

// initial returns the settings that the first start stores in the database.
func (s AppSettings) initial() appsettings.Settings {
	return appsettings.Settings{
		DateFormat: s.DateFormat, InvestmentInstruments: s.InvestmentInstruments, Rsu: s.Rsu,
		FinancialSimulator: s.FinancialSimulator, TaxSimulator: s.TaxSimulator, PaperTrading: s.PaperTrading,
		PensionSimulator: s.PensionSimulator, MortgageSimulator: s.MortgageSimulator,
	}
}

// AllCurrencies returns MainCurrency plus AdditionalCurrencies (main is implicit, not repeated in config).
func (s AppSettings) AllCurrencies() []string {
	out := []string{s.MainCurrency}
	for _, c := range s.AdditionalCurrencies {
		if c != s.MainCurrency {
			out = append(out, c)
		}
	}
	return out
}

type Env struct {
	LogLevel   string
	Production bool
}

type serverCfg struct {
	BindIP string `config:"BindIp"` // the tag keeps the config key BindIp
	Port   int
}

// Addr returns the address to listen on. BindIp may be an IPv6 address with or without brackets.
func (c serverCfg) Addr() string {
	return net.JoinHostPort(trimBrackets(c.BindIP), strconv.Itoa(c.Port))
}

// trimBrackets turns "[::1]" into "::1" and leaves every other value as it is.
func trimBrackets(host string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return host[1 : len(host)-1]
	}
	return host
}

// authConfig selects how requests are authenticated, see router.AuthCfg.
type authConfig struct {
	Method      string // none | proxy, empty means none, see normalizeAuth
	ProxyHeader proxyHeaderCfg
	// Enabled turned on the login of older versions. It is only read to refuse a config
	// that still asks for that login.
	Enabled bool
}

// proxyHeaderCfg configures the method "proxy".
type proxyHeaderCfg struct {
	UserHeader     string   // request header with the user name
	TrustedProxies []string // CIDRs or single IPs that may set UserHeader
	// TenantHeader exists in other go-bumbu apps. Etna has no tenants, it is only read to
	// refuse it.
	TenantHeader string
}

// routerCfg returns the auth config of the router. The parsed ranges cannot be stored in
// the struct, because the config library fails on field types that it does not know.
func (c authConfig) routerCfg() (router.AuthCfg, error) {
	cfg := router.AuthCfg{Method: c.Method}
	if c.Method != router.AuthProxy {
		return cfg, nil
	}
	trusted, err := parseTrustedProxies(c.ProxyHeader.TrustedProxies)
	if err != nil {
		return router.AuthCfg{}, err
	}
	cfg.UserHeader = c.ProxyHeader.UserHeader
	cfg.TrustedProxies = trusted
	return cfg, nil
}

// Default represents the basic set of sensible defaults.
var defaultCfg = AppCfg{
	DataDir: "./data",
	Server: serverCfg{
		BindIP: "", // see normalizeBindIP
		Port:   8085,
	},
	Obs: serverCfg{
		BindIP: "",
		Port:   9090,
	},
	Auth: authConfig{
		Method:      "", // see normalizeAuth
		ProxyHeader: proxyHeaderCfg{UserHeader: "Remote-User"},
	},
	Env: Env{
		LogLevel:   "info",
		Production: false,
	},
	Settings: AppSettings{
		DateFormat:            "YYYY-MM-DD",
		MainCurrency:          "CHF",
		AdditionalCurrencies:  nil, // empty = main currency only
		InvestmentInstruments: false,
		Rsu:                   false,
		FinancialSimulator:    false,
		TaxSimulator:          false,
		PaperTrading:          false,
		PensionSimulator:      false,
		MortgageSimulator:     false,
	},
	MarketData: MarketDataCfg{Retention: RetentionCfg{PriceYears: 10, EPSYears: 10, FXYears: 10}},
	MarketDataImporters: MarketDataImportersCfg{
		FXProvider:  FXProviderFrankfurter,
		Frankfurter: FrankfurterImporterConfig{BaseURL: importer.DefaultFrankfurterBaseURL, Providers: "ecb"},
		// Massive has no default: the import of stock data needs its ApiKeys.
	},
}

type Msg struct {
	Level string
	Msg   string
}

const EnvBarPrefix = "ETNA"

// validateCurrency checks that the given string is a recognized ISO 4217 currency code
// in its canonical uppercase form.
func validateCurrency(code string) error {
	unit, err := currency.ParseISO(code)
	if err != nil {
		return fmt.Errorf("invalid currency %q: not a recognized ISO 4217 code (e.g. CHF, USD, EUR)", code)
	}
	if unit.String() != code {
		return fmt.Errorf("invalid currency %q: must be uppercase %q", code, unit.String())
	}
	return nil
}

// validateSettings leaves out the date format: only the first start reads it, and appsettings.Store.Init checks it.
func validateSettings(s AppSettings) error {
	// Validate main currency
	if err := validateCurrency(s.MainCurrency); err != nil {
		return fmt.Errorf("main currency: %w", err)
	}

	// Validate additional currencies (main is implicit; do not repeat)
	for _, c := range s.AdditionalCurrencies {
		if err := validateCurrency(c); err != nil {
			return fmt.Errorf("additional currencies: %w", err)
		}
		if c == s.MainCurrency {
			return fmt.Errorf("additional currencies must not include main currency %q (it is implicit)", s.MainCurrency)
		}
	}

	return nil
}

// normalizeAuth checks the auth section and, for the method "none", the address of the
// main server. It returns warnings about valid settings that expose Etna.
func normalizeAuth(cfg *AppCfg) (warnings []string, err error) {
	auth := &cfg.Auth
	if auth.Enabled {
		return nil, errors.New("Auth.Enabled (ETNA_AUTH_ENABLED) is true, but the login was removed from Etna: " +
			"delete the key and set Auth.Method (ETNA_AUTH_METHOD) to \"proxy\", behind a reverse proxy that authenticates the user, " +
			"or to \"none\", without any login")
	}
	if auth.ProxyHeader.TenantHeader != "" {
		return nil, errors.New("Auth.ProxyHeader.TenantHeader (ETNA_AUTH_PROXYHEADER_TENANTHEADER) is set, but Etna has no tenants: " +
			"all users share the same data, delete the key")
	}

	hasTrusted := slices.ContainsFunc(auth.ProxyHeader.TrustedProxies, func(e string) bool { return strings.TrimSpace(e) != "" })
	auth.Method = strings.ToLower(strings.TrimSpace(auth.Method))
	if auth.Method == "" {
		// The config library ignores a mistyped key, so a config meant as "proxy" would start open.
		if hasTrusted {
			return nil, errors.New("Auth.ProxyHeader.TrustedProxies is set, but Auth.Method (ETNA_AUTH_METHOD) is not: " +
				"set it to \"proxy\", or to \"none\" to run without any login. " +
				"In the config file the key must be spelled exactly \"Method\", with a capital M")
		}
		auth.Method = router.AuthNone
	}

	switch auth.Method {
	case router.AuthNone:
		if hasTrusted {
			warnings = append(warnings, "Auth.ProxyHeader.TrustedProxies is set, but the auth method \"none\" ignores it: "+
				"Etna runs without any login, set Auth.Method (ETNA_AUTH_METHOD) to \"proxy\" to let the reverse proxy authenticate the user")
		}
		bindWarnings, err := normalizeBindIP(&cfg.Server)
		return append(warnings, bindWarnings...), err
	case router.AuthProxy:
		return normalizeProxyHeader(&auth.ProxyHeader)
	default:
		return nil, fmt.Errorf("Auth.Method (ETNA_AUTH_METHOD) is %q: must be one of %s", auth.Method, strings.Join(router.AuthMethods, ", "))
	}
}

// normalizeProxyHeader requires a user header and at least one trusted proxy.
func normalizeProxyHeader(c *proxyHeaderCfg) (warnings []string, err error) {
	c.UserHeader = strings.TrimSpace(c.UserHeader)
	if c.UserHeader == "" {
		return nil, errors.New("Auth.ProxyHeader.UserHeader (ETNA_AUTH_PROXYHEADER_USERHEADER) must not be empty with the auth method \"proxy\"")
	}
	trusted, err := parseTrustedProxies(c.TrustedProxies)
	if err != nil {
		return nil, err
	}
	// The config library reads a single value instead of a list as an empty list.
	if len(trusted) == 0 {
		return nil, errors.New("Auth.ProxyHeader.TrustedProxies (ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0) is empty: " +
			"the auth method \"proxy\" needs the addresses of the reverse proxy, written as a list, for example [\"127.0.0.1\", \"::1\"]")
	}
	for _, p := range trusted {
		if p.Bits() == 0 {
			family := "IPv6"
			if p.Addr().Is4() {
				family = "IPv4"
			}
			warnings = append(warnings, fmt.Sprintf("Auth.ProxyHeader.TrustedProxies contains %s: "+
				"every %s client that reaches Etna can choose its user name", p, family))
		}
	}
	return warnings, nil
}

// parseTrustedProxies parses CIDRs and single IPs and skips blank entries. A single IP is
// a range of one address.
func parseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	const key = "Auth.ProxyHeader.TrustedProxies (ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_<n>)"
	var out []netip.Prefix
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") {
			addr, err := netip.ParseAddr(e)
			if err != nil {
				return nil, fmt.Errorf("%s: %q is not an IP address or a CIDR: %w", key, e, err)
			}
			// the guard compares peers without a zone and in plain IPv4 form
			if addr.Zone() != "" {
				return nil, fmt.Errorf("%s: %q must not have a zone", key, e)
			}
			addr = addr.Unmap()
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(e)
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not an IP address or a CIDR: %w", key, e, err)
		}
		if p.Addr().Is4In6() {
			return nil, fmt.Errorf("%s: %q is an IPv4 range in IPv6 form: write it as a plain IPv4 range", key, e)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// normalizeBindIP keeps Etna off the network under the auth method "none", unless the
// operator names one address. Empty means 127.0.0.1, and "localhost" is the only host name
// allowed, because another name can resolve to any address.
func normalizeBindIP(c *serverCfg) (warnings []string, err error) {
	const key = "Server.BindIp (ETNA_SERVER_BINDIP)"
	host := trimBrackets(strings.TrimSpace(c.BindIP))
	if host == "" {
		c.BindIP = "127.0.0.1"
		return nil, nil
	}
	if strings.EqualFold(host, "localhost") {
		c.BindIP = "localhost"
		return nil, nil
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil, fmt.Errorf("%s is %q: with the auth method \"none\" it must be an IP address or \"localhost\"", key, c.BindIP)
	}
	plain := addr.WithZone("").Unmap()
	if plain.IsUnspecified() {
		return nil, fmt.Errorf("%s is %q, which listens on every network interface: "+
			"the auth method \"none\" has no login, so set one specific IP address or use Auth.Method \"proxy\"", key, c.BindIP)
	}
	c.BindIP = host
	if !plain.IsLoopback() {
		warnings = append(warnings, fmt.Sprintf("the auth method \"none\" has no login: every device that reaches %s can read and change all data", host))
	}
	return warnings, nil
}

// normalizeMarketDataImporters checks the source of the exchange rates. It returns a message for the startup log that
// names the source.
func normalizeMarketDataImporters(c *MarketDataImportersCfg) (info string, err error) {
	c.FXProvider = strings.ToLower(strings.TrimSpace(c.FXProvider))
	if c.FXProvider == "" {
		c.FXProvider = FXProviderFrankfurter
	}
	if c.FXProvider != FXProviderFrankfurter && c.FXProvider != FXProviderMassive {
		return "", fmt.Errorf("MarketDataImporters.FXProvider (ETNA_MARKETDATAIMPORTERS_FXPROVIDER) is %q: must be one of %s, %s",
			c.FXProvider, FXProviderFrankfurter, FXProviderMassive)
	}

	f := &c.Frankfurter
	f.Providers = normalizeProviderKeys(f.Providers)
	f.BaseURL = strings.TrimRight(strings.TrimSpace(f.BaseURL), "/")
	if f.BaseURL == "" {
		f.BaseURL = importer.DefaultFrankfurterBaseURL
	}
	u, err := url.Parse(f.BaseURL)
	// The client appends the path to the text of the URL. url.Parse drops an empty fragment, so look for "#" in the text.
	// An "@" in the decoded path comes from a password with a "/", which u.Redacted does not hide.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		strings.ContainsAny(f.BaseURL, "?#") || strings.Contains(u.Path, "@") {
		// Without the value and the parse error: both can show a password.
		return "", fmt.Errorf("MarketDataImporters.Frankfurter.BaseUrl (ETNA_MARKETDATAIMPORTERS_FRANKFURTER_BASEURL) is not valid: "+
			"must be an http or https URL with a host and without a query, a fragment or an @ in the path, for example %s", importer.DefaultFrankfurterBaseURL)
	}

	if c.FXProvider == FXProviderMassive {
		return "FX rates: massive", nil
	}
	source := "blended rates"
	if f.Providers != "" {
		source = "providers: " + f.Providers
	}
	return fmt.Sprintf("FX rates: frankfurter (%s, %s)", u.Redacted(), source), nil
}

// normalizeProviderKeys removes the spaces around the keys of a comma-separated list, and the empty keys. Frankfurter
// ignores a key with a space without an error.
func normalizeProviderKeys(list string) string {
	var keys []string
	for key := range strings.SplitSeq(list, ",") {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, key)
		}
	}
	return strings.Join(keys, ",")
}

// setInitialSettingsKeys returns the keys of initialSettingsKeys that the config sets. It loads the config without the
// defaults, because with them every key has a value.
func setInitialSettingsKeys(file string) ([]string, error) {
	loaded, err := config.Load(
		config.EnvFile{Path: ".env", Mandatory: false},
		config.CfgFile{Path: file, Mandatory: false},
		config.EnvVar{Prefix: EnvBarPrefix},
	)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, key := range initialSettingsKeys {
		if _, err := loaded.GetString("Settings." + key); err == nil {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func getAppCfg(file string) (AppCfg, error) {
	configMsg := []Msg{}
	cfg := AppCfg{}
	var err error
	_, err = config.Load(
		config.Defaults{Item: defaultCfg},
		config.EnvFile{Path: ".env", Mandatory: false},
		config.CfgFile{Path: file, Mandatory: false},
		config.EnvVar{Prefix: EnvBarPrefix},
		config.Unmarshal{Item: &cfg},
		config.Writer{Fn: func(level, msg string) {
			if level == config.InfoLevel {
				configMsg = append(configMsg, Msg{Level: "info", Msg: msg})
			}
			if level == config.DebugLevel {
				configMsg = append(configMsg, Msg{Level: "debug", Msg: msg})
			}
		}},
	)
	cfg.Msgs = configMsg
	if err != nil {
		return cfg, err
	}

	absPath, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return cfg, fmt.Errorf("failed to get absolute path: %w", err)
	}
	cfg.DataDir = absPath

	warnings, err := normalizeAuth(&cfg)
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	for _, w := range warnings {
		cfg.Msgs = append(cfg.Msgs, Msg{Level: "warn", Msg: w})
	}

	fxInfo, err := normalizeMarketDataImporters(&cfg.MarketDataImporters)
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}
	cfg.Msgs = append(cfg.Msgs, Msg{Level: "info", Msg: fxInfo})

	cfg.InitialSettingsKeys, err = setInitialSettingsKeys(file)
	if err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}

	// Validate application settings
	if err := validateSettings(cfg.Settings); err != nil {
		return cfg, fmt.Errorf("settings validation: %w", err)
	}
	if _, err := cfg.MarketData.Retention.toRetention(); err != nil {
		return cfg, fmt.Errorf("config: %w", err)
	}

	return cfg, nil
}
