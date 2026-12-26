import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import DatePicker from 'primevue/datepicker'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { deletePriceRange, getPriceHistory, type PriceRecord } from '@/lib/api/MarketData'
import { createTestQueryClient } from '@/test/helpers'
import DeletePriceRangeDialog from './DeletePriceRangeDialog.vue'

vi.mock('@/lib/api/MarketData', () => ({
    getPriceHistory: vi.fn(),
    deletePriceRange: vi.fn()
}))

enableAutoUnmount(afterEach)

const history = (...days: string[]): PriceRecord[] =>
    days.map((time) => ({ symbol: 'ADBE', time, open: 1, high: 1, low: 1, close: 1, volume: 1 }))

function mountDialog() {
    const wrapper = mount(DeletePriceRangeDialog, {
        props: {
            symbol: 'ADBE',
            visible: true,
            'onUpdate:visible': (visible: boolean) => wrapper.setProps({ visible })
        },
        attachTo: document.body,
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ]
        }
    })
    return wrapper
}

type DialogWrapper = ReturnType<typeof mountDialog>

async function settle() {
    // The queries and mutations report their state in a timer
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 0))
    await flushPromises()
}

async function pick(wrapper: DialogWrapper, start: Date | null, end: Date | null) {
    const pickers = wrapper.findAllComponents(DatePicker)
    pickers[0].vm.$emit('update:modelValue', start)
    pickers[1].vm.$emit('update:modelValue', end)
    await settle()
}

const jan = (day: number) => new Date(2026, 0, day)

async function mountWithRange() {
    const wrapper = mountDialog()
    await settle()
    await pick(wrapper, jan(5), jan(7))
    return wrapper
}

const text = () => document.body.textContent ?? ''

const button = (label: string) =>
    [...document.body.querySelectorAll('button')].find((b) => b.textContent?.trim() === label)!

async function clickOk() {
    button('OK').click()
    await settle()
}

const confirmDialog = (wrapper: DialogWrapper) => wrapper.findComponent(ConfirmDialog)

describe('DeletePriceRangeDialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        vi.mocked(getPriceHistory).mockResolvedValue(
            history('2026-01-05', '2026-01-06', '2026-01-07')
        )
        // jsdom has no media queries and no ResizeObserver
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
        vi.stubGlobal(
            'ResizeObserver',
            class {
                observe() {}
                unobserve() {}
                disconnect() {}
            }
        )
    })

    afterEach(() => vi.unstubAllGlobals())

    it('counts the days of the range', async () => {
        await mountWithRange()

        expect(text()).toContain('Delete prices in a range')
        expect(getPriceHistory).toHaveBeenCalledExactlyOnceWith(
            'ADBE',
            '2026-01-05',
            '2026-01-07',
            { real: true }
        )
        expect(text()).toContain('3 days will be deleted')
        expect(button('OK').disabled).toBe(false)
    })

    it('needs both dates', async () => {
        const wrapper = mountDialog()
        await settle()
        expect(button('OK').disabled).toBe(true)

        await pick(wrapper, jan(5), null)
        expect(button('OK').disabled).toBe(true)
        await pick(wrapper, null, jan(7))
        expect(button('OK').disabled).toBe(true)

        expect(text()).not.toContain('will be deleted')
        expect(getPriceHistory).not.toHaveBeenCalled()
    })

    it('says that the end is before the start', async () => {
        const wrapper = mountDialog()
        await settle()
        await pick(wrapper, jan(7), jan(5))

        expect(text()).toContain('The end date is before the start date')
        expect(text()).not.toContain('will be deleted')
        expect(button('OK').disabled).toBe(true)
        expect(getPriceHistory).not.toHaveBeenCalled()
    })

    it('cannot delete a range without prices', async () => {
        vi.mocked(getPriceHistory).mockResolvedValue([])
        await mountWithRange()

        expect(text()).toContain('0 days will be deleted')
        expect(button('OK').disabled).toBe(true)
    })

    it('cannot delete while the days are counted', async () => {
        vi.mocked(getPriceHistory).mockReturnValue(new Promise(() => {}))
        await mountWithRange()

        expect(text()).not.toContain('will be deleted')
        expect(button('OK').disabled).toBe(true)
    })

    it('cannot delete when the count fails', async () => {
        vi.mocked(getPriceHistory).mockRejectedValue(new Error('no network'))
        await mountWithRange()

        expect(text()).toContain('The days could not be counted')
        expect(text()).not.toContain('will be deleted')
        expect(button('OK').disabled).toBe(true)
    })

    it('asks with the count and the dates before it deletes', async () => {
        const wrapper = await mountWithRange()
        await clickOk()

        expect(confirmDialog(wrapper).props('visible')).toBe(true)
        const message = confirmDialog(wrapper).props('message')
        expect(message).toContain('3 days')
        expect(message).toContain('05/01/2026')
        expect(message).toContain('07/01/2026')
        expect(deletePriceRange).not.toHaveBeenCalled()

        button('Ok').parentElement!.querySelectorAll('button')[1].click()
        await settle()

        expect(confirmDialog(wrapper).props('visible')).toBe(false)
        expect(wrapper.props('visible')).toBe(true)
        expect(deletePriceRange).not.toHaveBeenCalled()
    })

    it('deletes once when the confirm fires twice, and closes both dialogs', async () => {
        vi.mocked(deletePriceRange).mockResolvedValue()
        const wrapper = await mountWithRange()
        await clickOk()

        confirmDialog(wrapper).vm.$emit('confirm')
        confirmDialog(wrapper).vm.$emit('confirm')
        await settle()

        expect(deletePriceRange).toHaveBeenCalledExactlyOnceWith('ADBE', '2026-01-05', '2026-01-07')
        expect(confirmDialog(wrapper).props('visible')).toBe(false)
        expect(wrapper.props('visible')).toBe(false)
    })

    it('shows the progress and stays open while the delete runs', async () => {
        vi.mocked(deletePriceRange).mockReturnValue(new Promise(() => {}))
        const wrapper = await mountWithRange()
        await clickOk()
        expect(confirmDialog(wrapper).props('loading')).toBe(false)
        button('Ok').click()
        await settle()
        expect(confirmDialog(wrapper).props('loading')).toBe(true)

        confirmDialog(wrapper).vm.$emit('update:visible', false)
        await settle()

        expect(confirmDialog(wrapper).props('visible')).toBe(true)
        expect(wrapper.props('visible')).toBe(true)
    })

    it('shows the error of a failed delete, stays open and can try again', async () => {
        vi.mocked(deletePriceRange).mockRejectedValueOnce({
            response: { status: 500, data: 'the database is locked' }
        })
        const wrapper = await mountWithRange()
        await clickOk()
        button('Ok').click()
        await settle()

        expect(text()).toContain('the database is locked')
        expect(confirmDialog(wrapper).props('visible')).toBe(true)
        expect(wrapper.props('visible')).toBe(true)

        vi.mocked(deletePriceRange).mockResolvedValueOnce()
        button('Ok').click()
        await settle()
        expect(deletePriceRange).toHaveBeenCalledTimes(2)
        expect(wrapper.props('visible')).toBe(false)
    })

    it('clears the dates when it closes', async () => {
        const wrapper = await mountWithRange()
        button('Cancel').click()
        await settle()
        expect(wrapper.props('visible')).toBe(false)

        await wrapper.setProps({ visible: true })
        await settle()

        const pickers = wrapper.findAllComponents(DatePicker)
        expect(pickers.map((p) => p.props('modelValue'))).toEqual([null, null])
        expect(button('OK').disabled).toBe(true)
    })
})
