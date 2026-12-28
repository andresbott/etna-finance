<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Column from 'primevue/column'
import DataTable from 'primevue/datatable'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import { useToast } from 'primevue/usetoast'
import FileInput from '@/components/common/FileInput.vue'
import StooqRangeBar from '@/views/marketdata/StooqRangeBar.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { formatPrice, formatVolume, useMarketDataMutations } from '@/composables/useMarketData'
import { previewStooqImport, type StooqPreview, type StooqSplit } from '@/lib/api/MarketData'
import { getApiErrorMessage } from '@/utils/apiError'
import { countNewDays, importBounds, tickerMatches } from '@/utils/stooqRange'

const MAX_FILE_BYTES = 20 * 1024 * 1024

const props = defineProps<{ symbol: string; visible: boolean }>()
const emit = defineEmits<{ 'update:visible': [visible: boolean] }>()

const toast = useToast()
const { formatDate } = useDateFormat()
const { importStooq, isImporting } = useMarketDataMutations(() => props.symbol)

const file = ref<File | null>(null)
const preview = ref<StooqPreview | null>(null)
const range = ref<[string, string]>(['', ''])
const isPreviewing = ref(false)
const error = ref('')

// Each file and each close takes a new number, so that a late preview can tell it is outdated
let previewId = 0

function reset() {
    previewId++
    file.value = null
    preview.value = null
    range.value = ['', '']
    isPreviewing.value = false
    error.value = ''
}

watch([() => props.visible, () => props.symbol], reset)

async function selectFile(picked: File | null) {
    if (isImporting.value) return
    reset()
    if (!picked) return
    const id = previewId
    file.value = picked
    isPreviewing.value = true
    try {
        const result = await previewStooqImport(props.symbol, picked)
        if (id !== previewId) return
        const bounds = importBounds(result)
        range.value = bounds ? [bounds.min, bounds.max] : ['', '']
        preview.value = result
    } catch (e) {
        if (id === previewId) error.value = getApiErrorMessage(e)
    } finally {
        if (id === previewId) isPreviewing.value = false
    }
}

const newDays = computed(() =>
    preview.value ? countNewDays(preview.value.days, range.value[0], range.value[1]) : 0
)

/** Why the previewed file adds nothing, or empty. */
const blockedReason = computed(() => {
    if (!preview.value) return ''
    if (!importBounds(preview.value)) {
        const start = formatDate(preview.value.retentionStart)
        return `Nothing to import: the whole file is older than the price retention, which starts on ${start}.`
    }
    if (newDays.value === 0) {
        return 'Nothing to import: every day in this range already has a price.'
    }
    return ''
})

const canImport = computed(
    () => !!preview.value && !isPreviewing.value && !isImporting.value && !blockedReason.value
)

const hasNoSplits = computed(
    () => preview.value?.splits.length === 0 && preview.value.skippedSplits.length === 0
)

const formatDays = (n: number) => `${n} ${n === 1 ? 'day' : 'days'}`

const formatSplits = (splits: StooqSplit[]) =>
    splits.map((s) => `${formatDate(s.date)} (${s.from} → ${s.to})`).join(', ')

async function submit() {
    if (!canImport.value || !file.value) return
    error.value = ''
    const [start, end] = range.value
    try {
        const { added } = await importStooq({ file: file.value, start, end })
        toast.add({
            severity: 'success',
            summary: 'Import complete',
            detail: `${formatDays(added)} added to ${props.symbol}.`,
            life: 4000
        })
        emit('update:visible', false)
    } catch (e) {
        error.value = getApiErrorMessage(e)
    }
}
</script>

