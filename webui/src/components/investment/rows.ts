/** A row of the returns table. The amounts are in the currency of the instrument. */
export interface ReturnRow {
    instrumentId: number
    symbol: string
    currency: string
    totalInvested: number
    realizedGL: number
    unrealizedGL: number
    totalReturn: number
    roi: number | null
    annualizedReturn: number | null
    status: 'open' | 'closed' | 'mixed'
    /** The annualized return in the main currency. */
    annualizedMain?: number | null
    /** Why annualizedMain is missing. */
    mainProblem?: string
    /** When set, the numbers of the row have no meaning. The table shows this text in their place. */
    problem?: string
}

export interface ReturnTotals {
    totalInvested: number
    totalReturn: number
    annualizedReturn: number | null
    currency: string
    missingRateCurrencies: string[]
    /** When set, there are no totals. The table shows this text in their place. */
    unavailable?: string
}
