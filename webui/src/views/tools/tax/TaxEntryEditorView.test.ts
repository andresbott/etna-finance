import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { h, ref } from 'vue'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import { createPinia } from 'pinia'
import { getBalanceSeries, getMonthlyIncome } from '@/lib/api/report'
import { getCase, updateCase, createCase } from '@/lib/api/ToolsData'
import TaxEntryEditorView from './TaxEntryEditorView.vue'
import TaxCurveHelperDialog from './TaxCurveHelperDialog.vue'

vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/composables/useAccounts', () => ({
    useAccounts: () => ({
        accounts: ref([
            { id: 1, name: 'Bank', accounts: [{ id: 7, name: 'Checking' }] },
            { id: 2, name: 'Broker', accounts: [{ id: 8, name: 'Depot' }] }
        ])
    })
}))

vi.mock('@/lib/api/ToolsData', () => ({
    getCase: vi.fn(),
    createCase: vi.fn(),
    updateCase: vi.fn()
}))

vi.mock('@/lib/api/report', () => ({
    getBalanceSeries: vi.fn(),
    getMonthlyIncome: vi.fn()
}))

enableAutoUnmount(afterEach)

const List = { setup: () => () => h('div', 'list') }

const params = {
    kind: 'wealth',
    accountIds: [7],
    allowance: 1000,
    rateMode: 'curve',
    fixedRatePct: 0,
    curve: { topRatePct: 12, midpoint: 100000, steepness: 2 }
}

// A flat balance: the same raw amount with or without extrapolation
const flatPoint = {
    date: '2026-01-01',
    nativeBalance: 100000,
    mainCurrencyBalance: 100000,
    hasUnconvertedAmounts: false
}

beforeEach(() => {
    vi.mocked(getBalanceSeries).mockReset()
    vi.mocked(getBalanceSeries).mockResolvedValue({
        accounts: { 7: Array.from({ length: 13 }, () => flatPoint) }
    } as never)
    vi.mocked(getMonthlyIncome).mockReset()
    vi.mocked(getMonthlyIncome).mockResolvedValue([])
    vi.mocked(getCase).mockResolvedValue({ id: 3, name: 'Wealth tax', params } as never)
    vi.mocked(updateCase).mockReset()
    vi.mocked(updateCase).mockResolvedValue({} as never)
    vi.mocked(createCase).mockReset()
})

async function openEditor(path = '/tax-simulator/3') {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/tax-simulator', component: List },
            { path: '/tax-simulator/new', component: TaxEntryEditorView },
            { path: '/tax-simulator/:id', component: TaxEntryEditorView }
        ]
    })
    router.push(path)
    await router.isReady()
    const wrapper = mount(
        { setup: () => () => h(RouterView) },
        {
            global: {
                plugins: [
                    router,
                    PrimeVue,
                    createPinia(),
                    [VueQueryPlugin, { queryClient: new QueryClient() }]
                ],
                stubs: { TaxCurveHelperDialog: true }
            }
        }
    )
    await flushPromises()
    return { router, wrapper }
}

const field = (wrapper: VueWrapper, id: string) => wrapper.find<HTMLInputElement>(`#${id}`)

async function typeNumber(wrapper: VueWrapper, id: string, value: string) {
    const input = field(wrapper, id)
    await input.setValue(value)
    await input.trigger('blur')
}

const saveButton = (wrapper: VueWrapper) =>
    wrapper.findAll('button').find((b) => b.text() === 'Save')!

