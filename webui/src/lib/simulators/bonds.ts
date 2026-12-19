import type { BondsSimulatorParams } from '@/lib/api/ToolsData'
import { irrPct } from './irr'
import type { CashFlow } from './irr'

const DEFAULT_YEARS = 10
const MAX_YEARS = 50
const MIN_YEARS = 1 / 12 // one month
const EPS = 1e-9
const DEFAULT_MATURITY_MONTHS = 120

// A case as stored. Legacy cases keep a whole-year duration instead of the maturity date.
export type StoredBondsParams = Partial<BondsSimulatorParams> & { yearsToMaturity?: number }

// ── Maturity dates ───────────────────────────────────────────────────
// A maturity is a month: the page picks one, and its duration counts whole months from this one

// The first of the month, that many months after d
export function addMonths(d: Date, months: number): Date {
    return new Date(d.getFullYear(), d.getMonth() + months, 1)
}

// The maturity month as stored, e.g. "2036-02-01", and back
export function formatMaturityDate(d: Date): string {
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01`
}

export function parseMaturityDate(stored: string): Date {
    const [year, month] = stored.split('-').map(Number)
    return new Date(year, (month || 1) - 1, 1)
}

// Whole months from this month to the maturity month; at least one, the shortest maturity the
// page offers
export function monthsToMaturity(maturity: Date, today: Date): number {
    return Math.max(
        1,
        (maturity.getFullYear() - today.getFullYear()) * 12 + maturity.getMonth() - today.getMonth()
    )
}

// ── Defaults and stored cases ────────────────────────────────────────

// A new case starts from these values, maturing in 10 years, and stored cases fall back to them
export function defaultBondsParams(today: Date): BondsSimulatorParams {
    return {
        faceValue: 1000,
        purchasePrice: 950,
        couponRatePct: 4,
        couponFrequency: 2,
        maturityDate: formatMaturityDate(addMonths(today, DEFAULT_MATURITY_MONTHS)),
        taxesPct: 25
    }
}

// Fills in what a stored case lacks and converts a legacy duration. The page and the list of
// simulations both read stored cases through it, so a case shows the same YTM in both, saved or not.
export function normalizeBondsParams(stored: StoredBondsParams, today: Date): BondsSimulatorParams {
    const d = defaultBondsParams(today)
    const legacyMaturity = stored.yearsToMaturity
        ? formatMaturityDate(addMonths(today, Math.round(stored.yearsToMaturity) * 12))
        : null
    return {
        faceValue: stored.faceValue ?? d.faceValue,
        purchasePrice: stored.purchasePrice ?? d.purchasePrice,
        couponRatePct: stored.couponRatePct ?? d.couponRatePct,
        couponFrequency: stored.couponFrequency ?? d.couponFrequency,
        maturityDate: stored.maturityDate || legacyMaturity || d.maturityDate,
        taxesPct: stored.taxesPct ?? d.taxesPct
    }
}

export interface BondsProjectionSeries {
    invested: number[]
    totalValue: number[]
    cumulativeCoupons: number[]
}

export interface BondsProjection {
    years: number[]
    invested: number
    totalCoupons: number // gross coupon income over the life
    couponTaxPaid: number
    capitalGain: number // face − purchase (negative for premium bonds)
    capitalGainTaxPaid: number
    totalReturn: number // net gain over purchase price
    finalValue: number // net value at maturity (incl. accumulated coupons)
    netYTM: number // after-tax YTM (IRR of after-tax cash flows), %
    series: BondsProjectionSeries
}

// IRR of the after-tax cash flows, expressed as an effective annual %.
// price is paid at t=0; each cash flow is discounted by its time in years.
function computeNetYTM(price: number, cashFlows: CashFlow[]): number {
    if (price <= 0 || cashFlows.length === 0) return 0
    return irrPct([{ t: 0, amount: -price }, ...cashFlows]) ?? 0
}

export function computeBondsProjection(
    params: BondsSimulatorParams,
    durationYears?: number
): BondsProjection {
    const face = params.faceValue ?? 0
    const price = params.purchasePrice ?? 0
    const couponPct = params.couponRatePct ?? 0
    const freq = params.couponFrequency === 2 ? 2 : 1
    const taxRate = (params.taxesPct ?? 0) / 100
    const T = Math.min(Math.max(MIN_YEARS, durationYears ?? DEFAULT_YEARS), MAX_YEARS)

    // Year-end grid points for the chart: whole years up to maturity, plus a final
    // partial-year point when maturity does not fall on a whole year.
    const lastWhole = Math.floor(T + EPS)
    const gridTimes: number[] = []
    for (let i = 0; i <= lastWhole; i++) gridTimes.push(i)
    if (T - lastWhole > EPS) gridTimes.push(T)

    if (face === 0 && price === 0) {
        const zeros = gridTimes.map(() => 0)
        return {
            years: gridTimes,
            invested: 0,
            totalCoupons: 0,
            couponTaxPaid: 0,
            capitalGain: 0,
            capitalGainTaxPaid: 0,
            totalReturn: 0,
            finalValue: 0,
            netYTM: 0,
            series: { invested: zeros, totalValue: zeros, cumulativeCoupons: zeros }
        }
    }

    const grossCouponPerPeriod = (face * (couponPct / 100)) / freq
    const netCouponPerPeriod = grossCouponPerPeriod * (1 - taxRate)

    // Full coupon periods plus a possible prorated stub for the partial final period.
    const fullPeriods = Math.floor(T * freq + EPS)
    const stubFraction = T * freq - fullPeriods // fraction of a coupon period (0..1)
    const hasStub = stubFraction > EPS
    const stubGrossCoupon = grossCouponPerPeriod * stubFraction
    const stubNetCoupon = stubGrossCoupon * (1 - taxRate)

    const capitalGain = face - price
    const capitalGainTaxPaid = Math.max(0, capitalGain) * taxRate
    const netRedemption = face - capitalGainTaxPaid

    // Net coupon income accumulated (as cash, no reinvestment return) by a given time.
    const cumNetCouponsBy = (t: number): number => {
        const periods = Math.min(fullPeriods, Math.floor(t * freq + EPS))
        let total = netCouponPerPeriod * periods
        if (t >= T - EPS && hasStub) total += stubNetCoupon
        return total
    }

    const investedArr = gridTimes.map(() => price)
    const cumCouponsArr = gridTimes.map((t) => cumNetCouponsBy(t))
    const totalValueArr = gridTimes.map((t, i) => {
        const principal = t >= T - EPS ? netRedemption : price
        return principal + cumCouponsArr[i]
    })

    const sumNetCoupons = netCouponPerPeriod * fullPeriods + (hasStub ? stubNetCoupon : 0)
    const finalValue = netRedemption + sumNetCoupons
    const totalReturn = finalValue - price
    const totalCoupons = grossCouponPerPeriod * fullPeriods + (hasStub ? stubGrossCoupon : 0)
    const couponTaxPaid = totalCoupons * taxRate

    // After-tax cash flows for the YTM: a coupon at each full period, then the
    // redemption (plus any prorated stub coupon) at maturity.
    const cashFlows: CashFlow[] = []
    for (let p = 1; p <= fullPeriods; p++) {
        cashFlows.push({ t: p / freq, amount: netCouponPerPeriod })
    }
    cashFlows.push({ t: T, amount: netRedemption + (hasStub ? stubNetCoupon : 0) })
    const netYTM = computeNetYTM(price, cashFlows)

    return {
        years: gridTimes,
        invested: price,
        totalCoupons,
        couponTaxPaid,
        capitalGain,
        capitalGainTaxPaid,
        totalReturn,
        finalValue,
        netYTM,
        series: {
            invested: investedArr,
            totalValue: totalValueArr,
            cumulativeCoupons: cumCouponsArr
        }
    }
}

export function computeBondsExpectedReturn(
    params: BondsSimulatorParams,
    durationYears?: number
): number {
    return computeBondsProjection(params, durationYears).netYTM
}
