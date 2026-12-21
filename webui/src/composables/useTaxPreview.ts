import { computed, type ComputedRef, type Ref } from 'vue'
import { useQuery, useQueries } from '@tanstack/vue-query'
import { useAccounts } from '@/composables/useAccounts'
import { listCases, type TaxEntryParams } from '@/lib/api/ToolsData'
import { getBalanceSeries, getMonthlyIncome } from '@/lib/api/report'
import type { BalancePoint } from '@/types/report'
import {
    actualIncome,
    canExtrapolate,
    computeTax,
    extrapolateIncome,
    normalizeTaxParams,
    trendValueAt,
    type TrendPoint
} from '@/lib/simulators/tax'

const TOOL_TYPE = 'tax-simulator'
const TREND_STEPS = 13

export interface TaxPreviewRow {
    id: number
    name: string
    taxedBase: number
    ratePct: number
    tax: number
    partlyUnconverted: boolean
}

interface RawBase {
    rawBase: number
    partlyUnconverted: boolean
}

const ymd = (d: Date): string => d.toISOString().slice(0, 10)

function sumOfSteps(accounts: Record<number, BalancePoint[]>, ids: number[]): BalancePoint[][] {
    const steps = Math.max(0, ...ids.map((id) => accounts?.[id]?.length ?? 0))
    const result: BalancePoint[][] = []
    for (let i = 0; i < steps; i++) {
        result.push(ids.map((id) => accounts?.[id]?.[i]).filter((p): p is BalancePoint => !!p))
    }
    return result
}

// Without extrapolation the base is today's balance (or the year end of a past year).
// With extrapolation the trend is 13 evenly spaced points over the last 12 months (not
// exact month ends), and trendValueAt projects it to the end of the year.
async function wealthBase(
    ids: number[],
    year: number,
    extrapolate: boolean,
    today: Date
): Promise<RawBase> {
    const yearEnd = new Date(Date.UTC(year, 11, 31))
    if (!extrapolate) {
        const report = await getBalanceSeries(ids, 1, '', ymd(yearEnd < today ? yearEnd : today))
        const points = sumOfSteps(report?.accounts ?? {}, ids)[0] ?? []
        return {
            rawBase: points.reduce((a, p) => a + p.mainCurrencyBalance, 0),
            partlyUnconverted: points.some((p) => p.hasUnconvertedAmounts)
        }
    }
    const start = new Date(today)
    start.setUTCMonth(start.getUTCMonth() - 12)
    const report = await getBalanceSeries(ids, TREND_STEPS, ymd(start), ymd(today))
    const accounts = report?.accounts ?? {}
    const firstId = ids.find((id) => accounts[id]?.length)
    const trend: TrendPoint[] = []
    let partlyUnconverted = false
    sumOfSteps(accounts, ids).forEach((stepPoints, i) => {
        const date = firstId === undefined ? undefined : accounts[firstId][i]?.date
        if (!date) return
        trend.push({
            date: new Date(date),
            value: stepPoints.reduce((a, p) => a + p.mainCurrencyBalance, 0)
        })
        if (stepPoints.some((p) => p.hasUnconvertedAmounts)) partlyUnconverted = true
    })
    return { rawBase: trendValueAt(trend, yearEnd), partlyUnconverted }
}

async function incomeBase(
    ids: number[],
    year: number,
    extrapolate: boolean,
    today: Date
): Promise<RawBase> {
    const months = await getMonthlyIncome(ids, `${year}-01-01`, `${year}-12-31`)
    return {
        rawBase: extrapolate ? extrapolateIncome(months, year, today) : actualIncome(months, year),
        partlyUnconverted: months.some((m) => m.hasUnconvertedAmounts)
    }
}

