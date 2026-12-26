package router

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"

	handlrs "github.com/andresbott/etna/app/router/handlers"
	"github.com/andresbott/etna/app/router/handlers/backup"
	csvimportHandler "github.com/andresbott/etna/app/router/handlers/csvimport"
	finHandler "github.com/andresbott/etna/app/router/handlers/finance"
	mktHandler "github.com/andresbott/etna/app/router/handlers/marketdata"
	paperTradingHandler "github.com/andresbott/etna/app/router/handlers/papertrading"
	statsHandler "github.com/andresbott/etna/app/router/handlers/stats"
	taskHandler "github.com/andresbott/etna/app/router/handlers/tasks"
	toolsDataHandler "github.com/andresbott/etna/app/router/handlers/toolsdata"
)

// attachAPIV0 attaches every API route behind the one guard. A route needs no check of its
// own, and the fallback keeps unknown paths and methods behind the guard too.
func (h *MainAppHandler) attachAPIV0(r *mux.Router) {
	r.Use(h.authGuard)

	// attach api paths to api/v0
	r.Path("/me").Methods(http.MethodGet).Handler(handlrs.MeHandler())
	h.settingsAPI(r)
	h.statsAPI(r)
	h.accountingAPI(r)
	h.marketDataAPI(r)
	h.backupAPI(r)
	h.tasksAPI(r)
	if h.csvImportStore != nil {
		h.csvImportAPI(r)
	}
	h.toolsDataAPI(r)
	h.paperTradingAPI(r)

	// send a 400 error on everything else on the API
	r.PathPrefix("").HandlerFunc(StatusErrText(http.StatusBadRequest, "wrong api call"))
}

const settingsPath = "/settings"

func (h *MainAppHandler) settingsAPI(r *mux.Router) {
	getSymbols := func() ([]string, error) { return h.marketStore.ListPriceSymbols(context.Background()) }
	r.Path(settingsPath).Methods(http.MethodGet).Handler(handlrs.SettingsHandlerWithMarketData(h.appSettings, getSymbols))
}

const statsPath = "/stats"

func (h *MainAppHandler) statsAPI(r *mux.Router) {
	statsHndlr := statsHandler.Handler{DB: h.db, MarketStore: h.marketStore, FileStore: h.attachmentStore, LogLevel: h.logLevel}
	r.Path(statsPath).Methods(http.MethodGet).Handler(statsHndlr.Stats())
}

const (
	finProviderPath    = "/fin/provider"
	finAccountPath     = "/fin/account"
	finEntries         = "/fin/entries"
	finCategoryIncome  = "/fin/category/income"
	finCategoryExpense = "/fin/category/expense"
	finInstrumentPath  = "/fin/instrument"
	finPortfolio       = "/fin/portfolio"
	finReport          = "/fin/report"
)

