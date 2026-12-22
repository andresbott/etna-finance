import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { renderComposable, createTestQueryClient } from '@/test/helpers'

vi.mock('@/lib/api/MarketData', () => ({
    getSplits: vi.fn(),
    createSplit: vi.fn(),
    updateSplit: vi.fn(),
    deleteSplit: vi.fn()
}))

import { getSplits, createSplit, updateSplit, deleteSplit } from '@/lib/api/MarketData'
import { useSplits } from './useSplits'

const INVALIDATED = [
    ['splits', 'AAPL'],
    ['priceHistory', 'AAPL'],
    ['tsdbPrices', 'AAPL'],
    ['eps', 'AAPL'],
    ['holdings-prices'],
    ['portfolio-positions'],
    ['portfolio-lots'],
    ['portfolio-returns'],
    ['entries'],
    ['balanceReport'],
    ['compareSeries'],
    ['account-balances']
]

describe('useSplits', () => {
    let unmount: (() => void) | undefined

    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(getSplits).mockResolvedValue([
            { id: 1, date: '2024-06-10', from: 1, to: 10, source: 'import' }
        ])
    })
    afterEach(() => unmount?.())

    function setup() {
        const queryClient = createTestQueryClient()
        const spy = vi.spyOn(queryClient, 'invalidateQueries')
        const r = renderComposable(() => useSplits('AAPL'), { queryClient })
        unmount = r.unmount
        return { ...r, spy }
    }

    function invalidatedKeys(spy: ReturnType<typeof setup>['spy']) {
        return spy.mock.calls.map((c) => (c[0] as { queryKey: unknown[] }).queryKey)
    }

    it('loads the splits of the symbol', async () => {
        const { result } = setup()
        await flushPromises()

        expect(getSplits).toHaveBeenCalledWith('AAPL')
        expect(result.splits.value).toHaveLength(1)
    })

    it('invalidates the dependent queries after a create', async () => {
        vi.mocked(createSplit).mockResolvedValue({ id: 2 })
        const { result, spy } = setup()
        await flushPromises()

        await result.createSplit({ date: '2024-07-01', from: 1, to: 2 })

        expect(createSplit).toHaveBeenCalledWith('AAPL', { date: '2024-07-01', from: 1, to: 2 })
        expect(invalidatedKeys(spy)).toEqual(expect.arrayContaining(INVALIDATED))
    })

    it('invalidates the dependent queries after an update', async () => {
        vi.mocked(updateSplit).mockResolvedValue()
        const { result, spy } = setup()
        await flushPromises()

        await result.updateSplit({ id: 1, payload: { date: '2024-07-01', from: 1, to: 3 } })

        expect(updateSplit).toHaveBeenCalledWith('AAPL', 1, {
            date: '2024-07-01',
            from: 1,
            to: 3
        })
        expect(invalidatedKeys(spy)).toEqual(expect.arrayContaining(INVALIDATED))
    })

    it('invalidates the dependent queries after a delete', async () => {
        vi.mocked(deleteSplit).mockResolvedValue()
        const { result, spy } = setup()
        await flushPromises()

        await result.deleteSplit(1)

        expect(deleteSplit).toHaveBeenCalledWith('AAPL', 1)
        expect(invalidatedKeys(spy)).toEqual(expect.arrayContaining(INVALIDATED))
    })

    it('invalidates the dependent queries when the server fails after saving', async () => {
        // a 500 "split saved, but the recalculation failed": the split is stored
        vi.mocked(createSplit).mockRejectedValue(new Error('the recalculation failed'))
        const { result, spy } = setup()
        await flushPromises()

        await expect(result.createSplit({ date: '2024-07-01', from: 1, to: 2 })).rejects.toThrow()
        await flushPromises()

        expect(invalidatedKeys(spy)).toEqual(expect.arrayContaining(INVALIDATED))
    })
})
