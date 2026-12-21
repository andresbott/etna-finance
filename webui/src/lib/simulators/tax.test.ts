import { describe, it, expect } from 'vitest'
import type { TaxCurve, TaxEntryParams } from '@/lib/api/ToolsData'
import {
    normalizeTaxParams,
    isValidCurve,
    curveAverageRate,
    computeTax,
    completeMonths,
    canExtrapolate,
    extrapolateIncome,
    actualIncome,
    trendValueAt
} from './tax'

const curve: TaxCurve = { topRatePct: 11.5, midpoint: 176806, steepness: 2.1063 }
const curveParams: TaxEntryParams = {
    kind: 'income',
    accountIds: [],
    allowance: 0,
    rateMode: 'curve',
    fixedRatePct: 0,
    curve
}
const fixedParams: TaxEntryParams = { ...curveParams, rateMode: 'fixed' }

const nineMonthsOf1000 = Array.from({ length: 9 }, (_, i) => ({
    month: `2026-${String(i + 1).padStart(2, '0')}`,
    amount: 1000
}))

describe('normalizeTaxParams', () => {
    it('fills the defaults', () => {
        expect(normalizeTaxParams({})).toEqual({
            kind: 'income',
            accountIds: [],
            allowance: 0,
            rateMode: 'fixed',
            fixedRatePct: 0,
            curve: { topRatePct: 0, midpoint: 0, steepness: 0 }
        })
    })
    it('keeps given values', () => {
        expect(normalizeTaxParams({ kind: 'wealth', allowance: 5 }).kind).toBe('wealth')
        expect(normalizeTaxParams({ kind: 'wealth', allowance: 5 }).allowance).toBe(5)
    })
})

describe('isValidCurve', () => {
    it('accepts a good curve', () => expect(isValidCurve(curve)).toBe(true))
    it('rejects bad values', () => {
        expect(isValidCurve({ ...curve, topRatePct: 0 })).toBe(false)
        expect(isValidCurve({ ...curve, topRatePct: 101 })).toBe(false)
        expect(isValidCurve({ ...curve, midpoint: 0 })).toBe(false)
        expect(isValidCurve({ ...curve, steepness: 0 })).toBe(false)
    })
})

describe('curveAverageRate', () => {
    it('returns a fraction', () => {
        expect(curveAverageRate(100000, curve)).toBeCloseTo(0.0266, 3)
    })
    it('is 0 for a non-positive base or an invalid curve', () => {
        expect(curveAverageRate(0, curve)).toBe(0)
        expect(curveAverageRate(-1, curve)).toBe(0)
        expect(curveAverageRate(1000, { ...curve, midpoint: 0 })).toBe(0)
    })
    it('stays finite for a tiny base', () => {
        expect(Number.isFinite(curveAverageRate(1e-9, curve))).toBe(true)
    })
})

describe('computeTax', () => {
    it('follows the curve', () => {
        expect(computeTax(100000, curveParams).tax).toBeCloseTo(2661, -1)
        expect(computeTax(200000, curveParams).tax).toBeCloseTo(12985, -1)
    })
    it('is zero below the allowance', () => {
        expect(computeTax(10000, { ...curveParams, allowance: 20000 })).toEqual({
            taxedBase: 0,
            ratePct: 0,
            tax: 0
        })
    })
    it('is zero for a negative base', () => {
        expect(computeTax(-50000, curveParams).tax).toBe(0)
    })
    it('is zero for an invalid curve', () => {
        const bad = { ...curveParams, curve: { topRatePct: 11.5, midpoint: 0, steepness: 2 } }
        expect(computeTax(100000, bad).tax).toBe(0)
    })
    it('applies a fixed rate after the allowance', () => {
        expect(
            computeTax(500000, { ...fixedParams, fixedRatePct: 0.3, allowance: 100000 })
        ).toEqual({
            taxedBase: 400000,
            ratePct: 0.3,
            tax: 1200
        })
    })
})

describe('months', () => {
    it('counts complete months', () => {
        expect(completeMonths(2026, new Date('2026-10-15'))).toBe(9)
        expect(completeMonths(2025, new Date('2026-10-15'))).toBe(12)
        expect(completeMonths(2027, new Date('2026-10-15'))).toBe(0)
    })
    it('allows extrapolation from 3 complete months in the current year', () => {
        expect(canExtrapolate(2026, new Date('2026-03-31'))).toBe(false)
        expect(canExtrapolate(2026, new Date('2026-04-01'))).toBe(true)
        expect(canExtrapolate(2025, new Date('2026-10-15'))).toBe(false)
    })
})

describe('extrapolateIncome', () => {
    it('averages the complete months and ignores the current one', () => {
        const months = [...nineMonthsOf1000, { month: '2026-10', amount: 400 }]
        expect(extrapolateIncome(months, 2026, new Date('2026-10-15'))).toBe(12000)
    })
    it('ignores other years', () => {
        const months = [{ month: '2025-12', amount: 99999 }, ...nineMonthsOf1000]
        expect(extrapolateIncome(months, 2026, new Date('2026-10-15'))).toBe(12000)
    })
})

describe('actualIncome', () => {
    it('sums the year', () => {
        const months = [
            ...nineMonthsOf1000,
            { month: '2026-10', amount: 400 },
            { month: '2025-12', amount: 5 }
        ]
        expect(actualIncome(months, 2026)).toBe(9400)
    })
})

describe('trendValueAt', () => {
    const twoPoints = [
        { date: new Date('2026-01-01'), value: 100 },
        { date: new Date('2026-07-02'), value: 200 }
    ]
    it('extends the least-squares line', () => {
        expect(trendValueAt(twoPoints, new Date('2026-12-31'))).toBeCloseTo(300, -1)
    })
    it('returns the last value for one point and 0 for none', () => {
        expect(
            trendValueAt([{ date: new Date('2026-01-01'), value: 42 }], new Date('2026-12-31'))
        ).toBe(42)
        expect(trendValueAt([], new Date('2026-12-31'))).toBe(0)
    })
    it('handles points at the same time', () => {
        const d = new Date('2026-01-01')
        expect(
            trendValueAt(
                [
                    { date: d, value: 1 },
                    { date: d, value: 3 }
                ],
                new Date('2026-12-31')
            )
        ).toBe(2)
    })
})