// this api surface is quite inconsistent, I know....
// I haven't put too much thought into it for now and I will change it in the future.
func (h *MainAppHandler) accountingAPI(r *mux.Router) {
	finHndlr := finHandler.Handler{Store: h.finStore, InstrumentStore: h.marketStore, FileStore: h.attachmentStore, Reference: h.referenceClient}

	// ==========================================================================
	// Account Providers
	// ==========================================================================

	r.Path(finProviderPath).Methods(http.MethodGet).Handler(finHndlr.ListAccountProviders())

	r.Path(finProviderPath).Methods(http.MethodPost).Handler(finHndlr.CreateAccountProvider())

	r.Path(finProviderPath + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(finHndlr.UpdateAccountProvider))

	r.Path(finProviderPath + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(finHndlr.DeleteAccountProvider))
	// ==========================================================================
	// Accounts
	// ==========================================================================

	r.Path(finAccountPath).Methods(http.MethodPost).Handler(finHndlr.CreateAccount())

	r.Path(finAccountPath + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(finHndlr.UpdateAccount))

	r.Path(finAccountPath + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(finHndlr.DeleteAccount))
	// ==========================================================================
	// Entry Category
	// ==========================================================================

	catHandler := finHandler.CategoryHandler{Store: h.finStore}

	// list income categories
	r.Path(finCategoryIncome).Methods(http.MethodGet).Handler(catHandler.ListIncome(0))

	// create income categories
	r.Path(finCategoryIncome).Methods(http.MethodPost).Handler(catHandler.CreateIncome())

	// Update income categories
	r.Path(finCategoryIncome + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(catHandler.UpdateIncome))
	// TODO Move exposed as API yet

	// delete income category
	r.Path(finCategoryIncome + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(catHandler.DeleteIncome))

	// list expense categories
	r.Path(finCategoryExpense).Methods(http.MethodGet).Handler(catHandler.ListExpense(0))

	// create expense categories
	r.Path(finCategoryExpense).Methods(http.MethodPost).Handler(catHandler.CreateExpense())

	// Update expense categories
	r.Path(finCategoryExpense + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(catHandler.UpdateExpense))
	// TODO Move exposed as API yet

	// delete expense category
	r.Path(finCategoryExpense + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(catHandler.DeleteExpense))

	// ==========================================================================
	// Entries
	// ==========================================================================

	r.Path(finEntries).Methods(http.MethodGet).Handler(finHndlr.ListTx())

	r.Path(finEntries + "/{id}").Methods(http.MethodGet).HandlerFunc(byID(finHndlr.GetTx))

	r.Path(finEntries).Methods(http.MethodPost).Handler(finHndlr.CreateTx())

	r.Path(finEntries + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(finHndlr.UpdateTx))

	r.Path(finEntries + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(finHndlr.DeleteTx))

	// ==========================================================================
	// Attachments
	// ==========================================================================

	r.Path(finEntries + "/{id}/attachment").Methods(http.MethodPost).HandlerFunc(byID(finHndlr.UploadAttachment))

	r.Path(finEntries + "/{id}/attachment").Methods(http.MethodGet).HandlerFunc(byID(finHndlr.GetAttachment))

	r.Path(finEntries + "/{id}/attachment").Methods(http.MethodDelete).HandlerFunc(byID(finHndlr.DeleteAttachment))

	// ==========================================================================
	// Instruments
	// ==========================================================================

	if h.appSettings.InvestmentInstruments {
		r.Path(finInstrumentPath).Methods(http.MethodGet).Handler(finHndlr.ListInstruments())

		r.Path(finInstrumentPath).Methods(http.MethodPost).Handler(finHndlr.CreateInstrument())

		r.Path(finInstrumentPath + "/lookup").Methods(http.MethodGet).Handler(finHndlr.LookupInstrument())

		r.Path(finInstrumentPath + "/{id}").Methods(http.MethodGet).HandlerFunc(byID(finHndlr.GetInstrument))

		r.Path(finInstrumentPath + "/{id}").Methods(http.MethodPut).HandlerFunc(byID(finHndlr.UpdateInstrument))

		r.Path(finInstrumentPath + "/{id}").Methods(http.MethodDelete).HandlerFunc(byID(finHndlr.DeleteInstrument))
	} else {
		instrumentsDisabled := StatusErrText(http.StatusForbidden, "financial instruments are disabled")
		r.PathPrefix(finInstrumentPath).HandlerFunc(instrumentsDisabled)
	}

	// ==========================================================================
	// Portfolio
	// ==========================================================================

	if h.appSettings.InvestmentInstruments {
		attachPortfolioRoutes(r, finHndlr)
	}

	// ==========================================================================
	// Report
	// ==========================================================================

	r.Path(finReport + "/income-expense").Methods(http.MethodGet).Handler(finHndlr.IncomeExpenseReport())

	r.Path(finReport + "/balance").Methods(http.MethodGet).Handler(finHndlr.AccountBalance())
	r.Path(finReport + "/income-monthly").Methods(http.MethodGet).Handler(finHndlr.MonthlyIncomeReport())
}

// ==========================================================================
// Market Data
// ==========================================================================

const (
	finMarketDataPath = "/fin/marketdata"
	finFXPath         = "/fin/fx"
)

