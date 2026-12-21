import type { TaxCurve } from '@/lib/api/ToolsData'
import { curveAverageRate, isValidCurve } from './tax'

export interface TaxPoint {
    amount: number
    tax: number
}

export interface TaxFitDiff extends TaxPoint {
    fitted: number
    diff: number
}

const MIN_POINTS = 3
const MIN_SCALE = 500
const MAX_ITERATIONS = 500
const TOLERANCE = 1e-10
const MAX_TOP_PCT = 60
const MAX_LOG = 50
const DEFAULT_STEEPNESS = 2

// The vector [logit(top/100), ln(midpoint), ln(steepness)] is unconstrained
function toCurve(x: number[]): TaxCurve {
    return {
        topRatePct: 100 / (1 + Math.exp(-x[0])),
        midpoint: Math.exp(Math.min(MAX_LOG, Math.max(-MAX_LOG, x[1]))),
        steepness: Math.exp(Math.min(MAX_LOG, Math.max(-MAX_LOG, x[2])))
    }
}

function fromCurve(c: TaxCurve): number[] {
    const p = c.topRatePct / 100
    return [Math.log(p / (1 - p)), Math.log(c.midpoint), Math.log(c.steepness)]
}

function median(values: number[]): number {
    const s = [...values].sort((a, b) => a - b)
    const mid = Math.floor(s.length / 2)
    return s.length % 2 ? s[mid] : (s[mid - 1] + s[mid]) / 2
}

function defaultStart(points: TaxPoint[]): TaxCurve {
    const maxRatePct = Math.max(...points.map((p) => (p.tax / p.amount) * 100))
    const topRatePct = Math.min(MAX_TOP_PCT, Math.max(0.1, 1.5 * maxRatePct))
    return {
        topRatePct,
        midpoint: median(points.map((p) => p.amount)),
        steepness: DEFAULT_STEEPNESS
    }
}

function fittedTax(amount: number, c: TaxCurve): number {
    return amount * curveAverageRate(amount, c)
}

function residual(x: number[], points: TaxPoint[]): number {
    const c = toCurve(x)
    let sum = 0
    for (const p of points) {
        const r = (fittedTax(p.amount, c) - p.tax) / Math.max(p.tax, MIN_SCALE)
        sum += r * r
    }
    return Number.isFinite(sum) ? sum : Number.MAX_VALUE
}

// Nelder-Mead simplex minimization, standard coefficients
function nelderMead(f: (x: number[]) => number, x0: number[]): number[] {
    const n = x0.length
    let simplex = [
        x0,
        ...x0.map((v, i) =>
            x0.map((w, j) => (i === j ? v + (v === 0 ? 0.25 : 0.2 * Math.abs(v)) : w))
        )
    ]
    let values = simplex.map(f)
    const combine = (a: number[], b: number[], t: number) => a.map((v, i) => v + t * (b[i] - v))

    for (let iter = 0; iter < MAX_ITERATIONS; iter++) {
        const order = values.map((_, i) => i).sort((a, b) => values[a] - values[b])
        simplex = order.map((i) => simplex[i])
        values = order.map((i) => values[i])
        if (Math.abs(values[n] - values[0]) < TOLERANCE) break

        const centroid = simplex[0].map(
            (_, j) => simplex.slice(0, n).reduce((s, v) => s + v[j], 0) / n
        )
        const worst = simplex[n]
        const reflected = combine(centroid, worst, -1)
        const fr = f(reflected)
        if (fr < values[0]) {
            const expanded = combine(centroid, worst, -2)
            const fe = f(expanded)
            simplex[n] = fe < fr ? expanded : reflected
            values[n] = Math.min(fe, fr)
        } else if (fr < values[n - 1]) {
            simplex[n] = reflected
            values[n] = fr
        } else {
            const contracted = combine(centroid, worst, fr < values[n] ? -0.5 : 0.5)
            const fc = f(contracted)
            if (fc < Math.min(fr, values[n])) {
                simplex[n] = contracted
                values[n] = fc
            } else {
                for (let i = 1; i <= n; i++) {
                    simplex[i] = combine(simplex[0], simplex[i], 0.5)
                    values[i] = f(simplex[i])
                }
            }
        }
    }
    let best = 0
    values.forEach((v, i) => {
        if (v < values[best]) best = i
    })
    return simplex[best]
}

// Fits the curve to points of (amount, tax). Returns null with fewer than 3 usable points.
export function fitTaxCurve(
    points: TaxPoint[],
    start?: TaxCurve
): { curve: TaxCurve; diffs: TaxFitDiff[] } | null {
    const usable = points.filter((p) => p.amount > 0 && p.tax >= 0)
    if (usable.length < MIN_POINTS) return null

    const from =
        start && isValidCurve(start) && start.topRatePct < 100 ? start : defaultStart(usable)
    const x0 = fromCurve(from)
    // a top rate of 0 (all taxes 0) has no logit: begin at a small one
    if (!Number.isFinite(x0[0])) x0[0] = Math.log(0.001 / 0.999)

    const curve = toCurve(nelderMead((x) => residual(x, usable), x0))
    const diffs = usable.map((p) => {
        const fitted = fittedTax(p.amount, curve)
        return { amount: p.amount, tax: p.tax, fitted, diff: fitted - p.tax }
    })
    return { curve, diffs }
}
