import { describe, it, expect } from 'vitest'
import {
    computeAmortizationSchedule,
    computeRealEstateProjection,
    computeRealEstateReturn,
    computeRealEstateSnapshot,
    defaultRealEstateParams,
    normalizeRealEstateParams,
    swissMortgageRules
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
    mortgages: [
        { name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: true }
    ],
    grossAnnualIncome: 150000,
    housingPriceIncreasePct: 0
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
        {
            name: '1st Mortgage',
            splitPct: 75,
            interestRate: 1.5,
            termYears: 25,
            amortize: false,
            amortizationType: 'annuity'
        },
        {
            name: '2nd Mortgage',
            splitPct: 25,
            interestRate: 2,
            termYears: 15,
            amortize: true,
            amortizationType: 'annuity'
        }
    ],
    grossAnnualIncome: 120000,
    housingPriceIncreasePct: 2,
    rentIncreasePct: 0,
    costInflationPct: 0,
    incomeTaxPct: 0,
    gainsTaxPct: 0,
    imputedRentalValue: 0,
    holdingYears: 15,
    sellingCostPct: 2.5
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
    mortgages: [
        {
            name: '1st Mortgage',
            splitPct: 100,
            interestRate: 2,
            termYears: 25,
            amortize: true,
            amortizationType: 'annuity'
        }
    ],
    grossAnnualIncome: 150000,
    housingPriceIncreasePct: 0,
    rentIncreasePct: 0,
    costInflationPct: 0,
    incomeTaxPct: 0,
    gainsTaxPct: 0,
    imputedRentalValue: 0,
    holdingYears: 30,
    sellingCostPct: 0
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
    mortgages: [
        {
            name: '1st Mortgage',
            principal: 400000,
            interestRate: 1.5,
            termYears: 25,
            amortize: true
        }
    ],
    grossMonthlyIncome: 8000,
    housingPriceIncreasePct: 2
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
    housingPriceIncreasePct: 0
}

// The page's inputs are null while the user clears a field
const CLEARED = {
    ...RENTAL,
    purchasePrice: null,
    monthlyRent: null,
    cashEquity: null
} as unknown as RealEstateSimulatorParams

// A rental bought for 500,000 with 200,000 down and no purchase costs: 24,000 rent, 5,000 of
// costs (1% incidental) and a 300,000 interest-only mortgage at 2%, so 13,000 cash flow a year
const PROJECTED: RealEstateSimulatorParams = {
    purchasePrice: 500000,
    marketValue: 500000,
    squareMeters: 50,
    monthlyRent: 2000,
    isRental: true,
    propertyTax: 0,
    insurance: 0,
    maintenancePct: 0,
    otherCosts: 0,
    useSimpleCosts: true,
    vacancyPct: 0,
    managementPct: 0,
    renovationFund: 0,
    incidentalPct: 1,
    transferTaxPct: 0,
    notaryFeePct: 0,
    landRegistryPct: 0,
    mortgageDeedCost: 0,
    cashEquity: 200000,
    additionalEquity: [],
    mortgages: [
        { name: '1st Mortgage', splitPct: 100, interestRate: 2, termYears: 25, amortize: false }
    ],
    grossAnnualIncome: 100000,
    housingPriceIncreasePct: 2
}

// 120,000 at 2% paid back in equal parts over 10 years: 1,000 off the balance each month
const LINEAR: RealEstateSimulatorParams = {
    ...OWN_USE_DETAILED,
    purchasePrice: 150000,
    marketValue: 150000,
    cashEquity: 30000,
    mortgages: [
        {
            name: '1st Mortgage',
            splitPct: 100,
            interestRate: 2,
            termYears: 10,
            amortize: true,
            amortizationType: 'linear'
        }
    ]
}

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
        expect(swissMortgageRules(false)).toEqual({
            maxLtvPct: 80,
            minEquityPct: 20,
            amortizationYears: 15
        })
    })

    it('requires 25% equity and 10 years to amortize for a rental', () => {
        expect(swissMortgageRules(true)).toEqual({
            maxLtvPct: 75,
            minEquityPct: 25,
            amortizationYears: 10
        })
    })
})

describe('computeRealEstateProjection — property use', () => {
    const years = 3
    const rental = computeRealEstateProjection({ ...BASE_PARAMS, isRental: true }, years)
    const ownUse = computeRealEstateProjection({ ...BASE_PARAMS, isRental: false }, years)

    it('treats cases saved without the setting as rentals', () => {
        expect(computeRealEstateProjection(BASE_PARAMS, years)).toEqual(rental)
    })

    it('counts the rent a home you live in saves, without vacancy or management', () => {
        // The same 36,000 rent, without the 5% vacancy and 5% management only a landlord pays
        for (let y = 0; y < years; y++) {
            expect(ownUse[y].cashFlow - rental[y].cashFlow).toBeCloseTo(3600, 6)
        }
    })
})

describe('computeAmortizationSchedule — pinned values', () => {
    it('runs 5 years past the last amortizing term when a mortgage is interest-only', () => {
        expect(computeAmortizationSchedule(RENTAL)).toHaveLength(20)
    })

    it('pins the principal paid in year 1', () => {
        expect(computeAmortizationSchedule(RENTAL)[0].totalPrincipal).toBeCloseTo(
            8662.274294352645,
            6
        )
    })
})

