// Package router connects the handlers to the URL paths of the API and the web UI.
package router

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-bumbu/http/middleware"
	"github.com/gorilla/mux"
	"gorm.io/gorm"

	handlrs "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/app/spa"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

type Cfg struct {
	Db                *gorm.DB
	Auth              AuthCfg
	Logger            *slog.Logger
	LogLevel          string // human-readable log level, surfaced on the about page
	BackupDestination string
	ProductionMode    bool
	// AppSettings are the settings of the config file, and SettingsStore has the ones that the user can change.
	AppSettings   handlrs.AppSettings
	SettingsStore *appsettings.Store
	TaskRunner    *taskrunner.Runner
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
	// PaperTradingStore: optional. Without it, the paper trading API answers 403.
	PaperTradingStore *papertrading.Store
	// ReferenceClient: optional. When set, enables instrument symbol autofill (GET /fin/instrument/lookup).
	ReferenceClient importer.ReferenceClient
}

// MainAppHandler is the entrypoint http handler for the whole application.
type MainAppHandler struct {
	router            *mux.Router
	db                *gorm.DB
	finStore          *accounting.Store
	marketStore       *marketdata.Store
	authGuard         mux.MiddlewareFunc // the one guard in front of every /api/v0 route
	logger            *slog.Logger
	logLevel          string
	backupDestination string
	productionMode    bool
	appSettings       handlrs.AppSettings
	settings          *appsettings.Store
	taskRunner        *taskrunner.Runner
	scheduler         *taskrunner.Scheduler
	scheduleStore     *taskrunner.ScheduleStore
	taskLogGetter     taskrunner.TaskLogGetter
	csvImportStore    *csvimport.Store
	attachmentStore   *filestore.Store
	toolsDataStore    *toolsdata.Store
	paperTrading      *papertrading.Store
	referenceClient   importer.ReferenceClient
}

func (h *MainAppHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.router.ServeHTTP(w, r)
}

func New(cfg Cfg) (*MainAppHandler, error) {
	authGuard, err := newAuthGuard(cfg.Auth, cfg.Logger)
	if err != nil {
		return nil, fmt.Errorf("router Cfg: %w", err)
	}

	r := mux.NewRouter()
	app := MainAppHandler{
		router:            r,
		db:                cfg.Db,
		authGuard:         authGuard,
		logger:            cfg.Logger,
		logLevel:          cfg.LogLevel,
		backupDestination: cfg.BackupDestination,
		productionMode:    cfg.ProductionMode,
		appSettings:       cfg.AppSettings,
		settings:          cfg.SettingsStore,
		taskRunner:        cfg.TaskRunner,
		scheduleStore:     cfg.ScheduleStore,
		scheduler:         cfg.Scheduler,
		taskLogGetter:     cfg.TaskLogGetter,
		csvImportStore:    cfg.CsvImportStore,
		attachmentStore:   cfg.AttachmentStore,
		toolsDataStore:    cfg.ToolsDataStore,
		paperTrading:      cfg.PaperTradingStore,
		referenceClient:   cfg.ReferenceClient,
	}

	if cfg.MarketStore == nil || cfg.FinStore == nil || cfg.CsvImportStore == nil || cfg.SettingsStore == nil {
		return nil, errors.New("router Cfg: MarketStore, FinStore, CsvImportStore and SettingsStore are required")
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

	// add a handler for /api/v0, every route in it is behind the auth guard
	app.attachAPIV0(app.router.PathPrefix("/api/v0").Subrouter())

	// add the spa to path /
	if err := app.attachSpa(app.router.PathPrefix("/").Subrouter(), "/"); err != nil {
		return nil, err
	}

	return &app, nil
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

func StatusErr(status int) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, http.StatusText(status), status)
	}
}

func StatusErrText(status int, text string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, text, status)
	}
}
