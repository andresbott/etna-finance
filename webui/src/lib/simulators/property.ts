// Math shared by the real-estate and buy-vs-rent simulators: mortgage payments, equity,
// principals, how the amount financed splits across mortgages and the yearly costs of owning. A page field is null while the user clears it,
// so missing amounts count as 0 here.

// How an amortizing mortgage is paid back: an annuity pays the same each month, a linear
// repayment takes the same principal off each month (Swiss direct amortization)
export type AmortizationType = 'annuity' | 'linear'

export function calcMonthlyPayment(
    principal: number,
    annualRate: number,
    termYears: number,
    amortize: boolean
): number {
    if (principal <= 0 || annualRate < 0) return 0
    if (!amortize) {
        // Interest only: nothing is paid back, so the term doesn't matter
        return (principal * (annualRate / 100)) / 12
    }
    if (termYears <= 0) return 0
    const monthlyRate = annualRate / 100 / 12
    if (monthlyRate === 0) {
        return principal / (termYears * 12)
    }
    const months = termYears * 12
    const factor = Math.pow(1 + monthlyRate, months)
    return (principal * (monthlyRate * factor)) / (factor - 1)
}

export function calcTotalInterest(
    principal: number,
    annualRate: number,
    termYears: number,
    amortize: boolean,
    amortizationType: AmortizationType = 'annuity'
): number {
    if (amortize && amortizationType === 'linear') {
        if (principal <= 0 || annualRate < 0 || termYears <= 0) return 0
        // The balance falls by principal / months each month, so it averages (months + 1) / 2 payments' worth
        const months = termYears * 12
        return (principal * (annualRate / 100 / 12) * (months + 1)) / 2
    }
    const monthly = calcMonthlyPayment(principal, annualRate, termYears, amortize)
    if (amortize) {
        // Never below 0: without a term there are no payments, and at a 0% rate rounding
        // can leave the payments a hair under the principal
        return Math.max(0, monthly * termYears * 12 - principal)
    }
    // Interest-only: return annual interest (term is irrelevant)
    return monthly * 12
}

export function calcTotalEquity(
    cashEquity: number | null | undefined,
    additionalEquity: ReadonlyArray<{ amount: number | null }> | null | undefined
): number {
    const additional = (additionalEquity ?? []).reduce((sum, e) => sum + (e.amount ?? 0), 0)
    return (cashEquity ?? 0) + additional
}

export function calcMortgageNeeded(
    purchasePrice: number | null | undefined,
    totalEquity: number
): number {
    return Math.max(0, (purchasePrice ?? 0) - totalEquity)
}

export function calcMortgagePrincipal(
    mortgageNeeded: number,
    splitPct: number | null | undefined
): number {
    return (mortgageNeeded * (splitPct ?? 0)) / 100
}

// Whole percents in proportion to the weights (even when they are all 0), adding up to 100: each
// share is rounded down and the points left go to the largest remainders (on a tie, to the later
// mortgage)
function toWholePercents(weights: readonly number[]): number[] {
    const total = weights.reduce((sum, w) => sum + w, 0)
    const exact = weights.map((w) => (total > 0 ? (w / total) * 100 : 100 / weights.length))
    const result = exact.map((pct) => Math.floor(pct))
    let left = 100 - result.reduce((sum, pct) => sum + pct, 0)
    const byRemainder = exact
        .map((_, i) => i)
        .sort((a, b) => exact[b] - result[b] - (exact[a] - result[a]) || b - a)
    for (const i of byRemainder) {
        if (left <= 0) break
        result[i]++
        left--
    }
    return result
}

// Splits after adding a mortgage at the end: the new one gets an even share, taken from the others
// in proportion to their splits, so removing it again restores them
export function splitsAfterAdd(splits: readonly number[]): number[] {
    const total = splits.reduce((sum, pct) => sum + pct, 0)
    const weights =
        total > 0 ? splits.map((pct) => (pct / total) * splits.length) : splits.map(() => 1)
    return toWholePercents([...weights, 1])
}