describe('computeRealEstateProjection', () => {
    it('compounds the value and adds up the cash flow', () => {
        const [y1, y2] = computeRealEstateProjection(PROJECTED, 2)
        expectFields(y1, {
            rent: 24000,
            recurringCosts: 5000,
            noi: 19000,
            interest: 6000,
            principal: 0,
            cashFlow: 13000,
            marketValue: 510000,
            debt: 300000,
            // A sale leaves 510,000 − 300,000; plus the 13,000 cash flow, on the 200,000 put in
            saleProceeds: 210000,
            netWorth: 223000,
            growthPct: 11.5
        })
        // 2% on 510,000, not on the price again
        expectFields(y2, { marketValue: 520200, netWorth: 246200, growthPct: 23.1 })
    })

    it('projects as many years as asked, past the end of the mortgage', () => {
        expect(computeRealEstateProjection(PROJECTED, 30).map((y) => y.year)).toEqual(
            Array.from({ length: 30 }, (_, i) => i + 1)
        )
    })

    it('stops paying a mortgage once it is paid off', () => {
        const years = computeRealEstateProjection(RENTAL, 16)
        // The 2nd mortgage ends after 15 years; the interest-only 1st one keeps charging 1.5% of 450,000
        expect(years[14].principal).toBeGreaterThan(0)
        expectFields(years[15], { principal: 0, interest: 6750, debt: 450000 })
    })

    it('grows the rent and the costs each year', () => {
        const y3 = computeRealEstateProjection(
            { ...PROJECTED, rentIncreasePct: 3, costInflationPct: 2 },
            3
        )[2]
        // 24,000 × 1.03² and 5,000 × 1.02²
        expectFields(y3, { rent: 25461.6, recurringCosts: 5202, noi: 20259.6 })
    })

    it('takes vacancy and management on the grown rent, not with the cost inflation', () => {
        const detailed = {
            ...PROJECTED,
            useSimpleCosts: false,
            insurance: 1000,
            vacancyPct: 5,
            managementPct: 5,
            rentIncreasePct: 10,
            costInflationPct: 5
        }
        // 1,000 insurance × 1.05 + 10% of 26,400
        expectFields(computeRealEstateProjection(detailed, 2)[1], {
            rent: 26400,
            recurringCosts: 3690
        })
    })

    it('pays the mortgage down', () => {
        const linear = {
            ...PROJECTED,
            mortgages: [
                { ...PROJECTED.mortgages[0], amortize: true, amortizationType: 'linear' as const }
            ]
        }
        // 12,000 a year off 300,000; the interest on the balances 300,000 … 289,000 at 2% / 12
        expectFields(computeRealEstateProjection(linear, 1)[0], {
            interest: 5890,
            principal: 12000,
            cashFlow: 1110,
            debt: 288000,
            netWorth: 223110
        })
    })

    it('taxes the rent net of the costs and the interest', () => {
        const [y1] = computeRealEstateProjection({ ...PROJECTED, incomeTaxPct: 25 }, 1)
        expectFields(y1, {
            taxableIncome: 13000,
            incomeTax: 3250,
            afterTaxCashFlow: 9750,
            netWorth: 219750
        })
    })

    it('lowers the tax on the other income with a loss', () => {
        // 6,000 rent − 5,000 costs − 6,000 interest
        const [y1] = computeRealEstateProjection(
            { ...PROJECTED, monthlyRent: 500, incomeTaxPct: 25 },
            1
        )
        expectFields(y1, {
            taxableIncome: -5000,
            incomeTax: -1250,
            cashFlow: -5000,
            afterTaxCashFlow: -3750
        })
    })

    it('takes the gains tax off a sale', () => {
        // 20% of the 10,000 the value gained
        expectFields(computeRealEstateProjection({ ...PROJECTED, gainsTaxPct: 20 }, 1)[0], {
            gainsTax: 2000,
            netWorth: 221000
        })
    })

    it('pays the selling costs out of a sale', () => {
        // 3% of the 510,000 sale price: 510,000 − 15,300 − 300,000, plus the 13,000 cash flow
        expectFields(computeRealEstateProjection({ ...PROJECTED, sellingCostPct: 3 }, 1)[0], {
            saleProceeds: 194700,
            netWorth: 207700,
            growthPct: 3.85
        })
    })

    it('counts a cleared selling cost as none', () => {
        const cleared = {
            ...PROJECTED,
            sellingCostPct: null
        } as unknown as RealEstateSimulatorParams
        expectFields(computeRealEstateProjection(cleared, 1)[0], {
            saleProceeds: 210000,
            netWorth: 223000
        })
    })

    it('takes the selling costs off the gain before the gains tax', () => {
        // 20% of 510,000 − 5,100 selling costs − the 500,000 price
        expectFields(
            computeRealEstateProjection({ ...PROJECTED, sellingCostPct: 1, gainsTaxPct: 20 }, 1)[0],
            {
                gainsTax: 980,
                saleProceeds: 203920,
                netWorth: 216920
            }
        )
    })

    it('counts the purchase costs in the cash put in and in the cost of the property', () => {
        // 10,000 of transfer tax: 210,000 put in, and the 10,000 gain is no gain
        const [y1] = computeRealEstateProjection(
            { ...PROJECTED, transferTaxPct: 2, gainsTaxPct: 20 },
            1
        )
        expectFields(y1, { gainsTax: 0, netWorth: 223000, growthPct: (223000 / 210000 - 1) * 100 })
    })

    it('starts with the loss of a price above the market value', () => {
        // Paid 500,000 for 400,000: worth 408,000 after a year, still owing 300,000
        expectFields(computeRealEstateProjection({ ...PROJECTED, marketValue: 400000 }, 1)[0], {
            netWorth: 121000,
            growthPct: -39.5
        })
    })

    describe('a home you live in', () => {
        const OWN = { ...PROJECTED, isRental: false, incomeTaxPct: 30 }

        it('counts the rent it saves as its rent', () => {
            // The 24,000 rent you'd pay to live there, minus 5,000 of costs and 6,000 of interest
            expectFields(computeRealEstateProjection(OWN, 1)[0], {
                rent: 24000,
                noi: 19000,
                cashFlow: 13000
            })
        })

        it('charges no vacancy or management on the rent it saves', () => {
            // 1,000 of insurance; 5% vacancy and 5% management would add 2,400
            const detailed = {
                ...OWN,
                useSimpleCosts: false,
                insurance: 1000,
                vacancyPct: 5,
                managementPct: 5
            }
            expectFields(computeRealEstateProjection(detailed, 1)[0], {
                recurringCosts: 1000,
                noi: 23000
            })
        })

        it('is taxed on its imputed rental value, net of the interest and the costs', () => {
            // 15,000 − 6,000 interest − 5,000 costs; the rent it saves is not income
            const [y1] = computeRealEstateProjection({ ...OWN, imputedRentalValue: 15000 }, 1)
            expectFields(y1, { taxableIncome: 4000, incomeTax: 1200, afterTaxCashFlow: 11800 })
        })

        it('grows the imputed rental value with the rent', () => {
            const y2 = computeRealEstateProjection(
                { ...OWN, imputedRentalValue: 15000, rentIncreasePct: 10 },
                2
            )[1]
            expectFields(y2, { taxableIncome: 5500 })
        })

        it('deducts nothing without an imputed rental value', () => {
            // Spain, or Switzerland from 2029: no imputed rent, and no deductions either
            expectFields(computeRealEstateProjection(OWN, 1)[0], {
                taxableIncome: 0,
                incomeTax: 0,
                afterTaxCashFlow: 13000
            })
        })
    })

    it('shows no growth when nothing was put in', () => {
        const years = computeRealEstateProjection(EMPTY, 3)
        expect(years.map((y) => y.growthPct)).toEqual([0, 0, 0])
    })
})

