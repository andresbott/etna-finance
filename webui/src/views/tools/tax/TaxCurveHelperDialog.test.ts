import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount, DOMWrapper } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import TaxCurveHelperDialog from './TaxCurveHelperDialog.vue'

// The chart draws on a canvas, which jsdom doesn't have
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

enableAutoUnmount(afterEach)

// Federal tariff, single person: amount and tax
const federal = [
    [43500, 229.2],
    [82000, 1500],
    [141500, 6146.4],
    [184900, 10920.4]
]

async function mountDialog() {
    const wrapper = mount(TaxCurveHelperDialog, {
        props: { visible: false },
        global: { plugins: [PrimeVue] }
    })
    await wrapper.setProps({ visible: true })
    await flushPromises()
    return wrapper
}

const button = (label: string) =>
    Array.from(document.body.querySelectorAll('button')).find(
        (b) => b.textContent?.trim() === label
    ) as HTMLButtonElement

async function fill(index: number, amount: number, tax: number) {
    for (const [label, value] of [
        [`Amount ${index}`, amount],
        [`Tax ${index}`, tax]
    ] as const) {
        const input = new DOMWrapper(document.body.querySelector(`input[aria-label="${label}"]`)!)
        await input.setValue(String(value))
        await input.trigger('blur')
    }
}

describe('TaxCurveHelperDialog', () => {
    it('disables Fit with two rows', async () => {
        await mountDialog()
        await fill(1, 43500, 229.2)
        await fill(2, 82000, 1500)
        expect(button('Fit').disabled).toBe(true)
    })

    it('fits four federal points and applies the curve', async () => {
        const wrapper = await mountDialog()
        for (let i = 0; i < federal.length; i++) await fill(i + 1, federal[i][0], federal[i][1])
        expect(button('Fit').disabled).toBe(false)
        button('Fit').click()
        await flushPromises()
        expect(document.body.textContent).toContain('Top rate')
        expect(button('Apply').disabled).toBe(false)
        button('Apply').click()
        await flushPromises()

        const applied = wrapper.emitted('apply')!
        expect(applied).toHaveLength(1)
        const curve = applied[0][0] as { topRatePct: number }
        expect(curve.topRatePct).toBeGreaterThan(9)
        expect(curve.topRatePct).toBeLessThan(14)
        expect(wrapper.emitted('update:visible')![0]).toEqual([false])
    })

    it('drops the fit when a row is edited after Fit', async () => {
        const wrapper = await mountDialog()
        for (let i = 0; i < federal.length; i++) await fill(i + 1, federal[i][0], federal[i][1])
        button('Fit').click()
        await flushPromises()
        expect(button('Apply').disabled).toBe(false)
        await fill(1, 50000, 400)
        expect(button('Apply').disabled).toBe(true)
        expect(wrapper.emitted('apply')).toBeUndefined()
    })

    it('emits no apply on Cancel', async () => {
        const wrapper = await mountDialog()
        button('Cancel').click()
        await flushPromises()
        expect(wrapper.emitted('apply')).toBeUndefined()
        expect(wrapper.emitted('update:visible')![0]).toEqual([false])
    })
})
