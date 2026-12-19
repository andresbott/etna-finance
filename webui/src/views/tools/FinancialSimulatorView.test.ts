import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import { listCases, type CaseStudy } from '@/lib/api/ToolsData'
import FinancialSimulatorView from './FinancialSimulatorView.vue'

vi.mock('vue-router', () => ({
    useRouter: () => ({ push: vi.fn() })
}))

// The charts draw on a canvas, which jsdom doesn't have; the stub keeps the option it gets
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/ToolsData', () => ({
    listCases: vi.fn(),
    createCase: vi.fn(),
    deleteCase: vi.fn(),
    getCaseAttachmentUrl: vi.fn()
}))

enableAutoUnmount(afterEach)

// A rental bought for 500,000 with 200,000 down and no purchase or selling costs: 24,000 rent,
// 5,000 of costs and 6,000 of interest leave 13,000 a year, and the value grows 2% a year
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
    mortgages: [
        { name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: false }
    ],
    housingPriceIncreasePct: 2,
    rentIncreasePct: 0,
    costInflationPct: 0,
    sellingCostPct: 0
}

function storedCase(
    toolType: string,
    params: Record<string, unknown>,
    expectedAnnualReturn: number
): CaseStudy {
    return {
        id: 1,
        toolType,
        name: 'Case',
        description: '',
        expectedAnnualReturn,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

async function mountWith(cases: CaseStudy[]) {
    vi.mocked(listCases).mockImplementation(
        async (toolType: string) => cases.filter((cs) => cs.toolType === toolType) as never
    )
    const wrapper = mount(FinancialSimulatorView, { global: { plugins: [PrimeVue] } })
    await flushPromises()
    return wrapper
}

// The growth the chart plots for the one case, by year
async function chartedGrowth(cs: CaseStudy): Promise<number[]> {
    const wrapper = await mountWith([cs])
    const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
        series: Array<{ data: number[][] }>
    }
    return option.series[0].data.map(([, value]) => value)
}

// What the ROI column shows for the one case
async function listedRoi(cs: CaseStudy): Promise<string> {
    const wrapper = await mountWith([cs])
    return wrapper.findAll('tbody td')[2].text()
}

describe('FinancialSimulatorView comparison chart', () => {
    it('plots what owning the property has made, instead of compounding the yearly yield', async () => {
        const growth = await chartedGrowth(storedCase('real-estate-simulator', RENTAL, 11.5))
        // Year 2: 520,200 value − 300,000 debt + 26,000 cash flow on the 200,000 put in. Compounding
        // the 11.5% yield made it 24.32%.
        expect(growth[0]).toBe(0)
        expect(growth[1]).toBeCloseTo(11.5, 6)
        expect(growth[2]).toBeCloseTo(23.1, 6)
    })

    it('plots a home you live in with the rent it saves', async () => {
        // Year 1: the 24,000 rent saved leaves 13,000, and 510,000 − 300,000 on the 200,000 put in.
        // Counting only the 11,000 of costs and interest made it −0.5%.
        const growth = await chartedGrowth(
            storedCase('real-estate-simulator', { ...RENTAL, isRental: false }, 0)
        )
        expect(growth[1]).toBeCloseTo(11.5, 6)
    })

    it('charts a legacy case with its mortgage', async () => {
        // The mortgage is stored as a principal, without a split
        const legacy = {
            ...RENTAL,
            mortgages: [
                {
                    name: '1st Mortgage',
                    principal: 300000,
                    interestRate: 2,
                    termYears: 25,
                    amortize: false
                }
            ]
        }
        expect(
            (await chartedGrowth(storedCase('real-estate-simulator', legacy, 11.5)))[1]
        ).toBeCloseTo(11.5, 6)
    })

    it('compounds the return computed from a portfolio case, not the stored one', async () => {
        // 1,000 growing 10% a year without fees or tax, stored with a stale 3%
        const portfolio = {
            initialContribution: 1000,
            growthRatePct: 10,
            expenseRatioPct: 0,
            capitalGainTaxPct: 0
        }
        expect(
            (await chartedGrowth(storedCase('portfolio-simulator', portfolio, 3)))[1]
        ).toBeCloseTo(10, 6)
    })

    it('escapes the case name in the tooltip, which ECharts shows as HTML', async () => {
        const name = '<img src=x onerror=alert(1)>'
        const wrapper = await mountWith([{ ...storedCase('portfolio-simulator', {}, 0), name }])
        const option = wrapper.findComponent({ name: 'VChart' }).props('option') as {
            series: Array<{ name: string }>
            tooltip: { formatter: (params: unknown[]) => string }
        }
        const html = option.tooltip.formatter([
            { seriesName: option.series[0].name, data: [1, 7], color: '#000' }
        ])
        expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;: 7.00%')
        expect(html).not.toContain('<img')
    })
})

describe('FinancialSimulatorView ROI column', () => {
    it("computes a real-estate case's IRR from its inputs instead of reading the stored ROI", async () => {
        // Held a year: 13,000 + 510,000 − 300,000 back on the 200,000 put in. Stored as 0, like a
        // case that was never saved.
        expect(
            await listedRoi(storedCase('real-estate-simulator', { ...RENTAL, holdingYears: 1 }, 0))
        ).toBe('11.50%')
    })

    it('reads a case saved before the holding period existed with 20 years and 3% selling costs', async () => {
        expect(
            await listedRoi(
                storedCase('real-estate-simulator', { ...RENTAL, sellingCostPct: undefined }, 11.5)
            )
        ).toBe('8.72%')
    })

    it('computes the IRR of a home you live in from the rent it saves', async () => {
        // Held a year: the 24,000 rent saved leaves 13,000, untaxed without an imputed rental value
        // (a rental would pay 25% on it), then 510,000 − 300,000 back on the 200,000 put in
        const ownUse = { ...RENTAL, isRental: false, holdingYears: 1, incomeTaxPct: 25 }
        expect(await listedRoi(storedCase('real-estate-simulator', ownUse, 0))).toBe('11.50%')
    })

    it("computes a new portfolio case's IRR from the defaults", async () => {
        // Stored without params: 10,000 growing 7% a year for 20 years, then 19% of the gain
        const exact = (Math.pow(Math.pow(1.07, 20) * 0.81 + 0.19, 1 / 20) - 1) * 100
        expect(await listedRoi(storedCase('portfolio-simulator', {}, 0))).toBe(
            exact.toFixed(2) + '%'
        )
    })

    describe('a bond', () => {
        // The YTM runs from today to the maturity
        beforeEach(() => {
            vi.useFakeTimers({ toFake: ['Date'] })
            vi.setSystemTime(new Date(2026, 9, 19))
        })
        afterEach(() => vi.useRealTimers())

        it("computes a new bond case's YTM from the defaults instead of listing 0.00%", async () => {
            // Stored without params, as the page opens it: 950 for 1,000 in 10 years, 4% semi-annual
            // coupons, 25% tax on the coupons and the gain
            expect(await listedRoi(storedCase('bonds-simulator', {}, 0))).toBe('3.52%')
        })

        it("computes a bond's YTM from today to its maturity, not from the day it was saved", async () => {
            // A zero-coupon bond bought at 900 that pays 1,000 in 5 years. Saved 5 years ago, with 10
            // years to go, it stored 1.06%.
            const bond = {
                faceValue: 1000,
                purchasePrice: 900,
                couponRatePct: 0,
                couponFrequency: 1,
                maturityDate: '2031-10-01',
                taxesPct: 0
            }
            expect(await listedRoi(storedCase('bonds-simulator', bond, 1.06))).toBe('2.13%')
        })
    })
})
