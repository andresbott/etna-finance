import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { getExpenseCategories, getIncomeCategories } from '@/lib/api/Category'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import SettingsCategoriesView from './SettingsCategoriesView.vue'

vi.mock('@/lib/api/Category', () => ({
    getIncomeCategories: vi.fn(),
    getExpenseCategories: vi.fn()
}))

enableAutoUnmount(afterEach)

const patterns = [{ pattern: 'ACME', isRegex: false }]
const page = { template: '<div />' }

async function openPage(path: string) {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/', component: page },
            {
                path: '/settings/categories/:tab?',
                name: 'settings-categories',
                component: SettingsCategoriesView
            },
            { path: '/settings/reapply-rules', name: 'reapply-rules', component: page }
        ]
    })
    await router.push('/')
    await router.push(path)
    const wrapper = mount(RouterView, {
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                router,
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ],
            directives: { tooltip: {} }
        }
    })
    await flushPromises()

    const selectedTab = () => wrapper.find('[role="tab"][aria-selected="true"]').text()
    const selectTab = async (name: string) => {
        await wrapper
            .findAll('[role="tab"]')
            .find((tab) => tab.text() === name)!
            .trigger('click')
        await flushPromises()
    }
    const visiblePanels = () =>
        wrapper.findAll('[role="tabpanel"]').filter((panel) => panel.isVisible())
    return { wrapper, router, selectedTab, selectTab, visiblePanels }
}

describe('SettingsCategoriesView', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        stubBrowserApis()
        vi.mocked(getExpenseCategories).mockResolvedValue([{ id: 1, name: 'Food', patterns }])
        vi.mocked(getIncomeCategories).mockResolvedValue([{ id: 3, name: 'Salary', patterns }])
    })
    afterEach(() => vi.unstubAllGlobals())

    it.each([
        ['/settings/categories', 'Expense'],
        ['/settings/categories/expense', 'Expense'],
        ['/settings/categories/income', 'Income'],
        ['/settings/categories/unknown', 'Expense']
    ])('%s opens the tab %s', async (path, tab) => {
        expect((await openPage(path)).selectedTab()).toBe(tab)
    })

    it('shows the categories of the type of the tab', async () => {
        const { selectTab, visiblePanels } = await openPage('/settings/categories')
        const visibleRows = () =>
            visiblePanels().map((panel) =>
                panel.findAll('tbody .category-name').map((n) => n.text())
            )
        expect(visibleRows()).toEqual([['Food']])

        await selectTab('Income')
        expect(visibleRows()).toEqual([['Salary']])
    })

    it('keeps the tab in the address, without a new entry in the history', async () => {
        const { router, selectedTab, selectTab } = await openPage('/settings/categories')
        await selectTab('Income')
        expect(router.currentRoute.value.fullPath).toBe('/settings/categories/income')
        expect(selectedTab()).toBe('Income')

        await selectTab('Expense')
        expect(router.currentRoute.value.fullPath).toBe('/settings/categories/expense')
        expect(selectedTab()).toBe('Expense')

        router.back()
        await flushPromises()
        expect(router.currentRoute.value.fullPath).toBe('/')
    })

    it('follows a change of the address', async () => {
        const { router, selectedTab } = await openPage('/settings/categories/income')
        await router.push({ name: 'settings-categories' })
        await flushPromises()
        expect(selectedTab()).toBe('Expense')
    })

    it('returns to the same tab from the preview of all rules', async () => {
        const { wrapper, router, selectTab } = await openPage('/settings/categories')
        await selectTab('Income')
        await wrapper
            .findAll('button')
            .find((b) => b.text() === 'Re-apply rules')!
            .trigger('click')
        await flushPromises()
        expect(router.currentRoute.value).toMatchObject({
            name: 'reapply-rules',
            query: { redirect: '/settings/categories/income' }
        })
    })

    it('returns to the same tab from the preview of one category', async () => {
        const { router, selectTab, visiblePanels } = await openPage('/settings/categories')
        await selectTab('Income')
        await visiblePanels()[0]
            .find('[aria-label="Re-apply rules of this category"]')
            .trigger('click')
        await flushPromises()
        expect(router.currentRoute.value).toMatchObject({
            name: 'reapply-rules',
            query: { categoryId: '3', redirect: '/settings/categories/income' }
        })
    })
})
