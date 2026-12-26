import { computed, toValue, unref, type MaybeRefOrGetter } from 'vue'
import { useQuery, useMutation, useQueryClient, keepPreviousData } from '@tanstack/vue-query'
import { useInstruments } from '@/composables/useInstruments'
import {
    getPriceHistory,
    getEpsHistory,
    createPrice as createPriceApi,
    updatePrice as updatePriceApi,
    deletePrice as deletePriceApi,
    deletePriceRange as deletePriceRangeApi,
    importStooq as importStooqApi,
    createEps as createEpsApi,
    updateEps as updateEpsApi,
    deleteEps as deleteEpsApi
} from '@/lib/api/MarketData'
import type { CreatePriceDTO, PriceRecord, EpsRecord, CreateEpsDTO } from '@/lib/api/MarketData'
import { invalidateAndRefetch } from '@/composables/queryUtils'
import { lastDaysRange, rangeToStartEnd, type PriceHistoryRange } from '@/utils/dateRange'

export type { PriceHistoryRange } from '@/utils/dateRange'
export { toLocalDateString } from '@/utils/date'
export { formatPct, getChangeSeverity } from '@/utils/format'

export interface MarketInstrument {
    id: number
    symbol: string
    name: string
    notes: string
    currency: string
    type: string
    exchange: string
    lastPrice: number
    change: number | null
    changePct: number | null
    volume: number
    peRatio: number | null
    dividendYield: number
    week52High: number
    week52Low: number
    lastUpdate: string
}

export interface PriceHistory {
    dates: string[]
    opens: number[]
    highs: number[]
    lows: number[]
    closes: number[]
    volumes: number[]
    records: PriceRecord[]
}

const MARKET_INSTRUMENTS_QUERY_KEY = ['marketInstruments']

export function useMarketInstruments() {
    const { instruments: instrumentsData, isLoading: instrumentsLoading } = useInstruments()
    const { start, end } = lastDaysRange(30)

    const marketInstrumentsQuery = useQuery({
        // Key on instrument *content* (not just ids) so that editing a name/type/exchange/
        // currency/symbol reactively busts this cache once the instruments query refetches.
        // Keying on ids alone would only refetch on add/remove, leaving edits stale.
        queryKey: computed(() => [
            ...MARKET_INSTRUMENTS_QUERY_KEY,
            (instrumentsData.value ?? [])
                .map((i) => `${i.id}:${i.symbol}:${i.name}:${i.type}:${i.exchange}:${i.currency}`)
                .join('|')
        ]),
        queryFn: async (): Promise<MarketInstrument[]> => {
            const list = instrumentsData.value ?? []
            if (list.length === 0) return []
            const withLatest = await Promise.all(
                list.map(async (inst) => {
                    const items = await getPriceHistory(inst.symbol, start, end)
                    const n = items.length
                    const lastPrice = n > 0 ? items[n - 1].close : 0
                    const lastUpdate = n > 0 ? items[n - 1].time : ''
                    let change: number | null = null
                    let changePct: number | null = null
                    if (n >= 2) {
                        const prevPrice = items[n - 2].close
                        change = lastPrice - prevPrice
                        changePct = prevPrice !== 0 ? (change / prevPrice) * 100 : null
                    }
                    return {
                        id: inst.id,
                        symbol: inst.symbol,
                        name: inst.name,
                        notes: inst.notes ?? '',
                        currency: inst.currency,
                        type: inst.type,
                        exchange: inst.exchange,
                        lastPrice,
                        change,
                        changePct,
                        volume: n > 0 ? items[n - 1].volume : 0,
                        peRatio: null as number | null,
                        dividendYield: 0,
                        week52High: 0,
                        week52Low: 0,
                        lastUpdate
                    }
                })
            )
            return withLatest
        },
        enabled: computed(() => (instrumentsData.value?.length ?? 0) > 0),
        // Keep showing the previous rows while a content-key change (edit/add/delete) or a
        // price update triggers a refetch, so the table does not flash empty mid-refetch.
        placeholderData: keepPreviousData
    })

    const instruments = computed<MarketInstrument[]>(() => {
        return marketInstrumentsQuery.data.value ?? []
    })

    const isLoading = computed(
        () => instrumentsLoading.value || marketInstrumentsQuery.isLoading.value
    )

    return {
        instruments,
        isLoading,
        isError: marketInstrumentsQuery.isError,
        error: marketInstrumentsQuery.error,
        refetch: marketInstrumentsQuery.refetch
    }
}

