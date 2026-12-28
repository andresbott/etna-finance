import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import {
    deleteExpenseCategory,
    deleteIncomeCategory,
    getExpenseCategories,
    getIncomeCategories
} from '@/lib/api/Category'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { Category } from '@/types/category'
import CategoryDialog from './dialogs/CategoryDialog.vue'
import CategoryTreeTable from './CategoryTreeTable.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({
    useRouter: () => ({ push }),
    useRoute: () => ({ fullPath: '/settings/categories/expense' })
}))
vi.mock('@/lib/api/Category', () => ({
    getIncomeCategories: vi.fn(),
    createIncomeCategory: vi.fn(),
    updateIncomeCategory: vi.fn(),
    deleteIncomeCategory: vi.fn(),
    getExpenseCategories: vi.fn(),
    createExpenseCategory: vi.fn(),
    updateExpenseCategory: vi.fn(),
    deleteExpenseCategory: vi.fn()
}))

enableAutoUnmount(afterEach)

const pattern = (text: string) => ({ pattern: text, isRegex: false })
const food: Category = {
    id: 1,
    name: 'Food',
    description: 'What we eat',
    patterns: [pattern('LIDL'), pattern('ALDI')]
}
const lunch: Category = { id: 2, parentId: 1, name: 'Lunch', patterns: [] }
const salary: Category = { id: 3, name: 'Salary', patterns: [] }

async function mountTable(type: 'income' | 'expense' = 'expense') {
    const queryClient = createTestQueryClient()
    const wrapper = mount(CategoryTreeTable, {
        props: { type },
        global: {
            plugins: [PrimeVue, createPinia(), [VueQueryPlugin, { queryClient }]],
            directives: {
                tooltip: (el: HTMLElement, { value }) => {
                    el.dataset.tooltip = value ?? ''
                }
            },
            stubs: { CategoryDialog: true, ConfirmDialog: true }
        }
    })
    await flushPromises()
    const row = (name: string) => wrapper.findAll('tbody tr').find((r) => r.text().includes(name))!
    return { wrapper, row, queryClient, dialog: () => wrapper.findComponent(CategoryDialog) }
}

