import type { RealEstateSimulatorParams } from '@/lib/api/ToolsData'
import {
    calcMonthlyPayment,
    calcMortgageNeeded,
    calcMortgagePrincipal,
    calcRecurringCosts,
    calcTotalEquity,
    calcTotalInterest,
} from './property'
import type { RecurringCosts } from './property'

// ── Types ────────────────────────────────────────────────────────────

export interface AmortizationYearMortgage {
    name: string
    beginningBalance: number
    interestPaid: number
    principalPaid: number
    endingBalance: number
}

export interface AmortizationYear {
    year: number
    mortgages: AmortizationYearMortgage[]
    totalBeginning: number
    totalInterest: number
    totalPrincipal: number
    totalEnding: number
}

export type RealEstateMortgage = RealEstateSimulatorParams['mortgages'][number]

// A case as stored. Older cases lack the newer fields. Legacy cases keep each mortgage's
// principal instead of its split, and a monthly instead of an annual income.
export type StoredRealEstateParams = Partial<Omit<RealEstateSimulatorParams, 'mortgages'>> & {
    mortgages?: Array<Omit<RealEstateMortgage, 'splitPct'> & { splitPct?: number; principal?: number }>
    grossMonthlyIncome?: number
}

export type CompleteRealEstateParams = Required<RealEstateSimulatorParams>

export interface RealEstateMortgageDetail extends RealEstateMortgage {
    principal: number
    monthlyPayment: number
    annualPayment: number
    totalInterest: number
    interestToPrincipalRatio: number
}

// Every value the simulator page shows. Returns are for year 1; the avg ones spread each
// amortizing mortgage's principal evenly over its term.
export interface RealEstateSnapshot {
    // Financing
    totalEquity: number
    totalMortgageNeeded: number
    // What the mortgages leave unfinanced (negative when they borrow more than needed)
    financingGap: number
    totalSplitPct: number
    mortgageDetails: RealEstateMortgageDetail[]
    totalAnnualMortgagePayments: number
    totalMonthlyMortgagePayments: number
    loanToValuePct: number
    equityContributionPct: number
    // One-time purchase costs
    transferTaxCost: number
    notaryFeeCost: number
    landRegistryCost: number
    totalOneTimeCosts: number
    totalPurchaseCost: number
    totalInvested: number
    // Recurring costs and rent
    incidentalCost: number
    maintenanceCost: number
    vacancyCost: number
    managementCost: number
    totalRecurringCosts: number
    annualRent: number
    simplifiedTaxableIncome: number
    // Returns
    noi: number
    grossAnnualReturn: number
    capRate: number
    leveragedCashFlow: number
    // null when vacancy and management take the whole rent
    breakevenMonthlyRent: number | null
    leveredYield: number
    avgLeveredYield: number
    totalLeveredYield: number
    avgTotalLeveredYield: number
    // Cost of owning
    monthlyRentEquivalent: number
    monthlyLinearPrincipal: number
    totalMonthlyHousingCost: number
    // The part of the housing cost the rent doesn't cover
    monthlyPaidFromIncome: number
    affordabilityRatio: number
    pricePerSquareMeter: number | null
    // Swiss limits at the minimum down payment
    swissFirstMortgage: number
    swissSecondMortgage: number
    swissMinEquity: number
}

// ── Swiss mortgage rules ─────────────────────────────────────────────

export interface SwissMortgageRules {
    maxLtvPct: number
    minEquityPct: number
    amortizationYears: number
}

// Typical Swiss bank limits: up to maxLtvPct of the lending value, with the part above 2/3
// amortized within amortizationYears. The rental limits were SBA rules in 2020–2024; since
// 2025 the SBA minimum is the same for all properties, but banks stay stricter for rentals.
export function swissMortgageRules(isRental: boolean): SwissMortgageRules {
    return isRental
        ? { maxLtvPct: 75, minEquityPct: 25, amortizationYears: 10 }
        : { maxLtvPct: 80, minEquityPct: 20, amortizationYears: 15 }
}

// ── Defaults and stored cases ────────────────────────────────────────

