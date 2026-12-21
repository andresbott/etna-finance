import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import { getRateHistory } from '@/lib/api/CurrencyRates'
import CurrencyDetailView from './CurrencyDetailView.vue'

// The page reads the currency from its URL
vi.mock('vue-router', () => ({
    useRoute: () => ({ params: { currency: '<img src=x onerror=alert(1)>', tab: 'overview' } }),
    useRouter: () => ({ push: vi.fn(), replace: vi.fn() })
}))

// The chart draws on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/CurrencyRates', () => ({
    getFXPairs: vi.fn(),
    getRateHistory: vi.fn(),
    createRate: vi.fn(),
    updateRate: vi.fn(),
    deleteRate: vi.fn(),
    parsePair: vi.fn()
}))

enableAutoUnmount(afterEach)

describe('CurrencyDetailView', () => {
    it('escapes the currency in the tooltip, which ECharts shows as HTML', async () => {
        vi.mocked(getRateHistory).mockResolvedValue([{ time: '2026-01-01', rate: 1.1 }] as never)
        const wrapper = mount(CurrencyDetailView, {
            global: { plugins: [PrimeVue, createPinia(), VueQueryPlugin] }
        })
        await flushPromises()

        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            tooltip: { formatter: (params: unknown[]) => string }
        }
        const html = option.tooltip.formatter([{ axisValue: '2026-01-01', value: 1.1 }])
        // The page shows the currency in upper case
        expect(html).toContain('CHF/&lt;IMG SRC=X ONERROR=ALERT(1)&gt;: <strong>1.1000</strong>')
        expect(html).not.toContain('<IMG')
    })
})
