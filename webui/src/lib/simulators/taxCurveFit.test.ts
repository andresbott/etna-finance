import { describe, it, expect } from 'vitest'
import { curveAverageRate } from './tax'
import { fitTaxCurve } from './taxCurveFit'

// Federal tariff for single people: lower bound, tax at the lower bound, marginal rate above
const rows: [number, number, number][] = [
    [0, 0, 0],
    [15200, 0, 0.0077],
    [33200, 138.6, 0.0088],
    [43500, 229.2, 0.0264],
    [58000, 612.0, 0.0297],
    [76100, 1149.55, 0.0594],
    [82000, 1500.0, 0.066],
    [108800, 3268.8, 0.088],
    [141500, 6146.4, 0.11],
    [184900, 10920.4, 0.132]
]

function tariff(amount: number): number {
    if (amount >= 793400) return amount * 0.115
    let row = rows[0]
    for (const r of rows) {
        if (amount >= r[0]) row = r
    }
    return row[1] + (amount - row[0]) * row[2]
}

const fittedTax = (a: number, curve: Parameters<typeof curveAverageRate>[1]) =>
    a * curveAverageRate(a, curve)

describe('fitTaxCurve', () => {
    it('fits four points within 10% on other amounts', () => {
        const four = [50000, 100000, 150000, 250000].map((a) => ({ amount: a, tax: tariff(a) }))
        const r = fitTaxCurve(four)!
        expect(r).not.toBeNull()
        for (const a of [60000, 100000, 150000, 200000, 300000]) {
            expect(Math.abs(fittedTax(a, r.curve) - tariff(a)) / tariff(a)).toBeLessThan(0.1)
        }
    })

    it('fits nine points from 40k to 500k within 300 CHF', () => {
        const amounts = [40000, 60000, 80000, 100000, 150000, 200000, 300000, 400000, 500000]
        const r = fitTaxCurve(amounts.map((a) => ({ amount: a, tax: tariff(a) })))!
        expect(r.diffs).toHaveLength(9)
        for (const a of amounts) {
            expect(Math.abs(fittedTax(a, r.curve) - tariff(a))).toBeLessThan(300)
        }
        for (const d of r.diffs) {
            expect(d.diff).toBeCloseTo(d.fitted - d.tax, 6)
        }
    })

    it('returns null with fewer than 3 usable points', () => {
        const twoGood = [
            { amount: 50000, tax: 1000 },
            { amount: 100000, tax: 5000 }
        ]
        expect(fitTaxCurve(twoGood)).toBeNull()
        expect(fitTaxCurve([{ amount: 0, tax: 0 }, ...twoGood])).toBeNull()
        expect(fitTaxCurve([{ amount: 80000, tax: -5 }, ...twoGood])).toBeNull()
    })

    it('returns a curve without NaN when all taxes are 0', () => {
        const r = fitTaxCurve([50000, 100000, 150000].map((a) => ({ amount: a, tax: 0 })))!
        expect(r).not.toBeNull()
        expect(Number.isFinite(r.curve.topRatePct)).toBe(true)
        expect(Number.isFinite(r.curve.midpoint)).toBe(true)
        expect(Number.isFinite(r.curve.steepness)).toBe(true)
        for (const d of r.diffs) expect(Number.isFinite(d.fitted)).toBe(true)
    })

    it('starts from a valid start curve', () => {
        const four = [50000, 100000, 150000, 250000].map((a) => ({ amount: a, tax: tariff(a) }))
        const first = fitTaxCurve(four)!
        const again = fitTaxCurve(four, first.curve)!
        const sse = (r: typeof first) => r.diffs.reduce((s, d) => s + d.diff ** 2, 0)
        expect(sse(again)).toBeLessThanOrEqual(sse(first) + 1e-6)
    })
})
