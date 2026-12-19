import { describe, it, expect, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import PrimeVue from 'primevue/config'
import { useUiStore } from '@/store/uiStore'
import { useUserStore } from '@/store/userStore'
import TopBar from './TopBar.vue'

describe('TopBar', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
    })

    function mountTopBar() {
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
        })
        return mount(TopBar, { global: { plugins: [PrimeVue, router] } })
    }

    it('shows the profile menu of the current user in the right slot', () => {
        const user = useUserStore()
        user.subject = 'alice'

        const wrapper = mountTopBar()

        expect(wrapper.get('.c-right button').attributes('aria-label')).toBe('Profile: alice')
        expect(wrapper.text()).not.toContain('Login')
    })

    it('collapses and expands the sidebar with the chevron button', async () => {
        const ui = useUiStore()
        ui.expandSidebar()
        const wrapper = mountTopBar()
        const button = wrapper.get('.c-left button')
        const state = () => ({
            collapsed: ui.sidebarCollapsed,
            label: button.attributes('aria-label'),
            ariaExpanded: button.attributes('aria-expanded'),
            chevron: button
                .get('i')
                .classes()
                .find((c) => c.startsWith('ti-chevron')),
            block: wrapper.get('.sidebar-head').classes().includes('collapsed')
        })
        const expanded = {
            collapsed: false,
            label: 'Collapse sidebar',
            ariaExpanded: 'true',
            chevron: 'ti-chevron-left',
            block: false
        }
        expect(button.attributes('aria-controls')).toBe('sidebar-menu')
        expect(state()).toEqual(expanded)

        await button.trigger('click')
        expect(state()).toEqual({
            collapsed: true,
            label: 'Expand sidebar',
            ariaExpanded: 'false',
            chevron: 'ti-chevron-right',
            block: true
        })

        await button.trigger('click')
        expect(state()).toEqual(expanded)
    })

    it('links the main icon to the overview, and shows the name only when expanded', async () => {
        const ui = useUiStore()
        ui.expandSidebar()
        const wrapper = mountTopBar()
        const link = wrapper.get('.c-left a')
        const linkState = () => ({
            href: link.attributes('href'),
            label: link.attributes('aria-label'),
            icon: link.find('.ti-cash-banknote').exists(),
            text: link.text()
        })
        const common = { href: '/start', label: 'Etna: overview', icon: true }
        expect(linkState()).toEqual({ ...common, text: 'Etna' })

        ui.collapseSidebar()
        await wrapper.vm.$nextTick()
        expect(linkState()).toEqual({ ...common, text: '' })
    })

    it.each([
        { narrow: true, expanded: true, from: '/entries', collapsed: true },
        { narrow: true, expanded: true, from: '/start', collapsed: true },
        { narrow: false, expanded: true, from: '/entries', collapsed: false },
        { narrow: false, expanded: true, from: '/start', collapsed: false },
        { narrow: false, expanded: false, from: '/start', collapsed: true }
    ])(
        'after a click on the main icon on $from, the sidebar is collapsed: $collapsed (narrow screen: $narrow, expanded before: $expanded)',
        async ({ narrow, expanded, from, collapsed }) => {
            const ui = useUiStore()
            ui.isNarrow = narrow
            const wrapper = mountTopBar()
            const router = wrapper.vm.$router
            await router.push(from)
            if (expanded) ui.expandSidebar()
            else ui.collapseSidebar()

            await wrapper.get('.c-left a').trigger('click')
            await flushPromises()

            expect(ui.sidebarCollapsed).toBe(collapsed)
            expect(router.currentRoute.value.path).toBe('/start')
        }
    )
})
