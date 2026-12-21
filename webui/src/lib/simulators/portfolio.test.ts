import { describe, it, expect } from 'vitest'
import {
    computePortfolioExpectedReturn,
    computePortfolioProjection,
    defaultPortfolioParams,
    normalizePortfolioParams
} from './portfolio'
import type { PortfolioSimulatorParams } from '@/lib/api/ToolsData'

const BASE_PARAMS: PortfolioSimulatorParams = {
    initialContribution: 10000,
    monthlyContribution: 0,
    durationYears: 20,
    growthRatePct: 7,
    expenseRatioPct: 0.2,
    capitalGainTaxPct: 19,
    taxModel: 'exit'
}

describe('computePortfolioProjection — exit tax', () => {
    const result = computePortfolioProjection(BASE_PARAMS)

    it('returns 21 data points (years 0–20)', () => {
        expect(result.years).toHaveLength(21)
        expect(result.years[0]).toBe(0)
        expect(result.years[20]).toBe(20)
    })

    it('starts at initial contribution', () => {
        expect(result.series.netWorth[0]).toBe(10000)
        expect(result.series.totalInvested[0]).toBe(10000)
    })

    it('total invested is flat (no monthly contributions)', () => {
        const allSame = result.series.totalInvested.every((v) => v === 10000)
        expect(allSame).toBe(true)
    })

    it('net worth grows over time (before exit tax applied at year 20)', () => {
        expect(result.series.netWorth[10]).toBeGreaterThan(10000)
        expect(result.series.netWorth[20]).toBeGreaterThan(10000)
    })

    it('tax impact is 0 for years 0-19, positive at year 20', () => {
        for (let i = 0; i <= 19; i++) {
            expect(result.series.taxImpact[i]).toBe(0)
        }
        expect(result.series.taxImpact[20]).toBeGreaterThan(0)
    })

    it('exit tax is applied only to gains, not total balance', () => {
        const preTaxBalance = result.finalValueAfterTax + result.taxPaid
        const gains = preTaxBalance - 10000
        expect(result.taxPaid).toBeCloseTo(gains * 0.19, 2)
    })

    it('uses effective return (growth minus expense ratio)', () => {
        // 7% growth - 0.2% TER = 6.8% effective
        const preTaxBalance = result.finalValueAfterTax + result.taxPaid
        expect(preTaxBalance).toBeCloseTo(10000 * Math.pow(1.068, 20), 0)
    })

    it('finalValueBeforeTax equals balance before exit tax', () => {
        expect(result.finalValueBeforeTax).toBeCloseTo(
            result.finalValueAfterTax + result.taxPaid,
            2
        )
    })
})

describe('computePortfolioProjection — annual tax', () => {
    const params: PortfolioSimulatorParams = { ...BASE_PARAMS, taxModel: 'annual' }
    const result = computePortfolioProjection(params)

    it('returns 21 data points', () => {
        expect(result.years).toHaveLength(21)
    })

    it('tax impact grows each year', () => {
        expect(result.series.taxImpact[1]).toBeGreaterThan(0)
        expect(result.series.taxImpact[10]).toBeGreaterThan(result.series.taxImpact[5])
        expect(result.series.taxImpact[20]).toBeGreaterThan(result.series.taxImpact[10])
    })

    it('annual tax net worth is lower than exit tax net worth (tax drag)', () => {
        const exitResult = computePortfolioProjection(BASE_PARAMS)
        expect(result.finalValueAfterTax).toBeLessThan(exitResult.finalValueAfterTax)
    })

    it('taxes only year-over-year gains, not full balance', () => {
        const effectiveReturn = 7 - 0.2
        const balanceAfterYear1 = 10000 * Math.pow(1 + effectiveReturn / 100, 1)
        const year1Gain = balanceAfterYear1 - 10000
        const year1Tax = year1Gain * 0.19
        expect(result.series.taxImpact[1]).toBeCloseTo(year1Tax, 0)
    })

    it('finalValueBeforeTax equals net worth plus cumulative tax', () => {
        expect(result.finalValueBeforeTax).toBeCloseTo(
            result.finalValueAfterTax + result.taxPaid,
            2
        )
    })
})

describe('computePortfolioProjection — monthly contributions', () => {
    const params: PortfolioSimulatorParams = {
        ...BASE_PARAMS,
        initialContribution: 0,
        monthlyContribution: 1000,
        durationYears: 10
    }

    it('total invested grows with monthly contributions', () => {
        const result = computePortfolioProjection(params)
        expect(result.totalContributions).toBe(1000 * 12 * 10)
        expect(result.series.totalInvested[0]).toBe(0)
        expect(result.series.totalInvested[1]).toBe(12000)
        expect(result.series.totalInvested[10]).toBe(120000)
    })

    it('net worth exceeds total invested due to growth', () => {
        const result = computePortfolioProjection(params)
        expect(result.finalValueAfterTax).toBeGreaterThan(0)
        expect(result.series.netWorth[10] + result.taxPaid).toBeGreaterThan(
            result.totalContributions
        )
    })

    it('combines initial + monthly contributions', () => {
        const combined = computePortfolioProjection({
            ...params,
            initialContribution: 50000
        })
        expect(combined.totalContributions).toBe(50000 + 1000 * 12 * 10)
        expect(combined.series.totalInvested[0]).toBe(50000)
        expect(combined.series.totalInvested[1]).toBe(50000 + 12000)
    })

    it('exit tax applies to gains over total invested (not just initial)', () => {
        const result = computePortfolioProjection(params)
        const preTaxBalance = result.finalValueAfterTax + result.taxPaid
        const gains = preTaxBalance - result.totalContributions
        expect(result.taxPaid).toBeCloseTo(gains * 0.19, 2)
    })
})

