import { describe, it, expect } from 'vitest'
import {
    computeAmortizationSchedule,
    computeRealEstateAnnualYield,
    computeRealEstateSnapshot,
    defaultRealEstateParams,
    normalizeRealEstateParams,
    swissMortgageRules,
} from './realEstate'
import type { RealEstateSnapshot, StoredRealEstateParams } from './realEstate'
import type { RealEstateSimulatorParams } from '@/lib/api/ToolsData'

const BASE_PARAMS: RealEstateSimulatorParams = {
    purchasePrice: 1000000,
    marketValue: 1000000,
    squareMeters: 100,
    monthlyRent: 3000,
    propertyTax: 1000,
    insurance: 500,
    maintenancePct: 1,
    otherCosts: 0,
    useSimpleCosts: false,
    vacancyPct: 5,
    managementPct: 5,
    renovationFund: 2000,
    cashEquity: 250000,
    additionalEquity: [],
    mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: true }],
    grossAnnualIncome: 150000,
    housingPriceIncreasePct: 0,
}

// Rental in detailed-costs mode, worth less than its price, with an interest-only 1st
// mortgage and a 2nd mortgage paid off after 15 years
const RENTAL: RealEstateSimulatorParams = {
    purchasePrice: 800000,
    marketValue: 750000,
    squareMeters: 100,
    monthlyRent: 2500,
    isRental: true,
    propertyTax: 1200,
    insurance: 600,
    maintenancePct: 1,
    otherCosts: 0,
    useSimpleCosts: false,
    vacancyPct: 4,
    managementPct: 6,
    renovationFund: 3000,
    incidentalPct: 1,
    transferTaxPct: 3,
    notaryFeePct: 0.2,
    landRegistryPct: 0.1,
    mortgageDeedCost: 1500,
    cashEquity: 150000,
    additionalEquity: [{ name: 'Pillar 2', amount: 50000 }],
    mortgages: [
        { name: '1st Mortgage', splitPct: 75, interestRate: 1.5, termYears: 25, amortize: false },
        { name: '2nd Mortgage', splitPct: 25, interestRate: 2, termYears: 15, amortize: true },
    ],
    grossAnnualIncome: 120000,
    housingPriceIncreasePct: 2,
}

// A home the owner lives in, in detailed-costs mode, with no m² entered
const OWN_USE_DETAILED: RealEstateSimulatorParams = {
    purchasePrice: 1000000,
    marketValue: 1000000,
    squareMeters: 0,
    monthlyRent: 3000,
    isRental: false,
    propertyTax: 1000,
    insurance: 500,
    maintenancePct: 0.7,
    otherCosts: 1200,
    useSimpleCosts: false,
    vacancyPct: 3,
    managementPct: 5,
    renovationFund: 2500,
    incidentalPct: 1,
    transferTaxPct: 0,
    notaryFeePct: 0,
    landRegistryPct: 0,
    mortgageDeedCost: 0,
    cashEquity: 250000,
    additionalEquity: [],
    mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: true }],
    grossAnnualIncome: 150000,
    housingPriceIncreasePct: 0,
}

// A legacy case: a principal instead of a split, a monthly income, and none of the
// fields added since
const LEGACY_CASE: StoredRealEstateParams = {
    purchasePrice: 500000,
    marketValue: 500000,
    squareMeters: 70,
    monthlyRent: 1800,
    propertyTax: 800,
    insurance: 400,
    otherCosts: 0,
    incidentalPct: 1,
    cashEquity: 100000,
    additionalEquity: [],
    mortgages: [{ name: '1st Mortgage', principal: 400000, interestRate: 1.5, termYears: 25, amortize: true }],
    grossMonthlyIncome: 8000,
    housingPriceIncreasePct: 2,
}

// Nothing to divide by: no equity, no market value, no income, no m², no mortgages
const EMPTY: RealEstateSimulatorParams = {
    purchasePrice: 300000,
    marketValue: 0,
    squareMeters: 0,
    monthlyRent: 0,
    isRental: true,
    propertyTax: 0,
    insurance: 0,
    maintenancePct: 0,
    otherCosts: 0,
    useSimpleCosts: true,
    vacancyPct: 0,
    managementPct: 0,
    renovationFund: 0,
    incidentalPct: 0,
    transferTaxPct: 0,
    notaryFeePct: 0,
    landRegistryPct: 0,
    mortgageDeedCost: 0,
    cashEquity: 0,
    additionalEquity: [],
    mortgages: [],
    grossAnnualIncome: 0,
    housingPriceIncreasePct: 0,
}

