import { createRouter, createWebHistory } from 'vue-router'
import { useUserStore } from '@/store/userStore'
import { useSettingsStore } from '@/store/settingsStore'

const router = createRouter({
    // history: createWebHistory(),
    history: createWebHistory('/'),
    routes: [
        {
            path: '/', // Root path
            redirect: '/reports/overview' // Redirect to overview
        },
        {
            path: '/start',
            redirect: '/reports/overview' // Redirect old start to new overview
        },
        {
            path: '/reports/overview',
            name: 'reports-overview',
            component: () => import('@/views/reports/DashboardView.vue')
        },
        {
            path: '/accounts',
            redirect: { name: 'nav-accounts' }
        },
        {
            path: '/nav/accounts',
            name: 'nav-accounts',
            component: () => import('@/views/nav/AccountBrowserView.vue')
        },
        {
            path: '/entries',
            name: 'entries',
            component: () => import('@/views/entries/EntriesView.vue')
        },
        {
            path: '/entries/:id',
            name: 'entries-by-account',
            component: () => import('@/views/entries/AccountEntriesView.vue')
        },
        {
            path: '/reports/income-expense',
            name: 'reports-income-expense',
            component: () => import('@/views/reports/IncomeExpenseView.vue')
        },
        {
            path: '/reports/investment',
            name: 'reports-investment',
            meta: {
                requiresInstruments: true
            },
            component: () => import('@/views/reports/InvestmentReportView.vue')
        },
        {
            path: '/reports',
            redirect: '/reports/income-expense' // Redirect old reports to new route
        },
        // The redirect keeps the tab of the old address
        ...['/categories', '/categories/:tab(expense|income)', '/categories/rules'].map((path) => ({
            path,
            redirect: { name: 'settings-categories' }
        })),
        {
            path: '/instruments',
            redirect: { name: 'stock-market' }
        },
        {
            path: '/securities',
            redirect: { name: 'stock-market' }
        },
        {
            path: '/backup-restore',
            redirect: { name: 'settings-backup-restore' }
        },
        {
            path: '/financial-simulator',
            name: 'financial-simulator',
            meta: {
                requiresTools: true
            },
            component: () => import('@/views/tools/FinancialSimulatorView.vue')
        },
        {
            path: '/tools',
            redirect: '/financial-simulator'
        },
        {
            path: '/financial-simulator/:toolType/:id',
            name: 'simulation-editor',
            meta: {
                requiresTools: true
            },
            component: () => import('@/views/tools/SimulationEditorView.vue')
        },
        {
            path: '/tax-simulator',
            name: 'tax-simulator',
            meta: {
                requiresTaxSimulator: true
            },
            component: () => import('@/views/tools/tax/TaxSimulatorView.vue')
        },
        {
            path: '/tax-simulator/new',
            name: 'tax-simulator-new',
            meta: {
                requiresTaxSimulator: true
            },
            component: () => import('@/views/tools/tax/TaxEntryEditorView.vue')
        },
        {
            path: '/tax-simulator/:id',
            name: 'tax-simulator-entry',
            meta: {
                requiresTaxSimulator: true
            },
            component: () => import('@/views/tools/tax/TaxEntryEditorView.vue')
        },
        {
            path: '/paper-trading',
            name: 'paper-trading',
            meta: {
                requiresPaperTrading: true
            },
            component: () => import('@/views/tools/paper/PaperTradingView.vue')
        },
        {
            path: '/paper-trading/:id',
            name: 'paper-trading-scenario',
            meta: {
                requiresPaperTrading: true
            },
            component: () => import('@/views/tools/paper/PaperScenarioView.vue')
        },
        {
            path: '/pension-simulator',
            name: 'pension-simulator',
            meta: {
                requiresPensionSimulator: true
            },
            component: () => import('@/views/tools/pension/PensionSimulatorListView.vue')
        },
        {
            path: '/pension-simulator/:id',
            name: 'pension-simulator-scenario',
            meta: {
                requiresPensionSimulator: true
            },
            props: (route) => ({ caseId: Number(route.params.id) }),
            component: () => import('@/views/tools/pension/PensionSimulatorView.vue')
        },
        {
            path: '/mortgage-simulator',
            name: 'mortgage-simulator',
            meta: {
                requiresMortgageSimulator: true
            },
            component: () => import('@/views/tools/mortgage/MortgageSimulatorListView.vue')
        },
        {
            path: '/mortgage-simulator/:id',
            name: 'mortgage-simulator-scenario',
            meta: {
                requiresMortgageSimulator: true
            },
            props: (route) => ({ caseId: Number(route.params.id) }),
            component: () => import('@/views/tools/mortgage/MortgageSimulatorView.vue')
        },
        {
            path: '/tasks',
            redirect: { name: 'settings-tasks' }
        },
        {
            path: '/tasks/:id',
            redirect: { name: 'settings-tasks' }
        },
        {
            path: '/market-data/currency-exchange',
            name: 'currency-exchange',
            component: () => import('@/views/marketdata/CurrencyExchangeView.vue')
        },
        {
            path: '/market-data/currency-exchange/:currency',
            redirect: (to) => ({
                path: `/market-data/currency-exchange/${to.params.currency}/overview`
            })
        },
        {
            path: '/market-data/currency-exchange/:currency/:tab',
            name: 'currency-detail',
            component: () => import('@/views/marketdata/CurrencyDetailView.vue'),
            beforeEnter: (to) => {
                const validTabs = ['overview', 'raw-data']
                if (to.params.tab && !validTabs.includes(to.params.tab as string)) {
                    return { path: `/market-data/currency-exchange/${to.params.currency}/overview` }
                }
                return true
            }
        },
        {
            path: '/market-data/stock-market',
            name: 'stock-market',
            meta: {
                requiresInstruments: true
            },
            component: () => import('@/views/marketdata/StockMarketView.vue')
        },
        {
            path: '/market-data/stock-market/compare',
            name: 'stock-compare',
            meta: {
                requiresInstruments: true
            },
            component: () => import('@/views/marketdata/StockCompareView.vue')
        },
        {
            path: '/market-data/stock-market/:id',
            redirect: (to) => ({ path: `/market-data/stock-market/${to.params.id}/overview` })
        },
        {
            path: '/market-data/stock-market/:id/:tab',
            name: 'stock-detail',
            meta: {
                requiresInstruments: true
            },
            component: () => import('@/views/marketdata/StockDetailView.vue'),
            beforeEnter: (to) => {
                const validTabs = ['overview', 'chart', 'raw-data', 'eps']
                if (to.params.tab && !validTabs.includes(to.params.tab as string)) {
                    return { path: `/market-data/stock-market/${to.params.id}/overview` }
                }
                return true
            }
        },
        {
            path: '/docs',
            component: () => import('@/views/docs/DocsView.vue'),
            children: [
                { path: '', name: 'docs', redirect: { name: 'docs-overview' } },
                {
                    path: 'overview',
                    name: 'docs-overview',
                    component: () => import('@/views/docs/DocsOverviewView.vue')
                },
                {
                    path: 'getting-started/configuration',
                    name: 'docs-configuration',
                    component: () => import('@/views/docs/getting-started/ConfigurationView.vue')
                },
                {
                    path: 'guides/handling-rsus',
                    name: 'docs-handling-rsus',
                    component: () => import('@/views/docs/guides/HandlingRsusView.vue')
                },
                {
                    path: 'guides/handling-espp',
                    name: 'docs-handling-espp',
                    component: () => import('@/views/docs/guides/HandlingEsppView.vue')
                },
                {
                    path: 'guides/paper-trading',
                    name: 'docs-paper-trading',
                    component: () => import('@/views/docs/guides/PaperTradingView.vue')
                },
                {
                    path: 'concepts/accounts',
                    name: 'docs-concepts-accounts',
                    component: () => import('@/views/docs/concepts/AccountsView.vue')
                },
                {
                    path: 'concepts/categories',
                    name: 'docs-concepts-categories',
                    component: () => import('@/views/docs/concepts/CategoriesView.vue')
                },
                {
                    path: 'concepts/category-rules',
                    name: 'docs-concepts-category-rules',
                    component: () => import('@/views/docs/concepts/CategoryRulesView.vue')
                },
                {
                    path: 'concepts/csv-import-profiles',
                    name: 'docs-concepts-csv-import-profiles',
                    component: () => import('@/views/docs/concepts/CsvImportProfilesView.vue')
                }
            ]
        },
        {
            path: '/settings',
            component: () => import('@/views/settings/SettingsView.vue'),
            children: [
                { path: '', name: 'settings', redirect: { name: 'settings-configuration' } },
                {
                    path: 'configuration',
                    name: 'settings-configuration',
                    component: () => import('@/views/settings/ConfigurationView.vue')
                },
                {
                    path: 'categories/:tab?', // expense (also without a tab) or income
                    name: 'settings-categories',
                    component: () => import('@/views/settings/SettingsCategoriesView.vue')
                },
                {
                    path: 'category-rules',
                    redirect: { name: 'settings-categories' } // The categories hold their rules now
                },
                {
                    path: 'backup-restore',
                    name: 'settings-backup-restore',
                    component: () => import('@/views/backup/BackupRestoreView.vue')
                },
                {
                    path: 'tasks',
                    name: 'settings-tasks',
                    component: () => import('@/views/tasks/TasksView.vue')
                },
                {
                    path: 'about',
                    name: 'settings-about',
                    component: () => import('@/views/settings/AboutView.vue')
                }
            ]
        },
        {
            path: '/login',
            redirect: '/' // The login page is gone; old open tabs still go here
        },
        {
            path: '/import/:accountId',
            name: 'csv-import',
            component: () => import('@/views/csvimport/ImportView.vue')
        },
        {
            path: '/setup/reapply-rules',
            redirect: { name: 'reapply-rules' }
        },
        {
            path: '/settings/reapply-rules',
            name: 'reapply-rules',
            component: () => import('@/views/csvimport/ReapplyRulesView.vue')
        },
        {
            path: '/:pathMatch(.*)*',
            name: 'NotFound',
            component: () => import('@/views/NotFoundView.vue')
        }

        // { path: "*", component: {        template: '<p>Page Not Found</p>'      }
    ]
})