describe('computeRealEstateReturn', () => {
    it('earns the year-1 yield after tax when held for a year', () => {
        // 9,750 after 25% income tax, and the sale leaves 510,000 − 300,000 − 2,000 of 20% gains
        // tax, on the 200,000 put in. With the value flat: 9,750 and the 200,000 back.
        expectFields(
            computeRealEstateReturn({
                ...PROJECTED,
                holdingYears: 1,
                incomeTaxPct: 25,
                gainsTaxPct: 20
            }),
            {
                years: 1,
                irr: 8.875,
                irrWithoutAppreciation: 4.875,
                equityMultiple: 1.08875
            }
        )
    })

    it('compounds over the holding period', () => {
        // 13,000 a year for 10 years, then 609,497 − 300,000 from the sale. With the value flat it
        // is 13,000 a year and the 200,000 back: 6.5%.
        expectFields(computeRealEstateReturn({ ...PROJECTED, holdingYears: 10 }), {
            years: 10,
            irr: 9.944393434598167,
            irrWithoutAppreciation: 6.5,
            equityMultiple: 2.1974860499868933
        })
    })

    it('counts the purchase costs and the selling costs', () => {
        // 210,000 put in with the 10,000 transfer tax; 13,000 + 194,700 back after 15,300 of selling costs
        expectFields(
            computeRealEstateReturn({
                ...PROJECTED,
                holdingYears: 1,
                transferTaxPct: 2,
                sellingCostPct: 3
            }),
            {
                irr: (207700 / 210000 - 1) * 100
            }
        )
    })

    it('sells at the market value, so paying above it is a loss', () => {
        // Paid 500,000 for 400,000: 13,000 + 408,000 − 300,000 back on the 200,000
        expectFields(
            computeRealEstateReturn({ ...PROJECTED, holdingYears: 1, marketValue: 400000 }),
            { irr: -39.5, equityMultiple: 0.605 }
        )
    })

    it("counts what the owner pays in when the rent doesn't cover the costs", () => {
        // 5,000 a year on top of the 200,000; the 2nd year's sale leaves 220,200
        expectFields(computeRealEstateReturn({ ...PROJECTED, holdingYears: 2, monthlyRent: 500 }), {
            irr: 2.48795110762876,
            equityMultiple: 1.0497560975609757
        })
    })

    it('pins the rental case over its 15 years', () => {
        expectFields(computeRealEstateReturn(RENTAL), {
            years: 15,
            irr: 4.751139056214017,
            irrWithoutAppreciation: -0.03025509245344438,
            equityMultiple: 1.9031607357975717
        })
    })

    it("has no IRR when the sale doesn't even repay the debt", () => {
        // Worth 255,000 after a year against 300,000 of debt: nothing comes back
        expectFields(
            computeRealEstateReturn({ ...PROJECTED, holdingYears: 1, marketValue: 250000 }),
            { irr: null, equityMultiple: 0 }
        )
    })

    it('counts the rent a home you live in saves, untaxed', () => {
        // The 24,000 rent saved leaves 13,000 a year, and without an imputed rental value none of
        // it is taxed (a rental would pay 25% on it); the sale leaves 510,000 − 300,000 on the
        // 200,000 put in. With the value flat: 13,000 and the 200,000 back.
        expectFields(
            computeRealEstateReturn({
                ...PROJECTED,
                isRental: false,
                holdingYears: 1,
                incomeTaxPct: 25
            }),
            {
                years: 1,
                irr: 11.5,
                irrWithoutAppreciation: 6.5,
                equityMultiple: 1.115
            }
        )
    })

    it('has no return when nothing was put in', () => {
        expectFields(computeRealEstateReturn(EMPTY), {
            irr: null,
            irrWithoutAppreciation: null,
            equityMultiple: null
        })
    })

    it('holds for 1 to 50 years', () => {
        const cleared = { ...PROJECTED, holdingYears: null } as unknown as RealEstateSimulatorParams
        expect(computeRealEstateReturn(cleared).years).toBe(1)
        expect(computeRealEstateReturn({ ...PROJECTED, holdingYears: 80 }).years).toBe(50)
        expect(computeRealEstateReturn(normalizeRealEstateParams({})).years).toBe(20)
    })

    it('stays finite with cleared fields', () => {
        expectFields(computeRealEstateReturn(CLEARED), { irr: 14.801870320116 })
    })
})

