package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/andresbott/etna/app/adapter"
	"github.com/andresbott/etna/app/metainfo"
	"github.com/andresbott/etna/app/router"
	handlers "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/app/tasks"
	"github.com/andresbott/etna/internal/accounting"
	"github.com/andresbott/etna/internal/appsettings"
	"github.com/andresbott/etna/internal/backup"
	"github.com/andresbott/etna/internal/csvimport"
	"github.com/andresbott/etna/internal/filestore"
	"github.com/andresbott/etna/internal/marketdata"
	"github.com/andresbott/etna/internal/marketdata/importer"
	"github.com/andresbott/etna/internal/papertrading"
	"github.com/andresbott/etna/internal/taskrunner"
	"github.com/andresbott/etna/internal/toolsdata"
)

const (
	dbFile         = "carbon.db"
	backupsDir     = "backup"
	attachmentsDir = "attachments"
)

func serverCmd() *cobra.Command {
	configFile := "./config.yaml"
	cmd := &cobra.Command{
		Use:   "start",
		Short: "start a web server",
		Long:  "start a web server demonstrating the different features of the library",
		RunE: func(_ *cobra.Command, _ []string) error {
			return runServer(configFile)
		},
	}

	cmd.Flags().StringVarP(&configFile, "config", "c", configFile, "config file")
	return cmd
}

