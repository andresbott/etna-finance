import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import type { AxisTooltipParam } from '@/types/chart'
import { getInstruments } from '@/lib/api/Instrument'
import { getPriceHistory } from '@/lib/api/MarketData'
import DeletePriceRangeDialog from './DeletePriceRangeDialog.vue'
import StockDetailView from './StockDetailView.vue'
import StooqImportDialog from './StooqImportDialog.vue'

// The page reads the instrument and the tab from its URL
const routeParams = vi.hoisted(() => ({ id: '7', tab: 'overview' }))
vi.mock('vue-router', () => ({
    useRoute: () => ({ params: routeParams }),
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
    deletePriceRange: vi.fn(),
    previewStooqImport: vi.fn(),
    importStooq: vi.fn(),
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

beforeEach(() => {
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
})

afterEach(() => vi.unstubAllGlobals())

async function mountView(type: string, tab: string) {
    routeParams.tab = tab
    vi.mocked(getInstruments).mockResolvedValue([
        {
            id: 7,
            symbol: 'AAPL',
            name: 'Apple',
            currency: 'USD',
            notes: '',
            type,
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
                ToastService,
                createPinia(),
                [VueQueryPlugin, { queryClient: new QueryClient() }]
            ],
            stubs: { StockChartTab: true }
        }
    })
    await flushPromises()
    return wrapper
}

describe('StockDetailView price tooltip', () => {
    let tooltip: (params: AxisTooltipParam[]) => string

    beforeEach(async () => {
        const wrapper = await mountView('stock', 'overview')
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

describe('StockDetailView raw data toolbar', () => {
    type View = Awaited<ReturnType<typeof mountView>>
    const findButton = (wrapper: View, label: string) =>
        wrapper.findAll('button').find((b) => b.text() === label)

    it.each(['Stock', 'stock', 'ETF', 'REIT'])(
        'offers the Stooq import and the range delete for the type %s',
        async (type) => {
            const wrapper = await mountView(type, 'raw-data')
            expect(findButton(wrapper, 'Import Stooq')).toBeDefined()
            expect(findButton(wrapper, 'Delete range')).toBeDefined()
        }
    )

    it('offers neither the Stooq import nor the range delete for a bond', async () => {
        const wrapper = await mountView('Bond', 'raw-data')
        expect(findButton(wrapper, 'Add')).toBeDefined()
        expect(findButton(wrapper, 'Import Stooq')).toBeUndefined()
        expect(findButton(wrapper, 'Delete range')).toBeUndefined()
        expect(wrapper.findComponent(StooqImportDialog).exists()).toBe(false)
        expect(wrapper.findComponent(DeletePriceRangeDialog).exists()).toBe(false)
    })

    it('opens the range delete dialog of the stock', async () => {
        const wrapper = await mountView('Stock', 'raw-data')
        const dialog = wrapper.findComponent(DeletePriceRangeDialog)
        expect(dialog.props()).toEqual({ symbol: 'AAPL', visible: false })

        await findButton(wrapper, 'Delete range')!.trigger('click')

        expect(dialog.props('visible')).toBe(true)
        expect(document.body.textContent).toContain('Delete prices in a range')
    })

    it('opens the import dialog of the stock', async () => {
        const wrapper = await mountView('Stock', 'raw-data')
        const dialog = wrapper.findComponent(StooqImportDialog)
        expect(dialog.props()).toEqual({ symbol: 'AAPL', visible: false })

        await findButton(wrapper, 'Import Stooq')!.trigger('click')

        expect(dialog.props('visible')).toBe(true)
        expect(document.body.textContent).toContain('Import Stooq prices')
    })
})