func (h *MainAppHandler) marketDataAPI(r *mux.Router) {
	mktHndlr := mktHandler.Handler{
		Store:        h.marketStore,
		MainCurrency: h.appSettings.MainCurrency,
		Currencies:   h.appSettings.Currencies,
		// A split change derives the lot units, the gains and the positions of the instrument again.
		OnSplitsChanged: h.finStore.RecomputeSplitUnits,
	}

	// ==========================================================================
	// Stock splits
	// ==========================================================================

	// GET /fin/marketdata/{symbol}/splits
	r.Path(finMarketDataPath + "/{symbol}/splits").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mktHndlr.ListSplits(mux.Vars(r)["symbol"]).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/splits
	r.Path(finMarketDataPath + "/{symbol}/splits").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mktHndlr.CreateSplit(mux.Vars(r)["symbol"]).ServeHTTP(w, r)
	})

	// PUT /fin/marketdata/{symbol}/splits/{id}
	r.Path(finMarketDataPath + "/{symbol}/splits/{id}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		byID(func(id uint) http.Handler { return mktHndlr.UpdateSplit(mux.Vars(r)["symbol"], id) })(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/splits/{id}
	r.Path(finMarketDataPath + "/{symbol}/splits/{id}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		byID(func(id uint) http.Handler { return mktHndlr.DeleteSplit(mux.Vars(r)["symbol"], id) })(w, r)
	})

	// GET /fin/marketdata/symbols (list symbols with price data; must be before {symbol} routes)
	r.Path(finMarketDataPath + "/symbols").Methods(http.MethodGet).Handler(mktHndlr.ListSymbols())

	// GET /fin/marketdata/{symbol}/prices?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(finMarketDataPath + "/{symbol}/prices").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.ListPrices(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices  (single point)
	r.Path(finMarketDataPath + "/{symbol}/prices").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreatePrice(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices/bulk
	r.Path(finMarketDataPath + "/{symbol}/prices/bulk").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreatePricesBulk(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices/stooq/preview
	r.Path(finMarketDataPath + "/{symbol}/prices/stooq/preview").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mktHndlr.PreviewStooq(mux.Vars(r)["symbol"]).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices/stooq
	r.Path(finMarketDataPath + "/{symbol}/prices/stooq").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mktHndlr.ImportStooq(mux.Vars(r)["symbol"]).ServeHTTP(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/prices?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(finMarketDataPath + "/{symbol}/prices").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mktHndlr.DeletePrices(mux.Vars(r)["symbol"]).ServeHTTP(w, r)
	})

	// GET /fin/marketdata/{symbol}/prices/latest
	r.Path(finMarketDataPath + "/{symbol}/prices/latest").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.LatestPrice(symbol).ServeHTTP(w, r)
	})

	// PUT /fin/marketdata/{symbol}/prices/{date}
	r.Path(finMarketDataPath + "/{symbol}/prices/{date}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditPrice(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/prices/{date}
	r.Path(finMarketDataPath + "/{symbol}/prices/{date}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeletePrice(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// ==========================================================================
	// EPS (earnings per share) — mirrors price routes above
	// ==========================================================================

	// GET /fin/marketdata/{symbol}/eps?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(finMarketDataPath + "/{symbol}/eps").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.ListEPS(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/eps  (single point)
	r.Path(finMarketDataPath + "/{symbol}/eps").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreateEPS(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/eps/bulk
	r.Path(finMarketDataPath + "/{symbol}/eps/bulk").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreateEPSBulk(symbol).ServeHTTP(w, r)
	})

	// GET /fin/marketdata/{symbol}/eps/latest (must be before /eps/{date})
	r.Path(finMarketDataPath + "/{symbol}/eps/latest").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.LatestEPS(symbol).ServeHTTP(w, r)
	})

	// PUT /fin/marketdata/{symbol}/eps/{date}
	r.Path(finMarketDataPath + "/{symbol}/eps/{date}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditEPS(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/eps/{date}
	r.Path(finMarketDataPath + "/{symbol}/eps/{date}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeleteEPS(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// ==========================================================================
	// Currency exchange (FX) rates — main currency + secondary currencies from settings
	// ==========================================================================

	// GET /fin/fx/pairs (list configured pairs, e.g. CHF/USD, CHF/EUR)
	r.Path(finFXPath + "/pairs").Methods(http.MethodGet).Handler(mktHndlr.ListFXPairs())

	// GET /fin/fx/{main}/{secondary}/rates/latest (must be before /rates to avoid "latest" as segment)
	r.Path(finFXPath + "/{main}/{secondary}/rates/latest").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.LatestFXRate(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// POST /fin/fx/{main}/{secondary}/rates/bulk
	r.Path(finFXPath + "/{main}/{secondary}/rates/bulk").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.CreateFXRatesBulk(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// GET /fin/fx/{main}/{secondary}/rates?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(finFXPath + "/{main}/{secondary}/rates").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.ListFXRates(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// POST /fin/fx/{main}/{secondary}/rates (single rate)
	r.Path(finFXPath + "/{main}/{secondary}/rates").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.CreateFXRate(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// PUT /fin/fx/{main}/{secondary}/rates/{date}
	r.Path(finFXPath + "/{main}/{secondary}/rates/{date}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditFXRate(v["main"], v["secondary"], v["date"]).ServeHTTP(w, r)
	})
	// DELETE /fin/fx/{main}/{secondary}/rates/{date}
	r.Path(finFXPath + "/{main}/{secondary}/rates/{date}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeleteFXRate(v["main"], v["secondary"], v["date"]).ServeHTTP(w, r)
	})
}

const (
	tasksPath           = "/tasks"
	tasksExecutionsPath = "/tasks/executions"
)

func (h *MainAppHandler) tasksAPI(r *mux.Router) {
	if h.taskRunner == nil {
		r.PathPrefix(tasksPath).HandlerFunc(StatusErr(http.StatusServiceUnavailable))
		return
	}
	th := taskHandler.Handler{
		Runner:         h.taskRunner,
		ScheduleStore:  h.scheduleStore,
		Scheduler:      h.scheduler,
		TaskLogGetter:  h.taskLogGetter,
		ProductionMode: h.productionMode,
	}
	r.Path(tasksPath).Methods(http.MethodGet).Handler(th.ListTasks())
	r.Path(tasksExecutionsPath).Methods(http.MethodGet).Handler(th.ListExecutions())
	r.Path(tasksPath + "/executions/{id}/logs").Methods(http.MethodGet).Handler(th.GetExecutionLog())
	r.Path(tasksPath + "/executions/{id}/cancel").Methods(http.MethodPost).Handler(th.CancelExecution())
	r.Path(tasksPath + "/{name}/trigger").Methods(http.MethodPost).Handler(th.TriggerTask())
	r.Path(tasksPath + "/{name}").Methods(http.MethodGet).Handler(th.GetTask())
	r.Path(tasksPath + "/{name}").Methods(http.MethodPut).Handler(th.UpsertTask())
	r.Path(tasksPath + "/{name}").Methods(http.MethodPatch).Handler(th.PatchTask())
	r.Path(tasksPath + "/{name}").Methods(http.MethodDelete).Handler(th.DeleteTaskSchedule())
}

const (
	importProfilePath              = "/import/profiles"
	importCategoryRuleGroupPath    = "/import/category-rule-groups"
	importParsePath                = "/import/parse"
	importSubmitPath               = "/import/submit"
	importPreviewPath              = "/import/preview"
	importCategoryRulesPreviewPath = "/import/category-rules-preview"
	importCategoryRulesSubmitPath  = "/import/category-rules-submit"
)

func (h *MainAppHandler) csvImportAPI(r *mux.Router) {
	profileHndlr := csvimportHandler.ProfileHandler{Store: h.csvImportStore}
	ruleGroupHndlr := csvimportHandler.CategoryRuleGroupHandler{Store: h.csvImportStore}
	importHndlr := csvimportHandler.ImportHandler{CsvStore: h.csvImportStore, FinStore: h.finStore}

	registerCrudRoutes(r, importProfilePath, crudHandlers{
		list:   profileHndlr.ListProfiles,
		create: profileHndlr.CreateProfile,
		update: profileHndlr.UpdateProfile,
		delete: profileHndlr.DeleteProfile,
	})

	registerCrudRoutes(r, importCategoryRuleGroupPath, crudHandlers{
		list:   ruleGroupHndlr.ListCategoryRuleGroups,
		create: ruleGroupHndlr.CreateCategoryRuleGroup,
		update: ruleGroupHndlr.UpdateCategoryRuleGroup,
		delete: ruleGroupHndlr.DeleteCategoryRuleGroup,
	})

	h.csvImportRulePatternRoutes(r, ruleGroupHndlr)
	h.csvImportParseRoutes(r, importHndlr)
	h.csvImportReapplyRoutes(r, importHndlr)
}

type crudHandlers struct {
	list   func() http.Handler
	create func() http.Handler
	update func(uint) http.Handler
	delete func(uint) http.Handler
}

func registerCrudRoutes(r *mux.Router, basePath string, h crudHandlers) {
	r.Path(basePath).Methods(http.MethodGet).Handler(h.list())

	r.Path(basePath).Methods(http.MethodPost).Handler(h.create())

	r.Path(basePath + "/{id}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		h.update(itemID).ServeHTTP(w, r)
	})

	r.Path(basePath + "/{id}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		h.delete(itemID).ServeHTTP(w, r)
	})
}

