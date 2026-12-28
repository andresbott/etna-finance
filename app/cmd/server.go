package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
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
	// SQLite: limit to one open connection to prevent SQLITE_BUSY when concurrent
	// goroutines (task runner, HTTP handlers) try to write at the same time.
	// Also enable WAL mode for better read/write concurrency and set a busy timeout
	// so any remaining contention blocks instead of failing immediately.
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxOpenConns(10)
	db.Exec("PRAGMA journal_mode=WAL")
	db.Exec("PRAGMA busy_timeout=5000")

	// ——— Application stores (shared by router and task runner) ———
	marketStore, finStore, csvImportStore, attachmentStore, toolsDataStore, err := initStores(db, cfg, l)
	if err != nil {
		return err
	}

	// Without the flag too: a backup includes the scenarios.
	paperStore, err := papertrading.NewStore(db, adapter.PaperTradingMarketData(marketStore), cfg.Settings.MainCurrency)
	if err != nil {
		return fmt.Errorf("paper trading store: %w", err)
	}

	// ——— InvestmentInstruments and RSU config vs DB consistency ———
	autoEnabledFeatures, err := reconcileFeatureSettings(&cfg, finStore, l)
	if err != nil {
		return err
	}

	// ——— Task runner and cron scheduler (started inside GroupRunner task) ———
	backupDest := filepath.Join(cfg.DataDir, backupsDir)
	taskRunner, scheduleStore, scheduler, err := initTaskRunnerAndScheduler(cfg, db, l, marketStore, finStore, csvImportStore, attachmentStore, toolsDataStore, paperStore, backupDest)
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
			DateFormat:            cfg.Settings.DateFormat,
			MainCurrency:          cfg.Settings.MainCurrency,
			Currencies:            cfg.Settings.AllCurrencies(),
			InvestmentInstruments: cfg.Settings.InvestmentInstruments,
			Rsu:                   cfg.Settings.Rsu,
			FinancialSimulator:    cfg.Settings.FinancialSimulator,
			TaxSimulator:          cfg.Settings.TaxSimulator,
			PaperTrading:          cfg.Settings.PaperTrading,
			PensionSimulator:      cfg.Settings.PensionSimulator,
			MaxAttachmentSizeMB:   cfg.Settings.MaxAttachmentSizeMB,
			Version:               metainfo.Version,
			AutoEnabled:           autoEnabledFeatures,
		},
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
			slog.Any("patterns", describePatterns(deleted)),
		)
	}
	return nil
}

// describePatterns returns one text per pattern, ordered by category ID.
func describePatterns(patterns map[uint][]csvimport.CategoryPattern) []string {
	var texts []string
	for _, id := range slices.Sorted(maps.Keys(patterns)) {
		for _, p := range patterns[id] {
			text := fmt.Sprintf("category %d: %s", id, p.Pattern)
			if p.IsRegex {
				text += " (regex)"
			}
			texts = append(texts, text)
		}
	}
	return texts
}

// featureAutoEnable records a feature that was turned on despite the config disabling it,
// along with the warning message and reason code emitted for the discrepancy.
type featureAutoEnable struct {
	feature string // key exposed to the UI: "rsu" | "investmentInstruments"
	warnMsg string
	reason  string
}

// dbFeatureFacts are the database conditions that can force a feature on at startup.
type dbFeatureFacts struct {
	hasRestrictedStock bool // any restricted-stock account
	hasInvestment      bool // any investment OR restricted-stock account
	hasVestForfeit     bool // any vest/forfeit transaction
}

