// Math of the mortgage simulator: the month by month schedule of a loan for each payment method.
import type { MortgageSimulatorParams } from '@/lib/api/ToolsData'
import { parseLocalDate, toLocalDateString } from '@/utils/date'
import { irrPct } from './irr'

export const MORTGAGE_TOOL_TYPE = 'mortgage-simulator'

export type MortgageMethod = MortgageSimulatorParams['method']

export const MORTGAGE_METHODS: { value: MortgageMethod; label: string }[] = [
    { value: 'annuity', label: 'Bank (annuity)' },
    { value: 'linear', label: 'Linear' },
    { value: 'simple', label: 'Simple estimate' }
]

export const LIFE_INSURANCES: { value: MortgageSimulatorParams['lifeInsurance']; label: string }[] =
    [
        { value: 'none', label: 'None' },
        { value: 'fixed', label: 'Fixed amount per month' },
        { value: 'percent', label: '% of what you still owe' }
    ]

export const MIN_TERM_YEARS = 0.5
export const MAX_TERM_YEARS = 50

export function methodLabel(method: MortgageMethod): string {
    return MORTGAGE_METHODS.find((m) => m.value === method)?.label ?? method
}

// ── Defaults and stored scenarios ───────────────────────────────────

// A new scenario starts from these values, and stored ones fall back to them
export function defaultMortgageParams(today: Date = new Date()): MortgageSimulatorParams {
    return {
        method: 'annuity',
        loanAmount: 500_000,
        interestRatePct: 2,
        termYears: 25,
        startDate: toLocalDateString(today),
        lifeInsurance: 'none',
        lifeInsuranceMonthly: 50,
        lifeInsurancePct: 0.3
    }
}

// The default applies only to a missing key. A cleared number field emits null, which means 0: the
// user emptied it on purpose.
function amount(value: number | null | undefined, fallback: number): number {
    if (value === undefined) return fallback
    return typeof value === 'number' && Number.isFinite(value) ? Math.max(0, value) : 0
}

export function normalizeMortgageParams(
    stored: Partial<MortgageSimulatorParams>,
    today: Date = new Date()
): MortgageSimulatorParams {
    const d = defaultMortgageParams(today)
    const validDate =
        typeof stored.startDate === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(stored.startDate)
    return {
        method: MORTGAGE_METHODS.find((m) => m.value === stored.method)?.value ?? d.method,
        loanAmount: amount(stored.loanAmount, d.loanAmount),
        interestRatePct: amount(stored.interestRatePct, d.interestRatePct),
        termYears: Math.min(
            MAX_TERM_YEARS,
            Math.max(MIN_TERM_YEARS, amount(stored.termYears, d.termYears))
        ),
        startDate: validDate ? (stored.startDate as string) : d.startDate,
        lifeInsurance:
            LIFE_INSURANCES.find((l) => l.value === stored.lifeInsurance)?.value ?? d.lifeInsurance,
        lifeInsuranceMonthly: amount(stored.lifeInsuranceMonthly, d.lifeInsuranceMonthly),
        lifeInsurancePct: amount(stored.lifeInsurancePct, d.lifeInsurancePct)
    }
}

// ── Schedule ────────────────────────────────────────────────────────

export interface MortgageMonth {
    month: number // 1 is the first payment
    date: Date
    payment: number // interest + principal
    interest: number
    principal: number
    balance: number // still owed after the payment
    insurance: number // the life insurance, on top of the payment
}

export interface MortgageResult {
    method: MortgageMethod
    months: MortgageMonth[]
    firstPayment: number
    lastPayment: number
    firstTotal: number // the first payment with the life insurance
    lastTotal: number
    totalPaid: number // interest + principal
    totalInterest: number
    // What the loan really costs in % a year, with monthly compounding; null if it has no rate
    effectiveRatePct: number | null
    totalInsurance: number
    insuredRatePct: number | null // the effective rate with the life insurance as a cost
}

