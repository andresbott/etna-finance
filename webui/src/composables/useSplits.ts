import { computed, unref, type MaybeRefOrGetter } from 'vue'
import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import {
    createSplit as createSplitApi,
    deleteSplit as deleteSplitApi,
    getSplits,
    updateSplit as updateSplitApi
} from '@/lib/api/MarketData'
import type { Split, SplitInput } from '@/lib/api/MarketData'
import { invalidateAndRefetch } from '@/composables/queryUtils'

export function useSplits(symbol: MaybeRefOrGetter<string>) {
    const queryClient = useQueryClient()
    const getSymbol = () => (typeof symbol === 'function' ? symbol() : unref(symbol))

    const splitsQuery = useQuery({
        queryKey: computed(() => ['splits', getSymbol()]),
        queryFn: () => getSplits(getSymbol()),
        enabled: computed(() => !!getSymbol())
    })

    // A split changes the adjusted prices and EPS, and re-derives the lots, the positions and
    // the gains, so everything built from them is read again. It runs after an error too: the
    // server can save the split and then fail to recalculate.
    const invalidateAll = () => {
        const sym = getSymbol()
        const keys: unknown[][] = [
            ['splits', sym],
            ['priceHistory', sym],
            ['tsdbPrices', sym],
            ['eps', sym],
            ['marketInstruments'],
            ['portfolio-positions'],
            ['holdings-prices'],
            ['portfolio-lots'],
            ['portfolio-returns'],
            ['entries'],
            ['entries-count'],
            ['balanceReport'],
            ['compareSeries'],
            ['account-balances']
        ]
        for (const key of keys) invalidateAndRefetch(queryClient, key)
    }

    const createMutation = useMutation({
        mutationFn: (payload: SplitInput) => createSplitApi(getSymbol(), payload),
        onSettled: invalidateAll
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, payload }: { id: number; payload: SplitInput }) =>
            updateSplitApi(getSymbol(), id, payload),
        onSettled: invalidateAll
    })

    const deleteMutation = useMutation({
        mutationFn: (id: number) => deleteSplitApi(getSymbol(), id),
        onSettled: invalidateAll
    })

    return {
        splits: computed<Split[]>(() => splitsQuery.data.value ?? []),
        isLoading: splitsQuery.isLoading,
        createSplit: createMutation.mutateAsync,
        updateSplit: updateMutation.mutateAsync,
        deleteSplit: deleteMutation.mutateAsync,
        isCreating: createMutation.isPending,
        isUpdating: updateMutation.isPending,
        isDeleting: deleteMutation.isPending
    }
}
