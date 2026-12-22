import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises, enableAutoUnmount, type VueWrapper } from '@vue/test-utils'
import InputNumber from 'primevue/inputnumber'
import Select from 'primevue/select'
import DateInput from '@/components/common/DateInput'
import * as api from '@/lib/api/PaperTrading'
import RecurringBuyDialog from './RecurringBuyDialog.vue'
import { refused } from './testData'
import { clickButton, mountPaper, pageText } from './testMount'

vi.mock('@/lib/api/PaperTrading')
vi.mock('@/lib/api/Instrument', () => ({
    getInstruments: vi
        .fn()
        .mockResolvedValue([{ id: 1, symbol: 'VWRL', name: 'World', currency: 'USD' }])
}))

enableAutoUnmount(afterEach)

const open = () => mountPaper(RecurringBuyDialog, { visible: true, scenarioId: 3 })
async function fill(w: VueWrapper) {
    w.findAllComponents(Select)[0].vm.$emit('update:modelValue', 1)
    w.findComponent(InputNumber).vm.$emit('update:modelValue', 500)
    w.findAllComponents(DateInput)[0].vm.$emit('update:modelValue', new Date(2022, 0, 3))
    await flushPromises()
}

describe('RecurringBuyDialog', () => {
    afterEach(() => {
        vi.unstubAllGlobals()
        vi.useRealTimers()
    })
    beforeEach(() => {
        vi.clearAllMocks()
        vi.useFakeTimers({ toFake: ['Date'], now: new Date(2024, 5, 28, 10) })
        vi.mocked(api.createRecurringBuys).mockResolvedValue(30)
    })

    it('ends today and tells how many trades it created', async () => {
        const w = await open()
        await fill(w)
        await clickButton('Create')
        expect(api.createRecurringBuys).toHaveBeenCalledWith(3, {
            instrumentId: 1,
            amount: 500,
            start: '2022-01-03',
            end: '2024-06-28',
            interval: 'monthly'
        })
        expect(w.emitted('created')).toEqual([[30]])
        expect(w.props('visible')).toBe(false)
    })

    it('shows the message of the server and keeps the input', async () => {
        const message = 'no price for VWRL near 2022-01-03, the first price is from 2023-05-02'
        vi.mocked(api.createRecurringBuys).mockRejectedValue(refused(400, message))
        const w = await open()
        await fill(w)
        await clickButton('Create')
        expect(pageText()).toContain(message)
        expect(w.props('visible')).toBe(true)
        expect(w.findComponent(InputNumber).props('modelValue')).toBe(500)
    })

    it('says what is missing and sends nothing', async () => {
        await open()
        await clickButton('Create')
        expect(pageText()).toContain('Choose an instrument')
        expect(pageText()).toContain('Enter an amount')
        expect(pageText()).toContain('Choose a start date')
        expect(api.createRecurringBuys).not.toHaveBeenCalled()
    })
})
