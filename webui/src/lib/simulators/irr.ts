// The internal rate of return (IRR): the yearly rate at which a series of cash flows is worth
// nothing today. It knows nothing about the simulators, so all of them share it.

export interface CashFlow {
    // Years from the start
    t: number
    // Negative for money put in, positive for money taken out
    amount: number
}

// Rates, as fractions, to look for a sign change between. Flows that change sign more than once
// can have several IRRs; the one closest to 0 is the one that means something.
const RATES = [
    -0.9999, -0.99, -0.9, -0.75, -0.5, -0.35, -0.2, -0.1, -0.05, -0.02, 0, 0.02, 0.05, 0.1, 0.2,
    0.35, 0.5, 0.75, 1, 2, 5, 10, 100, 1000
]

// The IRR in % a year. Null when no rate makes the flows worth zero: when nothing is both put in
// and taken out, or when the flows never earn back what was put in.
export function irrPct(flows: CashFlow[]): number | null {
    if (!flows.some((f) => f.amount < 0) || !flows.some((f) => f.amount > 0)) return null
    const npv = (rate: number) =>
        flows.reduce((sum, f) => sum + f.amount / Math.pow(1 + rate, f.t), 0)

    // The sign change closest to 0
    let bracket: [number, number] | null = null
    for (let i = 0; i < RATES.length - 1; i++) {
        const lo = RATES[i]
        const hi = RATES[i + 1]
        if (npv(lo) * npv(hi) > 0) continue
        const distance = Math.min(Math.abs(lo), Math.abs(hi))
        if (bracket === null || distance < Math.min(Math.abs(bracket[0]), Math.abs(bracket[1])))
            bracket = [lo, hi]
    }
    if (bracket === null) return null

    let [lo, hi] = bracket
    let fLo = npv(lo)
    for (let k = 0; k < 200 && hi - lo > 1e-12; k++) {
        const mid = (lo + hi) / 2
        const fMid = npv(mid)
        if (fLo * fMid <= 0) {
            hi = mid
        } else {
            lo = mid
            fLo = fMid
        }
    }
    return ((lo + hi) / 2) * 100
}
