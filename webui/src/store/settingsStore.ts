import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { getSettings, updateSettings as patchSettings } from '@/lib/api/Settings'
import type { Settings, UserSettings } from '@/types/settings'

export const useSettingsStore = defineStore('settings', () => {
    const isLoaded = ref<boolean>(false)
    const isLoading = ref<boolean>(false)
    const error = ref<string | null>(null)

    const dateFormat = ref<string>('')
    const mainCurrency = ref<string>('')
    const currencies = ref<string[]>([])
    const investmentInstruments = ref<boolean>(false)
    const rsu = ref<boolean>(false)
    const financialSimulator = ref<boolean>(false)
    const taxSimulator = ref<boolean>(false)
    const paperTrading = ref<boolean>(false)
    const pensionSimulator = ref<boolean>(false)
    const mortgageSimulator = ref<boolean>(false)
    // The features that cannot be turned off now, with the reason
    const required = ref<NonNullable<Settings['required']>>({})
    const marketDataSymbols = ref<string[]>([])
    const version = ref<string>('')
    const maxAttachmentSizeMB = ref<number>(10)

    const hasMultipleCurrencies = computed(() => currencies.value.length > 1)

    const apply = (data: Settings) => {
        dateFormat.value = data.dateFormat
        mainCurrency.value = data.mainCurrency
        currencies.value = data.currencies ?? []
        investmentInstruments.value = data.investmentInstruments
        rsu.value = data.rsu
        financialSimulator.value = data.financialSimulator
        taxSimulator.value = data.taxSimulator ?? false
        paperTrading.value = data.paperTrading ?? false
        pensionSimulator.value = data.pensionSimulator ?? false
        mortgageSimulator.value = data.mortgageSimulator ?? false
        required.value = data.required ?? {}
        marketDataSymbols.value = data.marketDataSymbols ?? []
        version.value = data.version ?? ''
        maxAttachmentSizeMB.value = data.maxAttachmentSizeMB || 10
    }

    const fetchSettings = async () => {
        isLoading.value = true
        error.value = null
        try {
            apply(await getSettings())
            isLoaded.value = true
        } catch (err: unknown) {
            console.error('Failed to fetch application settings:', err)
            error.value = err instanceof Error ? err.message : 'Failed to load settings'
        } finally {
            isLoading.value = false
        }
    }

    /** Saves the changes. It throws if the server refuses them, and the settings stay as they are. */
    const updateSettings = async (changes: Partial<UserSettings>) => {
        apply(await patchSettings(changes))
    }

    return {
        isLoaded,
        isLoading,
        error,

        dateFormat,
        mainCurrency,
        currencies,
        investmentInstruments,
        rsu,
        financialSimulator,
        taxSimulator,
        paperTrading,
        pensionSimulator,
        mortgageSimulator,
        required,
        marketDataSymbols,
        version,
        maxAttachmentSizeMB,
        hasMultipleCurrencies,

        fetchSettings,
        updateSettings
    }
})
