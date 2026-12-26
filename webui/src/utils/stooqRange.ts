import type { StooqDay, StooqPreview } from '@/lib/api/MarketData'

// The range logic of the Stooq import. Dates are YYYY-MM-DD strings, which sort by date.

export type SegmentKind = 'skipped' | 'import' | 'existing' | 'blocked'

export interface Segment {
    kind: SegmentKind
    from: string
    to: string
    days: number
}

export interface ImportBounds {
    min: string
    max: string
}

/** Edges between the days of the axis, from 0 to its length: days i to j have [i, j + 1]. */
export type Handles = [number, number]

/** The one scale of the bar and the slider: the file days and the existing days outside it. */
export function axisDays(p: StooqPreview): string[] {
    return [...new Set([...p.days.map((d) => d.date), ...p.existingOutside])].sort()
}

/** The first and the last file day inside the retention, or null when there is none. */
export function importBounds(p: StooqPreview): ImportBounds | null {
    const days = p.days.filter((d) => d.date >= p.retentionStart)
    if (days.length === 0) return null
    return { min: days[0].date, max: days[days.length - 1].date }
}

export function countNewDays(days: StooqDay[], start: string, end: string): number {
    return days.filter((d) => !d.exists && d.date >= start && d.date <= end).length
}

/** The segments of the given days of the axis, which are all of them by default. */
export function barSegments(
    p: StooqPreview,
    start: string,
    end: string,
    days: string[] = axisDays(p)
): Segment[] {
    const existing = new Set(p.existingOutside)
    for (const d of p.days) if (d.exists) existing.add(d.date)

    const kindOf = (date: string): SegmentKind => {
        if (existing.has(date)) return 'existing'
        if (date < p.retentionStart) return 'blocked'
        return date >= start && date <= end ? 'import' : 'skipped'
    }

    const segments: Segment[] = []
    for (const date of days) {
        const kind = kindOf(date)
        const last = segments[segments.length - 1]
        if (last?.kind === kind) {
            last.to = date
            last.days++
        } else {
            segments.push({ kind, from: date, to: date, days: 1 })
        }
    }
    return segments
}

export function rangeToHandles(axis: string[], start: string, end: string): Handles {
    return [axis.indexOf(start), axis.indexOf(end) + 1]
}

export function handlesToRange(axis: string[], handles: Handles): [string, string] {
    return [axis[handles[0]], axis[handles[1] - 1]]
}

/**
 * Rounds the handle that moved and keeps it inside the bounds and at least one day away from
 * the other one. The result is always a new array.
 */
export function clampHandles(
    axis: string[],
    bounds: ImportBounds,
    current: Handles,
    next: Handles
): Handles {
    const [first, last] = rangeToHandles(axis, bounds.min, bounds.max)
    const clamp = (value: number, min: number, max: number) =>
        Math.min(Math.max(Math.round(value), min), max)

    let [start, end] = current
    if (next[0] !== start) start = clamp(next[0], first, end - 1)
    if (next[1] !== end) end = clamp(next[1], start + 1, last)
    return [start, end]
}

/**
 * Compares the symbol with the file ticker, with and without its market suffix (SAP.DE is SAP.DE
 * and SAP). The case does not count, and a dash is a dot (BRK-B is BRK.B).
 */
export function tickerMatches(fileTicker: string, symbol: string): boolean {
    const normalize = (ticker: string) => ticker.toLowerCase().replaceAll('-', '.')
    const withoutSuffix = fileTicker.replace(/\.[a-z]{2}$/i, '')
    return [fileTicker, withoutSuffix].map(normalize).includes(normalize(symbol))
}
