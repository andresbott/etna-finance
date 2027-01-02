import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { apiClient } from '@/lib/api/client'

const page = vi.hoisted(() => ({ default: { template: '<div />' } }))
vi.mock('@/views/reports/DashboardView.vue', () => page)
vi.mock('@/views/reports/InvestmentReportView.vue', () => page)
vi.mock('@/views/tools/FinancialSimulatorView.vue', () => page)
vi.mock('@/views/tools/tax/TaxSimulatorView.vue', () => page)
vi.mock('@/views/tools/paper/PaperTradingView.vue', () => page)
vi.mock('@/views/tools/pension/PensionSimulatorListView.vue', () => page)
vi.mock('@/views/tools/pension/PensionSimulatorView.vue', () => page)
vi.mock('@/views/entries/EntriesView.vue', () => page)
vi.mock('@/views/settings/SettingsView.vue', () => page)
vi.mock('@/views/settings/SettingsCategoriesView.vue', () => page)

vi.mock('@/lib/api/client', () => ({ apiClient: { get: vi.fn() } }))
const get = vi.mocked(apiClient.get)

describe('router', () => {
    let me: () => Promise<unknown>
    let settings: () => Promise<unknown>

    beforeEach(() => {
        vi.spyOn(console, 'error').mockImplementation(() => {})
        setActivePinia(createPinia())
        window.history.replaceState(null, '', '/')
        me = async () => ({ data: { subject: 'alice' } })
        settings = async () => ({ data: {} })
        get.mockReset()
        get.mockImplementation((url) => (url === '/me' ? me() : settings()))
    })

    // A page load starts with a new router.
    async function open(path: string) {
        vi.resetModules()
        const { default: router } = await import('./index')
        await router.push(path)
        return router
    }
    const requests = (url: string) => get.mock.calls.filter(([called]) => called === url).length

    it.each(['/', '/login'])('%s goes to the overview', async (path) => {
        const router = await open(path)

        expect(router.currentRoute.value.path).toBe('/reports/overview')
    })

    it.each(['/settings/category-rules', '/categories', '/categories/rules'])(
        '%s goes to the categories in the settings',
        async (path) => {
            const router = await open(path)

            expect(router.currentRoute.value.name).toBe('settings-categories')
        }
    )

    it.each([
        ['/settings/categories', ''],
        ['/settings/categories/expense', 'expense'],
        ['/settings/categories/income', 'income'],
        ['/categories/expense', 'expense'],
        ['/categories/income', 'income']
    ])('%s opens the categories with the tab "%s"', async (path, tab) => {
        const { name, params } = (await open(path)).currentRoute.value

        expect(name).toBe('settings-categories')
        expect(params.tab ?? '').toBe(tab)
    })

    it.each([
        ['/reports/investment', 'investmentInstruments'],
        ['/financial-simulator', 'financialSimulator']
    ])('opens %s only if the settings enable %s', async (path, flag) => {
        settings = async () => ({ data: { [flag]: true } })
        expect((await open(path)).currentRoute.value.path).toBe(path)

        setActivePinia(createPinia())
        settings = async () => ({ data: { [flag]: false } })
        expect((await open(path)).currentRoute.value.path).toBe('/reports/overview')
    })

    it('opens /tax-simulator only if taxSimulator is on, whatever financialSimulator says', async () => {
        settings = async () => ({ data: { taxSimulator: true, financialSimulator: false } })
        expect((await open('/tax-simulator')).currentRoute.value.path).toBe('/tax-simulator')

        setActivePinia(createPinia())
        settings = async () => ({ data: { taxSimulator: false, financialSimulator: true } })
        expect((await open('/tax-simulator')).currentRoute.value.path).toBe('/reports/overview')
    })

    it('opens /paper-trading only if paperTrading is on, whatever financialSimulator says', async () => {
        settings = async () => ({ data: { paperTrading: true, financialSimulator: false } })
        expect((await open('/paper-trading')).currentRoute.value.path).toBe('/paper-trading')

        setActivePinia(createPinia())
        settings = async () => ({ data: { paperTrading: false, financialSimulator: true } })
        expect((await open('/paper-trading')).currentRoute.value.path).toBe('/reports/overview')
        expect((await open('/paper-trading/3')).currentRoute.value.path).toBe('/reports/overview')
    })

    it('opens /pension-simulator only if pensionSimulator is on, whatever the other flags say', async () => {
        settings = async () => ({
            data: { pensionSimulator: true, financialSimulator: false, taxSimulator: false }
        })
        expect((await open('/pension-simulator')).currentRoute.value.path).toBe(
            '/pension-simulator'
        )

        setActivePinia(createPinia())
        settings = async () => ({
            data: { pensionSimulator: false, financialSimulator: true, taxSimulator: true }
        })
        expect((await open('/pension-simulator')).currentRoute.value.path).toBe('/reports/overview')
    })

    it('opens /mortgage-simulator only if mortgageSimulator is on', async () => {
        settings = async () => ({ data: { mortgageSimulator: true, financialSimulator: false } })
        expect((await open('/mortgage-simulator')).currentRoute.value.path).toBe(
            '/mortgage-simulator'
        )

        setActivePinia(createPinia())
        settings = async () => ({ data: { mortgageSimulator: false, financialSimulator: true } })
        expect((await open('/mortgage-simulator/3')).currentRoute.value.path).toBe(
            '/reports/overview'
        )
    })

    it('loads the identity and the settings once', async () => {
        const router = await open('/reports/overview')
        await router.push('/entries')
        await router.push('/reports/overview')

        expect(requests('/me')).toBe(1)
        expect(requests('/settings')).toBe(1)
    })

    it('does not wait for the settings if the page needs no flag', async () => {
        settings = () => new Promise(() => {})

        const router = await open('/entries')

        expect(router.currentRoute.value.path).toBe('/entries')
    })

    it('opens no page and asks for no settings without an identity', async () => {
        me = () => Promise.reject(new Error('Network Error'))

        const router = await open('/entries')

        expect(router.currentRoute.value.matched).toEqual([])
        expect(requests('/settings')).toBe(0)
        // The address stays, so a reload opens the page that the user asked for.
        expect(window.location.pathname).toBe('/')
    })
})