// decideFeatureSettings is the pure reconciliation core: given the configured RSU /
// InvestmentInstruments flags and the relevant DB facts, it returns the effective flags
// and the list of features that had to be auto-enabled (with their warning/reason).
//
// RSU is resolved first because InvestmentInstruments depends on the effective RSU value.
func decideFeatureSettings(rsu, instruments, paperTrading bool, facts dbFeatureFacts) (effRsu, effInstruments bool, autoEnabled []featureAutoEnable) {
	effRsu, effInstruments = rsu, instruments

	if !effRsu {
		switch {
		case facts.hasRestrictedStock:
			effRsu = true
			autoEnabled = append(autoEnabled, featureAutoEnable{
				"rsu",
				"config discrepancy: Settings.Rsu is false but database contains restricted-stock accounts; enabling Rsu",
				"db_has_restricted_stock_accounts",
			})
		case facts.hasVestForfeit:
			effRsu = true
			autoEnabled = append(autoEnabled, featureAutoEnable{
				"rsu",
				"config discrepancy: Settings.Rsu is false but database contains vest/forfeit transactions; enabling Rsu",
				"db_has_vest_forfeit_transactions",
			})
		}
	}

	if !effInstruments {
		switch {
		case effRsu:
			effInstruments = true
			autoEnabled = append(autoEnabled, featureAutoEnable{
				"investmentInstruments",
				"config discrepancy: Settings.Rsu is true but Settings.InvestmentInstruments is false; enabling InvestmentInstruments (required by RSU)",
				"rsu_requires_instruments",
			})
		case facts.hasInvestment:
			effInstruments = true
			autoEnabled = append(autoEnabled, featureAutoEnable{
				"investmentInstruments",
				"config discrepancy: Settings.InvestmentInstruments is false but database contains investment or restricted-stock accounts; enabling InvestmentInstruments",
				"db_has_investment_accounts",
			})
		case paperTrading:
			effInstruments = true
			autoEnabled = append(autoEnabled, featureAutoEnable{
				"investmentInstruments",
				"config discrepancy: Settings.PaperTrading is true but Settings.InvestmentInstruments is false; enabling InvestmentInstruments (required by paper trading)",
				"paper_trading_requires_instruments",
			})
		}
	}
	return effRsu, effInstruments, autoEnabled
}

// reconcileFeatureSettings reconciles the RSU and InvestmentInstruments feature flags
// against the database: it gathers the relevant facts (in a single account listing, plus
// a lazy vest/forfeit lookup only when RSU isn't otherwise implied), applies the pure
// decision in decideFeatureSettings, logs a warning per discrepancy, and returns the keys
// of any features that were auto-enabled so the UI can label them.
func reconcileFeatureSettings(cfg *AppCfg, finStore *accounting.Store, l *slog.Logger) ([]string, error) {
	ctx := context.Background()

	accounts, err := finStore.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing accounts at startup: %w", err)
	}
	var facts dbFeatureFacts
	for _, acc := range accounts {
		switch acc.Type {
		case accounting.RestrictedStockAccountType:
			facts.hasRestrictedStock = true
			facts.hasInvestment = true
		case accounting.InvestmentAccountType:
			facts.hasInvestment = true
		default:
			// no other account type turns a feature on
		}
	}

	// Vest/forfeit transactions only affect RSU, and only when it isn't already implied
	// by config or a restricted-stock account — skip the query otherwise.
	if !cfg.Settings.Rsu && !facts.hasRestrictedStock {
		vestTxs, _, err := finStore.ListTransactions(ctx, accounting.ListOpts{
			Types: []accounting.TxType{accounting.StockVestTransaction, accounting.StockForfeitTransaction},
			Limit: 1,
		})
		if err != nil {
			return nil, fmt.Errorf("checking vest/forfeit transactions at startup: %w", err)
		}
		facts.hasVestForfeit = len(vestTxs) > 0
	}

	effRsu, effInstruments, autoEnabled := decideFeatureSettings(cfg.Settings.Rsu, cfg.Settings.InvestmentInstruments, cfg.Settings.PaperTrading, facts)
	cfg.Settings.Rsu = effRsu
	cfg.Settings.InvestmentInstruments = effInstruments

	keys := make([]string, 0, len(autoEnabled))
	for _, e := range autoEnabled {
		l.Warn(e.warnMsg, slog.String("component", "startup"), slog.String("reason", e.reason))
		keys = append(keys, e.feature)
	}
	return keys, nil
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