<template>
    <Dialog
        :visible="visible"
        header="Import Stooq prices"
        modal
        class="entry-dialog entry-dialog--wide"
        :closable="!isImporting"
        :close-on-escape="!isImporting"
        @update:visible="emit('update:visible', $event)"
    >
        <div class="flex flex-column gap-3 py-2">
            <FileInput
                :model-value="file"
                accept=".txt,.csv"
                label="Choose Stooq file"
                :max-size-bytes="MAX_FILE_BYTES"
                @update:model-value="selectFile"
            />
            <div v-if="isPreviewing" class="text-color-secondary">
                <i class="ti ti-loader-2 spin-icon"></i> Reading the file…
            </div>
            <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>

            <template v-if="preview">
                <Message
                    v-if="!tickerMatches(preview.ticker, symbol)"
                    severity="warn"
                    :closable="false"
                >
                    The file is for {{ preview.ticker }}, but this instrument is {{ symbol }}.
                </Message>
                <Message v-if="hasNoSplits" severity="warn" :closable="false">
                    No splits are stored for this instrument. If it had splits, add them first, or
                    the old prices can be wrong.
                </Message>
                <Message v-if="preview.skippedSplits.length > 0" severity="warn" :closable="false">
                    The file ends before these splits, so the import leaves them out:
                    {{ formatSplits(preview.skippedSplits) }}. Download a newer file to be sure that
                    the prices are right.
                </Message>

                <div>
                    {{ preview.ticker }}: {{ formatDate(preview.first) }} –
                    {{ formatDate(preview.last) }}
                </div>
                <StooqRangeBar v-model="range" :preview="preview" />
                <div>
                    <strong>{{ formatDays(newDays) }} to add</strong>
                    <div v-if="blockedReason" class="text-color-secondary mt-1">
                        {{ blockedReason }}
                    </div>
                </div>
                <div v-if="preview.splits.length > 0">
                    Splits used: {{ formatSplits(preview.splits) }}
                </div>

                <div v-if="preview.samples.length > 0">
                    <div class="mb-2">Sample prices, converted to the prices of each day</div>
                    <DataTable :value="preview.samples" data-key="time" class="p-datatable-sm">
                        <Column header="Date">
                            <template #body="{ data }">{{ formatDate(data.time) }}</template>
                        </Column>
                        <Column header="Open">
                            <template #body="{ data }">{{ formatPrice(data.open) }}</template>
                        </Column>
                        <Column header="High">
                            <template #body="{ data }">{{ formatPrice(data.high) }}</template>
                        </Column>
                        <Column header="Low">
                            <template #body="{ data }">{{ formatPrice(data.low) }}</template>
                        </Column>
                        <Column header="Close">
                            <template #body="{ data }">{{ formatPrice(data.close) }}</template>
                        </Column>
                        <Column header="Volume">
                            <template #body="{ data }">{{ formatVolume(data.volume) }}</template>
                        </Column>
                    </DataTable>
                </div>

                <div v-if="preview.errorCount > 0">
                    <div>
                        {{ preview.errorCount }} broken
                        {{ preview.errorCount === 1 ? 'row' : 'rows' }}, not imported
                    </div>
                    <ul class="broken-rows text-color-secondary">
                        <li v-for="row in preview.errors" :key="row.line">
                            Line {{ row.line }}: {{ row.msg }}
                        </li>
                        <li v-if="preview.errorCount > preview.errors.length">
                            … and {{ preview.errorCount - preview.errors.length }} more
                        </li>
                    </ul>
                </div>
            </template>
        </div>
        <template #footer>
            <Button
                label="Cancel"
                text
                severity="secondary"
                :disabled="isImporting"
                @click="emit('update:visible', false)"
            />
            <Button
                label="OK"
                icon="ti ti-check"
                :loading="isImporting"
                :disabled="!canImport"
                @click="submit"
            />
        </template>
    </Dialog>
</template>

<style scoped>
.spin-icon {
    display: inline-block;
    animation: spin 1s linear infinite;
}

@keyframes spin {
    to {
        transform: rotate(360deg);
    }
}

.broken-rows {
    max-height: 10rem;
    margin: 0.35rem 0 0;
    padding-left: 1.25rem;
    overflow-y: auto;
    font-size: 0.9rem;
}
</style>
