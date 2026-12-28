import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import {
    createExpenseCategory,
    createIncomeCategory,
    getExpenseCategories,
    getIncomeCategories,
    updateExpenseCategory,
    updateIncomeCategory
} from '@/lib/api/Category'
import CategorySelect from '@/components/common/CategorySelect.vue'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import type { Category } from '@/types/category'
import CategoryDialog from './CategoryDialog.vue'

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

const shopping: Category = {
    id: 7,
    parentId: 3,
    name: 'Shopping',
    description: 'things',
    icon: 'home',
    patterns: [
        { pattern: 'AMAZON', isRegex: false },
        { pattern: '^IKEA', isRegex: true }
    ]
}

interface Props {
    type?: 'income' | 'expense'
    category?: Category | null
    parentId?: number
}

async function mountDialog(props: Props = {}) {
    const wrapper = mount(CategoryDialog, {
        props: {
            ...props,
            type: props.type ?? 'expense',
            visible: true,
            'onUpdate:visible': (visible: boolean) => wrapper.setProps({ visible })
        },
        attachTo: document.body,
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ],
            directives: { tooltip: {} }
        }
    })
    await flushPromises()
    return wrapper
}

const all = <T extends Element>(selector: string) => [
    ...document.body.querySelectorAll<T>(selector)
]
const text = () => document.body.textContent ?? ''
const button = (label: string) =>
    all<HTMLButtonElement>('button').find((b) => b.textContent?.trim() === label)!
const activeTab = () => all('[role="tab"][aria-selected="true"]')[0]?.textContent?.trim()
const patternInputs = () => all<HTMLInputElement>('input[aria-label="Pattern"]')
const newPattern = () => all<HTMLInputElement>('input[aria-label="New pattern"]')[0]
const nameInput = () => all<HTMLInputElement>('#category-name')[0]

async function type(input: HTMLInputElement, value: string) {
    input.value = value
    input.dispatchEvent(new Event('input'))
    await flushPromises()
}

async function click(element: HTMLElement) {
    element.click()
    await flushPromises()
}

const apiError = (status: number, data: string) =>
    Object.assign(new Error('failed'), { response: { status, data } })

const savedPatterns = () => vi.mocked(updateExpenseCategory).mock.calls[0][0].payload.patterns