describe('linear amortization', () => {
    it('takes the same principal off every year, so the interest falls', () => {
        const schedule = computeAmortizationSchedule(LINEAR)
        expect(schedule).toHaveLength(10)
        // Year 1: interest on the balances 120,000, 119,000 … 109,000 at 2% / 12
        expectFields(schedule[0], {
            totalPrincipal: 12000,
            totalInterest: 2290,
            totalEnding: 108000
        })
        // Year 2: the balances 108,000 … 97,000
        expectFields(schedule[1], {
            totalPrincipal: 12000,
            totalInterest: 2050,
            totalEnding: 96000
        })
        expectFields(schedule[9], { totalPrincipal: 12000, totalEnding: 0 })
    })

    it('shows the year-1 payments and the interest over the whole term', () => {
        const [md] = computeRealEstateSnapshot(LINEAR).mortgageDetails
        expectFields(md, {
            annualPayment: 14290,
            monthlyPayment: 14290 / 12,
            totalInterest: 12100,
            interestToPrincipalRatio: (12100 / 120000) * 100
        })
    })

    it('charges the year-1 payments in the cash flow', () => {
        // Own use: the 36,000 rent it saves, less 5,050 of costs (1,000 tax + 500 insurance + 0.7% of
        // 150,000 + 2,500 renovation)
        expectFields(computeRealEstateSnapshot(LINEAR), {
            totalAnnualMortgagePayments: 14290,
            leveragedCashFlow: 16660
        })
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
            // The whole 400,000 financed (price minus cash equity), as an annuity
            mortgages: [
                {
                    name: '1st Mortgage',
                    splitPct: 100,
                    interestRate: 1.5,
                    termYears: 25,
                    amortize: true,
                    amortizationType: 'annuity'
                }
            ],
            grossAnnualIncome: 96000,
            housingPriceIncreasePct: 2,
            rentIncreasePct: 1.5,
            costInflationPct: 1.5,
            incomeTaxPct: 0,
            gainsTaxPct: 0,
            imputedRentalValue: 0,
            holdingYears: 20,
            sellingCostPct: 3
        })
    })

    it('keeps a linear repayment', () => {
        expect(normalizeRealEstateParams(LINEAR).mortgages[0].amortizationType).toBe('linear')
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

    it('starts a new case as a home you live in, and keeps a case saved before the switch a rental', () => {
        expect(normalizeRealEstateParams({}).isRental).toBe(false)
        expect(normalizeRealEstateParams(LEGACY_CASE).isRental).toBe(true)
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
        const stored: StoredRealEstateParams = {
            ...OWN_USE_DETAILED,
            mortgages: [{ ...mortgage, splitPct: 80 }]
        }
        expect(normalizeRealEstateParams(stored).mortgages[0].splitPct).toBe(100)
        const legacy: StoredRealEstateParams = {
            purchasePrice: 100000,
            cashEquity: 100000,
            mortgages: [
                {
                    name: '1st Mortgage',
                    principal: 5000,
                    interestRate: 1.5,
                    termYears: 25,
                    amortize: true
                }
            ]
        }
        expect(normalizeRealEstateParams(legacy).mortgages[0].splitPct).toBe(100)
    })

    it('keeps the ratio between legacy principals', () => {
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            mortgages: [
                {
                    name: '1st Mortgage',
                    principal: 300000,
                    interestRate: 1.5,
                    termYears: 25,
                    amortize: true
                },
                {
                    name: '2nd Mortgage',
                    principal: 100000,
                    interestRate: 2,
                    termYears: 15,
                    amortize: true
                }
            ]
        }
        expect(normalizeRealEstateParams(stored).mortgages.map((m) => m.splitPct)).toEqual([75, 25])
    })

    it('keeps legacy principals when there is additional equity', () => {
        // Splitting over price minus cash equity made them 65.6% and 21.9%: 43,750 not financed
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            additionalEquity: [{ name: 'Pillar 2', amount: 50000 }],
            mortgages: [
                {
                    name: '1st Mortgage',
                    principal: 262500,
                    interestRate: 1.5,
                    termYears: 25,
                    amortize: true
                },
                {
                    name: '2nd Mortgage',
                    principal: 87500,
                    interestRate: 2,
                    termYears: 15,
                    amortize: true
                }
            ]
        }
        const s = computeRealEstateSnapshot(normalizeRealEstateParams(stored))
        expect(s.mortgageDetails.map((m) => m.principal)).toEqual([262500, 87500])
        expect(s.financingGap).toBeCloseTo(0, 6)
    })

    it('splits legacy mortgages without a principal evenly', () => {
        const stored: StoredRealEstateParams = {
            ...LEGACY_CASE,
            mortgages: [
                { name: '1st Mortgage', interestRate: 1.5, termYears: 25, amortize: false },
                { name: '2nd Mortgage', interestRate: 2, termYears: 15, amortize: true }
            ]
        }
        expect(normalizeRealEstateParams(stored).mortgages.map((m) => m.splitPct)).toEqual([50, 50])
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
        defaultRealEstateParams().mortgages.push({
            name: 'Extra',
            splitPct: 0,
            interestRate: 0,
            termYears: 1,
            amortize: true
        })
        expect(defaultRealEstateParams().mortgages).toHaveLength(1)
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
            totalMonthlyMortgagePayments: 1527.7630508365694
        })
    })

    it('details each mortgage', () => {
        expect(s.mortgageDetails.map((m) => m.name)).toEqual(['1st Mortgage', '2nd Mortgage'])
        expectFields(s.mortgageDetails[0], {
            principal: 450000,
            monthlyPayment: 562.5,
            annualPayment: 6750,
            totalInterest: 6750,
            interestToPrincipalRatio: 1.5
        })
        expectFields(s.mortgageDetails[1], {
            principal: 150000,
            monthlyPayment: 965.2630508365694,
            annualPayment: 11583.156610038834,
            totalInterest: 23747.349150582508,
            interestToPrincipalRatio: 15.83156610038834
        })
    })

    it('takes one-time costs on the price paid', () => {
        expectFields(s, {
            transferTaxCost: 24000,
            notaryFeeCost: 1600,
            landRegistryCost: 800,
            totalOneTimeCosts: 27900,
            totalPurchaseCost: 827900,
            totalInvested: 227900
        })
    })

    it('takes maintenance on the market value and the incidental reserve on the price', () => {
        expectFields(s, {
            incidentalCost: 8000,
            maintenanceCost: 7500,
            vacancyCost: 1200,
            managementCost: 1800,
            totalRecurringCosts: 15300,
            annualRent: 30000
        })
    })

    it('taxes the rent net of the costs and the year-1 interest', () => {
        // 14,700 NOI − 6,750 interest on the 1st mortgage − the 2nd's 11,583.16 of payments less its 8,662.27 of principal
        expectFields(s, { taxableIncome: 5029.117684313811 })
    })

    it('computes the returns', () => {
        expectFields(s, {
            noi: 14700,
            grossAnnualReturn: 4,
            capRate: 1.96,
            leveragedCashFlow: -3633.1566100388336,
            // (12,300 fixed costs + 18,333 mortgage payments) / (12 × (1 − 4% vacancy − 6% management))
            breakevenMonthlyRent: 2836.4033898184102,
            // On the 227,900 put in: 200,000 of equity and 27,900 of purchase costs
            leveredYield: 2.2067212305018904,
            avgLeveredYield: 2.793700478262908,
            totalLeveredYield: 8.788555368281619,
            avgTotalLeveredYield: 9.375534616042636
        })
    })

    it('charges vacancy and management on the breakeven rent itself, so it leaves no cash flow', () => {
        const atBreakeven = computeRealEstateSnapshot({
            ...RENTAL,
            monthlyRent: s.breakevenMonthlyRent ?? NaN
        })
        expect(atBreakeven.leveragedCashFlow).toBeCloseTo(0, 6)
    })

    it('has no breakeven rent when vacancy and management take the whole rent', () => {
        expect(
            computeRealEstateSnapshot({ ...RENTAL, vacancyPct: 70, managementPct: 30 })
                .breakevenMonthlyRent
        ).toBeNull()
    })

    it('computes the cost of owning and the Swiss limits for a rental', () => {
        expectFields(s, {
            // Interest and the recurring costs without vacancy and management, which only a landlord pays
            monthlyRentEquivalent: 1837.5,
            monthlyLinearPrincipal: 833.3333333333334,
            pricePerSquareMeter: 8000
        })
    })

    it('sets the Swiss limits on the lending value, the lower market value', () => {
        // Banks lend up to 75% of 750,000: 2/3 of it in the 1st mortgage, and the 50,000 paid
        // above the market value comes on top of the 25% equity
        expectFields(s, {
            swissFirstMortgage: 500000,
            swissSecondMortgage: 62500,
            swissMinEquity: 237500
        })
    })
})