export function usePriceHistory(
    symbol: MaybeRefOrGetter<string>,
    range: MaybeRefOrGetter<PriceHistoryRange>,
    opts: { real?: boolean } = {}
) {
    const rangeValue = computed(() => (typeof range === 'function' ? range() : unref(range)))

    const historyQuery = useQuery({
        queryKey: computed(() => [
            'priceHistory',
            typeof symbol === 'function' ? symbol() : unref(symbol),
            rangeValue.value,
            opts.real ? 'real' : 'adjusted'
        ]),
        queryFn: async () => {
            const sym = typeof symbol === 'function' ? symbol() : unref(symbol)
            const r = rangeValue.value
            const { start, end } = rangeToStartEnd(r)
            const items = opts.real
                ? await getPriceHistory(sym, start, end, { real: true })
                : await getPriceHistory(sym, start, end)
            const dates = items.map((r) => r.time)
            return {
                dates,
                opens: items.map((r) => r.open),
                highs: items.map((r) => r.high),
                lows: items.map((r) => r.low),
                closes: items.map((r) => r.close),
                volumes: items.map((r) => r.volume),
                records: items
            }
        },
        enabled: computed(() => !!(typeof symbol === 'function' ? symbol() : unref(symbol)))
    })

    return {
        data: computed(
            () =>
                historyQuery.data.value ?? {
                    dates: [],
                    opens: [],
                    highs: [],
                    lows: [],
                    closes: [],
                    volumes: [],
                    records: [] as PriceRecord[]
                }
        ),
        isLoading: historyQuery.isLoading,
        refetch: historyQuery.refetch
    }
}

/**
 * Counts the days with a stored price from start to end, both included. The delete of a range
 * relies on it, so it never shows an old count as current: each range is read again, and
 * isLoading covers every read. The count is 0 until the first answer.
 */
export function usePriceDayCount(
    symbol: MaybeRefOrGetter<string>,
    start: MaybeRefOrGetter<string>,
    end: MaybeRefOrGetter<string>
) {
    const countQuery = useQuery({
        queryKey: computed(() => [
            'priceHistory',
            toValue(symbol),
            'count',
            toValue(start),
            toValue(end)
        ]),
        queryFn: async () => {
            const items = await getPriceHistory(toValue(symbol), toValue(start), toValue(end), {
                real: true
            })
            return new Set(items.map((r) => r.time)).size
        },
        enabled: computed(
            () => !!toValue(start) && !!toValue(end) && toValue(end) >= toValue(start)
        ),
        staleTime: 0
    })

    return {
        count: computed(() => countQuery.data.value ?? 0),
        isLoading: countQuery.isFetching,
        isError: countQuery.isError
    }
}

export function useEpsHistory(symbol: MaybeRefOrGetter<string>) {
    const getSymbol = () => (typeof symbol === 'function' ? symbol() : unref(symbol))

    // EPS filings power the trailing-twelve-month P/E line. The series is tiny (quarterly), so we
    // fetch all of it with no date bounds — TTM then works for any selected chart range.
    const epsQuery = useQuery({
        queryKey: computed(() => ['eps', getSymbol()]),
        queryFn: () => getEpsHistory(getSymbol()),
        enabled: computed(() => !!getSymbol())
    })

    return {
        data: computed<EpsRecord[]>(() => epsQuery.data.value ?? []),
        isLoading: epsQuery.isLoading
    }
}

export function useEpsMutations(symbol: MaybeRefOrGetter<string>) {
    const queryClient = useQueryClient()

    const getSymbol = () => (typeof symbol === 'function' ? symbol() : unref(symbol))

    // Invalidate this instrument's EPS history so the EPS table and the chart's TTM P/E line
    // (both keyed on ['eps', symbol]) refresh after a create/update/delete.
    const invalidateEps = () => {
        queryClient.invalidateQueries({ queryKey: ['eps', getSymbol()] })
    }

    const createEpsMutation = useMutation({
        mutationFn: (payload: CreateEpsDTO) => createEpsApi(getSymbol(), payload),
        onSuccess: invalidateEps
    })

    const updateEpsMutation = useMutation({
        mutationFn: ({ origDate, payload }: { origDate: string; payload: CreateEpsDTO }) =>
            updateEpsApi(getSymbol(), origDate, payload),
        onSuccess: invalidateEps
    })

    const deleteEpsMutation = useMutation({
        mutationFn: (date: string) => deleteEpsApi(getSymbol(), date),
        onSuccess: invalidateEps
    })

    return {
        createEps: createEpsMutation.mutateAsync,
        updateEps: updateEpsMutation.mutateAsync,
        deleteEps: deleteEpsMutation.mutateAsync,
        isCreating: createEpsMutation.isPending,
        isUpdating: updateEpsMutation.isPending,
        isDeleting: deleteEpsMutation.isPending
    }
}