// Splits after removing the mortgage at index: the others grow back to 100%, keeping their proportions
export function splitsAfterRemove(splits: readonly number[], index: number): number[] {
    return toWholePercents(splits.filter((_, i) => i !== index))
}

// Splits after setting the one at index to value (kept within 0–100%): with two mortgages, the
// other one takes the rest
export function splitsAfterChange(
    splits: readonly number[],
    index: number,
    value: number
): number[] {
    const pct = Math.min(100, Math.max(0, value))
    const result = [...splits]
    result[index] = pct
    if (result.length === 2) {
        result[1 - index] = 100 - pct
    }
    return result
}

// Splits after setting the principal of the one at index: its split becomes the principal's share
// of the amount financed, as splitsAfterChange sets it. With nothing to finance there is no share.
export function splitsAfterPrincipalChange(
    splits: readonly number[],
    index: number,
    principal: number,
    mortgageNeeded: number
): number[] {
    if (mortgageNeeded <= 0) return [...splits]
    return splitsAfterChange(splits, index, (principal / mortgageNeeded) * 100)
}

// The warning to show when the mortgages don't finance exactly the price minus the equity, or ''
// when they do (a gap under 1 is rounding). formatAmount formats an amount the way the page does.
export function financingGapWarning(
    financingGap: number,
    totalSplitPct: number,
    mortgageCount: number,
    formatAmount: (amount: number) => string
): string {
    if (Math.abs(financingGap) < 1) return ''
    if (mortgageCount === 0)
        return `No mortgage covers the ${formatAmount(financingGap)} to finance`
    const gap = formatAmount(Math.abs(financingGap))
    return (
        `Split total: ${totalSplitPct.toFixed(0)}% (should be 100%) — ` +
        (financingGap > 0 ? `${gap} is not financed` : `${gap} more is borrowed than needed`)
    )
}

export interface RecurringCostInputs {
    useSimpleCosts?: boolean
    incidentalPct?: number
    otherCosts?: number
    propertyTax?: number
    insurance?: number
    maintenancePct?: number
    renovationFund?: number
    vacancyPct?: number
    managementPct?: number
}

// The amounts the percentages apply to; each simulator picks its own
export interface RecurringCostBases {
    purchasePrice: number
    maintenanceBase: number
    annualRent: number
}

export interface RecurringCosts {
    incidental: number
    maintenance: number
    vacancy: number
    management: number
    total: number
    // The part of the total that doesn't depend on the rent
    fixed: number
    // The share of the rent the rest of the total takes: vacancy and management, in detailed mode
    rentShare: number
}

// Simple mode counts an incidental reserve on the price plus other costs. Detailed mode counts
// tax, insurance, maintenance, the renovation fund, and vacancy and management on the rent.
export function calcRecurringCosts(
    costs: RecurringCostInputs,
    bases: RecurringCostBases
): RecurringCosts {
    const incidental = (bases.purchasePrice * (costs.incidentalPct ?? 0)) / 100
    const maintenance = (bases.maintenanceBase * (costs.maintenancePct ?? 0)) / 100
    const vacancy = (bases.annualRent * (costs.vacancyPct ?? 0)) / 100
    const management = (bases.annualRent * (costs.managementPct ?? 0)) / 100
    if (costs.useSimpleCosts ?? true) {
        const fixed = incidental + (costs.otherCosts ?? 0)
        return { incidental, maintenance, vacancy, management, total: fixed, fixed, rentShare: 0 }
    }
    const fixed =
        (costs.propertyTax ?? 0) +
        (costs.insurance ?? 0) +
        maintenance +
        (costs.renovationFund ?? 0)
    const rentShare = ((costs.vacancyPct ?? 0) + (costs.managementPct ?? 0)) / 100
    return {
        incidental,
        maintenance,
        vacancy,
        management,
        total: fixed + vacancy + management,
        fixed,
        rentShare
    }
}