func (h *MainAppHandler) csvImportRulePatternRoutes(r *mux.Router, ruleGroupHndlr csvimportHandler.CategoryRuleGroupHandler) {
	r.Path(importCategoryRuleGroupPath + "/{groupId}/patterns").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupID, httpErr := getVarID(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.CreateCategoryRulePattern(groupID).ServeHTTP(w, r)
	})

	r.Path(importCategoryRuleGroupPath + "/{groupId}/patterns/{id}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupID, httpErr := getVarID(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		patternID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.UpdateCategoryRulePattern(groupID, patternID).ServeHTTP(w, r)
	})

	r.Path(importCategoryRuleGroupPath + "/{groupId}/patterns/{id}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupID, httpErr := getVarID(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		patternID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.DeleteCategoryRulePattern(groupID, patternID).ServeHTTP(w, r)
	})
}

func (h *MainAppHandler) csvImportParseRoutes(r *mux.Router, importHndlr csvimportHandler.ImportHandler) {
	r.Path(importParsePath).Methods(http.MethodPost).Handler(importHndlr.ParseCSV())

	r.Path(importSubmitPath).Methods(http.MethodPost).Handler(importHndlr.SubmitImport())

	r.Path(importPreviewPath).Methods(http.MethodPost).Handler(importHndlr.PreviewCSV())
}