describe('CategoryTreeTable', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        vi.mocked(getExpenseCategories).mockResolvedValue([food, lunch])
        vi.mocked(getIncomeCategories).mockResolvedValue([salary])
        vi.mocked(deleteExpenseCategory).mockResolvedValue()
        vi.mocked(deleteIncomeCategory).mockResolvedValue()
    })
    afterEach(() => vi.unstubAllGlobals())

    it('shows the number of patterns of a category that has some', async () => {
        const { row } = await mountTable()
        expect(row('Food').find('.p-tag').text()).toBe('2')
        expect(row('Lunch').find('.p-tag').exists()).toBe(false)
    })

    it('shows the description only when the mouse is over the name', async () => {
        const { wrapper, row } = await mountTable()
        expect(wrapper.text()).not.toContain('Description')
        expect(wrapper.text()).not.toContain('What we eat')
        expect(row('Food').find('.category-name').attributes('data-tooltip')).toBe('What we eat')
        expect(row('Lunch').find('.category-name').attributes('data-tooltip')).toBe('')
    })

    it('lists only its own type', async () => {
        const { wrapper } = await mountTable('income')
        expect(wrapper.text()).toContain('Salary')
        expect(wrapper.text()).not.toContain('Food')
    })

    it('opens the dialog to edit, to add a child and to add a parent', async () => {
        const { wrapper, row, dialog } = await mountTable()
        await row('Lunch').find('[aria-label="Edit category"]').trigger('click')
        expect(dialog().props()).toMatchObject({ visible: true, type: 'expense', category: lunch })

        await row('Food').find('[aria-label="Add subcategory"]').trigger('click')
        expect(dialog().props()).toMatchObject({ visible: true, category: null, parentId: 1 })

        const add = wrapper.find('[aria-label="Add category"]')
        await add.trigger('click')
        expect(dialog().props()).toMatchObject({ visible: true, category: null, parentId: 0 })
    })

    it.each([
        ['expense', 'Food', food],
        ['income', 'Salary', salary]
    ] as const)('passes the type %s to the dialog', async (type, name, category) => {
        const { wrapper, row, dialog } = await mountTable(type)
        await wrapper.find('[aria-label="Add category"]').trigger('click')
        expect(dialog().props()).toMatchObject({ visible: true, type, category: null })

        await row(name).find('[aria-label="Edit category"]').trigger('click')
        expect(dialog().props()).toMatchObject({ visible: true, type, category })
    })

    it.each([
        ['expense', 'Food', 1, deleteExpenseCategory],
        ['income', 'Salary', 3, deleteIncomeCategory]
    ] as const)('deletes an %s category after a confirmation', async (type, name, id, remove) => {
        const { wrapper, row } = await mountTable(type)
        await row(name).find('[aria-label="Delete category"]').trigger('click')
        const confirm = wrapper.findComponent(ConfirmDialog)
        expect(confirm.props('message')).toContain('subcategories and patterns')
        expect(remove).not.toHaveBeenCalled()

        confirm.vm.$emit('confirm')
        await flushPromises()
        expect(vi.mocked(remove).mock.calls[0][0]).toBe(id)
        expect(wrapper.findComponent(ConfirmDialog).exists()).toBe(false)
    })

    it('re-applies the rules of one category', async () => {
        const { row } = await mountTable()
        const button = (name: string) =>
            row(name).find('[aria-label="Re-apply rules of this category"]')
        expect(button('Lunch').attributes('disabled')).toBeDefined()
        await button('Food').trigger('click')
        expect(push).toHaveBeenCalledWith({
            name: 'reapply-rules',
            query: { categoryId: 1, redirect: '/settings/categories/expense' }
        })
    })

    it.each([
        ['expense', 'Food', getExpenseCategories],
        ['income', 'Salary', getIncomeCategories]
    ] as const)('shows that the %s categories load', async (type, name, list) => {
        const { promise, resolve: finish } = Promise.withResolvers<Category[]>()
        vi.mocked(list).mockReturnValue(promise)
        const { wrapper } = await mountTable(type)
        expect(wrapper.find('.p-treetable-loading').exists()).toBe(true)

        finish(type === 'income' ? [salary] : [food])
        await flushPromises()
        expect(wrapper.find('.p-treetable-loading').exists()).toBe(false)
        expect(wrapper.text()).toContain(name)
    })

    it.each([
        ['expense', 'Food', getExpenseCategories],
        ['income', 'Salary', getIncomeCategories]
    ] as const)(
        'shows an error instead of an empty table when the %s categories fail to load, and tries again',
        async (type, name, list) => {
            vi.mocked(list).mockRejectedValueOnce({
                response: { status: 500, data: 'the database is gone' }
            })
            const { wrapper } = await mountTable(type)
            expect(wrapper.find('[role="alert"]').text()).toContain(
                'Failed to load categories: the database is gone'
            )
            expect(wrapper.find('table').exists()).toBe(false)

            const retry = wrapper.findAll('button').find((b) => b.text() === 'Retry')!
            await retry.trigger('click')
            await flushPromises()
            expect(wrapper.find('[role="alert"]').exists()).toBe(false)
            expect(wrapper.find('tbody').text()).toContain(name)
        }
    )

    it('keeps the categories when only a later refetch fails', async () => {
        const { wrapper, queryClient } = await mountTable()
        vi.mocked(getExpenseCategories).mockRejectedValueOnce(new Error('no connection'))
        await queryClient.invalidateQueries({ queryKey: ['expenseCategory'] })
        await flushPromises()
        expect(wrapper.find('[role="alert"]').text()).toContain('no connection')
        expect(wrapper.find('tbody').text()).toContain('Food')
    })

    it('shows no error for the other type', async () => {
        vi.mocked(getIncomeCategories).mockRejectedValue(new Error('no connection'))
        const { wrapper } = await mountTable('expense')
        expect(wrapper.find('[role="alert"]').exists()).toBe(false)
        expect(wrapper.find('tbody').text()).toContain('Food')
    })

    it('shows why a delete failed', async () => {
        vi.mocked(deleteExpenseCategory).mockRejectedValue(new Error('it is in use'))
        const { wrapper, row } = await mountTable()
        await row('Food').find('[aria-label="Delete category"]').trigger('click')
        wrapper.findComponent(ConfirmDialog).vm.$emit('confirm')
        await flushPromises()
        expect(wrapper.findComponent(ConfirmDialog).props('error')).toBe('it is in use')
    })
})