// The page's inputs are null while the user clears a field
const CLEARED = { ...RENTAL, purchasePrice: null, monthlyRent: null, cashEquity: null } as unknown as RealEstateSimulatorParams

// Checks each listed field to 6 decimals; null means the field must be null
function expectFields(actual: object, expected: Record<string, number | null>) {
    for (const [key, value] of Object.entries(expected)) {
        const got = (actual as Record<string, unknown>)[key]
        if (value === null) expect(got, key).toBeNull()
        else expect(got, key).toBeCloseTo(value, 6)
    }
}

function expectAllFinite(snapshot: RealEstateSnapshot) {
    for (const [key, value] of Object.entries(snapshot)) {
        if (typeof value === 'number') expect(Number.isFinite(value), key).toBe(true)
    }
}

describe('swissMortgageRules', () => {
    it('allows 80% LTV and 15 years to amortize for a home you live in', () => {
        expect(swissMortgageRules(false)).toEqual({ maxLtvPct: 80, minEquityPct: 20, amortizationYears: 15 })
    })

    it('requires 25% equity and 10 years to amortize for a rental', () => {
        expect(swissMortgageRules(true)).toEqual({ maxLtvPct: 75, minEquityPct: 25, amortizationYears: 10 })
    })
})

describe('computeRealEstateAnnualYield — property use', () => {
    const years = 3
    const rental = computeRealEstateAnnualYield({ ...BASE_PARAMS, isRental: true }, years)
    const ownUse = computeRealEstateAnnualYield({ ...BASE_PARAMS, isRental: false }, years)

    it('treats cases saved without the setting as rentals', () => {
        expect(computeRealEstateAnnualYield(BASE_PARAMS, years)).toEqual(rental)
    })

    it('drops the rent and the rent-based vacancy and management costs for own use', () => {
        // 36,000 rent − 5% vacancy − 5% management = 32,400 a year, on 250,000 equity
        for (let y = 0; y < years; y++) {
            expect(rental[y] - ownUse[y]).toBeCloseTo((32400 / 250000) * 100, 6)
        }
    })
})

// Values the code computed before the refactor; the refactor must not change them
describe('computeRealEstateAnnualYield — pinned values', () => {
    it('pins the rental case, before and after the 2nd mortgage is paid off', () => {
        const yields = computeRealEstateAnnualYield(RENTAL, 20)
        expect(yields).toHaveLength(20)
        expect(yields[0]).toBeCloseTo(10.014558842156905, 6)
        expect(yields[14]).toBeCloseTo(11.412742862020377, 6)
        expect(yields[15]).toBeCloseTo(11.475, 6)
        expect(yields[19]).toBeCloseTo(11.475, 6)
    })

    it('pins the own-use case in detailed-costs mode', () => {
        expect(computeRealEstateAnnualYield(OWN_USE_DETAILED, 1)[0]).toBeCloseTo(-10.314654784625967, 6)
    })
})

describe('computeAmortizationSchedule — pinned values', () => {
    it('runs 5 years past the last amortizing term when a mortgage is interest-only', () => {
        expect(computeAmortizationSchedule(RENTAL)).toHaveLength(20)
    })

    it('pins the principal paid in year 1', () => {
        expect(computeAmortizationSchedule(RENTAL)[0].totalPrincipal).toBeCloseTo(8662.274294352645, 6)
    })
})

