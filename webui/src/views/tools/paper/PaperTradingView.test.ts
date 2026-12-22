import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Tooltip from 'primevue/tooltip'
import Dialog from 'primevue/dialog'
import * as api from '@/lib/api/PaperTrading'
import PaperTradingView from './PaperTradingView.vue'
import CopyScenarioDialog from './CopyScenarioDialog.vue'
import { refused, scenario, summary } from './testData'

const push = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))
// The charts draw on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))
vi.mock('@/lib/api/PaperTrading')
vi.mock('@/lib/api/Instrument', () => ({ getInstruments: vi.fn().mockResolvedValue([]) }))

enableAutoUnmount(afterEach)

async function mountView() {
    const w = mount(PaperTradingView, {
        attachTo: document.body,
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                [
                    VueQueryPlugin,
                    {
                        queryClient: new QueryClient({
                            defaultOptions: { queries: { retry: false } }
                        })
                    }
                ]
            ],
            directives: { tooltip: Tooltip },
            stubs: { ResponsiveHorizontal: { template: '<div><slot /></div>' }, RouterLink: true }
        }
    })
    await flushPromises()
    return w
}

const openDialog = (w: VueWrapper) => w.findAllComponents(Dialog).find((d) => d.props('visible'))!
const button = (label: string) =>
    [...document.querySelectorAll<HTMLElement>('button')].find(
        (b) => b.textContent?.trim() === label || b.getAttribute('aria-label') === label
    )!

describe('PaperTradingView', () => {
    afterEach(() => vi.unstubAllGlobals())
    beforeEach(() => {
        vi.clearAllMocks()
        vi.stubGlobal('matchMedia', () => ({
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
        vi.mocked(api.listScenarios).mockResolvedValue([summary()])
        vi.mocked(api.getScenarioChart).mockResolvedValue([])
    })

    const cells = (w: VueWrapper, row = 0) =>
        w
            .findAll('tbody tr')
            [row].findAll('td')
            .map((c) => c.text())

    it('shows a row with the totals of a scenario, and the note about dividends', async () => {
        const w = await mountView()
        expect(cells(w).slice(1, 5)).toEqual([
            '30,000.00 CHF',
            '38,400.00 CHF',
            '+8,400.00 CHF',
            '+9.8%'
        ])
        expect(w.text()).toContain('Dividends are not counted.')
    })

    it('shows dashes and the problem of a scenario without totals', async () => {
        const problem = {
            code: 'no_price' as const,
            instrumentId: 1,
            symbol: 'VWRL',
            currency: 'USD',
            date: null
        }
        vi.mocked(api.listScenarios).mockResolvedValue([
            summary({ totals: null, problems: [problem] })
        ])
        const w = await mountView()
        expect(cells(w).slice(1, 5)).toEqual(['—', '—', '—', '—'])
        expect(cells(w)[0]).toContain('No stored price for VWRL')
    })

    it('shows a dash for a scenario without an annualized return', async () => {
        vi.mocked(api.listScenarios).mockResolvedValue([
            summary({ totals: { ...summary().totals!, annualized: null } })
        ])
        expect(cells(await mountView())[4]).toBe('—')
    })

    it('shows that the scenarios did not load', async () => {
        vi.mocked(api.listScenarios).mockRejectedValue(refused(500, 'database is gone'))
        const w = await mountView()
        expect(w.text()).toContain('database is gone')
        expect(w.text()).not.toContain('No scenarios yet')
    })

    it('asks before it deletes', async () => {
        vi.mocked(api.deleteScenario).mockResolvedValue()
        const w = await mountView()
        button('Delete').click()
        await flushPromises()
        expect(api.deleteScenario).not.toHaveBeenCalled()
        expect(openDialog(w).props('header')).toBe('Delete scenario')

        button('Ok').click()
        await flushPromises()
        expect(vi.mocked(api.deleteScenario).mock.calls[0][0]).toBe(1)
        expect(api.listScenarios).toHaveBeenCalledTimes(2)
    })

    it('opens a new scenario, and keeps the dialog open when the server refuses it', async () => {
        vi.mocked(api.createScenario)
            .mockRejectedValueOnce(refused(400, 'the name "A" is already in use'))
            .mockResolvedValueOnce(scenario({ id: 7 }))
        await mountView()
        button('New scenario').click()
        await flushPromises()
        const name = document.querySelector<HTMLInputElement>('#scenario-name')!
        name.value = ' A '
        name.dispatchEvent(new Event('input'))
        await flushPromises()
        button('Create').click()
        await flushPromises()
        expect(document.body.textContent).toContain('the name "A" is already in use')
        expect(push).not.toHaveBeenCalled()

        button('Create').click()
        await flushPromises()
        expect(api.createScenario).toHaveBeenLastCalledWith({ name: 'A', description: '' })
        expect(push).toHaveBeenCalledWith({ name: 'paper-trading-scenario', params: { id: 7 } })
    })

    it('draws a gap for a missing point', async () => {
        vi.mocked(api.getScenarioChart).mockResolvedValue([
            {
                scenarioId: 1,
                name: 'World ETF',
                points: [
                    { date: '2023-01-31', returnPct: 1 },
                    { date: '2023-02-28', returnPct: null },
                    { date: '2023-03-31', returnPct: 3 }
                ]
            }
        ])
        const w = await mountView()
        const { series } = w.findComponent({ name: 'VChart' }).props('option')
        expect(series).toHaveLength(1)
        expect(series[0].name).toBe('World ETF')
        expect(series[0].data).toEqual([
            ['2023-01-31', 1],
            ['2023-02-28', null],
            ['2023-03-31', 3]
        ])
        expect(series[0].connectNulls).toBeUndefined()
    })

    it('offers a free name for a copy', async () => {
        vi.mocked(api.getScenario).mockResolvedValue(scenario())
        vi.mocked(api.listScenarios).mockResolvedValue([
            summary(),
            summary({ id: 2, name: 'World ETF (copy)' })
        ])
        const w = await mountView()
        button('Copy').click()
        await flushPromises()
        expect(w.findComponent(CopyScenarioDialog).props('suggestedName')).toBe(
            'World ETF (copy 2)'
        )
    })
})
