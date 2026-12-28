import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import FileInput from '@/components/common/FileInput.vue'
import { importStooq, previewStooqImport, type StooqPreview } from '@/lib/api/MarketData'
import { createTestQueryClient } from '@/test/helpers'
import StooqImportDialog from './StooqImportDialog.vue'
import StooqRangeBar from './StooqRangeBar.vue'

vi.mock('@/lib/api/MarketData', () => ({
    previewStooqImport: vi.fn(),
    importStooq: vi.fn()
}))

enableAutoUnmount(afterEach)

const file = new File(['data'], 'adbe_us_d.txt')

// 01-02 is older than the retention and 01-07 has a price, so 3 days are new
function makePreview(overrides: Partial<StooqPreview> = {}): StooqPreview {
    return {
        ticker: 'ADBE.US',
        first: '2026-01-02',
        last: '2026-01-09',
        retentionStart: '2026-01-05',
        splits: [{ date: '2005-05-24', from: 1, to: 2 }],
        skippedSplits: [],
        days: [
            { date: '2026-01-02', exists: false },
            { date: '2026-01-05', exists: false },
            { date: '2026-01-06', exists: false },
            { date: '2026-01-07', exists: true },
            { date: '2026-01-09', exists: false }
        ],
        existingOutside: [],
        samples: [
            { time: '2026-01-05', open: 331, high: 334, low: 330, close: 333.25, volume: 2500000 }
        ],
        errors: [],
        errorCount: 0,
        ...overrides
    }
}

function mountDialog() {
    const wrapper = mount(StooqImportDialog, {
        props: {
            symbol: 'ADBE',
            visible: true,
            'onUpdate:visible': (visible: boolean) => wrapper.setProps({ visible })
        },
        attachTo: document.body,
        global: {
            plugins: [
                PrimeVue,
                ToastService,
                createPinia(),
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ]
        }
    })
    return wrapper
}

type DialogWrapper = ReturnType<typeof mountDialog>

async function pick(wrapper: DialogWrapper, picked: File | null = file) {
    wrapper.findComponent(FileInput).vm.$emit('update:modelValue', picked)
    await flushPromises()
}

async function mountWithPreview(overrides: Partial<StooqPreview> = {}) {
    vi.mocked(previewStooqImport).mockResolvedValue(makePreview(overrides))
    const wrapper = mountDialog()
    await flushPromises()
    await pick(wrapper)
    return wrapper
}

const text = () => document.body.textContent ?? ''

const button = (label: string) =>
    [...document.body.querySelectorAll('button')].find((b) => b.textContent?.trim() === label)!

async function clickOk() {
    button('OK').click()
    await flushPromises()
}

