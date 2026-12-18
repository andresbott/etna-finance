import { readonly, ref } from 'vue'

// What the app does when the server answers 401. Under the auth method "proxy" this
// means that the session of the proxy ended: a reload of the page reaches its login.

const STORAGE_KEY = 'etna:auth-reload-at'
const RELOAD_WINDOW_MS = 30_000

export const reloadPage = () => window.location.reload()

/**
 * Stores the time of this reload. Returns false if the last one was less than 30 seconds
 * ago, or if the browser cannot store the time: a reload could then start a loop.
 */
function claimReload(): boolean {
    try {
        const now = Date.now()
        const last = window.sessionStorage.getItem(STORAGE_KEY)
        if (last !== null && now - Number(last) < RELOAD_WINDOW_MS) return false
        window.sessionStorage.setItem(STORAGE_KEY, String(now))
        return true
    } catch {
        return false
    }
}

export function createAuthReload(reload: () => void) {
    const signedOut = ref(false)
    let isReloading = false

    /** Call this for every 401. It reloads the page once, and then sets `signedOut`. */
    const onUnauthorized = () => {
        if (isReloading || signedOut.value) return
        if (claimReload()) {
            isReloading = true
            reload()
        } else {
            signedOut.value = true
        }
    }

    return { signedOut: readonly(signedOut), onUnauthorized }
}

export const authReload = createAuthReload(reloadPage)
