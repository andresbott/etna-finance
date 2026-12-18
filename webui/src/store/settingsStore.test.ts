import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { apiClient } from '@/lib/api/client'

vi.mock('@/lib/api/client', () => ({
    apiClient: { get: vi.fn() }
}))

const mockedClient = vi.mocked(apiClient, true)

describe('settingsStore', () => {
    let consoleErrorSpy: ReturnType<typeof vi.spyOn>

    beforeEach(() => {
        setActivePinia(createPinia())
        vi.clearAllMocks()
        consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    })

    afterEach(() => {
        consoleErrorSpy.mockRestore()
    })

    async function importStore() {
        const { useSettingsStore } = await import('./settingsStore')
        return useSettingsStore()
    }

    describe('initial state', () => {
        it('has correct default values', async () => {
            const store = await importStore()

            expect(store.isLoaded).toBe(false)
            expect(store.isLoading).toBe(false)
            expect(store.error).toBeNull()
            expect(store.dateFormat).toBe('')
            expect(store.mainCurrency).toBe('')
            expect(store.currencies).toEqual([])
            expect(store.investmentInstruments).toBe(false)
            expect(store.rsu).toBe(false)
            expect(store.autoEnabled).toEqual([])
            expect(store.marketDataSymbols).toEqual([])
            expect(store.version).toBe('')
        })

        it('hasMultipleCurrencies is false when currencies is empty', async () => {
            const store = await importStore()
            expect(store.hasMultipleCurrencies).toBe(false)
        })
    })

    describe('fetchSettings', () => {
        const mockSettingsResponse = {
            data: {
                dateFormat: 'YYYY-MM-DD',
                mainCurrency: 'USD',
                currencies: ['USD', 'EUR', 'GBP'],
                investmentInstruments: true,
                rsu: true,
                autoEnabled: ['rsu', 'investmentInstruments'],
                marketDataSymbols: ['AAPL', 'GOOGL'],
                version: '1.2.3',
            },
        }

        it('sets all fields on successful fetch', async () => {
            mockedClient.get.mockResolvedValue(mockSettingsResponse)
            const store = await importStore()

            await store.fetchSettings()

            expect(store.isLoaded).toBe(true)
            expect(store.isLoading).toBe(false)
            expect(store.error).toBeNull()
            expect(store.dateFormat).toBe('YYYY-MM-DD')
            expect(store.mainCurrency).toBe('USD')
            expect(store.currencies).toEqual(['USD', 'EUR', 'GBP'])
            expect(store.investmentInstruments).toBe(true)
            expect(store.rsu).toBe(true)
            expect(store.autoEnabled).toEqual(['rsu', 'investmentInstruments'])
            expect(store.marketDataSymbols).toEqual(['AAPL', 'GOOGL'])
            expect(store.version).toBe('1.2.3')
        })

        it('defaults autoEnabled to empty array when not provided', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: 'DD/MM/YYYY',
                    mainCurrency: 'EUR',
                    currencies: ['EUR'],
                    investmentInstruments: true,
                    rsu: true,
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.autoEnabled).toEqual([])
        })

        it('calls the correct endpoint', async () => {
            mockedClient.get.mockResolvedValue(mockSettingsResponse)
            const store = await importStore()

            await store.fetchSettings()

            expect(mockedClient.get).toHaveBeenCalledOnce()
            // The client adds the base URL, so the path must not repeat it.
            expect(mockedClient.get).toHaveBeenCalledWith('/settings')
        })

        it('sets isLoading to true during fetch', async () => {
            let resolvePromise: (value: unknown) => void
            const pendingPromise = new Promise((resolve) => {
                resolvePromise = resolve
            })
            mockedClient.get.mockReturnValue(pendingPromise as any)

            const store = await importStore()
            const fetchPromise = store.fetchSettings()

            expect(store.isLoading).toBe(true)
            expect(store.isLoaded).toBe(false)

            resolvePromise!(mockSettingsResponse)
            await fetchPromise

            expect(store.isLoading).toBe(false)
            expect(store.isLoaded).toBe(true)
        })

        it('defaults currencies to empty array when not provided', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: 'DD/MM/YYYY',
                    mainCurrency: 'EUR',
                    investmentInstruments: false,
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.currencies).toEqual([])
            expect(store.marketDataSymbols).toEqual([])
            expect(store.version).toBe('')
        })

        it('defaults marketDataSymbols to empty array when not provided', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: 'DD/MM/YYYY',
                    mainCurrency: 'EUR',
                    currencies: ['EUR'],
                    investmentInstruments: false,
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.marketDataSymbols).toEqual([])
        })

        it('defaults version to empty string when not provided', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: 'DD/MM/YYYY',
                    mainCurrency: 'EUR',
                    currencies: ['EUR'],
                    investmentInstruments: false,
                    marketDataSymbols: [],
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.version).toBe('')
        })

        it('sets error on fetch failure', async () => {
            mockedClient.get.mockRejectedValue(new Error('Network Error'))
            const store = await importStore()

            await store.fetchSettings()

            expect(store.isLoaded).toBe(false)
            expect(store.isLoading).toBe(false)
            expect(store.error).toBe('Network Error')
        })

        it('sets fallback error message when err.message is empty', async () => {
            mockedClient.get.mockRejectedValue({ message: '' })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.error).toBe('Failed to load settings')
        })

        it('clears previous error on new fetch attempt', async () => {
            mockedClient.get.mockRejectedValueOnce(new Error('First error'))
            const store = await importStore()

            await store.fetchSettings()
            expect(store.error).toBe('First error')

            mockedClient.get.mockResolvedValueOnce(mockSettingsResponse)
            await store.fetchSettings()

            expect(store.error).toBeNull()
            expect(store.isLoaded).toBe(true)
        })

        it('sets isLoading back to false on error', async () => {
            mockedClient.get.mockRejectedValue(new Error('fail'))
            const store = await importStore()

            await store.fetchSettings()

            expect(store.isLoading).toBe(false)
        })

        it('logs error to console on failure', async () => {
            const err = new Error('Network Error')
            mockedClient.get.mockRejectedValue(err)
            const store = await importStore()

            await store.fetchSettings()

            expect(consoleErrorSpy).toHaveBeenCalledWith(
                'Failed to fetch application settings:',
                err,
            )
        })
    })

    describe('hasMultipleCurrencies', () => {
        it('returns false with zero currencies', async () => {
            const store = await importStore()
            expect(store.hasMultipleCurrencies).toBe(false)
        })

        it('returns false with exactly one currency', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: '',
                    mainCurrency: 'USD',
                    currencies: ['USD'],
                    investmentInstruments: false,
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.hasMultipleCurrencies).toBe(false)
        })

        it('returns true with multiple currencies', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: '',
                    mainCurrency: 'USD',
                    currencies: ['USD', 'EUR'],
                    investmentInstruments: false,
                },
            })
            const store = await importStore()

            await store.fetchSettings()

            expect(store.hasMultipleCurrencies).toBe(true)
        })
    })

    describe('$reset', () => {
        it('resets all state to initial values', async () => {
            mockedClient.get.mockResolvedValue({
                data: {
                    dateFormat: 'YYYY-MM-DD',
                    mainCurrency: 'USD',
                    currencies: ['USD', 'EUR'],
                    investmentInstruments: true,
                    rsu: true,
                    autoEnabled: ['rsu'],
                    marketDataSymbols: ['AAPL'],
                    version: '2.0.0',
                },
            })
            const store = await importStore()

            await store.fetchSettings()
            expect(store.isLoaded).toBe(true)
            expect(store.mainCurrency).toBe('USD')
            expect(store.autoEnabled).toEqual(['rsu'])

            store.$reset()

            expect(store.isLoaded).toBe(false)
            expect(store.isLoading).toBe(false)
            expect(store.error).toBeNull()
            expect(store.dateFormat).toBe('')
            expect(store.mainCurrency).toBe('')
            expect(store.currencies).toEqual([])
            expect(store.investmentInstruments).toBe(false)
            expect(store.rsu).toBe(false)
            expect(store.autoEnabled).toEqual([])
            expect(store.marketDataSymbols).toEqual([])
            expect(store.version).toBe('')
            expect(store.hasMultipleCurrencies).toBe(false)
        })

        it('clears error state', async () => {
            mockedClient.get.mockRejectedValue(new Error('fail'))
            const store = await importStore()

            await store.fetchSettings()
            expect(store.error).toBe('fail')

            store.$reset()

            expect(store.error).toBeNull()
        })
    })
})
