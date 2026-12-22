import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import PrimeVue from 'primevue/config'
import Tooltip from 'primevue/tooltip'
import InvestmentReportView from './InvestmentReportView.vue'

const returnRow = (over: Record<string, unknown>) => ({
    instrumentId: 1,
    symbol: 'OPEN',
    name: 'Open fund',
    currency: 'USD',
    totalInvested: 1000,
    realizedProceeds: 0,
    realizedGL: 0,
    unrealizedGL: 250.5,
    totalReturn: 250.5,
    currentQuantity: 10,
    currentValue: 1250.5,
    currentCostBasis: 1000,
    roi: 25.05,
    annualizedReturn: 12.34,
    firstTradeDate: '2023-01-02',
    lastTradeDate: '2023-01-02',
    holdingDays: 700,
    status: 'open',
    ...over
})

const returnRows = ref<unknown[]>([])
const totals = ref<Record<string, unknown>>({})
const positions = ref<unknown[]>([])
const nodes = ref<unknown[]>([])
const totalByCurrency = ref<unknown[]>([])

vi.mock('@/composables/useInvestmentReturns', () => ({
    useInvestmentReturns: () => ({ returnRows, totals, isLoading: ref(false) })
}))
vi.mock('@/composables/useInvestmentReport', () => ({
    useInvestmentReport: () => ({
        productPositions: positions,
        treeNodes: nodes,
        totalByCurrency,
        totalInMainCurrency: ref(2100.4),
        mainCurrency: ref('CHF'),
        isLoading: ref(false)
    })
}))

const lot = (key: string, over: Record<string, unknown>) => ({
    key,
    leaf: true,
    data: {
        rowType: 'lot',
        currency: 'USD',
        accountName: 'Broker',
        openDate: '2023-01-02',
        quantity: 6,
        originalQty: 10,
        isPartial: true,
        costPerShare: 100,
        costBasis: 600,
        marketValue: 750.3,
        lotGainLoss: 150.3,
        lotGainLossPct: 25.05,
        lotAnnualized: 12.3,
        ...over
    }
})

const position = (over: Record<string, unknown>) => ({
    rowType: 'instrument',
    instrumentId: 1,
    symbol: 'OPEN',
    name: 'Open fund',
    currency: 'USD',
    totalQuantity: 10.123456,
    avgCostPerShare: 100,
    investedAmount: 1000,
    totalValue: 1250.5,
    winLoss: 250.5,
    winLossPercent: 25.05,
    annualized: 12.34,
    ...over
})

async function mountView() {
    const w = mount(InvestmentReportView, {
        global: {
            plugins: [PrimeVue],
            directives: { tooltip: Tooltip },
            stubs: { ResponsiveHorizontal: { template: '<div><slot /></div>' } }
        }
    })
    const expand = w.findAll('button').find((b) => b.text().includes('Expand'))
    if (expand) await expand.trigger('click')
    return w
}

const text = (s: string) => s.replace(/\s+/g, ' ').trim()

/** The text of each header and cell, a mark for its color, and the texts outside of the tables. */
function content(w: Awaited<ReturnType<typeof mountView>>) {
    const tables = w.findAll('table').map((table) =>
        table.findAll('tr').map((tr) =>
            tr.findAll('th, td').map((cell) => {
                const color = cell.find('.amount-positive').exists()
                    ? ' [green]'
                    : cell.find('.amount-negative').exists()
                      ? ' [red]'
                      : ''
                return text(cell.text()) + color
            })
        )
    )
    const root = w.element.cloneNode(true) as HTMLElement
    root.querySelectorAll('table, style').forEach((e) => e.remove())
    // One space between the texts of two elements: the whitespace of the template has no effect here
    const texts: string[] = []
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
    while (walker.nextNode()) texts.push(walker.currentNode.textContent ?? '')
    return { tables, rest: text(texts.join(' ')) }
}

describe('InvestmentReportView', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
        window.matchMedia = vi.fn().mockReturnValue({
            matches: false,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn()
        })
        returnRows.value = [
            returnRow({}),
            returnRow({
                instrumentId: 2,
                symbol: 'PART',
                status: 'mixed',
                realizedGL: 40,
                unrealizedGL: -90,
                totalReturn: -50,
                roi: -5,
                annualizedReturn: -2.5
            }),
            returnRow({
                instrumentId: 3,
                symbol: 'DONE',
                currency: 'CHF',
                status: 'closed',
                realizedGL: -10,
                unrealizedGL: 0,
                totalReturn: -10,
                roi: null,
                annualizedReturn: null
            })
        ]
        totals.value = {
            totalInvested: 3000,
            totalReturn: 190.5,
            annualizedReturn: 3.21,
            currency: 'CHF',
            missingRateCurrencies: []
        }
        const open = position({})
        const other = position({
            instrumentId: 2,
            symbol: 'PART',
            currency: 'EUR',
            avgCostPerShare: null,
            winLoss: -20,
            winLossPercent: null,
            annualized: null
        })
        positions.value = [open, other]
        nodes.value = [
            {
                key: 'instrument-1',
                data: open,
                leaf: false,
                children: [
                    lot('lot-1', {}),
                    lot('lot-2', {
                        accountName: undefined,
                        isPartial: false,
                        lotGainLoss: -5,
                        lotGainLossPct: null,
                        lotAnnualized: null
                    })
                ]
            },
            { key: 'instrument-2', data: other, leaf: true, children: [] }
        ]
        totalByCurrency.value = [
            { currency: 'EUR', value: 1250.5 },
            { currency: 'USD', value: 1250.5 }
        ]
    })

    it('shows the returns and the positions', async () => {
        expect(content(await mountView())).toMatchSnapshot()
    })

    it('shows the missing exchange rates in place of the totals', async () => {
        returnRows.value = [returnRow({})]
        totals.value = { ...totals.value, missingRateCurrencies: ['EUR', 'USD'] }
        expect(content(await mountView()).rest).toMatchSnapshot()
    })

    it('shows that there is nothing', async () => {
        returnRows.value = []
        positions.value = []
        nodes.value = []
        expect(content(await mountView())).toMatchSnapshot()
    })
})
