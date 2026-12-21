import type { RealEstateSimulatorParams } from '@/lib/api/ToolsData'
import {
    calcMonthlyPayment,
    calcMortgageNeeded,
    calcMortgagePrincipal,
    calcRecurringCosts,
    calcTotalEquity,
    calcTotalInterest
} from './property'
import type { RecurringCosts } from './property'
import { irrPct } from './irr'
import type { CashFlow } from './irr'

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
    mortgages?: Array<
        Omit<RealEstateMortgage, 'splitPct'> & { splitPct?: number; principal?: number }
    >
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

// The year-1 cash flow before tax with every mortgage rate moved up by shift points
export interface RateStressScenario {
    shift: number
    // null without a mortgage
    averageInterestRate: number | null
    cashFlow: number
}

// Every value the simulator page shows. Returns are for year 1, on the cash put in (equity and
// purchase costs); the avg ones spread each amortizing mortgage's principal evenly over its term.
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
    // What a rental earns, or the rent a home you live in saves
    annualRent: number
    // Year-1 taxes, as in the projection
    taxableIncome: number
    incomeTax: number
    // Returns
    noi: number
    grossAnnualReturn: number
    capRate: number
    leveragedCashFlow: number
    afterTaxCashFlow: number
    // null when vacancy and management take the whole rent
    breakevenMonthlyRent: number | null
    // The NOI over the mortgage payments (null without payments), the cash flow before tax on the
    // cash put in, and the NOI on the price and the purchase costs
    debtServiceCoverageRatio: number | null
    cashOnCashReturn: number
    netYieldOnTotalCost: number
    // The interest-rate stress test, with every rate moving by the same points: the average rate,
    // weighted by principal (null without a mortgage); the average at which the cash flow before
    // tax is zero (null when no rate from 0% to 1000% leaves it there); and the cash flow with
    // every rate higher
    averageInterestRate: number | null
    breakevenInterestRate: number | null
    rateStress: RateStressScenario[]
    leveredYield: number
    avgLeveredYield: number
    totalLeveredYield: number
    // After the income tax, and with the appreciation net of the gains tax
    afterTaxTotalLeveredYield: number
    avgTotalLeveredYield: number
    // Cost of owning
    monthlyRentEquivalent: number
    monthlyLinearPrincipal: number
    // What owning costs a year on average until the sale: the mortgage payments, principal
    // included, and the recurring costs, before any rent
    averageHousingCost: number
    // Affordability: a bank's check at the mortgages' own rates (yearly)
    affordabilityInterest: number
    affordabilityAmortization: number
    affordabilityCost: number
    // The part of it the rent doesn't cover; all of it for a home you live in, whose rent is
    // saved, not received
    paidFromIncome: number
    affordabilityRatio: number
    pricePerSquareMeter: number | null
    // Swiss limits on the lending value, at the minimum down payment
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
        isRental: false,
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
        mortgages: [
            {
                name: '1st Mortgage',
                splitPct: 100,
                interestRate: 1.5,
                termYears: 25,
                amortize: true,
                amortizationType: 'annuity'
            }
        ],
        grossAnnualIncome: 96000,
        housingPriceIncreasePct: 2,
        rentIncreasePct: 1.5,
        costInflationPct: 1.5,
        // No taxes until the case gets its own rates
        incomeTaxPct: 0,
        gainsTaxPct: 0,
        imputedRentalValue: 0,
        // Held as long as the comparison chart's default, then sold with agent and notary fees
        holdingYears: 20,
        sellingCostPct: 3
    }
}

