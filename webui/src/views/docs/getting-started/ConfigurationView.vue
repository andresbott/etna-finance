<script setup lang="ts">
import Card from 'primevue/card'
import Message from 'primevue/message'
</script>

<template>
    <div class="doc-page">
        <Card>
            <template #title>Configuration</template>
            <template #content>
                <div class="doc-content">
                    <section>
                        <h3>Overview</h3>
                        <p>
                            Etna Finance is configured through a <code>config.yaml</code> file. The
                            file is optional — the application runs with sensible defaults if no
                            configuration is provided.
                        </p>
                        <p>
                            Configuration is loaded in the following order, where later sources
                            override earlier ones:
                        </p>
                        <ol>
                            <li>Built-in defaults</li>
                            <li><code>.env</code> file (optional)</li>
                            <li><code>config.yaml</code> file (optional)</li>
                            <li>Environment variables (prefix: <code>ETNA_</code>)</li>
                        </ol>
                    </section>

                    <section>
                        <h3>Generating a config file</h3>
                        <p>The easiest way to create a configuration file is with the CLI:</p>
                        <pre><code>etna config</code></pre>
                        <p>
                            This generates a fully commented <code>config.yaml</code> with all
                            defaults in the current directory. You can specify an output path with
                            the <code>-o</code> flag:
                        </p>
                        <pre><code>etna config -o /path/to/config.yaml</code></pre>
                        <Message severity="info" :closable="false" icon="ti ti-info-circle">
                            The command will not overwrite an existing file.
                        </Message>
                    </section>

                    <section>
                        <h3>Starting the server</h3>
                        <p>
                            By default, the server looks for <code>config.yaml</code> in the current
                            directory:
                        </p>
                        <pre><code>etna start</code></pre>
                        <p>To use a config file at a different location:</p>
                        <pre><code>etna start -c /path/to/config.yaml</code></pre>
                    </section>

                    <section>
                        <h3>Configuration reference</h3>

                        <h4>Server</h4>
                        <p>Controls the main HTTP server that serves the application.</p>
                        <ul>
                            <li>
                                <code>Port</code> — Port to listen on. Default: <code>8085</code>.
                            </li>
                            <li>
                                <code>BindIp</code> — IP address to bind to. Default: empty. With
                                the auth method <code>none</code>, empty means
                                <code>127.0.0.1</code>, so only this machine reaches the main
                                server. To reach it from other devices, set one specific IP address.
                                <code>0.0.0.0</code> and <code>::</code> are refused, and
                                <code>localhost</code> is the only host name allowed. With
                                <code>proxy</code>, empty means all interfaces. The server for
                                metrics and health checks has its own
                                <code>Observability.BindIp</code>.
                            </li>
                        </ul>

                        <h4>DataDir</h4>
                        <p>
                            Directory where the database, attachments, backups, and task logs are
                            stored. Default: <code>./data</code>. Created automatically if it does
                            not exist.
                        </p>

                        <h4>Settings</h4>
                        <ul>
                            <li>
                                <code>MainCurrency</code> — Your primary currency as an ISO 4217
                                code (e.g. <code>EUR</code>, <code>USD</code>). Default:
                                <code>CHF</code>.
                            </li>
                            <li>
                                <code>AdditionalCurrencies</code> — A list of extra currencies to
                                track alongside the main one.
                            </li>
                            <li>
                                <code>DateFormat</code> — Display format for dates using
                                <code>YYYY</code>, <code>MM</code>, <code>DD</code> tokens separated
                                by <code>-</code>, <code>/</code>, or <code>.</code>. Default:
                                <code>YYYY-MM-DD</code>.
                            </li>
                            <li>
                                <code>InvestmentInstruments</code> — Enable investment tracking
                                (portfolio, stocks, ETFs). Automatically enabled if the database
                                already contains investment accounts. Default: <code>false</code>.
                            </li>
                            <li>
                                <code>Rsu</code> — Enable RSU (Restricted Stock Units) features: the
                                restricted stock account type and vest/forfeit operations. Enabling
                                this also enables <code>InvestmentInstruments</code> (required
                                dependency). Automatically enabled if the database already contains
                                restricted stock accounts or vest/forfeit transactions. Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>FinancialSimulator</code> — Enable financial simulator
                                (portfolio simulator, real-estate simulator, etc.). Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>TaxSimulator</code> — Enable tax simulator. Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>PaperTrading</code> — Enable paper trading: scenarios with
                                hypothetical trades on past dates. Enabling this also enables
                                <code>InvestmentInstruments</code> (required dependency). Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>PensionSimulator</code> — Enable pension simulator. Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>MortgageSimulator</code> — Enable mortgage simulator: the
                                monthly payments of a mortgage or a private loan. Default:
                                <code>false</code>.
                            </li>
                            <li>
                                <code>MaxAttachmentSizeMB</code> — Maximum upload size for
                                attachments in MB. Default: <code>10</code>.
                            </li>
                        </ul>

                        <h4>Auth</h4>
                        <p>
                            Etna has no login of its own. Either everyone who reaches the server
                            gets in, or a reverse proxy in front of Etna checks the user.
                        </p>
                        <ul>
                            <li>
                                <code>Method</code> — <code>none</code> or <code>proxy</code>.
                                Default: <code>none</code>.
                                <ul>
                                    <li>
                                        <code>none</code> — No login. Everyone who reaches the
                                        server can read and change all data. The user is shown as
                                        <code>admin</code>.
                                    </li>
                                    <li>
                                        <code>proxy</code> — A reverse proxy checks the user and
                                        sends the name in a request header.
                                    </li>
                                </ul>
                            </li>
                            <li>
                                <code>ProxyHeader.UserHeader</code> — The request header with the
                                user name. Default: <code>Remote-User</code>.
                            </li>
                            <li>
                                <code>ProxyHeader.TrustedProxies</code> — The addresses of the
                                proxy, as a list of IP addresses or ranges (e.g.
                                <code>10.0.0.0/24</code>). Required for <code>proxy</code>. Etna
                                answers requests from all other addresses with 401.
                            </li>
                        </ul>
                        <p>An example for a proxy on the same machine:</p>
                        <pre><code>Server:
  BindIp: "127.0.0.1"
