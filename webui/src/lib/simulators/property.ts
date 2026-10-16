// Math shared by the real-estate and buy-vs-rent simulators: mortgage payments, equity,
// principals and the yearly costs of owning. A page field is null while the user clears it,
// so missing amounts count as 0 here.

export function calcMonthlyPayment(
    principal: number,
    annualRate: number,
    termYears: number,
    amortize: boolean
): number {
    if (principal <= 0 || annualRate < 0 || termYears <= 0) return 0
    if (!amortize) {
        return principal * (annualRate / 100) / 12
    }
    const monthlyRate = annualRate / 100 / 12
    if (monthlyRate === 0) {
        return principal / (termYears * 12)
    }
    const months = termYears * 12
    const factor = Math.pow(1 + monthlyRate, months)
    return principal * (monthlyRate * factor) / (factor - 1)
}

export function calcTotalInterest(
    principal: number,
    annualRate: number,
    termYears: number,
    amortize: boolean
): number {
    const monthly = calcMonthlyPayment(principal, annualRate, termYears, amortize)
    if (amortize) {
        return monthly * termYears * 12 - principal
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

export function calcMortgageNeeded(purchasePrice: number | null | undefined, totalEquity: number): number {
    return Math.max(0, (purchasePrice ?? 0) - totalEquity)
}

export function calcMortgagePrincipal(mortgageNeeded: number, splitPct: number | null | undefined): number {
    return mortgageNeeded * (splitPct ?? 0) / 100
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
}

// Simple mode counts an incidental reserve on the price plus other costs. Detailed mode counts
// tax, insurance, maintenance, the renovation fund, and vacancy and management on the rent.
export function calcRecurringCosts(costs: RecurringCostInputs, bases: RecurringCostBases): RecurringCosts {
    const incidental = bases.purchasePrice * (costs.incidentalPct ?? 0) / 100
    const maintenance = bases.maintenanceBase * (costs.maintenancePct ?? 0) / 100
    const vacancy = bases.annualRent * (costs.vacancyPct ?? 0) / 100
    const management = bases.annualRent * (costs.managementPct ?? 0) / 100
    const total = (costs.useSimpleCosts ?? true)
        ? incidental + (costs.otherCosts ?? 0)
        : (costs.propertyTax ?? 0) + (costs.insurance ?? 0) + maintenance
            + (costs.renovationFund ?? 0) + vacancy + management
    return { incidental, maintenance, vacancy, management, total }
}
