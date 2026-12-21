import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import { getProviders } from '@/lib/api/Account'
import { getBalanceReport } from '@/lib/api/report'
import TimeBalance from './TimeBalance.vue'

// The chart draws on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/Account', () => ({
    getProviders: vi.fn(),
    createAccountProvider: vi.fn(),
    updateAccountProvider: vi.fn(),
    deleteAccountProvider: vi.fn(),
    createAccount: vi.fn(),
    updateAccount: vi.fn(),
    deleteAccount: vi.fn()
}))
vi.mock('@/lib/api/report', () => ({ getBalanceReport: vi.fn(), getAccountBalance: vi.fn() }))

enableAutoUnmount(afterEach)

describe('TimeBalance', () => {
    it('escapes the provider name in the tooltip, which ECharts shows as HTML', async () => {
        const name = '<img src=x onerror=alert(1)>'
        vi.mocked(getProviders).mockResolvedValue([
            { id: 1, name, accounts: [{ id: 7, name: 'Main', currency: 'CHF', type: 'cash' }] }
        ])
        vi.mocked(getBalanceReport).mockResolvedValue({
            accounts: { 7: [{ date: '2026-01-01', mainCurrencyBalance: 100 }] }
        } as never)
        const wrapper = mount(TimeBalance, {
            global: { plugins: [PrimeVue, createPinia(), VueQueryPlugin] }
        })
        await flushPromises()

        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            series: Array<{ name: string }>
            tooltip: { formatter: (params: unknown[]) => string }
        }
        expect(option.series[0].name).toBe(name)
        const html = option.tooltip.formatter([
            {
                axisValueLabel: '01/01/2026',
                marker: '',
                seriesName: option.series[0].name,
                value: 100
            }
        ])
        expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;: 100')
        expect(html).not.toContain('<img')
    })
})