func runServer(configFile string) error {
	// ——— Config and logger ———
	cfg, err := getAppCfg(configFile)
	if err != nil {
		return err
	}
	_ = cfg
	l := defaultLogger(GetLogLevel(cfg.Env.LogLevel))

	l.Info("App startup",
		slog.String("component", "startup"),
		slog.String("version", metainfo.Version),
		slog.String("Build Date", metainfo.BuildTime),
		slog.String("commit", metainfo.ShaVer),
	)
	logConfigMsgs(l, cfg.Msgs)

	// ——— Auth ———
	authCfg, err := cfg.Auth.routerCfg()
	if err != nil {
		return err
	}
	logAuthMethod(l, authCfg, cfg.Server.Addr())

	// ——— Data directory ———
	err = initDataDir(cfg.DataDir)
	if err != nil {
		return err
	}
	l.Info("using data directory", slog.String("path", cfg.DataDir))

	// ——— Database ———
	gormLogger := gormlogger.NewSlogLogger(
		l.With(slog.String("component", "gorm")),
		gormlogger.Config{
			IgnoreRecordNotFoundError: true,
			LogLevel:                  gormlogger.Warn, // only warnings and errors, not every SQL
		},
	)
	db, err := gorm.Open(sqlite.Open(filepath.Join(cfg.DataDir, dbFile)), &gorm.Config{
		Logger: gormLogger,
	})
	if err != nil {
		return err
	}
	// The HTTP handlers and the tasks share up to 10 connections. In WAL mode, reads can run beside one write. SQLite
	// allows only one write at a time: the driver makes each connection wait up to 5 seconds for a lock.
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxOpenConns(10)
	db.Exec("PRAGMA journal_mode=WAL")

	// ——— Application stores (shared by router and task runner) ———
	marketStore, finStore, csvImportStore, attachmentStore, toolsDataStore, err := initStores(db, cfg, l)
	if err != nil {
		return err
	}

	// Also while the feature is off: a backup includes the scenarios, and the user can turn it on at any time.
	paperStore, err := papertrading.NewStore(db, adapter.PaperTradingMarketData(marketStore), cfg.Settings.MainCurrency)
	if err != nil {
		return fmt.Errorf("paper trading store: %w", err)
	}

	// ——— Settings that the user changes in the UI ———
	settingsStore, err := initSettings(db, cfg, finStore, l)
	if err != nil {
		return err
	}

	// ——— Task runner and cron scheduler (started inside GroupRunner task) ———
	backupDest := filepath.Join(cfg.DataDir, backupsDir)
	taskRunner, scheduleStore, scheduler, err := initTaskRunnerAndScheduler(cfg, db, l, marketStore, finStore, csvImportStore, attachmentStore, toolsDataStore, paperStore, settingsStore, backupDest)
	if err != nil {
		return err
	}

	// ——— Router (API, SPA, handlers) ———
	var referenceClient importer.ReferenceClient
	if len(cfg.MarketDataImporters.Massive.APIKeys) > 0 {
		refPool, err := importer.NewMassiveReferencePool(cfg.MarketDataImporters.Massive.APIKeys)
		if err != nil {
			return fmt.Errorf("reference importer pool (massive): %w", err)
		}
		referenceClient = refPool
	}
	routerCfg := router.Cfg{
		Db:                db,
		Auth:              authCfg,
		Logger:            l,
		LogLevel:          GetLogLevel(cfg.Env.LogLevel).String(),
		BackupDestination: backupDest,
		ProductionMode:    cfg.Env.Production,
		AppSettings: handlers.AppSettings{
			MainCurrency:        cfg.Settings.MainCurrency,
			Currencies:          cfg.Settings.AllCurrencies(),
			MaxAttachmentSizeMB: cfg.Settings.MaxAttachmentSizeMB,
			Version:             metainfo.Version,
		},
		SettingsStore:     settingsStore,
		TaskRunner:        taskRunner,
		ScheduleStore:     scheduleStore,
		Scheduler:         scheduler,
		TaskLogGetter:     taskrunner.NewFileTaskLogReader(filepath.Join(cfg.DataDir, "tasklogs")),
		FinStore:          finStore,
		MarketStore:       marketStore,
		CsvImportStore:    csvImportStore,
		AttachmentStore:   attachmentStore,
		ToolsDataStore:    toolsDataStore,
		PaperTradingStore: paperStore,
		ReferenceClient:   referenceClient,
	}
	mainAppHandler, err := router.New(routerCfg)
	if err != nil {
		return fmt.Errorf("unable to create initialize main app handler:%w", err)
	}

	// ——— Run main server, observability server, and task runner concurrently ———
	mainSrv := &http.Server{
		Addr:              cfg.Server.Addr(),
		Handler:           mainAppHandler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	obsSrv := &http.Server{
		Addr:              cfg.Obs.Addr(),
		Handler:           handlers.Admin(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	g, gctx := errgroup.WithContext(rootCtx)
	g.Go(func() error { return serveHTTP(gctx, mainSrv, l, "server") })
	g.Go(func() error { return serveHTTP(gctx, obsSrv, l, "observability") })
	g.Go(func() error { return runTasks(gctx, taskRunner, scheduler) })

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		rootCancel()
	}()

	return g.Wait()
}

// initStores creates the application-level data stores shared by router and task runner.
func initStores(db *gorm.DB, cfg AppCfg, l *slog.Logger) (*marketdata.Store, *accounting.Store, *csvimport.Store, *filestore.Store, *toolsdata.Store, error) {
	retention, err := cfg.MarketData.Retention.toRetention()
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("market data retention: %w", err)
	}
	marketStore, err := marketdata.NewStore(db, marketdata.WithRetention(retention))
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("market data store: %w", err)
	}
	finStore, err := accounting.NewStore(db, adapter.MarketData(marketStore), accounting.WithMainCurrency(cfg.Settings.MainCurrency))
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("accounting store: %w", err)
	}
	csvImportStore, err := csvimport.NewStore(db)
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("csv import store: %w", err)
	}
	if err := dropOrphanPatterns(context.Background(), finStore, csvImportStore, l); err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("drop the patterns without a category: %w", err)
	}
	maxAttachmentBytes := int64(10 * 1024 * 1024) // default 10MB
	if cfg.Settings.MaxAttachmentSizeMB > 0 {
		maxAttachmentBytes = int64(cfg.Settings.MaxAttachmentSizeMB * 1024 * 1024)
	}
	attachmentStore, err := filestore.New(db, filepath.Join(cfg.DataDir, attachmentsDir), maxAttachmentBytes)
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("attachment store: %w", err)
	}
	toolsDataStore, err := toolsdata.NewStore(db)
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("tools data store: %w", err)
	}
	return marketStore, finStore, csvImportStore, attachmentStore, toolsDataStore, nil
}

// dropOrphanPatterns deletes the patterns of categories that do not exist, and logs them so that the user can add them to
// another category. Older versions kept the rules of a deleted category.
func dropOrphanPatterns(ctx context.Context, fin *accounting.Store, patterns *csvimport.Store, l *slog.Logger) error {
	var ids []uint
	for _, categoryType := range []accounting.CategoryType{accounting.IncomeCategory, accounting.ExpenseCategory} {
		categories, err := fin.ListDescendantCategories(ctx, 0, -1, categoryType)
		if err != nil {
			return err
		}
		for _, c := range categories {
			ids = append(ids, c.ID)
		}
	}
	deleted, err := patterns.KeepCategoryPatterns(ctx, ids)
	if err != nil {
		return err
	}
	if len(deleted) > 0 {
		l.Warn("deleted the category rules of categories that no longer exist",
			slog.String("component", "startup"),
			slog.Any("patterns", csvimport.DescribePatterns(deleted)),
		)
	}
	return nil
}

