import { describe, it, expect } from 'vitest'
import { computeBuyVsRentProjection, computeBuyVsRentSummary } from './buyVsRent'
import type { BuyVsRentSimulatorParams } from '@/lib/api/ToolsData'

// Detailed costs, an interest-only 1st mortgage and a 2nd mortgage paid off after 15 years
const BUY: BuyVsRentSimulatorParams = {
    purchasePrice: 900000,
    cashEquity: 150000,
    additionalEquity: [{ name: 'Pillar 3a', amount: 30000 }],
    mortgages: [
        { name: '1st Mortgage', splitPct: 66, interestRate: 1.5, termYears: 25, amortize: false },
        { name: '2nd Mortgage', splitPct: 34, interestRate: 1.8, termYears: 15, amortize: true }
    ],
    propertyTax: 900,
    insurance: 450,
    maintenancePct: 0.8,
    otherCosts: 600,
    useSimpleCosts: false,
    vacancyPct: 3,
    managementPct: 5,
    renovationFund: 2000,
    incidentalPct: 1,
    housingPriceIncreasePct: 2,
    currentMonthlyRent: 2400,
    rentIncreasePct: 1.5,
    etfReturnPct: 6
}
const BUY_SIMPLE: BuyVsRentSimulatorParams = { ...BUY, useSimpleCosts: true }

// Values the code computed before the refactor; the refactor must not change them
describe('computeBuyVsRentProjection — pinned values', () => {
    it('pins net worth for buying and for renting and investing', () => {
        const p = computeBuyVsRentProjection(BUY)
        expect(p.yearLabels).toHaveLength(21)
        expect(p.buyNetWorth[1]).toBeCloseTo(212345.95645719278, 6)
        expect(p.buyNetWorth[10]).toBeCloseTo(532856.5823222401, 6)
        expect(p.buyNetWorth[16]).toBeCloseTo(760307.1345815407, 6)
        expect(p.buyNetWorth[20]).toBeCloseTo(862152.656380509, 6)
        expect(p.rentNetWorth[1]).toBeCloseTo(200932.57931601602, 6)
        expect(p.rentNetWorth[10]).toBeCloseTo(431352.2557055216, 6)
        expect(p.rentNetWorth[16]).toBeCloseTo(621458.6655367266, 6)
        expect(p.rentNetWorth[20]).toBeCloseTo(706210.9546908485, 6)
    })

    it('pins renting and investing in simple-costs mode', () => {
        const p = computeBuyVsRentProjection(BUY_SIMPLE)
        expect(p.rentNetWorth[1]).toBeCloseTo(197573.7657139336, 6)
        expect(p.rentNetWorth[20]).toBeCloseTo(582655.0105957305, 6)
    })
})

// The values below are what BuyVsRentSimulatorView.vue computed before its math moved here
describe('computeBuyVsRentSummary', () => {
    it('finances the price minus all equity', () => {
        const s = computeBuyVsRentSummary(BUY)
        expect(s.totalEquity).toBe(180000)
        expect(s.totalMortgageNeeded).toBe(720000)
        expect(s.totalSplitPct).toBe(100)
        expect(s.mortgages.map((m) => m.principal)).toEqual([475200, 244800])
        expect(s.financingGap).toBeCloseTo(0, 6)
    })

    it('reports what the mortgages leave unfinanced', () => {
        const [first, second] = BUY.mortgages
        const underSplit = { ...BUY, mortgages: [first, { ...second, splitPct: 24 }] }
        expect(computeBuyVsRentSummary(underSplit).financingGap).toBeCloseTo(72000, 6)
        expect(computeBuyVsRentSummary({ ...BUY, mortgages: [] }).financingGap).toBeCloseTo(
            720000,
            6
        )
    })

    it('takes maintenance on the price, and vacancy and management on the rent paid today', () => {
        const s = computeBuyVsRentSummary(BUY)
        expect(s.incidentalCost).toBeCloseTo(9000, 6)
        expect(s.maintenanceCost).toBeCloseTo(7200, 6)
        expect(s.vacancyCost).toBeCloseTo(864, 6)
        expect(s.managementCost).toBeCloseTo(1440, 6)
        expect(s.totalRecurringCosts).toBeCloseTo(12854, 6)
    })

    it('compares the monthly cost of buying with the rent', () => {
        const s = computeBuyVsRentSummary(BUY)
        expect(s.totalMonthlyMortgagePayments).toBeCloseTo(2146.8655564243018, 6)
        expect(s.totalMonthlyBuyCost).toBeCloseTo(3218.0322230909687, 6)
        expect(s.monthlyCostDifference).toBeCloseTo(818.0322230909687, 6)
    })

    it('counts only the incidental reserve and other costs in simple mode', () => {
        const s = computeBuyVsRentSummary(BUY_SIMPLE)
        expect(s.totalRecurringCosts).toBeCloseTo(9600, 6)
        expect(s.totalMonthlyBuyCost).toBeCloseTo(2946.8655564243018, 6)
    })
})
