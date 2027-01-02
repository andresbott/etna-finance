import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Select from 'primevue/select'
import { getSettings, updateSettings } from '@/lib/api/Settings'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { Settings } from '@/types/settings'
import ConfigurationView from './ConfigurationView.vue'

vi.mock('@/lib/api/Settings', () => ({ getSettings: vi.fn(), updateSettings: vi.fn() }))
vi.mock('@/lib/api/Stats', () => ({ getStats: vi.fn().mockResolvedValue({ logLevel: 'info' }) }))

enableAutoUnmount(afterEach)

const current: Settings = {
    dateFormat: 'YYYY-MM-DD',
    mainCurrency: 'CHF',
    currencies: ['CHF', 'EUR'],
    maxAttachmentSizeMB: 10,
    version: '',
    investmentInstruments: false,
    rsu: false,
    financialSimulator: false,
    taxSimulator: false,
    paperTrading: false,
    pensionSimulator: false,
    mortgageSimulator: false
}

async function openPage(settings: Partial<Settings> = {}) {
    vi.mocked(getSettings).mockResolvedValue({ ...current, ...settings })
    const wrapper = mount(ConfigurationView, {
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ],
            stubs: { RouterLink: { template: '<a><slot /></a>' } }
        }
    })
    await flushPromises()
    const toggle = (feature: string) => wrapper.find<HTMLInputElement>(`input#feature-${feature}`)
    return { wrapper, toggle }
}

describe('ConfigurationView', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
    })
    afterEach(() => vi.unstubAllGlobals())

    it.each([
        'investmentInstruments',
        'rsu',
        'financialSimulator',
        'taxSimulator',
        'paperTrading',
        'pensionSimulator',
        'mortgageSimulator'
    ] as const)('turns %s on', async (feature) => {
        vi.mocked(updateSettings).mockResolvedValue({ ...current, [feature]: true })
        const { toggle } = await openPage()
        expect(toggle(feature).element.checked).toBe(false)

        await toggle(feature).setValue(true)
        await flushPromises()

        expect(updateSettings).toHaveBeenCalledWith({ [feature]: true })
        expect(toggle(feature).element.checked).toBe(true)
    })

    it('locks a required feature and says why', async () => {
        const { wrapper, toggle } = await openPage({
            rsu: true,
            investmentInstruments: true,
            required: { investmentInstruments: 'RSU needs it' }
        })

        expect(toggle('investmentInstruments').element.disabled).toBe(true)
        expect(toggle('rsu').element.disabled).toBe(false)
        expect(wrapper.text()).toContain('Cannot be turned off: RSU needs it')
    })

    it('changes the date format', async () => {
        vi.mocked(updateSettings).mockResolvedValue({ ...current, dateFormat: 'DD/MM/YYYY' })
        const { wrapper } = await openPage()
        const select = wrapper.findComponent(Select)

        select.vm.$emit('update:modelValue', 'DD/MM/YYYY')
        await flushPromises()

        expect(updateSettings).toHaveBeenCalledWith({ dateFormat: 'DD/MM/YYYY' })
        expect(select.props('modelValue')).toBe('DD/MM/YYYY')
    })

    it('offers an unusual current date format too', async () => {
        const { wrapper } = await openPage({ dateFormat: 'YY.DD.MM' })
        const formats = wrapper.findComponent(Select).props('options') as { value: string }[]
        expect(formats.map((f) => f.value)).toContain('YY.DD.MM')
    })

    it('shows the error and keeps the switch if the server refuses a change', async () => {
        vi.mocked(updateSettings).mockRejectedValue({
            response: { status: 409, data: 'rsu cannot be turned off' }
        })
        const { wrapper, toggle } = await openPage({ rsu: true })

        await toggle('rsu').setValue(false)
        await flushPromises()

        expect(wrapper.text()).toContain('rsu cannot be turned off')
        expect(toggle('rsu').element.checked).toBe(true)
        expect(toggle('rsu').element.disabled).toBe(false)
    })
})
