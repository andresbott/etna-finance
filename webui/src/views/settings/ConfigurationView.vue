<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import Card from 'primevue/card'
import Tag from 'primevue/tag'
import Message from 'primevue/message'
import Select from 'primevue/select'
import ToggleSwitch from 'primevue/toggleswitch'
import { useQuery } from '@tanstack/vue-query'
import { useSettingsStore } from '@/store/settingsStore'
import { getStats } from '@/lib/api/Stats'
import { getApiErrorMessage } from '@/utils/apiError'
import type { FeatureKey, UserSettings } from '@/types/settings'

const settings = useSettingsStore()

const FEATURES: { key: FeatureKey; label: string; icon: string }[] = [
    { key: 'investmentInstruments', label: 'Investment Instruments', icon: 'ti-chart-line' },
    { key: 'rsu', label: 'RSU (Restricted Stock Units)', icon: 'ti-gift' },
    { key: 'financialSimulator', label: 'Financial Simulator', icon: 'ti-calculator' },
    { key: 'taxSimulator', label: 'Tax Simulator', icon: 'ti-receipt-tax' },
    { key: 'paperTrading', label: 'Paper Trading', icon: 'ti-test-pipe' },
    { key: 'pensionSimulator', label: 'Pension Simulator', icon: 'ti-beach' },
    { key: 'mortgageSimulator', label: 'Mortgage Simulator', icon: 'ti-home-dollar' }
]

const DATE_FORMATS = [
    'YYYY-MM-DD',
    'YYYY/MM/DD',
    'DD/MM/YYYY',
    'DD.MM.YYYY',
    'DD-MM-YYYY',
    'MM/DD/YYYY',
    'DD/MM/YY',
    'DD.MM.YY',
    'MM/DD/YY'
]

// The server accepts more formats than the list: also offer the current one.
const dateFormatOptions = computed(() =>
    [...new Set([settings.dateFormat, ...DATE_FORMATS])].map((value) => ({ value, label: value }))
)

const isSaving = ref(false)
const saveError = ref('')
// The inputs keep their own value. A new key shows the stored one again after a refused change.
const inputsKey = ref(0)

async function save(changes: Partial<UserSettings>) {
    isSaving.value = true
    saveError.value = ''
    try {
        await settings.updateSettings(changes)
    } catch (err) {
        saveError.value = getApiErrorMessage(err)
        inputsKey.value++
    } finally {
        isSaving.value = false
    }
}

// New accounts change which features are required.
onMounted(() => {
    if (!settings.isLoading) settings.fetchSettings()
})

const statsQuery = useQuery({
    queryKey: ['app-stats'],
    queryFn: getStats
})

const logLevelDisplay = computed(() => statsQuery.data?.value?.logLevel || '—')
</script>

