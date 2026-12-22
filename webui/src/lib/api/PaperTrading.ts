import { apiClient } from '@/lib/api/client'
import type {
    CopyScenarioInput,
    PaperChartLine,
    PaperScenario,
    PaperScenarioSummary,
    PaperTrade,
    RecurringBuyInput,
    ScenarioInput,
    SuggestedPrice,
    TradeInput
} from '@/types/paperTrading'

const BASE = '/paper-trading'
const SCENARIOS = `${BASE}/scenarios`

export async function listScenarios(): Promise<PaperScenarioSummary[]> {
    return (await apiClient.get(SCENARIOS)).data.items
}

export async function getScenario(id: number): Promise<PaperScenario> {
    return (await apiClient.get(`${SCENARIOS}/${id}`)).data
}

export async function getScenarioChart(): Promise<PaperChartLine[]> {
    return (await apiClient.get(`${SCENARIOS}/chart`)).data.items
}

export async function createScenario(input: ScenarioInput): Promise<PaperScenario> {
    return (await apiClient.post(SCENARIOS, input)).data
}

export async function updateScenario(
    id: number,
    input: Partial<ScenarioInput>
): Promise<PaperScenario> {
    return (await apiClient.put(`${SCENARIOS}/${id}`, input)).data
}

export async function deleteScenario(id: number): Promise<void> {
    await apiClient.delete(`${SCENARIOS}/${id}`)
}

export async function copyScenario(id: number, input: CopyScenarioInput): Promise<PaperScenario> {
    return (await apiClient.post(`${SCENARIOS}/${id}/copy`, input)).data
}

export async function createTrade(scenarioId: number, input: TradeInput): Promise<PaperTrade> {
    return (await apiClient.post(`${SCENARIOS}/${scenarioId}/trades`, input)).data
}

export async function updateTrade(
    scenarioId: number,
    tradeId: number,
    input: Partial<TradeInput>
): Promise<PaperTrade> {
    return (await apiClient.put(`${SCENARIOS}/${scenarioId}/trades/${tradeId}`, input)).data
}

export async function deleteTrade(scenarioId: number, tradeId: number): Promise<void> {
    await apiClient.delete(`${SCENARIOS}/${scenarioId}/trades/${tradeId}`)
}

/** Creates the trades of a savings plan, and returns how many. */
export async function createRecurringBuys(
    scenarioId: number,
    input: RecurringBuyInput
): Promise<number> {
    return (await apiClient.post(`${SCENARIOS}/${scenarioId}/recurring-buys`, input)).data.created
}

/** Returns the stored closing price at or shortly before a day. */
export async function getSuggestedPrice(
    instrumentId: number,
    date: string
): Promise<SuggestedPrice> {
    return (await apiClient.get(`${BASE}/price`, { params: { instrumentId, date } })).data
}
