import { describe, it, expect } from 'vitest'
import type { StooqPreview } from '@/lib/api/MarketData'
import {
    axisDays,
    barSegments,
    clampHandles,
    countNewDays,
    handlesToRange,
    importBounds,
    rangeToHandles,
    tickerMatches,
    type Handles
} from './stooqRange'

// The file has 7 days. The retention starts on 01-05, 01-07 has a price, and the days 01-08
// (missing in the file) and 01-14 (after its end) have a price too.
function makePreview(overrides: Partial<StooqPreview> = {}): StooqPreview {
    return {
        ticker: 'ADBE.US',
        first: '2026-01-02',
        last: '2026-01-13',
        retentionStart: '2026-01-05',
        splits: [],
        skippedSplits: [],
        days: [
            { date: '2026-01-02', exists: false },
            { date: '2026-01-05', exists: false },
            { date: '2026-01-06', exists: false },
            { date: '2026-01-07', exists: true },
            { date: '2026-01-09', exists: false },
            { date: '2026-01-12', exists: false },
            { date: '2026-01-13', exists: false }
        ],
        existingOutside: ['2026-01-08', '2026-01-14'],
        samples: [],
        errors: [],
        errorCount: 0,
        ...overrides
    }
}

const AXIS = [
    '2026-01-02',
    '2026-01-05',
    '2026-01-06',
    '2026-01-07',
    '2026-01-08',
    '2026-01-09',
    '2026-01-12',
    '2026-01-13',
    '2026-01-14'
]

describe('axisDays', () => {
    it('is the sorted union of the file days and the existing days outside the file', () => {
        expect(axisDays(makePreview())).toEqual(AXIS)
    })
})

describe('importBounds', () => {
    it('goes from the first day inside the retention to the last file day', () => {
        expect(importBounds(makePreview())).toEqual({ min: '2026-01-05', max: '2026-01-13' })
    })

    it('takes the next file day when the file lacks the retention start', () => {
        const bounds = importBounds(makePreview({ retentionStart: '2026-01-03' }))
        expect(bounds).toEqual({ min: '2026-01-05', max: '2026-01-13' })
    })

    it('is null for a file older than the retention', () => {
        expect(importBounds(makePreview({ retentionStart: '2026-01-14' }))).toBeNull()
    })
})

describe('countNewDays', () => {
    const { days } = makePreview()

    it('counts the file days without a price, both ends included', () => {
        expect(countNewDays(days, '2026-01-05', '2026-01-13')).toBe(5)
        expect(countNewDays(days, '2026-01-06', '2026-01-09')).toBe(2)
    })

    it('ignores the existing days', () => {
        expect(countNewDays(days, '2026-01-07', '2026-01-08')).toBe(0)
        expect(countNewDays(days, '2026-01-14', '2026-01-14')).toBe(0)
    })
})

describe('barSegments', () => {
    it('draws all four kinds and merges neighbours of the same kind', () => {
        expect(barSegments(makePreview(), '2026-01-06', '2026-01-12')).toEqual([
            { kind: 'blocked', from: '2026-01-02', to: '2026-01-02', days: 1 },
            { kind: 'skipped', from: '2026-01-05', to: '2026-01-05', days: 1 },
            { kind: 'import', from: '2026-01-06', to: '2026-01-06', days: 1 },
            { kind: 'existing', from: '2026-01-07', to: '2026-01-08', days: 2 },
            { kind: 'import', from: '2026-01-09', to: '2026-01-12', days: 2 },
            { kind: 'skipped', from: '2026-01-13', to: '2026-01-13', days: 1 },
            { kind: 'existing', from: '2026-01-14', to: '2026-01-14', days: 1 }
        ])
    })

    it('draws an existing day before the retention as existing', () => {
        const p = makePreview({
            days: [{ date: '2026-01-02', exists: true }],
            existingOutside: []
        })
        expect(barSegments(p, '2026-01-02', '2026-01-02')).toEqual([
            { kind: 'existing', from: '2026-01-02', to: '2026-01-02', days: 1 }
        ])
    })

    it('keeps a day before the retention blocked when the range covers it', () => {
        expect(barSegments(makePreview(), '2026-01-02', '2026-01-13')[0]).toEqual({
            kind: 'blocked',
            from: '2026-01-02',
            to: '2026-01-02',
            days: 1
        })
    })

    it('draws only the given days of the axis', () => {
        expect(barSegments(makePreview(), '2026-01-06', '2026-01-07', AXIS.slice(2, 4))).toEqual([
            { kind: 'import', from: '2026-01-06', to: '2026-01-06', days: 1 },
            { kind: 'existing', from: '2026-01-07', to: '2026-01-07', days: 1 }
        ])
    })

    it('has widths that add up to the axis', () => {
        const p = makePreview()
        const total = barSegments(p, '2026-01-06', '2026-01-12').reduce((n, s) => n + s.days, 0)
        expect(total).toBe(axisDays(p).length)
    })
})

