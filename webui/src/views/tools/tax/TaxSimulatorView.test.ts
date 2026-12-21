import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { ref } from 'vue'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'
import { createPinia, setActivePinia, getActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import Select from 'primevue/select'
import SelectButton from 'primevue/selectbutton'
import { useTaxPreview } from '@/composables/useTaxPreview'
import { listCases, deleteCase } from '@/lib/api/ToolsData'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useSettingsStore } from '@/store/settingsStore'
import TaxSimulatorView from './TaxSimulatorView.vue'

const push = vi.hoisted(() => vi.fn())
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))

vi.mock('@/lib/api/ToolsData', () => ({
    listCases: vi.fn(),
    deleteCase: vi.fn()
}))

const preview = vi.hoisted(() => ({
    rows: null as unknown,
    total: null as unknown,
    isLoading: null as unknown,
    error: null as unknown
}))
vi.mock('@/composables/useTaxPreview', () => ({ useTaxPreview: vi.fn(() => preview) }))

enableAutoUnmount(afterEach)

const wealthRow = {
    id: 1,
    name: 'Wealth tax',
    taxedBase: 90000,
    ratePct: 0.5,
    tax: 450,
    partlyUnconverted: false
}
const incomeRow = {
    id: 2,
    name: 'Income tax',
    taxedBase: 50000,
    ratePct: 20,
    tax: 10000,
    partlyUnconverted: false
}

function setPreview(rows: unknown[], extras: { error?: unknown; isLoading?: boolean } = {}) {
    preview.rows = ref(rows)
    preview.total = ref((rows as { tax: number }[]).reduce((a, r) => a + r.tax, 0))
    preview.isLoading = ref(extras.isLoading ?? false)
    preview.error = ref(extras.error ?? null)
}

let queryClient: QueryClient

beforeEach(() => {
    const pinia = createPinia()
    setActivePinia(pinia)
    useSettingsStore().mainCurrency = 'CHF'
    push.mockReset()
    vi.mocked(deleteCase).mockReset()
    vi.mocked(deleteCase).mockResolvedValue(undefined)
    vi.mocked(listCases).mockResolvedValue([
        { id: 1, name: 'Wealth tax', params: { kind: 'wealth', rateMode: 'fixed' } },
        { id: 2, name: 'Income tax', params: { kind: 'income', rateMode: 'curve' } }
    ] as never)
    setPreview([wealthRow, incomeRow])
    queryClient = new QueryClient()
    vi.mocked(useTaxPreview).mockClear()
    // June leaves 5 complete months to extrapolate from
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-06-15T12:00:00Z'))
    // The year select follows media queries, which jsdom doesn't have
    vi.stubGlobal('matchMedia', (media: string) => ({
        media,
        matches: false,
        addEventListener: () => {},
        removeEventListener: () => {}
    }))
})

afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
})

const pinia = () => getActivePinia()!

async function mountView() {
    const wrapper = mount(TaxSimulatorView, {
        global: { plugins: [PrimeVue, pinia(), [VueQueryPlugin, { queryClient }]] }
    })
    await flushPromises()
    return wrapper
}