describe('StooqImportDialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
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

    it('waits for a file', async () => {
        mountDialog()
        await flushPromises()

        expect(text()).toContain('Import Stooq prices')
        expect(button('OK').disabled).toBe(true)
        expect(previewStooqImport).not.toHaveBeenCalled()
    })

    it('previews the file and selects everything that can be imported', async () => {
        const wrapper = await mountWithPreview()

        expect(previewStooqImport).toHaveBeenCalledWith('ADBE', file)
        expect(wrapper.findComponent(StooqRangeBar).props('modelValue')).toEqual([
            '2026-01-05',
            '2026-01-09'
        ])
        expect(text()).toContain('3 days to add')
        expect(text()).toContain('02/01/2026')
        expect(text()).toContain('24/05/2005 (1 → 2)')
        expect(text()).toContain('333.25')
        expect(button('OK').disabled).toBe(false)
        expect(document.body.querySelectorAll('.p-message')).toHaveLength(0)
    })

    it('warns when the ticker of the file is another one, without blocking', async () => {
        await mountWithPreview({ ticker: 'MSFT.US' })

        expect(text()).toContain('The file is for MSFT.US, but this instrument is ADBE')
        expect(button('OK').disabled).toBe(false)
    })

    it('warns when no splits are stored, without blocking', async () => {
        await mountWithPreview({ splits: [] })

        expect(text()).toContain('No splits are stored for this instrument')
        expect(button('OK').disabled).toBe(false)
    })

    it('warns about newer splits that were left out, without blocking', async () => {
        await mountWithPreview({
            splits: [],
            skippedSplits: [{ date: '2026-01-20', from: 1, to: 4 }]
        })

        expect(text()).toContain('20/01/2026 (1 → 4)')
        expect(text()).toContain('Download a newer file')
        expect(text()).not.toContain('No splits are stored')
        expect(button('OK').disabled).toBe(false)
    })

    it('lists the broken rows and says how many more there are', async () => {
        await mountWithPreview({
            errors: [
                { line: 12, msg: 'invalid date' },
                { line: 15, msg: 'invalid close' }
            ],
            errorCount: 30
        })

        expect(text()).toContain('30 broken rows')
        expect(text()).toContain('Line 12: invalid date')
        expect(text()).toContain('Line 15: invalid close')
        expect(text()).toContain('28 more')
    })

    it('says why OK is disabled when every day has a price', async () => {
        await mountWithPreview({
            days: [
                { date: '2026-01-05', exists: true },
                { date: '2026-01-06', exists: true }
            ],
            samples: []
        })

        expect(text()).toContain('0 days to add')
        expect(text()).toContain('every day in this range already has a price')
        expect(button('OK').disabled).toBe(true)
    })

    it('says why OK is disabled when the whole file is older than the retention', async () => {
        await mountWithPreview({ retentionStart: '2026-02-01', samples: [] })

        expect(text()).toContain('the whole file is older than the price retention')
        expect(text()).toContain('01/02/2026')
        expect(button('OK').disabled).toBe(true)
    })

    it('imports the chosen range, shows the added days and closes', async () => {
        vi.mocked(importStooq).mockResolvedValue({ added: 1 })
        const wrapper = await mountWithPreview()
        const addToast = vi.spyOn(wrapper.vm.$toast, 'add')
        wrapper
            .findComponent(StooqRangeBar)
            .vm.$emit('update:modelValue', ['2026-01-06', '2026-01-07'])
        await flushPromises()
        expect(text()).toContain('1 day to add')

        await clickOk()

        expect(importStooq).toHaveBeenCalledExactlyOnceWith(
            'ADBE',
            file,
            '2026-01-06',
            '2026-01-07'
        )
        expect(addToast).toHaveBeenCalledExactlyOnceWith(
            expect.objectContaining({ severity: 'success', detail: '1 day added to ADBE.' })
        )
        expect(wrapper.props('visible')).toBe(false)
    })

    it('cannot start again, change the file or close while the import runs', async () => {
        vi.mocked(importStooq).mockReturnValue(new Promise(() => {}))
        const wrapper = await mountWithPreview()
        await clickOk()

        expect(button('OK').disabled).toBe(true)
        expect(button('Cancel').disabled).toBe(true)
        await pick(wrapper, null)
        expect(wrapper.findComponent(FileInput).props('modelValue')).toBe(file)
    })

    it('shows the error of a failed preview', async () => {
        vi.mocked(previewStooqImport).mockRejectedValue({
            response: { status: 400, data: 'not a Stooq daily file' }
        })
        const wrapper = mountDialog()
        await flushPromises()
        await pick(wrapper)

        expect(text()).toContain('not a Stooq daily file')
        expect(button('OK').disabled).toBe(true)
        expect(wrapper.props('visible')).toBe(true)
    })

    it('shows the error of a failed import and stays open', async () => {
        vi.mocked(importStooq).mockRejectedValue({
            response: { status: 400, data: 'start is before the retention' }
        })
        const wrapper = await mountWithPreview()
        const addToast = vi.spyOn(wrapper.vm.$toast, 'add')
        await clickOk()

        expect(text()).toContain('start is before the retention')
        expect(addToast).not.toHaveBeenCalled()
        expect(wrapper.props('visible')).toBe(true)
        expect(button('OK').disabled).toBe(false)
    })

    it('ignores the late answer for a replaced file', async () => {
        let answerFirst: (p: StooqPreview) => void = () => {}
        vi.mocked(previewStooqImport)
            .mockReturnValueOnce(new Promise((resolve) => (answerFirst = resolve)))
            .mockResolvedValueOnce(makePreview())
        const wrapper = mountDialog()
        await flushPromises()
        await pick(wrapper)
        expect(button('OK').disabled).toBe(true)
        await pick(wrapper, new File(['other'], 'other.txt'))

        answerFirst(makePreview({ ticker: 'MSFT.US' }))
        await flushPromises()

        expect(text()).toContain('ADBE.US')
        expect(text()).not.toContain('MSFT.US')
    })

    it('ignores the late answer after the dialog has closed', async () => {
        let answer: (p: StooqPreview) => void = () => {}
        vi.mocked(previewStooqImport).mockReturnValue(new Promise((resolve) => (answer = resolve)))
        const wrapper = mountDialog()
        await flushPromises()
        await pick(wrapper)
        button('Cancel').click()
        await flushPromises()

        answer(makePreview())
        await flushPromises()
        await wrapper.setProps({ visible: true })
        await flushPromises()

        expect(wrapper.findComponent(FileInput).props('modelValue')).toBeNull()
        expect(wrapper.findComponent(StooqRangeBar).exists()).toBe(false)
    })
})
