import { describe, it, expect, vi, afterEach } from 'vitest'
import type { Component } from 'vue'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import { getCase, type CaseStudy } from '@/lib/api/ToolsData'
import RealEstateSimulatorView from './RealEstateSimulatorView.vue'
import BuyVsRentSimulatorView from './BuyVsRentSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
    // The page guards against leaving with unsaved changes, which SimulationEditorView.test.ts tests
    onBeforeRouteLeave: vi.fn(),
    onBeforeRouteUpdate: vi.fn()
}))

// The charts draw on a canvas, which jsdom doesn't have
vi.mock('vue-echarts', () => ({ default: { name: 'VChart', render: () => null } }))

vi.mock('@/lib/api/ToolsData', () => ({
    getCase: vi.fn(),
    createCase: vi.fn(),
    updateCase: vi.fn(),
    listCases: vi.fn(),
    uploadCaseAttachment: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
    deleteCaseAttachment: vi.fn()
}))

enableAutoUnmount(afterEach)

function mortgage(name: string, splitPct: number) {
    return { name, splitPct, interestRate: 1.5, termYears: 25, amortize: true }
}

function savedCase(params: Record<string, unknown>): CaseStudy {
    return {
        id: 1,
        toolType: 'simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

// Opens the view on a saved case with these params
async function mountWithCase(view: Component, params: Record<string, unknown>) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    const wrapper = mount(view, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } }
    })
    await flushPromises()
    return wrapper
}

// The input of the field with this label, one per mortgage
function mortgageInputs(wrapper: VueWrapper, label: string) {
    return wrapper
        .findAll('.mortgage-block .field')
        .filter((field) => field.find('label').exists() && field.find('label').text() === label)
        .map((field) => field.find('input'))
}

function shownSplits(wrapper: VueWrapper): number[] {
    return mortgageInputs(wrapper, 'Split (%)').map((input) => parseFloat(input.element.value))
}

function removeButtons(wrapper: VueWrapper) {
    return wrapper
        .findAll('.mortgage-block button')
        .filter((button) => button.find('.ti-trash').exists())
}

async function addMortgage(wrapper: VueWrapper) {
    await wrapper
        .findAll('button')
        .filter((button) => button.text() === 'Add Mortgage')[0]
        .trigger('click')
}

// Types a value and leaves the field, which is when the input commits it
async function typeInto(wrapper: VueWrapper, label: string, index: number, value: string) {
    const input = mortgageInputs(wrapper, label)[index]
    await input.setValue(value)
    await input.trigger('blur')
}

// Both simulators share the same mortgage section
describe.each([
    { name: 'RealEstateSimulatorView', view: RealEstateSimulatorView },
    { name: 'BuyVsRentSimulatorView', view: BuyVsRentSimulatorView }
])('$name mortgages', ({ view }) => {
    const oneMortgage = { mortgages: [mortgage('1st Mortgage', 100)] }
    const swissSplit = { mortgages: [mortgage('1st Mortgage', 66), mortgage('2nd Mortgage', 34)] }

    it('scales the splits back to 100% after a mortgage is removed', async () => {
        const wrapper = await mountWithCase(view, oneMortgage)
        await addMortgage(wrapper)
        await addMortgage(wrapper)
        expect(shownSplits(wrapper)).toEqual([33, 33, 34])

        await removeButtons(wrapper)[2].trigger('click')

        expect(shownSplits(wrapper)).toEqual([50, 50])
        expect(wrapper.text()).not.toContain('Split total')
    })

    it('restores the splits when an added mortgage is removed again', async () => {
        const wrapper = await mountWithCase(view, swissSplit)
        await addMortgage(wrapper)
        expect(shownSplits(wrapper)).toEqual([44, 23, 33])

        await removeButtons(wrapper)[2].trigger('click')

        expect(shownSplits(wrapper)).toEqual([66, 34])
    })

    it('only offers to remove a mortgage when there are two or more', async () => {
        const wrapper = await mountWithCase(view, oneMortgage)
        expect(removeButtons(wrapper)).toHaveLength(0)

        await addMortgage(wrapper)
        expect(removeButtons(wrapper)).toHaveLength(2)

        await removeButtons(wrapper)[1].trigger('click')
        expect(removeButtons(wrapper)).toHaveLength(0)
    })

    it('gives the other mortgage the rest when a split changes', async () => {
        const wrapper = await mountWithCase(view, swissSplit)

        await typeInto(wrapper, 'Split (%)', 0, '80')

        expect(shownSplits(wrapper)).toEqual([80, 20])
    })

    it('warns about what splits under 100% leave unfinanced', async () => {
        const wrapper = await mountWithCase(view, {
            purchasePrice: 1000000,
            cashEquity: 200000,
            additionalEquity: [],
            mortgages: [
                mortgage('1st Mortgage', 60),
                mortgage('2nd Mortgage', 20),
                mortgage('3rd Mortgage', 10)
            ]
        })

        // 10% of the 800,000 to finance
        expect(wrapper.text()).toMatch(
            /Split total: 90% \(should be 100%\) — \D*80.000 is not financed/
        )
    })

    it('caps the split at 100% when the principal typed is above the amount financed', async () => {
        const wrapper = await mountWithCase(view, {
            purchasePrice: 1000000,
            cashEquity: 200000,
            additionalEquity: [],
            mortgages: [mortgage('1st Mortgage', 50), mortgage('2nd Mortgage', 50)]
        })

        await typeInto(wrapper, 'Principal', 0, '5000000')

        expect(shownSplits(wrapper)).toEqual([100, 0])
    })
})
