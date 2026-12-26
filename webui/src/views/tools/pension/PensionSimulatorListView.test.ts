import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import {
    listCases,
    createCase,
    deleteCase,
    type CaseStudy,
    type PensionSimulatorParams
} from '@/lib/api/ToolsData'
import { computePensionPlan, defaultPensionParams } from '@/lib/simulators/pension'
import PensionSimulatorListView from './PensionSimulatorListView.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({
    useRouter: () => ({ push })
}))

vi.mock('@/lib/api/ToolsData', () => ({
    listCases: vi.fn(),
    createCase: vi.fn(),
    deleteCase: vi.fn(),
    getCaseAttachmentUrl: vi.fn()
}))

enableAutoUnmount(afterEach)

function storedCase(
    id: number,
    name: string,
    params: Partial<PensionSimulatorParams>,
    description = ''
): CaseStudy {
    return {
        id,
        toolType: 'pension-simulator',
        name,
        description,
        expectedAnnualReturn: 0,
        params: params as Record<string, unknown>,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

// Retires at 65 with no savings at all: nothing to live on, so the plan is not feasible
const INFEASIBLE: Partial<PensionSimulatorParams> = {
    ageToday: 64,
    stopAge: 65,
    buckets: [{ name: 'Cash', value: 0, returnPct: 0 }],
    monthlySavings: 0,
    ahvAverageIncome: 0,
    bvgSavings: 0,
    bvgYearlyContribution: 0,
    bufferAmount: 1_000_000
}

async function mountWith(cases: CaseStudy[]) {
    vi.mocked(listCases).mockResolvedValue(cases as never)
    const wrapper = mount(PensionSimulatorListView, {
        global: { plugins: [PrimeVue], directives: { tooltip: {} } }
    })
    await flushPromises()
    return wrapper
}

function buttonByLabel(wrapper: Awaited<ReturnType<typeof mountWith>>, label: string) {
    const button = wrapper.findAll('button').find((b) => b.text() === label)
    if (!button) throw new Error(`no button "${label}"`)
    return button
}

// PrimeVue renders dialogs into the body
function dialogButton(label: string) {
    const button = Array.from(document.body.querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === label
    )
    if (!button) throw new Error(`no dialog button "${label}"`)
    return button as HTMLButtonElement
}

beforeEach(() => {
    vi.clearAllMocks()
    document.body.innerHTML = ''
})

describe('PensionSimulatorListView', () => {
    it('lists the scenarios with name, description and the monthly budget', async () => {
        const params = defaultPensionParams()
        const plan = computePensionPlan(params)
        expect(plan.feasible).toBe(true)
        const wrapper = await mountWith([storedCase(7, 'Base', params, 'My base case')])
        expect(listCases).toHaveBeenCalledWith('pension-simulator')
        const row = wrapper.findAll('tbody tr')[0].text()
        expect(row).toContain('Base')
        expect(row).toContain('My base case')
        expect(row).toContain(
            new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 }).format(plan.monthlyBudget)
        )
        expect(wrapper.findAll('thead th').map((th) => th.text())).toContain(
            "Monthly budget (today's CHF)"
        )
    })

    it('shows a dash instead of the amount when the plan is not feasible', async () => {
        const wrapper = await mountWith([storedCase(1, 'Broke', INFEASIBLE)])
        expect(computePensionPlan({ ...defaultPensionParams(), ...INFEASIBLE }).feasible).toBe(
            false
        )
        const cells = wrapper.findAll('tbody tr')[0].findAll('td')
        expect(cells[2].text()).toBe('—')
    })

    it('creates a scenario from the default parameters and opens it', async () => {
        vi.mocked(createCase).mockResolvedValue(storedCase(42, 'New one', {}) as never)
        const wrapper = await mountWith([])
        await buttonByLabel(wrapper, 'New scenario').trigger('click')
        await flushPromises()
        const input = document.body.querySelector('#pensionName') as HTMLInputElement
        input.value = 'New one'
        input.dispatchEvent(new Event('input'))
        const desc = document.body.querySelector('#pensionDesc') as HTMLInputElement
        desc.value = 'About it'
        desc.dispatchEvent(new Event('input'))
        await flushPromises()
        dialogButton('Create').click()
        await flushPromises()
        expect(createCase).toHaveBeenCalledWith('pension-simulator', {
            name: 'New one',
            description: 'About it',
            expectedAnnualReturn: 0,
            params: defaultPensionParams()
        })
        expect(push).toHaveBeenCalledWith('/pension-simulator/42')
    })

    it('duplicates a scenario with the same parameters under a copy name', async () => {
        const params = { ...defaultPensionParams(), stopAge: 60 }
        vi.mocked(createCase).mockResolvedValue(storedCase(2, 'Base (copy)', params) as never)
        const wrapper = await mountWith([storedCase(1, 'Base', params, 'desc')])
        await wrapper.find('.ti-copy').trigger('click')
        await flushPromises()
        dialogButton('Duplicate').click()
        await flushPromises()
        expect(createCase).toHaveBeenCalledWith('pension-simulator', {
            name: 'Base (copy)',
            description: 'desc',
            expectedAnnualReturn: 0,
            params
        })
    })

    it('asks for confirmation before it deletes a scenario', async () => {
        vi.mocked(deleteCase).mockResolvedValue(undefined as never)
        const wrapper = await mountWith([storedCase(5, 'Base', defaultPensionParams())])
        await wrapper.find('.ti-trash').trigger('click')
        await flushPromises()
        expect(deleteCase).not.toHaveBeenCalled()
        expect(document.body.textContent).toContain('Are you sure')
        dialogButton('Ok').click()
        await flushPromises()
        expect(deleteCase).toHaveBeenCalledWith('pension-simulator', 5)
    })

    it('opens the scenario when its row is clicked', async () => {
        const wrapper = await mountWith([storedCase(9, 'Base', defaultPensionParams())])
        await wrapper.findAll('tbody tr')[0].trigger('click')
        expect(push).toHaveBeenCalledWith('/pension-simulator/9')
    })
})
