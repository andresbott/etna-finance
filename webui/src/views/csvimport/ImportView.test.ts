import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, type DOMWrapper } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import FileInput from '@/components/common/FileInput.vue'
import { parseCSV, submitImport } from '@/lib/api/CsvImport'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { ParsedRow } from '@/types/csvimport'
import ImportView from './ImportView.vue'
import source from './ImportView.vue?raw'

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
const newRow: ParsedRow = {
    ...row,
    rowNumber: 5,
    description: 'LIDL',
    categoryId: 4,
    categoryConflict: undefined
}

/** Whether the row is ticked, or undefined for a row without a checkbox. */
const isTicked = (tr: DOMWrapper<Element>) => {
    const checkbox = tr.find<HTMLInputElement>('input[type="checkbox"]')
    return checkbox.exists() ? checkbox.element.checked : undefined
}

/** Mounts the page with the rows that the upload dialog passes, or without rows to start with the upload. */
async function mountView(rows?: ParsedRow[]) {
    window.history.replaceState(rows ? { parsedRows: JSON.stringify(rows) } : null, '')
    const queryClient = createTestQueryClient()
    const wrapper = mount(ImportView, {
        global: {
            plugins: [PrimeVue, ToastService, createPinia(), [VueQueryPlugin, { queryClient }]],
            directives: { tooltip: {} }
        }
    })
    await flushPromises()
    const button = (label: string) => wrapper.findAll('button').find((b) => b.text() === label)!
    const summary = () => wrapper.findAll('.summary-item').map((item) => item.text())
    return { wrapper, button, summary, queryClient }
}

describe('ImportView', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        vi.mocked(submitImport).mockResolvedValue({ created: 1 })
    })
    afterEach(() => {
        vi.unstubAllGlobals()
        window.history.replaceState(null, '')
    })

    it('counts each row once and ticks only the new rows', async () => {
        const { wrapper, button, summary } = await mountView([
            row,
            { ...row, rowNumber: 3, isDuplicate: true },
            { ...row, rowNumber: 4, isDuplicate: true, error: 'invalid date' },
            newRow
        ])
        expect(summary()).toEqual(['1 new', '1 duplicates', '1 conflict', '1 errors'])

        const rows = wrapper.findAll('tbody tr')
        expect(rows.map((r) => r.find('.status-badge').text())).toEqual([
            'Conflict',
            'Duplicate',
            'Error',
            'New'
        ])
        expect(rows.map((r) => r.text().includes(row.categoryConflict!))).toEqual([
            true,
            true,
            true,
            false
        ])
        expect(rows.map(isTicked)).toEqual([false, false, undefined, true])

        await button('Import Selected (1)').trigger('click')
        await flushPromises()
        expect(submitImport).toHaveBeenCalledWith(5, [newRow])
    })

    it('takes its colors from the theme variables, which main.ts prefixes with c', () => {
        const colors = [...source.matchAll(/var\((--[a-z-]*)(?:red|green|yellow|blue)-\d+\)/g)]

        expect(colors).not.toHaveLength(0)
        expect(new Set(colors.map((match) => match[1]))).toEqual(new Set(['--c-']))
    })

    it('counts the conflicts only when there are some', async () => {
        const several = await mountView([row, { ...row, rowNumber: 3 }])
        expect(several.summary()).toContain('2 conflicts')
        expect((await mountView([newRow])).summary()).toEqual(['1 new', '0 duplicates', '0 errors'])
    })

    it('imports a conflict that the user ticks', async () => {
        const { wrapper, button } = await mountView([row])
        expect(button('Import Selected (0)').attributes('disabled')).toBeDefined()

        await wrapper.find('tbody input[type="checkbox"]').setValue(true)
        await button('Import Selected (1)').trigger('click')
        await flushPromises()
        expect(submitImport).toHaveBeenCalledWith(5, [row])
    })

    // When the answer is lost, the server can still have saved the rows
    it.each([
        ['an import', () => Promise.resolve({ created: 1 })],
        ['a failed import', () => Promise.reject(new Error('row 3 failed'))]
    ])('reads the entries and the balances again after %s', async (_, answer) => {
        vi.mocked(submitImport).mockImplementation(answer)
        const { button, queryClient } = await mountView([newRow])
        const keys = [
            ['entries', '2026-01-01', '2026-01-31'],
            ['entries-count'],
            ['account-balances', [5]],
            ['balanceReport', 5],
            ['tax-preview', 1],
            ['tax-entry-preview', 'wealth']
        ]
        for (const key of keys) queryClient.setQueryData(key, {})

        await button('Import Selected (1)').trigger('click')
        await flushPromises()
        const stale = keys.filter((key) => queryClient.getQueryState(key)?.isInvalidated)
        expect(stale).toEqual(keys)
    })

    it('leaves a conflict unticked after an upload in the page', async () => {
        vi.mocked(parseCSV).mockResolvedValue({ rows: [row, newRow] })
        const { wrapper, button } = await mountView()
        wrapper.findComponent(FileInput).vm.$emit('update:modelValue', new File(['x'], 'a.csv'))
        await flushPromises()
        await button('Parse').trigger('click')
        await flushPromises()
        expect(wrapper.findAll('tbody tr').map(isTicked)).toEqual([false, true])
    })
})
