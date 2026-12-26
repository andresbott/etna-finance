import { describe, it, expect } from 'vitest'
import type { PensionSimulatorParams } from '@/lib/api/ToolsData'
import {
    PENSION_TOOL_TYPE,
    defaultPensionParams,
    normalizePensionParams,
    simulatePension,
    computePensionPlan,
    type PensionPlan
} from './pension'
import { ahvMonthlyPension } from './ahv'

describe('normalizePensionParams', () => {
    it('returns the defaults for an empty case', () => {
        expect(normalizePensionParams({})).toEqual(defaultPensionParams())
    })

    it('names the tool type', () => {
        expect(PENSION_TOOL_TYPE).toBe('pension-simulator')
    })

    it('clamps the age today to 64', () => {
        expect(normalizePensionParams({ ageToday: 70 }).ageToday).toBe(64)
    })

    it('raises the stop age to the age today', () => {
        expect(normalizePensionParams({ ageToday: 50, stopAge: 40 }).stopAge).toBe(50)
    })

    it('clamps the stop age to 65', () => {
        expect(normalizePensionParams({ stopAge: 70 }).stopAge).toBe(65)
    })

    it('raises the target age to 66', () => {
        expect(normalizePensionParams({ targetAge: 60 }).targetAge).toBe(66)
    })

    it('uses the default buckets when none are stored', () => {
        expect(normalizePensionParams({ buckets: undefined }).buckets).toEqual(
            defaultPensionParams().buckets
        )
    })

    it('keeps an empty list of buckets', () => {
        expect(normalizePensionParams({ buckets: [] }).buckets).toEqual([])
    })

    it('treats a cleared field (null) as 0 and a missing key as the default', () => {
        const cleared = normalizePensionParams({
            bvgSavings: null as unknown as number,
            bufferAmount: null as unknown as number,
            bvgInterestPct: null as unknown as number,
            inflationPct: null as unknown as number,
            buckets: [
                {
                    name: 'A',
                    value: null as unknown as number,
                    returnPct: null as unknown as number
                }
            ]
        })
        expect(cleared.bvgSavings).toBe(0)
        expect(cleared.bufferAmount).toBe(0)
        expect(cleared.bvgInterestPct).toBe(0)
        expect(cleared.inflationPct).toBe(0)
        expect(cleared.buckets).toEqual([{ name: 'A', value: 0, returnPct: 0 }])
        expect(normalizePensionParams({}).bvgSavings).toBe(defaultPensionParams().bvgSavings)
    })

    it('clamps the AHV years to 0-44 and amounts to 0', () => {
        const p = normalizePensionParams({ ahvYearsSoFar: 60, monthlySavings: -5 })
        expect(p.ahvYearsSoFar).toBe(44)
        expect(p.monthlySavings).toBe(0)
    })
})

function scenario(over: Partial<PensionSimulatorParams> = {}): PensionSimulatorParams {
    return {
        ageToday: 60,
        stopAge: 60,
        buckets: [{ name: 'A', value: 100_000, returnPct: 0 }],
        monthlySavings: 0,
        ahvAverageIncome: 0,
        ahvYearsSoFar: 0,
        bvgSavings: 0,
        bvgYearlyContribution: 0,
        bvgInterestPct: 0,
        bvgConversionRatePct: 0,
        targetAge: 70,
        bufferAmount: 0,
        inflationPct: 0,
        ...over
    }
}

function expectFinitePlan(plan: PensionPlan) {
    const numbers = [
        plan.monthlyBudget,
        plan.bucketMonthlyAt65,
        plan.ahvMonthly,
        plan.bvgMonthlyAt65,
        plan.wealthAtStop
    ]
    if (plan.bucketMonthlyBridge !== null) numbers.push(plan.bucketMonthlyBridge)
    for (const y of plan.years) numbers.push(y.wealth, y.ahv, y.bvg, y.ahvContribution, y.spending)
    for (const n of numbers) expect(Number.isFinite(n)).toBe(true)
}

