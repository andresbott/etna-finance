import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import Button from 'primevue/button'
import Select from 'primevue/select'
import {
    getCase,
    listCases,
    updateCase,
    type CaseStudy,
    type RealEstateSimulatorParams
} from '@/lib/api/ToolsData'
import BuyVsRentSimulatorView from './BuyVsRentSimulatorView.vue'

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
    listCases: vi.fn(),
    uploadCaseAttachment: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
    deleteCaseAttachment: vi.fn()
}))

enableAutoUnmount(afterEach)

function storedCase<T>(toolType: string, params: T): CaseStudy<T> {
    return {
        id: 1,
        toolType,
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

// A buy-vs-rent case paying 2,000 of rent today
async function mountView() {
    vi.mocked(getCase).mockResolvedValue(
        storedCase('buy-vs-rent-simulator', { currentMonthlyRent: 2000 }) as never
    )
    vi.mocked(updateCase).mockResolvedValue(undefined as never)
    const wrapper = mount(BuyVsRentSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } }
    })
    await flushPromises()
    return wrapper
}

// Imports the real-estate case through the Import dialog
async function importCase(wrapper: VueWrapper, params: Partial<RealEstateSimulatorParams>) {
    const cs = storedCase('real-estate-simulator', params)
    vi.mocked(listCases).mockResolvedValue([cs] as never)
    await wrapper
        .findAll('button')
        .filter((button) => button.text() === 'Import')[0]
        .trigger('click')
    await flushPromises()
    wrapper.findComponent(Select).vm.$emit('update:modelValue', cs)
    await flushPromises()
    // The dialog's own Import button, after the page's
    const confirm = wrapper
        .findAllComponents(Button)
        .filter((button) => button.text() === 'Import')
        .at(-1)
    await confirm?.trigger('click')
    await flushPromises()
}

// The value in the input of the form field whose label starts with this text
function inputValue(wrapper: VueWrapper, label: string): string {
    const field = wrapper
        .findAll('.field')
        .find((f) => f.find('label').exists() && f.find('label').text().startsWith(label))
    const input = field?.find('input')
    return input?.exists() ? (input.element as HTMLInputElement).value : `no field "${label}"`
}

describe('BuyVsRentSimulatorView import from a real-estate case', () => {
    // The simulation picker follows media queries, which jsdom doesn't have
    beforeEach(() => {
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
    })
    afterEach(() => vi.unstubAllGlobals())

    it('takes the rent of a rental as the rent to compare with', async () => {
        const wrapper = await mountView()
        await importCase(wrapper, { isRental: true, monthlyRent: 2800 })
        expect(inputValue(wrapper, 'Current Monthly Rent')).toBe('2,800')
    })

    it('takes the rent a home you live in saves as the rent to compare with', async () => {
        const wrapper = await mountView()
        await importCase(wrapper, { isRental: false, monthlyRent: 3100 })
        expect(inputValue(wrapper, 'Current Monthly Rent')).toBe('3,100')
    })
})
