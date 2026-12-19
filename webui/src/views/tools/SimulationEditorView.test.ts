import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { defineComponent, h } from 'vue'
import {
    mount,
    flushPromises,
    enableAutoUnmount,
    DOMWrapper,
    type VueWrapper
} from '@vue/test-utils'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'
import PrimeVue from 'primevue/config'
import ToastService from 'primevue/toastservice'
import Tooltip from 'primevue/tooltip'
import { getCase, createCase, updateCase, type CaseStudy } from '@/lib/api/ToolsData'
import SimulationEditorView from './SimulationEditorView.vue'

// The charts draw on a canvas, which jsdom doesn't have
vi.mock('vue-echarts', () => ({
    default: { name: 'VChart', props: ['option'], render: () => null }
}))

vi.mock('@/lib/api/ToolsData', () => ({
    getCase: vi.fn(),
    createCase: vi.fn(),
    updateCase: vi.fn(),
    listCases: vi.fn(),
    uploadCaseAttachment: vi.fn(),
    getCaseAttachmentUrl: vi.fn(),
    deleteCaseAttachment: vi.fn()
}))

enableAutoUnmount(afterEach)

const List = defineComponent({ setup: () => () => h('div', 'list') })

// The cases the API holds, by id
let stored: Record<number, CaseStudy> = {}

function storedCase(
    id: number,
    toolType: string,
    name: string,
    params: Record<string, unknown> = {}
): CaseStudy {
    return {
        id,
        toolType,
        name,
        description: '',
        expectedAnnualReturn: 0,
        params,
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z'
    }
}

beforeEach(() => {
    vi.mocked(getCase).mockImplementation(async (_toolType, id) => stored[id] as never)
    vi.mocked(updateCase).mockReset()
    vi.mocked(updateCase).mockImplementation(
        async (_toolType, id, payload) => ({ ...stored[id], ...payload }) as never
    )
    vi.mocked(createCase).mockImplementation(async (toolType, payload) => {
        stored[2] = storedCase(2, toolType, payload.name, payload.params as Record<string, unknown>)
        return stored[2] as never
    })
    // The bonds' date picker follows media queries, which jsdom doesn't have
    vi.stubGlobal('matchMedia', (media: string) => ({
        media,
        matches: false,
        addEventListener: () => {},
        removeEventListener: () => {}
    }))
})

afterEach(() => vi.unstubAllGlobals())

// Opens case 1 of the simulator the way the app does, under its route
async function openCase(toolType: string) {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/financial-simulator', component: List },
            { path: '/tools', redirect: '/financial-simulator' },
            { path: '/financial-simulator/:toolType/:id', component: SimulationEditorView }
        ]
    })
    router.push(`/financial-simulator/${toolType}/1`)
    await router.isReady()
    const wrapper = mount(defineComponent({ setup: () => () => h(RouterView) }), {
        global: { plugins: [router, PrimeVue, ToastService], directives: { tooltip: Tooltip } }
    })
    await flushPromises()
    return { router, wrapper }
}

async function clickButton(wrapper: VueWrapper, label: string) {
    await wrapper
        .findAll('button')
        .find((button) => button.text() === label)!
        .trigger('click')
    await flushPromises()
}

// Dialogs render in the body
function dialogButton(label: string): HTMLButtonElement | undefined {
    return Array.from(document.body.querySelectorAll('button')).find(
        (button) => button.textContent?.trim() === label
    )
}

async function typeInDialog(selector: string, value: string) {
    await new DOMWrapper(document.body.querySelector(selector)!).setValue(value)
}

// Types into the first number field of the parameters, which is a parameter on every simulator
async function changeParameter(wrapper: VueWrapper) {
    const input = wrapper.find('.p-inputnumber input')
    await input.setValue('123456')
    await input.trigger('blur')
}

async function rename(wrapper: VueWrapper, name: string) {
    await clickButton(wrapper, 'Edit')
    await typeInDialog('#editName', name)
    dialogButton('Close')!.click()
    await flushPromises()
}

