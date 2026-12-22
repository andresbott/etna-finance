import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { renderComposable } from '@/test/helpers'

vi.mock('@/composables/useAccounts', () => ({
    useAccounts: () => ({
        accounts: ref([
            {
                id: 1,
                name: 'Broker',
                accounts: [{ id: 3, name: 'Depot', type: 'investment', currency: 'USD' }]
            }
        ])
    })
}))
vi.mock('@/composables/useInstruments', () => ({
    useInstruments: () => ({
        instruments: ref([
            { id: 1, symbol: 'AAA', currency: 'USD' },
            { id: 2, symbol: 'BBB', currency: 'USD' },
            { id: 3, symbol: 'CCC', currency: 'USD' }
        ])
    })
}))
vi.mock('@/lib/api/Portfolio', () => ({ getPositions: vi.fn() }))
vi.mock('@/lib/api/MarketData', () => ({ getLatestPrice: vi.fn() }))

import { getPositions } from '@/lib/api/Portfolio'
import { getLatestPrice } from '@/lib/api/MarketData'
import { useHoldings } from './useHoldings'

describe('useHoldings', () => {
    let unmount: (() => void) | undefined
    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(getLatestPrice).mockResolvedValue({ close: 10 } as never)
        vi.mocked(getPositions).mockResolvedValue([
            { id: 1, accountId: 3, instrumentId: 1, quantity: 5, costBasis: 50, avgCost: 10 },
            {
                id: 2,
                accountId: 3,
                instrumentId: 2,
                quantity: 0,
                costBasis: 0,
                avgCost: 0,
                shortAfterSplit: true
            },
            { id: 3, accountId: 3, instrumentId: 3, quantity: 0, costBasis: 0, avgCost: 0 }
        ] as never)
    })
    afterEach(() => unmount?.())

    it('keeps a sold-out position that carries the split warning', async () => {
        const r = renderComposable(() => useHoldings())
        unmount = r.unmount
        await flushPromises()

        const holdings = r.result.providersWithHoldings.value[0]?.accounts[0]?.holdings ?? []
        expect(holdings.map((h) => [h.symbol, h.quantity, h.shortAfterSplit])).toEqual([
            ['AAA', 5, false],
            ['BBB', 0, true]
        ])
        expect(
            vi
                .mocked(getLatestPrice)
                .mock.calls.map((c) => c[0])
                .sort()
        ).toEqual(['AAA', 'BBB'])
    })
})