// Fills in what a stored case lacks and converts the legacy fields. Every screen that reads
// a stored case uses it, so they all see the same case. A new case is stored without mortgages
// and gets the default one; a case saved with none keeps none, and the page warns.
export function normalizeRealEstateParams(
    stored: StoredRealEstateParams
): CompleteRealEstateParams {
    const d = defaultRealEstateParams()
    // A new case is stored empty and starts as a home you live in. A saved case without the
    // Rented out switch was saved before it existed, when every case was a rental.
    const isNew = Object.keys(stored).length === 0
    return {
        purchasePrice: stored.purchasePrice ?? d.purchasePrice,
        marketValue: stored.marketValue ?? d.marketValue,
        squareMeters: stored.squareMeters ?? d.squareMeters,
        monthlyRent: stored.monthlyRent ?? d.monthlyRent,
        isRental: stored.isRental ?? (isNew ? d.isRental : true),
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
        additionalEquity: (stored.additionalEquity ?? []).map((e) => ({ ...e })),
        mortgages: stored.mortgages ? normalizeMortgages(stored.mortgages) : d.mortgages,
        grossAnnualIncome:
            stored.grossAnnualIncome ??
            (stored.grossMonthlyIncome ? stored.grossMonthlyIncome * 12 : d.grossAnnualIncome),
        housingPriceIncreasePct: stored.housingPriceIncreasePct ?? d.housingPriceIncreasePct,
        rentIncreasePct: stored.rentIncreasePct ?? d.rentIncreasePct,
        costInflationPct: stored.costInflationPct ?? d.costInflationPct,
        incomeTaxPct: stored.incomeTaxPct ?? d.incomeTaxPct,
        gainsTaxPct: stored.gainsTaxPct ?? d.gainsTaxPct,
        imputedRentalValue: stored.imputedRentalValue ?? d.imputedRentalValue,
        holdingYears: stored.holdingYears ?? d.holdingYears,
        sellingCostPct: stored.sellingCostPct ?? d.sellingCostPct
    }
}

type StoredMortgage = NonNullable<StoredRealEstateParams['mortgages']>[number]