// initSettings creates the settings store. The first start stores the values of the config. Every later start ignores them,
// and warns if the config still sets them.
func initSettings(db *gorm.DB, cfg AppCfg, finStore *accounting.Store, l *slog.Logger) (*appsettings.Store, error) {
	store, err := appsettings.NewStore(db, adapter.FeatureData(finStore))
	if err != nil {
		return nil, fmt.Errorf("settings store: %w", err)
	}
	created, err := store.Init(context.Background(), cfg.Settings.initial())
	if err != nil {
		return nil, fmt.Errorf("store the initial settings: %w", err)
	}
	if created || len(cfg.InitialSettingsKeys) == 0 {
		return store, nil
	}
	l.Warn("the config sets keys that Etna reads only on the first start: change these settings in the UI, and delete the keys",
		slog.String("component", "startup"),
		slog.String("keys", "Settings."+strings.Join(cfg.InitialSettingsKeys, ", Settings.")),
	)
	return store, nil
}

// serveHTTP binds the listener, serves until ctx is cancelled, then shuts down gracefully.
func serveHTTP(ctx context.Context, srv *http.Server, l *slog.Logger, component string) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("%s listen: %w", component, err)
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	l.Info(component+" server started", slog.String("component", component), slog.String("addr", srv.Addr))
	<-ctx.Done()
	// WithoutCancel: ctx is already cancelled here, and Shutdown must still wait for the running requests.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		l.Warn(component+" server shutdown error", slog.String("component", component), slog.String("error", err.Error()))
	}
	l.Info(component+" server stopped", slog.String("component", component))
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// runTasks runs the task runner and the scheduler until ctx is cancelled, then waits for the running tasks to finish.
func runTasks(ctx context.Context, runner *taskrunner.Runner, scheduler *taskrunner.Scheduler) error {
	runner.Start()
	scheduler.Start(ctx)
	<-ctx.Done()
	scheduler.Stop()
	// WithoutCancel: ctx is already cancelled here, and Shutdown must still wait for the running tasks.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	return runner.Shutdown(shutdownCtx)
}

// initTaskRunnerAndScheduler creates the task runner, registers all tasks, and starts the scheduler.
func initTaskRunnerAndScheduler(
	cfg AppCfg,
	db *gorm.DB,
	l *slog.Logger,
	marketStore *marketdata.Store,
	finStore *accounting.Store,
	csvImportStore *csvimport.Store,
	attachmentStore *filestore.Store,
	toolsDataStore *toolsdata.Store,
	paperStore *papertrading.Store,
	settingsStore *appsettings.Store,
	backupDest string,
) (*taskrunner.Runner, *taskrunner.ScheduleStore, *taskrunner.Scheduler, error) {
	runner, err := taskrunner.NewRunner(taskrunner.Cfg{
		Parallelism: 6,
		QueueSize:   20,
		HistorySize: 20,
		Logger:      l,
		DB:          db,
		LogDir:      filepath.Join(cfg.DataDir, "tasklogs"),
		LogLevel:    GetLogLevel(cfg.Env.LogLevel),
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("task runner: %w", err)
	}

	scheduleStore, err := taskrunner.NewScheduleStore(db)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("schedule store: %w", err)
	}

	fxClient, err := newFXClient(cfg.MarketDataImporters)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("FX importer (%s): %w", cfg.MarketDataImporters.FXProvider, err)
	}
	var marketDataClient importer.Client
	var fundamentalsClient importer.FundamentalsClient
	var splitsClient importer.SplitsClient
	if len(cfg.MarketDataImporters.Massive.APIKeys) > 0 {
		pool, err := importer.NewMassivePool(cfg.MarketDataImporters.Massive.APIKeys)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("market data importer pool (massive): %w", err)
		}
		marketDataClient = pool
		fundamentalsPool, err := importer.NewMassiveFundamentalsPool(cfg.MarketDataImporters.Massive.APIKeys)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("fundamentals importer pool (massive): %w", err)
		}
		fundamentalsClient = fundamentalsPool
		splitsPool, err := importer.NewMassiveSplitsPool(cfg.MarketDataImporters.Massive.APIKeys)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("splits importer pool (massive): %w", err)
		}
		splitsClient = splitsPool
	}

	// Register tasks once; enqueue later via runner.AddRun(name) (scheduler and API).
	backupStores := backup.Stores{
		DB:                   db,
		Accounting:           finStore,
		MarketData:           marketStore,
		AccountingMarketData: adapter.MarketData,
		CSVImport:            csvImportStore,
		Files:                attachmentStore,
		ToolsData:            toolsDataStore,
		Schedules:            scheduleStore,
		PaperTrading:         paperStore,
		Settings:             settingsStore,
	}
	runner.RegisterTask(tasks.NewBackupTaskFn(backupStores, backupDest, l), tasks.BackupTaskName, 0)
	// A change of the splits of an instrument derives its lot units, gains and positions again.
	onSplitsChanged := finStore.RecomputeSplitUnits
	runner.RegisterTask(tasks.NewFinancialImportTaskFn(marketStore, marketDataClient, splitsClient, onSplitsChanged), tasks.FinancialImportTaskName, 0)
	runner.RegisterTask(tasks.NewFinancialBackfillTaskFn(marketStore, l, marketDataClient, splitsClient, onSplitsChanged), tasks.FinancialBackfillTaskName, 0)
	runner.RegisterTask(tasks.NewFXImportTaskFn(marketStore, cfg.Settings.MainCurrency, cfg.Settings.AllCurrencies(), fxClient), tasks.FXImportTaskName, 0)
	runner.RegisterTask(tasks.NewFXBackfillTaskFn(marketStore, l, cfg.Settings.MainCurrency, cfg.Settings.AllCurrencies(), fxClient), tasks.FXBackfillTaskName, 0)
	runner.RegisterTask(tasks.NewEPSImportTaskFn(marketStore, fundamentalsClient), tasks.EPSImportTaskName, 0)
	if !cfg.Env.Production {
		runner.RegisterTask(tasks.NewLogOnlyTaskFn(l), tasks.LogOnlyTaskName, 4)
		runner.RegisterTask(tasks.NewLogOnlyLongTaskFn(l), tasks.LogOnlyLongTaskName, 1)
		runner.RegisterTask(tasks.NewDebugFailTaskFn(l), tasks.DebugFailTaskName, 0)
	}

	enqueuer := taskrunner.FuncEnqueuer(func(_ context.Context, taskName string) error {
		_, err := runner.AddRun(taskName)
		return err
	})
	scheduler, err := taskrunner.NewScheduler(taskrunner.SchedulerCfg{
		ScheduleStore: scheduleStore,
		Enqueuer:      enqueuer,
		Logger:        l,
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("task scheduler: %w", err)
	}
	return runner, scheduleStore, scheduler, nil
}

