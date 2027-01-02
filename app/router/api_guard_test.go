package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

// refuseAll is a guard that lets no request through.
func refuseAll(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
	})
}

// guardedApp returns an app with every optional API enabled. The stores are empty: a
// request that gets past the guard panics or answers something other than 401.
func guardedApp(t *testing.T, guard mux.MiddlewareFunc) *MainAppHandler {
	t.Helper()
	return &MainAppHandler{
		authGuard:      guard,
		settings:       newSettings(t, newTestDB(t), appsettings.Settings{InvestmentInstruments: true, FinancialSimulator: true, PaperTrading: true}),
		taskRunner:     &taskrunner.Runner{},
		csvImportStore: &csvimport.Store{},
		toolsDataStore: &toolsdata.Store{},
		paperTrading:   &papertrading.Store{},
	}
}

// templateVar matches a path variable such as {id} or {toolType:[a-z0-9-]+}.
var templateVar = regexp.MustCompile(`\{[^}]+\}`)

// routeRequest is one request that reaches a registered route.
type routeRequest struct {
	method, template, path string
}

// routeRequests walks the router and returns one request per route and method.
func routeRequests(t *testing.T, r *mux.Router) []routeRequest {
	t.Helper()
	var out []routeRequest
	err := r.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		if route.GetHandler() == nil {
			return nil // a subrouter, its routes follow
		}
		template, err := route.GetPathTemplate()
		if err != nil {
			return err
		}
		methods, err := route.GetMethods()
		if err != nil {
			methods = []string{http.MethodGet, http.MethodPost} // the route accepts any method
		}
		for _, method := range methods {
			out = append(out, routeRequest{method, template, templateVar.ReplaceAllString(template, "1")})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the router: %v", err)
	}
	return out
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	return db
}

// noFeatureData says that no data needs a feature.
type noFeatureData struct{}

func (noFeatureData) DataUsage(context.Context) (appsettings.DataUsage, error) {
	return appsettings.DataUsage{}, nil
}

// newSettings returns a settings store with the features.
func newSettings(t *testing.T, db *gorm.DB, in appsettings.Settings) *appsettings.Store {
	t.Helper()
	store, err := appsettings.NewStore(db, noFeatureData{})
	if err != nil {
		t.Fatal(err)
	}
	in.DateFormat = "YYYY-MM-DD"
	if err := store.Restore(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestToolsAPIGateByFlag(t *testing.T) {
	const taxPath = "/api/v0/tools/tax-simulator/cases"
	const portfolioPath = "/api/v0/tools/portfolio-simulator/cases"

	const pensionPath = "/api/v0/tools/pension-simulator/cases"
	const mortgagePath = "/api/v0/tools/mortgage-simulator/cases"

	tests := []struct {
		name     string
		settings appsettings.Settings
		open     []string // the paths that answer; the others are forbidden
	}{
		{"all off", appsettings.Settings{}, nil},
		{"financial only", appsettings.Settings{FinancialSimulator: true}, []string{portfolioPath}},
		{"tax only", appsettings.Settings{TaxSimulator: true}, []string{taxPath}},
		{"pension only", appsettings.Settings{PensionSimulator: true}, []string{pensionPath}},
		{"mortgage only", appsettings.Settings{MortgageSimulator: true}, []string{mortgagePath}},
		{
			"all on",
			appsettings.Settings{FinancialSimulator: true, TaxSimulator: true, PensionSimulator: true, MortgageSimulator: true},
			[]string{portfolioPath, taxPath, pensionPath, mortgagePath},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store, err := toolsdata.NewStore(newTestDB(t))
			if err != nil {
				t.Fatalf("create store: %v", err)
			}
			app := &MainAppHandler{
				authGuard:      func(next http.Handler) http.Handler { return next },
				settings:       newSettings(t, newTestDB(t), tc.settings),
				toolsDataStore: store,
			}
			root := mux.NewRouter()
			app.attachAPIV0(root.PathPrefix("/api/v0").Subrouter())

			for _, path := range []string{taxPath, portfolioPath, pensionPath, mortgagePath} {
				want := http.StatusForbidden
				if slices.Contains(tc.open, path) {
					want = http.StatusOK
				}
				rec := httptest.NewRecorder()
				root.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
				if rec.Code != want {
					t.Errorf("GET %s: got status %d, want %d", path, rec.Code, want)
				}
			}
		})
	}
}

func TestPaperTradingGateByFlag(t *testing.T) {
	const path = "/api/v0/paper-trading/scenarios"
	for _, tc := range []struct {
		enabled           bool
		wantGet, wantPost int
	}{
		{false, http.StatusForbidden, http.StatusForbidden},
		{true, http.StatusOK, http.StatusBadRequest}, // a POST without a body
	} {
		db := newTestDB(t)
		marketStore, err := marketdata.NewStore(db)
		if err != nil {
			t.Fatal(err)
		}
		store, err := papertrading.NewStore(db, adapter.PaperTradingMarketData(marketStore), "CHF")
		if err != nil {
			t.Fatal(err)
		}
		app := &MainAppHandler{
			authGuard:    func(next http.Handler) http.Handler { return next },
			settings:     newSettings(t, db, appsettings.Settings{PaperTrading: tc.enabled}),
			paperTrading: store,
		}
		root := mux.NewRouter()
		app.attachAPIV0(root.PathPrefix("/api/v0").Subrouter())
		for method, want := range map[string]int{http.MethodGet: tc.wantGet, http.MethodPost: tc.wantPost} {
			rec := httptest.NewRecorder()
			root.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))
			if rec.Code != want {
				t.Errorf("enabled %v: %s got status %d, want %d", tc.enabled, method, rec.Code, want)
			}
		}
	}
}

func TestApiGuardCoversEveryRoute(t *testing.T) {
	root := mux.NewRouter()
	guardedApp(t, refuseAll).attachAPIV0(root.PathPrefix("/api/v0").Subrouter())

	routes := routeRequests(t, root)
	// one route per group, so the test fails if the walk misses an optional group
	for _, want := range []string{
		"/api/v0/settings", "/api/v0/stats", "/api/v0/fin/entries", "/api/v0/fin/instrument",
		"/api/v0/fin/portfolio/lots", "/api/v0/fin/fx/pairs", "/api/v0/tasks", "/api/v0/import/profiles",
		"/api/v0/backup", "/api/v0/tools/{toolType:[a-z0-9-]+}/cases", "/api/v0/paper-trading/scenarios",
	} {
		if !slices.ContainsFunc(routes, func(r routeRequest) bool { return r.template == want }) {
			t.Errorf("the walk did not find %s", want)
		}
	}

	requests := routes
	for _, r := range routes {
		requests = append(requests, routeRequest{"PROPFIND", r.template, r.path}) // no route accepts this method
	}
	requests = append(requests,
		routeRequest{http.MethodGet, "", "/api/v0"},
		routeRequest{http.MethodGet, "", "/api/v0/"},
		routeRequest{http.MethodGet, "", "/api/v0/does/not/exist"},
		routeRequest{http.MethodPost, "", "/api/v0/does/not/exist"},
	)

	for _, req := range requests {
		t.Run(req.method+" "+req.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			root.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), req.method, req.path, nil))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}
