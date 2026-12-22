import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { renderComposable } from '@/test/helpers'

vi.mock('@/lib/api/Portfolio', () => ({ getLots: vi.fn().mockResolvedValue([]) }))

import { getLots } from '@/lib/api/Portfolio'
import { useLots } from './useLots'

describe('useLots', () => {
    let unmount: (() => void) | undefined
    beforeEach(() => vi.clearAllMocks())
    afterEach(() => unmount?.())

    it('reads the lots in the shares of the form date', async () => {
        const r = renderComposable(() => useLots(ref(1), ref(2), ref('2024-06-01')))
        unmount = r.unmount
        await flushPromises()

        expect(getLots).toHaveBeenCalledWith(1, 2, '2024-06-01', '2024-06-01')
    })
})