describe('computeRealEstateSnapshot — financing gap', () => {
    const [first, second] = RENTAL.mortgages

    it('is 0 when the mortgages finance the price minus the equity', () => {
        expect(computeRealEstateSnapshot(RENTAL).financingGap).toBeCloseTo(0, 6)
    })

    it('is the whole amount to finance when there is no mortgage', () => {
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages: [] }).financingGap).toBeCloseTo(
            600000,
            6
        )
    })

    it('is what splits under 100% leave unfinanced', () => {
        const mortgages = [
            { ...first, splitPct: 60 },
            { ...second, splitPct: 20 },
            { ...second, name: '3rd Mortgage', splitPct: 10 }
        ]
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages }).financingGap).toBeCloseTo(
            60000,
            6
        )
    })

    it('is negative when the splits borrow more than needed', () => {
        const mortgages = [
            { ...first, splitPct: 75 },
            { ...second, splitPct: 35 }
        ]
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages }).financingGap).toBeCloseTo(
            -60000,
            6
        )
    })
})

describe('computeRealEstateSnapshot — taxes', () => {
    const s = computeRealEstateSnapshot({ ...PROJECTED, incomeTaxPct: 25, gainsTaxPct: 20 })

    it('takes the income tax off the cash flow', () => {
        expectFields(s, {
            taxableIncome: 13000,
            incomeTax: 3250,
            leveragedCashFlow: 13000,
            afterTaxCashFlow: 9750
        })
    })

    it('counts the appreciation net of the gains tax in the after-tax yield', () => {
        // (9,750 + 80% of the 10,000 appreciation) / 200,000, against (13,000 + 10,000) / 200,000 before tax
        expectFields(s, { totalLeveredYield: 11.5, afterTaxTotalLeveredYield: 8.875 })
    })

    it('leaves the yield as it is without tax rates', () => {
        expectFields(computeRealEstateSnapshot(RENTAL), {
            afterTaxTotalLeveredYield: 8.788555368281619
        })
    })
})

