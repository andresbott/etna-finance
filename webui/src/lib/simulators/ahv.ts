// AHV (Swiss first pillar) constants and formulas. The values are those of 2026 and need a check
// every year against the official tables (Skala 44) and the leaflet 2.03.

// Minimum monthly full pension, in CHF
export const AHV_MIN_MONTHLY = 1260
// Contribution years of a full pension
export const AHV_FULL_YEARS = 44
// The pension starts at this age; early and late start are not covered
export const PENSION_START_AGE = 65

// Monthly pension of a single person in today's CHF. averageIncome is the determining average
// yearly income, and contributionYears is capped to 0-44 for the partial pension.
export function ahvMonthlyPension(averageIncome: number, contributionYears: number): number {
    const min = AHV_MIN_MONTHLY
    const income = averageIncome
    let full: number
    if (income <= 12 * min) {
        full = min
    } else if (income <= 36 * min) {
        full = 0.74 * min + (13 / 600) * income
    } else if (income < 72 * min) {
        full = 1.04 * min + (8 / 600) * income
    } else {
        full = 2 * min
    }
    const years = Math.min(AHV_FULL_YEARS, Math.max(0, contributionYears))
    return (full * years) / AHV_FULL_YEARS
}

const NON_EMPLOYED_MIN = 530
const NON_EMPLOYED_MAX = 26_500
const NON_EMPLOYED_STEP = 50_000
const NON_EMPLOYED_LOW_BASE = 350_000
const NON_EMPLOYED_MID_BASE = 1_750_000
const NON_EMPLOYED_LOW_START = 636
const NON_EMPLOYED_LOW_STEP = 106
const NON_EMPLOYED_MID_START = 3604
const NON_EMPLOYED_HIGH_STEP = 159

// Yearly AHV/IV/EO contribution of a non-employed person for a base (wealth plus 20 times the
// yearly pension income). Source: AHV leaflet 2.03, Stand 1.1.2026; the administration-cost
// surcharge of the compensation office is excluded. Check the constants every year.
export function ahvNonEmployedContribution(base: number): number {
    if (base < NON_EMPLOYED_LOW_BASE) return NON_EMPLOYED_MIN
    if (base <= NON_EMPLOYED_MID_BASE) {
        const steps = Math.floor((base - NON_EMPLOYED_LOW_BASE) / NON_EMPLOYED_STEP)
        return NON_EMPLOYED_LOW_START + NON_EMPLOYED_LOW_STEP * steps
    }
    const steps = Math.floor((base - NON_EMPLOYED_MID_BASE) / NON_EMPLOYED_STEP)
    return Math.min(NON_EMPLOYED_MAX, NON_EMPLOYED_MID_START + NON_EMPLOYED_HIGH_STEP * steps)
}
