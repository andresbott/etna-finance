import { describe, it, expect } from 'vitest'
import {
    calcMonthlyPayment,
    calcMortgageNeeded,
    calcMortgagePrincipal,
    calcRecurringCosts,
    calcTotalEquity,
    calcTotalInterest,
    financingGapWarning,
    splitsAfterAdd,
    splitsAfterChange,
    splitsAfterPrincipalChange,
    splitsAfterRemove
} from './property'

// The page's Term field is null while the user clears it
const CLEARED_TERM = null as unknown as number

describe('calcMonthlyPayment', () => {
    it('computes an annuity payment', () => {
        expect(calcMonthlyPayment(150000, 2, 15, true)).toBeCloseTo(965.2630508365694, 6)
    })

    it('charges only interest when the mortgage does not amortize', () => {
        expect(calcMonthlyPayment(450000, 1.5, 25, false)).toBeCloseTo(562.5, 6)
    })

    it('splits the principal evenly at a 0% rate', () => {
        expect(calcMonthlyPayment(120000, 0, 10, true)).toBeCloseTo(1000, 6)
    })

    it('returns 0 for no principal, no term or a negative rate', () => {
        expect(calcMonthlyPayment(0, 2, 15, true)).toBe(0)
        expect(calcMonthlyPayment(150000, 2, 0, true)).toBe(0)
        expect(calcMonthlyPayment(150000, -1, 15, true)).toBe(0)
    })

    it('charges the interest of an interest-only mortgage without a term', () => {
        // Nothing is paid back, so the term doesn't matter
        expect(calcMonthlyPayment(450000, 1.5, 0, false)).toBeCloseTo(562.5, 6)
        expect(calcMonthlyPayment(450000, 1.5, CLEARED_TERM, false)).toBeCloseTo(562.5, 6)
    })
})

describe('calcTotalInterest', () => {
    it('adds up the interest over the whole term of an amortizing mortgage', () => {
        expect(calcTotalInterest(150000, 2, 15, true)).toBeCloseTo(23747.349150582508, 6)
    })

    it('returns one year of interest for an interest-only mortgage', () => {
        expect(calcTotalInterest(450000, 1.5, 25, false)).toBeCloseTo(6750, 6)
    })

    it('returns 0 for an amortizing mortgage without a term', () => {
        // No term means no payments, not 0 payments minus the principal
        expect(calcTotalInterest(150000, 2, 0, true)).toBe(0)
        expect(calcTotalInterest(150000, 2, CLEARED_TERM, true)).toBe(0)
    })

    it('does not go below 0 at a 0% rate', () => {
        // 300 payments of 457,300 / 300 add up to a hair under 457,300, which showed as -0.0%
        expect(calcTotalInterest(457300, 0, 25, true)).toBe(0)
    })

    it('charges a linear mortgage interest on a balance that falls by the same amount each month', () => {
        // 1,000 a month off 120,000: the 120 balances average 60,500, at 2% a year for 10 years
        expect(calcTotalInterest(120000, 2, 10, true, 'linear')).toBeCloseTo(12100, 6)
    })

    it('returns 0 for a linear mortgage without a term', () => {
        expect(calcTotalInterest(120000, 2, 0, true, 'linear')).toBe(0)
        expect(calcTotalInterest(120000, 2, CLEARED_TERM, true, 'linear')).toBe(0)
    })

    it('ignores the repayment type of an interest-only mortgage', () => {
        expect(calcTotalInterest(450000, 1.5, 25, false, 'linear')).toBeCloseTo(6750, 6)
    })
})

describe('equity and principals', () => {
    it('adds cash and the other equity sources', () => {
        expect(calcTotalEquity(150000, [{ amount: 50000 }, { amount: 10000 }])).toBe(210000)
    })

    it('counts cleared fields as 0', () => {
        expect(calcTotalEquity(null, [{ amount: null }])).toBe(0)
        expect(calcTotalEquity(undefined, undefined)).toBe(0)
    })

    it('finances the price minus the equity, never less than 0', () => {
        expect(calcMortgageNeeded(800000, 200000)).toBe(600000)
        expect(calcMortgageNeeded(100000, 200000)).toBe(0)
        expect(calcMortgageNeeded(null, 0)).toBe(0)
    })

    it('gives each mortgage its split of the amount financed', () => {
        expect(calcMortgagePrincipal(600000, 25)).toBe(150000)
        expect(calcMortgagePrincipal(600000, null)).toBe(0)
    })
})

describe('splitsAfterAdd', () => {
    it('gives the new mortgage an even share', () => {
        expect(splitsAfterAdd([100])).toEqual([50, 50])
        expect(splitsAfterAdd([50, 50])).toEqual([33, 33, 34])
    })

    it('takes the new share from the others in proportion', () => {
        expect(splitsAfterAdd([66, 34])).toEqual([44, 23, 33])
    })

    it('restores the previous splits when the new mortgage is removed again', () => {
        expect(splitsAfterRemove(splitsAfterAdd([66, 34]), 2)).toEqual([66, 34])
    })

    it('splits evenly when the existing splits are all 0', () => {
        expect(splitsAfterAdd([0, 0])).toEqual([33, 33, 34])
    })
})

