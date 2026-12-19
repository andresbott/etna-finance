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
	statsHandler "github.com/andresbott/etna/app/router/handlers/stats"
	taskHandler "github.com/andresbott/etna/app/router/handlers/tasks"
	toolsDataHandler "github.com/andresbott/etna/app/router/handlers/toolsdata"
)

// attachApiV0 attaches every API route behind the one guard. A route needs no check of its
// own, and the fallback keeps unknown paths and methods behind the guard too.
func (h *MainAppHandler) attachApiV0(r *mux.Router) error {
	r.Use(h.authGuard)

	// attach api paths to api/v0
	r.Path("/me").Methods(http.MethodGet).Handler(handlrs.MeHandler())
	h.settingsApi(r)
	h.statsApi(r)
	h.accountingAPI(r)
	h.marketDataAPI(r)
	h.backupApi(r)
	h.tasksApi(r)
	if h.csvImportStore != nil {
		h.csvImportAPI(r)
	}
	h.toolsDataAPI(r)

	// send a 400 error on everything else on the API
	r.PathPrefix("").HandlerFunc(StatusErrText(http.StatusBadRequest, "wrong api call"))

	return nil
}

const settingsPath = "/settings"

func (h *MainAppHandler) settingsApi(r *mux.Router) {
	getSymbols := func() ([]string, error) { return h.marketStore.ListPriceSymbols(context.Background()) }
	r.Path(settingsPath).Methods(http.MethodGet).Handler(handlrs.SettingsHandlerWithMarketData(h.appSettings, getSymbols))
}

const statsPath = "/stats"