describe('normalizeRealEstateParams', () => {
    it('fills the missing fields with the defaults and converts the legacy fields', () => {
        expect(normalizeRealEstateParams(LEGACY_CASE)).toEqual({
            purchasePrice: 500000,
            marketValue: 500000,
            squareMeters: 70,
            monthlyRent: 1800,
            isRental: true,
            propertyTax: 800,
            insurance: 400,
            maintenancePct: 0.7,
            otherCosts: 0,
            useSimpleCosts: true,
            vacancyPct: 3,
            managementPct: 5,
            renovationFund: 2500,
            incidentalPct: 1,
            transferTaxPct: 3,
            notaryFeePct: 0.2,
            landRegistryPct: 0.1,
            mortgageDeedCost: 1500,
            cashEquity: 100000,
            additionalEquity: [],
            // The whole 400,000 financed (price minus cash equity)
            mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 1.5, termYears: 25, amortize: true }],
            grossAnnualIncome: 96000,
            housingPriceIncreasePct: 2,
        })
    })

    it('keeps every value of a complete case', () => {
        expect(normalizeRealEstateParams(RENTAL)).toEqual(RENTAL)
    })

    it('keeps the falsy values of a complete case', () => {
        // false and 0 are real values: with || instead of ?? this home would load as a rental
        expect(normalizeRealEstateParams(OWN_USE_DETAILED)).toEqual(OWN_USE_DETAILED)
    })

    it('gives a new case, stored without mortgages, the defaults and the default mortgage', () => {
        // Without it, a new case financed 900,000 with no mortgage and showed a 28% ROI
        expect(normalizeRealEstateParams({})).toEqual(defaultRealEstateParams())
    })

    it('keeps a case saved without mortgages empty, so the page warns about it', () => {
        expect(normalizeRealEstateParams({ ...RENTAL, mortgages: [] }).mortgages).toEqual([])
    })

    it('replaces stored nulls with the defaults', () => {
        // A field that was cleared and then saved is stored as null
        const stored = { ...RENTAL, vacancyPct: null } as unknown as StoredRealEstateParams
        expect(normalizeRealEstateParams(stored).vacancyPct).toBe(3)
    })

    it('gives a single mortgage the whole amount to finance', () => {
        // The page hides the split of a single mortgage, so a smaller one could not be fixed
        const [mortgage] = OWN_USE_DETAILED.mortgages
        const stored: StoredRealEstateParams = { ...OWN_USE_DETAILED, mortgages: [{ ...mortgage, splitPct: 80 }] }
        expect(normalizeRealEstateParams(stored).mortgages[0].splitPct).toBe(100)
        const legacy: StoredRealEstateParams = {
            purchasePrice: 100000,
            cashEquity: 100000,
            mortgages: [{ name: '1st Mortgage', principal: 5000, interestRate: 1.5, termYears: 25, amortize: true }],
        }
        expect(normalizeRealEstateParams(legacy).mortgages[0].splitPct).toBe(100)
    })

    it('keeps the ratio between legacy principals', () => {
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            mortgages: [
                { name: '1st Mortgage', principal: 300000, interestRate: 1.5, termYears: 25, amortize: true },
                { name: '2nd Mortgage', principal: 100000, interestRate: 2, termYears: 15, amortize: true },
            ],
        }
        expect(normalizeRealEstateParams(stored).mortgages.map(m => m.splitPct)).toEqual([75, 25])
    })

    it('keeps legacy principals when there is additional equity', () => {
        // Splitting over price minus cash equity made them 65.6% and 21.9%: 43,750 not financed
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            additionalEquity: [{ name: 'Pillar 2', amount: 50000 }],
            mortgages: [
                { name: '1st Mortgage', principal: 262500, interestRate: 1.5, termYears: 25, amortize: true },
                { name: '2nd Mortgage', principal: 87500, interestRate: 2, termYears: 15, amortize: true },
            ],
        }
        const s = computeRealEstateSnapshot(normalizeRealEstateParams(stored))
        expect(s.mortgageDetails.map(m => m.principal)).toEqual([262500, 87500])
        expect(s.financingGap).toBeCloseTo(0, 6)
    })

    it('splits legacy mortgages without a principal evenly', () => {
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            mortgages: [
                { name: '1st Mortgage', interestRate: 1.5, termYears: 25, amortize: false },
                { name: '2nd Mortgage', interestRate: 2, termYears: 15, amortize: true },
            ],
        }
        expect(normalizeRealEstateParams(stored).mortgages.map(m => m.splitPct)).toEqual([50, 50])
    })

    it('copies the lists instead of sharing them', () => {
        const stored: RealEstateSimulatorParams = JSON.parse(JSON.stringify(RENTAL))
        const result = normalizeRealEstateParams(stored)
        result.mortgages[0].splitPct = 0
        result.additionalEquity.push({ name: 'Gift', amount: 1 })
        expect(stored.mortgages[0].splitPct).toBe(75)
        expect(stored.additionalEquity).toHaveLength(1)
    })

    it('hands out a fresh default case each time', () => {
        defaultRealEstateParams().mortgages.push({ name: 'Extra', splitPct: 0, interestRate: 0, termYears: 1, amortize: true })
        expect(defaultRealEstateParams().mortgages).toHaveLength(1)
    })
})

