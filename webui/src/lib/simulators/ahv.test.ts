import { describe, it, expect } from 'vitest'
import { ahvMonthlyPension, ahvNonEmployedContribution } from './ahv'

describe('ahvMonthlyPension', () => {
    it.each([
        [10_000, 44, 1260],
        [15_120, 44, 1260],
        [30_000, 44, 1582.4],
        [45_360, 44, 1915.2],
        [60_000, 44, 2110.4],
        [90_720, 44, 2520],
        [200_000, 44, 2520],
        [90_720, 22, 1260],
        [90_720, 50, 2520],
        [90_720, 0, 0]
    ])('income %d with %d years gives %d', (income, years, expected) => {
        expect(ahvMonthlyPension(income, years)).toBeCloseTo(expected, 2)
    })
})

describe('ahvNonEmployedContribution', () => {
    it.each([
        [0, 530],
        [349_999, 530],
        [350_000, 636],
        [399_999, 636],
        [400_000, 742],
        [1_750_000, 3604],
        [1_799_999, 3604],
        [1_800_000, 3763],
        [8_950_000, 26_500],
        [20_000_000, 26_500],
        [-5_000, 530]
    ])('base %d gives %d', (base, expected) => {
        expect(ahvNonEmployedContribution(base)).toBeCloseTo(expected, 2)
    })
})
