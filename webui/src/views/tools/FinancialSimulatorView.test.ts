import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import { listCases, type CaseStudy } from '@/lib/api/ToolsData'
import FinancialSimulatorView from './FinancialSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
}))

// The charts draw on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({ default: { name: 'VChart', props: ['option'], render: () => null } }))

vi.mock('@/lib/api/ToolsData', () => ({
    listCases: vi.fn(),
    createCase: vi.fn(),
    deleteCase: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
}))

enableAutoUnmount(afterEach)

// A rental bought for 500,000 with 200,000 down and no purchase costs: 24,000 rent, 5,000 of
// costs and 6,000 of interest leave 13,000 a year, and the value grows 2% a year
const RENTAL = {
    purchasePrice: 500000,
    marketValue: 500000,
    squareMeters: 50,
    monthlyRent: 2000,
    isRental: true,
    useSimpleCosts: true,
    incidentalPct: 1,
    otherCosts: 0,
    transferTaxPct: 0,
    notaryFeePct: 0,
    landRegistryPct: 0,
    mortgageDeedCost: 0,
    cashEquity: 200000,
    additionalEquity: [],
    mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: false }],
    housingPriceIncreasePct: 2,
    rentIncreasePct: 0,
    costInflationPct: 0,
}

function realEstateCase(params: Record<string, unknown>): CaseStudy {
    return {
        id: 1,
        toolType: 'real-estate-simulator',
        name: 'Rental',
        description: '',
        expectedAnnualReturn: 11.5,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
    }
}

// The growth the chart plots for the one case, by year
async function chartedGrowth(params: Record<string, unknown>): Promise<number[]> {
    vi.mocked(listCases).mockImplementation(async (toolType: string) =>
        (toolType === 'real-estate-simulator' ? [realEstateCase(params)] : []) as never)
    const wrapper = mount(FinancialSimulatorView, { global: { plugins: [PrimeVue] } })
    await flushPromises()
    const option = wrapper.findComponent({ name: 'VChart' }).props('option') as { series: Array<{ data: number[][] }> }
    return option.series[0].data.map(([, value]) => value)
}

describe('FinancialSimulatorView comparison chart', () => {
    it('plots what owning the property has made, instead of compounding the yearly yield', async () => {
        const growth = await chartedGrowth(RENTAL)
        // Year 2: 520,200 value − 300,000 debt + 26,000 cash flow on the 200,000 put in. Compounding
        // the 11.5% yield made it 24.32%.
        expect(growth[0]).toBe(0)
        expect(growth[1]).toBeCloseTo(11.5, 6)
        expect(growth[2]).toBeCloseTo(23.1, 6)
    })

    it('charts a legacy case with its mortgage', async () => {
        // The mortgage is stored as a principal, without a split
        const legacy = { ...RENTAL, mortgages: [{ name: '1st Mortgage', principal: 300000, interestRate: 2, termYears: 25, amortize: false }] }
        expect((await chartedGrowth(legacy))[1]).toBeCloseTo(11.5, 6)
    })
})
