import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { renderComposable, createTestQueryClient } from '@/test/helpers'
import type { PriceRecord } from '@/lib/api/MarketData'

vi.mock('@/lib/api/MarketData', () => ({
    getPriceHistory: vi.fn(),
    createPrice: vi.fn(),
    importStooq: vi.fn(),
    deletePriceRange: vi.fn()
}))

import { createPrice, deletePriceRange, getPriceHistory, importStooq } from '@/lib/api/MarketData'
import {
    filterMarketInstruments,
    useMarketDataMutations,
    usePriceDayCount,
    type MarketInstrument,
    type MarketInstrumentFilters
} from './useMarketData'

let unmount: (() => void) | undefined

beforeEach(() => vi.clearAllMocks())
afterEach(() => {
    unmount?.()
    unmount = undefined
})

function makeInstrument(overrides: Partial<MarketInstrument>): MarketInstrument {
    return {
        id: 1,
        symbol: 'AAPL',
        name: 'Apple Inc.',
        notes: '',
        currency: 'USD',
        type: 'Stock',
        exchange: 'NASDAQ',
        lastPrice: 100,
        change: 0,
        changePct: 0,
        volume: 0,
        peRatio: null,
        dividendYield: 0,
        week52High: 0,
        week52Low: 0,
        lastUpdate: '2026-06-10',
        ...overrides
    }
}

const noFilters: MarketInstrumentFilters = { search: '', types: [], exchanges: [] }

describe('filterMarketInstruments', () => {
    const apple = makeInstrument({
        id: 1,
        symbol: 'AAPL',
        name: 'Apple Inc.',
        type: 'Stock',
        exchange: 'NASDAQ'
    })
    const vwrl = makeInstrument({
        id: 2,
        symbol: 'VWRL',
        name: 'Vanguard FTSE All-World',
        type: 'ETF',
        exchange: 'LSE'
    })
    const reit = makeInstrument({
        id: 3,
        symbol: 'O',
        name: 'Realty Income',
        type: 'REIT',
        exchange: 'NYSE'
    })
    const all = [apple, vwrl, reit]

    it('returns all instruments when no filters are active', () => {
        expect(filterMarketInstruments(all, noFilters)).toEqual(all)
    })

    it('matches search on symbol case-insensitively', () => {
        expect(filterMarketInstruments(all, { ...noFilters, search: 'aapl' })).toEqual([apple])
    })

    it('matches search on name case-insensitively', () => {
        expect(filterMarketInstruments(all, { ...noFilters, search: 'vanguard' })).toEqual([vwrl])
    })

    it('returns empty array when search matches nothing', () => {
        expect(filterMarketInstruments(all, { ...noFilters, search: 'tesla' })).toEqual([])
    })

    it('filters by type (OR within types)', () => {
        expect(filterMarketInstruments(all, { ...noFilters, types: ['ETF', 'REIT'] })).toEqual([
            vwrl,
            reit
        ])
    })

    it('filters by exchange (OR within exchanges)', () => {
        expect(filterMarketInstruments(all, { ...noFilters, exchanges: ['NASDAQ'] })).toEqual([
            apple
        ])
    })

    it('ANDs across search, types, and exchanges', () => {
        const result = filterMarketInstruments(all, {
            search: 'realty',
            types: ['REIT'],
            exchanges: ['NYSE']
        })
        expect(result).toEqual([reit])
    })

    it('ANDs to empty when groups disagree', () => {
        const result = filterMarketInstruments(all, {
            ...noFilters,
            types: ['ETF'],
            exchanges: ['NASDAQ']
        })
        expect(result).toEqual([])
    })

    it('treats a whitespace-only search as no search filter', () => {
        expect(filterMarketInstruments(all, { ...noFilters, search: '   ' })).toEqual(all)
    })

    it('returns an empty array when given no instruments', () => {
        expect(
            filterMarketInstruments([], { ...noFilters, search: 'aapl', types: ['ETF'] })
        ).toEqual([])
    })
})

