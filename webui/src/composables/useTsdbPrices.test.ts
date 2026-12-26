import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { renderComposable } from '@/test/helpers'
import type { PriceHistoryRange } from '@/utils/dateRange'

vi.mock('@/lib/api/MarketData', () => ({ getPriceHistory: vi.fn() }))

import { getPriceHistory } from '@/lib/api/MarketData'
import { useTsdbPrices } from './useTsdbPrices'

describe('useTsdbPrices', () => {
    let unmount: (() => void) | undefined

    beforeEach(() => {
        vi.clearAllMocks()
        vi.useFakeTimers({ toFake: ['Date'] })
        vi.setSystemTime(new Date(2026, 2, 10, 15, 0, 0)) // March 10 2026
        vi.mocked(getPriceHistory).mockResolvedValue([
            {
                symbol: 'AAPL',
                time: '1998-01-05',
                open: 1,
                high: 4,
                low: 0.5,
                close: 2,
                volume: 10
            }
        ])
    })
    afterEach(() => {
        unmount?.()
        vi.useRealTimers()
    })

    async function setup(range: PriceHistoryRange, warmup: number) {
        const r = renderComposable(() => useTsdbPrices('AAPL', range, warmup))
        unmount = r.unmount
        await vi.waitFor(() => expect(r.result.isLoading.value).toBe(false))
        await flushPromises()
        return r.result
    }

    it('asks for all prices with "max", also with a warm-up', async () => {
        const result = await setup('max', 50)

        expect(getPriceHistory).toHaveBeenCalledWith('AAPL', '', '2026-03-10')
        expect(result.visibleStartDate.value).toBe('')
        expect(result.data.value.dates).toEqual(['1998-01-05'])
    })

    it('asks for the warm-up days before the visible start', async () => {
        const result = await setup('6m', 50)

        // 50 days before 2025-09-10
        expect(getPriceHistory).toHaveBeenCalledWith('AAPL', '2025-07-22', '2026-03-10')
        expect(result.visibleStartDate.value).toBe('2025-09-10')
    })
})
