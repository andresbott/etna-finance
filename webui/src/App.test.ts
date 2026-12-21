import { describe, it, expect, vi, beforeEach } from 'vitest'
import { shallowMount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { nextTick, reactive } from 'vue'
import PrimeVue from 'primevue/config'
import { reloadPage } from '@/lib/authReload'
import ServerNotice from '@/components/common/ServerNotice.vue'
import { VerticalLayout } from '@/components/layout'
import { useUiStore } from '@/store/uiStore'
import type { IdentityStatus } from '@/store/userStore'
import App from './App.vue'

const user = reactive({
    status: 'loading' as IdentityStatus,
    httpStatus: undefined as number | undefined,
    subject: 'alice'
})

vi.mock('@/store/userStore', () => ({ useUserStore: () => user }))
vi.mock('@/lib/authReload', () => ({ reloadPage: vi.fn() }))

describe('App', () => {
    beforeEach(() => {
        user.status = 'loading'
        user.httpStatus = undefined
        vi.mocked(reloadPage).mockClear()
    })

    const mountApp = () => {
        const wrapper = shallowMount(App, {
            global: {
                plugins: [createPinia(), PrimeVue],
                stubs: {
                    VerticalLayout,
                    ServerNotice: false,
                    Card: false,
                    Button: false,
                    RouterView: true
                }
            }
        })
        const parts = () => ({
            topBar: wrapper.find('topbar-stub').exists(),
            leftBar: wrapper.find('sidebar-menu-stub').exists(),
            page: wrapper.find('router-view-stub').exists(),
            notice: wrapper.findComponent(ServerNotice).exists()
        })
        return { wrapper, parts }
    }

    const nothing = { topBar: false, leftBar: false, page: false, notice: false }
    const app = { topBar: true, leftBar: true, page: true, notice: false }
    const notice = { ...nothing, notice: true }

    it.each([
        ['loading', nothing],
        ['ready', app],
        ['signed-out', notice],
        ['unreachable', notice]
    ] as const)('shows the right parts when the status is %s', (status, expected) => {
        user.status = status

        expect(mountApp().parts()).toEqual(expected)
    })

    it.each([
        { narrow: true, expanded: true, inert: true },
        { narrow: true, expanded: false, inert: false },
        { narrow: false, expanded: true, inert: false },
        { narrow: false, expanded: false, inert: false }
    ])(
        'sets the page inert: $inert (narrow screen: $narrow, sidebar expanded: $expanded)',
        async ({ narrow, expanded, inert }) => {
            user.status = 'ready'
            const { wrapper } = mountApp()
            const ui = useUiStore()
            const page = wrapper.get('.app-page')
            expect(page.attributes()).not.toHaveProperty('inert')

            // Set after mounting, because initUi() reads the window width.
            ui.isNarrow = narrow
            if (expanded) ui.expandSidebar()
            else ui.collapseSidebar()
            await nextTick()

            expect('inert' in page.attributes()).toBe(inert)
            expect(page.find('router-view-stub').exists()).toBe(true)
            expect(page.find('topbar-stub').exists()).toBe(false)
            expect(page.find('sidebar-menu-stub').exists()).toBe(false)

            ui.collapseSidebar()
            await nextTick()
            expect(page.attributes()).not.toHaveProperty('inert')
        }
    )

    it('replaces the app with the notice when the user is signed out later', async () => {
        user.status = 'ready'
        const { wrapper, parts } = mountApp()

        user.status = 'signed-out'
        await nextTick()

        expect(parts()).toEqual(notice)
        const text = wrapper.get('[role="alert"]').text()
        expect(text).toContain('You are not signed in. The proxy did not send a user name.')
        expect(text).toContain('UserHeader')
        expect(text).toContain('TrustedProxies')
    })

    it('says that the server cannot be reached', () => {
        user.status = 'unreachable'

        const text = mountApp().wrapper.get('[role="alert"]').text()

        expect(text).toContain('The Etna server cannot be reached.')
        expect(text).not.toContain('HTTP status')
        expect(text).not.toContain('not signed in')
    })

    it('adds the HTTP status if there is one', () => {
        user.status = 'unreachable'
        user.httpStatus = 502

        expect(mountApp().wrapper.get('[role="alert"]').text()).toContain('HTTP status 502')
    })

    it.each(['signed-out', 'unreachable'] as const)(
        'reloads the page with the button when the status is %s',
        async (status) => {
            user.status = status

            await mountApp().wrapper.get('button').trigger('click')

            expect(reloadPage).toHaveBeenCalledOnce()
        }
    )
})
