import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import * as api from '@/lib/api/PaperTrading'
import { with404Null } from '@/lib/api/helpers'
import { invalidateAndRefetch } from '@/composables/queryUtils'
import type {
    CopyScenarioInput,
    RecurringBuyInput,
    ScenarioInput,
    TradeInput
} from '@/types/paperTrading'

const PAPER_TRADING_KEY = 'paper-trading'

// Prices, splits and rates change outside of this tool, so a page never starts with old results
const staleTime = 0

function useRefresh() {
    const queryClient = useQueryClient()
    return { onSuccess: () => invalidateAndRefetch(queryClient, [PAPER_TRADING_KEY]) }
}

/** All scenarios with their totals, and the lines of the chart. */
export function usePaperScenarios() {
    const refresh = useRefresh()
    const scenarios = useQuery({
        queryKey: [PAPER_TRADING_KEY, 'scenarios'],
        queryFn: api.listScenarios,
        staleTime
    })
    const chart = useQuery({
        queryKey: [PAPER_TRADING_KEY, 'chart'],
        queryFn: api.getScenarioChart,
        staleTime
    })
    const create = useMutation({
        mutationFn: (input: ScenarioInput) => api.createScenario(input),
        ...refresh
    })
    const copy = useMutation({
        mutationFn: ({ id, input }: { id: number; input: CopyScenarioInput }) =>
            api.copyScenario(id, input),
        ...refresh
    })
    const remove = useMutation({
        mutationFn: (id: number) => api.deleteScenario(id),
        ...refresh
    })

    return {
        scenarios: scenarios.data,
        isLoading: scenarios.isLoading,
        error: scenarios.error,
        chartLines: chart.data,
        chartError: chart.error,

        createScenario: create.mutateAsync,
        copyScenario: copy.mutateAsync,
        deleteScenario: remove.mutateAsync,
        isCopying: copy.isPending
    }
}

/** One scenario with its trades and results. The data is null when the scenario does not exist. */
export function usePaperScenario(
    id: MaybeRefOrGetter<number>,
    enabled: MaybeRefOrGetter<boolean> = true
) {
    const refresh = useRefresh()
    const scenario = useQuery({
        queryKey: computed(() => [PAPER_TRADING_KEY, 'scenario', toValue(id)]),
        queryFn: () => with404Null(() => api.getScenario(toValue(id))),
        enabled: computed(() => toValue(enabled)),
        staleTime
    })
    const update = useMutation({
        mutationFn: (input: Partial<ScenarioInput>) => api.updateScenario(toValue(id), input),
        ...refresh
    })

    return {
        scenario: scenario.data,
        isLoading: scenario.isLoading,
        error: scenario.error,

        updateScenario: update.mutateAsync
    }
}

/** Changes the trades of a scenario. */
export function usePaperTrades(id: MaybeRefOrGetter<number>) {
    const refresh = useRefresh()
    const createTrade = useMutation({
        mutationFn: (input: TradeInput) => api.createTrade(toValue(id), input),
        ...refresh
    })
    const updateTrade = useMutation({
        mutationFn: ({ tradeId, input }: { tradeId: number; input: Partial<TradeInput> }) =>
            api.updateTrade(toValue(id), tradeId, input),
        ...refresh
    })
    const deleteTrade = useMutation({
        mutationFn: (tradeId: number) => api.deleteTrade(toValue(id), tradeId),
        ...refresh
    })
    const createRecurringBuys = useMutation({
        mutationFn: (input: RecurringBuyInput) => api.createRecurringBuys(toValue(id), input),
        ...refresh
    })

    return {
        createTrade: createTrade.mutateAsync,
        updateTrade: updateTrade.mutateAsync,
        deleteTrade: deleteTrade.mutateAsync,
        createRecurringBuys: createRecurringBuys.mutateAsync
    }
}
