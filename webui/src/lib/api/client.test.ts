import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { AxiosError, type AxiosAdapter, type AxiosResponse } from 'axios'
import { apiClient } from './client'
import { authReload } from '@/lib/authReload'

vi.mock('@/lib/authReload', () => ({
    authReload: { onUnauthorized: vi.fn() }
}))

describe('apiClient', () => {
    const originalAdapter = apiClient.defaults.adapter

    beforeEach(() => {
        vi.mocked(authReload.onUnauthorized).mockClear()
    })

    afterEach(() => {
        apiClient.defaults.adapter = originalAdapter
    })

    const failWith =
        (status?: number): AxiosAdapter =>
        (config) =>
            Promise.reject(
                new AxiosError(
                    'failed',
                    undefined,
                    config,
                    undefined,
                    status ? ({ status, config } as AxiosResponse) : undefined
                )
            )

    it('reports a 401 and still rejects the request', async () => {
        apiClient.defaults.adapter = failWith(401)

        await expect(apiClient.get('/settings')).rejects.toMatchObject({
            response: { status: 401 }
        })

        expect(authReload.onUnauthorized).toHaveBeenCalledOnce()
    })

    it.each([
        ['a network error', undefined],
        ['a 403', 403],
        ['a 500', 500],
        ['a 502', 502]
    ])('does not treat %s as signed out', async (_, status) => {
        apiClient.defaults.adapter = failWith(status)

        await expect(apiClient.get('/settings')).rejects.toBeInstanceOf(AxiosError)

        expect(authReload.onUnauthorized).not.toHaveBeenCalled()
    })

    it('passes a good answer through', async () => {
        apiClient.defaults.adapter = async (config) =>
            ({ status: 200, data: { ok: true }, config }) as AxiosResponse

        const res = await apiClient.get('/settings')

        expect(res.data).toEqual({ ok: true })
        expect(authReload.onUnauthorized).not.toHaveBeenCalled()
    })
})
