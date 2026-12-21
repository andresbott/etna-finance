import { describe, it, expect, vi, afterEach, beforeEach, type Mock } from 'vitest'
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { renderComposable, createTestQueryClient } from '../test/helpers'
import { useTaxPreview } from './useTaxPreview'
import { getMonthlyIncome, getBalanceSeries } from '../lib/api/report'
import { listCases, type CaseStudy, type TaxEntryParams } from '../lib/api/ToolsData'

vi.mock('../lib/api/report', () => ({
    getMonthlyIncome: vi.fn(),
    getBalanceSeries: vi.fn()
}))

vi.mock('../lib/api/ToolsData', () => ({
    listCases: vi.fn()
}))

vi.mock('@/composables/useAccounts', async () => {
    const { ref: vueRef } = await import('vue')
    return {
        useAccounts: () => ({
            accounts: vueRef([
                {
                    id: 1,
                    name: 'Provider',
                    accounts: [
                        { id: 1, name: 'A', currency: 'USD', type: 'checkin' },
                        { id: 2, name: 'B', currency: 'USD', type: 'savings' }
                    ]
                }
            ])
        })
    }
})

const mockListCases = listCases as Mock
const mockIncome = getMonthlyIncome as Mock
const mockBalance = getBalanceSeries as Mock

function entry(
    id: number,
    name: string,
    params: Partial<TaxEntryParams>
): CaseStudy<TaxEntryParams> {
    return {
        id,
        toolType: 'tax-simulator',
        name,
        description: '',
        expectedAnnualReturn: 0,
        params: {
            kind: 'income',
            accountIds: [1],
            allowance: 0,
            rateMode: 'fixed',
            fixedRatePct: 10,
            curve: { topRatePct: 0, midpoint: 0, steepness: 0 },
            ...params
        },
        createdAt: '',
        updatedAt: ''
    }
}

function balancePoint(value: number, unconverted = false) {
    return {
        date: '2026-12-31',
        nativeBalance: value,
        mainCurrencyBalance: value,
        hasUnconvertedAmounts: unconverted,
        entryCount: 1
    }
}

