import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import {
    getCase,
    updateCase,
    type CaseStudy,
    type RealEstateSimulatorParams
} from '@/lib/api/ToolsData'
import RealEstateSimulatorView from './RealEstateSimulatorView.vue'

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
        {
            name: 'Fixed 10y',
            splitPct: 70,
            interestRate: 1.6,
            termYears: 30,
            amortize: false,
            amortizationType: 'annuity'
        },
        {
            name: 'SARON',
            splitPct: 30,
            interestRate: 1.9,
            termYears: 10,
            amortize: true,
            amortizationType: 'linear'
        }
    ],
    grossAnnualIncome: 170000,
    housingPriceIncreasePct: 2.5,
    rentIncreasePct: 1.2,
    costInflationPct: 0.8,
    incomeTaxPct: 32,
    gainsTaxPct: 18,
    imputedRentalValue: 21000,
    holdingYears: 12,
    sellingCostPct: 2
}

// 500,000 bought with 200,000 down and no purchase or selling costs: 24,000 rent, 5,000 of costs
// and 6,000 of interest leave 13,000 a year, and the value grows 2% a year
const SIMPLE_RENTAL: RealEstateSimulatorParams = {
    ...CASE,
    purchasePrice: 500000,
    marketValue: 500000,
    monthlyRent: 2000,
    useSimpleCosts: true,
    incidentalPct: 1,
    otherCosts: 0,
    transferTaxPct: 0,
    notaryFeePct: 0,
    landRegistryPct: 0,
    mortgageDeedCost: 0,
    cashEquity: 200000,
    additionalEquity: [],
    mortgages: [
        {
            name: '1st Mortgage',
            splitPct: 100,
            interestRate: 2,
            termYears: 25,
            amortize: false,
            amortizationType: 'annuity'
        }
    ],
    housingPriceIncreasePct: 2,
    rentIncreasePct: 0,
    costInflationPct: 0,
    incomeTaxPct: 0,
    gainsTaxPct: 0,
    sellingCostPct: 0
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
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

async function mountWithCase(params: RealEstateSimulatorParams) {
    vi.mocked(getCase).mockResolvedValue(savedCase(params))
    vi.mocked(updateCase).mockReset()
    vi.mocked(updateCase).mockResolvedValue(savedCase(params) as never)
    const wrapper = mount(RealEstateSimulatorView, {
        props: { caseId: 1 },
        global: { plugins: [PrimeVue, ToastService], directives: { tooltip: Tooltip } }
    })
    await flushPromises()
    return wrapper
}

// The value shown next to the analysis label that starts with this text
function shownValue(wrapper: VueWrapper, label: string): string {
    const row = wrapper
        .findAll('.result-row')
        .find(
            (r) =>
                r.find('.result-label').exists() && r.find('.result-label').text().startsWith(label)
        )
    return row?.find('.result-value').text() ?? `no row "${label}"`
}

// The value in the input of the form field whose label starts with this text
function inputValue(wrapper: VueWrapper, label: string): string {
    const field = wrapper
        .findAll('.field')
        .find((f) => f.find('label').exists() && f.find('label').text().startsWith(label))
    const input = field?.find('input')
    return input?.exists() ? (input.element as HTMLInputElement).value : `no field "${label}"`
}

// The value the print view shows next to the label that starts with this text
function printedValue(wrapper: VueWrapper, label: string): string {
    const row = wrapper
        .findAll('.print-view tr')
        .find((r) => r.find('td').exists() && r.find('td').text().startsWith(label))
    return row?.findAll('td')[1].text() ?? `no row "${label}"`
}

// Clicks the help icon of the Income Tax row and returns the dialog, which opens in the body
async function openTaxHelp(wrapper: VueWrapper): Promise<Element> {
    const row = wrapper
        .findAll('.result-row')
        .find(
            (r) =>
                r.find('.result-label').exists() && r.find('.result-label').text() === 'Income Tax'
        )
    await row!.find('.ti-help-circle').trigger('click')
    await flushPromises()
    return document.body.querySelector('[role="dialog"]')!
}

// Clicks Save and returns what was sent
async function save(wrapper: VueWrapper) {
    await wrapper
        .findAll('button')
        .filter((button) => button.text() === 'Save')[0]
        .trigger('click')
    await flushPromises()
    return vi.mocked(updateCase).mock.calls[0][2] as {
        expectedAnnualReturn?: number
        params?: RealEstateSimulatorParams
    }
}

describe('RealEstateSimulatorView', () => {
    it('saves every field it loaded', async () => {
        const wrapper = await mountWithCase(CASE)
        expect((await save(wrapper)).params).toEqual(CASE)
    })

    it('saves the IRR after tax as the ROI', async () => {
        // 9,750 a year after 25% income tax, then the sale after 10 years: 609,497 − 300,000 − 21,899
        // of 20% gains tax, on the 200,000 put in. The year-1 yield after tax is 8.875%.
        const wrapper = await mountWithCase({
            ...SIMPLE_RENTAL,
            incomeTaxPct: 25,
            gainsTaxPct: 20,
            holdingYears: 10
        })
        expect((await save(wrapper)).expectedAnnualReturn).toBeCloseTo(7.91118953111436, 6)
    })

    it('shows the IRR over the holding period, without appreciation and the equity multiple', async () => {
        // 13,000 a year for 10 years, then 609,497 − 300,000 from the sale; with the value flat,
        // 13,000 a year and the 200,000 back
        const wrapper = await mountWithCase({ ...SIMPLE_RENTAL, holdingYears: 10 })
        expect(wrapper.text()).toContain('9.94%')
        expect(wrapper.text()).toContain('6.50%')
        expect(wrapper.text()).toContain('2.20×')
    })

    it('saves the IRR of a home you live in, counting the rent it saves', async () => {
        // The 24,000 rent saved leaves 13,000, less 25% tax on the 21,000 imputed rental value net of
        // 6,000 interest and 5,000 costs; held a year, the sale leaves 510,000 − 300,000 on the
        // 200,000 put in
        const wrapper = await mountWithCase({
            ...SIMPLE_RENTAL,
            isRental: false,
            incomeTaxPct: 25,
            holdingYears: 1
        })
        expect((await save(wrapper)).expectedAnnualReturn).toBeCloseTo(10.25, 6)
    })

    it('asks a home you live in for the rent it saves', async () => {
        const wrapper = await mountWithCase({ ...CASE, isRental: false })
        expect(inputValue(wrapper, 'Monthly Rent Saved')).toBe('3,100')
    })

    it('shows the rent a home you live in saves above the cash flow that counts it', async () => {
        // 2,000 saved, less 5,000 / 12 of costs and 6,000 / 12 of interest
        const wrapper = await mountWithCase({ ...SIMPLE_RENTAL, isRental: false })
        expect(shownValue(wrapper, 'Rent Saved')).toBe('2,000 / mo')
        expect(shownValue(wrapper, 'Monthly Cash Flow (before tax)')).toBe('1,083 / mo')
    })

    it('saves a mortgage switched to a linear repayment', async () => {
        const wrapper = await mountWithCase({
            ...CASE,
            mortgages: [{ ...CASE.mortgages[1], splitPct: 100, amortizationType: 'annuity' }]
        })
        const linear = wrapper
            .findAll('.mortgage-block button')
            .filter((button) => button.text() === 'Linear')
        expect(linear).toHaveLength(1)
        await linear[0].trigger('click')
        expect((await save(wrapper)).params?.mortgages[0].amortizationType).toBe('linear')
    })

    it('shows the debt coverage, the cash-on-cash return and the net yield on the total cost', async () => {
        // 19,000 NOI against 6,000 of interest; 13,000 on the 200,000 put in; 19,000 on the 500,000 price
        const wrapper = await mountWithCase(SIMPLE_RENTAL)
        expect(shownValue(wrapper, 'Debt Service Coverage (DSCR)')).toBe('3.17')
        expect(shownValue(wrapper, 'Cash-on-Cash Return')).toBe('6.50%')
        expect(shownValue(wrapper, 'Net Yield on Total Cost')).toBe('3.80%')
    })

    it('shows the interest-rate stress test', async () => {
        // 300,000 interest-only at 2%: the 19,000 NOI covers the interest up to 6.33%
        const wrapper = await mountWithCase(SIMPLE_RENTAL)
        expect(shownValue(wrapper, 'Average Interest Rate')).toBe('2.00%')
        expect(shownValue(wrapper, 'Break-even Interest Rate')).toBe('6.33%')
        expect(shownValue(wrapper, 'Cash Flow at 3.00% (+1 pt)')).toBe('10,000 / yr')
        expect(shownValue(wrapper, 'Cash Flow at 4.00% (+2 pts)')).toBe('7,000 / yr')
    })

    it('prints the debt coverage, the yields and the stress test', async () => {
        const wrapper = await mountWithCase(SIMPLE_RENTAL)
        expect(printedValue(wrapper, 'Debt Service Coverage (DSCR)')).toBe('3.17')
        expect(printedValue(wrapper, 'Cash-on-Cash Return')).toBe('6.50%')
        expect(printedValue(wrapper, 'Net Yield on Total Cost')).toBe('3.80%')
        expect(printedValue(wrapper, 'Break-even Interest Rate')).toBe('6.33%')
        expect(printedValue(wrapper, 'Cash Flow at 4.00% (+2 pts)')).toBe('7,000 / yr')
    })

    it('shows no break-even rate or coverage ratio without a mortgage', async () => {
        const wrapper = await mountWithCase({ ...SIMPLE_RENTAL, cashEquity: 500000 })
        expect(shownValue(wrapper, 'Break-even Interest Rate')).toBe('—')
        expect(shownValue(wrapper, 'Debt Service Coverage (DSCR)')).toBe('—')
    })

    it('shows and prints the average housing cost until the sale', async () => {
        // 6,000 of interest and 5,000 of costs every year
        const wrapper = await mountWithCase(SIMPLE_RENTAL)
        expect(shownValue(wrapper, 'Average Housing Cost')).toBe('11,000 / yr')
        expect(printedValue(wrapper, 'Average Housing Cost')).toBe('11,000 / yr')
    })

    it("shows and prints the affordability at the mortgages' own rates and the case's costs", async () => {
        // Own use: 441,000 at 1.6% and 189,000 at 1.9%, the 30,000 above 2/3 of the 900,000 lending
        // value over 15 years and 9,050 of detailed costs: 21,697 on a 170,000 income
        const wrapper = await mountWithCase({ ...CASE, isRental: false })
        expect(wrapper.text()).toContain('Interest (1.69%)')
        expect(shownValue(wrapper, 'Affordability')).toBe('12.76%')
        expect(printedValue(wrapper, 'Affordability')).toBe('12.76%')
    })

    it('shows the income tax rate in the tax help', async () => {
        const wrapper = await mountWithCase(CASE)
        expect((await openTaxHelp(wrapper)).textContent).toContain('at your marginal rate (32%)')
    })

    it('shows 0% in the tax help for a case with a damaged tax rate', async () => {
        const incomeTaxPct = 'thirty' as unknown as number
        const help = await openTaxHelp(await mountWithCase({ ...CASE, incomeTaxPct }))
        expect(help.textContent).toContain('at your marginal rate (0%)')
    })

    it('keeps HTML saved as the income tax rate out of the tax help', async () => {
        const incomeTaxPct = '<img src=x onerror=alert(1)>' as unknown as number
        const help = await openTaxHelp(await mountWithCase({ ...CASE, incomeTaxPct }))
        expect(help.textContent).toContain('at your marginal rate (0%)')
        expect(help.querySelector('img')).toBeNull()
    })
})
