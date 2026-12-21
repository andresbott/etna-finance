import type { PortfolioSimulatorParams } from '@/lib/api/ToolsData'
import { irrPct } from './irr'
import type { CashFlow } from './irr'

const DEFAULT_DURATION_YEARS = 20
const MAX_DURATION_YEARS = 50

// A new case starts from these values, and stored cases fall back to them
export function defaultPortfolioParams(): PortfolioSimulatorParams {
    return {
        initialContribution: 10000,
        monthlyContribution: 0,
        durationYears: DEFAULT_DURATION_YEARS,
        growthRatePct: 7,
        expenseRatioPct: 0,
        capitalGainTaxPct: 19,
        taxModel: 'exit'
    }
}

// Fills in what a stored case lacks. The page and the list of simulations both read stored cases
// through it, so a case shows the same return in both, saved or not.
export function normalizePortfolioParams(
    stored: Partial<PortfolioSimulatorParams>
): PortfolioSimulatorParams {
    const d = defaultPortfolioParams()
    return {
        initialContribution: stored.initialContribution ?? d.initialContribution,
        monthlyContribution: stored.monthlyContribution ?? d.monthlyContribution,
        durationYears: stored.durationYears ?? d.durationYears,
        growthRatePct: stored.growthRatePct ?? d.growthRatePct,
        expenseRatioPct: stored.expenseRatioPct ?? d.expenseRatioPct,
        capitalGainTaxPct: stored.capitalGainTaxPct ?? d.capitalGainTaxPct,
        taxModel: stored.taxModel ?? d.taxModel
    }
}

export interface PortfolioProjectionSeries {
    totalInvested: number[]
    netWorth: number[]
    totalGains: number[]
    taxImpact: number[]
}

export interface PortfolioProjection {
    years: number[]
    totalContributions: number
    finalValueBeforeTax: number
    finalValueAfterTax: number
    totalGain: number
    taxPaid: number
    series: PortfolioProjectionSeries
}

// The after-tax IRR, %, the saved ROI: the initial amount at the start, a contribution at the
// end of each month, and the value after tax at the end. Null when nothing is invested.
export function computePortfolioExpectedReturn(params: PortfolioSimulatorParams): number | null {
    const projection = computePortfolioProjection(params)
    const years = projection.years.length - 1
    const monthly = params.monthlyContribution ?? 0
    const flows: CashFlow[] = [{ t: 0, amount: -(params.initialContribution ?? 0) }]
    for (let month = 1; month <= years * 12; month++)
        flows.push({ t: month / 12, amount: -monthly })
    flows.push({ t: years, amount: projection.finalValueAfterTax })
    return irrPct(flows)
}

export function computePortfolioProjection(
    params: PortfolioSimulatorParams,
    durationYears?: number
): PortfolioProjection {
    const duration = Math.min(
        Math.max(1, durationYears ?? params.durationYears ?? DEFAULT_DURATION_YEARS),
        MAX_DURATION_YEARS
    )
    const initial = params.initialContribution ?? 0
    const monthly = params.monthlyContribution ?? 0
    const growthPct = params.growthRatePct ?? 0
    const expensePct = params.expenseRatioPct ?? 0
    const taxPct = params.capitalGainTaxPct ?? 0
    const taxModel = params.taxModel ?? 'exit'

    const effectiveReturn = growthPct - expensePct
    const taxRate = taxPct / 100

    if (initial === 0 && monthly === 0) {
        const zeros = Array(duration + 1).fill(0)
        return {
            years: Array.from({ length: duration + 1 }, (_, i) => i),
            totalContributions: 0,
            finalValueBeforeTax: 0,
            finalValueAfterTax: 0,
            totalGain: 0,
            taxPaid: 0,
            series: {
                totalInvested: zeros,
                netWorth: zeros,
                totalGains: zeros,
                taxImpact: zeros
            }
        }
    }

    const monthlyRate = Math.pow(1 + effectiveReturn / 100, 1 / 12) - 1

    const yearLabels: number[] = [0]
    const balances: number[] = [initial]
    const cumulativeTaxes: number[] = [0]
    const totalInvestedArr: number[] = [initial]

    let balance = initial
    let cumulativeTax = 0
    let totalInvested = initial

    for (let y = 1; y <= duration; y++) {
        const balanceStartOfYear = balance

        for (let m = 0; m < 12; m++) {
            balance = balance * (1 + monthlyRate) + monthly
            totalInvested += monthly
        }

        if (taxModel === 'annual') {
            const yearGain = balance - balanceStartOfYear - monthly * 12
            if (yearGain > 0) {
                const tax = yearGain * taxRate
                cumulativeTax += tax
                balance -= tax
            }
        }

        yearLabels.push(y)
        balances.push(balance)
        cumulativeTaxes.push(cumulativeTax)
        totalInvestedArr.push(totalInvested)
    }

    let finalValueBeforeTax = balance
    let finalValueAfterTax = balance
    if (taxModel === 'exit') {
        const totalGains = balance - totalInvested
        if (totalGains > 0) {
            const exitTax = totalGains * taxRate
            cumulativeTax = exitTax
            finalValueAfterTax = balance - exitTax
            balances[duration] = finalValueAfterTax
            cumulativeTaxes[duration] = exitTax
        }
    } else {
        finalValueBeforeTax = balance + cumulativeTax
        finalValueAfterTax = balance
    }

    const totalTaxPaid = cumulativeTax

    const netWorthSeries = balances
    const taxImpactSeries = cumulativeTaxes
    const totalGainsSeries = yearLabels.map(
        (_, i) => netWorthSeries[i] + cumulativeTaxes[i] - totalInvestedArr[i]
    )

    return {
        years: yearLabels,
        totalContributions: totalInvested,
        finalValueBeforeTax,
        finalValueAfterTax,
        totalGain: finalValueAfterTax + totalTaxPaid - totalInvested,
        taxPaid: totalTaxPaid,
        series: {
            totalInvested: totalInvestedArr,
            netWorth: netWorthSeries,
            totalGains: totalGainsSeries,
            taxImpact: taxImpactSeries
        }
    }
}