describe('page and projection agree on year 1', () => {
    const cases: Array<[string, RealEstateSimulatorParams]> = [
        ['rental', RENTAL],
        ['own use', { ...OWN_USE_DETAILED, imputedRentalValue: 20000 }],
        ['linear mortgage', LINEAR],
        ['nothing to divide by', EMPTY],
        ['cleared fields', CLEARED],
        ['legacy case', normalizeRealEstateParams(LEGACY_CASE)]
    ]

    it.each(cases)('the cash flow and the taxes (%s)', (_, params) => {
        const taxed = { ...params, incomeTaxPct: 30 }
        const s = computeRealEstateSnapshot(taxed)
        const [y1] = computeRealEstateProjection(taxed, 1)
        expect(y1.cashFlow).toBeCloseTo(s.leveragedCashFlow, 6)
        expect(y1.taxableIncome).toBeCloseTo(s.taxableIncome, 6)
        expect(y1.afterTaxCashFlow).toBeCloseTo(s.afterTaxCashFlow, 6)
    })
})

describe('computeRealEstateSnapshot — debt coverage and yields', () => {
    it('covers the interest with the NOI and returns the cash flow on the cash put in', () => {
        // 19,000 NOI against 6,000 of interest, a 13,000 cash flow on the 200,000 put in, and the
        // NOI on the 500,000 price
        expectFields(computeRealEstateSnapshot(PROJECTED), {
            debtServiceCoverageRatio: 19000 / 6000,
            cashOnCashReturn: 6.5,
            netYieldOnTotalCost: 3.8
        })
    })

    it('counts the principal in the payments and the purchase costs in the cost', () => {
        // 14,700 NOI against 18,333.16 of interest and principal; −3,633.16 on the 227,900 put in;
        // the NOI on the 800,000 price and 27,900 of purchase costs
        expectFields(computeRealEstateSnapshot(RENTAL), {
            debtServiceCoverageRatio: 0.8018259109809056,
            cashOnCashReturn: -1.5941889469235777,
            netYieldOnTotalCost: 1.7755767604783188
        })
    })

    it('returns the cash flow before tax', () => {
        // The 13,000 cash flow, not the 9,750 left after 25% income tax
        expectFields(computeRealEstateSnapshot({ ...PROJECTED, incomeTaxPct: 25 }), {
            cashOnCashReturn: 6.5
        })
    })

    it('has no coverage ratio without mortgage payments', () => {
        expectFields(computeRealEstateSnapshot({ ...PROJECTED, cashEquity: 500000 }), {
            debtServiceCoverageRatio: null
        })
    })
})

