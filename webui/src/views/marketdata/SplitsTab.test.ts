import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import DatePicker from 'primevue/datepicker'
import InputNumber from 'primevue/inputnumber'
import { getSplits, createSplit, updateSplit, deleteSplit } from '@/lib/api/MarketData'
import SplitsTab from './SplitsTab.vue'

vi.mock('@/lib/api/MarketData', () => ({
    getSplits: vi.fn(),
    createSplit: vi.fn(),
    updateSplit: vi.fn(),
    deleteSplit: vi.fn()
}))

enableAutoUnmount(afterEach)

function mountTab() {
    return mount(SplitsTab, {
        props: { symbol: 'AAPL' },
        attachTo: document.body,
        global: {
            plugins: [PrimeVue, createPinia(), [VueQueryPlugin, { queryClient: new QueryClient() }]]
        }
    })
}

describe('SplitsTab', () => {
    afterEach(() => vi.unstubAllGlobals())

    beforeEach(() => {
        vi.clearAllMocks()
        // jsdom has no media queries, which the date picker uses
        vi.stubGlobal('matchMedia', (media: string) => ({
            media,
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
        vi.mocked(getSplits).mockResolvedValue([
            { id: 1, date: '2020-08-31', from: 1, to: 4, source: 'import' },
            { id: 2, date: '2024-06-10', from: 1, to: 10, source: 'manual' }
        ])
    })

    it('renders a row per split with its ratio and source', async () => {
        const wrapper = mountTab()
        await flushPromises()

        const rows = wrapper.findAll('tbody tr')
        expect(rows).toHaveLength(2)
        // newest first
        expect(rows[0].text()).toContain('1 → 10')
        expect(rows[0].text()).toContain('Manual')
        expect(rows[1].text()).toContain('1 → 4')
        expect(rows[1].text()).toContain('Imported')
    })

    it('rejects a ratio that is not greater than 0 and a missing date', async () => {
        const wrapper = mountTab()
        await flushPromises()

        await wrapper.find('button .ti-plus').element.closest('button')!.click()
        await flushPromises()
        const save = [...document.body.querySelectorAll('button')].find(
            (b) => b.textContent?.trim() === 'Save'
        )!
        save.click()
        await flushPromises()

        const text = document.body.textContent ?? ''
        expect(text).toContain('Date is required')
        expect(text).toContain('From must be greater than 0')
        expect(text).toContain('To must be greater than 0')
        expect(createSplit).not.toHaveBeenCalled()
    })

    async function openAdd(wrapper: ReturnType<typeof mountTab>) {
        await wrapper.find('button .ti-plus').element.closest('button')!.click()
        await flushPromises()
    }

    function fill(wrapper: ReturnType<typeof mountTab>, date: Date, from: number, to: number) {
        wrapper.findComponent(DatePicker).vm.$emit('update:modelValue', date)
        const numbers = wrapper.findAllComponents(InputNumber)
        numbers[0].vm.$emit('update:modelValue', from)
        numbers[1].vm.$emit('update:modelValue', to)
    }

    async function clickButton(label: string) {
        const button = [...document.body.querySelectorAll('button')].find(
            (b) => b.textContent?.trim() === label
        )!
        button.click()
        await flushPromises()
    }

    it('rejects a future date', async () => {
        const wrapper = mountTab()
        await flushPromises()
        await openAdd(wrapper)

        const future = new Date()
        future.setFullYear(future.getFullYear() + 1)
        fill(wrapper, future, 1, 2)
        await clickButton('Save')

        expect(document.body.textContent).toContain('Date cannot be in the future')
        expect(createSplit).not.toHaveBeenCalled()
    })

    it('creates a split and closes the dialog', async () => {
        vi.mocked(createSplit).mockResolvedValue({ id: 3 })
        const wrapper = mountTab()
        await flushPromises()
        await openAdd(wrapper)

        fill(wrapper, new Date(2024, 0, 15, 12), 1, 2)
        await clickButton('Save')

        expect(createSplit).toHaveBeenCalledWith('AAPL', { date: '2024-01-15', from: 1, to: 2 })
        expect(document.body.textContent).not.toContain('Add split')
    })

    it('shows the error of a failed save and keeps the dialog open', async () => {
        vi.mocked(createSplit).mockRejectedValue({ response: { data: 'split overlaps\n' } })
        const wrapper = mountTab()
        await flushPromises()
        await openAdd(wrapper)

        fill(wrapper, new Date(2024, 0, 15, 12), 1, 2)
        await clickButton('Save')

        expect(document.body.textContent).toContain('split overlaps')
        expect(document.body.textContent).toContain('Add split')
    })

    it('prefills the edit dialog and updates the split', async () => {
        vi.mocked(updateSplit).mockResolvedValue()
        const wrapper = mountTab()
        await flushPromises()

        await wrapper.findAll('tbody tr')[0].find('.ti-pencil').element.closest('button')!.click()
        await flushPromises()

        expect(document.body.textContent).toContain('Edit split')
        const numbers = wrapper.findAllComponents(InputNumber)
        expect(numbers[0].props('modelValue')).toBe(1)
        expect(numbers[1].props('modelValue')).toBe(10)

        numbers[1].vm.$emit('update:modelValue', 20)
        await clickButton('Save')

        expect(updateSplit).toHaveBeenCalledWith('AAPL', 2, {
            date: '2024-06-10',
            from: 1,
            to: 20
        })
    })

    async function openDelete(wrapper: ReturnType<typeof mountTab>, row: number) {
        const trash = wrapper.findAll('tbody tr')[row].find('.ti-trash')
        await trash.element.closest('button')!.click()
        await flushPromises()
    }

    it('says in the delete confirm that the import will not add an imported split again', async () => {
        const wrapper = mountTab()
        await flushPromises()
        await openDelete(wrapper, 1)

        expect(document.body.textContent).toContain('the import will not add it again')
        expect(deleteSplit).not.toHaveBeenCalled()
    })

    it('does not mention the import in the delete confirm of a manual split', async () => {
        const wrapper = mountTab()
        await flushPromises()
        await openDelete(wrapper, 0)

        expect(document.body.textContent).toContain('Remove this split?')
        expect(document.body.textContent).not.toContain('the import will not add it again')
    })

    it('deletes the split when confirmed', async () => {
        vi.mocked(deleteSplit).mockResolvedValue()
        const wrapper = mountTab()
        await flushPromises()
        await openDelete(wrapper, 1)
        await clickButton('Ok')

        expect(deleteSplit).toHaveBeenCalledWith('AAPL', 1)
        expect(document.body.textContent).not.toContain('Delete split')
    })

    it('shows the error of a failed delete', async () => {
        vi.mocked(deleteSplit).mockRejectedValue({ message: 'boom' })
        const wrapper = mountTab()
        await flushPromises()
        await openDelete(wrapper, 1)
        await clickButton('Ok')

        expect(document.body.textContent).toContain('boom')
    })
})
