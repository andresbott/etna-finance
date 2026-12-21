import type { TaxCurve, TaxEntryParams } from '@/lib/api/ToolsData'

const MIN_EXTRAPOLATION_MONTHS = 3
const MS_PER_DAY = 86_400_000

export interface TaxResult {
    taxedBase: number
    ratePct: number
    tax: number
}

export interface MonthAmount {
    month: string // "YYYY-MM"
    amount: number
}

export interface TrendPoint {
    date: Date
    value: number
}

export function normalizeTaxParams(p: Partial<TaxEntryParams>): TaxEntryParams {
    return {
        kind: p.kind ?? 'income',
        accountIds: p.accountIds ?? [],
        allowance: p.allowance ?? 0,
        rateMode: p.rateMode ?? 'fixed',
        fixedRatePct: p.fixedRatePct ?? 0,
        curve: p.curve ?? { topRatePct: 0, midpoint: 0, steepness: 0 }
    }
}

// ── Rate curve ───────────────────────────────────────────────────────

export function isValidCurve(c: TaxCurve): boolean {
    return c.topRatePct > 0 && c.topRatePct <= 100 && c.midpoint > 0 && c.steepness > 0
}

// The average rate on a base, as a fraction (0.0575 is 5.75%):
// top * b^s / (b^s + m^s), written with a logistic so that it never overflows
export function curveAverageRate(base: number, c: TaxCurve): number {
    if (!(base > 0) || !isValidCurve(c)) return 0
    const exponent = c.steepness * Math.log(base / c.midpoint)
    const share = 1 / (1 + Math.exp(-exponent))
    return (c.topRatePct / 100) * share
}

export function computeTax(rawBase: number, p: TaxEntryParams): TaxResult {
    const taxedBase = Math.max(0, rawBase - p.allowance)
    if (taxedBase === 0) return { taxedBase: 0, ratePct: 0, tax: 0 }
    const ratePct =
        p.rateMode === 'fixed' ? p.fixedRatePct : curveAverageRate(taxedBase, p.curve) * 100
    return { taxedBase, ratePct, tax: (taxedBase * ratePct) / 100 }
}

// ── Income of a year ─────────────────────────────────────────────────

// The months of the year that ended before today (UTC)
export function completeMonths(year: number, today: Date): number {
    const current = today.getUTCFullYear()
    if (year < current) return 12
    if (year > current) return 0
    return today.getUTCMonth()
}

export function canExtrapolate(year: number, today: Date): boolean {
    return (
        year === today.getUTCFullYear() && completeMonths(year, today) >= MIN_EXTRAPOLATION_MONTHS
    )
}

// The sum of the complete months plus their average for each missing month.
// Income of the current, incomplete month does not count. Call it only when canExtrapolate.
export function extrapolateIncome(months: MonthAmount[], year: number, today: Date): number {
    const complete = completeMonths(year, today)
    if (complete === 0) return 0
    let sum = 0
    for (const m of months) {
        const [y, mo] = m.month.split('-').map(Number)
        if (y === year && mo >= 1 && mo <= complete) sum += m.amount
    }
    return sum + (sum / complete) * (12 - complete)
}

export function actualIncome(months: MonthAmount[], year: number): number {
    let sum = 0
    for (const m of months) {
        if (Number(m.month.split('-')[0]) === year) sum += m.amount
    }
    return sum
}

// ── Trend ────────────────────────────────────────────────────────────

// The value at a date of the least-squares line through the points
export function trendValueAt(points: TrendPoint[], at: Date): number {
    if (points.length === 0) return 0
    if (points.length === 1) return points[0].value
    const t0 = points[0].date.getTime()
    const xs = points.map((p) => (p.date.getTime() - t0) / MS_PER_DAY)
    const n = points.length
    const meanX = xs.reduce((a, b) => a + b, 0) / n
    const meanY = points.reduce((a, p) => a + p.value, 0) / n
    let sxx = 0
    let sxy = 0
    for (let i = 0; i < n; i++) {
        sxx += (xs[i] - meanX) ** 2
        sxy += (xs[i] - meanX) * (points[i].value - meanY)
    }
    if (sxx === 0) return meanY
    const slope = sxy / sxx
    return meanY + slope * ((at.getTime() - t0) / MS_PER_DAY - meanX)
}