describe('useTaxPreview', () => {
    let unmount: () => void

    beforeEach(() => {
        vi.useFakeTimers({ toFake: ['Date'] })
        vi.setSystemTime(new Date('2027-03-15T12:00:00Z'))
    })

    afterEach(() => {
        unmount?.()
        vi.useRealTimers()
        vi.resetAllMocks()
    })

    function setup(year = 2026, extrapolate = false) {
        const queryClient = createTestQueryClient()
        const { result, unmount: u } = renderComposable(
            () => useTaxPreview(ref(year), ref(extrapolate)),
            { queryClient }
        )
        unmount = u
        return Object.assign(result, { queryClient })
    }

    it('fetches again when the kind or the accounts of an entry change', async () => {
        mockListCases.mockResolvedValue([entry(1, 'E', { kind: 'income', accountIds: [1] })])
        mockIncome.mockResolvedValue([
            { month: '2026-01', amount: 1000, hasUnconvertedAmounts: false }
        ])
        mockBalance.mockResolvedValue({
            accounts: { 1: [balancePoint(300)], 2: [balancePoint(200)] }
        })

        const result = setup()
        await flushPromises()
        expect(result.rows.value[0].taxedBase).toBe(1000)

        mockListCases.mockResolvedValue([entry(1, 'E', { kind: 'wealth', accountIds: [1, 2] })])
        await result.queryClient.invalidateQueries({ queryKey: ['tool-cases', 'tax-simulator'] })
        await flushPromises()

        expect(mockBalance).toHaveBeenCalledWith([1, 2], 1, '', '2026-12-31')
        expect(result.rows.value[0].taxedBase).toBe(500)
    })

    it('projects the wealth trend to the end of the year when extrapolating', async () => {
        vi.setSystemTime(new Date('2026-06-15T00:00:00Z'))
        const t0 = Date.UTC(2025, 5, 15)
        const day = 86_400_000
        const point = (i: number, value: number) => ({
            ...balancePoint(value),
            date: new Date(t0 + i * 30 * day).toISOString().slice(0, 10)
        })
        // exactly linear in days: sum = 1500 + 5 * days since t0
        const acc1 = Array.from({ length: 13 }, (_, i) => point(i, 1000 + 2 * i * 30))
        const acc2 = Array.from({ length: 13 }, (_, i) => point(i, 500 + 3 * i * 30))
        mockListCases.mockResolvedValue([
            entry(1, 'W', { kind: 'wealth', accountIds: [1, 2], fixedRatePct: 100 })
        ])
        mockBalance.mockResolvedValue({ accounts: { 1: acc1, 2: acc2 } })

        const result = setup(2026, true)
        await flushPromises()

        expect(mockBalance).toHaveBeenCalledWith([1, 2], 13, '2025-06-15', '2026-06-15')
        const days = (Date.UTC(2026, 11, 31) - t0) / day
        expect(result.rows.value[0].taxedBase).toBeCloseTo(1500 + 5 * days, 4)
    })

    it('builds a row per entry and sums the tax', async () => {
        mockListCases.mockResolvedValue([
            entry(1, 'Wealth', { kind: 'wealth', accountIds: [1, 2], allowance: 1000 }),
            entry(2, 'Income', { kind: 'income', accountIds: [1] })
        ])
        mockBalance.mockResolvedValue({
            accounts: { 1: [balancePoint(6000)], 2: [balancePoint(5000)] }
        })
        mockIncome.mockResolvedValue([
            { month: '2026-01', amount: 1000, hasUnconvertedAmounts: false },
            { month: '2026-02', amount: 500, hasUnconvertedAmounts: false },
            { month: '2025-12', amount: 9999, hasUnconvertedAmounts: false }
        ])

        const result = setup()
        await flushPromises()

        expect(result.rows.value).toHaveLength(2)
        const wealth = result.rows.value.find((r) => r.id === 1)!
        expect(wealth.taxedBase).toBe(10000)
        expect(wealth.tax).toBe(1000)
        const income = result.rows.value.find((r) => r.id === 2)!
        expect(income.taxedBase).toBe(1500)
        expect(income.tax).toBe(150)
        expect(result.total.value).toBe(1150)
        expect(mockBalance).toHaveBeenCalledWith([1, 2], 1, '', '2026-12-31')
        expect(mockIncome).toHaveBeenCalledWith([1], '2026-01-01', '2026-12-31')
    })

    it('drops account ids that do not exist', async () => {
        mockListCases.mockResolvedValue([entry(1, 'Income', { accountIds: [1, 999] })])
        mockIncome.mockResolvedValue([])

        const result = setup()
        await flushPromises()

        expect(mockIncome).toHaveBeenCalledWith([1], '2026-01-01', '2026-12-31')
        expect(result.rows.value).toHaveLength(1)
    })

    it('gives tax 0 and makes no request for an entry without accounts', async () => {
        mockListCases.mockResolvedValue([entry(1, 'Empty', { accountIds: [999] })])

        const result = setup()
        await flushPromises()

        expect(mockIncome).not.toHaveBeenCalled()
        expect(mockBalance).not.toHaveBeenCalled()
        expect(result.rows.value).toHaveLength(1)
        expect(result.rows.value[0].tax).toBe(0)
        expect(result.total.value).toBe(0)
    })

    it('uses the actual income when extrapolation is not available', async () => {
        vi.setSystemTime(new Date('2026-02-10T12:00:00Z'))
        mockListCases.mockResolvedValue([entry(1, 'Income', {})])
        mockIncome.mockResolvedValue([
            { month: '2026-01', amount: 1000, hasUnconvertedAmounts: false },
            { month: '2026-02', amount: 500, hasUnconvertedAmounts: false }
        ])

        const result = setup(2026, true)
        await flushPromises()

        expect(result.extrapolationAvailable.value).toBe(false)
        expect(result.rows.value[0].taxedBase).toBe(1500)
    })

    it('extrapolates the income of a year with enough complete months', async () => {
        vi.setSystemTime(new Date('2026-04-10T12:00:00Z'))
        mockListCases.mockResolvedValue([entry(1, 'Income', {})])
        mockIncome.mockResolvedValue(
            ['01', '02', '03', '04'].map((m) => ({
                month: `2026-${m}`,
                amount: 1000,
                hasUnconvertedAmounts: false
            }))
        )

        const result = setup(2026, true)
        await flushPromises()

        expect(result.extrapolationAvailable.value).toBe(true)
        expect(result.rows.value[0].taxedBase).toBe(12000)
    })

    it('flags an income row when a month has unconverted amounts', async () => {
        mockListCases.mockResolvedValue([entry(1, 'Income', {})])
        mockIncome.mockResolvedValue([
            { month: '2026-01', amount: 1000, hasUnconvertedAmounts: false },
            { month: '2026-02', amount: 500, hasUnconvertedAmounts: true }
        ])

        const result = setup()
        await flushPromises()

        expect(result.rows.value[0].partlyUnconverted).toBe(true)
    })

    it('flags rows that use unconverted amounts', async () => {
        mockListCases.mockResolvedValue([entry(1, 'Wealth', { kind: 'wealth', accountIds: [1] })])
        mockBalance.mockResolvedValue({ accounts: { 1: [balancePoint(100, true)] } })

        const result = setup()
        await flushPromises()

        expect(result.rows.value[0].partlyUnconverted).toBe(true)
    })
})
