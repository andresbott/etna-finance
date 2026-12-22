import { describe, it, expect } from 'vitest'
import { toPositionNodes, toReturnRows, toReturnTotals, toTotalByCurrency } from './scenarioRows'
import { instrument, scenario } from './testData'
import type { PaperProblem } from '@/types/paperTrading'

const noDate = () => 'DATE'
const problem = (code: PaperProblem['code'], instrumentId = 1): PaperProblem => ({
    code,
    instrumentId,
    symbol: 'VWRL',
    currency: 'USD',
    date: '2023-01-02'
})

describe('scenarioRows', () => {
    it.each([
        [10, 0, 'open'],
        [5, 600, 'mixed'],
        [0, 1100, 'closed']
    ])('%s shares and proceeds of %s are %s', (quantity, proceeds, status) => {
        const s = scenario({ instruments: [instrument({ quantity, proceeds })] })
        expect(toReturnRows(s, noDate)[0].status).toBe(status)
    })

    it('copies the numbers of the returns', () => {
        expect(toReturnRows(scenario(), noDate)[0]).toEqual({
            instrumentId: 1,
            symbol: 'VWRL',
            currency: 'USD',
            totalInvested: 1000,
            realizedGL: 0,
            unrealizedGL: 200,
            totalReturn: 200,
            roi: 20,
            annualizedReturn: 13,
            annualizedMain: 10,
            mainProblem: undefined,
            problem: undefined,
            status: 'open'
        })
    })

    it('has the reason for a missing return in the main currency', () => {
        const s = scenario({
            instruments: [instrument({ annualizedMain: null }), instrument({ instrumentId: 2 })],
            problems: [problem('no_rate')]
        })
        const rows = toReturnRows(s, noDate)
        expect(rows[0].mainProblem).toBe('No exchange rate for USD on DATE')
        expect(rows[1].mainProblem).toBeUndefined()
    })

    it('has the reason in place of the totals', () => {
        expect(toReturnTotals(scenario(), 'CHF', noDate)).toEqual({
            totalInvested: 30000,
            totalReturn: 8400,
            annualizedReturn: 9.8,
            currency: 'CHF',
            missingRateCurrencies: [],
            unavailable: undefined
        })
        const s = scenario({ totals: null, problems: [problem('no_price')] })
        expect(toReturnTotals(s, 'CHF', noDate).unavailable).toBe(
            'Totals unavailable — No stored price for VWRL'
        )
    })

    it('has only instruments with shares and without a problem in the positions', () => {
        const s = scenario({
            instruments: [
                instrument(),
                instrument({ instrumentId: 2, quantity: 0, lots: [] }),
                instrument({ instrumentId: 3, problem: problem('no_price', 3) })
            ]
        })
        expect(toReturnRows(s, noDate)).toHaveLength(3)
        expect(toReturnRows(s, noDate)[2].problem).toBe('No stored price for VWRL')
        expect(toPositionNodes(s).map((n) => n.data.instrumentId)).toEqual([1])
        expect(toTotalByCurrency(s)).toEqual([{ currency: 'USD', value: 1200 }])
    })

    it('has the lots of a position', () => {
        const lots = instrument().lots
        const s = scenario({
            instruments: [instrument({ lots: [...lots, { ...lots[0], quantity: 4 }] })]
        })
        const [node] = toPositionNodes(s)
        expect(node.data).toMatchObject({
            rowType: 'instrument',
            totalQuantity: 10,
            avgCostPerShare: 100,
            investedAmount: 1000,
            totalValue: 1200,
            winLoss: 200,
            winLossPercent: 20,
            annualized: 12
        })
        expect(node.leaf).toBe(false)
        expect(node.children!.map((c) => c.data.isPartial)).toEqual([false, true])
        expect(new Set(node.children!.map((c) => c.key)).size).toBe(2)
        expect(node.children![0].data).toMatchObject({
            openDate: new Date(2023, 0, 2),
            costPerShare: 100,
            costBasis: 1000,
            marketValue: 1200,
            lotGainLoss: 200,
            lotGainLossPct: 20,
            lotAnnualized: 12
        })
    })
})
