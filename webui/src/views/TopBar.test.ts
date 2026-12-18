import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import PrimeVue from 'primevue/config'
import { useUserStore } from '@/store/userStore'
import TopBar from './TopBar.vue'

describe('TopBar', () => {
    beforeEach(() => {
        setActivePinia(createPinia())
    })

    it('shows the profile menu of the current user in the right slot', () => {
        const user = useUserStore()
        user.isLoggedIn = true
        user.loggedInUser = 'alice'
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }]
        })

        const wrapper = mount(TopBar, { global: { plugins: [PrimeVue, router] } })

        expect(wrapper.get('.c-right button').attributes('aria-label')).toBe('Profile: alice')
        expect(wrapper.text()).not.toContain('Login')
    })
})
