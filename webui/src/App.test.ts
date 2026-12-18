import { describe, it, expect, vi, beforeEach } from 'vitest'
import { shallowMount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { nextTick, ref, type Ref } from 'vue'
import PrimeVue from 'primevue/config'
import { authReload, reloadPage } from '@/lib/authReload'
import ServerNotice from '@/components/common/ServerNotice.vue'
import { VerticalLayout } from '@/components/layout'
import App from './App.vue'

vi.mock('@/lib/authReload', () => ({
    authReload: { signedOut: ref(false), onUnauthorized: vi.fn() },
    reloadPage: vi.fn()
}))

describe('App', () => {
    const signedOut = authReload.signedOut as Ref<boolean>

    beforeEach(() => {
        signedOut.value = false
        vi.mocked(reloadPage).mockClear()
    })

    const mountApp = () =>
        shallowMount(App, {
            global: {
                plugins: [createPinia(), PrimeVue],
                stubs: { VerticalLayout, ServerNotice: false, Card: false, Button: false, RouterView: true }
            }
        })

    it('replaces the app with the notice when the user is signed out', async () => {
        const wrapper = mountApp()
        expect(wrapper.find('router-view-stub').exists()).toBe(true)
        expect(wrapper.find('[role="alert"]').exists()).toBe(false)

        signedOut.value = true
        await nextTick()

        expect(wrapper.find('router-view-stub').exists()).toBe(false)
        expect(wrapper.get('[role="alert"]').text()).toContain('You are not signed in.')
    })

    it('reloads the page with the button of the notice', async () => {
        signedOut.value = true

        await mountApp().get('button').trigger('click')

        expect(reloadPage).toHaveBeenCalledOnce()
    })
})
