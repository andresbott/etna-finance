import { vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Tooltip from 'primevue/tooltip'
import type { Component } from 'vue'

/** Mounts a paper trading view for a test, and waits for its first data. */
export async function mountPaper(component: Component, props: Record<string, unknown> = {}) {
    // jsdom has no media queries, which the date picker uses
    vi.stubGlobal('matchMedia', () => ({
        matches: false,
        addEventListener: () => {},
        removeEventListener: () => {}
    }))
    // jsdom has no ResizeObserver, which the tabs use
    vi.stubGlobal(
        'ResizeObserver',
        class {
            observe() {}
            unobserve() {}
            disconnect() {}
        }
    )
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const w = mount(component, {
        props: {
            ...props,
            ...('visible' in props && {
                'onUpdate:visible': (visible: boolean) => w.setProps({ visible })
            })
        },
        attachTo: document.body,
        global: {
            plugins: [PrimeVue, createPinia(), [VueQueryPlugin, { queryClient }]],
            directives: { tooltip: Tooltip },
            stubs: { ResponsiveHorizontal: { template: '<div><slot /></div>' }, RouterLink: true }
        }
    })
    await flushPromises()
    return w
}

/** Clicks the button with this label anywhere on the page. A dialog is not inside of its wrapper. */
export async function clickButton(label: string) {
    const button = [...document.querySelectorAll<HTMLElement>('button')].find(
        (b) => b.textContent?.trim() === label || b.getAttribute('aria-label') === label
    )
    if (!button) throw new Error(`no button "${label}"`)
    button.click()
    await flushPromises()
}

export const pageText = () => document.body.textContent?.replace(/\s+/g, ' ') ?? ''
