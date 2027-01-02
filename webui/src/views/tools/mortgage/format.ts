// How the mortgage pages write an amount: whole numbers for totals, cents for payments
export function formatAmount(value: number, decimals = 0): string {
    return new Intl.NumberFormat('en-US', {
        minimumFractionDigits: decimals,
        maximumFractionDigits: decimals
    }).format(value)
}
