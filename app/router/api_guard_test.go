package router

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"testing"

	"github.com/gorilla/mux"

	handlrs "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/internal/csvimport"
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
func guardedApp(guard mux.MiddlewareFunc) *MainAppHandler {
	return &MainAppHandler{
		authGuard:      guard,
		appSettings:    handlrs.AppSettings{InvestmentInstruments: true, FinancialSimulator: true},
		taskRunner:     &taskrunner.Runner{},
		csvImportStore: &csvimport.Store{},
		toolsDataStore: &toolsdata.Store{},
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

func TestApiGuardCoversEveryRoute(t *testing.T) {
	root := mux.NewRouter()
	if err := guardedApp(refuseAll).attachApiV0(root.PathPrefix("/api/v0").Subrouter()); err != nil {
		t.Fatal(err)
	}

	routes := routeRequests(t, root)
	// one route per group, so the test fails if the walk misses an optional group
	for _, want := range []string{
		"/api/v0/settings", "/api/v0/stats", "/api/v0/fin/entries", "/api/v0/fin/instrument",
		"/api/v0/fin/portfolio/lots", "/api/v0/fin/fx/pairs", "/api/v0/tasks", "/api/v0/import/profiles",
		"/api/v0/backup", "/api/v0/tools/{toolType:[a-z0-9-]+}/cases",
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