describe('useMarketDataMutations', () => {
    const INVALIDATED = [
        ['priceHistory', 'ADBE'],
        ['tsdbPrices', 'ADBE'],
        ['marketInstruments'],
        ['compareSeries'],
        ['holdings-prices'],
        ['balanceReport'],
        ['account-balances'],
        ['tax-preview'],
        ['tax-entry-preview']
    ]

    function setup() {
        const queryClient = createTestQueryClient()
        const spy = vi.spyOn(queryClient, 'invalidateQueries')
        const r = renderComposable(() => useMarketDataMutations('ADBE'), { queryClient })
        unmount = r.unmount
        const invalidatedKeys = () =>
            spy.mock.calls.map((c) => (c[0] as { queryKey: unknown[] }).queryKey)
        return { result: r.result, invalidatedKeys }
    }

    it('imports a Stooq file and refreshes the views built from prices', async () => {
        vi.mocked(importStooq).mockResolvedValue({ added: 4 })
        const { result, invalidatedKeys } = setup()
        const file = new File(['x'], 'adbe.us.txt')

        const answer = await result.importStooq({ file, start: '2026-01-02', end: '2026-01-05' })

        expect(answer).toEqual({ added: 4 })
        expect(importStooq).toHaveBeenCalledWith('ADBE', file, '2026-01-02', '2026-01-05')
        expect(invalidatedKeys()).toEqual(INVALIDATED)
    })

    it('deletes a price range and refreshes the views built from prices', async () => {
        vi.mocked(deletePriceRange).mockResolvedValue()
        const { result, invalidatedKeys } = setup()

        await result.deletePriceRange({ start: '2026-01-02', end: '2026-01-05' })

        expect(deletePriceRange).toHaveBeenCalledWith('ADBE', '2026-01-02', '2026-01-05')
        expect(invalidatedKeys()).toEqual(INVALIDATED)
    })

    it('refreshes the same views after a manual price change', async () => {
        vi.mocked(createPrice).mockResolvedValue()
        const { result, invalidatedKeys } = setup()

        await result.createPrice({
            time: '2026-01-02',
            open: 1,
            high: 1,
            low: 1,
            close: 1,
            volume: 1
        })

        expect(invalidatedKeys()).toEqual(INVALIDATED)
    })

    it('tells when an import or a range delete runs', async () => {
        let finishImport!: (value: { added: number }) => void
        let finishDelete!: () => void
        vi.mocked(importStooq).mockReturnValue(new Promise((resolve) => (finishImport = resolve)))
        vi.mocked(deletePriceRange).mockReturnValue(
            new Promise((resolve) => (finishDelete = resolve))
        )
        const { result } = setup()

        const range = { start: '2026-01-02', end: '2026-01-05' }
        const importing = result.importStooq({ file: new File(['x'], 'a.txt'), ...range })
        await flushPromises()
        expect(result.isImporting.value).toBe(true)
        expect(result.isDeletingRange.value).toBe(false)
        finishImport({ added: 0 })
        await importing
        await flushPromises()
        expect(result.isImporting.value).toBe(false)

        const deleting = result.deletePriceRange(range)
        await flushPromises()
        expect(result.isDeletingRange.value).toBe(true)
        finishDelete()
        await deleting
        await flushPromises()
        expect(result.isDeletingRange.value).toBe(false)
    })
})

describe('usePriceDayCount', () => {
    const record = (time: string): PriceRecord => ({
        symbol: 'ADBE',
        time,
        open: 1,
        high: 1,
        low: 1,
        close: 1,
        volume: 1
    })

    function setup(startDate: string, endDate: string) {
        const start = ref(startDate)
        const end = ref(endDate)
        const r = renderComposable(() => usePriceDayCount('ADBE', start, end))
        unmount = r.unmount
        return { result: r.result, start, end }
    }

    it('counts the different days of the stored prices', async () => {
        vi.mocked(getPriceHistory).mockResolvedValue(
            ['2026-01-02', '2026-01-05', '2026-01-05', '2026-01-06'].map(record)
        )
        const { result } = setup('2026-01-02', '2026-01-06')
        expect(result.isLoading.value).toBe(true)
        await flushPromises()

        expect(getPriceHistory).toHaveBeenCalledWith('ADBE', '2026-01-02', '2026-01-06', {
            real: true
        })
        expect(result.count.value).toBe(3)
        expect(result.isLoading.value).toBe(false)
        expect(result.isError.value).toBe(false)
    })

    it.each([
        ['without a start', '', '2026-01-06'],
        ['without an end', '2026-01-02', ''],
        ['with the end before the start', '2026-01-06', '2026-01-02']
    ])('does not ask %s', async (_name, start, end) => {
        const { result } = setup(start, end)
        await flushPromises()

        expect(getPriceHistory).not.toHaveBeenCalled()
        expect(result.count.value).toBe(0)
        expect(result.isLoading.value).toBe(false)
    })

    it('drops the old count while it loads another range', async () => {
        vi.mocked(getPriceHistory).mockResolvedValueOnce([record('2026-01-02')])
        const { result, end } = setup('2026-01-02', '2026-01-02')
        await flushPromises()
        expect(result.count.value).toBe(1)

        vi.mocked(getPriceHistory).mockReturnValue(new Promise(() => {}))
        end.value = '2026-01-06'
        await flushPromises()

        expect(result.count.value).toBe(0)
        expect(result.isLoading.value).toBe(true)
    })

    it('is loading while it reads a known range again', async () => {
        vi.mocked(getPriceHistory).mockResolvedValue([record('2026-01-02')])
        const { result, end } = setup('2026-01-02', '2026-01-02')
        await flushPromises()
        end.value = '2026-01-06'
        await flushPromises()

        vi.mocked(getPriceHistory).mockReturnValue(new Promise(() => {}))
        end.value = '2026-01-02'
        await flushPromises()

        expect(result.isLoading.value).toBe(true)
    })

    it('reports a failed request', async () => {
        vi.mocked(getPriceHistory).mockRejectedValue(new Error('boom'))
        const { result } = setup('2026-01-02', '2026-01-06')
        await flushPromises()

        expect(result.isError.value).toBe(true)
        expect(result.count.value).toBe(0)
    })
})
