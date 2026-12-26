import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import ConfirmDialog from './ConfirmDialog.vue'

enableAutoUnmount(afterEach)

async function mountDialog(props: { loading?: boolean } = {}) {
    const wrapper = mount(ConfirmDialog, {
        props: { visible: true, ...props },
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

    it('shows the progress on Ok and cannot close while loading', async () => {
        const wrapper = await mountDialog({ loading: true })

        expect(button('Ok').querySelector('.p-button-loading-icon')).not.toBeNull()
        expect(button('Ok').disabled).toBe(true)
        expect(button('Cancel').disabled).toBe(true)
        expect(button('Close')).toBeUndefined()

        await wrapper.setProps({ loading: false })
        expect(button('Ok').querySelector('.p-button-loading-icon')).toBeNull()
        expect(button('Ok').disabled).toBe(false)
        expect(button('Cancel').disabled).toBe(false)
        expect(button('Close')).toBeDefined()
    })

    it('focuses Ok again when the loading ends and it stays open, so Enter retries', async () => {
        const wrapper = await mountDialog()
        // a browser drops the focus of a button that gets disabled, jsdom does not
        button('Ok').blur()
        await wrapper.setProps({ loading: true })
        expect(document.activeElement).not.toBe(button('Ok'))

        await wrapper.setProps({ loading: false, error: 'It failed' })
        expect(document.activeElement).toBe(button('Ok'))
    })

    it('does not focus Ok when the loading ends and it closes', async () => {
        const wrapper = await mountDialog()
        await wrapper.setProps({ loading: true })
        const focus = vi.spyOn(button('Ok'), 'focus')

        await wrapper.setProps({ loading: false, visible: false })
        expect(focus).not.toHaveBeenCalled()
    })
})