function normalizeMortgages(stored: StoredMortgage[]): RealEstateMortgage[] {
    const legacy = stored.filter((m) => m.splitPct == null)
    return stored.map((m) => ({
        name: m.name,
        // The page hides the split of a single mortgage, so it always finances everything
        splitPct: stored.length === 1 ? 100 : (m.splitPct ?? legacySplitPct(legacy, m.principal)),
        interestRate: m.interestRate,
        // The type requires it, but a malformed case may lack it: 0, like a cleared Term field
        termYears: m.termYears ?? 0,
        amortize: m.amortize,
        amortizationType: m.amortizationType ?? 'annuity'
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

function deriveMortgagePrincipal(
    params: RealEstateSimulatorParams,
    m: { splitPct: number }
): number {
    return calcMortgagePrincipal(deriveTotalMortgageNeeded(params), m.splitPct)
}

// What a rental earns, or for a home you live in the rent you'd pay to live there, which owning
// saves. It counts as the home's rent everywhere but in what comes out of the owner's income.
function deriveAnnualRent(params: RealEstateSimulatorParams): number {
    return (params.monthlyRent ?? 0) * 12
}

// The rent that reaches the owner: a home you live in saves its rent but never receives it
function deriveRentReceived(params: RealEstateSimulatorParams): number {
    return params.isRental === false ? 0 : deriveAnnualRent(params)
}

// Maintenance is a share of what the property is worth now, the incidental reserve a share of
// the price paid, and vacancy and management a share of the rent. A home you live in has no
// tenant, so no vacancy or management.
function deriveRecurringCosts(params: RealEstateSimulatorParams): RecurringCosts {
    const costs =
        params.isRental === false ? { ...params, vacancyPct: 0, managementPct: 0 } : params
    return calcRecurringCosts(costs, {
        purchasePrice: params.purchasePrice ?? 0,
        maintenanceBase: params.marketValue ?? 0,
        annualRent: deriveAnnualRent(params)
    })
}

// One-time purchase costs are a share of the price paid, plus the mortgage deed
function deriveOneTimeCosts(params: RealEstateSimulatorParams) {
    const price = params.purchasePrice ?? 0
    const transferTax = (price * (params.transferTaxPct ?? 0)) / 100
    const notaryFee = (price * (params.notaryFeePct ?? 0)) / 100
    const landRegistry = (price * (params.landRegistryPct ?? 0)) / 100
    return {
        transferTax,
        notaryFee,
        landRegistry,
        total: transferTax + notaryFee + landRegistry + (params.mortgageDeedCost ?? 0)
    }
}

function deriveAnnualAppreciation(params: RealEstateSimulatorParams): number {
    return ((params.marketValue ?? 0) * (params.housingPriceIncreasePct ?? 0)) / 100
}

function deriveMaxTerm(params: RealEstateSimulatorParams): number {
    const mortgages = params.mortgages ?? []
    if (mortgages.length === 0) return 1
    const hasNonAmortizing = mortgages.some((m) => !m.amortize)
    const amortizing = mortgages.filter((m) => m.amortize)
    const baseTerm =
        amortizing.length > 0
            ? Math.max(...amortizing.map((m) => m.termYears ?? 0), 1)
            : Math.max(...mortgages.map((m) => m.termYears ?? 0), 1)
    return hasNonAmortizing ? baseTerm + 5 : baseTerm
}

// ── Main computation functions ───────────────────────────────────────

function computeAmortizationScheduleForYears(
    params: RealEstateSimulatorParams,
    minYears: number
): AmortizationYear[] {
    const maxTerm = Math.max(deriveMaxTerm(params), minYears)
    return computeAmortizationScheduleInternal(params, maxTerm)
}

export function computeAmortizationSchedule(params: RealEstateSimulatorParams): AmortizationYear[] {
    return computeAmortizationScheduleInternal(params, deriveMaxTerm(params))
}

function computeAmortizationScheduleInternal(
    params: RealEstateSimulatorParams,
    maxTerm: number
): AmortizationYear[] {
    const mortgages = params.mortgages ?? []
    const years: AmortizationYear[] = []

    const balances = mortgages.map((m) => deriveMortgagePrincipal(params, m))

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

            const monthlyPayment = calcMonthlyPayment(
                principal,
                m.interestRate,
                m.termYears,
                m.amortize
            )
            // A linear repayment takes the same part of the principal off each month
            const linearPrincipal = principal / (m.termYears * 12)

            for (let month = 0; month < 12; month++) {
                if (currentBal <= 0) break
                const interestThisMonth = currentBal * monthlyRate
                let principalThisMonth: number
                if (m.amortize) {
                    const due =
                        m.amortizationType === 'linear'
                            ? linearPrincipal
                            : monthlyPayment - interestThisMonth
                    principalThisMonth = Math.min(due, currentBal)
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

// ── Interest-rate stress test ────────────────────────────────────────

// The points every rate moves up by in the stress test
const RATE_STRESS_SHIFTS = [1, 2]
// How far up the rates move at most when looking for the break-even, in points
const MAX_RATE_SHIFT = 1000

function withRatesShifted(
    params: RealEstateSimulatorParams,
    shift: number
): RealEstateSimulatorParams {
    return {
        ...params,
        mortgages: (params.mortgages ?? []).map((m) => ({
            ...m,
            interestRate: (m.interestRate ?? 0) + shift
        }))
    }
}

// The year-1 cash flow before tax with every rate moved by shift points: the NOI minus a year of
// interest and principal at those rates
function shiftedCashFlow(params: RealEstateSimulatorParams, noi: number, shift: number): number {
    const [year1] = computeAmortizationScheduleInternal(withRatesShifted(params, shift), 1)
    return noi - year1.totalInterest - year1.totalPrincipal
}

// The move of every rate that leaves no cash flow, between the one that takes the lowest rate of a
// mortgage that borrows something to 0% and MAX_RATE_SHIFT points; null when the cash flow stays
// below or above 0 in between. The cash flow falls as the rates rise, so halving the range finds it.
// Only called when something is borrowed.
function breakevenRateShift(params: RealEstateSimulatorParams, noi: number): number | null {
    const borrowing = (params.mortgages ?? []).filter((m) => deriveMortgagePrincipal(params, m) > 0)
    let lo = -Math.min(...borrowing.map((m) => m.interestRate ?? 0))
    let hi = MAX_RATE_SHIFT
    if (shiftedCashFlow(params, noi, lo) < 0 || shiftedCashFlow(params, noi, hi) > 0) return null
    while (hi - lo > 1e-10) {
        const mid = (lo + hi) / 2
        if (shiftedCashFlow(params, noi, mid) >= 0) lo = mid
        else hi = mid
    }
    return (lo + hi) / 2
}

// Return on the cash put in for one year: cash flow after the mortgage, plus the principal paid
// off (equity built up), plus appreciation
function yearReturnPct(
    noi: number,
    year: AmortizationYear,
    appreciation: number,
    invested: number
): number {
    if (invested <= 0) return 0
    const leveragedCashFlow = noi - (year.totalInterest + year.totalPrincipal)
    return ((leveragedCashFlow + year.totalPrincipal + appreciation) / invested) * 100
}

// ── Projection ───────────────────────────────────────────────────────

export interface RealEstateProjectionYear {
    year: number
    rent: number
    recurringCosts: number
    noi: number
    interest: number
    principal: number
    // Before tax
    cashFlow: number
    // A rental is taxed on the rent net of the costs and the interest; a home you live in on its
    // imputed rental value net of them, or not at all without one, never on the rent it saves. A
    // loss lowers the tax on the other income.
    taxableIncome: number
    incomeTax: number
    afterTaxCashFlow: number
    // At the end of the year
    marketValue: number
    debt: number
    // What selling at the end of the year owes on the gain: the value minus the selling costs,
    // the price and the purchase costs
    gainsTax: number
    // What that sale leaves after the selling costs, the debt and the gains tax
    saleProceeds: number
    // What owning has made so far: the sale proceeds plus the after-tax cash flow to date
    netWorth: number
    // The net worth against the cash put in (equity and purchase costs), %
    growthPct: number
}

function grown(amount: number, pct: number | null | undefined, years: number): number {
    return amount * Math.pow(1 + (pct ?? 0) / 100, years)
}

// Year by year: the rent (and the imputed rental value) and the costs grow at their own rates,
// the value compounds, and the mortgages follow their schedule
export function computeRealEstateProjection(
    params: RealEstateSimulatorParams,
    years: number
): RealEstateProjectionYear[] {
    const schedule = computeAmortizationScheduleForYears(params, years)
    const costs = deriveRecurringCosts(params)
    const annualRent = deriveAnnualRent(params)
    const oneTimeCosts = deriveOneTimeCosts(params).total
    const invested = deriveTotalEquity(params) + oneTimeCosts
    const costBasis = (params.purchasePrice ?? 0) + oneTimeCosts
    const incomeTaxRate = (params.incomeTaxPct ?? 0) / 100
    const gainsTaxRate = (params.gainsTaxPct ?? 0) / 100
    const sellingCostRate = (params.sellingCostPct ?? 0) / 100
    let cumulativeCashFlow = 0

    return schedule.slice(0, years).map((yr, i) => {
        const rent = grown(annualRent, params.rentIncreasePct, i)
        // Vacancy and management are a share of the rent; the other costs grow with inflation
        const recurringCosts =
            grown(costs.fixed, params.costInflationPct, i) + costs.rentShare * rent
        const noi = rent - recurringCosts
        const cashFlow = noi - yr.totalInterest - yr.totalPrincipal
        let taxableIncome = noi - yr.totalInterest
        if (params.isRental === false) {
            const imputedRent = grown(params.imputedRentalValue ?? 0, params.rentIncreasePct, i)
            taxableIncome = imputedRent > 0 ? imputedRent - yr.totalInterest - recurringCosts : 0
        }
        const incomeTax = taxableIncome * incomeTaxRate
        const afterTaxCashFlow = cashFlow - incomeTax
        cumulativeCashFlow += afterTaxCashFlow
        const marketValue = grown(params.marketValue ?? 0, params.housingPriceIncreasePct, i + 1)
        // The selling costs come off the sale price before the gain is taxed
        const sellingCosts = marketValue * sellingCostRate
        const gainsTax = Math.max(0, marketValue - sellingCosts - costBasis) * gainsTaxRate
        const saleProceeds = marketValue - sellingCosts - yr.totalEnding - gainsTax
        const netWorth = saleProceeds + cumulativeCashFlow
        return {
            year: yr.year,
            rent,
            recurringCosts,
            noi,
            interest: yr.totalInterest,
            principal: yr.totalPrincipal,
            cashFlow,
            taxableIncome,
            incomeTax,
            afterTaxCashFlow,
            marketValue,
            debt: yr.totalEnding,
            gainsTax,
            saleProceeds,
            netWorth,
            growthPct: invested > 0 ? (netWorth / invested - 1) * 100 : 0
        }
    })
}

// ── Return over the holding period ───────────────────────────────────

export interface RealEstateReturn {
    // The years held before the sale
    years: number
    // The after-tax IRR, %: the cash put in at the start, each year's cash flow after tax, and the
    // sale at the end. It is the saved ROI. Null when the flows never earn back what was put in.
    // A home you live in counts the rent it saves, so its IRR is the return of buying instead of
    // renting.
    irr: number | null
    // The same with the value flat, to show how much of the return is appreciation
    irrWithoutAppreciation: number | null
    // Everything paid out per unit paid in, top-ups included; null when nothing was paid in
    equityMultiple: number | null
}

const MAX_HOLDING_YEARS = 50

// A cleared field counts as one year; the page takes 1 to 50
function holdingPeriod(params: RealEstateSimulatorParams): number {
    return Math.min(MAX_HOLDING_YEARS, Math.max(1, Math.round(params.holdingYears ?? 1)))
}

// The cash put in (equity and purchase costs) at the start, then each year's cash flow after
// tax, and in the last year what the sale leaves
function holdingCashFlows(params: RealEstateSimulatorParams, years: number): CashFlow[] {
    const projection = computeRealEstateProjection(params, years)
    const invested = deriveTotalEquity(params) + deriveOneTimeCosts(params).total
    const sale = projection[years - 1].saleProceeds
    return [
        { t: 0, amount: -invested },
        ...projection.map((y) => ({
            t: y.year,
            amount: y.afterTaxCashFlow + (y.year === years ? sale : 0)
        }))
    ]
}

// The return of buying the case, holding it for its holding period and then selling it
export function computeRealEstateReturn(params: RealEstateSimulatorParams): RealEstateReturn {
    const years = holdingPeriod(params)
    const flows = holdingCashFlows(params, years)
    const paidIn = flows.reduce((sum, f) => sum + Math.max(0, -f.amount), 0)
    const paidOut = flows.reduce((sum, f) => sum + Math.max(0, f.amount), 0)
    return {
        years,
        irr: irrPct(flows),
        irrWithoutAppreciation: irrPct(
            holdingCashFlows({ ...params, housingPriceIncreasePct: 0 }, years)
        ),
        equityMultiple: paidIn > 0 ? paidOut / paidIn : null
    }
}

export function computeRealEstateSnapshot(params: RealEstateSimulatorParams): RealEstateSnapshot {
    const price = params.purchasePrice ?? 0
    const marketValue = params.marketValue ?? 0
    const totalEquity = deriveTotalEquity(params)
    const totalMortgageNeeded = deriveTotalMortgageNeeded(params)
    const mortgages = params.mortgages ?? []
    const year1 = computeAmortizationSchedule(params)[0]

    const mortgageDetails = mortgages.map((m, i) => {
        // A cleared field counts as 0, and the details report the values the math used
        const interestRate = m.interestRate ?? 0
        const termYears = m.termYears ?? 0
        const principal = deriveMortgagePrincipal(params, m)
        // A linear repayment pays less each month as the interest falls: report what year 1 pays
        const { interestPaid, principalPaid } = year1.mortgages[i]
        const annualPayment =
            m.amortize && m.amortizationType === 'linear'
                ? interestPaid + principalPaid
                : calcMonthlyPayment(principal, interestRate, termYears, m.amortize) * 12
        const totalInterest = calcTotalInterest(
            principal,
            interestRate,
            termYears,
            m.amortize,
            m.amortizationType
        )
        return {
            ...m,
            interestRate,
            termYears,
            principal,
            monthlyPayment: annualPayment / 12,
            annualPayment,
            totalInterest,
            interestToPrincipalRatio: principal > 0 ? (totalInterest / principal) * 100 : 0
        }
    })
    const totalAnnualMortgagePayments = mortgageDetails.reduce((sum, m) => sum + m.annualPayment, 0)
    const totalMonthlyMortgagePayments = mortgageDetails.reduce(
        (sum, m) => sum + m.monthlyPayment,
        0
    )
    // Principal repaid per year if spread evenly over each amortizing mortgage's term
    const linearPrincipal = mortgageDetails.reduce(
        (sum, m) => sum + (m.amortize && m.termYears > 0 ? m.principal / m.termYears : 0),
        0
    )
    const annualInterestOnly = mortgageDetails.reduce(
        (sum, m) => sum + (m.principal * m.interestRate) / 100,
        0
    )

    const oneTimeCosts = deriveOneTimeCosts(params)
    const totalOneTimeCosts = oneTimeCosts.total
    const totalInvested = totalEquity + totalOneTimeCosts

    const costs = deriveRecurringCosts(params)
    const annualRent = deriveAnnualRent(params)
    const noi = annualRent - costs.total
    const leveragedCashFlow = noi - totalAnnualMortgagePayments
    // The projection until the sale; the taxes are its first year
    const held = computeRealEstateProjection(params, holdingPeriod(params))
    const projected = held[0]
    const appreciation = deriveAnnualAppreciation(params)
    // Each year pays what the mortgages ask that year, so a mortgage paid off before the sale stops
    // counting, and the costs grow at their own rates
    const averageHousingCost =
        held.reduce((sum, y) => sum + y.interest + y.principal + y.recurringCosts, 0) / held.length
    const monthlyIncome = (params.grossAnnualIncome ?? 0) / 12
    // Banks lend against the lower of purchase price and market value
    const lendingValue = Math.min(price, marketValue)
    const swiss = swissMortgageRules(params.isRental !== false)
    const swissFirstMortgage = (lendingValue * 2) / 3
    const swissMaxMortgage = (lendingValue * swiss.maxLtvPct) / 100
    const borrowed = mortgageDetails.reduce((sum, m) => sum + m.principal, 0)
    // Affordability charges what a bank's check does, but with the case's own rates and costs
    // instead of an imputed rate and upkeep: interest on the whole mortgage, the part above 2/3 of
    // the lending value amortized within the Swiss term, and the recurring costs
    const affordabilityAmortization =
        Math.max(0, borrowed - swissFirstMortgage) / swiss.amortizationYears
    const affordabilityCost = annualInterestOnly + affordabilityAmortization + costs.total
    // The rent pays first and only the rest comes out of the owner's income; for a home you live
    // in, that is all of it
    const paidFromIncome = Math.max(0, affordabilityCost - deriveRentReceived(params))
    const pctOfInvested = (amount: number) =>
        totalInvested > 0 ? (amount / totalInvested) * 100 : 0
    const pctOfMarketValue = (amount: number) =>
        marketValue > 0 ? (amount / marketValue) * 100 : 0
    const pctOfIncome = (yearly: number) =>
        monthlyIncome > 0 ? (yearly / 12 / monthlyIncome) * 100 : 0
    const totalPurchaseCost = price + totalOneTimeCosts
    const averageInterestRate =
        borrowed > 0
            ? mortgageDetails.reduce((sum, m) => sum + m.principal * m.interestRate, 0) / borrowed
            : null
    const breakevenShift = borrowed > 0 ? breakevenRateShift(params, noi) : null

    return {
        totalEquity,
        totalMortgageNeeded,
        financingGap: totalMortgageNeeded - borrowed,
        totalSplitPct: mortgages.reduce((sum, m) => sum + (m.splitPct ?? 0), 0),
        mortgageDetails,
        totalAnnualMortgagePayments,
        totalMonthlyMortgagePayments,
        loanToValuePct: lendingValue > 0 ? (totalMortgageNeeded / lendingValue) * 100 : 0,
        equityContributionPct: price > 0 ? (totalEquity / price) * 100 : 0,
        transferTaxCost: oneTimeCosts.transferTax,
        notaryFeeCost: oneTimeCosts.notaryFee,
        landRegistryCost: oneTimeCosts.landRegistry,
        totalOneTimeCosts,
        totalPurchaseCost,
        totalInvested,
        incidentalCost: costs.incidental,
        maintenanceCost: costs.maintenance,
        vacancyCost: costs.vacancy,
        managementCost: costs.management,
        totalRecurringCosts: costs.total,
        annualRent,
        taxableIncome: projected.taxableIncome,
        incomeTax: projected.incomeTax,
        afterTaxCashFlow: leveragedCashFlow - projected.incomeTax,
        noi,
        grossAnnualReturn: pctOfMarketValue(annualRent),
        capRate: pctOfMarketValue(noi),
        leveragedCashFlow,
        // The rent that leaves no cash flow. Vacancy and management are a share of that rent too,
        // so there is none when they take all of it. For a home you live in, owning then costs as
        // much as renting.
        breakevenMonthlyRent:
            costs.rentShare < 1
                ? (costs.fixed + totalAnnualMortgagePayments) / (12 * (1 - costs.rentShare))
                : null,
        debtServiceCoverageRatio:
            totalAnnualMortgagePayments > 0 ? noi / totalAnnualMortgagePayments : null,
        cashOnCashReturn: pctOfInvested(leveragedCashFlow),
        netYieldOnTotalCost: totalPurchaseCost > 0 ? (noi / totalPurchaseCost) * 100 : 0,
        averageInterestRate,
        breakevenInterestRate:
            averageInterestRate !== null && breakevenShift !== null
                ? averageInterestRate + breakevenShift
                : null,
        rateStress: RATE_STRESS_SHIFTS.map((shift) => ({
            shift,
            averageInterestRate: averageInterestRate === null ? null : averageInterestRate + shift,
            cashFlow: shiftedCashFlow(params, noi, shift)
        })),
        leveredYield: yearReturnPct(noi, year1, 0, totalInvested),
        avgLeveredYield: pctOfInvested(leveragedCashFlow + linearPrincipal),
        totalLeveredYield: yearReturnPct(noi, year1, appreciation, totalInvested),
        // A sale would owe the gains tax on the appreciation
        afterTaxTotalLeveredYield: pctOfInvested(
            noi -
                year1.totalInterest -
                projected.incomeTax +
                appreciation * (1 - (params.gainsTaxPct ?? 0) / 100)
        ),
        avgTotalLeveredYield: pctOfInvested(leveragedCashFlow + linearPrincipal + appreciation),
        // Interest and the recurring costs of living there (no vacancy or management): what
        // owning costs before any equity is built
        monthlyRentEquivalent: (annualInterestOnly + costs.fixed) / 12,
        monthlyLinearPrincipal: linearPrincipal / 12,
        averageHousingCost,
        affordabilityInterest: annualInterestOnly,
        affordabilityAmortization,
        affordabilityCost,
        paidFromIncome,
        affordabilityRatio: pctOfIncome(paidFromIncome),
        pricePerSquareMeter: (params.squareMeters ?? 0) > 0 ? price / params.squareMeters : null,
        swissFirstMortgage,
        swissSecondMortgage: Math.max(0, swissMaxMortgage - swissFirstMortgage),
        // What is paid above the market value comes on top of the minimum equity
        swissMinEquity: price - swissMaxMortgage
    }
}
