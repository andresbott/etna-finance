import { describe, it, expect } from 'vitest'
import { problemText } from './problems'
import type { ProblemCode } from '@/types/paperTrading'

const iso = (d: Date | string) => {
    const date = new Date(d)
    return [date.getFullYear(), date.getMonth() + 1, date.getDate()]
        .map((n) => String(n).padStart(2, '0'))
        .join('-')
}

describe('problemText', () => {
    it.each<[ProblemCode, string]>([
        ['deleted_instrument', 'The instrument was deleted'],
        ['no_price', 'No stored price for VWRL'],
        ['no_rate', 'No exchange rate for USD on 2023-01-01'],
        ['oversold', 'VWRL: the sell on 2023-01-01 has more shares than are held'],
        ['stale_price', 'The latest price of VWRL is from 2023-01-01'],
        ['stale_rate', 'The exchange rate of USD is old, it is from 2023-01-01']
    ])('%s', (code, want) => {
        const p = { code, instrumentId: 1, symbol: 'VWRL', currency: 'USD', date: '2023-01-01' }
        expect(problemText(p, iso)).toBe(want)
    })

    it('has no date when there is none', () => {
        const p = {
            code: 'no_rate' as const,
            instrumentId: 1,
            symbol: 'A',
            currency: 'USD',
            date: null
        }
        expect(problemText(p, iso)).toBe('No exchange rate for USD')
    })
})