export function useMarketDataMutations(symbol: MaybeRefOrGetter<string>) {
    const queryClient = useQueryClient()

    const getSymbol = () => (typeof symbol === 'function' ? symbol() : unref(symbol))

    // Invalidate everything built from prices, so that the list view, the detail tabs, the
    // compare chart, the balances and the tax previews stay in sync after each price change.
    // The key of compareSeries holds a list of symbols, so it goes without the symbol.
    const invalidateMarketData = () => {
        const sym = getSymbol()
        const keys: unknown[][] = [
            ['priceHistory', sym],
            ['tsdbPrices', sym],
            MARKET_INSTRUMENTS_QUERY_KEY,
            ['compareSeries'],
            ['holdings-prices'],
            ['balanceReport'],
            ['account-balances'],
            ['tax-preview'],
            ['tax-entry-preview']
        ]
        for (const key of keys) invalidateAndRefetch(queryClient, key)
    }

    const createPriceMutation = useMutation({
        mutationFn: (payload: CreatePriceDTO) => createPriceApi(getSymbol(), payload),
        onSuccess: invalidateMarketData
    })

    const updatePriceMutation = useMutation({
        mutationFn: ({ origDate, payload }: { origDate: string; payload: CreatePriceDTO }) =>
            updatePriceApi(getSymbol(), origDate, payload),
        onSuccess: invalidateMarketData
    })

    const deletePriceMutation = useMutation({
        mutationFn: (date: string) => deletePriceApi(getSymbol(), date),
        onSuccess: invalidateMarketData
    })

    const importStooqMutation = useMutation({
        mutationFn: ({ file, start, end }: { file: File; start: string; end: string }) =>
            importStooqApi(getSymbol(), file, start, end),
        onSuccess: invalidateMarketData
    })

    const deletePriceRangeMutation = useMutation({
        mutationFn: ({ start, end }: { start: string; end: string }) =>
            deletePriceRangeApi(getSymbol(), start, end),
        onSuccess: invalidateMarketData
    })

    return {
        createPrice: createPriceMutation.mutateAsync,
        updatePrice: updatePriceMutation.mutateAsync,
        deletePrice: deletePriceMutation.mutateAsync,
        importStooq: importStooqMutation.mutateAsync,
        deletePriceRange: deletePriceRangeMutation.mutateAsync,
        isCreating: createPriceMutation.isPending,
        isUpdating: updatePriceMutation.isPending,
        isDeleting: deletePriceMutation.isPending,
        isImporting: importStooqMutation.isPending,
        isDeletingRange: deletePriceRangeMutation.isPending
    }
}

export function formatPrice(value: number | null | undefined): string {
    if (value == null) return '-'
    return value.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
}

export function formatVolume(value: number | null | undefined): string {
    if (value == null) return '-'
    if (value >= 1_000_000) return (value / 1_000_000).toFixed(1) + 'M'
    if (value >= 1_000) return (value / 1_000).toFixed(0) + 'K'
    return value.toString()
}

export function formatChange(value: number | null | undefined): string {
    if (value == null) return '-'
    const sign = value >= 0 ? '+' : ''
    return sign + value.toFixed(2)
}

export interface MarketInstrumentFilters {
    search: string
    types: string[]
    exchanges: string[]
}

export function filterMarketInstruments(
    instruments: MarketInstrument[],
    filters: MarketInstrumentFilters
): MarketInstrument[] {
    const search = (filters.search ?? '').trim().toLowerCase()
    return instruments.filter((inst) => {
        const matchesSearch =
            search === '' ||
            inst.symbol.toLowerCase().includes(search) ||
            inst.name.toLowerCase().includes(search)
        const matchesType = filters.types.length === 0 || filters.types.includes(inst.type)
        const matchesExchange =
            filters.exchanges.length === 0 || filters.exchanges.includes(inst.exchange)
        return matchesSearch && matchesType && matchesExchange
    })
}
