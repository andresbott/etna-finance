import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { reactive } from 'vue'
import * as api from '@/lib/api/PaperTrading'
import PaperScenarioView from './PaperScenarioView.vue'
import RecurringBuyDialog from './RecurringBuyDialog.vue'
import { instrument, refused, scenario, trade } from './testData'
import { clickButton, mountPaper, pageText } from './testMount'

const route = reactive({ params: { id: '3' } })
vi.mock('vue-router', () => ({ useRoute: () => route }))
vi.mock('@/lib/api/PaperTrading')
vi.mock('@/lib/api/Instrument', () => ({ getInstruments: vi.fn().mockResolvedValue([]) }))

enableAutoUnmount(afterEach)

const open = () => mountPaper(PaperScenarioView)
const activeTab = () =>
    document.querySelector('[role=tab][aria-selected=true]')?.textContent?.trim()

describe('PaperScenarioView', () => {
    afterEach(() => vi.unstubAllGlobals())
    beforeEach(() => {
        vi.clearAllMocks()
        route.params.id = '3'
        vi.mocked(api.getScenario).mockResolvedValue(scenario({ id: 3 }))
    })

    it('has the three tabs, the description and the note about dividends', async () => {
        const w = await open()
        expect(api.getScenario).toHaveBeenCalledWith(3)
        expect(w.findAll('[role=tab]').map((t) => t.text())).toEqual([
            'Returns',
            'Open Positions',
            'Trades'
        ])
        expect(activeTab()).toBe('Returns')
        expect(pageText()).toContain('World ETF')
        expect(pageText()).toContain('monthly plan')
        expect(pageText()).toContain('Dividends are not counted.')
        expect(pageText()).toContain('Annualized (CHF)')
    })

    it('shows the problems and the warnings', async () => {
        const base = { instrumentId: 1, symbol: 'VWRL', currency: 'USD' }
        vi.mocked(api.getScenario).mockResolvedValue(
            scenario({
                totals: null,
                problems: [{ ...base, code: 'no_rate', date: null }],
                warnings: [{ ...base, code: 'stale_price', date: '2024-01-02' }]
            })
        )
        const w = await open()
        const messages = w.findAll('.p-message').map((m) => m.text())
        expect(messages).toEqual([
            'No exchange rate for USD',
            'The latest price of VWRL is from 02/01/2024'
        ])
    })

    it('says that an unknown scenario does not exist', async () => {
        vi.mocked(api.getScenario).mockRejectedValue(refused(404, 'scenario not found'))
        await open()
        expect(pageText()).toContain('Scenario not found')
    })

    it('asks the server for no scenario with an ID that is no number', async () => {
        route.params.id = 'abc'
        await open()
        expect(pageText()).toContain('Scenario not found')
        expect(api.getScenario).not.toHaveBeenCalled()
    })

    it('shows that the scenario did not load', async () => {
        vi.mocked(api.getScenario).mockRejectedValue(refused(500, 'database is gone'))
        await open()
        expect(pageText()).toContain('database is gone')
    })

    it('opens an empty scenario on Trades', async () => {
        vi.mocked(api.getScenario).mockResolvedValue(scenario({ trades: [], instruments: [] }))
        await open()
        expect(activeTab()).toBe('Trades')
    })

    it('changes the name and the description', async () => {
        vi.mocked(api.updateScenario).mockResolvedValue(scenario())
        await open()
        await clickButton('Edit scenario')
        const name = document.querySelector<HTMLInputElement>('#scenario-name')!
        expect(name.value).toBe('World ETF')
        name.value = 'Other'
        name.dispatchEvent(new Event('input'))
        await flushPromises()
        await clickButton('Save')
        expect(api.updateScenario).toHaveBeenCalledWith(3, {
            name: 'Other',
            description: 'monthly plan'
        })
        expect(api.getScenario).toHaveBeenCalledTimes(2)
    })

    async function openTrades() {
        const w = await open()
        await w.findAll('[role=tab]')[2].trigger('click')
        await flushPromises()
        return w
    }

    it('lists the trades and deletes one after a question', async () => {
        vi.mocked(api.deleteTrade)
            .mockRejectedValueOnce(refused(400, 'the sell on 2024-02-01 needs these shares'))
            .mockResolvedValueOnce()
        const w = await openTrades()
        const panel = w.findAll('[role=tabpanel]')[2]
        expect(panel.findAll('tbody td').map((c) => c.text())).toEqual([
            '02/01/2023',
            'Buy',
            'VWRL',
            '10',
            '100.00 USD',
            '1,000.00 USD',
            ''
        ])
        await clickButton('Delete trade')
        expect(api.deleteTrade).not.toHaveBeenCalled()
        await clickButton('Ok')
        expect(pageText()).toContain('the sell on 2024-02-01 needs these shares')
        await clickButton('Ok')
        expect(api.deleteTrade).toHaveBeenLastCalledWith(3, 11)
        expect(api.getScenario).toHaveBeenCalledTimes(2)
    })

    it('can only delete the trade of a deleted instrument', async () => {
        const problem = {
            code: 'deleted_instrument' as const,
            instrumentId: 1,
            symbol: '',
            currency: '',
            date: null
        }
        vi.mocked(api.getScenario).mockResolvedValue(
            scenario({ instruments: [instrument({ problem })], trades: [trade()] })
        )
        await openTrades()
        expect(document.querySelector('[aria-label="Delete trade"]')).not.toBeNull()
        expect(document.querySelector('[aria-label="Edit trade"]')).toBeNull()
    })

    it('tells how many trades a recurring buy created', async () => {
        const w = await openTrades()
        await clickButton('Recurring buy')
        w.findComponent(RecurringBuyDialog).vm.$emit('created', 30)
        await flushPromises()
        expect(pageText()).toContain('30 trades created')
    })
})
