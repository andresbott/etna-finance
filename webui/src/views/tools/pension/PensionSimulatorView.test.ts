import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import InputNumber from 'primevue/inputnumber'
import Slider from 'primevue/slider'
import Dialog from 'primevue/dialog'
import {
    getCase,
    updateCase,
    type CaseStudy,
    type PensionSimulatorParams
} from '@/lib/api/ToolsData'
import {
    computePensionPlan,
    defaultPensionParams,
    normalizePensionParams
} from '@/lib/simulators/pension'
import PensionSimulatorView from './PensionSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
    // The page guards against leaving with unsaved changes, which SimulationEditorView.test.ts tests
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

function savedCase(params: Partial<PensionSimulatorParams>): CaseStudy {
    return {
        id: 1,
        toolType: 'pension-simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params: params as Record<string, unknown>,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

// Records the text of each v-tooltip, so a test can read it
const tooltip = {
    mounted(el: HTMLElement, binding: { value: unknown }) {
        el.setAttribute('data-tooltip', String(binding.value))
    }
}

async function mountView(params: Partial<PensionSimulatorParams>) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    vi.mocked(updateCase).mockResolvedValue(savedCase(params) as never)
    const wrapper = mount(PensionSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip } }
    })
    await flushPromises()
    return wrapper
}

function fmt(n: number): string {
    return new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 }).format(n)
}

function numberInput(wrapper: Awaited<ReturnType<typeof mountView>>, inputId: string) {
    const found = wrapper.findAllComponents(InputNumber).find((c) => c.props('inputId') === inputId)
    if (!found) throw new Error(`no input ${inputId}`)
    return found
}

async function save(wrapper: Awaited<ReturnType<typeof mountView>>) {
    await wrapper
        .findAll('button')
        .filter((button) => button.text() === 'Save')[0]
        .trigger('click')
    await flushPromises()
}

// Clicks a "?" icon and returns the help dialog it opens; the dialog renders into document.body
async function openHelp(wrapper: Awaited<ReturnType<typeof mountView>>, testId: string) {
    await wrapper.get(`[data-testid="${testId}"]`).trigger('click')
    await flushPromises()
    const dialog = wrapper.findAllComponents(Dialog).find((d) => d.props('visible'))
    if (!dialog) throw new Error(`no dialog opened by ${testId}`)
    return dialog
}

function savedParams(): PensionSimulatorParams {
    return (vi.mocked(updateCase).mock.calls[0][2] as { params: PensionSimulatorParams }).params
}