function toCents(value: number): number {
    return Math.round(value * 100) / 100
}

function sumOf(values: number[]): number {
    return toCents(values.reduce((total, v) => total + v, 0))
}

// The same day, some months later; the last day of the month when it is shorter
function addMonths(date: Date, months: number): Date {
    const lastDay = new Date(date.getFullYear(), date.getMonth() + months + 1, 0).getDate()
    return new Date(date.getFullYear(), date.getMonth() + months, Math.min(date.getDate(), lastDay))
}

// The constant payment that pays the loan back
function annuityPayment(loan: number, monthlyRate: number, months: number): number {
    if (monthlyRate === 0) return loan / months
    return (loan * monthlyRate) / (1 - Math.pow(1 + monthlyRate, -months))
}

function paymentDates(params: MortgageSimulatorParams): Date[] {
    const start = parseLocalDate(params.startDate)
    const count = Math.max(1, Math.round(params.termYears * 12))
    return Array.from({ length: count }, (_, i) => addMonths(start, i + 1))
}

// The premium of one month, for what is owed before its payment
function monthlyInsurance(params: MortgageSimulatorParams, owed: number): number {
    if (params.lifeInsurance === 'fixed') return toCents(params.lifeInsuranceMonthly)
    if (params.lifeInsurance === 'percent') {
        return toCents((owed * params.lifeInsurancePct) / 100 / 12)
    }
    return 0
}

function effectiveRate(loan: number, paid: number[]): number | null {
    return irrPct([
        { t: 0, amount: -loan },
        ...paid.map((amount, i) => ({ t: (i + 1) / 12, amount }))
    ])
}

// Each amount is rounded to cents, and the last payment takes what the rounding leaves
export function computeMortgage(
    params: MortgageSimulatorParams,
    method: MortgageMethod = params.method
): MortgageResult {
    const dates = paymentDates(params)
    const loan = toCents(params.loanAmount)
    // Each month counts as one twelfth of a year
    const monthlyRate = params.interestRatePct / 100 / 12
    const level = toCents(annuityPayment(loan, monthlyRate, dates.length))
    const share = toCents(loan / dates.length)

    let balance = loan
    const months = dates.map((date, i): MortgageMonth => {
        // The simple estimate charges the interest on the full loan until the end
        const interest = toCents((method === 'simple' ? loan : balance) * monthlyRate)
        const insurance = monthlyInsurance(params, balance)
        const planned = method === 'annuity' ? level - interest : share
        const isLast = i === dates.length - 1
        const principal = isLast ? balance : Math.min(balance, Math.max(0, toCents(planned)))
        balance = toCents(balance - principal)
        return {
            month: i + 1,
            date,
            payment: toCents(interest + principal),
            interest,
            principal,
            balance,
            insurance
        }
    })

    const first = months[0]
    const last = months[months.length - 1]
    return {
        method,
        months,
        firstPayment: first.payment,
        lastPayment: last.payment,
        firstTotal: toCents(first.payment + first.insurance),
        lastTotal: toCents(last.payment + last.insurance),
        totalPaid: sumOf(months.map((m) => m.payment)),
        totalInterest: sumOf(months.map((m) => m.interest)),
        effectiveRatePct: effectiveRate(
            loan,
            months.map((m) => m.payment)
        ),
        totalInsurance: sumOf(months.map((m) => m.insurance)),
        insuredRatePct: effectiveRate(
            loan,
            months.map((m) => m.payment + m.insurance)
        )
    }
}

export interface MortgageYear {
    year: number // 1 is the first year of the loan
    interest: number
    principal: number
}

export function mortgageYears(months: MortgageMonth[]): MortgageYear[] {
    const years: MortgageYear[] = []
    for (const m of months) {
        const index = Math.floor((m.month - 1) / 12)
        years[index] ??= { year: index + 1, interest: 0, principal: 0 }
        years[index].interest += m.interest
        years[index].principal += m.principal
    }
    return years
}