func (h *MainAppHandler) csvImportReapplyRoutes(r *mux.Router, importHndlr csvimportHandler.ImportHandler) {
	r.Path(importCategoryRulesPreviewPath).Methods(http.MethodPost).Handler(importHndlr.CategoryRulesPreview())

	r.Path(importCategoryRulesSubmitPath).Methods(http.MethodPost).Handler(importHndlr.CategoryRulesSubmit())
}

const (
	backupPath  = "/backup"
	restorePath = "/restore"
)

func (h *MainAppHandler) backupAPI(r *mux.Router) {
	backupHndl := backup.Handler{
		Destination:    h.backupDestination,
		DB:             h.db,
		Store:          h.finStore,
		MdStore:        h.marketStore,
		CsvStore:       h.csvImportStore,
		FileStore:      h.attachmentStore,
		ToolsDataStore: h.toolsDataStore,
		ScheduleStore:  h.scheduleStore,
		PaperStore:     h.paperTrading,
		Logger:         h.logger,
	}
	r.Path(backupPath).Methods(http.MethodGet).Handler(backupHndl.List())
	r.Path(backupPath + "/{id}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemID, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemID == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.Delete(itemID).ServeHTTP(w, r)
	})

	r.Path(backupPath + "/{id}").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemID, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemID == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.Download(itemID).ServeHTTP(w, r)
	})
	// Restore from uploaded file
	r.Path(restorePath).Methods(http.MethodPost).Handler(backupHndl.RestoreUpload())

	// Restore from existing backup id
	r.Path(restorePath + "/{id}").Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemID, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemID == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.RestoreFromExisting(itemID).ServeHTTP(w, r)
	})
}

// byID serves the handler for the ID in the path, or the error of getID.
func byID(handler func(id uint) http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		handler(itemID).ServeHTTP(w, r)
	}
}

// Extract the id from the request url. based on gorilla url path vars.
func getID(r *http.Request) (uint, *httpError) {
	vars := mux.Vars(r)
	tagID, ok := vars["id"]
	if !ok {
		return 0, &httpError{
			Error: "could not extract tag id from request context",
			Code:  http.StatusInternalServerError,
		}
	}
	if tagID == "" {
		return 0, &httpError{
			Error: "no tag id provided",
			Code:  http.StatusBadRequest,
		}
	}

	u64, err := strconv.ParseUint(tagID, 10, 64)
	if err != nil {
		return 0, &httpError{
			Error: "unable to convert id to number",
			Code:  http.StatusBadRequest,
		}
	}
	return uint(u64), nil
}

func getVarID(r *http.Request, name string) (uint, *httpError) {
	vars := mux.Vars(r)
	val, ok := vars[name]
	if !ok {
		return 0, &httpError{
			Error: fmt.Sprintf("could not extract %s from request context", name),
			Code:  http.StatusInternalServerError,
		}
	}
	if val == "" {
		return 0, &httpError{
			Error: fmt.Sprintf("no %s provided", name),
			Code:  http.StatusBadRequest,
		}
	}
	u64, err := strconv.ParseUint(val, 10, 64)
	if err != nil {
		return 0, &httpError{
			Error: fmt.Sprintf("unable to convert %s to number", name),
			Code:  http.StatusBadRequest,
		}
	}
	return uint(u64), nil
}

