import { apiClient } from '@/lib/api/client'

export interface CaseStudy<T = Record<string, unknown>> {
    id: number
    toolType: string
    name: string
    description: string
    expectedAnnualReturn: number
    params: T
    attachmentId?: number
    createdAt: string
    updatedAt: string
}

export interface PortfolioSimulatorParams {
    initialContribution: number
    monthlyContribution: number
    durationYears: number
    growthRatePct: number
    expenseRatioPct: number
    capitalGainTaxPct: number
    taxModel: 'exit' | 'annual'
    // Deprecated — ignored if present in saved data
    inflationPct?: number
}

export interface PensionBucket {
    name: string
    value: number
    returnPct: number
}

export interface PensionSimulatorParams {
    ageToday: number
    stopAge: number
    buckets: PensionBucket[]
    monthlySavings: number // nominal, fixed, paid until stopAge
    ahvAverageIncome: number // today's CHF per year
    ahvYearsSoFar: number
    bvgSavings: number
    bvgYearlyContribution: number // employee + employer, until stopAge
    bvgInterestPct: number
    bvgConversionRatePct: number
    targetAge: number
    bufferAmount: number // today's CHF
    inflationPct: number
}

export interface MortgageSimulatorParams {
    // annuity: the same payment each month; linear: the same principal each month; simple: the
    // interest on the full loan until the end
    method: 'annuity' | 'linear' | 'simple'
    loanAmount: number
    interestRatePct: number // the rate of the contract
    termYears: number
    startDate: string // YYYY-MM-DD, the day the loan is paid out; the first payment is a month later
    // fixed: the same premium each month; percent: a yearly % of what is still owed
    lifeInsurance: 'none' | 'fixed' | 'percent'
    lifeInsuranceMonthly: number // used by fixed
    lifeInsurancePct: number // used by percent
}

export interface RealEstateSimulatorParams {
    purchasePrice: number
    marketValue: number
    squareMeters: number
    monthlyRent: number
    // false when the owner lives in it, and monthlyRent is the rent it saves; older cases lack it
    // and are rentals
    isRental?: boolean
    propertyTax: number
    insurance: number
    maintenancePct?: number
    otherCosts: number
    useSimpleCosts?: boolean
    vacancyPct?: number
    managementPct?: number
    renovationFund?: number
    incidentalPct?: number
    transferTaxPct?: number
    notaryFeePct?: number
    landRegistryPct?: number
    mortgageDeedCost?: number
    cashEquity: number
    additionalEquity: Array<{ name: string; amount: number }>
    mortgages: Array<{
        name: string
        splitPct: number
        interestRate: number
        termYears: number
        amortize: boolean
        // How an amortizing mortgage is paid back; older cases lack it and are annuities
        amortizationType?: 'annuity' | 'linear'
    }>
    grossAnnualIncome: number
    housingPriceIncreasePct?: number
    // Yearly growth of the rent (and of the imputed rental value) and of the recurring costs, %
    rentIncreasePct?: number
    costInflationPct?: number
    // Marginal income tax rate and the tax on the gain when the property is sold, %
    incomeTaxPct?: number
    gainsTaxPct?: number
    // Own use: the yearly imputed rental value taxed as income (the Swiss Eigenmietwert)
    imputedRentalValue?: number
    // The years the case is held before it's sold, and the selling costs (agent, notary), % of the
    // sale price: the saved ROI is the return of buying, holding and selling
    holdingYears?: number
    sellingCostPct?: number
}

export interface BuyVsRentSimulatorParams {
    purchasePrice: number
    cashEquity: number
    additionalEquity: Array<{ name: string; amount: number }>
    mortgages: Array<{
        name: string
        splitPct: number
        interestRate: number
        termYears: number
        amortize: boolean
    }>
    propertyTax: number
    insurance: number
    maintenancePct?: number
    otherCosts: number
    useSimpleCosts?: boolean
    vacancyPct?: number
    managementPct?: number
    renovationFund?: number
    incidentalPct?: number
    housingPriceIncreasePct?: number
    currentMonthlyRent: number
    rentIncreasePct?: number
    etfReturnPct?: number
}

export interface BondsSimulatorParams {
    faceValue: number // par / nominal value, e.g. 1000
    purchasePrice: number // price paid (discount if < face, premium if > face)
    couponRatePct: number // annual coupon as % of face value
    couponFrequency: number // payments per year: 1 (annual) or 2 (semi-annual)
    maturityDate: string // ISO date of the maturity month, e.g. "2036-02-01"
    taxesPct: number // tax applied to coupon income and redemption gains
}

export interface TaxCurve {
    topRatePct: number // the rate the average approaches for a very large base
    midpoint: number // the base at which the average is half of the top rate
    steepness: number // how fast the average rises around the midpoint
}

export interface TaxEntryParams {
    kind: 'wealth' | 'income'
    accountIds: number[]
    allowance: number // free margin (wealth) or deductions (income)
    rateMode: 'fixed' | 'curve'
    fixedRatePct: number
    curve: TaxCurve
}

function toolPath(toolType: string): string {
    return `/tools/${toolType}/cases`
}

export async function listCases<T = Record<string, unknown>>(
    toolType: string
): Promise<CaseStudy<T>[]> {
    const { data } = await apiClient.get<CaseStudy<T>[]>(toolPath(toolType))
    return data ?? []
}

export async function getCase<T = Record<string, unknown>>(
    toolType: string,
    id: number
): Promise<CaseStudy<T>> {
    const { data } = await apiClient.get<CaseStudy<T>>(`${toolPath(toolType)}/${id}`)
    return data
}

export async function createCase<T = Record<string, unknown>>(
    toolType: string,
    payload: { name: string; description: string; expectedAnnualReturn: number; params: T }
): Promise<CaseStudy<T>> {
    const { data } = await apiClient.post<CaseStudy<T>>(toolPath(toolType), payload)
    return data
}

export async function updateCase<T = Record<string, unknown>>(
    toolType: string,
    id: number,
    payload: { name?: string; description?: string; expectedAnnualReturn?: number; params?: T }
): Promise<CaseStudy<T>> {
    const { data } = await apiClient.put<CaseStudy<T>>(`${toolPath(toolType)}/${id}`, payload)
    return data
}

export async function deleteCase(toolType: string, id: number): Promise<void> {
    await apiClient.delete(`${toolPath(toolType)}/${id}`)
}

export async function uploadCaseAttachment(
    toolType: string,
    id: number,
    file: File
): Promise<{ id: number; originalName: string; mimeType: string; fileSize: number }> {
    const formData = new FormData()
    formData.append('file', file)
    const { data } = await apiClient.post(`${toolPath(toolType)}/${id}/attachment`, formData, {
        headers: { 'Content-Type': 'multipart/form-data' }
    })
    return data
}

export function getCaseAttachmentUrl(toolType: string, id: number): string {
    return `${apiClient.defaults.baseURL}${toolPath(toolType)}/${id}/attachment`
}

export async function deleteCaseAttachment(toolType: string, id: number): Promise<void> {
    await apiClient.delete(`${toolPath(toolType)}/${id}/attachment`)
}
