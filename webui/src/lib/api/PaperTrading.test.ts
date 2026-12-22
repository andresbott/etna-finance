import { describe, it, expect, vi, beforeEach } from 'vitest'
import { apiClient } from '@/lib/api/client'
import * as api from './PaperTrading'

vi.mock('@/lib/api/client', () => ({
    apiClient: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() }
}))

const base = '/paper-trading/scenarios'
const input = { name: 'A', description: '' }
const trade = { instrumentId: 1, type: 'buy' as const, date: '2024-01-02', quantity: 1, price: 2 }

describe('PaperTrading API', () => {
    beforeEach(() => {
        for (const method of ['get', 'post', 'put', 'delete'] as const) {
            vi.mocked(apiClient[method])
                .mockReset()
                .mockResolvedValue({ data: { created: 12 } })
        }
    })

    it.each<[string, () => Promise<unknown>, 'get' | 'post' | 'put' | 'delete', unknown[]]>([
        ['listScenarios', () => api.listScenarios(), 'get', [base]],
        ['getScenario', () => api.getScenario(3), 'get', [`${base}/3`]],
        ['getScenarioChart', () => api.getScenarioChart(), 'get', [`${base}/chart`]],
        ['createScenario', () => api.createScenario(input), 'post', [base, input]],
        ['updateScenario', () => api.updateScenario(3, input), 'put', [`${base}/3`, input]],
        ['deleteScenario', () => api.deleteScenario(3), 'delete', [`${base}/3`]],
        [
            'copyScenario',
            () => api.copyScenario(3, { ...input, replace: [{ from: 1, to: 2 }] }),
            'post',
            [`${base}/3/copy`, { ...input, replace: [{ from: 1, to: 2 }] }]
        ],
        ['createTrade', () => api.createTrade(3, trade), 'post', [`${base}/3/trades`, trade]],
        ['updateTrade', () => api.updateTrade(3, 4, trade), 'put', [`${base}/3/trades/4`, trade]],
        ['deleteTrade', () => api.deleteTrade(3, 4), 'delete', [`${base}/3/trades/4`]],
        [
            'getSuggestedPrice',
            () => api.getSuggestedPrice(1, '2024-01-02'),
            'get',
            ['/paper-trading/price', { params: { instrumentId: 1, date: '2024-01-02' } }]
        ]
    ])('%s calls the server', async (_, call, method, args) => {
        await call()
        expect(apiClient[method]).toHaveBeenCalledWith(...args)
    })

    it('returns the lists without their wrapper', async () => {
        vi.mocked(apiClient.get).mockResolvedValue({ data: { items: [{ id: 1 }] } })
        expect(await api.listScenarios()).toEqual([{ id: 1 }])
        expect(await api.getScenarioChart()).toEqual([{ id: 1 }])
    })

    it('createRecurringBuys returns the number of trades', async () => {
        const plan = {
            instrumentId: 1,
            amount: 500,
            start: '2022-01-03',
            end: '2022-12-31',
            interval: 'monthly' as const
        }
        expect(await api.createRecurringBuys(3, plan)).toBe(12)
        expect(apiClient.post).toHaveBeenCalledWith(`${base}/3/recurring-buys`, plan)
    })
})