func (h *MainAppHandler) statsApi(r *mux.Router) {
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
// I haven't put too much thought into it for now and I will change it in the future
func (h *MainAppHandler) accountingAPI(r *mux.Router) {
	finHndlr := finHandler.Handler{Store: h.finStore, InstrumentStore: h.marketStore, FileStore: h.attachmentStore, Reference: h.referenceClient}

	// ==========================================================================
	// Account Providers
	// ==========================================================================

	r.Path(finProviderPath).Methods(http.MethodGet).Handler(finHndlr.ListAccountProviders())

	r.Path(finProviderPath).Methods(http.MethodPost).Handler(finHndlr.CreateAccountProvider())

	r.Path(fmt.Sprintf("%s/{id}", finProviderPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.UpdateAccountProvider(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", finProviderPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.DeleteAccountProvider(itemId).ServeHTTP(w, r)
	})
	// ==========================================================================
	// Accounts
	// ==========================================================================

	r.Path(finAccountPath).Methods(http.MethodPost).Handler(finHndlr.CreateAccount())

	r.Path(fmt.Sprintf("%s/{id}", finAccountPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.UpdateAccount(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", finAccountPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.DeleteAccount(itemId).ServeHTTP(w, r)
	})
	// ==========================================================================
	// Entry Category
	// ==========================================================================

	catHandler := finHandler.CategoryHandler{Store: h.finStore}

	// list income categories
	r.Path(finCategoryIncome).Methods(http.MethodGet).Handler(catHandler.ListIncome(0))

	// create income categories
	r.Path(finCategoryIncome).Methods(http.MethodPost).Handler(catHandler.CreateIncome())

	// Update income categories
	r.Path(fmt.Sprintf("%s/{id}", finCategoryIncome)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		catHandler.UpdateIncome(itemId).ServeHTTP(w, r)
	})
	// TODO Move exposed as API yet

	// delete income category
	r.Path(fmt.Sprintf("%s/{id}", finCategoryIncome)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		catHandler.DeleteIncome(itemId).ServeHTTP(w, r)
	})

	// list expense categories
	r.Path(finCategoryExpense).Methods(http.MethodGet).Handler(catHandler.ListExpense(0))

	// create expense categories
	r.Path(finCategoryExpense).Methods(http.MethodPost).Handler(catHandler.CreateExpense())

	// Update expense categories
	r.Path(fmt.Sprintf("%s/{id}", finCategoryExpense)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		catHandler.UpdateExpense(itemId).ServeHTTP(w, r)
	})
	// TODO Move exposed as API yet

	// delete expense category
	r.Path(fmt.Sprintf("%s/{id}", finCategoryExpense)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		catHandler.DeleteExpense(itemId).ServeHTTP(w, r)
	})

	// ==========================================================================
	// Entries
	// ==========================================================================

	r.Path(finEntries).Methods(http.MethodGet).Handler(finHndlr.ListTx())

	r.Path(fmt.Sprintf("%s/{id}", finEntries)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		finHndlr.GetTx(itemId).ServeHTTP(w, r)
	})

	r.Path(finEntries).Methods(http.MethodPost).Handler(finHndlr.CreateTx())

	r.Path(fmt.Sprintf("%s/{id}", finEntries)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.UpdateTx(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", finEntries)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.DeleteTx(itemId).ServeHTTP(w, r)
	})

	// ==========================================================================
	// Attachments
	// ==========================================================================

	r.Path(fmt.Sprintf("%s/{id}/attachment", finEntries)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.UploadAttachment(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}/attachment", finEntries)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.GetAttachment(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}/attachment", finEntries)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}

		finHndlr.DeleteAttachment(itemId).ServeHTTP(w, r)
	})

	// ==========================================================================
	// Instruments
	// ==========================================================================

	if h.appSettings.InvestmentInstruments {
		r.Path(finInstrumentPath).Methods(http.MethodGet).Handler(finHndlr.ListInstruments())

		r.Path(finInstrumentPath).Methods(http.MethodPost).Handler(finHndlr.CreateInstrument())

		r.Path(fmt.Sprintf("%s/lookup", finInstrumentPath)).Methods(http.MethodGet).Handler(finHndlr.LookupInstrument())

		r.Path(fmt.Sprintf("%s/{id}", finInstrumentPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			itemId, httpErr := getId(r)
			if httpErr != nil {
				http.Error(w, httpErr.Error, httpErr.Code)
				return
			}
			finHndlr.GetInstrument(itemId).ServeHTTP(w, r)
		})

		r.Path(fmt.Sprintf("%s/{id}", finInstrumentPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			itemId, httpErr := getId(r)
			if httpErr != nil {
				http.Error(w, httpErr.Error, httpErr.Code)
				return
			}
			finHndlr.UpdateInstrument(itemId).ServeHTTP(w, r)
		})

		r.Path(fmt.Sprintf("%s/{id}", finInstrumentPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			itemId, httpErr := getId(r)
			if httpErr != nil {
				http.Error(w, httpErr.Error, httpErr.Code)
				return
			}
			finHndlr.DeleteInstrument(itemId).ServeHTTP(w, r)
		})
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

	r.Path(fmt.Sprintf("%s/income-expense", finReport)).Methods(http.MethodGet).Handler(finHndlr.IncomeExpenseReport())

	r.Path(fmt.Sprintf("%s/balance", finReport)).Methods(http.MethodGet).Handler(finHndlr.AccountBalance())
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
	}

	// GET /fin/marketdata/symbols (list symbols with price data; must be before {symbol} routes)
	r.Path(fmt.Sprintf("%s/symbols", finMarketDataPath)).Methods(http.MethodGet).Handler(mktHndlr.ListSymbols())

	// GET /fin/marketdata/{symbol}/prices?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(fmt.Sprintf("%s/{symbol}/prices", finMarketDataPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.ListPrices(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices  (single point)
	r.Path(fmt.Sprintf("%s/{symbol}/prices", finMarketDataPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreatePrice(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/prices/bulk
	r.Path(fmt.Sprintf("%s/{symbol}/prices/bulk", finMarketDataPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreatePricesBulk(symbol).ServeHTTP(w, r)
	})

	// GET /fin/marketdata/{symbol}/prices/latest
	r.Path(fmt.Sprintf("%s/{symbol}/prices/latest", finMarketDataPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.LatestPrice(symbol).ServeHTTP(w, r)
	})

	// PUT /fin/marketdata/{symbol}/prices/{date}
	r.Path(fmt.Sprintf("%s/{symbol}/prices/{date}", finMarketDataPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditPrice(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/prices/{date}
	r.Path(fmt.Sprintf("%s/{symbol}/prices/{date}", finMarketDataPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeletePrice(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// ==========================================================================
	// EPS (earnings per share) — mirrors price routes above
	// ==========================================================================

	// GET /fin/marketdata/{symbol}/eps?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(fmt.Sprintf("%s/{symbol}/eps", finMarketDataPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.ListEPS(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/eps  (single point)
	r.Path(fmt.Sprintf("%s/{symbol}/eps", finMarketDataPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreateEPS(symbol).ServeHTTP(w, r)
	})

	// POST /fin/marketdata/{symbol}/eps/bulk
	r.Path(fmt.Sprintf("%s/{symbol}/eps/bulk", finMarketDataPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.CreateEPSBulk(symbol).ServeHTTP(w, r)
	})

	// GET /fin/marketdata/{symbol}/eps/latest (must be before /eps/{date})
	r.Path(fmt.Sprintf("%s/{symbol}/eps/latest", finMarketDataPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		symbol := mux.Vars(r)["symbol"]
		mktHndlr.LatestEPS(symbol).ServeHTTP(w, r)
	})

	// PUT /fin/marketdata/{symbol}/eps/{date}
	r.Path(fmt.Sprintf("%s/{symbol}/eps/{date}", finMarketDataPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditEPS(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// DELETE /fin/marketdata/{symbol}/eps/{date}
	r.Path(fmt.Sprintf("%s/{symbol}/eps/{date}", finMarketDataPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeleteEPS(v["symbol"], v["date"]).ServeHTTP(w, r)
	})

	// ==========================================================================
	// Currency exchange (FX) rates — main currency + secondary currencies from settings
	// ==========================================================================

	// GET /fin/fx/pairs (list configured pairs, e.g. CHF/USD, CHF/EUR)
	r.Path(fmt.Sprintf("%s/pairs", finFXPath)).Methods(http.MethodGet).Handler(mktHndlr.ListFXPairs())

	// GET /fin/fx/{main}/{secondary}/rates/latest (must be before /rates to avoid "latest" as segment)
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates/latest", finFXPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.LatestFXRate(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// POST /fin/fx/{main}/{secondary}/rates/bulk
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates/bulk", finFXPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.CreateFXRatesBulk(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// GET /fin/fx/{main}/{secondary}/rates?start=YYYY-MM-DD&end=YYYY-MM-DD
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates", finFXPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.ListFXRates(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// POST /fin/fx/{main}/{secondary}/rates (single rate)
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates", finFXPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.CreateFXRate(v["main"], v["secondary"]).ServeHTTP(w, r)
	})
	// PUT /fin/fx/{main}/{secondary}/rates/{date}
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates/{date}", finFXPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.EditFXRate(v["main"], v["secondary"], v["date"]).ServeHTTP(w, r)
	})
	// DELETE /fin/fx/{main}/{secondary}/rates/{date}
	r.Path(fmt.Sprintf("%s/{main}/{secondary}/rates/{date}", finFXPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := mux.Vars(r)
		mktHndlr.DeleteFXRate(v["main"], v["secondary"], v["date"]).ServeHTTP(w, r)
	})
}

const (
	tasksPath           = "/tasks"
	tasksExecutionsPath = "/tasks/executions"
)

func (h *MainAppHandler) tasksApi(r *mux.Router) {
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
	r.Path(fmt.Sprintf("%s/executions/{id}/logs", tasksPath)).Methods(http.MethodGet).Handler(th.GetExecutionLog())
	r.Path(fmt.Sprintf("%s/executions/{id}/cancel", tasksPath)).Methods(http.MethodPost).Handler(th.CancelExecution())
	r.Path(fmt.Sprintf("%s/{name}/trigger", tasksPath)).Methods(http.MethodPost).Handler(th.TriggerTask())
	r.Path(fmt.Sprintf("%s/{name}", tasksPath)).Methods(http.MethodGet).Handler(th.GetTask())
	r.Path(fmt.Sprintf("%s/{name}", tasksPath)).Methods(http.MethodPut).Handler(th.UpsertTask())
	r.Path(fmt.Sprintf("%s/{name}", tasksPath)).Methods(http.MethodPatch).Handler(th.PatchTask())
	r.Path(fmt.Sprintf("%s/{name}", tasksPath)).Methods(http.MethodDelete).Handler(th.DeleteTaskSchedule())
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

	r.Path(fmt.Sprintf("%s/{id}", basePath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		h.update(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", basePath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		h.delete(itemId).ServeHTTP(w, r)
	})
}

func (h *MainAppHandler) csvImportRulePatternRoutes(r *mux.Router, ruleGroupHndlr csvimportHandler.CategoryRuleGroupHandler) {
	r.Path(fmt.Sprintf("%s/{groupId}/patterns", importCategoryRuleGroupPath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupId, httpErr := getVarId(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.CreateCategoryRulePattern(groupId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{groupId}/patterns/{id}", importCategoryRuleGroupPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupId, httpErr := getVarId(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		patternId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.UpdateCategoryRulePattern(groupId, patternId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{groupId}/patterns/{id}", importCategoryRuleGroupPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupId, httpErr := getVarId(r, "groupId")
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		patternId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		ruleGroupHndlr.DeleteCategoryRulePattern(groupId, patternId).ServeHTTP(w, r)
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

func (h *MainAppHandler) backupApi(r *mux.Router) {
	backupHndl := backup.Handler{
		Destination:    h.backupDestination,
		DB:             h.db,
		Store:          h.finStore,
		MdStore:        h.marketStore,
		CsvStore:       h.csvImportStore,
		FileStore:      h.attachmentStore,
		ToolsDataStore: h.toolsDataStore,
		ScheduleStore:  h.scheduleStore,
		Logger:         h.logger,
	}
	r.Path(backupPath).Methods(http.MethodGet).Handler(backupHndl.List())
	r.Path(fmt.Sprintf("%s/{id}", backupPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemId, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemId == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.Delete(itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", backupPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemId, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemId == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.Download(itemId).ServeHTTP(w, r)
	})
	// Restore from uploaded file
	r.Path(restorePath).Methods(http.MethodPost).Handler(backupHndl.RestoreUpload())

	// Restore from existing backup id
	r.Path(fmt.Sprintf("%s/{id}", restorePath)).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := mux.Vars(r)
		itemId, ok := vars["id"]
		if !ok {
			http.Error(w, "could not extract tag id from request context", http.StatusInternalServerError)
			return
		}
		if itemId == "" {
			http.Error(w, "no id provided", http.StatusBadRequest)
			return
		}
		backupHndl.RestoreFromExisting(itemId).ServeHTTP(w, r)
	})
}

// Extract the id from the request url. based on gorilla url path vars
func getId(r *http.Request) (uint, *httpError) {
	vars := mux.Vars(r)
	tagId, ok := vars["id"]
	if !ok {
		return 0, &httpError{
			Error: "could not extract tag id from request context",
			Code:  http.StatusInternalServerError,
		}
	}
	if tagId == "" {
		return 0, &httpError{
			Error: "no tag id provided",
			Code:  http.StatusBadRequest,
		}
	}

	u64, err := strconv.ParseUint(tagId, 10, 64)
	if err != nil {
		return 0, &httpError{
			Error: "unable to convert id to number",
			Code:  http.StatusBadRequest,
		}
	}
	return uint(u64), nil
}

func getVarId(r *http.Request, name string) (uint, *httpError) {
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

func (h *MainAppHandler) toolsDataAPI(r *mux.Router) {
	if h.toolsDataStore == nil || !h.appSettings.FinancialSimulator {
		toolsDisabled := StatusErrText(http.StatusForbidden, "financial simulator is disabled")
		r.PathPrefix("/tools/").HandlerFunc(toolsDisabled)
		return
	}
	tdHandler := toolsDataHandler.Handler{Store: h.toolsDataStore, FileStore: h.attachmentStore}

	r.Path(toolsDataPath).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		tdHandler.ListCases(toolType).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", toolsDataPath)).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.GetCase(toolType, itemId).ServeHTTP(w, r)
	})

	r.Path(toolsDataPath).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		tdHandler.CreateCase(toolType).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", toolsDataPath)).Methods(http.MethodPut).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.UpdateCase(toolType, itemId).ServeHTTP(w, r)
	})

	r.Path(fmt.Sprintf("%s/{id}", toolsDataPath)).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.DeleteCase(toolType, itemId).ServeHTTP(w, r)
	})

	// Attachment routes
	attPath := fmt.Sprintf("%s/{id}/attachment", toolsDataPath)

	r.Path(attPath).Methods(http.MethodPost).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.UploadAttachment(toolType, itemId).ServeHTTP(w, r)
	})

	r.Path(attPath).Methods(http.MethodGet).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.GetAttachment(toolType, itemId).ServeHTTP(w, r)
	})

	r.Path(attPath).Methods(http.MethodDelete).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		toolType := mux.Vars(r)["toolType"]
		itemId, httpErr := getId(r)
		if httpErr != nil {
			http.Error(w, httpErr.Error, httpErr.Code)
			return
		}
		tdHandler.DeleteAttachment(toolType, itemId).ServeHTTP(w, r)
	})
}

func attachPortfolioRoutes(r *mux.Router, finHndlr finHandler.Handler) {
	r.Path(fmt.Sprintf("%s/positions", finPortfolio)).Methods(http.MethodGet).Handler(finHndlr.ListPositions())

	r.Path(fmt.Sprintf("%s/positions/{accountId}/{instrumentId}", finPortfolio)).Methods(http.MethodGet).Handler(finHndlr.GetPositionDetail())

	r.Path(fmt.Sprintf("%s/lots", finPortfolio)).Methods(http.MethodGet).Handler(finHndlr.ListLots())

	r.Path(fmt.Sprintf("%s/trades", finPortfolio)).Methods(http.MethodGet).Handler(finHndlr.ListPortfolioTrades())

	r.Path(fmt.Sprintf("%s/returns", finPortfolio)).Methods(http.MethodGet).Handler(finHndlr.ListInstrumentReturns())
}