describe('PensionSimulatorView', () => {
    afterEach(() => vi.unstubAllGlobals())

    beforeEach(() => {
        vi.clearAllMocks()
        // jsdom has no ResizeObserver, which the tabs use
        vi.stubGlobal(
            'ResizeObserver',
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            }
        )
    })

    it('shows one monthly budget and what the buckets pay in the bridge years', async () => {
        const params = normalizePensionParams({})
        const plan = computePensionPlan(params)
        const wrapper = await mountView({})
        expect(plan.feasible).toBe(true)
        expect(wrapper.get('[data-testid="budget-amount"]').text()).toContain(
            fmt(plan.monthlyBudget)
        )
        expect(wrapper.get('[data-testid="bucket-bridge"]').text()).toContain(
            fmt(plan.bucketMonthlyBridge as number)
        )
        expect(wrapper.text()).toContain("today's CHF")
    })

    it('updates the amounts when the stop age changes, without saving', async () => {
        const wrapper = await mountView({})
        const before = wrapper.get('[data-testid="budget-amount"]').text()
        numberInput(wrapper, 'stopAge').vm.$emit('update:modelValue', 60)
        await flushPromises()
        const plan = computePensionPlan({ ...normalizePensionParams({}), stopAge: 60 })
        const after = wrapper.get('[data-testid="budget-amount"]').text()
        expect(after).toContain(fmt(plan.monthlyBudget))
        expect(after).not.toBe(before)
        expect(updateCase).not.toHaveBeenCalled()
    })

    it('saves the current params with an expected return of 0', async () => {
        const wrapper = await mountView({})
        numberInput(wrapper, 'stopAge').vm.$emit('update:modelValue', 60)
        await flushPromises()
        await save(wrapper)
        expect(updateCase).toHaveBeenCalledWith(
            'pension-simulator',
            1,
            expect.objectContaining({
                expectedAnnualReturn: 0,
                params: { ...defaultPensionParams(), stopAge: 60 }
            })
        )
    })

    it('shows only the message when the plan is not feasible', async () => {
        const wrapper = await mountView({ bufferAmount: 1_000_000_000 })
        expect(computePensionPlan(normalizePensionParams({ bufferAmount: 1e9 })).feasible).toBe(
            false
        )
        expect(wrapper.text()).toContain(
            'Your wealth does not last until the target age with the chosen buffer.'
        )
        expect(wrapper.find('[data-testid="budget-amount"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="bucket-bridge"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="ahv-monthly"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="bvg-monthly"]').exists()).toBe(false)
        expect(wrapper.find('table').exists()).toBe(false)
    })

    it('hides the bridge row when the stop age is 65', async () => {
        const wrapper = await mountView({ stopAge: 65 })
        expect(wrapper.find('[data-testid="bucket-bridge"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="budget-amount"]').exists()).toBe(true)
    })

    it('explains the 2nd pillar in a help dialog', async () => {
        const wrapper = await mountView({})
        const dialog = await openHelp(wrapper, 'bvg-help')
        expect(dialog.props('header')).toBe('2nd pillar')
        expect(document.body.textContent).toContain('vested benefits account')
        expect(document.body.textContent).toContain('lump sum')
    })

    it('explains the 2nd pillar interest in a help dialog', async () => {
        const wrapper = await mountView({})
        const dialog = await openHelp(wrapper, 'bvg-interest-help')
        expect(dialog.props('header')).toBe('Yearly interest')
        expect(document.body.textContent).toContain('pension fund statement')
        expect(document.body.textContent).toContain('also after the stop age')
    })

    it('explains the conversion rate in a help dialog', async () => {
        const wrapper = await mountView({})
        const dialog = await openHelp(wrapper, 'bvg-conversion-help')
        expect(dialog.props('header')).toBe('Conversion rate')
        expect(document.body.textContent).toContain('500,000 × 5.4 %')
        expect(document.body.textContent).toContain('6.8 %')
    })

    it('explains the fixed pension start in a help dialog', async () => {
        const wrapper = await mountView({})
        const dialog = await openHelp(wrapper, 'start-help')
        expect(dialog.props('header')).toBe('Pension start')
        expect(document.body.textContent).toContain(
            'Early or late pension start is not covered yet.'
        )
    })

    it('names the ages of the shaded phases on the category axis', async () => {
        const wrapper = await mountView({})
        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            xAxis: { data: string[] }
            series: { markArea: { data: { xAxis: string }[][] } }[]
        }
        const bounds = option.series[0].markArea.data.map((pair) => pair.map((b) => b.xAxis))
        const last = option.xAxis.data[option.xAxis.data.length - 1]
        // Each point is the wealth at the end of the year, so the last one sits at the target age
        expect(last).toBe('90')
        expect(option.xAxis.data[0]).toBe('46')
        expect(bounds).toEqual([
            ['55', '65'],
            ['65', last]
        ])
        for (const name of bounds.flat()) expect(option.xAxis.data).toContain(name)
    })

    it('starts the bridge area at the first point when the stop age is the age today', async () => {
        const wrapper = await mountView({ ageToday: 50, stopAge: 50 })
        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            xAxis: { data: string[] }
            series: { markArea: { data: { xAxis: string }[][] } }[]
        }
        const bounds = option.series[0].markArea.data.map((pair) => pair.map((b) => b.xAxis))
        expect(bounds[0][0]).toBe('51')
        expect(option.xAxis.data).toContain('51')
    })

    // The chart tooltip replaces the yearly table: a point is the wealth at the end of a year,
    // and the tooltip also shows the money of that year.
    it('shows the money of the year in the chart tooltip, and no table', async () => {
        const wrapper = await mountView({})
        expect(wrapper.find('table').exists()).toBe(false)
        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            tooltip: { formatter: (items: { dataIndex: number }[]) => string }
        }
        const years = computePensionPlan(normalizePensionParams({})).years
        const at65 = years.findIndex((y) => y.age === 65)
        const tip = option.tooltip.formatter([{ dataIndex: at65 }])
        expect(tip).toContain('Age <strong>65 → 66</strong>')
        expect(tip).toContain(`Wealth at year end: ${fmt(years[at65].wealth)}`)
        expect(tip).toContain(`AHV: ${fmt(years[at65].ahv)}`)
        expect(tip).toContain(`2nd pillar: ${fmt(years[at65].bvg)}`)
        expect(tip).toContain(`Spending: ${fmt(years[at65].spending)}`)

        const at60 = years.findIndex((y) => y.age === 60)
        expect(option.tooltip.formatter([{ dataIndex: at60 }])).toContain(
            `AHV contribution: ${fmt(years[at60].ahvContribution)}`
        )
    })

    it('groups the parameters in the tabs Basic, Wealth and Pensions', async () => {
        const wrapper = await mountView({})
        const tabs = wrapper.findAll('[role="tab"]').map((t) => t.text())
        expect(tabs).toEqual(['Basic', 'Wealth', 'Pensions'])
    })

    it('has a slider for the ages and for the value and return of each bucket', async () => {
        const wrapper = await mountView({})
        const labels = wrapper
            .findAllComponents(Slider)
            .map((s) => String(s.props('ariaLabelledby')))
        for (const id of [
            'ageTodayLabel',
            'stopAgeLabel',
            'bucketValueLabel0',
            'bucketReturnLabel0'
        ])
            expect(labels).toContain(id)
    })

    it('has a slider for each field of the pensions tab', async () => {
        const wrapper = await mountView({})
        const labels = wrapper
            .findAllComponents(Slider)
            .map((s) => String(s.props('ariaLabelledby')))
        for (const id of [
            'ahvAverageIncomeLabel',
            'ahvYearsSoFarLabel',
            'bvgSavingsLabel',
            'bvgYearlyContributionLabel',
            'bvgInterestPctLabel',
            'bvgConversionRatePctLabel'
        ])
            expect(labels).toContain(id)
    })

    it('has a slider for the monthly savings and the buffer', async () => {
        const wrapper = await mountView({})
        const labels = wrapper
            .findAllComponents(Slider)
            .map((s) => String(s.props('ariaLabelledby')))
        expect(labels).toContain('monthlySavingsLabel')
        expect(labels).toContain('bufferAmountLabel')
    })

    it('explains the monthly savings in a help dialog', async () => {
        const wrapper = await mountView({})
        const dialog = await openHelp(wrapper, 'savings-help')
        expect(dialog.props('header')).toBe('Savings per month until stop age')
        const text = document.body.textContent
        expect(text).toContain('until the stop age')
        expect(text).toContain('in proportion to their size')
        expect(text).toContain('inflation')
    })

    it('moves the age today with its slider', async () => {
        const wrapper = await mountView({})
        const slider = wrapper
            .findAllComponents(Slider)
            .find((s) => s.props('ariaLabelledby') === 'ageTodayLabel')
        if (!slider) throw new Error('no slider for the age today')
        slider.vm.$emit('update:modelValue', 50)
        await flushPromises()
        expect(numberInput(wrapper, 'ageToday').props('modelValue')).toBe(50)
    })

    it('uses 0 for a cleared field instead of the example value', async () => {
        const wrapper = await mountView({})
        numberInput(wrapper, 'bvgSavings').vm.$emit('update:modelValue', null)
        await flushPromises()
        await save(wrapper)
        expect(savedParams().bvgSavings).toBe(0)
    })

    it('says the result is an estimate', async () => {
        const feasible = await mountView({})
        const note = "Estimate for planning in today's CHF. Not financial advice. No taxes."
        expect(feasible.text()).toContain(note)
        const infeasible = await mountView({ bufferAmount: 1_000_000_000 })
        expect(infeasible.text()).toContain(note)
    })

    it('shows rows from 65 that add up to the budget', async () => {
        const wrapper = await mountView({})
        const num = (id: string) =>
            Number(wrapper.get(`[data-testid="${id}"]`).text().replace(/,/g, ''))
        const parts = num('ahv-monthly') + num('bvg-monthly') + num('bucket-at65')
        expect(Math.abs(parts - num('budget-amount'))).toBeLessThanOrEqual(1)
        const plan = computePensionPlan(normalizePensionParams({}))
        expect(wrapper.get('[data-testid="ahv-monthly"]').text()).toBe(
            fmt((plan.ahvMonthly * 13) / 12)
        )
        expect(wrapper.text()).toContain('incl. 13th pension spread over the year')
    })

    it('raises the stop age to the age today when the age today passes it', async () => {
        const wrapper = await mountView({})
        numberInput(wrapper, 'ageToday').vm.$emit('update:modelValue', 60)
        await flushPromises()
        expect(numberInput(wrapper, 'stopAge').props('modelValue')).toBe(60)
        numberInput(wrapper, 'ageToday').vm.$emit('update:modelValue', 50)
        await flushPromises()
        expect(numberInput(wrapper, 'stopAge').props('modelValue')).toBe(60)
    })

    it('shows the AHV contribution of the bridge years, and hides it without a bridge', async () => {
        const params = normalizePensionParams({})
        const bridge = computePensionPlan(params).years.filter((y) => y.age >= 55 && y.age < 65)
        const total = bridge.reduce((s, y) => s + y.ahvContribution, 0)
        const wrapper = await mountView({})
        const text = wrapper.get('[data-testid="ahv-contribution"]').text()
        expect(total).toBeGreaterThan(0)
        expect(text).toContain(fmt(total))
        expect(text).toContain(fmt(total / bridge.length))

        const none = await mountView({ stopAge: 65 })
        expect(none.find('[data-testid="ahv-contribution"]').exists()).toBe(false)
        const infeasible = await mountView({ bufferAmount: 1_000_000_000 })
        expect(infeasible.find('[data-testid="ahv-contribution"]').exists()).toBe(false)
    })

    it('loads the other case when the id changes', async () => {
        const wrapper = await mountView({})
        vi.mocked(getCase).mockResolvedValue({ ...savedCase({ stopAge: 65 }), id: 2 })
        await wrapper.setProps({ caseId: 2 })
        await flushPromises()
        expect(getCase).toHaveBeenLastCalledWith('pension-simulator', 2)
        expect(wrapper.find('[data-testid="bucket-bridge"]').exists()).toBe(false)
    })

    it('adds and removes bucket rows', async () => {
        const wrapper = await mountView({})
        await wrapper.get('[data-testid="add-bucket"]').trigger('click')
        await wrapper.get('[data-testid="remove-bucket-0"]').trigger('click')
        await wrapper.get('[data-testid="remove-bucket-0"]').trigger('click')
        await save(wrapper)
        const buckets = savedParams().buckets
        expect(buckets).toHaveLength(2)
        expect(buckets[0].name).toBe('Cash')
    })
})