describe('computeRealEstateSnapshot — interest-rate stress test', () => {
    it('breaks even when the interest of an interest-only mortgage takes the whole NOI', () => {
        // 19,000 NOI on 300,000 borrowed at 2%: 9,000 interest at 3%, 12,000 at 4%
        const s = computeRealEstateSnapshot(PROJECTED)
        expectFields(s, { averageInterestRate: 2, breakevenInterestRate: (19000 / 300000) * 100 })
        expect(s.rateStress.map((r) => r.shift)).toEqual([1, 2])
        expectFields(s.rateStress[0], { averageInterestRate: 3, cashFlow: 10000 })
        expectFields(s.rateStress[1], { averageInterestRate: 4, cashFlow: 7000 })
    })

    it('moves every rate by the same points, recomputing the annuity', () => {
        // 450,000 interest-only at 1.5% and 150,000 over 15 years at 2%: 1.625% on average
        const s = computeRealEstateSnapshot(RENTAL)
        expectFields(s, { averageInterestRate: 1.625, breakevenInterestRate: 0.9415815483114152 })
        expectFields(s.rateStress[0], { averageInterestRate: 2.625, cashFlow: -8980.469525004031 })
        expectFields(s.rateStress[1], { averageInterestRate: 3.625, cashFlow: -14364.38266096664 })
    })

    it('leaves no cash flow at the break-even rate', () => {
        const s = computeRealEstateSnapshot(RENTAL)
        const shift = (s.breakevenInterestRate ?? NaN) - (s.averageInterestRate ?? NaN)
        const mortgages = RENTAL.mortgages.map((m) => ({
            ...m,
            interestRate: m.interestRate + shift
        }))
        expect(computeRealEstateSnapshot({ ...RENTAL, mortgages }).leveragedCashFlow).toBeCloseTo(
            0,
            6
        )
    })

    it('has no break-even when the principal alone takes more than the NOI', () => {
        // 30,000 a year paid back on 300,000 over 10 years, against 19,000 NOI, even at 0%
        const linear = {
            ...PROJECTED,
            mortgages: [
                {
                    ...PROJECTED.mortgages[0],
                    amortize: true,
                    termYears: 10,
                    amortizationType: 'linear' as const
                }
            ]
        }
        expectFields(computeRealEstateSnapshot(linear), { breakevenInterestRate: null })
    })

    it('has no break-even that needs a rate below 0%', () => {
        // 2,200 NOI against 150,000 at 0.5% and 150,000 at 3%: still 3,750 of interest with the
        // first one at 0%
        const mortgages = [
            { ...PROJECTED.mortgages[0], splitPct: 50, interestRate: 0.5 },
            { ...PROJECTED.mortgages[0], splitPct: 50, interestRate: 3 }
        ]
        expectFields(computeRealEstateSnapshot({ ...PROJECTED, monthlyRent: 600, mortgages }), {
            averageInterestRate: 1.75,
            breakevenInterestRate: null
        })
    })

    it('ignores a mortgage that finances nothing', () => {
        // 2,200 NOI on 300,000 borrowed at 2%: the empty mortgage at 1% doesn't stop the rate
        // falling below 1%
        const mortgages = [
            { ...PROJECTED.mortgages[0], splitPct: 100, interestRate: 2 },
            { ...PROJECTED.mortgages[0], splitPct: 0, interestRate: 1 }
        ]
        expectFields(computeRealEstateSnapshot({ ...PROJECTED, monthlyRent: 600, mortgages }), {
            averageInterestRate: 2,
            breakevenInterestRate: (2200 / 300000) * 100
        })
    })

    it('breaks even for a home you live in where owning costs as much as renting', () => {
        // The 24,000 rent it saves, less 5,000 of costs, covers the interest on 300,000 up to 6.33%
        const s = computeRealEstateSnapshot({ ...PROJECTED, isRental: false })
        expectFields(s, {
            debtServiceCoverageRatio: 19000 / 6000,
            breakevenInterestRate: (19000 / 300000) * 100
        })
        expectFields(s.rateStress[0], { cashFlow: 10000 })
    })

    it('has no rates without a mortgage, and the NOI as the cash flow', () => {
        const s = computeRealEstateSnapshot({ ...PROJECTED, cashEquity: 500000 })
        expectFields(s, { averageInterestRate: null, breakevenInterestRate: null })
        expectFields(s.rateStress[0], { averageInterestRate: null, cashFlow: 19000 })
    })
})

describe('computeRealEstateSnapshot — affordability', () => {
    it('charges a home you live in the interest at its rate, the amortization above 2/3 in 15 years and the recurring costs', () => {
        // 750,000 borrowed at 2% on 1,000,000: 15,000 interest + 83,333 / 15 + the 11,000 of
        // detailed costs
        expectFields(computeRealEstateSnapshot(OWN_USE_DETAILED), {
            affordabilityInterest: 15000,
            affordabilityAmortization: 83333.33333333333 / 15,
            affordabilityCost: 15000 + 83333.33333333333 / 15 + 11000
        })
    })

    it('counts the incidental percentage and the other costs in the simplified mode', () => {
        // 1% of the 1,000,000 price and 1,200 of other costs instead of the 11,000 of detailed costs
        const simple = computeRealEstateSnapshot({ ...OWN_USE_DETAILED, useSimpleCosts: true })
        expectFields(simple, { affordabilityCost: 15000 + 83333.33333333333 / 15 + 11200 })
    })

    it('has nothing to amortize when the mortgage stays within 2/3', () => {
        expectFields(computeRealEstateSnapshot({ ...OWN_USE_DETAILED, cashEquity: 400000 }), {
            affordabilityAmortization: 0
        })
    })

    it('lets the rent of a rental pay first, with each mortgage at its rate and the part above 2/3 amortized in 10 years', () => {
        // 450,000 at 1.5% and 150,000 at 2% on a lending value of 750,000: 9,750 interest +
        // 100,000 / 10 + 15,300 of costs, vacancy and management included; the 30,000 rent covers
        // all but 5,050 of it, on a 120,000 income
        expectFields(computeRealEstateSnapshot(RENTAL), {
            affordabilityInterest: 9750,
            affordabilityAmortization: 10000,
            affordabilityCost: 35050,
            paidFromIncome: 5050,
            affordabilityRatio: (5050 / 120000) * 100
        })
    })

    it('takes nothing from the income when the rent covers the costs', () => {
        expectFields(computeRealEstateSnapshot({ ...RENTAL, monthlyRent: 5000 }), {
            paidFromIncome: 0,
            affordabilityRatio: 0
        })
    })
})

