import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import SettingsCategoriesView from './SettingsCategoriesView.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({ useRouter: () => ({ push }) }))

describe('SettingsCategoriesView', () => {
    it('opens the preview of the re-applied rules', async () => {
        const wrapper = mount(SettingsCategoriesView, {
            global: { plugins: [PrimeVue], stubs: { CategoryTreeTable: true, Tabs: true } }
        })
        const button = wrapper.findAll('button').find((b) => b.text() === 'Re-apply rules')!
        await button.trigger('click')
        expect(push).toHaveBeenCalledWith({ name: 'reapply-rules' })
    })
})