describe('computePortfolioProjection — custom duration', () => {
    it('respects durationYears from params', () => {
        const params = { ...BASE_PARAMS, durationYears: 10 }
        const result = computePortfolioProjection(params)
        expect(result.years).toHaveLength(11)
        expect(result.years[10]).toBe(10)
    })

    it('override argument takes precedence over params', () => {
        const params = { ...BASE_PARAMS, durationYears: 10 }
        const result = computePortfolioProjection(params, 5)
        expect(result.years).toHaveLength(6)
    })

    it('clamps duration to max 50 years', () => {
        const params = { ...BASE_PARAMS, durationYears: 100 }
        const result = computePortfolioProjection(params)
        expect(result.years).toHaveLength(51)
    })
})

describe('computePortfolioExpectedReturn', () => {
    it('takes the exit tax off the whole gain at the end', () => {
        // 6.8% a year after the fee for 20 years, then 19% of the gain: (1.068²⁰ × 81% + 19%)^(1/20) − 1.
        // The old estimate took 19% of 6.8% / 20 years off each year: 6.7354%.
        const exact = (Math.pow(Math.pow(1.068, 20) * 0.81 + 0.19, 1 / 20) - 1) * 100
        expect(computePortfolioExpectedReturn(BASE_PARAMS)).toBeCloseTo(exact, 6)
    })

    it("takes the annual tax off each year's gain", () => {
        // 6.8% less 19% of it
        expect(computePortfolioExpectedReturn({ ...BASE_PARAMS, taxModel: 'annual' })).toBeCloseTo(
            5.508,
            6
        )
    })

    it('is the growth after the fee without tax', () => {
        expect(
            computePortfolioExpectedReturn({ ...BASE_PARAMS, capitalGainTaxPct: 0 })
        ).toBeCloseTo(6.8, 6)
    })

    it('counts each monthly contribution from the month it is made', () => {
        // Every contribution grows 6.8% a year for as long as it is invested
        const params = {
            ...BASE_PARAMS,
            initialContribution: 0,
            monthlyContribution: 1000,
            durationYears: 10,
            capitalGainTaxPct: 0
        }
        expect(computePortfolioExpectedReturn(params)).toBeCloseTo(6.8, 6)
    })

    it('has none when nothing is invested', () => {
        expect(
            computePortfolioExpectedReturn({
                ...BASE_PARAMS,
                initialContribution: 0,
                monthlyContribution: 0
            })
        ).toBeNull()
    })
})

describe('normalizePortfolioParams', () => {
    it('gives a new case, stored without params, the defaults', () => {
        expect(normalizePortfolioParams({})).toEqual(defaultPortfolioParams())
    })

    it('keeps every value of a complete case, falsy ones included', () => {
        const stored: PortfolioSimulatorParams = {
            ...BASE_PARAMS,
            monthlyContribution: 0,
            expenseRatioPct: 0,
            capitalGainTaxPct: 0,
            taxModel: 'annual'
        }
        expect(normalizePortfolioParams(stored)).toEqual(stored)
    })

    it('fills in what an older case lacks, as the page always has', () => {
        // How the S&P 500 sample case is stored
        expect(
            normalizePortfolioParams({
                initialContribution: 1000,
                growthRatePct: 10.4,
                expenseRatioPct: 0.03,
                capitalGainTaxPct: 0,
                taxModel: 'exit'
            })
        ).toEqual({
            initialContribution: 1000,
            monthlyContribution: 0,
            durationYears: 20,
            growthRatePct: 10.4,
            expenseRatioPct: 0.03,
            capitalGainTaxPct: 0,
            taxModel: 'exit'
        })
    })
})

describe('edge cases', () => {
    it('handles zero growth', () => {
        const params = { ...BASE_PARAMS, growthRatePct: 0, expenseRatioPct: 0 }
        const result = computePortfolioProjection(params)
        expect(result.finalValueAfterTax).toBe(10000)
        expect(result.taxPaid).toBe(0)
    })

    it('handles negative effective return (expense > growth)', () => {
        const params = { ...BASE_PARAMS, growthRatePct: 0.1, expenseRatioPct: 0.5 }
        const result = computePortfolioProjection(params)
        expect(result.finalValueAfterTax).toBeLessThan(10000)
        expect(result.taxPaid).toBe(0)
    })

    it('handles zero initial and zero monthly contribution', () => {
        const params = { ...BASE_PARAMS, initialContribution: 0, monthlyContribution: 0 }
        const result = computePortfolioProjection(params)
        expect(result.finalValueAfterTax).toBe(0)
    })

    it('defaults missing expenseRatioPct to 0', () => {
        const params: Partial<PortfolioSimulatorParams> = { ...BASE_PARAMS }
        delete params.expenseRatioPct
        const result = computePortfolioProjection(params as PortfolioSimulatorParams)
        const withTER = computePortfolioProjection(BASE_PARAMS)
        expect(result.finalValueAfterTax).toBeGreaterThan(withTER.finalValueAfterTax)
    })

    it('totalGain equals finalValueAfterTax + taxPaid - totalContributions', () => {
        const result = computePortfolioProjection(BASE_PARAMS)
        expect(result.totalGain).toBeCloseTo(
            result.finalValueAfterTax + result.taxPaid - BASE_PARAMS.initialContribution,
            2
        )
    })

    it('defaults missing taxModel to exit', () => {
        const params: Partial<PortfolioSimulatorParams> = { ...BASE_PARAMS }
        delete params.taxModel
        const result = computePortfolioProjection(params as PortfolioSimulatorParams)
        const exitResult = computePortfolioProjection({ ...BASE_PARAMS, taxModel: 'exit' })
        expect(result.finalValueAfterTax).toBeCloseTo(exitResult.finalValueAfterTax, 2)
    })
})