// A new case starts from these values, and stored cases fall back to them
export function defaultRealEstateParams(): CompleteRealEstateParams {
    return {
        purchasePrice: 1000000,
        marketValue: 1000000,
        squareMeters: 80,
        monthlyRent: 1500,
        isRental: true,
        propertyTax: 1000,
        insurance: 500,
        maintenancePct: 0.7,
        otherCosts: 0,
        useSimpleCosts: true,
        vacancyPct: 3,
        managementPct: 5,
        renovationFund: 2500,
        incidentalPct: 1,
        transferTaxPct: 3,
        notaryFeePct: 0.2,
        landRegistryPct: 0.1,
        mortgageDeedCost: 1500,
        cashEquity: 100000,
        additionalEquity: [],
        mortgages: [{ name: '1st Mortgage', splitPct: 100, interestRate: 1.5, termYears: 25, amortize: true }],
        grossAnnualIncome: 96000,
        housingPriceIncreasePct: 2,
    }
}

// Fills in what a stored case lacks and converts the legacy fields. Every screen that reads
// a stored case uses it, so they all see the same case. A new case is stored without mortgages
// and gets the default one; a case saved with none keeps none, and the page warns.
export function normalizeRealEstateParams(stored: StoredRealEstateParams): CompleteRealEstateParams {
    const d = defaultRealEstateParams()
    return {
        purchasePrice: stored.purchasePrice ?? d.purchasePrice,
        marketValue: stored.marketValue ?? d.marketValue,
        squareMeters: stored.squareMeters ?? d.squareMeters,
        monthlyRent: stored.monthlyRent ?? d.monthlyRent,
        isRental: stored.isRental ?? d.isRental,
        propertyTax: stored.propertyTax ?? d.propertyTax,
        insurance: stored.insurance ?? d.insurance,
        maintenancePct: stored.maintenancePct ?? d.maintenancePct,
        otherCosts: stored.otherCosts ?? d.otherCosts,
        useSimpleCosts: stored.useSimpleCosts ?? d.useSimpleCosts,
        vacancyPct: stored.vacancyPct ?? d.vacancyPct,
        managementPct: stored.managementPct ?? d.managementPct,
        renovationFund: stored.renovationFund ?? d.renovationFund,
        incidentalPct: stored.incidentalPct ?? d.incidentalPct,
        transferTaxPct: stored.transferTaxPct ?? d.transferTaxPct,
        notaryFeePct: stored.notaryFeePct ?? d.notaryFeePct,
        landRegistryPct: stored.landRegistryPct ?? d.landRegistryPct,
        mortgageDeedCost: stored.mortgageDeedCost ?? d.mortgageDeedCost,
        cashEquity: stored.cashEquity ?? d.cashEquity,
        additionalEquity: (stored.additionalEquity ?? []).map(e => ({ ...e })),
        mortgages: stored.mortgages ? normalizeMortgages(stored.mortgages) : d.mortgages,
        grossAnnualIncome: stored.grossAnnualIncome
            ?? (stored.grossMonthlyIncome ? stored.grossMonthlyIncome * 12 : d.grossAnnualIncome),
        housingPriceIncreasePct: stored.housingPriceIncreasePct ?? d.housingPriceIncreasePct,
    }
}

type StoredMortgage = NonNullable<StoredRealEstateParams['mortgages']>[number]

function normalizeMortgages(stored: StoredMortgage[]): RealEstateMortgage[] {
    const legacy = stored.filter(m => m.splitPct == null)
    return stored.map(m => ({
        name: m.name,
        // The page hides the split of a single mortgage, so it always finances everything
        splitPct: stored.length === 1 ? 100 : m.splitPct ?? legacySplitPct(legacy, m.principal),
        interestRate: m.interestRate,
        // The type requires it, but a malformed case may lack it: 0, like a cleared Term field
        termYears: m.termYears ?? 0,
        amortize: m.amortize,
    }))
}