describe('comparison chart and legacy cases', () => {
    it('counts the mortgage once the case is normalized, as the page does', () => {
        // Without normalizing, the chart sees no mortgage and shows 26.6% every year
        const yields = computeRealEstateAnnualYield(normalizeRealEstateParams(LEGACY_CASE), 3)
        expect(yields[0]).toBeCloseTo(20.69110809046646, 6)
        expect(yields[1]).toBeCloseTo(20.891804922850795, 6)
        expect(yields[2]).toBeCloseTo(21.095532991061678, 6)
    })
})

// The values below are what RealEstateSimulatorView.vue computed before its math moved here
describe('computeRealEstateSnapshot — rental worth less than its price', () => {
    const s = computeRealEstateSnapshot(RENTAL)

    it('finances the price minus all equity, with LTV on the lower market value', () => {
        expectFields(s, {
            totalEquity: 200000,
            totalMortgageNeeded: 600000,
            totalSplitPct: 100,
            loanToValuePct: 80,
            equityContributionPct: 25,
            totalAnnualMortgagePayments: 18333.156610038834,
            totalMonthlyMortgagePayments: 1527.7630508365694,
        })
    })

    it('details each mortgage', () => {
        expect(s.mortgageDetails.map(m => m.name)).toEqual(['1st Mortgage', '2nd Mortgage'])
        expectFields(s.mortgageDetails[0], {
            principal: 450000,
            monthlyPayment: 562.5,
            annualPayment: 6750,
            totalInterest: 6750,
            interestToPrincipalRatio: 1.5,
        })
        expectFields(s.mortgageDetails[1], {
            principal: 150000,
            monthlyPayment: 965.2630508365694,
            annualPayment: 11583.156610038834,
            totalInterest: 23747.349150582508,
            interestToPrincipalRatio: 15.83156610038834,
        })
    })

    it('takes one-time costs on the price paid', () => {
        expectFields(s, {
            transferTaxCost: 24000,
            notaryFeeCost: 1600,
            landRegistryCost: 800,
            totalOneTimeCosts: 27900,
            totalPurchaseCost: 827900,
            totalInvested: 227900,
        })
    })

    it('takes maintenance on the market value and the incidental reserve on the price', () => {
        expectFields(s, {
            incidentalCost: 8000,
            maintenanceCost: 7500,
            vacancyCost: 1200,
            managementCost: 1800,
            totalRecurringCosts: 15300,
            annualRent: 30000,
            simplifiedTaxableIncome: 6000,
        })
    })

    it('computes the returns', () => {
        expectFields(s, {
            noi: 14700,
            grossAnnualReturn: 4,
            capRate: 1.96,
            leveragedCashFlow: -3633.1566100388336,
            // (12,300 fixed costs + 18,333 mortgage payments) / (12 × (1 − 4% vacancy − 6% management))
            breakevenMonthlyRent: 2836.4033898184102,
            leveredYield: 2.514558842156905,
            avgLeveredYield: 3.183421694980583,
            totalLeveredYield: 10.014558842156905,
            avgTotalLeveredYield: 10.683421694980582,
        })
    })

    it('charges vacancy and management on the breakeven rent itself, so it leaves no cash flow', () => {
        const atBreakeven = computeRealEstateSnapshot({ ...RENTAL, monthlyRent: s.breakevenMonthlyRent ?? NaN })
        expect(atBreakeven.leveragedCashFlow).toBeCloseTo(0, 6)
    })

    it('has no breakeven rent when vacancy and management take the whole rent', () => {
        expect(computeRealEstateSnapshot({ ...RENTAL, vacancyPct: 70, managementPct: 30 }).breakevenMonthlyRent).toBeNull()
    })

    it('computes the cost of owning and the Swiss limits for a rental', () => {
        expectFields(s, {
            // Interest and the recurring costs without vacancy and management, which only a landlord pays
            monthlyRentEquivalent: 1837.5,
            monthlyLinearPrincipal: 833.3333333333334,
            totalMonthlyHousingCost: 2802.763050836569,
            // The rent pays the costs first: only the 3,633 a year it doesn't cover comes out of the income
            monthlyPaidFromIncome: 302.76305083656945,
            affordabilityRatio: 3.0276305083656947,
            pricePerSquareMeter: 8000,
            swissFirstMortgage: 533333.3333333334,
            swissSecondMortgage: 66666.66666666663,
            swissMinEquity: 200000,
        })
    })

    it('takes nothing from the income when the rent covers the costs', () => {
        expectFields(computeRealEstateSnapshot({ ...RENTAL, monthlyRent: 5000 }), {
            monthlyPaidFromIncome: 0,
            affordabilityRatio: 0,
        })
    })
})