describe('CategoryDialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        vi.mocked(getIncomeCategories).mockResolvedValue([])
        vi.mocked(getExpenseCategories).mockResolvedValue([])
        vi.mocked(updateExpenseCategory).mockResolvedValue(shopping)
        vi.mocked(updateIncomeCategory).mockResolvedValue(shopping)
        vi.mocked(createExpenseCategory).mockResolvedValue(shopping)
        vi.mocked(createIncomeCategory).mockResolvedValue(shopping)
    })
    afterEach(() => vi.unstubAllGlobals())

    it.each<[string, Category | null, string]>([
        ['a new category', null, 'Add New Expense Category'],
        ['an existing category', shopping, 'Edit Expense Category']
    ])('has two tabs for %s and opens on Basic', async (_, category, title) => {
        await mountDialog({ category })
        expect(all('[role="tab"]').map((tab) => tab.textContent?.trim())).toEqual([
            'Basic',
            'Rules'
        ])
        expect(activeTab()).toBe('Basic')
        expect(text()).toContain(title)
    })

    it.each([
        ['expense', 'Edit Expense Category', updateExpenseCategory, updateIncomeCategory],
        ['income', 'Edit Income Category', updateIncomeCategory, updateExpenseCategory]
    ] as const)(
        'saves both tabs of an %s category in one call',
        async (categoryType, title, update, other) => {
            const wrapper = await mountDialog({ type: categoryType, category: shopping })
            expect(text()).toContain(title)
            expect(wrapper.getComponent(CategorySelect).props('type')).toBe(categoryType)
            await type(nameInput(), 'Shops')
            await type(patternInputs()[0], ' AMZN ')
            await click(all<HTMLButtonElement>('button[aria-label="Remove pattern"]')[1])
            await type(newPattern(), 'LIDL')
            await click(all<HTMLInputElement>('input[aria-label="New pattern is a regex"]')[0])
            await click(button('Add'))
            expect(newPattern().value).toBe('')
            await click(button('Save'))

            expect(other).not.toHaveBeenCalled()
            expect(update).toHaveBeenCalledTimes(1)
            expect(vi.mocked(update).mock.calls[0][0]).toEqual({
                id: 7,
                payload: {
                    name: 'Shops',
                    description: 'things',
                    icon: 'home',
                    parentId: 3,
                    patterns: [
                        { pattern: 'AMZN', isRegex: false },
                        { pattern: 'LIDL', isRegex: true }
                    ]
                }
            })
            expect(wrapper.props('visible')).toBe(false)
        }
    )

    it('saves the text that is still in the add row', async () => {
        await mountDialog({ category: shopping })
        await type(newPattern(), 'LIDL')
        await click(button('Save'))
        expect(savedPatterns()).toEqual([...shopping.patterns, { pattern: 'LIDL', isRegex: false }])
    })

    it('removes a pattern when its text is cleared', async () => {
        await mountDialog({ category: shopping })
        await type(patternInputs()[0], ' ')
        await click(button('Save'))
        expect(savedPatterns()).toEqual([{ pattern: '^IKEA', isRegex: true }])
    })

    it('creates a subcategory with its patterns', async () => {
        await mountDialog({ parentId: 3 })
        expect(button('Save').disabled).toBe(true)
        await type(nameInput(), 'Books')
        await type(newPattern(), 'THALIA')
        await click(button('Save'))
        expect(vi.mocked(createExpenseCategory).mock.calls[0][0]).toEqual({
            name: 'Books',
            description: undefined,
            icon: 'tag',
            parentId: 3,
            patterns: [{ pattern: 'THALIA', isRegex: false }]
        })
    })

    it('creates an income category', async () => {
        await mountDialog({ type: 'income' })
        await type(nameInput(), 'Salary')
        await click(button('Save'))
        expect(createIncomeCategory).toHaveBeenCalledTimes(1)
        expect(createExpenseCategory).not.toHaveBeenCalled()
    })

    it.each([
        [422, 'invalid regex pattern "["', 'Rules'],
        [400, 'the parent does not fit', 'Basic']
    ])('stays open after the status %i', async (status, message, tab) => {
        vi.mocked(updateExpenseCategory).mockRejectedValue(apiError(status, message))
        const wrapper = await mountDialog({ category: shopping })
        await type(nameInput(), 'Shops')
        await type(newPattern(), '[')
        await click(button('Save'))

        expect(wrapper.props('visible')).toBe(true)
        expect(text()).toContain(message)
        expect(activeTab()).toBe(tab)
        expect(nameInput().value).toBe('Shops')
        expect([...patternInputs(), newPattern()].map((input) => input.value)).toContain('[')
        expect(button('Save').disabled).toBe(false)
    })

    it('cannot save twice at the same time', async () => {
        const { promise, resolve: finish } = Promise.withResolvers<Category>()
        vi.mocked(updateExpenseCategory).mockReturnValue(promise)
        const wrapper = await mountDialog({ category: shopping })
        await click(button('Save'))
        expect(button('Save').disabled).toBe(true)
        expect(wrapper.props('visible')).toBe(true)
        finish(shopping)
        await flushPromises()
        expect(wrapper.props('visible')).toBe(false)
    })

    it('closes only when the list holds the saved category', async () => {
        const wrapper = await mountDialog({ category: shopping })
        const { promise, resolve: finish } = Promise.withResolvers<Category[]>()
        vi.mocked(getExpenseCategories).mockReturnValue(promise)
        await click(button('Save'))
        expect(updateExpenseCategory).toHaveBeenCalledTimes(1)
        expect(wrapper.props('visible')).toBe(true)
        finish([shopping])
        await flushPromises()
        expect(wrapper.props('visible')).toBe(false)
    })

    it('forgets the changes of a cancel', async () => {
        const wrapper = await mountDialog({ category: shopping })
        await type(nameInput(), 'Shops')
        await type(patternInputs()[0], 'changed')
        await type(newPattern(), 'LIDL')
        await click(button('Cancel'))
        expect(wrapper.props('visible')).toBe(false)
        expect(shopping.patterns[0].pattern).toBe('AMAZON')

        await wrapper.setProps({ visible: true })
        await flushPromises()
        expect(nameInput().value).toBe('Shopping')
        expect(patternInputs().map((input) => input.value)).toEqual(['AMAZON', '^IKEA'])
        expect(newPattern().value).toBe('')
    })
})
