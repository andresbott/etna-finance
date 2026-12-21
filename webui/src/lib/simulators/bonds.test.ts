import { describe, it, expect } from 'vitest'
import {
    computeBondsProjection,
    computeBondsExpectedReturn,
    monthsToMaturity,
    normalizeBondsParams
} from './bonds'
import type { StoredBondsParams } from './bonds'
import type { BondsSimulatorParams } from '@/lib/api/ToolsData'

const BASE: BondsSimulatorParams = {
    faceValue: 1000,
    purchasePrice: 1000,
    couponRatePct: 4,
    couponFrequency: 1,
    maturityDate: '2036-06-01',
    taxesPct: 0
}

// The page counts from the start of this month
const TODAY = new Date(2026, 9, 19)

describe('normalizeBondsParams', () => {
    it('gives a new case, stored without params, the defaults: maturing in 10 years', () => {
        expect(normalizeBondsParams({}, TODAY)).toEqual({
            faceValue: 1000,
            purchasePrice: 950,
            couponRatePct: 4,
            couponFrequency: 2,
            maturityDate: '2036-10-01',
            taxesPct: 25
        })
    })

    it('keeps every value of a complete case', () => {
        expect(normalizeBondsParams(BASE, TODAY)).toEqual(BASE)
    })

    it('keeps the falsy values of a complete case', () => {
        const zero = { ...BASE, purchasePrice: 0, couponRatePct: 0, taxesPct: 0 }
        expect(normalizeBondsParams(zero, TODAY)).toEqual(zero)
    })

    it('reads a legacy whole-year duration as a maturity that many years from now', () => {
        expect(normalizeBondsParams({ yearsToMaturity: 7 }, TODAY).maturityDate).toBe('2033-10-01')
    })

    it('replaces stored nulls with the defaults', () => {
        // A field that was cleared and then saved is stored as null
        const stored = { ...BASE, taxesPct: null } as unknown as StoredBondsParams
        expect(normalizeBondsParams(stored, TODAY).taxesPct).toBe(25)
    })
})

describe('monthsToMaturity', () => {
    it('counts the whole months from this month to the maturity month', () => {
        // October 2026 to February 2036
        expect(monthsToMaturity(new Date(2036, 1, 1), TODAY)).toBe(112)
    })

    it('is at least a month, for a maturity this month or already past', () => {
        expect(monthsToMaturity(new Date(2026, 9, 1), TODAY)).toBe(1)
        expect(monthsToMaturity(new Date(2020, 0, 1), TODAY)).toBe(1)
    })
})

describe('computeBondsExpectedReturn — YTM properties', () => {
    it('par bond (price = face, no tax): YTM ≈ coupon rate', () => {
        expect(computeBondsExpectedReturn(BASE)).toBeCloseTo(4, 1)
    })

    it('discount bond (price < face): YTM > coupon rate', () => {
        const ytm = computeBondsExpectedReturn({ ...BASE, purchasePrice: 900 })
        expect(ytm).toBeGreaterThan(4)
    })

    it('premium bond (price > face): YTM < coupon rate', () => {
        const ytm = computeBondsExpectedReturn({ ...BASE, purchasePrice: 1100 })
        expect(ytm).toBeLessThan(4)
    })

    it('zero-coupon discount bond: positive YTM from price gain alone', () => {
        const ytm = computeBondsExpectedReturn({ ...BASE, couponRatePct: 0, purchasePrice: 700 })
        expect(ytm).toBeGreaterThan(0)
    })

    it('taxes reduce net YTM', () => {
        const taxed = computeBondsExpectedReturn({ ...BASE, taxesPct: 25 })
        expect(taxed).toBeLessThan(computeBondsExpectedReturn(BASE))
    })

    it('pins the YTM of a discount bond and of a taxed semi-annual one', () => {
        // What the bond's own solver computed before the shared IRR replaced it
        expect(computeBondsExpectedReturn({ ...BASE, purchasePrice: 900 })).toBeCloseTo(
            5.314925812361862,
            6
        )
        expect(
            computeBondsExpectedReturn(
                { ...BASE, couponFrequency: 2, purchasePrice: 950, taxesPct: 25 },
                7.5
            )
        ).toBeCloseTo(3.653474301712422, 6)
    })
})

describe('computeBondsProjection', () => {
    it('returns years 0..maturity', () => {
        const p = computeBondsProjection(BASE)
        expect(p.years).toHaveLength(11)
        expect(p.years[0]).toBe(0)
        expect(p.years[10]).toBe(10)
    })

    it('invested series is flat at purchase price', () => {
        const p = computeBondsProjection(BASE)
        expect(p.series.invested.every((v) => v === 1000)).toBe(true)
    })

    it('total value starts at purchase price and ends above it for a profitable bond', () => {
        const p = computeBondsProjection(BASE)
        expect(p.series.totalValue[0]).toBe(1000)
        expect(p.series.totalValue[10]).toBeGreaterThan(1000)
    })

    it('cumulative coupons accumulate after-tax', () => {
        const p = computeBondsProjection({ ...BASE, taxesPct: 25 })
        // gross coupon 40/yr, net 30/yr, 10 yrs = 300
        expect(p.series.cumulativeCoupons[10]).toBeCloseTo(300, 1)
    })

    it('capital gain tax is applied to a discount bond redemption gain', () => {
        const p = computeBondsProjection({ ...BASE, purchasePrice: 900, taxesPct: 25 })
        expect(p.capitalGain).toBe(100)
        expect(p.capitalGainTaxPaid).toBeCloseTo(25, 5)
    })

    it('premium bond has no capital gain tax', () => {
        const p = computeBondsProjection({ ...BASE, purchasePrice: 1100, taxesPct: 25 })
        expect(p.capitalGain).toBe(-100)
        expect(p.capitalGainTaxPaid).toBe(0)
    })

    it('fractional maturity adds a partial final-year grid point', () => {
        const p = computeBondsProjection(BASE, 9.5)
        expect(p.years[p.years.length - 1]).toBeCloseTo(9.5, 5)
        // whole-year points 0..9 plus the 9.5 point
        expect(p.years).toHaveLength(11)
    })

    it('sub-year maturity accrues a prorated final coupon', () => {
        // half a year of a 40 gross coupon, no tax = 20
        const p = computeBondsProjection(BASE, 0.5)
        expect(p.years).toEqual([0, 0.5])
        expect(p.series.cumulativeCoupons[p.series.cumulativeCoupons.length - 1]).toBeCloseTo(20, 5)
    })

    it('zero-input guard: face = price = 0 returns zeroed series, no NaN', () => {
        const p = computeBondsProjection({ ...BASE, faceValue: 0, purchasePrice: 0 })
        expect(p.netYTM).toBe(0)
        expect(p.finalValue).toBe(0)
        expect(p.series.totalValue.every((v) => v === 0)).toBe(true)
    })
})
