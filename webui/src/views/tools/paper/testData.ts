import type {
    PaperInstrument,
    PaperScenario,
    PaperScenarioSummary,
    PaperTrade
} from '@/types/paperTrading'

/** Data for the tests of the paper trading views. */
export function summary(over: Partial<PaperScenarioSummary> = {}): PaperScenarioSummary {
    return {
        id: 1,
        name: 'World ETF',
        description: 'monthly plan',
        totals: {
            invested: 30000,
            proceeds: 0,
            value: 38400,
            return: 8400,
            annualized: 9.8,
            currency: 'CHF'
        },
        problems: [],
        warnings: [],
        ...over
    }
}

export function instrument(over: Partial<PaperInstrument> = {}): PaperInstrument {
    return {
        instrumentId: 1,
        symbol: 'VWRL',
        name: 'World',
        currency: 'USD',
        invested: 1000,
        proceeds: 0,
        realized: 0,
        unrealized: 200,
        totalReturn: 200,
        quantity: 10,
        costBasis: 1000,
        value: 1200,
        lastPrice: 120,
        lastPriceDate: '2024-06-28',
        firstTrade: '2023-01-02',
        lastTrade: '2023-01-02',
        roi: 20,
        annualized: 13,
        annualizedMain: 10,
        openAnnualized: 12,
        lots: [
            {
                openDate: '2023-01-02',
                quantity: 10,
                originalQty: 10,
                costPerShare: 100,
                costBasis: 1000,
                value: 1200,
                gain: 200,
                annualized: 12
            }
        ],
        problem: null,
        ...over
    }
}

export function trade(over: Partial<PaperTrade> = {}): PaperTrade {
    return {
        id: 11,
        instrumentId: 1,
        symbol: 'VWRL',
        currency: 'USD',
        type: 'buy',
        date: '2023-01-02',
        quantity: 10,
        price: 100,
        amount: 1000,
        ...over
    }
}

export function scenario(over: Partial<PaperScenario> = {}): PaperScenario {
    return { ...summary(), trades: [trade()], instruments: [instrument()], ...over }
}

/** The error of a refused request. */
export const refused = (status: number, data: string) => ({ response: { status, data } })