// A legacy mortgage stored its principal: the legacy mortgages keep the ratio between their
// principals and add up to 100%, so they finance the price minus all the equity
function legacySplitPct(legacy: StoredMortgage[], principal: number | undefined): number {
    const total = legacy.reduce((sum, m) => sum + (m.principal ?? 0), 0)
    return total > 0 ? ((principal ?? 0) / total) * 100 : 100 / legacy.length
}

// ── Derived intermediates from params ────────────────────────────────
// The page passes its live inputs, which are null while a field is being cleared, so missing
// amounts count as 0 here. Defaults are normalizeRealEstateParams' job.

function deriveTotalEquity(params: RealEstateSimulatorParams): number {
    return calcTotalEquity(params.cashEquity, params.additionalEquity)
}

function deriveTotalMortgageNeeded(params: RealEstateSimulatorParams): number {
    return calcMortgageNeeded(params.purchasePrice, deriveTotalEquity(params))
}

function deriveMortgagePrincipal(params: RealEstateSimulatorParams, m: { splitPct: number }): number {
    return calcMortgagePrincipal(deriveTotalMortgageNeeded(params), m.splitPct)
}

function deriveAnnualRent(params: RealEstateSimulatorParams): number {
    // A home the owner lives in earns no rent
    if (params.isRental === false) return 0
    return (params.monthlyRent ?? 0) * 12
}

// Maintenance is a share of what the property is worth now, the incidental reserve a share of
// the price paid, and vacancy and management a share of the rent
function deriveRecurringCosts(params: RealEstateSimulatorParams): RecurringCosts {
    return calcRecurringCosts(params, {
        purchasePrice: params.purchasePrice ?? 0,
        maintenanceBase: params.marketValue ?? 0,
        annualRent: deriveAnnualRent(params),
    })
}

function deriveAnnualAppreciation(params: RealEstateSimulatorParams): number {
    return (params.marketValue ?? 0) * (params.housingPriceIncreasePct ?? 0) / 100
}

function deriveMaxTerm(params: RealEstateSimulatorParams): number {
    const mortgages = params.mortgages ?? []
    if (mortgages.length === 0) return 1
    const hasNonAmortizing = mortgages.some(m => !m.amortize)
    const amortizing = mortgages.filter(m => m.amortize)
    const baseTerm = amortizing.length > 0
        ? Math.max(...amortizing.map(m => m.termYears ?? 0), 1)
        : Math.max(...mortgages.map(m => m.termYears ?? 0), 1)
    return hasNonAmortizing ? baseTerm + 5 : baseTerm
}

// ── Main computation functions ───────────────────────────────────────

function computeAmortizationScheduleForYears(params: RealEstateSimulatorParams, minYears: number): AmortizationYear[] {
    const maxTerm = Math.max(deriveMaxTerm(params), minYears)
    return computeAmortizationScheduleInternal(params, maxTerm)
}

export function computeAmortizationSchedule(params: RealEstateSimulatorParams): AmortizationYear[] {
    return computeAmortizationScheduleInternal(params, deriveMaxTerm(params))
}

function computeAmortizationScheduleInternal(params: RealEstateSimulatorParams, maxTerm: number): AmortizationYear[] {
    const mortgages = params.mortgages ?? []
    const years: AmortizationYear[] = []

    const balances = mortgages.map(m => deriveMortgagePrincipal(params, m))

    for (let y = 1; y <= maxTerm; y++) {
        const yearData = mortgages.map((m, i) => {
            const principal = deriveMortgagePrincipal(params, m)
            const bal = balances[i]
            if (bal <= 0 || (m.amortize && y > m.termYears)) {
                return {
                    name: m.name,
                    beginningBalance: Math.max(0, bal),
                    interestPaid: 0,
                    principalPaid: 0,
                    endingBalance: Math.max(0, bal)
                }
            }

            const monthlyRate = m.interestRate / 100 / 12
            let yearInterest = 0
            let yearPrincipal = 0
            let currentBal = bal

            const monthlyPayment = calcMonthlyPayment(principal, m.interestRate, m.termYears, m.amortize)

            for (let month = 0; month < 12; month++) {
                if (currentBal <= 0) break
                const interestThisMonth = currentBal * monthlyRate
                let principalThisMonth: number
                if (m.amortize) {
                    principalThisMonth = Math.min(monthlyPayment - interestThisMonth, currentBal)
                } else {
                    principalThisMonth = 0
                }
                yearInterest += interestThisMonth
                yearPrincipal += principalThisMonth
                currentBal -= principalThisMonth
            }

            balances[i] = currentBal

            return {
                name: m.name,
                beginningBalance: bal,
                interestPaid: yearInterest,
                principalPaid: yearPrincipal,
                endingBalance: currentBal
            }
        })

        years.push({
            year: y,
            mortgages: yearData,
            totalBeginning: yearData.reduce((s, m) => s + m.beginningBalance, 0),
            totalInterest: yearData.reduce((s, m) => s + m.interestPaid, 0),
            totalPrincipal: yearData.reduce((s, m) => s + m.principalPaid, 0),
            totalEnding: yearData.reduce((s, m) => s + m.endingBalance, 0)
        })
    }

    return years
}