type httpError struct {
	Error string
	Code  int
}

const toolsDataPath = "/tools/{toolType:[a-z0-9-]+}/cases"

const taxSimulatorToolType = "tax-simulator"

const pensionSimulatorToolType = "pension-simulator"

// toolsGate refuses a request for a tool type whose simulator flag is off: the tax
// simulator follows TaxSimulator, the pension simulator follows PensionSimulator, every
// other tool type follows FinancialSimulator.
func (h *MainAppHandler) toolsGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mux.Vars(r)["toolType"] {
		case taxSimulatorToolType:
			if !h.appSettings.TaxSimulator {
				StatusErrText(http.StatusForbidden, "tax simulator is disabled")(w, r)
				return
			}
		case pensionSimulatorToolType:
			if !h.appSettings.PensionSimulator {
				StatusErrText(http.StatusForbidden, "pension simulator is disabled")(w, r)
				return
			}
		default:
			if !h.appSettings.FinancialSimulator {
				StatusErrText(http.StatusForbidden, "financial simulator is disabled")(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (h *MainAppHandler) toolsDataAPI(api *mux.Router) {
	anyTool := h.appSettings.FinancialSimulator || h.appSettings.TaxSimulator || h.appSettings.PensionSimulator
	if h.toolsDataStore == nil || !anyTool {
		toolsDisabled := StatusErrText(http.StatusForbidden, "financial simulator is disabled")
		api.PathPrefix("/tools/").HandlerFunc(toolsDisabled)
		return
	}
	// every route below shares the gate of its tool type
	r := api.NewRoute().Subrouter()
	r.Use(h.toolsGate)
	tdHandler := toolsDataHandler.Handler{Store: h.toolsDataStore, FileStore: h.attachmentStore}

	r.Path(toolsDataPath).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		tdHandler.ListCases(toolType).ServeHTTP(w, r)
	})

	r.Path(toolsDataPath + "/{id}").Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.GetCase(toolType, itemID).ServeHTTP(w, r)
	})

	r.Path(toolsDataPath).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		tdHandler.CreateCase(toolType).ServeHTTP(w, r)
	})

	r.Path(toolsDataPath + "/{id}").Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.UpdateCase(toolType, itemID).ServeHTTP(w, r)
	})

	r.Path(toolsDataPath + "/{id}").Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.DeleteCase(toolType, itemID).ServeHTTP(w, r)
	})

	// Attachment routes
	attPath := toolsDataPath + "/{id}/attachment"

	r.Path(attPath).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.UploadAttachment(toolType, itemID).ServeHTTP(w, r)
	})

	r.Path(attPath).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.GetAttachment(toolType, itemID).ServeHTTP(w, r)
	})

	r.Path(attPath).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemID, httpErr := getID(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.DeleteAttachment(toolType, itemID).ServeHTTP(w, r)
	})
}

func attachPortfolioRoutes(r *mux.Router, finHndlr finHandler.Handler) {
	r.Path(finPortfolio + "/positions").Methods(http.MethodGet).Handler(finHndlr.ListPositions())

	r.Path(finPortfolio + "/positions/{accountId}/{instrumentId}").Methods(http.MethodGet).Handler(finHndlr.GetPositionDetail())

	r.Path(finPortfolio + "/lots").Methods(http.MethodGet).Handler(finHndlr.ListLots())

	r.Path(finPortfolio + "/trades").Methods(http.MethodGet).Handler(finHndlr.ListPortfolioTrades())

	r.Path(finPortfolio + "/returns").Methods(http.MethodGet).Handler(finHndlr.ListInstrumentReturns())
}

const paperTradingPath = "/paper-trading"

func (h *MainAppHandler) paperTradingAPI(api *mux.Router) {
	r := api.PathPrefix(paperTradingPath).Subrouter()
	if h.paperTrading == nil || !h.appSettings.PaperTrading {
		r.PathPrefix("/").HandlerFunc(StatusErrText(http.StatusForbidden, "paper trading is disabled"))
		return
	}
	handler := paperTradingHandler.Handler{Store: h.paperTrading, MainCurrency: h.appSettings.MainCurrency, Logger: h.logger}
	handler.Register(r)
}