describe('TaxSimulatorView', () => {
    it('lists the entries of the preview and the sum as the total', async () => {
        const wrapper = await mountView()
        const rows = wrapper.findAll('.cost-table-row')

        expect(rows).toHaveLength(3)
        expect(rows[0].text()).toContain('Wealth tax')
        expect(rows[0].text()).toContain('90,000.00')
        expect(rows[0].text()).toContain('0.5')
        expect(rows[0].text()).toContain('450.00')
        expect(rows[1].text()).toContain('Income tax')
        expect(rows[2].text()).toContain('Total')
        expect(rows[2].text()).toContain('10,450.00')
    })

    it('opens on the current year with Extrapolate selected', async () => {
        const wrapper = await mountView()

        expect(wrapper.findComponent(Select).props('modelValue')).toBe(2026)
        expect(wrapper.findComponent(SelectButton).props('modelValue')).toBe(true)
        expect(vi.mocked(useTaxPreview).mock.calls[0][1].value).toBe(true)
    })

    it('gives the choice back after a round trip through a past year', async () => {
        const wrapper = await mountView()
        const selectedMode = () => wrapper.findComponent(SelectButton).props('modelValue')

        await wrapper.findComponent(Select).vm.$emit('update:modelValue', 2025)
        await flushPromises()
        expect(selectedMode()).toBe(false)
        expect(vi.mocked(useTaxPreview).mock.calls[0][1].value).toBe(false)

        await wrapper.findComponent(Select).vm.$emit('update:modelValue', 2026)
        await flushPromises()
        expect(selectedMode()).toBe(true)
        expect(vi.mocked(useTaxPreview).mock.calls[0][1].value).toBe(true)
    })

    it('keeps the choice of existing data across years', async () => {
        const wrapper = await mountView()
        wrapper.findComponent(SelectButton).vm.$emit('update:modelValue', false)
        await flushPromises()

        await wrapper.findComponent(Select).vm.$emit('update:modelValue', 2025)
        await wrapper.findComponent(Select).vm.$emit('update:modelValue', 2026)
        await flushPromises()

        expect(wrapper.findComponent(SelectButton).props('modelValue')).toBe(false)
    })

    it('disables the extrapolation and explains why when it is not available', async () => {
        vi.setSystemTime(new Date('2026-02-15T12:00:00Z'))
        const wrapper = await mountView()
        const extrapolate = wrapper
            .findAll('[role="radio"], .p-togglebutton')
            .find((b) => b.text() === 'Extrapolate')!

        expect(
            extrapolate.attributes('aria-disabled') ?? extrapolate.attributes('disabled')
        ).toBeDefined()
        expect(wrapper.text()).toContain('Extrapolation needs at least 3 complete months of data.')
    })

    it('shows no notice when the extrapolation is available', async () => {
        const wrapper = await mountView()

        expect(wrapper.text()).not.toContain('Extrapolation needs')
    })

    it('shows a loading state instead of the empty message while previews load', async () => {
        setPreview([], { isLoading: true })
        const wrapper = await mountView()

        expect(wrapper.text()).toContain('Loading')
        expect(wrapper.text()).not.toContain('No tax entries to report.')
    })

    it('shows the empty message when nothing is loading and there are no rows', async () => {
        setPreview([])
        const wrapper = await mountView()

        expect(wrapper.text()).toContain('No tax entries to report.')
    })

    it('shows up to four decimals of the rate', async () => {
        setPreview([{ ...wealthRow, ratePct: 0.135 }])
        const wrapper = await mountView()

        expect(wrapper.findAll('.cost-table-row')[0].text()).toContain('0.135%')
    })

    it('names the main currency in the report header', async () => {
        const wrapper = await mountView()

        expect(wrapper.find('.cost-table-header').text()).toContain('CHF')
    })

    it('marks a row with unconverted amounts', async () => {
        setPreview([wealthRow, { ...incomeRow, partlyUnconverted: true }])
        const wrapper = await mountView()
        const rows = wrapper.findAll('.cost-table-row')

        expect(rows[0].find('.ti-alert-triangle').exists()).toBe(false)
        expect(rows[1].find('.ti-alert-triangle').exists()).toBe(true)
    })

    it('shows an error above the report when a preview fails', async () => {
        setPreview([wealthRow], { error: new Error('boom') })
        const wrapper = await mountView()

        expect(wrapper.text()).toContain('The tax preview could not be loaded completely')
    })

    it('lists the entries with their kind and rate mode', async () => {
        const wrapper = await mountView()
        const text = wrapper.find('.p-datatable').text()

        expect(text).toContain('Wealth tax')
        expect(text).toContain('Wealth')
        expect(text).toContain('Fixed')
        expect(text).toContain('Income')
        expect(text).toContain('Curve')
    })

    it('goes to the editor to create and to edit', async () => {
        const wrapper = await mountView()
        await wrapper
            .findAll('button')
            .find((b) => b.text() === 'New')!
            .trigger('click')
        expect(push).toHaveBeenCalledWith('/tax-simulator/new')

        await wrapper.find('button[aria-label="Edit"], button .ti-pencil').trigger('click')
        expect(push).toHaveBeenCalledWith('/tax-simulator/1')
    })

    it('deletes an entry after the confirmation and refreshes both queries', async () => {
        const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
        const wrapper = await mountView()

        await wrapper.find('.ti-trash').trigger('click')
        wrapper.findComponent(ConfirmDialog).vm.$emit('confirm')
        await flushPromises()

        expect(deleteCase).toHaveBeenCalledWith('tax-simulator', 1)
        const keys = invalidate.mock.calls.map(
            ([filters]) => (filters as { queryKey: unknown[] }).queryKey
        )
        expect(keys).toContainEqual(['tool-cases', 'tax-simulator'])
        expect(keys).toContainEqual(['tax-preview'])
    })
})
