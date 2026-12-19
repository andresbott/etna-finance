import type { BuyVsRentSimulatorParams } from '@/lib/api/ToolsData'
import {
    calcMonthlyPayment,
    calcMortgageNeeded,
    calcMortgagePrincipal,
    calcRecurringCosts,
    calcTotalEquity
} from './property'

// ── Types ────────────────────────────────────────────────────────────

export interface BuyVsRentProjection {
    yearLabels: number[]
    buyNetWorth: number[]
    rentNetWorth: number[]
}

// What buying costs today. The page shows it and the projection starts from it.
export interface BuyVsRentSummary {
    totalEquity: number
    totalMortgageNeeded: number
    // What the mortgages leave unfinanced (negative when they borrow more than needed)
    financingGap: number
    totalSplitPct: number
    mortgages: Array<{ principal: number; monthlyPayment: number }>
    incidentalCost: number
    maintenanceCost: number
    vacancyCost: number
    managementCost: number
    totalRecurringCosts: number
    totalMonthlyMortgagePayments: number
    totalMonthlyBuyCost: number
    monthlyCostDifference: number
}

// ── Main computation ─────────────────────────────────────────────────

export function computeBuyVsRentSummary(params: BuyVsRentSimulatorParams): BuyVsRentSummary {
    const purchasePrice = params.purchasePrice ?? 0
    const currentRent = params.currentMonthlyRent ?? 0
    const totalEquity = calcTotalEquity(params.cashEquity, params.additionalEquity)
    const totalMortgageNeeded = calcMortgageNeeded(purchasePrice, totalEquity)
    const mortgageInputs = params.mortgages ?? []
    const mortgages = mortgageInputs.map((m) => {
        const principal = calcMortgagePrincipal(totalMortgageNeeded, m.splitPct)
        return {
            principal,
            monthlyPayment: calcMonthlyPayment(principal, m.interestRate, m.termYears, m.amortize)
        }
    })
    // Maintenance is a share of the price, vacancy and management a share of the rent paid today
    const costs = calcRecurringCosts(params, {
        purchasePrice,
        maintenanceBase: purchasePrice,
        annualRent: currentRent * 12
    })
    const totalMonthlyMortgagePayments = mortgages.reduce((sum, m) => sum + m.monthlyPayment, 0)
    const totalMonthlyBuyCost = totalMonthlyMortgagePayments + costs.total / 12
    return {
        totalEquity,
        totalMortgageNeeded,
        financingGap: totalMortgageNeeded - mortgages.reduce((sum, m) => sum + m.principal, 0),
        totalSplitPct: mortgageInputs.reduce((sum, m) => sum + (m.splitPct ?? 0), 0),
        mortgages,
        incidentalCost: costs.incidental,
        maintenanceCost: costs.maintenance,
        vacancyCost: costs.vacancy,
        managementCost: costs.management,
        totalRecurringCosts: costs.total,
        totalMonthlyMortgagePayments,
        totalMonthlyBuyCost,
        monthlyCostDifference: totalMonthlyBuyCost - currentRent
    }
}

export function computeBuyVsRentProjection(params: BuyVsRentSimulatorParams): BuyVsRentProjection {
    const years = 20
    const summary = computeBuyVsRentSummary(params)
    const purchasePrice = params.purchasePrice ?? 0
    const totalEquity = summary.totalEquity
    const appreciation = (params.housingPriceIncreasePct ?? 0) / 100
    const currentRent = params.currentMonthlyRent ?? 0
    const rentIncrease = (params.rentIncreasePct ?? 0) / 100
    const etfReturn = (params.etfReturnPct ?? 0) / 100
    const annualRecurringCosts = summary.totalRecurringCosts

    // Mortgage details
    const mortgageInfos = (params.mortgages ?? []).map((m, i) => ({
        principal: summary.mortgages[i].principal,
        monthly: summary.mortgages[i].monthlyPayment,
        rate: m.interestRate / 100 / 12,
        amortize: m.amortize,
        termYears: m.termYears
    }))

    const yearLabels: number[] = [0]
    const buyNetWorth: number[] = [totalEquity]
    const rentNetWorth: number[] = [totalEquity]

    // Track mortgage balances for buy scenario
    const balances = mortgageInfos.map((m) => m.principal)

    // Track ETF balance for rent scenario
    const monthlyEtfRate = Math.pow(1 + etfReturn, 1 / 12) - 1
    let etfBalance = totalEquity

    for (let y = 1; y <= years; y++) {
        // ── BUY SCENARIO (year y) ──
        // Amortization: compute interest/principal for each mortgage this year
        let yearMortgagePayment = 0
        for (let mi = 0; mi < mortgageInfos.length; mi++) {
            const m = mortgageInfos[mi]
            if (balances[mi] <= 0 || (m.amortize && y > m.termYears)) continue
            for (let month = 0; month < 12; month++) {
                if (balances[mi] <= 0) break
                const interest = balances[mi] * m.rate
                let principalPayment = 0
                if (m.amortize) {
                    principalPayment = Math.min(m.monthly - interest, balances[mi])
                }
                yearMortgagePayment += m.monthly
                balances[mi] -= principalPayment
            }
        }

        const propertyValue = purchasePrice * Math.pow(1 + appreciation, y)
        const remainingMortgage = balances.reduce((s, b) => s + Math.max(0, b), 0)
        const propertyEquity = propertyValue - remainingMortgage

        // Cumulative cash flow for buy: rent income is 0 (owner-occupied), costs go out
        // We track net worth = property equity + cumulative cash savings
        // But for buy, the "cost" each year is mortgage + recurring, and the "benefit" is not paying rent
        // So buy cash flow = -(mortgage + recurring) + saved rent (which is 0 for owner-occupied, but we account for it differently)

        // ── RENT SCENARIO (year y) ──
        // Monthly: pay rent, invest the rest
        const monthlyBuyCost = yearMortgagePayment / 12 + annualRecurringCosts / 12
        const yearRent = currentRent * 12 * Math.pow(1 + rentIncrease, y - 1)
        const monthlyRentThisYear = yearRent / 12

        for (let month = 0; month < 12; month++) {
            // Rent scenario: pay rent, invest savings (difference between buy cost and rent)
            const monthlySavings = monthlyBuyCost - monthlyRentThisYear
            etfBalance = (etfBalance + monthlySavings) * (1 + monthlyEtfRate)
        }

        yearLabels.push(y)

        // Buy net worth: property equity (no cumulative cash flow tracking needed since
        // both scenarios spend money — we compare final wealth positions)
        buyNetWorth.push(propertyEquity)

        // Rent net worth: ETF balance
        rentNetWorth.push(etfBalance)
    }

    return { yearLabels, buyNetWorth, rentNetWorth }
}