// Loads the identity and the settings before the first page, and keeps the user away from
// the pages of features that the settings disable.
router.beforeEach(async (to) => {
    const user = useUserStore()
    const settings = useSettingsStore()

    await user.load()
    if (user.status !== 'ready') {
        return false // App.vue shows no page, so the address stays for the reload
    }

    const needsInstruments = to.matched.some((record) => record.meta.requiresInstruments)
    const needsTools = to.matched.some((record) => record.meta.requiresTools)
    const needsTaxSimulator = to.matched.some((record) => record.meta.requiresTaxSimulator)
    const needsPaperTrading = to.matched.some((record) => record.meta.requiresPaperTrading)
    const needsPensionSimulator = to.matched.some((record) => record.meta.requiresPensionSimulator)
    const needsMortgageSimulator = to.matched.some(
        (record) => record.meta.requiresMortgageSimulator
    )

    if (!settings.isLoaded) {
        const loading = settings.fetchSettings()
        // Only the pages that depend on a feature flag wait for the settings.
        if (
            needsInstruments ||
            needsTools ||
            needsTaxSimulator ||
            needsPaperTrading ||
            needsPensionSimulator ||
            needsMortgageSimulator
        ) {
            await loading
        }
    }

    if (
        (needsInstruments && !settings.investmentInstruments) ||
        (needsTools && !settings.financialSimulator) ||
        (needsTaxSimulator && !settings.taxSimulator) ||
        (needsPaperTrading && !settings.paperTrading) ||
        (needsPensionSimulator && !settings.pensionSimulator) ||
        (needsMortgageSimulator && !settings.mortgageSimulator)
    ) {
        return { name: 'reports-overview' }
    }
    return true
})

export default router
