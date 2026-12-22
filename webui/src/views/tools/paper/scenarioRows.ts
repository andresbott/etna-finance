import type { TreeNode } from 'primevue/treenode'
import type { ReturnRow, ReturnTotals } from '@/components/investment/rows'
import type { PaperInstrument, PaperScenario } from '@/types/paperTrading'
import { parseLocalDate } from '@/utils/date'
import { problemText } from './problems'

type FormatDate = (d: Date) => string

function status(i: PaperInstrument): ReturnRow['status'] {
    if (i.proceeds <= 0) return 'open'
    return i.quantity > 0 ? 'mixed' : 'closed'
}

/** The rows of the returns table. */
export function toReturnRows(s: PaperScenario, formatDate: FormatDate): ReturnRow[] {
    return s.instruments.map((i) => {
        const noRate = s.problems.find(
            (p) => p.code === 'no_rate' && p.instrumentId === i.instrumentId
        )
        return {
            instrumentId: i.instrumentId,
            symbol: i.symbol,
            currency: i.currency,
            totalInvested: i.invested,
            realizedGL: i.realized,
            unrealizedGL: i.unrealized,
            totalReturn: i.totalReturn,
            roi: i.roi,
            annualizedReturn: i.annualized,
            annualizedMain: i.annualizedMain,
            mainProblem: noRate && problemText(noRate, formatDate),
            problem: i.problem ? problemText(i.problem, formatDate) : undefined,
            status: status(i)
        }
    })
}

/** The totals of the returns table, or why there are none. */
export function toReturnTotals(
    s: PaperScenario,
    mainCurrency: string,
    formatDate: FormatDate
): ReturnTotals {
    const reason = s.problems.map((p) => problemText(p, formatDate)).join('. ')
    return {
        totalInvested: s.totals?.invested ?? 0,
        totalReturn: s.totals?.return ?? 0,
        annualizedReturn: s.totals?.annualized ?? null,
        currency: mainCurrency,
        missingRateCurrencies: [],
        unavailable: s.totals ? undefined : `Totals unavailable — ${reason}`
    }
}

const heldInstruments = (s: PaperScenario) =>
    s.instruments.filter((i) => !i.problem && i.quantity > 0)

const percentOf = (part: number, whole: number) => (whole === 0 ? null : (part / whole) * 100)

/** The nodes of the positions table, with a child per open lot. */
export function toPositionNodes(s: PaperScenario): TreeNode[] {
    return heldInstruments(s).map((i) => ({
        key: `instrument-${i.instrumentId}`,
        leaf: i.lots.length === 0,
        data: {
            rowType: 'instrument',
            instrumentId: i.instrumentId,
            symbol: i.symbol,
            currency: i.currency,
            totalQuantity: i.quantity,
            avgCostPerShare: i.costBasis / i.quantity,
            investedAmount: i.costBasis,
            totalValue: i.value,
            winLoss: i.unrealized,
            winLossPercent: percentOf(i.unrealized, i.costBasis),
            annualized: i.openAnnualized
        },
        children: i.lots.map((l, index) => ({
            key: `lot-${i.instrumentId}-${index}`,
            leaf: true,
            data: {
                rowType: 'lot',
                currency: i.currency,
                openDate: parseLocalDate(l.openDate),
                quantity: l.quantity,
                originalQty: l.originalQty,
                isPartial: l.quantity < l.originalQty,
                costPerShare: l.costPerShare,
                costBasis: l.costBasis,
                marketValue: l.value,
                lotGainLoss: l.gain,
                lotGainLossPct: percentOf(l.gain, l.costBasis),
                lotAnnualized: l.annualized
            }
        }))
    }))
}

/** The value of the positions per currency. */
export function toTotalByCurrency(s: PaperScenario): { currency: string; value: number }[] {
    const sums = new Map<string, number>()
    for (const i of heldInstruments(s)) {
        sums.set(i.currency, (sums.get(i.currency) ?? 0) + i.value)
    }
    return [...sums]
        .map(([currency, value]) => ({ currency, value }))
        .sort((a, b) => a.currency.localeCompare(b.currency))
}
