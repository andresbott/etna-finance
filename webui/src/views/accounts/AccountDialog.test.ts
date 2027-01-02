import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Select from 'primevue/select'
import { createTestQueryClient, stubBrowserApis } from '@/test/helpers'
import { useSettingsStore } from '@/store/settingsStore'
import AccountDialog from './AccountDialog.vue'

vi.mock('@/lib/api/Account')

enableAutoUnmount(afterEach)

async function offeredTypes(features: { investmentInstruments: boolean; rsu: boolean }) {
    const pinia = createPinia()
    setActivePinia(pinia)
    Object.assign(useSettingsStore(), features)
    const wrapper = mount(AccountDialog, {
        props: { visible: true, providerId: 1 },
        global: {
            plugins: [PrimeVue, pinia, [VueQueryPlugin, { queryClient: createTestQueryClient() }]],
            directives: { focustrap: {}, tooltip: {} },
            stubs: { teleport: true, transition: false, IconSelect: true }
        }
    })
    await flushPromises()
    const select = wrapper.findAllComponents(Select).find((s) => s.props('name') === 'type')!
    return (select.props('options') as { value: string }[]).map((o) => o.value)
}

describe('AccountDialog', () => {
    beforeEach(() => stubBrowserApis())
    afterEach(() => vi.unstubAllGlobals())

    it.each([
        { investmentInstruments: false, rsu: false, want: [] },
        { investmentInstruments: true, rsu: false, want: ['investment'] },
        { investmentInstruments: true, rsu: true, want: ['investment', 'restrictedstock'] }
    ])(
        'offers $want with instruments $investmentInstruments and RSU $rsu',
        async ({ want, ...features }) => {
            const types = await offeredTypes(features)
            expect(types).toContain('cash')
            expect(types.filter((t) => ['investment', 'restrictedstock'].includes(t))).toEqual(want)
        }
    )
})
