import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Select from 'primevue/select'
import * as api from '@/lib/api/PaperTrading'
import CopyScenarioDialog from './CopyScenarioDialog.vue'
import { instrument, refused, scenario } from './testData'

vi.mock('@/lib/api/PaperTrading')
vi.mock('@/lib/api/Instrument', () => ({
    getInstruments: vi.fn().mockResolvedValue([
        { id: 1, symbol: 'VWRL', name: 'World', currency: 'USD' },
        { id: 2, symbol: 'CSPX', name: 'S&P 500', currency: 'USD' },
        { id: 3, symbol: 'CHSPI', name: 'Swiss', currency: 'CHF' }
    ])
}))

enableAutoUnmount(afterEach)

const deleted = instrument({
    instrumentId: 9,
    symbol: 'Deleted instrument',
    problem: {
        code: 'deleted_instrument',
        instrumentId: 9,
        symbol: 'Deleted instrument',
        currency: '',
        date: null
    }
})

async function mountDialog() {
    const w = mount(CopyScenarioDialog, {
        props: {
            visible: true,
            scenarioId: 1,
            suggestedName: 'World ETF (copy)',
            suggestedDescription: 'plan',
            'onUpdate:visible': (visible: boolean) => w.setProps({ visible })
        },
        attachTo: document.body,
        global: {
            plugins: [PrimeVue, createPinia(), [VueQueryPlugin, { queryClient: new QueryClient() }]]
        }
    })
    await flushPromises()
    return w
}
const copy = async () => {
    const buttons = [...document.querySelectorAll<HTMLElement>('button')]
    buttons.find((b) => b.textContent?.trim() === 'Copy')!.click()
    await flushPromises()
}

describe('CopyScenarioDialog', () => {
    afterEach(() => vi.unstubAllGlobals())
    beforeEach(() => {
        vi.clearAllMocks()
        vi.stubGlobal('matchMedia', () => ({
            matches: false,
            addEventListener: () => {},
            removeEventListener: () => {}
        }))
        vi.mocked(api.getScenario).mockResolvedValue(
            scenario({
                instruments: [
                    instrument(),
                    instrument({ instrumentId: 2, symbol: 'CSPX' }),
                    deleted
                ]
            })
        )
        vi.mocked(api.copyScenario).mockResolvedValue(scenario({ id: 5 }))
    })

    it('lists the instruments of the scenario, and offers only new ones', async () => {
        const selects = (await mountDialog()).findAllComponents(Select)
        expect(selects.map((s) => s.props('placeholder'))).toEqual(['Keep VWRL', 'Keep CSPX'])
        expect(selects[0].props('options')!.map((o: { value: number }) => o.value)).toEqual([3])
    })

    it('sends only the replaced instruments', async () => {
        const w = await mountDialog()
        w.findAllComponents(Select)[1].vm.$emit('update:modelValue', 3)
        await copy()
        expect(api.copyScenario).toHaveBeenCalledWith(1, {
            name: 'World ETF (copy)',
            description: 'plan',
            replace: [{ from: 2, to: 3 }]
        })
        expect(w.props('visible')).toBe(false)
    })

    it('stays open with the message of the server', async () => {
        vi.mocked(api.copyScenario).mockRejectedValue(
            refused(400, 'no price for CHSPI near 2015-01-02')
        )
        const w = await mountDialog()
        await copy()
        expect(document.body.textContent).toContain('no price for CHSPI near 2015-01-02')
        expect(w.props('visible')).toBe(true)
    })
})
