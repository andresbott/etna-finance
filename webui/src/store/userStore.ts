import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { isAxiosError } from 'axios'
import { getMe } from '@/lib/api/Me'
import { authReload } from '@/lib/authReload'

/**
 * - loading: /me has not answered, or the page reloads after a 401
 * - ready: there is a subject
 * - signed-out: a 401 remains after the reload
 * - unreachable: no answer from the server, or an error other than 401
 */
export type IdentityStatus = 'loading' | 'ready' | 'signed-out' | 'unreachable'

export const useUserStore = defineStore('user', () => {
    const subject = ref('')
    const httpStatus = ref<number>() // of the failed request, if there was an answer
    const loadStatus = ref<Exclude<IdentityStatus, 'signed-out'>>('loading')

    // Any request can end in "signed out", not only /me.
    const status = computed<IdentityStatus>(() =>
        authReload.signedOut.value ? 'signed-out' : loadStatus.value
    )

    const fetchIdentity = async () => {
        try {
            const me = await getMe()
            if (!me.subject) {
                authReload.onUnauthorized()
                return
            }
            subject.value = me.subject
            loadStatus.value = 'ready'
        } catch (err: unknown) {
            const failed = isAxiosError(err) ? err.response?.status : undefined
            if (failed === 401) return // the API client applied the 401 rule
            console.error('Failed to load the identity:', err)
            httpStatus.value = failed
            loadStatus.value = 'unreachable'
        }
    }

    let loading: Promise<void> | undefined
    /** Loads the identity once per page load. It never rejects: read `status`. */
    const load = () => (loading ??= fetchIdentity())

    return { subject, status, httpStatus, load }
})
