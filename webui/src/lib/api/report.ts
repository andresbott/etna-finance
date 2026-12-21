import { apiClient } from '@/lib/api/client'
import type { BalanceReport, MonthlyIncomePoint } from '@/types/report'

export const getBalanceReport = async (
    accountIds: number[],
    steps: number,
    startDate: string
): Promise<BalanceReport> => {
    const idsParam = accountIds.join(',')
    const { data } = await apiClient.get<BalanceReport>(
        `/fin/report/balance?accountIds=${idsParam}&steps=${steps}&startDate=${startDate}`
    )

    return data
}

/**
 * Balance steps of many accounts between two dates (YYYY-MM-DD; startDate may be empty).
 */
export const getBalanceSeries = async (
    accountIds: number[],
    steps: number,
    startDate: string,
    endDate: string
): Promise<BalanceReport> => {
    const params = new URLSearchParams({
        accountIds: accountIds.join(','),
        steps: String(steps),
        endDate
    })
    if (startDate) params.set('startDate', startDate)
    const { data } = await apiClient.get<BalanceReport>(`/fin/report/balance?${params}`)
    return data
}

/**
 * Income per month of the given accounts, every month of the range (zero-filled).
 * @param startDate - YYYY-MM-DD
 * @param endDate - YYYY-MM-DD
 */
export const getMonthlyIncome = async (
    accountIds: number[],
    startDate: string,
    endDate: string
): Promise<MonthlyIncomePoint[]> => {
    const params = new URLSearchParams({
        accountIds: accountIds.join(','),
        startDate,
        endDate
    })
    const { data } = await apiClient.get<{ months: MonthlyIncomePoint[] }>(
        `/fin/report/income-monthly?${params}`
    )
    return data?.months ?? []
}

/**
 * Current balance for many accounts in a single request, each in the account's own currency.
 * Returns a map of accountId -> balance (0 when an account has no data).
 * @param accountIds - Account IDs to fetch balances for
 * @param date - YYYY-MM-DD; balance is computed up to and including this date
 */
export const getAccountBalances = async (
    accountIds: number[],
    date: string
): Promise<Record<number, number>> => {
    const result: Record<number, number> = {}
    if (accountIds.length === 0) return result

    const idsParam = accountIds.join(',')
    const { data } = await apiClient.get<BalanceReport>(
        `/fin/report/balance?accountIds=${idsParam}&steps=1&endDate=${date}`
    )

    for (const id of accountIds) {
        result[id] = data?.accounts?.[id]?.[0]?.nativeBalance ?? 0
    }
    return result
}

/**
 * Balance of one account in its own currency, up to and including the given date (YYYY-MM-DD).
 */
export const getAccountBalance = async (accountId: number, date: string): Promise<number> => {
    const { data } = await apiClient.get<BalanceReport>(
        `/fin/report/balance?accountIds=${accountId}&steps=1&endDate=${date}`
    )

    // Extract the balance for the specific account at the given date
    const accountData = data?.accounts?.[accountId]
    if (!accountData || accountData.length === 0) {
        return 0
    }

    // Return the native balance from the first (and only) entry
    return accountData[0]?.nativeBalance ?? 0
}

/**
 * Income/expense report for the given date range.
 * @param startDate - YYYY-MM-DD
 * @param endDate - YYYY-MM-DD
 */
export const getIncomeExpenseReport = async (
    startDate: string,
    endDate: string
): Promise<Record<string, unknown>[]> => {
    const params = new URLSearchParams({ startDate, endDate })
    const { data } = await apiClient.get(`/fin/report/income-expense?${params}`)
    return data ?? []
}
