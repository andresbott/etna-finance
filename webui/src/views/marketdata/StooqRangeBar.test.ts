import { describe, it, expect, afterEach } from 'vitest'
import { mount, enableAutoUnmount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createPinia } from 'pinia'
import PrimeVue from 'primevue/config'
import Slider from 'primevue/slider'
import type { StooqPreview } from '@/lib/api/MarketData'
import StooqRangeBar from './StooqRangeBar.vue'
import source from './StooqRangeBar.vue?raw'

enableAutoUnmount(afterEach)

// The axis has 8 days: 7 of the file and 01-14, which only has a stored price. The retention
// starts on 01-05, so the importable days have the edges 1 to 7.
const preview: StooqPreview = {
    ticker: 'ADBE.US',
    first: '2026-01-02',
    last: '2026-01-13',
    retentionStart: '2026-01-05',
    splits: [],
    skippedSplits: [],
    days: [
        { date: '2026-01-02', exists: false },
        { date: '2026-01-05', exists: false },
        { date: '2026-01-06', exists: false },
        { date: '2026-01-07', exists: true },
        { date: '2026-01-09', exists: false },
        { date: '2026-01-12', exists: false },
        { date: '2026-01-13', exists: false }
    ],
    existingOutside: ['2026-01-14'],
    samples: [],
    errors: [],
    errorCount: 0
}

function mountBar(range: [string, string], overrides: Partial<StooqPreview> = {}) {
    const wrapper = mount(StooqRangeBar, {
        props: {
            preview: { ...preview, ...overrides },
            modelValue: range,
            'onUpdate:modelValue': (value: [string, string]) =>
                wrapper.setProps({ modelValue: value })
        },
        global: { plugins: [PrimeVue, createPinia()] }
    })
    return wrapper
}

type Bar = ReturnType<typeof mountBar>

const lastRange = (wrapper: Bar) => wrapper.emitted('update:modelValue')?.at(-1)?.[0]

/** The positions that the slider draws, which come from its own copy of the value. */
const drawnHandles = (wrapper: Bar) =>
    wrapper.findAll('[role="slider"]').map((h) => Number(h.attributes('aria-valuenow')))

/** The place of each part of the bar: before the range, the range, and after it. */
const drawnParts = (wrapper: Bar) =>
    wrapper.findAll<HTMLElement>('.range-part').map((p) => {
        const { left, right, width } = p.element.style
        return { part: p.attributes('data-part'), left, right, width }
    })

/** The handle that the mouse gets when both overlap: the later one, unless a z-index lifts one. */
function topHandle(wrapper: Bar) {
    const [start, end] = wrapper.findAll<HTMLElement>('[role="slider"]')
    const level = (h: typeof start) => Number(h.element.style.zIndex || 0)
    return level(start) > level(end) ? start : end
}

/** Drags a handle with the mouse to an edge of the axis, on a slider of 100 px per day. */
async function drag(wrapper: Bar, handle: ReturnType<typeof topHandle>, edge: number) {
    const slider = wrapper.findComponent(Slider).element as HTMLElement
    Object.defineProperty(slider, 'offsetWidth', { configurable: true, value: 800 })
    await handle.trigger('mousedown')
    const move = new MouseEvent('mousemove')
    Object.defineProperty(move, 'pageX', { value: edge * 100 })
    document.dispatchEvent(move)
    document.dispatchEvent(new MouseEvent('mouseup'))
    await nextTick()
}

