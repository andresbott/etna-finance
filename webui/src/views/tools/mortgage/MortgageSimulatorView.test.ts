import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import InputNumber from 'primevue/inputnumber'
import Select from 'primevue/select'
import Slider from 'primevue/slider'
import {
    getCase,
    updateCase,
    type CaseStudy,
    type MortgageSimulatorParams
} from '@/lib/api/ToolsData'
import { defaultMortgageParams } from '@/lib/simulators/mortgage'
import MortgagePayments from './MortgagePayments.vue'
import MortgageSimulatorView from './MortgageSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
    onBeforeRouteLeave: vi.fn(),
    onBeforeRouteUpdate: vi.fn()
}))

// The charts draw on a canvas, which jsdom doesn't have
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/ToolsData', () => ({
    getCase: vi.fn(),
    createCase: vi.fn(),
    updateCase: vi.fn(),
    uploadCaseAttachment: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
    deleteCaseAttachment: vi.fn()
}))

enableAutoUnmount(afterEach)

const START = '2027-01-15'

function savedCase(params: Partial<MortgageSimulatorParams>): CaseStudy {
    return {
        id: 1,
        toolType: 'mortgage-simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params: { startDate: START, ...params },
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

async function mountView(params: Partial<MortgageSimulatorParams> = {}) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    vi.mocked(updateCase).mockResolvedValue(savedCase(params))
    const wrapper = mount(MortgageSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: {} } }
    })
    await flushPromises()
    return wrapper
}

type Wrapper = Awaited<ReturnType<typeof mountView>>

const text = (wrapper: Wrapper, testId: string) => wrapper.get(`[data-testid="${testId}"]`).text()

async function setNumber(wrapper: Wrapper, inputId: string, value: number | null) {
    const input = wrapper.findAllComponents(InputNumber).find((c) => c.props('inputId') === inputId)
    if (!input) throw new Error(`no input ${inputId}`)
    input.vm.$emit('update:modelValue', value)
    await flushPromises()
}

describe('MortgageSimulatorView', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        setActivePinia(createPinia())
        // jsdom has no matchMedia, which the dropdowns use, and no ResizeObserver, which the tabs use
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener() {},
            removeEventListener() {}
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

    it('has the settings with sliders and the two result tabs', async () => {
        const wrapper = await mountView()
        expect(wrapper.findAll('[role="tab"]').map((t) => t.text())).toEqual([
            'Overview',
            'Payments per month'
        ])
        expect(wrapper.findAllComponents(Slider)).toHaveLength(3)
    })

    it('shows the constant payment of the annuity', async () => {
        const wrapper = await mountView()
        expect(text(wrapper, 'monthly-payment')).toBe('2,119.27')
        expect(wrapper.find('[data-testid="last-payment"]').exists()).toBe(false)
    })

    it('shows the first and the last payment of the linear method', async () => {
        const wrapper = await mountView()
        wrapper.findAllComponents(Select)[0].vm.$emit('update:modelValue', 'linear')
        await flushPromises()
        expect(text(wrapper, 'monthly-payment')).toBe('2,500.00')
        expect(text(wrapper, 'last-payment')).toContain('1,668.45')
    })

    it('shows one row per month in the payments tab', async () => {
        const wrapper = await mountView({ termYears: 1, method: 'linear' })
        const rows = wrapper.findComponent(MortgagePayments).findAll('tbody tr')
        expect(rows).toHaveLength(12)
        expect(rows[0].findAll('td').map((c) => c.text())).toEqual([
            '1',
            '15/02/2027',
            '42,500.00',
            '833.33',
            '41,666.67',
            '458,333.33'
        ])
        expect(rows[11].findAll('td')[5].text()).toBe('0.00')
    })

    it('shows the life insurance only when the scenario has one', async () => {
        const wrapper = await mountView({ lifeInsuranceMonthly: 40 })
        expect(wrapper.find('[data-testid="uninsured-payment"]').exists()).toBe(false)

        wrapper.findAllComponents(Select)[1].vm.$emit('update:modelValue', 'fixed')
        await flushPromises()
        expect(text(wrapper, 'monthly-payment')).toBe('2,159.27')
        expect(text(wrapper, 'uninsured-payment')).toBe('2,119.27')
        expect(text(wrapper, 'total-insurance')).toBe('12,000')
        expect(wrapper.find('#lifeInsuranceMonthly').exists()).toBe(true)
        const cells = wrapper.findComponent(MortgagePayments).findAll('tbody tr')[0].findAll('td')
        expect(cells.slice(5, 7).map((c) => c.text())).toEqual(['40.00', '2,159.27'])

        wrapper.findAllComponents(Select)[1].vm.$emit('update:modelValue', 'percent')
        await flushPromises()
        expect(text(wrapper, 'monthly-payment')).toBe('2,244.27')
        expect(wrapper.find('#lifeInsurancePct').exists()).toBe(true)
        expect(wrapper.find('#lifeInsuranceMonthly').exists()).toBe(false)
    })

    it('splits the years of the chart into principal and interest', async () => {
        const wrapper = await mountView({ termYears: 2 })
        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            series: { name: string; data: number[] }[]
            tooltip: { formatter: (items: { dataIndex: number }[]) => string }
        }
        expect(option.series.map((s) => s.name)).toEqual(['Principal', 'Interest'])
        expect(option.series[0].data).toHaveLength(2)
        expect(option.tooltip.formatter([{ dataIndex: 1 }])).toContain('Year <strong>2</strong>')
    })

    it('saves the changed values, and a cleared field as 0', async () => {
        const wrapper = await mountView()
        await setNumber(wrapper, 'termYears', 10)
        await setNumber(wrapper, 'interestRatePct', null)
        const save = wrapper.findAll('button').find((b) => b.text() === 'Save')
        await save?.trigger('click')
        await flushPromises()
        expect(updateCase).toHaveBeenCalledWith('mortgage-simulator', 1, {
            name: 'Saved case',
            description: '',
            expectedAnnualReturn: 0,
            params: {
                ...defaultMortgageParams(),
                startDate: START,
                termYears: 10,
                interestRatePct: 0
            }
        })
    })

    it('shows the shortest term in a cleared term field', async () => {
        const wrapper = await mountView()
        await setNumber(wrapper, 'termYears', null)
        expect(wrapper.get<HTMLInputElement>('#termYears').element.value).toBe('0.5')
    })

    it('shows an effective rate of 0 without a minus sign', async () => {
        const wrapper = await mountView({
            loanAmount: 12_000,
            interestRatePct: 0,
            termYears: 1
        })
        expect(text(wrapper, 'effective-rate')).toBe('0.00 %')
    })

    it('loads the other scenario when the id changes', async () => {
        const wrapper = await mountView()
        vi.mocked(getCase).mockResolvedValue({ ...savedCase({ interestRatePct: 0 }), id: 2 })
        await wrapper.setProps({ caseId: 2 })
        await flushPromises()
        expect(getCase).toHaveBeenLastCalledWith('mortgage-simulator', 2)
        expect(text(wrapper, 'total-interest')).toBe('0')
    })
})