<template>
    <div>
        <!-- Error state -->
        <Message
            v-if="settings.error"
            severity="error"
            :closable="false"
            icon="ti ti-alert-triangle"
        >
            Failed to load settings: {{ settings.error }}
        </Message>

        <!-- Loading state -->
        <div
            v-if="settings.isLoading && !settings.isLoaded"
            class="flex justify-content-center p-5"
        >
            <i class="ti ti-loader-2 spin-icon" style="font-size: 2rem"></i>
        </div>

        <div v-else-if="settings.isLoaded" class="flex flex-column gap-3">
            <!-- General Settings -->
            <Card>
                <template #title>
                    <div class="flex align-items-center gap-2">
                        <i class="ti ti-settings"></i>
                        <span>General Settings</span>
                    </div>
                </template>
                <template #content>
                    <Message
                        v-if="saveError"
                        severity="error"
                        :closable="false"
                        icon="ti ti-alert-triangle"
                    >
                        Failed to save the setting: {{ saveError }}
                    </Message>

                    <h4 class="text-sm font-semibold text-color-secondary mt-3 mb-2">General</h4>
                    <div class="settings-list">
                        <div class="setting-item">
                            <div class="setting-label">
                                <i class="ti ti-calendar mr-2"></i>
                                <label for="date-format">Date Format</label>
                            </div>
                            <div class="setting-value">
                                <Select
                                    :key="inputsKey"
                                    :model-value="settings.dateFormat"
                                    label-id="date-format"
                                    :options="dateFormatOptions"
                                    option-label="label"
                                    option-value="value"
                                    :disabled="isSaving"
                                    @update:model-value="(dateFormat) => save({ dateFormat })"
                                />
                            </div>
                        </div>
                    </div>

                    <h4 class="text-sm font-semibold text-color-secondary mt-3 mb-2">Features</h4>
                    <div class="settings-list">
                        <div v-for="f in FEATURES" :key="f.key" class="setting-item">
                            <div class="setting-label">
                                <i :class="['ti', f.icon, 'mr-2']"></i>
                                <div>
                                    <label :for="`feature-${f.key}`">{{ f.label }}</label>
                                    <div
                                        v-if="settings.required[f.key]"
                                        class="text-sm font-normal text-color-secondary"
                                    >
                                        Cannot be turned off: {{ settings.required[f.key] }}
                                    </div>
                                </div>
                            </div>
                            <div class="setting-value">
                                <ToggleSwitch
                                    :key="inputsKey"
                                    :model-value="settings[f.key]"
                                    :input-id="`feature-${f.key}`"
                                    :disabled="isSaving || !!settings.required[f.key]"
                                    @update:model-value="(on) => save({ [f.key]: on })"
                                />
                            </div>
                        </div>
                    </div>

                    <Message
                        severity="info"
                        :closable="false"
                        icon="ti ti-info-circle"
                        class="mt-4"
                    >
                        Only the server configuration file changes the settings below. See the
                        <router-link to="/docs/getting-started/configuration"
                            >documentation</router-link
                        >
                        for details.
                    </Message>

                    <h4 class="text-sm font-semibold text-color-secondary mt-3 mb-2">Currencies</h4>
                    <div class="settings-list">
                        <div class="setting-item">
                            <div class="setting-label">
                                <i class="ti ti-wallet mr-2"></i>
                                <span>Main Currency</span>
                            </div>
                            <div class="setting-value">
                                <Tag :value="settings.mainCurrency" severity="primary" />
                            </div>
                        </div>

                        <div class="setting-item">
                            <div class="setting-label">
                                <i class="ti ti-list mr-2"></i>
                                <span>Available Currencies</span>
                            </div>
                            <div class="setting-value">
                                <div class="flex gap-2 flex-wrap">
                                    <Tag
                                        v-for="currency in settings.currencies"
                                        :key="currency"
                                        :value="currency"
                                        :severity="
                                            currency === settings.mainCurrency
                                                ? 'primary'
                                                : 'secondary'
                                        "
                                    />
                                </div>
                            </div>
                        </div>
                    </div>

                    <h4 class="text-sm font-semibold text-color-secondary mt-3 mb-2">Runtime</h4>
                    <div class="settings-list">
                        <div class="setting-item">
                            <div class="setting-label">
                                <i class="ti ti-file-text mr-2"></i>
                                <span>Log Level</span>
                            </div>
                            <div class="setting-value">
                                <code>{{ logLevelDisplay }}</code>
                            </div>
                        </div>
                    </div>
                </template>
            </Card>
        </div>
    </div>
</template>

<style scoped>
.p-message-enter-active {
    animation: none !important;
}

:deep(.p-message-icon) {
    font-size: 1.5rem !important;
    width: 1.5rem !important;
    height: 1.5rem !important;
}

:deep(.p-message) {
    margin-bottom: 1rem;
}

:deep(.p-message a) {
    color: inherit;
    text-decoration: underline;
}

.settings-list {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}

.setting-item {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 0.75rem;
    background-color: var(--surface-50);
    border-radius: 6px;
    border: 1px solid var(--surface-200);
}

.setting-label {
    display: flex;
    align-items: center;
    font-weight: 500;
    color: var(--text-color);
}

.setting-value {
    color: var(--text-color-secondary);
    font-weight: 600;
}

.setting-value code {
    background-color: var(--surface-100);
    padding: 0.25rem 0.5rem;
    border-radius: 4px;
    font-size: 0.9rem;
}
</style>
