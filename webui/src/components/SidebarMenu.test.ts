import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { nextTick, ref } from 'vue'
import PrimeVue from 'primevue/config'
import Tooltip from 'primevue/tooltip'
import { useSettingsStore } from '@/store/settingsStore'
import { useUiStore } from '@/store/uiStore'
import SidebarMenu from './SidebarMenu.vue'

vi.mock('@/composables/useAccounts', () => ({
    useAccounts: () => ({
        accounts: ref([
            {
                id: 1,
                name: 'Bank',
                accounts: [
                    { id: 7, name: 'Savings', favorite: true },
                    { id: 8, name: 'Old account', favorite: false }
                ]
            }
        ])
    })
}))

enableAutoUnmount(afterEach)

describe('SidebarMenu', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
        useUiStore().expandSidebar()
    })

    function mountMenu() {
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
        })
        return mount(SidebarMenu, {
            attachTo: document.body,
            global: { plugins: [PrimeVue, router], directives: { tooltip: Tooltip } }
        })
    }

    it.each([false, true])('has no System group (simulator enabled: %s)', (simulator) => {
        useSettingsStore().financialSimulator = simulator
        const wrapper = mountMenu()

        const sections = wrapper.findAll('.menu-section-label').map((s) => s.text())
        expect(sections).toEqual([
            'Reports',
            'Accounts',
            'Transactions',
            'Market Data',
            ...(simulator ? ['Tools'] : [])
        ])

        const targets = wrapper.findAll('a').map((a) => a.attributes('href'))
        expect(targets).toContain('/reports/overview')
        expect(targets).not.toContain('/settings')
        expect(targets).not.toContain('/docs')
    })

    it('does not end with a separator line', () => {
        const items = mountMenu().findAll('.menu-list > li')

        expect(items.at(-1)!.classes()).not.toContain('menu-spacer')
    })

    it('shows the server version in the footer', () => {
        useSettingsStore().version = '1.2.3'

        expect(mountMenu().find('.sidebar-footer').text()).toBe('Version 1.2.3')
    })

    it('has no footer until the version is known', async () => {
        const settings = useSettingsStore()
        const wrapper = mountMenu()
        expect(wrapper.find('.sidebar-footer').exists()).toBe(false)

        settings.version = '1.2.3'
        await wrapper.vm.$nextTick()
        expect(wrapper.find('.sidebar-footer').exists()).toBe(true)
    })

    it.each([false, true])('has no footer when collapsed (narrow screen: %s)', async (narrow) => {
        useSettingsStore().version = '1.2.3'
        const ui = useUiStore()
        ui.isNarrow = narrow
        ui.expandSidebar()
        const wrapper = mountMenu()
        expect(wrapper.find('.sidebar-footer').exists()).toBe(true)

        ui.collapseSidebar()
        await wrapper.vm.$nextTick()
        expect(wrapper.find('.sidebar-footer').exists()).toBe(false)
    })

    it.each([
        [true, false, false, ['/financial-simulator']],
        [false, true, false, ['/tax-simulator']],
        [false, false, true, ['/pension-simulator']],
        [true, true, true, ['/financial-simulator', '/tax-simulator', '/pension-simulator']]
    ])(
        'shows the tools of the enabled flags (financial: %s, tax: %s, pension: %s)',
        (financial, tax, pension, expected) => {
            useSettingsStore().financialSimulator = financial
            useSettingsStore().taxSimulator = tax
            useSettingsStore().pensionSimulator = pension
            const wrapper = mountMenu()

            expect(wrapper.findAll('.menu-section-label').map((s) => s.text())).toContain('Tools')
            const targets = wrapper.findAll('a').map((a) => a.attributes('href'))
            expect(targets.filter((t) => t?.endsWith('-simulator'))).toEqual(expected)
        }
    )

    it('shows the Mortgage Simulator with its flag alone', () => {
        useSettingsStore().mortgageSimulator = true
        const wrapper = mountMenu()

        expect(wrapper.findAll('.menu-section-label').map((s) => s.text())).toContain('Tools')
        expect(wrapper.find('a[href="/mortgage-simulator"]').text()).toBe('Mortgage Simulator')
        useSettingsStore().mortgageSimulator = false
        expect(mountMenu().find('a[href="/mortgage-simulator"]').exists()).toBe(false)
    })

    it('shows Paper Trading with its flag alone', () => {
        useSettingsStore().paperTrading = true
        const wrapper = mountMenu()

        expect(wrapper.findAll('.menu-section-label').map((s) => s.text())).toContain('Tools')
        expect(wrapper.find('a[href="/paper-trading"]').text()).toBe('Paper Trading')
        useSettingsStore().paperTrading = false
        expect(mountMenu().find('a[href="/paper-trading"]').exists()).toBe(false)
    })

    it('keeps every link, label and section name when collapsed', async () => {
        useSettingsStore().investmentInstruments = true
        useSettingsStore().financialSimulator = true
        const wrapper = mountMenu()
        const content = () => ({
            links: wrapper.findAll('a').map((a) => [a.attributes('href'), a.text()]),
            icons: wrapper.findAll('a .menu-icon').length,
            sections: wrapper.findAll('.menu-section-label').map((s) => s.text())
        })
        const expanded = content()
        expect(expanded.links).toContainEqual(['/entries/7', 'Savings'])
        expect(wrapper.get('.sidebar-panel').classes()).not.toContain('collapsed')

        useUiStore().collapseSidebar()
        await wrapper.vm.$nextTick()

        expect(wrapper.get('.sidebar-panel').classes()).toContain('collapsed')
        expect(content()).toEqual(expanded)
        expect(expanded.icons).toBe(expanded.links.length)
    })

    it('has a separator line before each section but the first when collapsed', () => {
        useSettingsStore().financialSimulator = true
        useUiStore().collapseSidebar()

        const items = mountMenu().findAll('.menu-list > li')
        const isSection = (i: number) => items[i].classes().includes('menu-section')
        const sections = items.map((_, i) => i).filter(isSection)

        expect(sections[0]).toBe(0)
        for (const i of sections.slice(1)) {
            expect(items[i - 1].classes()).toContain('menu-spacer')
        }
    })

    describe('tooltips', () => {
        beforeEach(() => {
            vi.useFakeTimers()
            useSettingsStore().investmentInstruments = true
            useSettingsStore().financialSimulator = true
        })

        afterEach(() => {
            vi.useRealTimers()
        })

        // The tooltip text of every entry, or undefined where a hover shows none.
        async function hoverAll() {
            const wrapper = mountMenu()
            const texts: (string | undefined)[] = []
            for (const link of wrapper.findAll('a')) {
                await link.trigger('mouseenter')
                vi.runAllTimers()
                texts.push(document.querySelector('[role="tooltip"]')?.textContent)
                await link.trigger('mouseleave')
                vi.runAllTimers()
            }
            return texts
        }

        it('name each entry when collapsed', async () => {
            useUiStore().collapseSidebar()

            expect(await hoverAll()).toEqual([
                'Reports: Overview',
                'Income/Expense',
                'Investment Portfolio',
                'Accounts: Overview',
                'Transactions: All Accounts',
                'Savings',
                'Currency Exchange',
                'Stock Market',
                'Financial Simulator'
            ])
        })

        it('do not show when expanded', async () => {
            expect(await hoverAll()).toEqual(Array(9).fill(undefined))
        })
    })

    describe('on a narrow screen', () => {
        beforeEach(() => {
            useUiStore().isNarrow = true
        })

        const pressKey = async (key: string) => {
            window.dispatchEvent(new KeyboardEvent('keydown', { key }))
            await nextTick()
        }

        it('lies over the page with a backdrop only while expanded', async () => {
            const ui = useUiStore()
            const wrapper = mountMenu()
            expect(wrapper.get('.sidebar-wrapper').classes()).toContain('narrow')
            expect(wrapper.find('.sidebar-backdrop').exists()).toBe(false)

            ui.expandSidebar()
            await nextTick()
            expect(wrapper.find('.sidebar-backdrop').exists()).toBe(true)
        })

        it('collapses after a click on any entry', async () => {
            const ui = useUiStore()
            const wrapper = mountMenu()

            for (const label of wrapper.findAll('a .menu-label')) {
                ui.expandSidebar()
                await nextTick()
                await label.trigger('click')
                expect(ui.sidebarCollapsed, label.text()).toBe(true)
            }
        })

        it('stays expanded after a click between the entries', async () => {
            const ui = useUiStore()
            ui.expandSidebar()

            await mountMenu().get('.menu-section-label').trigger('click')

            expect(ui.sidebarCollapsed).toBe(false)
        })

        it('collapses after a click on the backdrop', async () => {
            const ui = useUiStore()
            ui.expandSidebar()
            const wrapper = mountMenu()

            await wrapper.get('.sidebar-backdrop').trigger('click')

            expect(ui.sidebarCollapsed).toBe(true)
            expect(wrapper.find('.sidebar-backdrop').exists()).toBe(false)
        })

        it('collapses on every route change', async () => {
            const ui = useUiStore()
            const router = mountMenu().vm.$router

            for (const target of ['/settings', '/docs', '/docs?page=2']) {
                ui.expandSidebar()
                await router.push(target)
                await nextTick()
                expect(ui.sidebarCollapsed, target).toBe(true)
            }
        })

        it('collapses on Escape, and on no other key', async () => {
            const ui = useUiStore()
            mountMenu()
            ui.expandSidebar()
            await nextTick()

            await pressKey('a')
            expect(ui.sidebarCollapsed).toBe(false)

            await pressKey('Escape')
            expect(ui.sidebarCollapsed).toBe(true)
        })

        it('listens for Escape only while it lies over the page', async () => {
            const ui = useUiStore()
            const add = vi.spyOn(window, 'addEventListener')
            const remove = vi.spyOn(window, 'removeEventListener')
            const count = (spy: typeof add | typeof remove) =>
                spy.mock.calls.filter(([type]) => type === 'keydown').length
            const wrapper = mountMenu()
            expect(count(add)).toBe(0)

            ui.expandSidebar()
            await nextTick()
            expect([count(add), count(remove)]).toEqual([1, 0])

            ui.collapseSidebar()
            await nextTick()
            expect([count(add), count(remove)]).toEqual([1, 1])

            ui.expandSidebar()
            await nextTick()
            wrapper.unmount()
            expect([count(add), count(remove)]).toEqual([2, 2])
            vi.restoreAllMocks()
        })
    })

    it('stays expanded on a wide screen after a click on an entry and Escape', async () => {
        const ui = useUiStore()
        const wrapper = mountMenu()

        await wrapper.get('a').trigger('click')
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))

        expect(ui.sidebarCollapsed).toBe(false)
        expect(wrapper.find('.sidebar-backdrop').exists()).toBe(false)
        expect(wrapper.get('.sidebar-wrapper').classes()).not.toContain('narrow')
    })

    it.each([false, true])(
        'keeps its state on a wide screen after a route change (collapsed: %s)',
        async (collapsed) => {
            const ui = useUiStore()
            if (collapsed) ui.collapseSidebar()

            await mountMenu().vm.$router.push('/settings')
            await nextTick()

            expect(ui.sidebarCollapsed).toBe(collapsed)
        }
    )

    it('uses a different icon for Income/Expense and Stock Market', () => {
        useSettingsStore().investmentInstruments = true
        const wrapper = mountMenu()

        const icon = (path: string) => wrapper.get(`a[href="${path}"] .menu-icon`).classes()
        expect(icon('/reports/income-expense')).toContain('ti-arrows-down-up')
        expect(icon('/market-data/stock-market')).toContain('ti-chart-line')
    })
})
