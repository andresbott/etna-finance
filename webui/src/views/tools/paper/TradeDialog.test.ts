import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import InputNumber from 'primevue/inputnumber'
import Select from 'primevue/select'
import DateInput from '@/components/common/DateInput'
import * as api from '@/lib/api/PaperTrading'
import type { SuggestedPrice } from '@/types/paperTrading'
import { useSettingsStore } from '@/store/settingsStore'
import TradeDialog from './TradeDialog.vue'
import { refused, trade } from './testData'
import { clickButton, mountPaper, pageText } from './testMount'

vi.mock('@/lib/api/PaperTrading')
vi.mock('@/lib/api/Instrument', () => ({
    getInstruments: vi.fn().mockResolvedValue([
        { id: 1, symbol: 'VWRL', name: 'World', currency: 'USD' },
        { id: 2, symbol: 'CHSPI', name: 'Swiss', currency: 'CHF' }
    ])
}))

enableAutoUnmount(afterEach)

const open = (props = {}) =>
    mountPaper(TradeDialog, { visible: true, scenarioId: 3, trade: null, ...props })

const number = (w: VueWrapper, id: string) =>
    w.findAllComponents(InputNumber).find((c) => c.props('inputId') === id)!
const value = (w: VueWrapper, id: string) => number(w, id).props('modelValue')
async function type(w: VueWrapper, id: string, v: number | null) {
    number(w, id).vm.$emit('update:modelValue', v)
    await flushPromises()
}
async function pick(w: VueWrapper, instrumentId: number | null, date: Date | null) {
    if (instrumentId != null) {
        const select = w.findAllComponents(Select).find((s) => s.props('filter'))!
        select.vm.$emit('update:modelValue', instrumentId)
    }
    if (date) w.findComponent(DateInput).vm.$emit('update:modelValue', date)
    await flushPromises()
}
const jan2 = new Date(2024, 0, 2)
const jan3 = new Date(2024, 0, 3)