describe('StooqRangeBar', () => {
    it('puts the edges of the part to import at the handles, however small the blocks are', () => {
        // the handles are at the edges 2 and 6 of 8
        expect(drawnParts(mountBar(['2026-01-06', '2026-01-12']))).toEqual([
            { part: 'before', left: '', right: '75%', width: '25%' },
            { part: 'range', left: '25%', right: '', width: '50%' },
            { part: 'after', left: '75%', right: '', width: '25%' }
        ])
    })

    it('lets a small part grow away from the end of the bar that is near', () => {
        const rangeOf = (day: string) =>
            drawnParts(mountBar([day, day])).find((p) => p.part === 'range')

        expect(rangeOf('2026-01-05')).toMatchObject({ left: '12.5%', right: '' })
        expect(rangeOf('2026-01-13')).toMatchObject({ left: '', right: '12.5%' })
    })

    it('leaves out a part without days', () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-13'], {
            retentionStart: '2026-01-01',
            days: preview.days.slice(1),
            existingOutside: []
        })
        expect(drawnParts(wrapper)).toEqual([
            { part: 'range', left: '0%', right: '', width: '100%' }
        ])
    })

    it('draws a block per segment, as wide as its share of the days', () => {
        const blocks = mountBar(['2026-01-06', '2026-01-12']).findAll('.range-block')

        expect(blocks.map((b) => b.attributes('data-kind'))).toEqual([
            'blocked',
            'skipped',
            'import',
            'existing',
            'import',
            'skipped',
            'existing'
        ])
        // each part shares its width among its blocks by their days
        expect(blocks.map((b) => (b.element as HTMLElement).style.flexGrow)).toEqual([
            '1',
            '1',
            '1',
            '1',
            '2',
            '1',
            '1'
        ])
    })

    it('gives the slider the scale of the axis and the edges of the range', () => {
        const slider = mountBar(['2026-01-06', '2026-01-12']).findComponent(Slider)

        expect(slider.props('min')).toBe(0)
        expect(slider.props('max')).toBe(8)
        expect(slider.props('modelValue')).toEqual([2, 6])
    })

    it('shows the two dates and the legend', () => {
        const text = mountBar(['2026-01-06', '2026-01-12']).text()

        for (const part of [
            '06/01/2026',
            '12/01/2026',
            'Skipped',
            'To import',
            'Already present',
            'Older than the retention'
        ]) {
            expect(text).toContain(part)
        }
    })

    it('emits the new dates when a handle moves', async () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-13'])

        wrapper.findComponent(Slider).vm.$emit('update:modelValue', [2, 7])
        await nextTick()
        expect(lastRange(wrapper)).toEqual(['2026-01-06', '2026-01-13'])

        wrapper.findComponent(Slider).vm.$emit('update:modelValue', [2, 5])
        await nextTick()
        expect(lastRange(wrapper)).toEqual(['2026-01-06', '2026-01-09'])
    })

    it('puts a handle back that moves into the blocked part, also twice in a row', async () => {
        const wrapper = mountBar(['2026-01-06', '2026-01-13'])
        const start = wrapper.findAll('[role="slider"]')[0]

        for (let i = 0; i < 2; i++) {
            await start.trigger('keydown', { code: 'Home' })
            await nextTick()
            expect(lastRange(wrapper)).toEqual(['2026-01-05', '2026-01-13'])
            expect(drawnHandles(wrapper)).toEqual([1, 7])
        }
    })

    it('lets the mouse free handles that were dragged together at the last day', async () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-13'])
        await drag(wrapper, wrapper.findAll<HTMLElement>('[role="slider"]')[0], 7)
        expect(lastRange(wrapper)).toEqual(['2026-01-13', '2026-01-13'])

        await drag(wrapper, topHandle(wrapper), 2)
        expect(lastRange(wrapper)).toEqual(['2026-01-06', '2026-01-13'])
    })

    it('lets the mouse free handles that were dragged together at the first day', async () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-13'])
        await drag(wrapper, wrapper.findAll<HTMLElement>('[role="slider"]')[1], 1)
        expect(lastRange(wrapper)).toEqual(['2026-01-05', '2026-01-05'])

        await drag(wrapper, topHandle(wrapper), 5)
        expect(lastRange(wrapper)).toEqual(['2026-01-05', '2026-01-09'])
    })

    it('lets the mouse drag the end handle back from the start handle', async () => {
        const wrapper = mountBar(['2026-01-12', '2026-01-13'])
        await drag(wrapper, wrapper.findAll<HTMLElement>('[role="slider"]')[1], 6)
        expect(lastRange(wrapper)).toEqual(['2026-01-12', '2026-01-12'])

        await drag(wrapper, topHandle(wrapper), 7)
        expect(lastRange(wrapper)).toEqual(['2026-01-12', '2026-01-13'])
    })

    it('lets the mouse drag the start handle back from the end handle', async () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-06'])
        await drag(wrapper, wrapper.findAll<HTMLElement>('[role="slider"]')[0], 2)
        expect(lastRange(wrapper)).toEqual(['2026-01-06', '2026-01-06'])

        await drag(wrapper, topHandle(wrapper), 1)
        expect(lastRange(wrapper)).toEqual(['2026-01-05', '2026-01-06'])
    })

    // On a long axis the handles still overlap when they are some days apart
    it('gives the mouse the other handle when the moved one is at its end of the range', async () => {
        const atFirst = mountBar(['2026-01-06', '2026-01-06'])
        await drag(atFirst, atFirst.findAll<HTMLElement>('[role="slider"]')[0], 1)
        await drag(atFirst, topHandle(atFirst), 5)
        expect(lastRange(atFirst)).toEqual(['2026-01-05', '2026-01-09'])

        const atLast = mountBar(['2026-01-12', '2026-01-12'])
        await drag(atLast, atLast.findAll<HTMLElement>('[role="slider"]')[1], 7)
        await drag(atLast, topHandle(atLast), 2)
        expect(lastRange(atLast)).toEqual(['2026-01-06', '2026-01-13'])
    })

    it('follows a range that is set from outside', async () => {
        const wrapper = mountBar(['2026-01-05', '2026-01-13'])
        await wrapper.setProps({ modelValue: ['2026-01-06', '2026-01-09'] })
        expect(drawnHandles(wrapper)).toEqual([2, 5])
    })

    it('takes its colours from the theme variables, which main.ts prefixes with c', () => {
        const variables = [...source.matchAll(/var\((--[a-z]+-)/g)].map((match) => match[1])

        expect(variables).not.toHaveLength(0)
        expect(new Set(variables)).toEqual(new Set(['--c-']))
    })

    it('has no slider when nothing can be imported', () => {
        const wrapper = mountBar(['', ''], { retentionStart: '2026-01-14' })

        expect(wrapper.findComponent(Slider).exists()).toBe(false)
        expect(wrapper.findAll('.range-block').map((b) => b.attributes('data-kind'))).toEqual([
            'blocked',
            'existing',
            'blocked',
            'existing'
        ])
    })
})