describe('splitsAfterRemove', () => {
    it('scales the remaining splits back up to 100%', () => {
        expect(splitsAfterRemove([33, 33, 34], 2)).toEqual([50, 50])
    })

    it('keeps the remaining splits in proportion', () => {
        expect(splitsAfterRemove([60, 30, 10], 2)).toEqual([67, 33])
    })

    it('rounds to whole percents that add up to 100', () => {
        expect(splitsAfterRemove([20, 20, 20, 40], 3)).toEqual([33, 33, 34])
    })

    it('never makes a split negative', () => {
        // Typing a principal can leave fractional splits
        expect(splitsAfterRemove([33.6, 33.65, 32.55, 0.2, 0], 4)).toEqual([34, 34, 32, 0])
    })

    it('splits evenly when the remaining splits are all 0', () => {
        expect(splitsAfterRemove([0, 0, 100], 2)).toEqual([50, 50])
    })
})

describe('splitsAfterChange', () => {
    it('gives the other mortgage the rest when there are two', () => {
        expect(splitsAfterChange([66, 34], 0, 80)).toEqual([80, 20])
        expect(splitsAfterChange([66, 34], 1, 40)).toEqual([60, 40])
    })

    it('leaves the other splits alone when there are three or more', () => {
        expect(splitsAfterChange([33, 33, 34], 0, 50)).toEqual([50, 33, 34])
    })

    it('keeps splits between 0% and 100%', () => {
        // A principal typed above the amount financed asks for more than 100%
        expect(splitsAfterChange([66, 34], 0, 150)).toEqual([100, 0])
        expect(splitsAfterChange([66, 34], 0, -20)).toEqual([0, 100])
    })
})

describe('splitsAfterPrincipalChange', () => {
    it("sets the split to the principal's share of the amount financed", () => {
        // 600,000 of 800,000; with two mortgages the other one takes the rest
        expect(splitsAfterPrincipalChange([50, 50], 0, 600000, 800000)).toEqual([75, 25])
        expect(splitsAfterPrincipalChange([25, 25, 50], 2, 200000, 800000)).toEqual([25, 25, 25])
    })

    it('caps the split at 100% when the principal is above the amount financed', () => {
        expect(splitsAfterPrincipalChange([50, 50], 1, 5000000, 800000)).toEqual([0, 100])
    })

    it('leaves the splits alone when there is nothing to finance', () => {
        expect(splitsAfterPrincipalChange([66, 34], 0, 100000, 0)).toEqual([66, 34])
    })
})

describe('financingGapWarning', () => {
    const amount = (value: number) => `CHF ${value}`

    it('says nothing when the mortgages finance the amount, give or take rounding', () => {
        expect(financingGapWarning(0, 100, 2, amount)).toBe('')
        expect(financingGapWarning(0.9, 100, 2, amount)).toBe('')
        expect(financingGapWarning(-0.9, 100, 2, amount)).toBe('')
    })

    it('names the split total and the amount the mortgages leave unfinanced', () => {
        const warning = financingGapWarning(60000, 90, 3, amount)
        expect(warning).toContain('Split total: 90%')
        expect(warning).toContain('CHF 60000 is not financed')
    })

    it('names the amount borrowed above what is needed', () => {
        const warning = financingGapWarning(-60000, 110, 2, amount)
        expect(warning).toContain('Split total: 110%')
        expect(warning).toContain('CHF 60000 more is borrowed than needed')
    })

    it('says that no mortgage covers the amount when there is none', () => {
        const warning = financingGapWarning(600000, 0, 0, amount)
        expect(warning).toContain('No mortgage')
        expect(warning).toContain('CHF 600000')
        expect(warning).not.toContain('Split total')
    })
})

describe('calcRecurringCosts', () => {
    const costs = {
        propertyTax: 1200,
        insurance: 600,
        maintenancePct: 1,
        otherCosts: 500,
        vacancyPct: 4,
        managementPct: 6,
        renovationFund: 3000,
        incidentalPct: 1
    }
    // Bought for 800,000, worth 750,000 today, rented out for 30,000 a year
    const bases = { purchasePrice: 800000, maintenanceBase: 750000, annualRent: 30000 }

    it('applies each percentage to its own base', () => {
        const result = calcRecurringCosts({ ...costs, useSimpleCosts: false }, bases)
        expect(result.incidental).toBeCloseTo(8000, 6)
        expect(result.maintenance).toBeCloseTo(7500, 6)
        expect(result.vacancy).toBeCloseTo(1200, 6)
        expect(result.management).toBeCloseTo(1800, 6)
    })

    it('adds tax, insurance, maintenance, renovation, vacancy and management in detailed mode', () => {
        expect(calcRecurringCosts({ ...costs, useSimpleCosts: false }, bases).total).toBeCloseTo(
            15300,
            6
        )
    })

    it('adds the incidental reserve and other costs in simple mode, the default', () => {
        expect(calcRecurringCosts({ ...costs, useSimpleCosts: true }, bases).total).toBeCloseTo(
            8500,
            6
        )
        expect(calcRecurringCosts(costs, bases).total).toBeCloseTo(8500, 6)
    })

    it('separates the costs that grow with the rent in detailed mode', () => {
        const result = calcRecurringCosts({ ...costs, useSimpleCosts: false }, bases)
        expect(result.fixed).toBeCloseTo(12300, 6)
        expect(result.rentShare).toBeCloseTo(0.1, 6)
        expect(result.fixed + result.rentShare * bases.annualRent).toBeCloseTo(result.total, 6)
    })

    it('has no costs that grow with the rent in simple mode', () => {
        const result = calcRecurringCosts(costs, bases)
        expect(result.fixed).toBeCloseTo(8500, 6)
        expect(result.rentShare).toBe(0)
    })
})
