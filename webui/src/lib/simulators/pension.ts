import type { PensionBucket, PensionSimulatorParams } from '@/lib/api/ToolsData'
import {
    PENSION_START_AGE,
    AHV_FULL_YEARS,
    ahvMonthlyPension,
    ahvNonEmployedContribution
} from './ahv'

export const PENSION_TOOL_TYPE = 'pension-simulator'

const MIN_AGE_TODAY = 18
const MIN_TARGET_AGE = PENSION_START_AGE + 1
const MAX_TARGET_AGE = 110

function defaultBuckets(): PensionBucket[] {
    return [
        { name: 'ETFs', value: 400_000, returnPct: 8 },
        { name: 'Bonds', value: 100_000, returnPct: 3 },
        { name: 'Cash', value: 30_000, returnPct: 0.5 }
    ]
}

// A new case starts from these values, and stored cases fall back to them
export function defaultPensionParams(): PensionSimulatorParams {
    return {
        ageToday: 45,
        stopAge: 55,
        buckets: defaultBuckets(),
        monthlySavings: 3000,
        ahvAverageIncome: 120_000,
        ahvYearsSoFar: 22,
        bvgSavings: 250_000,
        bvgYearlyContribution: 18_000,
        bvgInterestPct: 1.5,
        bvgConversionRatePct: 5.4,
        targetAge: 90,
        bufferAmount: 100_000,
        inflationPct: 1.5
    }
}

function clamp(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value))
}

function nonNegative(value: number): number {
    return Math.max(0, value)
}

// The default applies only to a missing key. A cleared number field emits null, which means 0:
// the user emptied it on purpose.
function orDefault(value: number | null | undefined, fallback: number): number {
    if (value === undefined) return fallback
    return value ?? 0
}

// Fills in what a stored case lacks and keeps the ages in their valid order. An empty list of
// buckets is kept: the user removed all rows.
export function normalizePensionParams(
    stored: Partial<PensionSimulatorParams>
): PensionSimulatorParams {
    const d = defaultPensionParams()
    const ageToday = clamp(
        orDefault(stored.ageToday, d.ageToday),
        MIN_AGE_TODAY,
        PENSION_START_AGE - 1
    )
    return {
        ageToday,
        stopAge: clamp(orDefault(stored.stopAge, d.stopAge), ageToday, PENSION_START_AGE),
        buckets: (stored.buckets ?? d.buckets).map((b) => ({
            name: b.name,
            value: nonNegative(orDefault(b.value, 0)),
            returnPct: orDefault(b.returnPct, 0)
        })),
        monthlySavings: nonNegative(orDefault(stored.monthlySavings, d.monthlySavings)),
        ahvAverageIncome: nonNegative(orDefault(stored.ahvAverageIncome, d.ahvAverageIncome)),
        ahvYearsSoFar: clamp(orDefault(stored.ahvYearsSoFar, d.ahvYearsSoFar), 0, AHV_FULL_YEARS),
        bvgSavings: nonNegative(orDefault(stored.bvgSavings, d.bvgSavings)),
        bvgYearlyContribution: nonNegative(
            orDefault(stored.bvgYearlyContribution, d.bvgYearlyContribution)
        ),
        bvgInterestPct: orDefault(stored.bvgInterestPct, d.bvgInterestPct),
        bvgConversionRatePct: nonNegative(
            orDefault(stored.bvgConversionRatePct, d.bvgConversionRatePct)
        ),
        targetAge: clamp(orDefault(stored.targetAge, d.targetAge), MIN_TARGET_AGE, MAX_TARGET_AGE),
        bufferAmount: nonNegative(orDefault(stored.bufferAmount, d.bufferAmount)),
        inflationPct: orDefault(stored.inflationPct, d.inflationPct)
    }
}

export interface PensionYear {
    age: number // age during this year
    wealth: number // bucket total at the end of the year, today's CHF
    ahv: number // AHV paid this year, today's CHF (13 monthly amounts)
    bvg: number // 2nd pillar paid this year, today's CHF
    ahvContribution: number // non-employed AHV contribution this year, today's CHF
    spending: number // total spent this year (buckets + pensions), today's CHF
}

// One monthly budget, the same from the stop age to the target age. The buckets pay all of it in
// the bridge years; from 65 the pensions pay their part and the buckets the rest.
export interface PensionPlan {
    feasible: boolean
    monthlyBudget: number // today's CHF
    bucketMonthlyBridge: number | null // from the buckets in the bridge years; null when stopAge = 65
    // from the buckets at 65: budget - AHV (13th spread) - 2nd pillar; below 0 when the pensions
    // pay more than the budget and the rest goes back into the buckets
    bucketMonthlyAt65: number
    ahvMonthly: number // today's CHF, without the 13th
    bvgMonthlyAt65: number // today's CHF at age 65
    wealthAtStop: number // bucket total at stopAge, today's CHF
    years: PensionYear[] // ageToday ... targetAge - 1
}

const SOLVER_MAX_DOUBLINGS = 40
const SOLVER_BISECTIONS = 60
const SOLVER_TOLERANCE = 0.5

function inflationFactor(params: PensionSimulatorParams, t: number): number {
    return (1 + params.inflationPct / 100) ** t
}

function sum(values: number[]): number {
    return values.reduce((a, b) => a + b, 0)
}

