import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ref } from 'vue'
import PrimeVue from 'primevue/config'
import { useSettingsStore } from '@/store/settingsStore'
import { useUiStore } from '@/store/uiStore'
import SidebarMenu from './SidebarMenu.vue'

vi.mock('@/composables/useAccounts', () => ({
    useAccounts: () => ({ accounts: ref([]) })
}))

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
        return mount(SidebarMenu, { global: { plugins: [PrimeVue, router] } })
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
})
