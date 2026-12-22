export type ProblemCode =
    | 'deleted_instrument'
    | 'no_price'
    | 'no_rate'
    | 'oversold'
    | 'stale_price'
    | 'stale_rate'

/** Why a number is missing or old. The date is a day, 2006-01-02. */
export interface PaperProblem {
    code: ProblemCode
    instrumentId: number
    symbol: string
    currency: string
    date: string | null
}

/** All amounts are in `currency`, the main currency. The returns are percentages. */
export interface PaperTotals {
    invested: number
    proceeds: number
    value: number
    return: number
    annualized: number | null
    currency: string
}

export interface PaperScenarioSummary {
    id: number
    name: string
    description: string
    totals: PaperTotals | null
    problems: PaperProblem[]
    warnings: PaperProblem[]
}

export type TradeType = 'buy' | 'sell'

export interface PaperTrade {
    id: number
    instrumentId: number
    symbol: string
    currency: string
    type: TradeType
    date: string
    quantity: number
    price: number
    amount: number
}

export interface PaperLot {
    openDate: string
    quantity: number
    originalQty: number
    costPerShare: number
    costBasis: number
    value: number
    gain: number
    annualized: number | null
}

/** The amounts are in the currency of the instrument. With a problem, the numbers have no meaning. */
export interface PaperInstrument {
    instrumentId: number
    symbol: string
    name: string
    currency: string
    invested: number
    proceeds: number
    realized: number
    unrealized: number
    totalReturn: number
    quantity: number
    costBasis: number
    value: number
    lastPrice: number
    lastPriceDate: string | null
    firstTrade: string | null
    lastTrade: string | null
    roi: number | null
    annualized: number | null
    annualizedMain: number | null
    openAnnualized: number | null
    lots: PaperLot[]
    problem: PaperProblem | null
}

export interface PaperScenario extends PaperScenarioSummary {
    trades: PaperTrade[]
    instruments: PaperInstrument[]
}

export interface PaperChartLine {
    scenarioId: number
    name: string
    /** A null marks a gap. */
    points: { date: string; returnPct: number | null }[]
}

export interface ScenarioInput {
    name: string
    description: string
}

export interface CopyScenarioInput extends ScenarioInput {
    replace: { from: number; to: number }[]
}

export interface TradeInput {
    instrumentId: number
    type: TradeType
    date: string
    quantity: number
    price: number
}

export type RecurringInterval = 'weekly' | 'monthly' | 'quarterly' | 'yearly'

export interface RecurringBuyInput {
    instrumentId: number
    amount: number
    start: string
    end: string
    interval: RecurringInterval
}

/** Both are null when no stored price is near the date. */
export interface SuggestedPrice {
    price: number | null
    date: string | null
}