describe('computeRealEstateSnapshot — average housing cost', () => {
    it('averages the mortgage payments and the costs until the sale, after the mortgage is paid off too', () => {
        // Held 20 years: the 120,000 and 12,100 of interest are paid in the first 10, and the 5,050
        // of costs every year
        expectFields(computeRealEstateSnapshot({ ...LINEAR, holdingYears: 20 }), {
            averageHousingCost: (120000 + 12100) / 20 + 5050
        })
    })

    it('grows the costs with the cost inflation', () => {
        // 6,000 of interest a year, and the 5,000 of costs 10% higher in the second year
        expectFields(
            computeRealEstateSnapshot({ ...PROJECTED, costInflationPct: 10, holdingYears: 2 }),
            {
                averageHousingCost: 6000 + (5000 + 5500) / 2
            }
        )
    })

    it("is the first year's when nothing changes until the sale", () => {
        // No growth, and the 2nd mortgage is paid off in exactly the 15 years held
        const s = computeRealEstateSnapshot(RENTAL)
        expect(s.averageHousingCost).toBeCloseTo(
            s.totalAnnualMortgagePayments + s.totalRecurringCosts,
            6
        )
    })
})

describe('computeRealEstateSnapshot — own use, detailed costs', () => {
    const s = computeRealEstateSnapshot(OWN_USE_DETAILED)

    it('counts the rent it saves as its rent, with no vacancy or management', () => {
        // 36,000 a year saved against 11,000 of costs and 38,146.89 of mortgage payments, on the
        // 250,000 put in
        expectFields(s, {
            annualRent: 36000,
            vacancyCost: 0,
            managementCost: 0,
            taxableIncome: 0,
            totalRecurringCosts: 11000,
            noi: 25000,
            grossAnnualReturn: 3.6,
            capRate: 2.5,
            netYieldOnTotalCost: 2.5,
            leveragedCashFlow: -13146.890477965935,
            cashOnCashReturn: (-13146.890477965935 / 250000) * 100,
            // The 25,000 NOI less the 14,786.64 of year-1 interest
            totalLeveredYield: 4.085345215374033,
            monthlyRentEquivalent: 2166.6666666666665
        })
    })

    it('pays the whole affordability cost from the income: the rent it saves never reaches it', () => {
        // 15,000 of interest at 2%, 83,333 / 15 of amortization and 11,000 of costs, on a 150,000
        // income
        expectFields(s, {
            paidFromIncome: 15000 + 83333.33333333333 / 15 + 11000,
            affordabilityRatio: ((15000 + 83333.33333333333 / 15 + 11000) / 150000) * 100
        })
    })

    it('uses the own-use Swiss limits and has no price per m²', () => {
        expectFields(s, {
            swissFirstMortgage: 666666.6666666666,
            swissSecondMortgage: 133333.33333333337,
            swissMinEquity: 200000,
            pricePerSquareMeter: null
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
            pricePerSquareMeter: null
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
            // On the 51,500 put in: the 50,000 of equity left and the mortgage deed
            totalLeveredYield: 5.242718446601942,
            pricePerSquareMeter: 0
        })
        expectAllFinite(s)
    })
})

describe('computeRealEstateSnapshot — stored mortgage without a term', () => {
    // The stored type requires termYears, so a malformed case needs the cast
    const stored = {
        mortgages: [{ name: 'Old', splitPct: 100, interestRate: 1.5, amortize: true }]
    } as unknown as StoredRealEstateParams

    it('behaves like a cleared Term field and agrees with the projection', () => {
        const params = normalizeRealEstateParams(stored)
        expect(() => computeRealEstateSnapshot(params)).not.toThrow()
        const s = computeRealEstateSnapshot(params)
        expectAllFinite(s)
        expect(computeRealEstateProjection(params, 1)[0].cashFlow).toBeCloseTo(
            s.leveragedCashFlow,
            6
        )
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
    const params = {
        ...RENTAL,
        mortgages: [{ ...first, termYears: null }, second]
    } as unknown as RealEstateSimulatorParams
    const s = computeRealEstateSnapshot(params)

    it('still charges the interest in the payments and the cash flow', () => {
        // 450,000 at 1.5%; the totals are the rental case's, where the term is set
        expectFields(s.mortgageDetails[0], {
            monthlyPayment: 562.5,
            annualPayment: 6750,
            totalInterest: 6750
        })
        expectFields(s, {
            totalMonthlyMortgagePayments: 1527.7630508365694,
            leveragedCashFlow: -3633.1566100388336
        })
    })
})

describe('computeRealEstateSnapshot — cleared Interest Rate and Term', () => {
    // The print view shows them, and printed "%" and " years" for a cleared field
    const [first, second] = RENTAL.mortgages
    const params = {
        ...RENTAL,
        mortgages: [first, { ...second, interestRate: null, termYears: null }]
    } as unknown as RealEstateSimulatorParams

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
            // On the 118,000 put in: 100,000 of equity and 18,000 of default purchase costs
            totalLeveredYield: 17.534837364802087,
            // A rental: the 21,600 rent covers the 6,000 of interest, the 66,667 / 10 of amortization
            // and the 5,000 of default incidental costs
            affordabilityCost: 6000 + 66666.66666666667 / 10 + 5000,
            affordabilityRatio: 0
        })
    })
})
