import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ReturnsTable from './ReturnsTable.vue'
import PositionsTable from './PositionsTable.vue'
import type { ReturnRow, ReturnTotals } from './rows'

const row: ReturnRow = {
    instrumentId: 1,
    symbol: 'VWRL',
    currency: 'USD',
    totalInvested: 1000,
    realizedGL: 5,
    unrealizedGL: 10,
    totalReturn: 15,
    roi: 1.5,
    annualizedReturn: 2.5,
    annualizedMain: -3.5,
    status: 'open'
}
const totals: ReturnTotals = {
    totalInvested: 900,
    totalReturn: 20,
    annualizedReturn: 4.5,
    currency: 'CHF',
    missingRateCurrencies: []
}
const global = { plugins: [PrimeVue] }

describe('investment tables', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
        window.matchMedia = vi.fn().mockReturnValue({
            matches: false,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn()
        })
    })

    const mountReturns = (props: Partial<InstanceType<typeof ReturnsTable>['$props']>) =>
        mount(ReturnsTable, { props: { rows: [row], totals, ...props }, global })
    const cells = (w: ReturnType<typeof mountReturns>) =>
        w.findAll('tbody td').map((c) => c.text().replace(/\s+/g, ''))

    it('shows the annualized return in the main currency only when asked', () => {
        expect(mountReturns({}).text()).not.toContain('Annualized (CHF)')
        const w = mountReturns({ showMainAnnualized: true })
        expect(w.findAll('th').at(-1)!.text()).toBe('Annualized (CHF)')
        expect(cells(w).at(-1)).toBe('-3.5%')
    })

    it('shows why the annualized return in the main currency is missing', () => {
        const rows = [{ ...row, annualizedMain: null, mainProblem: 'No exchange rate' }]
        expect(cells(mountReturns({ rows, showMainAnnualized: true })).at(-1)).toBe(
            '—Noexchangerate'
        )
    })

    it('shows no number for a row with a problem', () => {
        const w = mountReturns({
            rows: [{ ...row, problem: 'No price for VWRL' }],
            showMainAnnualized: true
        })
        expect(cells(w)).toEqual(['VWRLNopriceforVWRL', ...Array(8).fill('—')])
    })

    it('shows the reason in place of the totals', () => {
        const text = mountReturns({
            totals: { ...totals, unavailable: 'No totals: no price' }
        }).text()
        expect(text).toContain('No totals: no price')
        expect(text).not.toContain('Invested:')
        expect(text).not.toContain('Annualized:')
    })

    it('shows the reason in place of the value of the positions', () => {
        const nodes = [
            {
                key: 'a',
                leaf: true,
                data: {
                    rowType: 'instrument',
                    symbol: 'VWRL',
                    currency: 'USD',
                    totalQuantity: 1,
                    avgCostPerShare: 1,
                    investedAmount: 1,
                    totalValue: 1,
                    winLoss: 0,
                    winLossPercent: 0,
                    annualized: null
                }
            }
        ]
        const props = { nodes, totalByCurrency: [], total: null, currency: 'CHF' }
        const w = mount(PositionsTable, {
            props: { ...props, unavailable: 'No totals: no price' },
            global
        })
        expect(w.text()).toContain('No totals: no price')
        expect(w.text()).not.toContain('CHF')
    })
})
