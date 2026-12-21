import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import type { SetupContext } from 'vue'
import PrimeVue from 'primevue/config'
import IndicatorSettings from './IndicatorSettings.vue'

const BOLLINGER = { enabled: true, period: 20, stdDev: 2 }

function mountBollinger(params: { period: number | null; stdDev: number | null } = BOLLINGER) {
    return mount(IndicatorSettings, {
        props: { type: 'bollinger', params },
        global: {
            plugins: [PrimeVue],
            // The popover only renders its content once open; the stub always does
            stubs: {
                Popover: {
                    setup:
                        (_: unknown, { slots }: SetupContext) =>
                        () =>
                            slots.default?.()
                }
            }
        }
    })
}

describe('IndicatorSettings', () => {
    it('emits one number when a slider moves, and keeps the other settings', async () => {
        const wrapper = mountBollinger()

        const [period, stdDev] = wrapper.findAll('[role="slider"]')
        await period.trigger('keydown', { code: 'ArrowRight' })
        await stdDev.trigger('keydown', { code: 'ArrowLeft' })

        expect(wrapper.emitted('update:params')).toEqual([
            [{ enabled: true, period: 21, stdDev: 2 }],
            [{ enabled: true, period: 20, stdDev: 1.5 }]
        ])
    })

    it('emits null for an emptied number', async () => {
        const wrapper = mountBollinger()

        const input = wrapper.find('input')
        input.element.value = ''
        await input.trigger('blur')

        expect(wrapper.emitted('update:params')).toEqual([
            [{ enabled: true, period: null, stdDev: 2 }]
        ])
    })

    it('puts the slider of an emptied number at its minimum', async () => {
        const wrapper = mountBollinger({ period: null, stdDev: 2 })

        const period = wrapper.find('[role="slider"]')
        expect(period.attributes('style')).toContain('inset-inline-start: 0%')

        await period.trigger('keydown', { code: 'ArrowRight' })
        expect(wrapper.emitted('update:params')).toEqual([[{ period: 3, stdDev: 2 }]])
    })
})