// Adds an amount (negative to take out) to the buckets in proportion to their value, or evenly
// when the total is not positive
function spreadOver(values: number[], amount: number): number[] {
    if (values.length === 0) return values
    const total = sum(values)
    if (total <= 0) return values.map((v) => v + amount / values.length)
    return values.map((v) => v + (amount * v) / total)
}

function ahvMonthlyOf(params: PensionSimulatorParams): number {
    const years = Math.min(
        AHV_FULL_YEARS,
        params.ahvYearsSoFar + (PENSION_START_AGE - params.ageToday)
    )
    return ahvMonthlyPension(params.ahvAverageIncome, years)
}

// Nominal monthly 2nd pillar pension at 65, fixed from then on
function bvgNominalMonthly(params: PensionSimulatorParams): number {
    const growth = 1 + params.bvgInterestPct / 100
    let savings = params.bvgSavings
    for (let age = params.ageToday; age < PENSION_START_AGE; age++) {
        savings *= growth
        if (age < params.stopAge) savings += params.bvgYearlyContribution
    }
    return (savings * params.bvgConversionRatePct) / 100 / 12
}

// Steps the buckets one year at a time and records each year in today's money. From the stop age
// the person spends monthlyBudget (today's CHF); the buckets pay what the pensions do not.
export function simulatePension(
    params: PensionSimulatorParams,
    monthlyBudget: number
): PensionYear[] {
    const ahvMonthly = ahvMonthlyOf(params)
    const bvgNominal = bvgNominalMonthly(params)
    // With no buckets, money goes in and out of one implicit bucket at 0 % return, so spending
    // without wealth drives the wealth below 0
    const returns = params.buckets.length > 0 ? params.buckets.map((b) => b.returnPct) : [0]
    let values = params.buckets.length > 0 ? params.buckets.map((b) => b.value) : [0]
    const rows: PensionYear[] = []

    for (let age = params.ageToday; age < params.targetAge; age++) {
        const t = age - params.ageToday
        const fEnd = inflationFactor(params, t + 1)
        const base = sum(values) / inflationFactor(params, t)

        values = values.map((v, i) => v * (1 + returns[i] / 100))

        const pensions = age >= PENSION_START_AGE
        const ahv = pensions ? ahvMonthly * 13 : 0
        const bvg = pensions ? (12 * bvgNominal) / fEnd : 0

        let contribution = 0
        const spending = age >= params.stopAge
        if (!spending) {
            values = spreadOver(values, 12 * params.monthlySavings)
        } else {
            if (age < PENSION_START_AGE) contribution = ahvNonEmployedContribution(base)
            // Negative when the pensions pay more than the budget: the rest goes into the buckets
            const fromBuckets = 12 * monthlyBudget - ahv - bvg
            values = spreadOver(values, -(fromBuckets + contribution) * fEnd)
        }

        rows.push({
            age,
            wealth: sum(values) / fEnd,
            ahv,
            bvg,
            ahvContribution: contribution,
            spending: spending ? 12 * monthlyBudget : 0
        })
    }
    return rows
}

function isFeasible(years: PensionYear[], bufferAmount: number): boolean {
    if (years.length === 0) return true
    if (years.some((y) => y.wealth < -SOLVER_TOLERANCE)) return false
    return years[years.length - 1].wealth >= bufferAmount
}

// Finds the highest whole-franc monthly budget that keeps the wealth above the buffer at the
// target age, by doubling to an infeasible bound and bisecting
export function computePensionPlan(params: PensionSimulatorParams): PensionPlan {
    const ahvMonthly = ahvMonthlyOf(params)
    const bvgMonthlyAt65 =
        bvgNominalMonthly(params) / inflationFactor(params, PENSION_START_AGE - params.ageToday)
    const zeroYears = simulatePension(params, 0)
    const stopIndex = params.stopAge - params.ageToday
    const wealthAtStop =
        stopIndex === 0 ? sum(params.buckets.map((b) => b.value)) : zeroYears[stopIndex - 1].wealth

    const build = (feasible: boolean, budget: number, years: PensionYear[]): PensionPlan => ({
        feasible,
        monthlyBudget: budget,
        bucketMonthlyBridge: params.stopAge >= PENSION_START_AGE ? null : budget,
        bucketMonthlyAt65: feasible ? budget - (ahvMonthly * 13) / 12 - bvgMonthlyAt65 : 0,
        ahvMonthly,
        bvgMonthlyAt65,
        wealthAtStop,
        years
    })

    const ok = (w: number) => isFeasible(simulatePension(params, w), params.bufferAmount)
    if (!isFeasible(zeroYears, params.bufferAmount)) return build(false, 0, zeroYears)

    let lo = 0
    let hi = Math.max(1000, wealthAtStop / 12)
    for (let i = 0; i < SOLVER_MAX_DOUBLINGS && ok(hi); i++) {
        lo = hi
        hi *= 2
    }
    // Still feasible after the last doubling: no usable bound, so report no plan instead of a
    // meaningless huge amount
    if (ok(hi)) return build(false, 0, zeroYears)
    for (let i = 0; i < SOLVER_BISECTIONS; i++) {
        const mid = (lo + hi) / 2
        if (ok(mid)) lo = mid
        else hi = mid
    }
    const w = Math.floor(lo)
    return build(true, w, simulatePension(params, w))
}
