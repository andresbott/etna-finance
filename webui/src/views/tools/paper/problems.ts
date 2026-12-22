import { parseLocalDate } from '@/utils/date'
import type { PaperProblem } from '@/types/paperTrading'

/** Says in plain words why a number is missing or old. */
export function problemText(p: PaperProblem, formatDate: (d: Date) => string): string {
    const date = p.date ? formatDate(parseLocalDate(p.date)) : ''
    switch (p.code) {
        case 'deleted_instrument':
            return 'The instrument was deleted'
        case 'no_price':
            return `No stored price for ${p.symbol}`
        case 'no_rate':
            return `No exchange rate for ${p.currency}${date && ` on ${date}`}`
        case 'oversold':
            return `${p.symbol}: the sell on ${date} has more shares than are held`
        case 'stale_price':
            return `The latest price of ${p.symbol} is from ${date}`
        case 'stale_rate':
            return `The exchange rate of ${p.currency} is old, it is from ${date}`
    }
}