async function fetchRawBase(
    kind: TaxEntryParams['kind'],
    validIds: number[],
    year: number,
    extrapolate: boolean
): Promise<RawBase> {
    if (validIds.length === 0) return { rawBase: 0, partlyUnconverted: false }
    const today = new Date()
    const useExtrapolation = extrapolate && canExtrapolate(year, today)
    return kind === 'wealth'
        ? wealthBase(validIds, year, useExtrapolation, today)
        : incomeBase(validIds, year, useExtrapolation, today)
}

// The raw base of one entry being edited, for the current year. It depends only on the
// kind and the accounts, so the allowance and the rate are applied by the caller with
// computeTax and never cause a new fetch.
export function useTaxEntryPreview(kind: Ref<TaxEntryParams['kind']>, accountIds: Ref<number[]>) {
    const { accounts } = useAccounts()
    const year = new Date().getUTCFullYear()
    const extrapolated = canExtrapolate(year, new Date())

    const validIds = computed(() => {
        const known = new Set((accounts.value ?? []).flatMap((p) => p.accounts.map((a) => a.id)))
        return accountIds.value.filter((id) => known.has(id))
    })

    const query = useQuery({
        queryKey: ['tax-entry-preview', kind, validIds, year],
        queryFn: () => fetchRawBase(kind.value, validIds.value, year, true),
        enabled: computed(() => accounts.value !== undefined && validIds.value.length > 0)
    })

    return {
        hasAccounts: computed(() => validIds.value.length > 0),
        rawBase: computed(() => query.data.value?.rawBase),
        partlyUnconverted: computed(() => query.data.value?.partlyUnconverted ?? false),
        isLoading: query.isLoading,
        error: query.error,
        extrapolated
    }
}

export function useTaxPreview(year: Ref<number>, extrapolate: Ref<boolean>) {
    const { accounts } = useAccounts()
    const casesQuery = useQuery({
        queryKey: ['tool-cases', TOOL_TYPE],
        queryFn: () => listCases<TaxEntryParams>(TOOL_TYPE)
    })

    const knownIds = computed(
        () => new Set((accounts.value ?? []).flatMap((p) => p.accounts.map((a) => a.id)))
    )
    // Wait for the accounts: otherwise every id looks unknown
    const accountsReady = computed(() => accounts.value !== undefined)

    const entries = computed(() =>
        (casesQuery.data.value ?? []).map((c) => {
            const params = normalizeTaxParams(c.params)
            return {
                id: c.id,
                name: c.name,
                params,
                validIds: params.accountIds.filter((id) => knownIds.value.has(id))
            }
        })
    )

    const queries = useQueries({
        queries: computed(() =>
            entries.value.map((e) => ({
                // kind and valid ids are in the key: an edit of the entry must not reuse the cached base
                queryKey: [
                    'tax-preview',
                    e.id,
                    e.params.kind,
                    e.validIds,
                    year.value,
                    extrapolate.value
                ],
                queryFn: () =>
                    fetchRawBase(e.params.kind, e.validIds, year.value, extrapolate.value),
                enabled: accountsReady.value
            }))
        )
    })

    const rows: ComputedRef<TaxPreviewRow[]> = computed(() => {
        const result: TaxPreviewRow[] = []
        entries.value.forEach((e, i) => {
            const data = queries.value[i]?.data
            if (!data) return
            const { taxedBase, ratePct, tax } = computeTax(data.rawBase, e.params)
            result.push({
                id: e.id,
                name: e.name,
                taxedBase,
                ratePct,
                tax,
                partlyUnconverted: data.partlyUnconverted
            })
        })
        return result
    })

    const total = computed(() => rows.value.reduce((a, r) => a + r.tax, 0))
    const extrapolationAvailable = computed(() => canExtrapolate(year.value, new Date()))
    const isLoading = computed(
        () => casesQuery.isLoading.value || queries.value.some((q) => q.isLoading)
    )
    const error = computed(
        () => casesQuery.error.value ?? queries.value.find((q) => q.error)?.error ?? null
    )

    return { rows, total, extrapolationAvailable, isLoading, error }
}
