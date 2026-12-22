import { apiClient } from '@/lib/api/client'
import { with404Null } from '@/lib/api/helpers'

export interface PriceRecord {
    symbol: string
    time: string
    open: number
    high: number
    low: number
    close: number
    volume: number
}

export interface CreatePriceDTO {
    time: string
    open: number
    high: number
    low: number
    close: number
    volume: number
}

export interface EpsRecord {
    time: string
    eps_basic: number
    eps_diluted: number
}

export interface CreateEpsDTO {
    time: string
    eps_basic: number
    eps_diluted: number
}

export type SplitSource = 'import' | 'manual'

export interface Split {
    id: number
    date: string
    from: number
    to: number
    source: SplitSource
}

export interface SplitInput {
    date: string
    from: number
    to: number
}

const MARKET_DATA_PATH = '/fin/marketdata'

export async function getMarketDataSymbols(): Promise<string[]> {
    const { data } = await apiClient.get<{ symbols: string[] }>(`${MARKET_DATA_PATH}/symbols`)
    return data.symbols ?? []
}

export async function getPriceHistory(
    symbol: string,
    start?: string,
    end?: string,
    opts?: { real?: boolean }
): Promise<PriceRecord[]> {
    const params = new URLSearchParams()
    if (start) params.set('start', start)
    if (end) params.set('end', end)
    if (opts?.real) params.set('real', 'true')
    const qs = params.toString()
    const url = `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices${qs ? `?${qs}` : ''}`
    const { data } = await apiClient.get<{ items: PriceRecord[] }>(url)
    return data.items ?? []
}

export async function getLatestPrice(symbol: string): Promise<PriceRecord | null> {
    return with404Null(async () => {
        const { data } = await apiClient.get<PriceRecord>(
            `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices/latest`
        )
        return data
    })
}

export async function createPrice(symbol: string, payload: CreatePriceDTO): Promise<void> {
    await apiClient.post(`${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices`, payload)
}

export async function createPricesBulk(
    symbol: string,
    payload: { points: CreatePriceDTO[] }
): Promise<void> {
    await apiClient.post(`${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices/bulk`, payload)
}

export async function updatePrice(
    symbol: string,
    origDate: string,
    payload: CreatePriceDTO
): Promise<void> {
    await apiClient.put(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices/${encodeURIComponent(origDate)}`,
        payload
    )
}

export async function deletePrice(symbol: string, date: string): Promise<void> {
    await apiClient.delete(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/prices/${encodeURIComponent(date)}`
    )
}

export async function getEpsHistory(
    symbol: string,
    start?: string,
    end?: string
): Promise<EpsRecord[]> {
    const params = new URLSearchParams()
    if (start) params.set('start', start)
    if (end) params.set('end', end)
    const qs = params.toString()
    const url = `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/eps${qs ? `?${qs}` : ''}`
    const { data } = await apiClient.get<{ items: EpsRecord[] }>(url)
    return data.items ?? []
}

export async function createEps(symbol: string, payload: CreateEpsDTO): Promise<void> {
    await apiClient.post(`${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/eps`, payload)
}

export async function updateEps(
    symbol: string,
    origDate: string,
    payload: CreateEpsDTO
): Promise<void> {
    await apiClient.put(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/eps/${encodeURIComponent(origDate)}`,
        payload
    )
}

export async function deleteEps(symbol: string, date: string): Promise<void> {
    await apiClient.delete(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/eps/${encodeURIComponent(date)}`
    )
}

export async function getSplits(symbol: string): Promise<Split[]> {
    const { data } = await apiClient.get<Split[]>(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/splits`
    )
    return data ?? []
}

export async function createSplit(symbol: string, payload: SplitInput): Promise<{ id: number }> {
    const { data } = await apiClient.post<{ id: number }>(
        `${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/splits`,
        payload
    )
    return data
}

export async function updateSplit(symbol: string, id: number, payload: SplitInput): Promise<void> {
    await apiClient.put(`${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/splits/${id}`, payload)
}

export async function deleteSplit(symbol: string, id: number): Promise<void> {
    await apiClient.delete(`${MARKET_DATA_PATH}/${encodeURIComponent(symbol)}/splits/${id}`)
}