describe('rangeToHandles and handlesToRange', () => {
    it('convert a range to the edges around its days, and back', () => {
        expect(rangeToHandles(AXIS, '2026-01-06', '2026-01-12')).toEqual([2, 7])
        expect(handlesToRange(AXIS, [2, 7])).toEqual(['2026-01-06', '2026-01-12'])
    })

    it('cover the whole axis with 0 and its length', () => {
        expect(rangeToHandles(AXIS, '2026-01-02', '2026-01-14')).toEqual([0, 9])
        expect(handlesToRange(AXIS, [0, 9])).toEqual(['2026-01-02', '2026-01-14'])
    })

    it('keep a range of one day one day wide', () => {
        expect(rangeToHandles(AXIS, '2026-01-06', '2026-01-06')).toEqual([2, 3])
        expect(handlesToRange(AXIS, [2, 3])).toEqual(['2026-01-06', '2026-01-06'])
    })

    it('sit on the edges of the import segment', () => {
        const p = makePreview({ existingOutside: ['2026-01-14'] })
        const axis = axisDays(p)
        const segments = barSegments(p, '2026-01-09', '2026-01-12')
        const index = segments.findIndex((s) => s.kind === 'import')
        const left = segments.slice(0, index).reduce((n, s) => n + s.days, 0)

        expect(rangeToHandles(axis, '2026-01-09', '2026-01-12')).toEqual([
            left,
            left + segments[index].days
        ])
    })
})

describe('clampHandles', () => {
    // the importable days have the edges 1 to 8
    const bounds = { min: '2026-01-05', max: '2026-01-13' }
    const clamp = (current: Handles, next: Handles) => clampHandles(AXIS, bounds, current, next)

    it('moves and rounds one handle', () => {
        expect(clamp([1, 8], [2.6, 8])).toEqual([3, 8])
        expect(clamp([1, 8], [1, 5.4])).toEqual([1, 5])
    })

    it('stops at both bounds', () => {
        expect(clamp([3, 6], [0, 6])).toEqual([1, 6])
        expect(clamp([3, 6], [3, 9])).toEqual([3, 8])
    })

    it('never lets the handles meet or cross', () => {
        expect(clamp([3, 6], [6, 6])).toEqual([5, 6])
        expect(clamp([3, 6], [8, 6])).toEqual([5, 6])
        expect(clamp([3, 6], [3, 3])).toEqual([3, 4])
        expect(clamp([3, 6], [3, 1])).toEqual([3, 4])
    })

    it('returns a new array when nothing moved', () => {
        const current: Handles = [3, 6]
        const result = clamp(current, [3, 6])
        expect(result).toEqual([3, 6])
        expect(result).not.toBe(current)
    })
})

describe('tickerMatches', () => {
    it.each([
        ['ADBE.US', 'ADBE', true],
        ['adbe.us', 'ADBE', true],
        ['ADBE.US', 'adbe', true],
        ['BRK.B.US', 'BRK.B', true],
        ['ADBE', 'ADBE', true],
        ['MSFT.US', 'ADBE', false],
        ['BRK.B.US', 'BRK', false],
        ['SAP.DE', 'SAP.DE', true],
        ['SAP.DE', 'SAP', true],
        ['BRK-B.US', 'BRK.B', true],
        ['BRK-B.US', 'BRK-B', true],
        ['SAP.DE', 'SAP.US', false]
    ])('%s on %s gives %s', (fileTicker, symbol, expected) => {
        expect(tickerMatches(fileTicker, symbol)).toBe(expected)
    })
})
