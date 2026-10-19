import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import { getCase, updateCase, type CaseStudy, type RealEstateSimulatorParams } from '@/lib/api/ToolsData'
import RealEstateSimulatorView from './RealEstateSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() }),
}))

// The charts draw on a canvas, which jsdom doesn't have
vi.mock('vue-echarts', () => ({ default: { name: 'VChart', props: ['option'], render: () => null } }))

vi.mock('@/lib/api/ToolsData', () => ({
    getCase: vi.fn(),
    createCase: vi.fn(),
    updateCase: vi.fn(),
    uploadCaseAttachment: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
    deleteCaseAttachment: vi.fn(),
}))

enableAutoUnmount(afterEach)

// Every field set, none at its default
const CASE: RealEstateSimulatorParams = {
    purchasePrice: 900000,
    marketValue: 950000,
    squareMeters: 90,
    monthlyRent: 3100,
    isRental: true,
    propertyTax: 300,
    insurance: 650,
    maintenancePct: 0.6,
    otherCosts: 200,
    useSimpleCosts: false,
    vacancyPct: 2,
    managementPct: 4,
    renovationFund: 2400,
    incidentalPct: 0.9,
    transferTaxPct: 1.5,
    notaryFeePct: 0.25,
    landRegistryPct: 0.15,
    mortgageDeedCost: 1200,
    cashEquity: 250000,
    additionalEquity: [{ name: 'Pillar 3a', amount: 20000 }],
    mortgages: [
        { name: 'Fixed 10y', splitPct: 70, interestRate: 1.6, termYears: 30, amortize: false, amortizationType: 'annuity' },
        { name: 'SARON', splitPct: 30, interestRate: 1.9, termYears: 10, amortize: true, amortizationType: 'linear' },
    ],
    grossAnnualIncome: 170000,
    housingPriceIncreasePct: 2.5,
    rentIncreasePct: 1.2,
    costInflationPct: 0.8,
    incomeTaxPct: 32,
    gainsTaxPct: 18,
    imputedRentalValue: 21000,
    opportunityCostPct: 3.5,
    bankImputedRatePct: 4.5,
    bankUpkeepPct: 0.9,
    bankRentUpkeepPct: 18,
}

function savedCase(params: RealEstateSimulatorParams): CaseStudy {
    return {
        id: 1,
        toolType: 'real-estate-simulator',
        name: 'Saved case',
        description: '',
        expectedAnnualReturn: 0,
        params: params as unknown as Record<string, unknown>,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
    }
}

async function mountWithCase(params: RealEstateSimulatorParams) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    vi.mocked(updateCase).mockReset()
    vi.mocked(updateCase).mockResolvedValue(savedCase(params) as never)
    const wrapper = mount(RealEstateSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } },
    })
    await flushPromises()
    return wrapper
}

// Clicks Save and returns what was sent
async function save(wrapper: VueWrapper) {
    await wrapper.findAll('button').filter(button => button.text() === 'Save')[0].trigger('click')
    await flushPromises()
    return vi.mocked(updateCase).mock.calls[0][2] as { expectedAnnualReturn?: number; params?: RealEstateSimulatorParams }
}

describe('RealEstateSimulatorView', () => {
    it('saves every field it loaded', async () => {
        const wrapper = await mountWithCase(CASE)
        expect((await save(wrapper)).params).toEqual(CASE)
    })

    it('saves the ROI after tax', async () => {
        // 500,000 bought with 200,000 down: 13,000 cash flow and 10,000 appreciation a year. After
        // 25% income tax and 20% gains tax: (9,750 + 8,000) / 200,000.
        const wrapper = await mountWithCase({
            ...CASE,
            purchasePrice: 500000,
            marketValue: 500000,
            monthlyRent: 2000,
            useSimpleCosts: true,
            incidentalPct: 1,
            otherCosts: 0,
            cashEquity: 200000,
            additionalEquity: [],
            mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: false, amortizationType: 'annuity' }],
            housingPriceIncreasePct: 2,
            incomeTaxPct: 25,
            gainsTaxPct: 20,
        })
        expect((await save(wrapper)).expectedAnnualReturn).toBeCloseTo(8.875, 6)
    })

    it('saves a mortgage switched to a linear repayment', async () => {
        const wrapper = await mountWithCase({ ...CASE, mortgages: [{ ...CASE.mortgages[1], splitPct: 100, amortizationType: 'annuity' }] })
        const linear = wrapper.findAll('.mortgage-block button').filter(button => button.text() === 'Linear')
        expect(linear).toHaveLength(1)
        await linear[0].trigger('click')
        expect((await save(wrapper)).params?.mortgages[0].amortizationType).toBe('linear')
    })

    it('shows the bank check next to the actual cost', async () => {
        // Own use: 630,000 borrowed at 4.5%, the 30,000 above 2/3 of the 900,000 lending value over
        // 15 years and 0.9% of the 950,000 value: 38,900 on a 170,000 income
        const wrapper = await mountWithCase({ ...CASE, isRental: false })
        expect(wrapper.text()).toContain('22.88%')
    })
})