describe('simulatePension', () => {
    it('takes spending and AHV contributions from the buckets', () => {
        const years = simulatePension(scenario(), 500)
        expect(years).toHaveLength(10)
        expect(years[0].ahvContribution).toBe(530)
        expect(years[0].wealth).toBeCloseTo(100_000 - 6_000 - 530, 6)
        expect(years[5].age).toBe(65)
        expect(years[5].ahvContribution).toBe(0)
        // From 65 the AHV pays part of the budget: the minimum pension for 5 of 44 years
        const ahvYear = 13 * ahvMonthlyPension(0, 5)
        expect(years[9].wealth).toBeCloseTo(100_000 - 10 * 6_000 - 5 * 530 + 5 * ahvYear, 6)
    })

    // One budget for all years: the pensions pay their part from 65, the buckets the rest
    it('takes only the part the pensions do not pay from the buckets', () => {
        const p = scenario({
            ageToday: 64,
            stopAge: 64,
            bvgSavings: 100_000,
            bvgConversionRatePct: 6
        })
        const years = simulatePension(p, 1000)
        expect(years[0].wealth).toBeCloseTo(100_000 - 12_000 - 530, 6)
        // From 65 the 2nd pillar pays 500 a month and the AHV its minimum for 1 of 44 years;
        // the buckets give the rest
        const ahvYear = 13 * ahvMonthlyPension(0, 1)
        expect(years[1].wealth).toBeCloseTo(100_000 - 12_000 - 530 - (12_000 - 6_000 - ahvYear), 6)
        expect(years[0].spending).toBeCloseTo(12_000, 6)
        expect(years[1].spending).toBeCloseTo(12_000, 6)
    })

    it('puts what the pensions pay above the budget back into the buckets', () => {
        const p = scenario({
            ageToday: 64,
            stopAge: 64,
            bvgSavings: 100_000,
            bvgConversionRatePct: 6
        })
        const years = simulatePension(p, 200)
        const ahvYear = 13 * ahvMonthlyPension(0, 1)
        expect(years[1].wealth - years[0].wealth).toBeCloseTo(12 * (500 - 200) + ahvYear, 6)
        expect(years[1].spending).toBeCloseTo(2_400, 6)
    })

    it('keeps the spending constant in today money under inflation', () => {
        const flat = simulatePension(scenario(), 500)
        const infl = simulatePension(
            scenario({
                inflationPct: 2,
                buckets: [{ name: 'A', value: 100_000, returnPct: 2 }]
            }),
            500
        )
        expect(Math.abs(infl[0].wealth - flat[0].wealth)).toBeLessThan(1)
        expect(infl[0].spending).toBeCloseTo(6000, 6)
    })

    it('does not index the 2nd pillar pension', () => {
        const base = { stopAge: 64, bvgSavings: 100_000, bvgConversionRatePct: 6 }
        const a = computePensionPlan(scenario({ ...base, ageToday: 64 }))
        expect(a.bvgMonthlyAt65).toBeCloseTo(500, 6)
        const b = computePensionPlan(scenario({ ...base, ageToday: 63, inflationPct: 2 }))
        expect(b.bvgMonthlyAt65).toBeCloseTo(500 / 1.02 ** 2, 6)
    })

    it('pays the 13 AHV amounts, constant in today money', () => {
        const p = scenario({
            ageToday: 21,
            stopAge: 21,
            ahvAverageIncome: 90_720,
            ahvYearsSoFar: 0,
            inflationPct: 1.5,
            targetAge: 70,
            buckets: [{ name: 'A', value: 1_000_000, returnPct: 3 }]
        })
        const plan = computePensionPlan(p)
        expect(plan.ahvMonthly).toBeCloseTo(2520, 6)
        const row = plan.years.find((y) => y.age === 66)!
        expect(row.ahv).toBeCloseTo(2520 * 13, 6)
    })
})

describe('computePensionPlan', () => {
    it('solves the defaults down to the buffer', () => {
        const p = defaultPensionParams()
        const plan = computePensionPlan(p)
        expect(plan.feasible).toBe(true)
        const last = plan.years[plan.years.length - 1]
        // the budget is floored to a whole franc, so the end wealth sits above the buffer by at
        // most the effect of one franc a month (about 700 on the defaults)
        expect(last.wealth).toBeGreaterThanOrEqual(p.bufferAmount)
        expect(last.wealth - p.bufferAmount).toBeLessThan(1000)
        const more = simulatePension(p, plan.monthlyBudget + 1)
        expect(more[more.length - 1].wealth).toBeLessThan(p.bufferAmount)
        for (const y of plan.years) expect(y.wealth).toBeGreaterThanOrEqual(-0.5)
        expect(plan.bucketMonthlyBridge).toBe(plan.monthlyBudget)
        expect(plan.bucketMonthlyAt65).toBeCloseTo(
            plan.monthlyBudget - (plan.ahvMonthly * 13) / 12 - plan.bvgMonthlyAt65,
            6
        )
        for (const y of plan.years.filter((y) => y.age >= p.stopAge))
            expect(y.spending).toBeCloseTo(12 * plan.monthlyBudget, 6)
    })

    it('has no bridge when the stop age is 65', () => {
        const plan = computePensionPlan(scenario({ ageToday: 55, stopAge: 65 }))
        expect(plan.bucketMonthlyBridge).toBeNull()
        expect(plan.years.every((y) => y.ahvContribution === 0)).toBe(true)
    })

    it('is infeasible when the wealth cannot cover the contributions', () => {
        const plan = computePensionPlan(
            scenario({
                ageToday: 40,
                stopAge: 40,
                buckets: [{ name: 'A', value: 1_000, returnPct: 0 }]
            })
        )
        expect(plan.feasible).toBe(false)
        expect(plan.monthlyBudget).toBe(0)
    })

    it('copes with no buckets', () => {
        const plan = computePensionPlan(scenario({ buckets: [] }))
        expectFinitePlan(plan)
    })

    it('is infeasible with no buckets and a bridge phase', () => {
        const plan = computePensionPlan(scenario({ buckets: [], ageToday: 55, stopAge: 60 }))
        expect(plan.feasible).toBe(false)
        expectFinitePlan(plan)
    })

    it('spends only the pensions with no buckets and no bridge', () => {
        const plan = computePensionPlan(scenario({ buckets: [], ageToday: 55, stopAge: 65 }))
        expect(plan.feasible).toBe(true)
        const pensions = (plan.ahvMonthly * 13) / 12 + plan.bvgMonthlyAt65
        expect(plan.monthlyBudget).toBe(Math.floor(pensions))
        expectFinitePlan(plan)
    })

    it('saves into buckets that start empty', () => {
        const plan = computePensionPlan(
            scenario({
                ageToday: 40,
                stopAge: 50,
                monthlySavings: 1000,
                buckets: [
                    { name: 'a', value: 0, returnPct: 5 },
                    { name: 'b', value: 0, returnPct: 1 }
                ]
            })
        )
        expect(plan.wealthAtStop).toBeGreaterThan(0)
        expect(Number.isNaN(plan.wealthAtStop)).toBe(false)
        expect(plan.years.every((y) => Number.isFinite(y.wealth))).toBe(true)
    })

    it('terminates with a negative return', () => {
        const plan = computePensionPlan(
            scenario({
                ageToday: 55,
                stopAge: 55,
                buckets: [{ name: 'A', value: 2_000_000, returnPct: -2 }]
            })
        )
        expect(plan.feasible).toBe(true)
    })
})
