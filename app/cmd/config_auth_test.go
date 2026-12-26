package cmd

import (
	"fmt"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/andresbott/etna/app/router"
)

// cfgSources are the places getAppCfg reads, next to the defaults.
type cfgSources struct {
	file   string            // content of the YAML config file
	dotEnv map[string]string // content of the .env file
	env    map[string]string // environment variables
}

// loadTestCfg runs getAppCfg in an empty directory, with no ETNA_ variable but the given
// ones. The config library writes the .env values into the environment of the process, so
// every variable goes through t.Setenv, which restores it.
func loadTestCfg(t *testing.T, src cfgSources) (AppCfg, error) {
	t.Helper()
	t.Chdir(t.TempDir())
	for _, kv := range os.Environ() {
		if key, _, _ := strings.Cut(kv, "="); strings.HasPrefix(key, EnvBarPrefix+"_") { // gitleaks:allow: the name of a constant
			t.Setenv(key, "")
		}
	}
	if src.dotEnv != nil {
		var content strings.Builder
		for key, val := range src.dotEnv {
			t.Setenv(key, "")
			fmt.Fprintf(&content, "%s=%s\n", key, val)
		}
		writeTestFile(t, ".env", content.String())
	}
	for key, val := range src.env {
		t.Setenv(key, val)
	}
	if src.file != "" {
		writeTestFile(t, "config.yaml", src.file)
	}
	return getAppCfg("config.yaml")
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// warnings returns the loader messages with the level "warn".
func warnings(cfg AppCfg) []string {
	var out []string
	for _, m := range cfg.Msgs {
		if m.Level == "warn" {
			out = append(out, m.Msg)
		}
	}
	return out
}

func TestAuthMethodSources(t *testing.T) {
	const proxyFile = `
Auth:
  Method: proxy
  ProxyHeader:
    UserHeader: X-Forwarded-User
    TrustedProxies: ["10.0.0.5", "10.1.0.0/16"]
`
	proxyEnv := map[string]string{"ETNA_AUTH_METHOD": "proxy", "ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": "10.0.0.5"}

	tcs := []struct {
		name string
		src  cfgSources
		want router.AuthCfg
	}{
		{name: "defaults", want: router.AuthCfg{Method: router.AuthNone}},
		{name: "empty method", src: cfgSources{file: `Auth: {Method: ""}`}, want: router.AuthCfg{Method: router.AuthNone}},
		{name: "no method with blank trusted proxies", src: cfgSources{file: `Auth: {ProxyHeader: {TrustedProxies: ["", " "]}}`}, want: router.AuthCfg{Method: router.AuthNone}},
		{name: "method with spaces and upper case", src: cfgSources{file: `Auth: {Method: " NONE "}`}, want: router.AuthCfg{Method: router.AuthNone}},
		{
			name: "file", src: cfgSources{file: proxyFile},
			want: router.AuthCfg{Method: router.AuthProxy, UserHeader: "X-Forwarded-User", TrustedProxies: prefixes("10.0.0.5/32", "10.1.0.0/16")},
		},
		{
			name: "environment with the default user header", src: cfgSources{env: proxyEnv},
			want: router.AuthCfg{Method: router.AuthProxy, UserHeader: "Remote-User", TrustedProxies: prefixes("10.0.0.5/32")},
		},
		{
			name: ".env", src: cfgSources{dotEnv: proxyEnv},
			want: router.AuthCfg{Method: router.AuthProxy, UserHeader: "Remote-User", TrustedProxies: prefixes("10.0.0.5/32")},
		},
		{
			name: "the environment wins over the file", src: cfgSources{file: proxyFile, env: map[string]string{"ETNA_AUTH_METHOD": "none"}},
			want: router.AuthCfg{Method: router.AuthNone},
		},
		{
			name: "an environment variable replaces one entry of the list",
			src:  cfgSources{file: proxyFile, env: map[string]string{"ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": "192.168.0.1"}},
			want: router.AuthCfg{Method: router.AuthProxy, UserHeader: "X-Forwarded-User", TrustedProxies: prefixes("192.168.0.1/32", "10.1.0.0/16")},
		},
		{name: "Enabled false alone", src: cfgSources{file: `Auth: {Enabled: false}`}, want: router.AuthCfg{Method: router.AuthNone}},
		{
			name: "Enabled false with none", src: cfgSources{file: `Auth: {Enabled: false, Method: none}`},
			want: router.AuthCfg{Method: router.AuthNone},
		},
		{
			name: "Enabled false with proxy", src: cfgSources{file: proxyFile + "  Enabled: false\n"},
			want: router.AuthCfg{Method: router.AuthProxy, UserHeader: "X-Forwarded-User", TrustedProxies: prefixes("10.0.0.5/32", "10.1.0.0/16")},
		},
		{
			name: "Enabled true in the file and false in the environment",
			src:  cfgSources{file: `Auth: {Enabled: true}`, env: map[string]string{"ETNA_AUTH_ENABLED": "false"}},
			want: router.AuthCfg{Method: router.AuthNone},
		},
		{
			name: "removed keys are ignored",
			src:  cfgSources{file: `Auth: {Enabled: false, DefaultUser: me, HashKey: a, BlockKey: b, UserStore: {Type: static, Users: [{Name: demo, Pw: demo}]}}`},
			want: router.AuthCfg{Method: router.AuthNone},
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := cfg.Auth.routerCfg()
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, got, cmp.Comparer(func(a, b netip.Prefix) bool { return a == b })); diff != "" {
				t.Errorf("auth config mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func prefixes(in ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(in))
	for _, s := range in {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func TestAuthRefusals(t *testing.T) {
	const enabledKey, trustedKey = "ETNA_AUTH_ENABLED", "Auth.ProxyHeader.TrustedProxies"
	proxy := func(header string) cfgSources {
		return cfgSources{file: "Auth:\n  Method: proxy\n  ProxyHeader: {" + header + "}\n"}
	}

	tcs := []struct {
		name string
		src  cfgSources
		want []string // parts of the error
	}{
		{name: "Enabled in the file", src: cfgSources{file: `Auth: {Enabled: true}`}, want: []string{"Auth.Enabled", enabledKey, `"proxy"`, `"none"`}},
		{name: "Enabled in .env", src: cfgSources{dotEnv: map[string]string{enabledKey: "true"}}, want: []string{"Auth.Enabled", enabledKey, `"proxy"`, `"none"`}},
		{name: "Enabled in the environment", src: cfgSources{env: map[string]string{enabledKey: "1"}}, want: []string{"Auth.Enabled", enabledKey, `"proxy"`, `"none"`}},
		{name: "Enabled with none", src: cfgSources{file: `Auth: {Enabled: true, Method: none}`}, want: []string{"Auth.Enabled"}},
		{name: "Enabled with proxy", src: cfgSources{file: `Auth: {Enabled: true, Method: proxy, ProxyHeader: {TrustedProxies: ["10.0.0.5"]}}`}, want: []string{"Auth.Enabled"}},

		{name: "tenant header with none", src: cfgSources{file: `Auth: {ProxyHeader: {TenantHeader: Remote-Tenant}}`}, want: []string{"Auth.ProxyHeader.TenantHeader", "ETNA_AUTH_PROXYHEADER_TENANTHEADER"}},
		{name: "tenant header with proxy", src: proxy(`TenantHeader: Remote-Tenant, TrustedProxies: ["10.0.0.5"]`), want: []string{"Auth.ProxyHeader.TenantHeader"}},

		{name: "unknown method", src: cfgSources{file: `Auth: {Method: oidc}`}, want: []string{"Auth.Method", "ETNA_AUTH_METHOD", "oidc", "none, proxy"}},

		{
			name: "mistyped method with a trusted proxy", src: cfgSources{file: `Auth: {method: proxy, ProxyHeader: {TrustedProxies: ["127.0.0.1"]}}`},
			want: []string{"Auth.Method", "ETNA_AUTH_METHOD", trustedKey, `"Method"`, `"proxy"`, `"none"`},
		},
		{name: "empty method with a trusted proxy", src: cfgSources{file: `Auth: {Method: " ", ProxyHeader: {TrustedProxies: ["127.0.0.1"]}}`}, want: []string{"Auth.Method", trustedKey}},
		{name: "no method with a bad address", src: cfgSources{file: `Auth: {ProxyHeader: {TrustedProxies: ["proxy.local"]}}`}, want: []string{"Auth.Method", trustedKey}},
		{name: "no method with a trusted proxy in .env", src: cfgSources{dotEnv: map[string]string{"ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": "127.0.0.1"}}, want: []string{"Auth.Method", trustedKey}},
		{name: "no method with a trusted proxy in the environment", src: cfgSources{env: map[string]string{"ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": "127.0.0.1"}}, want: []string{"Auth.Method", trustedKey}},

		{name: "empty user header", src: proxy(`UserHeader: "", TrustedProxies: ["10.0.0.5"]`), want: []string{"Auth.ProxyHeader.UserHeader", "ETNA_AUTH_PROXYHEADER_USERHEADER"}},
		{name: "blank user header", src: proxy(`UserHeader: " ", TrustedProxies: ["10.0.0.5"]`), want: []string{"Auth.ProxyHeader.UserHeader"}},

		{name: "no trusted proxy", src: cfgSources{env: map[string]string{"ETNA_AUTH_METHOD": "proxy"}}, want: []string{trustedKey, "ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0", "list"}},
		{name: "empty list", src: proxy(`TrustedProxies: []`), want: []string{trustedKey, "list"}},
		{name: "blank entries", src: proxy(`TrustedProxies: ["", " "]`), want: []string{trustedKey, "list"}},
		{name: "a single value instead of a list", src: proxy(`TrustedProxies: 10.0.0.5`), want: []string{trustedKey, "list"}},
		{name: "bad address", src: proxy(`TrustedProxies: ["10.0.0.5", "proxy.local"]`), want: []string{trustedKey, "proxy.local"}},
		{name: "bad range", src: proxy(`TrustedProxies: ["10.0.0.0/33"]`), want: []string{trustedKey, "10.0.0.0/33"}},
		{name: "ipv4 range in ipv6 form", src: proxy(`TrustedProxies: ["::ffff:10.0.0.0/104"]`), want: []string{trustedKey, "::ffff:10.0.0.0/104", "plain IPv4"}},
		{name: "address with a zone", src: proxy(`TrustedProxies: ["fe80::1%eth0"]`), want: []string{trustedKey, "zone"}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadTestCfg(t, tc.src)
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

func TestParseTrustedProxies(t *testing.T) {
	got, err := parseTrustedProxies([]string{" 10.0.0.5 ", "", "::ffff:10.0.0.6", "::1", "10.1.2.3/8", "fd00::1/64"})
	if err != nil {
		t.Fatal(err)
	}
	want := prefixes("10.0.0.5/32", "10.0.0.6/32", "::1/128", "10.0.0.0/8", "fd00::/64")
	if diff := cmp.Diff(want, got, cmp.Comparer(func(a, b netip.Prefix) bool { return a == b })); diff != "" {
		t.Errorf("ranges mismatch (-want +got):\n%s", diff)
	}
}

func TestTrustEveryoneWarns(t *testing.T) {
	for entry, family := range map[string]string{"0.0.0.0/0": "IPv4", "::/0": "IPv6"} {
		t.Run(entry, func(t *testing.T) {
			cfg, err := loadTestCfg(t, cfgSources{env: map[string]string{
				"ETNA_AUTH_METHOD": "proxy", "ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": entry,
			}})
			if err != nil {
				t.Fatal(err)
			}
			if got := warnings(cfg); len(got) != 1 || !strings.Contains(got[0], entry) || !strings.Contains(got[0], family) {
				t.Errorf("warnings = %q, want one that names %s and %s", got, entry, family)
			}
		})
	}
}

func TestNoneWithTrustedProxiesWarns(t *testing.T) {
	const trusted = `ProxyHeader: {TrustedProxies: ["127.0.0.1"]}`
	tcs := []struct {
		name string
		src  cfgSources
		want []string // one part of each warning, in order
	}{
		{name: "none in the file", src: cfgSources{file: `Auth: {Method: none, ` + trusted + `}`}, want: []string{"Auth.ProxyHeader.TrustedProxies"}},
		{
			name: "none in the environment over proxy in the file",
			src:  cfgSources{file: `Auth: {Method: proxy, ` + trusted + `}`, env: map[string]string{"ETNA_AUTH_METHOD": "none"}},
			want: []string{"Auth.ProxyHeader.TrustedProxies"},
		},
		{
			name: "next to the warning about the address",
			src:  cfgSources{file: "Server: {BindIp: 192.168.1.10}\nAuth: {Method: none, " + trusted + "}\n"},
			want: []string{"Auth.ProxyHeader.TrustedProxies", "192.168.1.10"},
		},
		{name: "none without trusted proxies", src: cfgSources{file: `Auth: {Method: none, ProxyHeader: {TrustedProxies: []}}`}},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got := warnings(cfg)
			if len(got) != len(tc.want) {
				t.Fatalf("warnings = %q, want %d", got, len(tc.want))
			}
			for i, want := range tc.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("warning %q does not contain %q", got[i], want)
				}
			}
		})
	}
}

func TestBindIp(t *testing.T) {
	tcs := []struct {
		bindIP   string
		wantAddr string // empty: the config is refused
		wantWarn bool
	}{
		{bindIP: "", wantAddr: "127.0.0.1:8085"},
		{bindIP: " ", wantAddr: "127.0.0.1:8085"},
		{bindIP: "localhost", wantAddr: "localhost:8085"},
		{bindIP: "LocalHost", wantAddr: "localhost:8085"},
		{bindIP: "127.0.0.1", wantAddr: "127.0.0.1:8085"},
		{bindIP: "127.0.0.2", wantAddr: "127.0.0.2:8085"},
		{bindIP: "::1", wantAddr: "[::1]:8085"},
		{bindIP: "[::1]", wantAddr: "[::1]:8085"},
		{bindIP: "192.168.1.10", wantAddr: "192.168.1.10:8085", wantWarn: true},
		{bindIP: "fd00::5", wantAddr: "[fd00::5]:8085", wantWarn: true},
		{bindIP: "0.0.0.0"},
		{bindIP: " 0.0.0.0 "},
		{bindIP: "::"},
		{bindIP: "[::]"},
		{bindIP: "0:0:0:0:0:0:0:0"},
		{bindIP: "::0.0.0.0"},
		{bindIP: "::ffff:0.0.0.0"},
		{bindIP: "::%lo"},
		{bindIP: "0"},
		{bindIP: "0x0"},
		{bindIP: "etna.local"},
		{bindIP: "localhost."},
	}
	for _, tc := range tcs {
		t.Run("none on "+tc.bindIP, func(t *testing.T) {
			cfg, err := loadTestCfg(t, cfgSources{file: fmt.Sprintf("Server: {BindIp: %q}\n", tc.bindIP)})
			if tc.wantAddr == "" {
				if err == nil {
					t.Fatalf("the config loads with the address %s, want an error", cfg.Server.Addr())
				}
				for _, want := range []string{"Server.BindIp", "ETNA_SERVER_BINDIP"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not contain %q", err, want)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Server.Addr(); got != tc.wantAddr {
				t.Errorf("address = %q, want %q", got, tc.wantAddr)
			}
			if got := warnings(cfg); (len(got) > 0) != tc.wantWarn {
				t.Errorf("warnings = %q, want any: %t", got, tc.wantWarn)
			}
		})
	}

	// the rule is only for the method "none" and the main server
	t.Run("proxy may listen on all interfaces", func(t *testing.T) {
		for bindIP, want := range map[string]string{"": ":8085", "0.0.0.0": "0.0.0.0:8085"} {
			cfg, err := loadTestCfg(t, cfgSources{env: map[string]string{
				"ETNA_AUTH_METHOD": "proxy", "ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0": "10.0.0.5", "ETNA_SERVER_BINDIP": bindIP,
			}})
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Server.Addr(); got != want {
				t.Errorf("address = %q, want %q", got, want)
			}
		}
	})
	t.Run("the observability server is unchanged", func(t *testing.T) {
		cfg, err := loadTestCfg(t, cfgSources{})
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Obs.Addr(); got != ":9090" {
			t.Errorf("address = %q, want :9090", got)
		}
	})
}

// TestShippedConfigsLoad catches drift between the config files we hand out and the loader.
func TestShippedConfigsLoad(t *testing.T) {
	deb, err := os.ReadFile("../../zarf/pkg/deb-config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ file, wantAddr string }{
		"generated": {file: defaultConfigYAML, wantAddr: "127.0.0.1:8085"},
		"debian":    {file: string(deb), wantAddr: "localhost:8085"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := loadTestCfg(t, cfgSources{file: tc.file})
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Auth.Method != router.AuthNone || cfg.Auth.ProxyHeader.UserHeader != "Remote-User" {
				t.Errorf("auth = %+v, want the method none and the header Remote-User", cfg.Auth)
			}
			if got := cfg.Server.Addr(); got != tc.wantAddr {
				t.Errorf("address = %q, want %q", got, tc.wantAddr)
			}
			if want := (RetentionCfg{PriceYears: 10, EPSYears: 10, FXYears: 10}); cfg.MarketData.Retention != want {
				t.Errorf("retention = %+v, want %+v", cfg.MarketData.Retention, want)
			}
		})
	}
}
