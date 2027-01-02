package router

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/go-cmp/cmp"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	handlrs "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/toolsdata"
)

// settingsAPI returns the API with all features off, and its accounting store.
func settingsAPI(t *testing.T) (*mux.Router, *accounting.Store, *gorm.DB) {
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
	market, err := marketdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	finance, err := accounting.NewStore(db, adapter.MarketData(market))
	if err != nil {
		t.Fatal(err)
	}
	tools, err := toolsdata.NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	paper, err := papertrading.NewStore(db, adapter.PaperTradingMarketData(market), "CHF")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := appsettings.NewStore(db, adapter.FeatureData(finance))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Init(t.Context(), appsettings.Settings{DateFormat: "YYYY-MM-DD"}); err != nil {
		t.Fatal(err)
	}
	app := &MainAppHandler{
		authGuard: allowAll, db: db, finStore: finance, marketStore: market, toolsDataStore: tools, paperTrading: paper,
		settings:    settings,
		appSettings: handlrs.AppSettings{MainCurrency: "CHF", Currencies: []string{"CHF", "EUR"}, MaxAttachmentSizeMB: 5, Version: "v1"},
	}
	root := mux.NewRouter()
	app.attachAPIV0(root.PathPrefix("/api/v0").Subrouter())
	return root, finance, db
}

// A change of a feature counts for the next request, without a restart.
func TestFeaturesChangeAtRuntime(t *testing.T) {
	api, _, _ := settingsAPI(t)
	for feature, path := range map[string]string{
		"financialSimulator": "/tools/portfolio-simulator/cases",
		"taxSimulator":       "/tools/tax-simulator/cases",
		"pensionSimulator":   "/tools/pension-simulator/cases",
		"mortgageSimulator":  "/tools/mortgage-simulator/cases",
		"paperTrading":       "/paper-trading/scenarios",
	} {
		for _, step := range []struct {
			change string
			want   int
		}{{"", http.StatusForbidden}, {"true", http.StatusOK}, {"false", http.StatusForbidden}} {
			if step.change != "" {
				if status, body := call(t, api, http.MethodPatch, "/settings", `{"`+feature+`":`+step.change+`}`, ""); status != http.StatusOK {
					t.Fatalf("set %s to %s: got %d %s", feature, step.change, status, body)
				}
			}
			if status, body := call(t, api, http.MethodGet, path, "", ""); status != step.want {
				t.Errorf("%s %s: GET %s got %d %s, want %d", feature, step.change, path, status, body, step.want)
			}
		}
	}

	for _, path := range []string{"/fin/instrument", "/fin/portfolio/positions"} {
		for change, want := range map[string]int{"true": http.StatusOK, "false": http.StatusForbidden} {
			if status, body := call(t, api, http.MethodPatch, "/settings", `{"investmentInstruments":`+change+`}`, ""); status != http.StatusOK {
				t.Fatalf("set the instruments to %s: got %d %s", change, status, body)
			}
			if status, body := call(t, api, http.MethodGet, path, "", ""); status != want {
				t.Errorf("instruments %s: GET %s got %d %s, want %d", change, path, status, body, want)
			}
		}
	}
}

func TestSettingsPayload(t *testing.T) {
	api, _, _ := settingsAPI(t)
	want := map[string]any{
		"dateFormat": "YYYY-MM-DD", "mainCurrency": "CHF", "currencies": []any{"CHF", "EUR"}, "maxAttachmentSizeMB": 5.0, "version": "v1",
		"investmentInstruments": false, "rsu": false, "financialSimulator": false, "taxSimulator": false, "paperTrading": false,
		"pensionSimulator": false, "mortgageSimulator": false,
	}
	check := func(method, body string) {
		t.Helper()
		status, answer := call(t, api, method, "/settings", body, "")
		var got map[string]any
		if err := json.Unmarshal([]byte(answer), &got); err != nil || status != http.StatusOK {
			t.Fatalf("%s: got %d %s, error %v", method, status, answer, err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s: unexpected answer (-want +got):\n%s", method, diff)
		}
	}
	check(http.MethodGet, "")

	want["dateFormat"], want["rsu"], want["investmentInstruments"] = "DD/MM/YYYY", true, true
	want["required"] = map[string]any{"investmentInstruments": "RSU needs it"}
	check(http.MethodPatch, `{"dateFormat":"DD/MM/YYYY","rsu":true}`)
	check(http.MethodGet, "")
}

func TestSettingsPatchErrors(t *testing.T) {
	api, finance, db := settingsAPI(t)
	provider, err := finance.CreateAccountProvider(t.Context(), accounting.AccountProvider{Name: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if status, body := call(t, api, http.MethodPost, "/fin/account", `{"name":"a","providerId":1,"type":"investment","currency":"CHF"}`, ""); status != http.StatusOK || provider != 1 {
		t.Fatalf("create an investment account: got %d %s", status, body)
	}
	for _, tc := range []struct {
		name, body string
		want       int
		wantBody   string
	}{
		{"no JSON", "{", http.StatusBadRequest, "decode"},
		{"a setting of the config file", `{"mainCurrency":"EUR"}`, http.StatusBadRequest, "mainCurrency"},
		{"bad date format", `{"dateFormat":"hello"}`, http.StatusBadRequest, "invalid date format"},
		{"required feature", `{"investmentInstruments":false}`, http.StatusConflict, "there are investment accounts"},
	} {
		if status, body := call(t, api, http.MethodPatch, "/settings", tc.body, ""); status != tc.want || !strings.Contains(body, tc.wantBody) {
			t.Errorf("%s: got %d %q, want %d with %q", tc.name, status, body, tc.want, tc.wantBody)
		}
	}

	// Without its table the store fails, and a gate must not let the request through.
	if err := db.Migrator().DropTable("app_settings"); err != nil {
		t.Fatal(err)
	}
	for _, req := range []struct{ method, path string }{
		{http.MethodGet, "/settings"},
		{http.MethodPatch, "/settings"},
		{http.MethodGet, "/fin/instrument"},
		{http.MethodGet, "/tools/tax-simulator/cases"},
		{http.MethodGet, "/paper-trading/scenarios"},
	} {
		if status, _ := call(t, api, req.method, req.path, `{"rsu":true}`, ""); status != http.StatusInternalServerError {
			t.Errorf("%s %s without the table: got %d, want 500", req.method, req.path, status)
		}
	}
}
