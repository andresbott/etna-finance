import { describe, it, expect, afterEach } from 'vitest'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import PrimeVue from 'primevue/config'
import ProfileMenu from './ProfileMenu.vue'

const page = { template: '<div />' }

describe('ProfileMenu', () => {
    let wrapper: VueWrapper | undefined

    afterEach(() => {
        wrapper?.unmount()
        wrapper = undefined
    })

    async function mountAt(path: string, userName = 'alice') {
        const router = createRouter({
            history: createMemoryHistory(),
            routes: [
                { path: '/reports/overview', component: page },
                { path: '/settings', component: page },
                { path: '/settings/:page', component: page },
                { path: '/docs', component: page },
                { path: '/docs/:page', component: page },
                { path: '/docs-archive', component: page }
            ]
        })
        await router.push(path)
        wrapper = mount(ProfileMenu, {
            props: { userName },
            // The menu reports "open" and "closed" from its transition hooks.
            global: { plugins: [PrimeVue, router], stubs: { transition: false } },
            attachTo: document.body
        })
        return { router, button: wrapper.get('button') }
    }

    // The menu is teleported to the body, outside the wrapper.
    const menu = () => document.querySelector<HTMLElement>('#profile-menu')
    const link = (label: string) =>
        [...document.querySelectorAll<HTMLAnchorElement>('#profile-menu a')].find(
            (a) => a.textContent?.trim() === label
        )

    it('shows the first letter of the name and has an accessible name', async () => {
        const { button } = await mountAt('/reports/overview')

        expect(button.text()).toBe('A')
        expect(button.attributes('aria-label')).toBe('Profile: alice')
    })

    it('shows a placeholder when there is no name', async () => {
        const { button } = await mountAt('/reports/overview', '')

        expect(button.text()).toBe('?')
    })

    it('opens a menu with the full name, Settings and Documentation', async () => {
        const { button } = await mountAt('/reports/overview')
        expect(menu()).toBeNull()
        expect(button.attributes('aria-expanded')).toBe('false')

        await button.trigger('click')
        await flushPromises()

        expect(button.attributes('aria-expanded')).toBe('true')
        expect(menu()?.textContent).toContain('alice')
        expect(link('Settings')?.getAttribute('href')).toBe('/settings')
        expect(link('Documentation')?.getAttribute('href')).toBe('/docs')
    })

    it.each([
        ['Settings', '/settings'],
        ['Documentation', '/docs']
    ])('goes to %s on click and closes the menu', async (label, path) => {
        const { router, button } = await mountAt('/reports/overview')
        await button.trigger('click')
        await flushPromises()

        link(label)!.click()
        await flushPromises()

        expect(router.currentRoute.value.path).toBe(path)
        expect(button.attributes('aria-expanded')).toBe('false')
    })

    it('follows an entry with the keyboard', async () => {
        const { router, button } = await mountAt('/reports/overview')
        await button.trigger('click')
        await flushPromises()

        const list = menu()!.querySelector('[role="menu"]')!
        for (const code of ['ArrowDown', 'ArrowDown', 'Enter']) {
            list.dispatchEvent(new KeyboardEvent('keydown', { code, bubbles: true }))
            await flushPromises()
        }

        expect(router.currentRoute.value.path).toBe('/docs')
    })

    it.each([
        ['/settings', true],
        ['/settings/about', true],
        ['/docs', true],
        ['/docs/overview', true],
        ['/docs-archive', false],
        ['/reports/overview', false]
    ])('on %s the active look is %s', async (path, active) => {
        const { button } = await mountAt(path)

        expect(button.classes('active')).toBe(active)
    })
})
