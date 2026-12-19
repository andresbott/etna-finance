import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { ref, type Ref } from 'vue'
import { AxiosError, type AxiosAdapter, type AxiosResponse } from 'axios'
import { apiClient } from '@/lib/api/client'
import { authReload } from '@/lib/authReload'
import { useUserStore } from './userStore'

vi.mock('@/lib/authReload', () => ({
    authReload: { signedOut: ref(false), onUnauthorized: vi.fn() }
}))

// The real API client runs here, with the network replaced, so that its 401 rule takes part.
describe('userStore', () => {
    const originalAdapter = apiClient.defaults.adapter
    const signedOut = authReload.signedOut as Ref<boolean>
    const network = vi.fn<AxiosAdapter>()

    beforeEach(() => {
        setActivePinia(createPinia())
        signedOut.value = false
        vi.mocked(authReload.onUnauthorized).mockReset()
        network.mockReset()
        apiClient.defaults.adapter = network
        vi.spyOn(console, 'error').mockImplementation(() => {})
    })

    afterEach(() => {
        apiClient.defaults.adapter = originalAdapter
        vi.restoreAllMocks()
    })

    const answer = (data: unknown) =>
        network.mockImplementation(
            async (config) => ({ status: 200, data, config, headers: {} }) as AxiosResponse
        )
    const fail = (status?: number) =>
        network.mockImplementation((config) =>
            Promise.reject(
                new AxiosError(
                    'failed',
                    undefined,
                    config,
                    undefined,
                    status ? ({ status, config } as AxiosResponse) : undefined
                )
            )
        )

    it('is loading until the server answers', () => {
        network.mockReturnValue(new Promise(() => {}))
        const user = useUserStore()
        void user.load()

        expect(user.status).toBe('loading')
        expect(user.subject).toBe('')
    })

    it('is ready with the subject of /me', async () => {
        answer({ subject: 'alice' })
        const user = useUserStore()

        await user.load()

        expect(user.status).toBe('ready')
        expect(user.subject).toBe('alice')
        expect(network.mock.calls[0]![0]).toMatchObject({ baseURL: '/api/v0', url: '/me' })
        expect(authReload.onUnauthorized).not.toHaveBeenCalled()
    })

    it('asks the server once, also when two callers load at the same time', async () => {
        answer({ subject: 'alice' })
        const user = useUserStore()

        await Promise.all([user.load(), user.load()])
        await user.load()

        expect(network).toHaveBeenCalledOnce()
    })

    it('stays loading after a 401 while the page reloads', async () => {
        fail(401)
        const user = useUserStore()

        await user.load()

        expect(authReload.onUnauthorized).toHaveBeenCalledOnce()
        expect(user.status).toBe('loading')
    })

    it('is signed out when the 401 remains after the reload', async () => {
        fail(401)
        vi.mocked(authReload.onUnauthorized).mockImplementation(() => {
            signedOut.value = true
        })
        const user = useUserStore()

        await user.load()

        expect(user.status).toBe('signed-out')
    })

    it.each([
        ['the login page of a proxy', '<html>Log in</html>'],
        ['an empty body', ''],
        ['no subject', {}],
        ['an empty subject', { subject: '' }]
    ])('treats a 200 with %s as a 401', async (_, body) => {
        answer(body)
        const user = useUserStore()

        await user.load()

        expect(authReload.onUnauthorized).toHaveBeenCalledOnce()
        expect(user.status).toBe('loading')
        expect(user.subject).toBe('')
    })

    it.each([
        ['no answer', undefined],
        ['a 403', 403],
        ['a 500', 500],
        ['a 502', 502]
    ])('is unreachable after %s, and does not reload', async (_, status) => {
        fail(status)
        const user = useUserStore()

        await user.load()

        expect(user.status).toBe('unreachable')
        expect(user.httpStatus).toBe(status)
        expect(authReload.onUnauthorized).not.toHaveBeenCalled()
    })

    it('becomes signed out when a later request is refused', async () => {
        answer({ subject: 'alice' })
        const user = useUserStore()
        await user.load()

        signedOut.value = true

        expect(user.status).toBe('signed-out')
    })
})
