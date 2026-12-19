import { describe, it, expect, afterEach } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'
import PrimeVue from 'primevue/config'
import UnsavedChangesGuard from './UnsavedChangesGuard.vue'

enableAutoUnmount(afterEach)

// A page with or without changes, guarded, and another page to go to
const dirty = ref(false)
const Editor = defineComponent({
    setup: () => () =>
        h('div', [h('span', 'editor'), h(UnsavedChangesGuard, { dirty: dirty.value })])
})
const List = defineComponent({ setup: () => () => h('div', 'list') })

async function openEditor(withChanges: boolean) {
    dirty.value = withChanges
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/edit/:id', component: Editor },
            { path: '/list', component: List }
        ]
    })
    router.push('/edit/1')
    await router.isReady()
    mount({ setup: () => () => h(RouterView) }, { global: { plugins: [router, PrimeVue] } })
    return router
}

// The dialog renders in the body
function dialogButton(label: string): HTMLButtonElement | undefined {
    return Array.from(document.body.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === label
    )
}

function closeTab(): Event {
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    return event
}

describe('UnsavedChangesGuard', () => {
    it('leaves without asking when there are no changes', async () => {
        const router = await openEditor(false)
        await router.push('/list')
        expect(router.currentRoute.value.path).toBe('/list')
        expect(dialogButton('Stay')).toBeUndefined()
    })

    it('asks before leaving with changes, and stays when told to', async () => {
        const router = await openEditor(true)
        const navigation = router.push('/list')
        await flushPromises()
        expect(router.currentRoute.value.path).toBe('/edit/1')

        dialogButton('Stay')!.click()
        await navigation

        expect(router.currentRoute.value.path).toBe('/edit/1')
    })

    it('leaves with changes when told to', async () => {
        const router = await openEditor(true)
        const navigation = router.push('/list')
        await flushPromises()

        dialogButton('Leave without saving')!.click()
        await navigation

        expect(router.currentRoute.value.path).toBe('/list')
    })

    it('stays when the dialog is closed without an answer', async () => {
        const router = await openEditor(true)
        const navigation = router.push('/list')
        await flushPromises()

        document.body.querySelector<HTMLButtonElement>('.p-dialog-close-button')!.click()
        await navigation

        expect(router.currentRoute.value.path).toBe('/edit/1')
    })

    it('asks before opening another case on the same page', async () => {
        const router = await openEditor(true)
        const navigation = router.push('/edit/2')
        await flushPromises()

        dialogButton('Stay')!.click()
        await navigation

        expect(router.currentRoute.value.path).toBe('/edit/1')
    })

    it('has the browser ask before the tab closes with changes', async () => {
        await openEditor(true)
        expect(closeTab().defaultPrevented).toBe(true)
    })

    it('lets the tab close without changes', async () => {
        await openEditor(false)
        expect(closeTab().defaultPrevented).toBe(false)
    })

    it('lets the tab close once the page is left', async () => {
        const router = await openEditor(true)
        const navigation = router.push('/list')
        await flushPromises()
        dialogButton('Leave without saving')!.click()
        await navigation

        expect(closeTab().defaultPrevented).toBe(false)
    })
})
