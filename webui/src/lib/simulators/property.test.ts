import { describe, it, expect } from 'vitest'
import {
    calcMonthlyPayment,
    calcMortgageNeeded,
    calcMortgagePrincipal,
    calcRecurringCosts,
    calcTotalEquity,
    calcTotalInterest,
} from './property'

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
})

describe('calcTotalInterest', () => {
    it('adds up the interest over the whole term of an amortizing mortgage', () => {
        expect(calcTotalInterest(150000, 2, 15, true)).toBeCloseTo(23747.349150582508, 6)
    })

    it('returns one year of interest for an interest-only mortgage', () => {
        expect(calcTotalInterest(450000, 1.5, 25, false)).toBeCloseTo(6750, 6)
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

describe('calcRecurringCosts', () => {
    const costs = {
        propertyTax: 1200,
        insurance: 600,
        maintenancePct: 1,
        otherCosts: 500,
        vacancyPct: 4,
        managementPct: 6,
        renovationFund: 3000,
        incidentalPct: 1,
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
        expect(calcRecurringCosts({ ...costs, useSimpleCosts: false }, bases).total).toBeCloseTo(15300, 6)
    })

    it('adds the incidental reserve and other costs in simple mode, the default', () => {
        expect(calcRecurringCosts({ ...costs, useSimpleCosts: true }, bases).total).toBeCloseTo(8500, 6)
        expect(calcRecurringCosts(costs, bases).total).toBeCloseTo(8500, 6)
    })
})
