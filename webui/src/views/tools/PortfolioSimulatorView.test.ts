import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import { getCase, updateCase, type CaseStudy } from '@/lib/api/ToolsData'
import PortfolioSimulatorView from './PortfolioSimulatorView.vue'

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

function savedCase(params: Record<string, unknown>): CaseStudy {
    return {
        id: 1,
        toolType: 'portfolio-simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

describe('PortfolioSimulatorView', () => {
    it('shows and saves the IRR after tax', async () => {
        // A new case, stored without params: 10,000 growing 7% a year for 20 years, then 19% of the gain
        vi.mocked(getCase).mockResolvedValue(savedCase({}))
        vi.mocked(updateCase).mockResolvedValue(savedCase({}) as never)
        const wrapper = mount(PortfolioSimulatorView, {
            props: { caseId: 1 },
            global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } }
        })
        await flushPromises()
        const exact = (Math.pow(Math.pow(1.07, 20) * 0.81 + 0.19, 1 / 20) - 1) * 100
        expect(wrapper.text()).toContain(exact.toFixed(2) + '%')

        await wrapper
            .findAll('button')
            .filter((button) => button.text() === 'Save')[0]
            .trigger('click')
        await flushPromises()
        const sent = vi.mocked(updateCase).mock.calls[0][2] as { expectedAnnualReturn: number }
        expect(sent.expectedAnnualReturn).toBeCloseTo(exact, 6)
    })
})
