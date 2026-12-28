/** A proxy answers with an HTML page of its own, the server never does. */
const isHtml = (text: string) => /^\s*<[!a-z]/i.test(text)

const hasText = (value: unknown): value is string =>
    typeof value === 'string' && value.trim() !== ''

/**
 * Extracts a user-facing error message from an API/axios error (e.g. 4xx/5xx response body). It is never empty.
 */
export function getApiErrorMessage(err: unknown): string {
    if (err == null) return 'An error occurred'
    const anyErr = err as { response?: { data?: unknown; status?: number }; message?: unknown }
    const data = anyErr.response?.data
    if (hasText(data) && !isHtml(data)) return data
    if (typeof data === 'object' && data !== null) {
        const { message, error } = data as { message?: unknown; error?: unknown }
        if (hasText(message)) return message
        if (hasText(error)) return error
    }
    const status = anyErr.response?.status
    if (status === 400) return 'Invalid request. Please check your input.'
    if (status === 401) return 'You are not authorized.'
    if (status === 403) return 'You do not have permission.'
    if (status === 404) return 'The resource was not found.'
    if (status && status >= 500) return 'Server error. Please try again later.'
    return hasText(anyErr.message) ? anyErr.message : 'An error occurred'
}
