import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { renderComposable } from '@/test/helpers'
import type { PriceHistoryRange } from '@/utils/dateRange'

vi.mock('@/lib/api/MarketData', () => ({ getPriceHistory: vi.fn() }))

import { getPriceHistory } from '@/lib/api/MarketData'
import { useCompareSeries } from './useCompareSeries'

describe('useCompareSeries', () => {
    let unmount: (() => void) | undefined

    beforeEach(() => {
        vi.clearAllMocks()
        vi.useFakeTimers({ toFake: ['Date'] })
        vi.setSystemTime(new Date(2026, 2, 10, 15, 0, 0)) // March 10 2026
        vi.mocked(getPriceHistory).mockResolvedValue([])
    })
    afterEach(() => {
        unmount?.()
        vi.useRealTimers()
    })

    async function setup(range: PriceHistoryRange, warmup: number) {
        const r = renderComposable(() => useCompareSeries(['AAPL', 'MSFT'], range, warmup))
        unmount = r.unmount
        await vi.waitFor(() => expect(r.result.isLoading.value).toBe(false))
        await flushPromises()
        return r.result
    }

    it('asks for all prices with "max", also with a warm-up', async () => {
        const result = await setup('max', 50)

        expect(getPriceHistory).toHaveBeenCalledWith('AAPL', '', '2026-03-10')
        expect(getPriceHistory).toHaveBeenCalledWith('MSFT', '', '2026-03-10')
        expect(result.visibleStartDate.value).toBe('')
        expect(result.data.value.map((s) => s.symbol)).toEqual(['AAPL', 'MSFT'])
    })

    it('asks for the warm-up days before the visible start', async () => {
        const result = await setup('6m', 50)

        // 50 days before 2025-09-10
        expect(getPriceHistory).toHaveBeenCalledWith('AAPL', '2025-07-22', '2026-03-10')
        expect(getPriceHistory).toHaveBeenCalledWith('MSFT', '2025-07-22', '2026-03-10')
        expect(result.visibleStartDate.value).toBe('2025-09-10')
    })
})
