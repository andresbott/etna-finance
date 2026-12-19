import { describe, it, expect } from 'vitest'
import { irrPct } from './irr'

describe('irrPct', () => {
    it('is the gain of a one-year investment', () => {
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 1, amount: 110 }
            ])
        ).toBeCloseTo(10, 6)
    })

    it('compounds over the years', () => {
        expect(
            irrPct([
                { t: 0, amount: -1000 },
                { t: 20, amount: 1000 * Math.pow(1.07, 20) }
            ])
        ).toBeCloseTo(7, 6)
    })

    it('takes times in fractions of a year', () => {
        // 5% in half a year is 10.25% a year
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 0.5, amount: 105 }
            ])
        ).toBeCloseTo(10.25, 6)
    })

    it('is negative for a loss', () => {
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 1, amount: 90 }
            ])
        ).toBeCloseTo(-10, 6)
    })

    it('counts money put in later as more money invested', () => {
        // 100 now and 100 in a year, 231 back after two years: 10% a year on both
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 1, amount: -100 },
                { t: 2, amount: 231 }
            ])
        ).toBeCloseTo(10, 6)
    })

    it('picks the rate closest to 0 when the flows change sign twice', () => {
        // −88.6% also makes these worth zero
        const flows = [
            { t: 0, amount: -100 },
            { t: 1, amount: 80 },
            { t: 2, amount: 80 },
            { t: 3, amount: -10 }
        ]
        expect(irrPct(flows)).toBeCloseTo(34.097141009124236, 6)
    })

    it('has none when the flows never earn back what was put in', () => {
        // 50 back, then 10 more put in: no rate makes that worth zero
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 1, amount: 50 },
                { t: 2, amount: -10 }
            ])
        ).toBeNull()
    })

    it('has none without money both put in and taken out', () => {
        expect(irrPct([])).toBeNull()
        expect(
            irrPct([
                { t: 0, amount: 0 },
                { t: 1, amount: 0 }
            ])
        ).toBeNull()
        expect(
            irrPct([
                { t: 0, amount: -100 },
                { t: 1, amount: -10 }
            ])
        ).toBeNull()
    })
})