describe.each([
    { toolType: 'portfolio-simulator' },
    { toolType: 'real-estate-simulator' },
    { toolType: 'bonds-simulator' },
    { toolType: 'buy-vs-rent-simulator' }
])('$toolType', ({ toolType }) => {
    beforeEach(() => {
        stored = { 1: storedCase(1, toolType, 'Case') }
    })

    it('leaves without asking when nothing changed', async () => {
        const { router, wrapper } = await openCase(toolType)
        await clickButton(wrapper, 'Back')
        expect(router.currentRoute.value.path).toBe('/financial-simulator')
    })

    it('asks before leaving a renamed case, and stays when told to', async () => {
        const { router, wrapper } = await openCase(toolType)
        await rename(wrapper, 'Renamed')
        await clickButton(wrapper, 'Back')

        expect(dialogButton('Stay')).toBeDefined()
        dialogButton('Stay')!.click()
        await flushPromises()

        expect(router.currentRoute.value.path).toBe(`/financial-simulator/${toolType}/1`)
    })

    it('leaves without asking after saving', async () => {
        const { router, wrapper } = await openCase(toolType)
        await rename(wrapper, 'Renamed')
        await clickButton(wrapper, 'Save')
        await clickButton(wrapper, 'Back')
        expect(router.currentRoute.value.path).toBe('/financial-simulator')
    })

    it('opens the case it saved as, so Save keeps the new name', async () => {
        const { router, wrapper } = await openCase(toolType)
        await clickButton(wrapper, 'Save As')
        await typeInDialog('#caseName', 'Copy')
        dialogButton('Save')!.click()
        await flushPromises()
        expect(router.currentRoute.value.path).toBe(`/financial-simulator/${toolType}/2`)

        await clickButton(wrapper, 'Save')

        const [, id, payload] = vi.mocked(updateCase).mock.calls.at(-1)!
        expect(id).toBe(2)
        expect(payload.name).toBe('Copy')
    })
})

describe('buy-vs-rent-simulator parameters', () => {
    beforeEach(() => {
        stored = { 1: storedCase(1, 'buy-vs-rent-simulator', 'Case') }
        // A changed parameter saves itself a second later
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    })
    afterEach(() => vi.useRealTimers())

    it('saves a changed parameter by itself, so it leaves without asking', async () => {
        const { router, wrapper } = await openCase('buy-vs-rent-simulator')
        await changeParameter(wrapper)
        vi.advanceTimersByTime(1000)
        await flushPromises()
        expect(vi.mocked(updateCase).mock.calls.at(-1)![2].params).toMatchObject({
            purchasePrice: 123456
        })

        await clickButton(wrapper, 'Back')

        expect(router.currentRoute.value.path).toBe('/financial-simulator')
    })
})

// Their parameters are saved with Save; the buy vs rent ones save themselves
describe.each([
    { toolType: 'portfolio-simulator' },
    { toolType: 'real-estate-simulator' },
    { toolType: 'bonds-simulator' }
])('$toolType parameters', ({ toolType }) => {
    beforeEach(() => {
        stored = { 1: storedCase(1, toolType, 'Case') }
    })

    it('asks before leaving with a changed parameter, and leaves when told to', async () => {
        const { router, wrapper } = await openCase(toolType)
        await changeParameter(wrapper)
        await clickButton(wrapper, 'Back')

        expect(dialogButton('Leave without saving')).toBeDefined()
        dialogButton('Leave without saving')!.click()
        await flushPromises()

        expect(router.currentRoute.value.path).toBe('/financial-simulator')
    })

    it('saves the changes before Save As opens the copy, without asking', async () => {
        const { router, wrapper } = await openCase(toolType)
        await changeParameter(wrapper)
        await clickButton(wrapper, 'Save As')
        await typeInDialog('#caseName', 'Copy')
        dialogButton('Save')!.click()
        await flushPromises()

        expect(dialogButton('Stay')).toBeUndefined()
        expect(router.currentRoute.value.path).toBe(`/financial-simulator/${toolType}/2`)
    })
})
