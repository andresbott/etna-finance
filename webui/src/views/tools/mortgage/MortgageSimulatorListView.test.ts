import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import {
    listCases,
    createCase,
    deleteCase,
    type CaseStudy,
    type MortgageSimulatorParams
} from '@/lib/api/ToolsData'
import { defaultMortgageParams } from '@/lib/simulators/mortgage'
import MortgageSimulatorListView from './MortgageSimulatorListView.vue'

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
    params: Partial<MortgageSimulatorParams> = {}
): CaseStudy {
    return {
        id,
        toolType: 'mortgage-simulator',
        name,
        description: 'About it',
        expectedAnnualReturn: 0,
        params: params as Record<string, unknown>,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

async function mountWith(cases: CaseStudy[]) {
    vi.mocked(listCases).mockResolvedValue(cases)
    const wrapper = mount(MortgageSimulatorListView, {
        global: { plugins: [PrimeVue], directives: { tooltip: {} } }
    })
    await flushPromises()
    return wrapper
}

// PrimeVue renders dialogs into the body
async function clickInDialog(label: string) {
    const button = Array.from(document.body.querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === label
    )
    if (!button) throw new Error(`no dialog button "${label}"`)
    button.click()
    await flushPromises()
}

beforeEach(() => {
    vi.clearAllMocks()
    document.body.innerHTML = ''
})

describe('MortgageSimulatorListView', () => {
    it('lists the scenarios with the method and the amounts', async () => {
        const wrapper = await mountWith([
            storedCase(1, 'Bank'),
            storedCase(2, 'Private', { method: 'linear' }),
            storedCase(3, 'Insured', { lifeInsurance: 'fixed', lifeInsuranceMonthly: 40 })
        ])
        expect(listCases).toHaveBeenCalledWith('mortgage-simulator')
        const rows = wrapper.findAll('tbody tr').map((r) => r.findAll('td').map((c) => c.text()))
        expect(rows[0].slice(0, 5)).toEqual([
            'Bank',
            'About it',
            'Bank (annuity)',
            '500,000',
            '2,119.27'
        ])
        expect(rows[1].slice(2, 5)).toEqual(['Linear', '500,000', '2,500.00 → 1,668.45'])
        expect(rows[2][4]).toBe('2,159.27')
    })

    it('creates a scenario from the default values and opens it', async () => {
        vi.mocked(createCase).mockResolvedValue(storedCase(42, 'New one'))
        const wrapper = await mountWith([])
        expect(wrapper.text()).toContain('No scenarios yet.')
        await wrapper.find('button').trigger('click')
        await flushPromises()
        const input = document.body.querySelector('#mortgageName') as HTMLInputElement
        input.value = 'New one'
        input.dispatchEvent(new Event('input'))
        await flushPromises()
        await clickInDialog('Create')
        expect(createCase).toHaveBeenCalledWith('mortgage-simulator', {
            name: 'New one',
            description: '',
            expectedAnnualReturn: 0,
            params: defaultMortgageParams()
        })
        expect(push).toHaveBeenCalledWith('/mortgage-simulator/42')
    })

    it('duplicates a scenario under a free copy name', async () => {
        vi.mocked(createCase).mockResolvedValue(storedCase(3, 'Base (copy 2)'))
        const wrapper = await mountWith([
            storedCase(1, 'Base', { termYears: 10 }),
            storedCase(2, 'Base (copy)')
        ])
        await wrapper.find('.ti-copy').trigger('click')
        await flushPromises()
        await clickInDialog('Duplicate')
        expect(createCase).toHaveBeenCalledWith(
            'mortgage-simulator',
            expect.objectContaining({ name: 'Base (copy 2)', params: { termYears: 10 } })
        )
    })

    it('asks for confirmation before it deletes a scenario', async () => {
        vi.mocked(deleteCase).mockResolvedValue(undefined)
        const wrapper = await mountWith([storedCase(5, 'Base')])
        await wrapper.find('.ti-trash').trigger('click')
        await flushPromises()
        expect(deleteCase).not.toHaveBeenCalled()
        await clickInDialog('Ok')
        expect(deleteCase).toHaveBeenCalledWith('mortgage-simulator', 5)
    })

    it('opens the scenario when its row is clicked', async () => {
        const wrapper = await mountWith([storedCase(9, 'Base')])
        await wrapper.find('tbody tr').trigger('click')
        expect(push).toHaveBeenCalledWith('/mortgage-simulator/9')
    })
})