describe('TaxEntryEditorView', () => {
    it('loads a case and fills the fields', async () => {
        const { wrapper } = await openEditor()
        expect(field(wrapper, 'taxName').element.value).toBe('Wealth tax')
        expect(field(wrapper, 'taxAllowance').element.value).toBe('1,000')
        expect(field(wrapper, 'taxMidpoint').element.value).toBe('100,000')
        expect(field(wrapper, 'taxSteepness').element.value).toBe('2')
    })

    it('labels the allowance by kind', async () => {
        const { wrapper } = await openEditor()
        expect(wrapper.text()).toContain('Free margin')
        await wrapper
            .findAll('[role="radio"], button')
            .find((b) => b.text() === 'Income')!
            .trigger('click')
        expect(wrapper.text()).toContain('Deductions')
        expect(wrapper.text()).not.toContain('Free margin')
    })

    it('hides the form until the entry has loaded', async () => {
        let resolveCase: (value: unknown) => void = () => {}
        vi.mocked(getCase).mockReturnValue(
            new Promise((resolve) => {
                resolveCase = resolve
            }) as never
        )
        const { wrapper } = await openEditor()
        expect(wrapper.text()).toContain('Loading...')
        expect(field(wrapper, 'taxName').exists()).toBe(false)
        expect(wrapper.findAll('button').some((b) => b.text() === 'Save')).toBe(false)

        resolveCase({ id: 3, name: 'Wealth tax', params })
        await flushPromises()
        expect(wrapper.text()).not.toContain('Loading...')
        expect(field(wrapper, 'taxName').element.value).toBe('Wealth tax')
        expect(wrapper.text()).toContain('Free margin')
    })

    it('moves the free margin with the slider', async () => {
        const { wrapper } = await openEditor()
        const slider = wrapper.findComponent({ name: 'Slider' })
        expect(slider.props('modelValue')).toBe(1000)
        expect(slider.props('max')).toBe(500000)
        slider.vm.$emit('update:modelValue', 20000)
        await flushPromises()
        expect(field(wrapper, 'taxAllowance').element.value).toBe('20,000')
    })

    it('disables Save when the curve is invalid', async () => {
        const { wrapper } = await openEditor()
        expect(saveButton(wrapper).element.disabled).toBe(false)
        await typeNumber(wrapper, 'taxSteepness', '0')
        expect(saveButton(wrapper).element.disabled).toBe(true)
        expect(wrapper.text()).toContain('Steepness must be above 0')
    })

    it('saves the params with updateCase and returns to the list', async () => {
        const { wrapper, router } = await openEditor()
        await saveButton(wrapper).trigger('click')
        await flushPromises()
        expect(updateCase).toHaveBeenCalledWith('tax-simulator', 3, {
            name: 'Wealth tax',
            description: '',
            expectedAnnualReturn: 0,
            params
        })
        expect(router.currentRoute.value.path).toBe('/tax-simulator')
    })

    it('hides the form and cannot save when the load fails', async () => {
        vi.mocked(getCase).mockRejectedValue(new Error('network'))
        const { wrapper } = await openEditor()
        expect(wrapper.text()).toContain('The entry could not be loaded')
        expect(wrapper.find('#taxName').exists()).toBe(false)
        expect(wrapper.findAll('button').some((b) => b.text() === 'Save')).toBe(false)
        expect(updateCase).not.toHaveBeenCalled()
        expect(createCase).not.toHaveBeenCalled()
    })

    it('creates a new entry with createCase and never loads', async () => {
        vi.mocked(getCase).mockClear()
        vi.mocked(createCase).mockResolvedValue({} as never)
        const { wrapper, router } = await openEditor('/tax-simulator/new')
        await field(wrapper, 'taxName').setValue('My tax')
        await saveButton(wrapper).trigger('click')
        await flushPromises()
        expect(getCase).not.toHaveBeenCalled()
        expect(createCase).toHaveBeenCalledWith(
            'tax-simulator',
            expect.objectContaining({ name: 'My tax' })
        )
        expect(updateCase).not.toHaveBeenCalled()
        expect(router.currentRoute.value.path).toBe('/tax-simulator')
    })

    it('shows a save error and stays on the page', async () => {
        vi.mocked(updateCase).mockRejectedValue(new Error('boom'))
        const { wrapper, router } = await openEditor()
        await saveButton(wrapper).trigger('click')
        await flushPromises()
        expect(wrapper.text()).toContain('The entry could not be saved')
        expect(router.currentRoute.value.path).toBe('/tax-simulator/3')
    })

    it('fills the curve fields from the helper', async () => {
        const { wrapper } = await openEditor()
        wrapper
            .findComponent(TaxCurveHelperDialog)
            .vm.$emit('apply', { topRatePct: 11, midpoint: 250000, steepness: 1.5 })
        await flushPromises()
        expect(field(wrapper, 'taxTopRate').element.value).toBe('11')
        expect(field(wrapper, 'taxMidpoint').element.value).toBe('250,000')
        expect(field(wrapper, 'taxSteepness').element.value).toBe('1.5')
    })

    describe('preview', () => {
        const rateModeButton = (wrapper: VueWrapper, label: string) =>
            wrapper.findAll('[role="radio"], button').find((b) => b.text() === label)!

        it('shows the tax for a fixed rate', async () => {
            const { wrapper } = await openEditor()
            await rateModeButton(wrapper, 'Fixed').trigger('click')
            await typeNumber(wrapper, 'taxFixedRate', '10')
            await flushPromises()
            // (100,000 - 1,000) taxed at 10%
            expect(wrapper.text()).toContain('99,000.00')
            expect(wrapper.text()).toContain('10%')
            expect(wrapper.text()).toContain('9,900.00')
        })

        it('updates when the rate changes, without a new fetch', async () => {
            const { wrapper } = await openEditor()
            await rateModeButton(wrapper, 'Fixed').trigger('click')
            await typeNumber(wrapper, 'taxFixedRate', '10')
            await flushPromises()
            expect(wrapper.text()).toContain('9,900.00')
            const calls = vi.mocked(getBalanceSeries).mock.calls.length
            await typeNumber(wrapper, 'taxFixedRate', '20')
            await flushPromises()
            expect(wrapper.text()).toContain('19,800.00')
            expect(wrapper.text()).not.toContain('9,900.00')
            expect(vi.mocked(getBalanceSeries).mock.calls.length).toBe(calls)
        })

        it('shows a hint when no accounts are selected', async () => {
            vi.mocked(getCase).mockResolvedValue({
                id: 3,
                name: 'Wealth tax',
                params: { ...params, accountIds: [] }
            } as never)
            const { wrapper } = await openEditor()
            expect(wrapper.text()).toContain('Select at least one account')
            expect(wrapper.text()).not.toContain('Taxed base')
            expect(getBalanceSeries).not.toHaveBeenCalled()
        })
    })
})