// logConfigMsgs logs the messages that the config loader collected before there was a logger.
func logConfigMsgs(l *slog.Logger, msgs []Msg) {
	for _, m := range msgs {
		level := slog.LevelDebug
		switch m.Level {
		case "info":
			level = slog.LevelInfo
		case "warn":
			level = slog.LevelWarn
		}
		l.Log(context.Background(), level, m.Msg, slog.String("component", "config"))
	}
}

// logAuthMethod states at startup who can use Etna. The log levels "warn" and "error" hide it.
func logAuthMethod(l *slog.Logger, cfg router.AuthCfg, addr string) {
	if cfg.Method == router.AuthProxy {
		trusted := make([]string, 0, len(cfg.TrustedProxies))
		for _, p := range cfg.TrustedProxies {
			trusted = append(trusted, p.String())
		}
		l.Info("auth method \"proxy\": a trusted reverse proxy sets the user name",
			slog.String("component", "auth"),
			slog.String("method", cfg.Method),
			slog.String("userHeader", cfg.UserHeader),
			slog.String("trustedProxies", strings.Join(trusted, ", ")),
		)
		return
	}
	l.Info("auth method \"none\": no login, change the address with Server.BindIp",
		slog.String("component", "auth"),
		slog.String("method", cfg.Method),
		slog.String("addr", addr),
	)
}

func initDataDir(path string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("failed to get absolute path: %w", err)
	}

	info, err := os.Stat(absPath)
	switch {
	case os.IsNotExist(err):
		// Create the directory (and any missing parents)
		if err := os.MkdirAll(absPath, 0o750); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
	case err != nil:
		return fmt.Errorf("failed to stat path: %w", err)
	case !info.IsDir():
		return fmt.Errorf("path is not a directory: %s", absPath)
	}

	// create backup dir
	backupInfo, err := os.Stat(filepath.Join(absPath, backupsDir))
	switch {
	case os.IsNotExist(err):
		// Create the directory (and any missing parents)
		if err := os.MkdirAll(filepath.Join(absPath, backupsDir), 0o750); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
	case err != nil:
		return fmt.Errorf("failed to stat path: %w", err)
	case !backupInfo.IsDir():
		return fmt.Errorf("backup path is not a directory: %s", absPath)
	}

	// create attachments dir
	attachmentsDirInfo, err := os.Stat(filepath.Join(absPath, attachmentsDir))
	switch {
	case os.IsNotExist(err):
		if err := os.MkdirAll(filepath.Join(absPath, attachmentsDir), 0o750); err != nil {
			return fmt.Errorf("failed to create directory: %w", err)
		}
	case err != nil:
		return fmt.Errorf("failed to stat path: %w", err)
	case !attachmentsDirInfo.IsDir():
		return fmt.Errorf("attachments path is not a directory: %s", absPath)
	}

	return nil
}
