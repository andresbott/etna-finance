import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import InputNumber from 'primevue/inputnumber'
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

function savedParams(): PensionSimulatorParams {
    return (vi.mocked(updateCase).mock.calls[0][2] as { params: PensionSimulatorParams }).params
}

describe('PensionSimulatorView', () => {
    beforeEach(() => {
        vi.clearAllMocks()
    })

    it('shows the bridge and from-65 amounts of the plan', async () => {
        const params = normalizePensionParams({})
        const plan = computePensionPlan(params)
        const wrapper = await mountView({})
        expect(plan.feasible).toBe(true)
        expect(wrapper.get('[data-testid="bridge-amount"]').text()).toContain(
            fmt(plan.bridgeMonthly as number)
        )
        expect(wrapper.get('[data-testid="from65-amount"]').text()).toContain(
            fmt(plan.fromPensionMonthly)
        )
        expect(wrapper.text()).toContain("today's CHF")
    })

    it('updates the amounts when the stop age changes, without saving', async () => {
        const wrapper = await mountView({})
        const before = wrapper.get('[data-testid="from65-amount"]').text()
        numberInput(wrapper, 'stopAge').vm.$emit('update:modelValue', 60)
        await flushPromises()
        const plan = computePensionPlan({ ...normalizePensionParams({}), stopAge: 60 })
        const after = wrapper.get('[data-testid="from65-amount"]').text()
        expect(after).toContain(fmt(plan.fromPensionMonthly))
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
        expect(wrapper.find('[data-testid="bridge-amount"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="from65-amount"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="ahv-monthly"]').exists()).toBe(false)
        expect(wrapper.find('[data-testid="bvg-monthly"]').exists()).toBe(false)
        expect(wrapper.find('table').exists()).toBe(false)
    })

    it('shows a dash for the bridge amount when the stop age is 65', async () => {
        const wrapper = await mountView({ stopAge: 65 })
        expect(wrapper.get('[data-testid="bridge-amount"]').text()).toContain('—')
    })

    it('explains the 2nd pillar in a tooltip', async () => {
        const wrapper = await mountView({})
        const tip = wrapper.get('[data-testid="bvg-help"]').attributes('data-tooltip')
        expect(tip).toContain('vested benefits account')
        expect(tip).toContain('lump sum')
    })

    it('explains the fixed pension start in a tooltip', async () => {
        const wrapper = await mountView({})
        expect(wrapper.get('[data-testid="start-help"]').attributes('data-tooltip')).toBe(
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

    // A row holds the money of one year, so it names the age during that year;
    // the wealth is the snapshot at its end.
    it('labels the table rows with the age during the year', async () => {
        const wrapper = await mountView({})
        const firstCell = wrapper.findAll('tbody tr')[0].findAll('td')[0]
        expect(firstCell.text()).toBe('45')
        const headers = wrapper.findAll('thead th').map((th) => th.text())
        expect(headers[0]).toBe('Age')
        expect(headers[1]).toBe('Wealth at year end')
    })

    it('shows the first AHV payment in the row of age 65', async () => {
        const wrapper = await mountView({})
        const rows = wrapper.findAll('tbody tr').map((tr) => tr.findAll('td'))
        const ahvAt = (age: string) => rows.find((cells) => cells[0].text() === age)?.[2].text()
        expect(ahvAt('64')).toBe(fmt(0))
        expect(ahvAt('65')).not.toBe(fmt(0))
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

    it('shows rows that add up to the from-65 amount', async () => {
        const wrapper = await mountView({})
        const num = (id: string) =>
            Number(wrapper.get(`[data-testid="${id}"]`).text().replace(/,/g, ''))
        const parts = num('ahv-monthly') + num('bvg-monthly') + num('bucket-monthly')
        expect(Math.abs(parts - num('from65-amount'))).toBeLessThanOrEqual(1)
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
        expect(wrapper.get('[data-testid="bridge-amount"]').text()).toContain('—')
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
