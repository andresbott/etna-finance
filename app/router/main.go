package router

import (
	_ "embed"
	"fmt"
	"log/slog"
	"net/http"

	handlrs "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/app/spa"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
	"github.com/go-bumbu/http/middleware"
	"github.com/go-bumbu/userauth"
	"github.com/go-bumbu/userauth/authenticator"
	"github.com/go-bumbu/userauth/handlers/sessionauth"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
)

type Cfg struct {
	Db                *gorm.DB
	SessionAuth       *sessionauth.Manager
	UserMngr          userauth.LoginHandler
	AuthDisabled      bool   // when true, no login required; all operations use DefaultUser
	DefaultUser       string // used when AuthDisabled=true
	Logger            *slog.Logger
	LogLevel          string // human-readable log level, surfaced on the about page
	BackupDestination string
	ProductionMode    bool
	AppSettings       handlrs.AppSettings
	TaskRunner        *taskrunner.Runner
	// ScheduleStore and Scheduler: when set, used by the tasks API. Must be created and started by the caller (e.g. server).
	ScheduleStore *taskrunner.ScheduleStore
	Scheduler     *taskrunner.Scheduler
	// TaskLogGetter: when set, tasks API serves execution logs (GET /tasks/executions/:id/logs).
	TaskLogGetter taskrunner.TaskLogGetter
	// FinStore and MarketStore: when set, used instead of creating from Db (e.g. when task runner is initialized in runServer).
	FinStore        *accounting.Store
	MarketStore     *marketdata.Store
	CsvImportStore  *csvimport.Store
	AttachmentStore *filestore.Store
	ToolsDataStore  *toolsdata.Store
	// ReferenceClient: optional. When set, enables instrument symbol autofill (GET /fin/instrument/lookup).
	ReferenceClient importer.ReferenceClient
}

// MainAppHandler is the entrypoint http handler for the whole application
type MainAppHandler struct {
	router            *mux.Router
	db                *gorm.DB
	finStore          *accounting.Store
	marketStore       *marketdata.Store
	SessionAuth       *sessionauth.Manager
	userMngr          userauth.LoginHandler
	authDisabled      bool
	defaultUser       string
	authGuard         mux.MiddlewareFunc // the one guard in front of every /api/v0 route
	logLevel          string
	backupDestination string
	productionMode    bool
	appSettings       handlrs.AppSettings
	taskRunner        *taskrunner.Runner
	scheduler         *taskrunner.Scheduler
	scheduleStore     *taskrunner.ScheduleStore
	taskLogGetter     taskrunner.TaskLogGetter
	csvImportStore    *csvimport.Store
	attachmentStore   *filestore.Store
	toolsDataStore    *toolsdata.Store
	referenceClient   importer.ReferenceClient
}

func (h *MainAppHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r)
}

func New(cfg Cfg) (*MainAppHandler, error) {
	r := mux.NewRouter()
	app := MainAppHandler{
		router:            r,
		db:                cfg.Db,
		SessionAuth:       cfg.SessionAuth,
		userMngr:          cfg.UserMngr,
		authDisabled:      cfg.AuthDisabled,
		defaultUser:       cfg.DefaultUser,
		authGuard:         newAuthGuard(cfg),
		logLevel:          cfg.LogLevel,
		backupDestination: cfg.BackupDestination,
		productionMode:    cfg.ProductionMode,
		appSettings:       cfg.AppSettings,
		taskRunner:        cfg.TaskRunner,
		scheduleStore:     cfg.ScheduleStore,
		scheduler:         cfg.Scheduler,
		taskLogGetter:     cfg.TaskLogGetter,
		csvImportStore:    cfg.CsvImportStore,
		attachmentStore:   cfg.AttachmentStore,
		toolsDataStore:    cfg.ToolsDataStore,
		referenceClient:   cfg.ReferenceClient,
	}

	if cfg.MarketStore == nil || cfg.FinStore == nil {
		return nil, fmt.Errorf("router Cfg: MarketStore and FinStore are required")
	}
	app.marketStore = cfg.MarketStore
	app.finStore = cfg.FinStore

	promHisto, err := middleware.NewPromHistogram("", nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create prometheus histogram: %w", err)
	}
	prodMid := middleware.New(middleware.Cfg{
		JsonErrors:  true,
		GenericErrs: false,
		Logger:      cfg.Logger,
		PromHisto:   promHisto,
	})
	r.Use(prodMid.Middleware)

	app.attachUserAuth(app.router.PathPrefix("/auth").Subrouter())

	// add a handler for /api/v0, this includes authentication on tasks
	if err := app.attachApiV0(app.router.PathPrefix("/api/v0").Subrouter()); err != nil {
		return nil, err
	}

	// add the spa to path /
	if err := app.attachSpa(app.router.PathPrefix("/").Subrouter(), "/"); err != nil {
		return nil, err
	}

	return &app, nil
}

// newAuthGuard returns the middleware that authenticates a request, or that injects
// the default user when auth is disabled.
func newAuthGuard(cfg Cfg) mux.MiddlewareFunc {
	var handler authenticator.AuthHandler = cfg.SessionAuth
	if cfg.AuthDisabled {
		handler = NewNoAuthHandler(cfg.DefaultUser)
	}
	return authenticator.New([]authenticator.AuthHandler{handler}, cfg.Logger, nil, nil).Middleware
}

func (h *MainAppHandler) attachSpa(r *mux.Router, path string) error {
	// if you want to serve the spa from the root, pass "/" to the spa handler and the path prefix
	// note that the SPA base and route needs to be adjusted accordingly
	spaHandler, err := spa.App(path)
	if err != nil {
		return err
	}
	r.Methods(http.MethodGet).PathPrefix(path).Handler(spaHandler)
	return nil
}

func (h *MainAppHandler) attachUserAuth(r *mux.Router) {
	if h.authDisabled {
		// Auth disabled: no-op login/logout, status returns default user as logged in
		r.Path("/login").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
		r.Path("/login").Methods(http.MethodOptions).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		r.Path("/login").HandlerFunc(StatusErr(http.StatusMethodNotAllowed))
		r.Path("/logout").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
		r.Path("/status").Methods(http.MethodGet).Handler(handlrs.AuthStatusHandler(nil, true, h.defaultUser))
		r.Path("/status").HandlerFunc(StatusErr(http.StatusMethodNotAllowed))
	} else {
		// LOGIN
		r.Path("/login").Methods(http.MethodPost).Handler(h.SessionAuth.JsonAuthHandler(h.userMngr))
		r.Path("/login").Methods(http.MethodOptions).Handler(
			http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {}))
		// TODO add a basic form login here to the GET method
		r.Path("/login").HandlerFunc(StatusErr(http.StatusMethodNotAllowed))

		// LOGOUT
		r.Path("/logout").Handler(h.SessionAuth.LogoutHandler("/"))

		// STATUS
		r.Path("/status").Methods(http.MethodGet).Handler(handlrs.AuthStatusHandler(h.SessionAuth, false, ""))
		r.Path("/status").HandlerFunc(StatusErr(http.StatusMethodNotAllowed))
	}

	// OPTIONS
	//r.Path("/user/options").Methods(http.MethodGet).Handler(handlers.StatusErr(http.StatusNotImplemented))
	r.Path("/user/options").HandlerFunc(StatusErr(http.StatusMethodNotAllowed))
}

func StatusErr(status int) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, http.StatusText(status), status)
	}
}
func StatusErrText(status int, text string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, text, status)
	}
}
