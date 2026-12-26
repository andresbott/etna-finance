import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ConfirmDialog from './ConfirmDialog.vue'

enableAutoUnmount(afterEach)

async function mountDialog() {
    const wrapper = mount(ConfirmDialog, {
        props: { visible: true },
        attachTo: document.body,
        global: { plugins: [PrimeVue] }
    })
    await flushPromises()
    return wrapper
}

const button = (label: string) =>
    [...document.body.querySelectorAll('button')].find(
        (b) => (b.getAttribute('aria-label') ?? b.textContent?.trim()) === label
    )!

describe('ConfirmDialog', () => {
    beforeEach(() => {
        // jsdom has no media queries
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
    })

    afterEach(() => vi.unstubAllGlobals())

    it.each(['Cancel', 'Close'])('does not confirm on Enter on %s', async (label) => {
        const wrapper = await mountDialog()
        const event = new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', bubbles: true })
        button(label).dispatchEvent(event)
        await flushPromises()

        expect(wrapper.emitted('confirm')).toBeUndefined()
    })

    it('confirms once on a click on Ok', async () => {
        const wrapper = await mountDialog()
        button('Ok').click()
        await flushPromises()

        expect(wrapper.emitted('confirm')).toHaveLength(1)
    })

    it('focuses Ok when it opens, so Enter confirms', async () => {
        await mountDialog()

        expect(button('Ok').hasAttribute('autofocus')).toBe(true)
        expect(document.activeElement).toBe(button('Ok'))
    })
})
