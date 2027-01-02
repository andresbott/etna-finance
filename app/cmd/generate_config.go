package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

const defaultConfigYAML = `# =============================================================================
# etna-finance configuration file
# =============================================================================
# Generated with: etna config
#
# Configuration is loaded in this order (last wins):
#   1. Built-in defaults
#   2. .env file (optional)
#   3. This YAML config file (optional, default: ./config.yaml)
#   4. Environment variables (prefix: ETNA_)
#
# Environment variable format: ETNA_<SECTION>_<KEY>, e.g.:
#   ETNA_SERVER_PORT=8085
#   ETNA_SETTINGS_MAINCURRENCY=USD
#   ETNA_SETTINGS_ADDITIONALCURRENCIES_0=EUR
# =============================================================================

# -----------------------------------------------------------------------------
# Server — main application HTTP server
# -----------------------------------------------------------------------------
Server:
  # IP address to bind to. What an empty string means depends on Auth.Method:
  #   none:  127.0.0.1, so only this machine reaches Etna. To reach it from other
  #          devices, set one specific IP address. 0.0.0.0 and :: are refused.
  #   proxy: listen on all interfaces.
  BindIp: ""
  # Port to listen on.
  Port: 8085

# -----------------------------------------------------------------------------
# Observability — metrics / health-check HTTP server
# -----------------------------------------------------------------------------
Observability:
  # IP address to bind to. Empty string means listen on all interfaces.
  BindIp: ""
  # Port to listen on.
  Port: 9090

# -----------------------------------------------------------------------------
# DataDir — directory for database, attachments, backups, and task logs
# -----------------------------------------------------------------------------
# Relative paths are resolved from the working directory.
DataDir: "./data"

# -----------------------------------------------------------------------------
# Env — runtime environment settings
# -----------------------------------------------------------------------------
Env:
  # Log level: "debug", "info", "warn", or "error".
  LogLevel: "info"
  # Production mode. When true, debug tasks are hidden and stricter checks apply.
  Production: false

# -----------------------------------------------------------------------------
# Settings — application settings exposed to the frontend
# -----------------------------------------------------------------------------
Settings:
  # Main currency (ISO 4217 uppercase code, e.g. CHF, USD, EUR).
  # This currency is always included; do not repeat it in AdditionalCurrencies.
  MainCurrency: "CHF"

  # Extra currencies to track. Each must be a valid ISO 4217 uppercase code.
  # The main currency is implicit and must not appear here.
  # Example: ["USD", "EUR"]
  AdditionalCurrencies: []

  # Maximum file upload size for transaction attachments, in MB.
  # 0 or omitted = default (10 MB).
  # MaxAttachmentSizeMB: 10

  # Initial values of the settings that you change in Etna, under Settings > Configuration.
  # Etna reads these keys only on the first start, and ignores them after that.
  #
  # Date display format. Tokens: YYYY, YY, MM, DD. Separators: - / .
  # DateFormat: "YYYY-MM-DD"
  # Investment instruments (portfolio, stocks, restricted stock assets).
  # InvestmentInstruments: false
  # Restricted Stock Units: vest and forfeit operations. Needs the investment instruments.
  # Rsu: false
  # Portfolio simulator, real-estate simulator, etc.
  # FinancialSimulator: false
  # TaxSimulator: false
  # Scenarios with hypothetical trades on past dates. Needs the investment instruments.
  # PaperTrading: false
  # AHV, 2nd pillar and spending plan for early retirement.
  # PensionSimulator: false
  # Monthly payments of a mortgage or a private loan.
  # MortgageSimulator: false

# -----------------------------------------------------------------------------
# Auth — who can use Etna
# -----------------------------------------------------------------------------
Auth:
  # none:  no login. Everyone who reaches the server can read and change all data.
  # proxy: a reverse proxy authenticates the user and sends the name in a request
  #        header. All users share the same data. Etna must be reachable only through
  #        the proxy, and the proxy must remove the header from client requests.
  Method: "none"

  # Only used with Method: "proxy".
  ProxyHeader:
    # Request header that carries the user name.
    UserHeader: "Remote-User"

    # Addresses of the reverse proxy, as a list of IPs or CIDRs. Required: only these
    # peers may set the user header. A proxy on the same machine needs both loopback
    # addresses.
    # Example: ["127.0.0.1", "::1"]
    TrustedProxies: []

# -----------------------------------------------------------------------------
# MarketData — stored prices, earnings per share (EPS) and exchange rates
# -----------------------------------------------------------------------------
MarketData:
  # How long market data is kept, in whole years from 1 to 100. Default: 10.
  # A cleanup deletes older data. It runs after the price and FX tasks (import and
  # backfill), and each run cleans all series, EPS included.
  # Lowering a value deletes the older data at the next cleanup.
  Retention:
    # Prices of the instruments.
    PriceYears: 10
    # Earnings per share of the stocks.
    EpsYears: 10
    # Exchange rates.
    FxYears: 10

# -----------------------------------------------------------------------------
# MarketDataImporters — external market data sources
# -----------------------------------------------------------------------------
# Exchange rates (FX) come from FXProvider. Stock prices, ticker details, EPS and splits
# always come from Massive.
MarketDataImporters:
  # Where FX rates come from:
  #   frankfurter: free, no API key.
  #   massive:     uses Massive.ApiKeys.
  FXProvider: frankfurter

  # Only used with FXProvider: frankfurter. See https://frankfurter.dev
  Frankfurter:
    # Change it for a self-hosted instance.
    BaseUrl: "https://api.frankfurter.dev"
    # Which source Frankfurter takes the rates from, by default the European Central Bank.
    # For several sources, write one string with commas, such as "ecb,boc". Etna ignores a
    # YAML list here and uses the default. Frankfurter ignores a mistyped key among several
    # without an error.
    # "" means the blended rates of all sources, for a currency that the ECB does not
    # publish. Blended rates can change for 1 to 2 business days, and Etna keeps the first
    # one it stores. In an environment variable, write " " instead, because an empty one is
    # ignored.
    Providers: "ecb"

  # API keys for stock data, and for FX rates with FXProvider: massive.
  # Keys can also be set via environment variables:
  #   ETNA_MARKETDATAIMPORTERS_MASSIVE_APIKEYS_0=your_api_key
  Massive:
    ApiKeys: []
`

func generateConfigCmd() *cobra.Command {
	outputFile := "./config.yaml"

	cmd := &cobra.Command{
		Use:   "config",
		Short: "generate a default configuration file",
		Long:  "generate a YAML configuration file with all default values and comments explaining each option",
		RunE: func(_ *cobra.Command, _ []string) error {
			if _, err := os.Stat(outputFile); err == nil {
				return fmt.Errorf("file %s already exists, not overwriting", outputFile)
			}
			if err := os.WriteFile(outputFile, []byte(defaultConfigYAML), 0o600); err != nil {
				return fmt.Errorf("failed to write config file: %w", err)
			}
			fmt.Printf("Configuration written to %s\n", outputFile)
			return nil
		},
	}

	cmd.Flags().StringVarP(&outputFile, "output", "o", outputFile, "output file path")
	return cmd
}
