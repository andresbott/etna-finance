import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import { categoryRulesPreview, categoryRulesSubmit } from '@/lib/api/CsvImport'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { ReapplyRow } from '@/types/csvimport'
import ReapplyRulesView from './ReapplyRulesView.vue'
import source from './ReapplyRulesView.vue?raw'

const push = vi.fn()
const route = { query: {} as Record<string, string> }
vi.mock('vue-router', () => ({ useRouter: () => ({ push }), useRoute: () => route }))
vi.mock('@/lib/api/CsvImport', () => ({
    categoryRulesPreview: vi.fn(),
    categoryRulesSubmit: vi.fn()
}))

vi.mock('@/lib/api/Category', () => ({
    getIncomeCategories: () => Promise.resolve([]),
    getExpenseCategories: () => Promise.resolve([{ id: 4, name: 'Food', patterns: [] }])
}))

enableAutoUnmount(afterEach)

const conflictText = 'Matches Shopping (AMAZON) and Subscriptions (AMAZON PRIME)'

const makeRow = (overrides: Partial<ReapplyRow>): ReapplyRow => ({
    transactionId: 1,
    transactionType: 'expense',
    description: 'LIDL',
    date: '2026-01-02',
    amount: 5,
    accountId: 1,
    accountName: 'Bank',
    currentCategoryId: 0,
    currentCategoryName: '',
    newCategoryId: 4,
    newCategoryName: 'Food',
    changed: true,
    ...overrides
})
const conflict = (transactionId: number) =>
    makeRow({
        transactionId,
        description: 'AMAZON PRIME',
        newCategoryId: 0,
        newCategoryName: '',
        changed: false,
        conflict: conflictText
    })

async function mountView(rows: ReapplyRow[]) {
    vi.mocked(categoryRulesPreview).mockResolvedValue(rows)
    const queryClient = createTestQueryClient()
    const wrapper = mount(ReapplyRulesView, {
        global: {
            plugins: [PrimeVue, ToastService, createPinia(), [VueQueryPlugin, { queryClient }]],
            directives: { tooltip: {} }
        }
    })
    await flushPromises()
    const button = (label: string) => wrapper.findAll('button').find((b) => b.text() === label)!
    return { wrapper, button, queryClient, summary: () => wrapper.find('.summary-bar').text() }
}

describe('ReapplyRulesView', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        route.query = {}
        vi.mocked(categoryRulesSubmit).mockResolvedValue({ updated: 1 })
    })
    afterEach(() => {
        vi.unstubAllGlobals()
        window.history.replaceState(null, '')
    })

    it('shows a conflict that cannot be selected', async () => {
        const { wrapper, button, summary } = await mountView([
            conflict(2),
            makeRow({ transactionId: 1 })
        ])
        const [first, second] = wrapper.findAll('tbody tr')
        expect(first.text()).toContain(conflictText)
        expect(first.find('input[type="checkbox"]').exists()).toBe(false)
        expect(second.find('input[type="checkbox"]').exists()).toBe(true)
        expect(summary()).toContain('1 to update')
        expect(summary()).toMatch(/1 conflict$/)

        await button('Apply Selected (1)').trigger('click')
        await flushPromises()
        expect(categoryRulesSubmit).toHaveBeenCalledWith([
            { transactionId: 1, transactionType: 'expense', newCategoryId: 4 }
        ])
        expect(push).toHaveBeenCalledWith('/settings/categories')
    })

    it('takes its colors from the theme variables, which main.ts prefixes with c', () => {
        const colors = [...source.matchAll(/var\((--[a-z-]*)(?:red|green|yellow|blue)-\d+\)/g)]

        expect(colors).not.toHaveLength(0)
        expect(new Set(colors.map((match) => match[1]))).toEqual(new Set(['--c-']))
    })

    it('counts the conflicts', async () => {
        expect((await mountView([conflict(1), conflict(2)])).summary()).toContain('2 conflicts')
        expect((await mountView([makeRow({})])).summary()).not.toContain('conflict')
    })

    // When the answer is lost, the server can still have saved the rows
    it.each([
        ['an update', () => Promise.resolve({ updated: 1 })],
        ['a failed update', () => Promise.reject(new Error('row 3 failed'))]
    ])('reads the entries again after %s', async (_, answer) => {
        vi.mocked(categoryRulesSubmit).mockImplementation(answer)
        const { button, queryClient } = await mountView([makeRow({})])
        const key = ['entries', '2026-01-01', '2026-01-31']
        queryClient.setQueryData(key, {})

        await button('Apply Selected (1)').trigger('click')
        await flushPromises()
        expect(queryClient.getQueryState(key)?.isInvalidated).toBe(true)
    })

    it('previews all rules, or only those of the category in the address', async () => {
        const all = await mountView([])
        expect(categoryRulesPreview).toHaveBeenLastCalledWith({})
        expect(all.wrapper.find('h2').text()).toBe('Re-apply Category Rules')

        route.query = { categoryId: '4' }
        const one = await mountView([])
        expect(categoryRulesPreview).toHaveBeenLastCalledWith({ categoryId: 4 })
        expect(one.wrapper.find('h2').text()).toBe('Re-apply Category Rules: Food')
    })

    it('previews only the ad-hoc rule that the dialog passes', async () => {
        const adhocRule = { categoryId: 4, pattern: 'lidl', isRegex: false }
        window.history.replaceState({ adhocRule }, '')
        await mountView([])
        expect(categoryRulesPreview).toHaveBeenCalledExactlyOnceWith({ adhocRule })
    })

    it('says that nothing needs an update', async () => {
        const { wrapper } = await mountView([])
        expect(wrapper.find('tbody').text()).toBe('Nothing to update')
    })

    it('shows a failed preview in the page and tries again', async () => {
        vi.mocked(categoryRulesPreview).mockRejectedValueOnce(new Error('no connection'))
        const { wrapper, button } = await mountView([makeRow({})])
        expect(wrapper.find('[role="alert"]').text()).toContain(
            'Failed to load preview: no connection'
        )
        expect(wrapper.find('table').exists()).toBe(false)

        await button('Retry').trigger('click')
        await flushPromises()
        expect(wrapper.find('[role="alert"]').exists()).toBe(false)
        expect(wrapper.find('tbody').text()).toContain('LIDL')
    })

    it('shows a failed preview whose answer has no text', async () => {
        vi.mocked(categoryRulesPreview).mockRejectedValueOnce({
            response: { status: 502, data: '' }
        })
        const { wrapper, button } = await mountView([])
        expect(wrapper.find('[role="alert"]').text()).toContain(
            'Failed to load preview: Server error. Please try again later.'
        )
        expect(button('Retry').exists()).toBe(true)
    })

    it('goes back to the page that opened it', async () => {
        await (await mountView([])).button('Cancel').trigger('click')
        expect(push).toHaveBeenLastCalledWith('/settings/categories')

        route.query = { redirect: '/entries/5' }
        await (await mountView([])).button('Cancel').trigger('click')
        expect(push).toHaveBeenLastCalledWith('/entries/5')
    })
})