Auth:
  Method: proxy
  ProxyHeader:
    UserHeader: "Remote-User"
    TrustedProxies: ["127.0.0.1", "::1"]</code></pre>
                        <p>Follow these five rules with <code>proxy</code>:</p>
                        <ol>
                            <li>
                                Etna must be reachable only through the proxy. Set
                                <code>BindIp</code> or use a firewall.
                            </li>
                            <li>
                                The proxy must remove the user header from client requests.
                                Otherwise a user can choose the name that Etna shows.
                            </li>
                            <li>
                                When a session has ended, the proxy should answer background
                                requests with 401 and page requests with its login. It should choose
                                by the <code>Accept</code> header of the request, not by the path.
                            </li>
                            <li>
                                A proxy on the same machine needs both <code>127.0.0.1</code> and
                                <code>::1</code> in <code>TrustedProxies</code>.
                            </li>
                            <li>
                                Everyone whom the proxy admits shares all data. Etna has no separate
                                data per user.
                            </li>
                        </ol>
                        <Message severity="warn" :closable="false" icon="ti ti-alert-triangle">
                            Etna ignores a key that it does not know, and upper and lower case
                            matter.
                            <code>method: proxy</code> instead of
                            <code>Method: proxy</code> therefore counts as not set, which means
                            <code>none</code>. Etna does not start if <code>TrustedProxies</code> is
                            set and <code>Method</code> is not. With an explicit
                            <code>Method: none</code>, it starts and logs a warning. The log shows
                            the method in use at every start if <code>LogLevel</code> is
                            <code>info</code> or <code>debug</code>.
                        </Message>

                        <h4>Env</h4>
                        <ul>
                            <li>
                                <code>LogLevel</code> — Logging verbosity: <code>debug</code>,
                                <code>info</code>, <code>warn</code>, or <code>error</code>.
                                Default: <code>info</code>.
                            </li>
                            <li>
                                <code>Production</code> — Set to <code>true</code> for production
                                deployments. Default: <code>false</code>.
                            </li>
                        </ul>

                        <h4>Observability</h4>
                        <p>A separate HTTP server for health checks and metrics.</p>
                        <ul>
                            <li><code>Port</code> — Default: <code>9090</code>.</li>
                            <li>
                                <code>BindIp</code> — Default: empty (listen on all interfaces, with
                                both auth methods). Set <code>127.0.0.1</code> to keep it on this
                                machine.
                            </li>
                        </ul>

                        <h4>MarketData</h4>
                        <p>
                            How long market data is kept, in whole years from 1 to 100. A cleanup
                            deletes older data. It runs after the price and FX tasks (import and
                            backfill), and each run cleans all series, EPS included.
                        </p>
                        <ul>
                            <li>
                                <code>Retention.PriceYears</code> — Prices of the instruments.
                                Default: <code>10</code>. The Stooq import cannot add prices older
                                than this.
                            </li>
                            <li>
                                <code>Retention.EpsYears</code> — Earnings per share (EPS) of the
                                stocks. Default: <code>10</code>.
                            </li>
                            <li>
                                <code>Retention.FxYears</code> — Exchange rates. Default:
                                <code>10</code>.
                            </li>
                        </ul>
                        <Message severity="warn" :closable="false" icon="ti ti-alert-triangle">
                            Lowering a value deletes the older data at the next cleanup.
                        </Message>

                        <h4>MarketDataImporters</h4>
                        <p>
                            Configuration for external market data providers used to fetch stock
                            prices and currency exchange rates.
                        </p>
                        <ul>
                            <li>
                                <code>FXProvider</code> — Where the exchange rates come from:
                                <code>frankfurter</code> (free, no API key) or
                                <code>massive</code> (uses <code>Massive.ApiKeys</code>). Default:
                                <code>frankfurter</code>. The log shows the source in use at every
                                start if <code>LogLevel</code> is <code>info</code> or
                                <code>debug</code>.
                            </li>
                            <li>
                                <code>Frankfurter.BaseUrl</code> — Default:
                                <code>https://api.frankfurter.dev</code>. Change it for a
                                self-hosted instance. The URL can have a login
                                (<code>user:password@host</code>), but no query, no fragment and no
                                <code>@</code> in its path.
                            </li>
                            <li>
                                <code>Frankfurter.Providers</code> — The provider keys of
                                Frankfurter. Default: <code>ecb</code>, the reference rates of the
                                European Central Bank. For several providers, write one string with
                                commas, such as <code>"ecb,boc"</code>. Etna ignores a YAML list
                                here and uses the default. Frankfurter ignores a mistyped key among
                                several without an error. An empty value (<code>""</code>) means the
                                blended rates of all providers, for a currency that the ECB does not
                                publish. Blended rates can change for 1 to 2 business days, and Etna
                                keeps the first one it stores.
                            </li>
                            <li>
                                <code>Massive.ApiKeys</code> — A list of API keys for stock prices,
                                ticker details, EPS and splits. Exchange rates use them only with
                                <code>FXProvider: massive</code>. Multiple keys can be provided for
                                rotation.
                            </li>
                        </ul>
                    </section>

                    <section>
                        <h3>Environment variables</h3>
                        <p>
                            Any configuration value can be overridden with an environment variable
                            using the
                            <code>ETNA_</code> prefix. Nested fields use underscores as separators.
                            For example:
                        </p>
                        <pre><code>ETNA_SERVER_PORT=8085
ETNA_SETTINGS_MAINCURRENCY=USD
ETNA_SETTINGS_INVESTMENTINSTRUMENTS=true
ETNA_AUTH_METHOD=none
ETNA_ENV_LOGLEVEL=debug</code></pre>
                        <p>
                            For a list, add the position of the entry. A variable replaces one
                            entry, and the other entries of the list in
                            <code>config.yaml</code> stay. With two addresses in
                            <code>TrustedProxies</code>, this changes the first, and the second
                            stays trusted:
                        </p>
                        <pre><code>ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0=10.0.0.5</code></pre>
                        <p>
                            Etna ignores an empty variable. For the blended rates of Frankfurter,
                            use a space in quotes:
                        </p>
                        <pre><code>ETNA_MARKETDATAIMPORTERS_FRANKFURTER_PROVIDERS=" "</code></pre>
                    </section>
                </div>
            </template>
        </Card>
    </div>
</template>

<style src="../doc-content.css"></style>
