import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import { submitImport } from '@/lib/api/CsvImport'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { ParsedRow } from '@/types/csvimport'
import ImportView from './ImportView.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({
    useRouter: () => ({ push }),
    useRoute: () => ({ params: { accountId: '5' } })
}))
vi.mock('@/lib/api/CsvImport', () => ({ parseCSV: vi.fn(), submitImport: vi.fn() }))
vi.mock('@/lib/api/Category', () => ({
    getIncomeCategories: () => Promise.resolve([]),
    getExpenseCategories: () => Promise.resolve([])
}))
vi.mock('@/composables/useAccounts', () => ({ useAccounts: () => ({ accounts: { value: [] } }) }))

enableAutoUnmount(afterEach)

const row: ParsedRow = {
    rowNumber: 2,
    date: '2026-01-02',
    description: 'AMAZON PRIME',
    amount: -5,
    type: 'expense',
    categoryId: 0,
    categoryConflict: 'Matches Shopping (AMAZON) and Subscriptions (AMAZON PRIME)',
    isDuplicate: false
}

describe('ImportView', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        window.history.replaceState({ parsedRows: JSON.stringify([row]) }, '')
        vi.mocked(submitImport).mockResolvedValue({ created: 1 })
    })
    afterEach(() => {
        vi.unstubAllGlobals()
        window.history.replaceState(null, '')
    })

    it('shows a category conflict and still imports the row', async () => {
        const wrapper = mount(ImportView, {
            global: {
                plugins: [
                    PrimeVue,
                    ToastService,
                    createPinia(),
                    [VueQueryPlugin, { queryClient: createTestQueryClient() }]
                ],
                directives: { tooltip: {} }
            }
        })
        await flushPromises()
        expect(wrapper.text()).toContain(row.categoryConflict)
        expect(wrapper.text()).toContain('1 new')

        const button = wrapper.findAll('button').find((b) => b.text() === 'Import Selected (1)')!
        await button.trigger('click')
        await flushPromises()
        expect(submitImport).toHaveBeenCalledWith(5, [row])
    })
})