// Return on equity for one year: cash flow after the mortgage, plus the principal paid off
// (equity built up), plus appreciation. The page shows year 1; the comparison chart every year.
function yearReturnPct(noi: number, year: AmortizationYear, appreciation: number, totalEquity: number): number {
    if (totalEquity <= 0) return 0
    const leveragedCashFlow = noi - (year.totalInterest + year.totalPrincipal)
    return ((leveragedCashFlow + year.totalPrincipal + appreciation) / totalEquity) * 100
}

export function computeRealEstateAnnualYield(params: RealEstateSimulatorParams, years: number): number[] {
    const schedule = computeAmortizationScheduleForYears(params, years)
    const totalEquity = deriveTotalEquity(params)
    const noi = deriveAnnualRent(params) - deriveRecurringCosts(params).total
    const appreciation = deriveAnnualAppreciation(params)
    return schedule.slice(0, years).map(yr => yearReturnPct(noi, yr, appreciation, totalEquity))
}

export function computeRealEstateSnapshot(params: RealEstateSimulatorParams): RealEstateSnapshot {
    const price = params.purchasePrice ?? 0
    const marketValue = params.marketValue ?? 0
    const totalEquity = deriveTotalEquity(params)
    const totalMortgageNeeded = deriveTotalMortgageNeeded(params)
    const mortgages = params.mortgages ?? []

    const mortgageDetails = mortgages.map(m => {
        // A cleared field counts as 0, and the details report the values the math used
        const interestRate = m.interestRate ?? 0
        const termYears = m.termYears ?? 0
        const principal = deriveMortgagePrincipal(params, m)
        const monthlyPayment = calcMonthlyPayment(principal, interestRate, termYears, m.amortize)
        const totalInterest = calcTotalInterest(principal, interestRate, termYears, m.amortize)
        return {
            ...m,
            interestRate,
            termYears,
            principal,
            monthlyPayment,
            annualPayment: monthlyPayment * 12,
            totalInterest,
            interestToPrincipalRatio: principal > 0 ? (totalInterest / principal) * 100 : 0,
        }
    })
    const totalAnnualMortgagePayments = mortgageDetails.reduce((sum, m) => sum + m.annualPayment, 0)
    const totalMonthlyMortgagePayments = mortgageDetails.reduce((sum, m) => sum + m.monthlyPayment, 0)
    // Principal repaid per year if spread evenly over each amortizing mortgage's term
    const linearPrincipal = mortgageDetails.reduce(
        (sum, m) => sum + (m.amortize && m.termYears > 0 ? m.principal / m.termYears : 0), 0)
    const annualInterestOnly = mortgageDetails.reduce((sum, m) => sum + m.principal * m.interestRate / 100, 0)

    // One-time purchase costs are a share of the price paid
    const transferTaxCost = price * (params.transferTaxPct ?? 0) / 100
    const notaryFeeCost = price * (params.notaryFeePct ?? 0) / 100
    const landRegistryCost = price * (params.landRegistryPct ?? 0) / 100
    const totalOneTimeCosts = transferTaxCost + notaryFeeCost + landRegistryCost + (params.mortgageDeedCost ?? 0)

    const costs = deriveRecurringCosts(params)
    const annualRent = deriveAnnualRent(params)
    const noi = annualRent - costs.total
    const leveragedCashFlow = noi - totalAnnualMortgagePayments
    // Vacancy and management take this share of any rent charged; a home the owner lives in has neither
    const rentShare = params.isRental === false ? 0 : costs.rentShare
    const appreciation = deriveAnnualAppreciation(params)
    const year1 = computeAmortizationSchedule(params)[0]
    const totalMonthlyHousingCost = totalMonthlyMortgagePayments + costs.total / 12
    // What the rent doesn't cover comes out of the owner's income; without rent, that is the whole housing cost
    const monthlyPaidFromIncome = Math.max(0, -leveragedCashFlow) / 12
    const monthlyIncome = (params.grossAnnualIncome ?? 0) / 12
    // Banks lend against the lower of purchase price and market value
    const lendingValue = Math.min(price, marketValue)
    const swiss = swissMortgageRules(params.isRental !== false)
    const swissFirstMortgage = price * 2 / 3
    const pctOfEquity = (amount: number) => totalEquity > 0 ? (amount / totalEquity) * 100 : 0
    const pctOfMarketValue = (amount: number) => marketValue > 0 ? (amount / marketValue) * 100 : 0

    return {
        totalEquity,
        totalMortgageNeeded,
        financingGap: totalMortgageNeeded - mortgageDetails.reduce((sum, m) => sum + m.principal, 0),
        totalSplitPct: mortgages.reduce((sum, m) => sum + (m.splitPct ?? 0), 0),
        mortgageDetails,
        totalAnnualMortgagePayments,
        totalMonthlyMortgagePayments,
        loanToValuePct: lendingValue > 0 ? (totalMortgageNeeded / lendingValue) * 100 : 0,
        equityContributionPct: price > 0 ? (totalEquity / price) * 100 : 0,
        transferTaxCost,
        notaryFeeCost,
        landRegistryCost,
        totalOneTimeCosts,
        totalPurchaseCost: price + totalOneTimeCosts,
        totalInvested: totalEquity + totalOneTimeCosts,
        incidentalCost: costs.incidental,
        maintenanceCost: costs.maintenance,
        vacancyCost: costs.vacancy,
        managementCost: costs.management,
        totalRecurringCosts: costs.total,
        annualRent,
        // Rough estimate: 20% of the gross rent is taxable after deductions
        simplifiedTaxableIncome: annualRent * 0.2,
        noi,
        grossAnnualReturn: pctOfMarketValue(annualRent),
        capRate: pctOfMarketValue(noi),
        leveragedCashFlow,
        // The rent that leaves no cash flow. Vacancy and management are a share of that rent too,
        // so there is none when they take all of it.
        breakevenMonthlyRent: rentShare < 1
            ? (costs.fixed + totalAnnualMortgagePayments) / (12 * (1 - rentShare))
            : null,
        leveredYield: yearReturnPct(noi, year1, 0, totalEquity),
        avgLeveredYield: pctOfEquity(leveragedCashFlow + linearPrincipal),
        totalLeveredYield: yearReturnPct(noi, year1, appreciation, totalEquity),
        avgTotalLeveredYield: pctOfEquity(leveragedCashFlow + linearPrincipal + appreciation),
        // Interest plus the recurring costs of living there (no vacancy or management): what
        // owning costs before any equity is built
        monthlyRentEquivalent: (annualInterestOnly + costs.fixed) / 12,
        monthlyLinearPrincipal: linearPrincipal / 12,
        totalMonthlyHousingCost,
        monthlyPaidFromIncome,
        affordabilityRatio: monthlyIncome > 0 ? (monthlyPaidFromIncome / monthlyIncome) * 100 : 0,
        pricePerSquareMeter: (params.squareMeters ?? 0) > 0 ? price / params.squareMeters : null,
        swissFirstMortgage,
        swissSecondMortgage: Math.max(0, price * swiss.maxLtvPct / 100 - swissFirstMortgage),
        swissMinEquity: price * swiss.minEquityPct / 100,
    }
}