describe('computeRealEstateSnapshot — financing gap', () => {
    const [first, second] = RENTAL.mortgages

    it('is 0 when the mortgages finance the price minus the equity', () => {
        expect(computeRealEstateSnapshot(RENTAL).financingGap).toBeCloseTo(0, 6)
    })

    it('is the whole amount to finance when there is no mortgage', () => {
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages: [] }).financingGap).toBeCloseTo(600000, 6)
    })

    it('is what splits under 100% leave unfinanced', () => {
        const mortgages = [{ ...first, splitPct: 60 }, { ...second, splitPct: 20 }, { ...second, name: '3rd Mortgage', splitPct: 10 }]
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages }).financingGap).toBeCloseTo(60000, 6)
    })

    it('is negative when the splits borrow more than needed', () => {
        const mortgages = [{ ...first, splitPct: 75 }, { ...second, splitPct: 35 }]
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages }).financingGap).toBeCloseTo(-60000, 6)
    })
})

describe('computeRealEstateSnapshot — own use, detailed costs', () => {
    const s = computeRealEstateSnapshot(OWN_USE_DETAILED)

    it('earns no rent and pays no vacancy or management', () => {
        expectFields(s, {
            annualRent: 0,
            vacancyCost: 0,
            managementCost: 0,
            simplifiedTaxableIncome: 0,
            totalRecurringCosts: 11000,
            noi: -11000,
            grossAnnualReturn: 0,
            capRate: -1.1,
            leveragedCashFlow: -49146.890477965935,
            totalLeveredYield: -10.314654784625967,
            monthlyRentEquivalent: 2166.6666666666665,
            // Without rent, the whole housing cost comes out of the income
            totalMonthlyHousingCost: 4095.5742064971614,
            monthlyPaidFromIncome: 4095.5742064971614,
            affordabilityRatio: 32.764593651977286,
        })
    })

    it('uses the own-use Swiss limits and has no price per m²', () => {
        expectFields(s, {
            swissFirstMortgage: 666666.6666666666,
            swissSecondMortgage: 133333.33333333337,
            swissMinEquity: 200000,
            pricePerSquareMeter: null,
        })
    })
})

describe('computeRealEstateSnapshot — nothing to divide by', () => {
    const s = computeRealEstateSnapshot(EMPTY)

    it('returns 0 instead of dividing by 0', () => {
        expectFields(s, {
            totalEquity: 0,
            totalMortgageNeeded: 300000,
            loanToValuePct: 0,
            equityContributionPct: 0,
            grossAnnualReturn: 0,
            capRate: 0,
            leveredYield: 0,
            avgLeveredYield: 0,
            totalLeveredYield: 0,
            avgTotalLeveredYield: 0,
            affordabilityRatio: 0,
            pricePerSquareMeter: null,
        })
        expect(s.mortgageDetails).toEqual([])
        expectAllFinite(s)
    })
})