describe('TradeDialog', () => {
    afterEach(() => vi.unstubAllGlobals())
    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(api.getSuggestedPrice).mockResolvedValue({ price: 100, date: '2024-01-02' })
        vi.mocked(api.createTrade).mockResolvedValue(trade())
        vi.mocked(api.updateTrade).mockResolvedValue(trade())
    })

    // Each key adds to the text that the field shows, as in a browser
    async function typeDate(text: string) {
        const input = document.querySelector<HTMLInputElement>('#trade-date')!
        input.focus()
        await flushPromises()
        for (const key of text) {
            input.value += key
            input.dispatchEvent(new Event('input', { bubbles: true }))
            await flushPromises()
        }
        return input
    }

    it.each(['2025-08-16', '2025-8-6'])('keeps the date %s that the user types', async (typed) => {
        const w = await open()
        useSettingsStore().dateFormat = 'YYYY-MM-DD'
        await flushPromises()
        const input = await typeDate(typed)
        expect(input.value).toBe(typed)
        input.dispatchEvent(new Event('blur'))
        await pick(w, 1, null)
        const want = typed === '2025-8-6' ? '2025-08-06' : typed
        expect(input.value).toBe(want)
        expect(api.getSuggestedPrice).toHaveBeenLastCalledWith(1, want)
    })

    it('calculates the amount from the shares', async () => {
        const w = await open()
        await pick(w, 1, jan2)
        await type(w, 'trade-quantity', 5)
        expect(value(w, 'trade-amount')).toBe(500)
    })

    it('calculates the shares from the amount', async () => {
        const w = await open()
        await type(w, 'trade-price', 125)
        await type(w, 'trade-amount', 500)
        expect(value(w, 'trade-quantity')).toBe(4)
    })

    it('keeps the field that the user typed last when the price changes', async () => {
        const w = await open()
        await type(w, 'trade-price', 100)
        await type(w, 'trade-amount', 500)
        await type(w, 'trade-price', 50)
        expect([value(w, 'trade-quantity'), value(w, 'trade-amount')]).toEqual([10, 500])

        await type(w, 'trade-quantity', 3)
        await type(w, 'trade-price', 20)
        expect([value(w, 'trade-quantity'), value(w, 'trade-amount')]).toEqual([3, 60])
    })

    it('loads the price of a new date or instrument', async () => {
        const w = await open()
        await pick(w, 1, jan2)
        expect(api.getSuggestedPrice).toHaveBeenLastCalledWith(1, '2024-01-02')
        expect(value(w, 'trade-price')).toBe(100)

        vi.mocked(api.getSuggestedPrice).mockResolvedValue({ price: 90, date: '2024-01-03' })
        await pick(w, 2, jan3)
        expect(api.getSuggestedPrice).toHaveBeenLastCalledWith(2, '2024-01-03')
        expect(value(w, 'trade-price')).toBe(90)
    })

    it('never replaces a price that the user typed, but offers the stored one', async () => {
        const w = await open()
        await pick(w, 1, jan2)
        await type(w, 'trade-price', 77)
        vi.mocked(api.getSuggestedPrice).mockResolvedValue({ price: 90, date: '2024-01-03' })
        await pick(w, null, jan3)
        expect(value(w, 'trade-price')).toBe(77)

        await clickButton('Use')
        expect(value(w, 'trade-price')).toBe(90)
    })

    it('ignores a late price of an old date', async () => {
        let answerOld: (price: SuggestedPrice) => void = () => {}
        vi.mocked(api.getSuggestedPrice)
            .mockReturnValueOnce(new Promise((resolve) => (answerOld = resolve)))
            .mockResolvedValueOnce({ price: 90, date: '2024-01-03' })
        const w = await open()
        await pick(w, 1, jan2)
        await pick(w, null, jan3)
        answerOld({ price: 100, date: '2024-01-02' })
        await flushPromises()
        expect(value(w, 'trade-price')).toBe(90)
    })

    it('removes the old suggestion when there is no price for the new date', async () => {
        const w = await open()
        await pick(w, 1, jan2)
        vi.mocked(api.getSuggestedPrice).mockResolvedValue({ price: null, date: null })
        await pick(w, null, jan3)
        expect(value(w, 'trade-price')).toBeNull()
        expect(pageText()).toContain('No stored price for this date')
    })

    it('sends the shares unrounded, also after the user only visits the field', async () => {
        const w = await open()
        await pick(w, 1, jan2)
        await type(w, 'trade-price', 108.2)
        await type(w, 'trade-amount', 500)
        await type(w, 'trade-quantity', 4.621072) // what the field shows, sent when it loses the focus
        await clickButton('Save')
        expect(api.createTrade).toHaveBeenCalledWith(3, {
            type: 'buy',
            instrumentId: 1,
            date: '2024-01-02',
            quantity: 500 / 108.2,
            price: 108.2
        })
        expect(w.props('visible')).toBe(false)
    })

    it('keeps the price of an edited trade', async () => {
        const w = await open({ trade: trade({ price: 101.5, amount: 1015, type: 'sell' }) })
        expect(value(w, 'trade-price')).toBe(101.5)
        await type(w, 'trade-quantity', 8)
        await clickButton('Save')
        expect(api.updateTrade).toHaveBeenCalledWith(3, 11, {
            type: 'sell',
            instrumentId: 1,
            date: '2023-01-02',
            quantity: 8,
            price: 101.5
        })
    })

    it('says what is missing and sends nothing', async () => {
        await open()
        await clickButton('Save')
        expect(pageText()).toContain('Choose an instrument')
        expect(pageText()).toContain('Enter the shares or the amount')
        expect(pageText()).toContain('Enter a price')
        expect(api.createTrade).not.toHaveBeenCalled()
    })

    it('shows the message of the server and stays open', async () => {
        vi.mocked(api.createTrade).mockRejectedValue(refused(400, 'VWRL has only 3 shares'))
        const w = await open()
        await pick(w, 1, jan2)
        await type(w, 'trade-quantity', 5)
        await clickButton('Save')
        expect(pageText()).toContain('VWRL has only 3 shares')
        expect(w.props('visible')).toBe(true)
    })
})
