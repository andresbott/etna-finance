import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import Slider from 'primevue/slider'
import { getCase, type CaseStudy } from '@/lib/api/ToolsData'
import BondsSimulatorView from './BondsSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
    // The page guards against leaving with unsaved changes, which SimulationEditorView.test.ts tests
    onBeforeRouteLeave: vi.fn(),
    onBeforeRouteUpdate: vi.fn()
}))

// The chart draws on a canvas, which jsdom doesn't have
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

function savedCase(params: Record<string, unknown>): CaseStudy {
    return {
        id: 1,
        toolType: 'bonds-simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

async function mountWithCase(params: Record<string, unknown>) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    const wrapper = mount(BondsSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } }
    })
    await flushPromises()
    return wrapper
}

describe('BondsSimulatorView', () => {
    beforeEach(() => {
        // The maturity counts from today
        vi.useFakeTimers({ toFake: ['Date'] })
        vi.setSystemTime(new Date(2026, 9, 19))
        // The date picker follows media queries, which jsdom doesn't have
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
    })
    afterEach(() => {
        vi.useRealTimers()
        vi.unstubAllGlobals()
    })

    it('shows the YTM of a new case that the list of simulations shows', async () => {
        // Stored without params: 950 for 1,000 in 10 years, 4% semi-annual coupons, 25% tax
        const wrapper = await mountWithCase({})
        expect(wrapper.text()).toContain('3.52%')
    })

    it('keeps the maturity it loaded', async () => {
        // 9 years and 4 months away: the year slider rounds it to 9, which must not move the date
        const wrapper = await mountWithCase({
            faceValue: 1000,
            purchasePrice: 1000,
            couponRatePct: 4,
            couponFrequency: 1,
            maturityDate: '2036-02-01',
            taxesPct: 0
        })
        expect(wrapper.text()).toContain('Maturity in 9 years, 4 months')
    })

    it('moves the maturity that many whole years from now with the year slider', async () => {
        const wrapper = await mountWithCase({ maturityDate: '2036-02-01' })
        const maturity = wrapper
            .findAll('.field')
            .find((field) => field.find('label').text() === 'Maturity (month / year)')
        await maturity!.findComponent(Slider).vm.$emit('update:modelValue', 5)
        expect(wrapper.text()).toContain('Maturity in 5 years')
        expect(wrapper.text()).not.toContain('5 years,')
    })
})