describe('computeRealEstateSnapshot — cleared fields', () => {
    const s = computeRealEstateSnapshot(CLEARED)

    it('counts a cleared field as 0', () => {
        expectFields(s, {
            totalEquity: 50000,
            totalMortgageNeeded: 0,
            totalInvested: 51500,
            annualRent: 0,
            totalRecurringCosts: 12300,
            leveragedCashFlow: -12300,
            totalLeveredYield: 5.4,
            pricePerSquareMeter: 0,
        })
        expectAllFinite(s)
    })
})

describe('computeRealEstateSnapshot — stored mortgage without a term', () => {
    // The stored type requires termYears, so a malformed case needs the cast
    const stored = {
        mortgages: [{ name: 'Old', splitPct: 100, interestRate: 1.5, amortize: true }],
    } as unknown as StoredRealEstateParams

    it('behaves like a cleared Term field and agrees with the chart', () => {
        const params = normalizeRealEstateParams(stored)
        expect(() => computeRealEstateSnapshot(params)).not.toThrow()
        const s = computeRealEstateSnapshot(params)
        expectAllFinite(s)
        expect(computeRealEstateAnnualYield(params, 1)[0]).toBe(s.totalLeveredYield)
    })

    it('shows no interest instead of minus the principal', () => {
        // Was −900,000 and an Interest / Principal ratio of −100%
        const [md] = computeRealEstateSnapshot(normalizeRealEstateParams(stored)).mortgageDetails
        expectFields(md, { totalInterest: 0, interestToPrincipalRatio: 0 })
    })
})

describe('computeRealEstateSnapshot — interest-only mortgage with a cleared term', () => {
    // The Term field is hidden for an interest-only mortgage, but keeps a value cleared
    // before Amortize was switched off
    const [first, second] = RENTAL.mortgages
    const params = { ...RENTAL, mortgages: [{ ...first, termYears: null }, second] } as unknown as RealEstateSimulatorParams
    const s = computeRealEstateSnapshot(params)

    it('still charges the interest in the payments and the cash flow', () => {
        // 450,000 at 1.5%; the totals are the rental case's, where the term is set
        expectFields(s.mortgageDetails[0], { monthlyPayment: 562.5, annualPayment: 6750, totalInterest: 6750 })
        expectFields(s, {
            totalMonthlyMortgagePayments: 1527.7630508365694,
            leveragedCashFlow: -3633.1566100388336,
        })
    })
})

describe('computeRealEstateSnapshot — cleared Interest Rate and Term', () => {
    // The print view shows them, and printed "%" and " years" for a cleared field
    const [first, second] = RENTAL.mortgages
    const params = { ...RENTAL, mortgages: [first, { ...second, interestRate: null, termYears: null }] } as unknown as RealEstateSimulatorParams

    it('reports them as the 0 the math used', () => {
        const md = computeRealEstateSnapshot(params).mortgageDetails[1]
        expect(md.interestRate).toBe(0)
        expect(md.termYears).toBe(0)
    })
})

describe('computeRealEstateSnapshot — legacy case', () => {
    it('shows what the page showed after loading the case', () => {
        const s = computeRealEstateSnapshot(normalizeRealEstateParams(LEGACY_CASE))
        expectFields(s, {
            totalMortgageNeeded: 400000,
            leveragedCashFlow: -2596.9436593450955,
            totalLeveredYield: 20.69110809046646,
            // A rental: the rent covers all but 2,597 of the yearly costs
            affordabilityRatio: 2.7051496451511414,
        })
    })
})

describe('page and comparison chart agree', () => {
    const cases: Array<[string, RealEstateSimulatorParams]> = [
        ['rental', RENTAL],
        ['own use', OWN_USE_DETAILED],
        ['nothing to divide by', EMPTY],
        ['cleared fields', CLEARED],
        ['legacy case', normalizeRealEstateParams(LEGACY_CASE)],
    ]

    it.each(cases)('year 1 of the chart is the page yield (%s)', (_, params) => {
        expect(computeRealEstateAnnualYield(params, 1)[0]).toBe(computeRealEstateSnapshot(params).totalLeveredYield)
    })
})
