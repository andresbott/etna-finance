import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createAuthReload } from './authReload'

describe('authReload', () => {
    const reload = vi.fn()

    beforeEach(() => {
        vi.useFakeTimers()
        window.sessionStorage.clear()
        reload.mockReset()
    })

    afterEach(() => {
        vi.restoreAllMocks()
        vi.useRealTimers()
    })

    // A reload starts the app again, so each page load has its own instance. Only
    // sessionStorage survives.
    const loadPage = () => createAuthReload(reload)

    it('reloads the page on the first 401', () => {
        const page = loadPage()

        page.onUnauthorized()

        expect(reload).toHaveBeenCalledOnce()
        expect(page.signedOut.value).toBe(false)
    })

    it('reloads once when several requests fail at the same time', () => {
        const page = loadPage()

        page.onUnauthorized()
        page.onUnauthorized()
        page.onUnauthorized()

        expect(reload).toHaveBeenCalledOnce()
        expect(page.signedOut.value).toBe(false)
    })

    it('is signed out when the 401 remains after the reload', () => {
        loadPage().onUnauthorized()
        vi.advanceTimersByTime(29_999)

        const page = loadPage()
        page.onUnauthorized()
        page.onUnauthorized()

        expect(reload).toHaveBeenCalledOnce()
        expect(page.signedOut.value).toBe(true)
    })

    it('stays signed out without a reload, however long the page is open', () => {
        loadPage().onUnauthorized()
        const page = loadPage()
        page.onUnauthorized()

        vi.advanceTimersByTime(60 * 60 * 1000)
        page.onUnauthorized()

        expect(reload).toHaveBeenCalledOnce()
        expect(page.signedOut.value).toBe(true)
    })

    it('reloads again for a 401 that comes 30 seconds later', () => {
        loadPage().onUnauthorized()
        vi.advanceTimersByTime(30_000)

        const page = loadPage()
        page.onUnauthorized()

        expect(reload).toHaveBeenCalledTimes(2)
        expect(page.signedOut.value).toBe(false)
    })

    it('does not reload when sessionStorage is blocked', () => {
        vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => {
            throw new DOMException('blocked', 'SecurityError')
        })
        const page = loadPage()

        page.onUnauthorized()

        expect(reload).not.toHaveBeenCalled()
        expect(page.signedOut.value).toBe(true)
    })

    it('does not reload when the time cannot be stored', () => {
        vi.spyOn(window, 'sessionStorage', 'get').mockReturnValue({
            getItem: () => null,
            setItem: () => {
                throw new DOMException('full', 'QuotaExceededError')
            }
        } as unknown as Storage)
        const page = loadPage()

        page.onUnauthorized()

        expect(reload).not.toHaveBeenCalled()
        expect(page.signedOut.value).toBe(true)
    })
})
