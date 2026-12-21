import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import type { AxisTooltipParam } from '@/types/chart'
import { getInstruments } from '@/lib/api/Instrument'
import { getPriceHistory } from '@/lib/api/MarketData'
import StockDetailView from './StockDetailView.vue'

// The page reads the instrument from its URL
vi.mock('vue-router', () => ({
    useRoute: () => ({ params: { id: '7', tab: 'overview' } }),
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}))

// The chart draws on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/Instrument', () => ({
    getInstruments: vi.fn(),
    createInstrument: vi.fn(),
    updateInstrument: vi.fn(),
    deleteInstrument: vi.fn()
}))

vi.mock('@/lib/api/MarketData', () => ({
    getPriceHistory: vi.fn(),
    createPrice: vi.fn(),
    updatePrice: vi.fn(),
    deletePrice: vi.fn(),
    getEpsHistory: vi.fn().mockResolvedValue([]),
    createEps: vi.fn(),
    updateEps: vi.fn(),
    deleteEps: vi.fn(),
    getSplits: vi.fn().mockResolvedValue([]),
    createSplit: vi.fn(),
    updateSplit: vi.fn(),
    deleteSplit: vi.fn()
}))

enableAutoUnmount(afterEach)

describe('StockDetailView price tooltip', () => {
    afterEach(() => vi.unstubAllGlobals())

    let tooltip: (params: AxisTooltipParam[]) => string

    beforeEach(async () => {
        // jsdom has no media queries and no ResizeObserver, which the tabs and the date picker use
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
        vi.stubGlobal(
            'ResizeObserver',
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            }
        )
        vi.mocked(getInstruments).mockResolvedValue([
            {
                id: 7,
                symbol: 'AAPL',
                name: 'Apple',
                currency: 'USD',
                notes: '',
                type: 'stock',
                exchange: 'NASDAQ'
            }
        ])
        vi.mocked(getPriceHistory).mockResolvedValue([
            {
                symbol: 'AAPL',
                time: '2026-01-01',
                open: 1,
                high: 2,
                low: 1,
                close: 1234.5,
                volume: 10
            }
        ])
        const wrapper = mount(StockDetailView, {
            global: {
                plugins: [
                    PrimeVue,
                    createPinia(),
                    [VueQueryPlugin, { queryClient: new QueryClient() }]
                ],
                stubs: { StockChartTab: true }
            }
        })
        await flushPromises()
        tooltip = wrapper.findComponent({ name: 'VChart' }).props('option').tooltip.formatter
    })

    it('shows the price with its currency', () => {
        expect(tooltip([{ axisValue: '2026-01-01', value: 1234.5 }])).toContain(
            'Price: <strong>1,234.50</strong> USD'
        )
    })

    it('shows a dash for a day without a price', () => {
        expect(tooltip([{ axisValue: '2026-01-02', value: null }])).toContain(
            'Price: <strong>-</strong> USD'
        )
    })
})
