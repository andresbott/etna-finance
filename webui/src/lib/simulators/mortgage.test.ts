import { describe, it, expect } from 'vitest'
import type { MortgageSimulatorParams } from '@/lib/api/ToolsData'
import { toLocalDateString } from '@/utils/date'
import { calcMonthlyPayment, calcTotalInterest } from './property'
import {
    computeMortgage,
    defaultMortgageParams,
    methodLabel,
    mortgageYears,
    normalizeMortgageParams
} from './mortgage'

const TODAY = new Date(2027, 0, 31)

function params(overrides: Partial<MortgageSimulatorParams> = {}): MortgageSimulatorParams {
    return { ...defaultMortgageParams(TODAY), ...overrides }
}

function sum(values: number[]): number {
    return values.reduce((a, b) => a + b, 0)
}

describe('computeMortgage', () => {
    it('pays the same each month with the annuity', () => {
        const r = computeMortgage(params(), 'annuity')
        expect(r.months).toHaveLength(300)
        expect(r.firstPayment).toBe(2119.27)
        expect(r.firstPayment).toBeCloseTo(calcMonthlyPayment(500_000, 2, 25, true), 2)
        expect(r.months.slice(0, -1).every((m) => m.payment === 2119.27)).toBe(true)
        expect(r.totalInterest).toBeCloseTo(calcTotalInterest(500_000, 2, 25, true), -1)
        expect(r.months[0].interest).toBe(833.33)
    })

    it('pays back the same principal each month with the linear method', () => {
        const r = computeMortgage(params(), 'linear')
        expect(r.firstPayment).toBe(2500)
        // 1669.44 minus what the 299 payments before it rounded up
        expect(r.lastPayment).toBe(1668.45)
        expect(r.months.slice(0, -1).every((m) => m.principal === 1666.67)).toBe(true)
        expect(r.totalInterest).toBeCloseTo(calcTotalInterest(500_000, 2, 25, true, 'linear'), 0)
    })

    it('charges the interest on the full loan with the simple estimate', () => {
        const r = computeMortgage(params(), 'simple')
        expect(r.months.every((m) => m.interest === 833.33)).toBe(true)
        expect(r.firstPayment).toBe(2500)
        expect(r.totalInterest).toBeCloseTo(250_000, -1)
    })

    it.each(['annuity', 'linear', 'simple'] as const)('pays back the whole loan (%s)', (method) => {
        const r = computeMortgage(params({ loanAmount: 123_456.78 }), method)
        expect(r.months[r.months.length - 1].balance).toBe(0)
        expect(sum(r.months.map((m) => m.principal))).toBeCloseTo(123_456.78, 2)
        expect(r.totalPaid).toBeCloseTo(123_456.78 + r.totalInterest, 2)
        expect(Math.abs(r.lastPayment - r.months[r.months.length - 2].payment)).toBeLessThan(10)
    })

    it('keeps the day of the month, or takes the last one of a shorter month', () => {
        const dates = computeMortgage(params()).months.map((m) => toLocalDateString(m.date))
        expect(dates.slice(0, 3)).toEqual(['2027-02-28', '2027-03-31', '2027-04-30'])
        expect(dates[299]).toBe('2052-01-31')
    })

    it('divides the loan by the months at a rate of 0', () => {
        const r = computeMortgage(params({ interestRatePct: 0, loanAmount: 12_000, termYears: 1 }))
        expect(r.months.map((m) => m.payment)).toEqual(Array(12).fill(1000))
        expect(r.totalInterest).toBe(0)
    })

    it('gives the effective rate, which is higher with the simple estimate', () => {
        // 2% paid monthly is 2.02% a year
        const expected = (Math.pow(1 + 0.02 / 12, 12) - 1) * 100
        expect(computeMortgage(params(), 'annuity').effectiveRatePct).toBeCloseTo(expected, 3)
        expect(computeMortgage(params(), 'linear').effectiveRatePct).toBeCloseTo(expected, 3)
        expect(computeMortgage(params(), 'simple').effectiveRatePct).toBeGreaterThan(3)
    })

    it('has no life insurance by default', () => {
        const r = computeMortgage(params())
        expect(r.totalInsurance).toBe(0)
        expect(r.insuredRatePct).toBe(r.effectiveRatePct)
    })

    it('adds a fixed life insurance next to the payment', () => {
        const r = computeMortgage(params({ lifeInsurance: 'fixed', lifeInsuranceMonthly: 40 }))
        expect(r.firstPayment).toBe(2119.27)
        expect(r.months.every((m) => m.insurance === 40)).toBe(true)
        expect(r.totalInsurance).toBe(12_000)
        expect(r.insuredRatePct).toBeGreaterThan(r.effectiveRatePct as number)
    })

    it('takes a life insurance in % from what is still owed', () => {
        const r = computeMortgage(params({ lifeInsurance: 'percent', lifeInsurancePct: 0.3 }))
        expect(r.months[0].insurance).toBe(125)
        expect(r.months[1].insurance).toBeCloseTo((r.months[0].balance * 0.003) / 12, 2)
        // The premium works like 0.3% more interest
        const expected = (Math.pow(1 + 0.023 / 12, 12) - 1) * 100
        expect(r.insuredRatePct).toBeCloseTo(expected, 3)
    })

    it('shows zeros without a loan', () => {
        const r = computeMortgage(params({ loanAmount: 0 }))
        expect([r.firstPayment, r.totalPaid, r.totalInterest]).toEqual([0, 0, 0])
    })
})

describe('mortgageYears', () => {
    it('adds up the months of each year of the loan', () => {
        const r = computeMortgage(params({ termYears: 1.5 }))
        const years = mortgageYears(r.months)
        expect(years.map((y) => y.year)).toEqual([1, 2])
        expect(years[0].interest).toBeCloseTo(sum(r.months.slice(0, 12).map((m) => m.interest)), 2)
        expect(years[0].principal + years[1].principal).toBeCloseTo(500_000, 2)
    })
})

describe('normalizeMortgageParams', () => {
    it('fills in what a stored scenario lacks', () => {
        expect(normalizeMortgageParams({}, TODAY)).toEqual(defaultMortgageParams(TODAY))
    })

    it('reads a cleared field as 0 and keeps the term in its range', () => {
        const p = normalizeMortgageParams({
            loanAmount: null as unknown as number,
            interestRatePct: -5,
            termYears: 0
        })
        expect([p.loanAmount, p.interestRatePct, p.termYears]).toEqual([0, 0, 0.5])
        expect(normalizeMortgageParams({ termYears: 99 }).termYears).toBe(50)
    })

    it('replaces an unknown method and a damaged date', () => {
        const damaged = { method: 'x', startDate: 'soon' }
        const p = normalizeMortgageParams(
            damaged as unknown as Partial<MortgageSimulatorParams>,
            TODAY
        )
        expect([p.method, p.startDate]).toEqual(['annuity', '2027-01-31'])
    })
})

describe('methodLabel', () => {
    it('names the method', () => {
        expect(methodLabel('linear')).toBe('Linear')
    })
})
