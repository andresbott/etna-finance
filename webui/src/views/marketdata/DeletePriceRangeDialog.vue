<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import DatePicker from 'primevue/datepicker'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { useMarketDataMutations, usePriceDayCount } from '@/composables/useMarketData'
import { getApiErrorMessage } from '@/utils/apiError'
import { toLocalDateString } from '@/utils/date'

const props = defineProps<{ symbol: string; visible: boolean }>()
const emit = defineEmits<{ 'update:visible': [visible: boolean] }>()

const { formatDate, pickerDateFormat } = useDateFormat()
const { deletePriceRange } = useMarketDataMutations(() => props.symbol)

// Both dates are inclusive, as YYYY-MM-DD
const start = ref('')
const end = ref('')
const { count, isLoading, isError } = usePriceDayCount(() => props.symbol, start, end)

const confirmVisible = ref(false)
const confirmMessage = ref('')
const deleteError = ref('')
// The pending state of the mutation arrives too late to stop the second click of a double click
const isDeleting = ref(false)

function reset() {
    start.value = ''
    end.value = ''
    confirmVisible.value = false
    deleteError.value = ''
}

watch([() => props.visible, () => props.symbol], reset)

const hasRange = computed(() => !!start.value && !!end.value)
const endBeforeStart = computed(() => hasRange.value && end.value < start.value)
const isCounted = computed(
    () => hasRange.value && !endBeforeStart.value && !isLoading.value && !isError.value
)

const formatDays = (n: number) => `${n} ${n === 1 ? 'day' : 'days'}`

const toPickerDate = (date: string) => (date ? new Date(date + 'T12:00:00') : null)
const fromPickerDate = (d: unknown) => (d instanceof Date ? toLocalDateString(d) : '')

function askConfirm() {
    deleteError.value = ''
    confirmMessage.value = `Delete the prices of ${formatDays(count.value)} of ${props.symbol}, from ${formatDate(start.value)} to ${formatDate(end.value)}?`
    confirmVisible.value = true
}

function setConfirmVisible(visible: boolean) {
    // The confirm dialog shows the error of a failed delete, so it stays while one runs
    if (!isDeleting.value) confirmVisible.value = visible
}

async function confirmDelete() {
    if (isDeleting.value || !confirmVisible.value) return
    isDeleting.value = true
    deleteError.value = ''
    try {
        await deletePriceRange({ start: start.value, end: end.value })
        confirmVisible.value = false
        emit('update:visible', false)
    } catch (e) {
        deleteError.value = getApiErrorMessage(e)
    } finally {
        isDeleting.value = false
    }
}
</script>

<template>
    <Dialog
        :visible="visible"
        header="Delete prices in a range"
        modal
        class="entry-dialog"
        :close-on-escape="!confirmVisible"
        @update:visible="emit('update:visible', $event)"
    >
        <div class="flex flex-column gap-3 py-2">
            <div class="field">
                <label for="delete-range-start">First day</label>
                <DatePicker
                    input-id="delete-range-start"
                    :model-value="toPickerDate(start)"
                    :date-format="pickerDateFormat"
                    show-icon
                    class="w-full"
                    @update:model-value="start = fromPickerDate($event)"
                />
            </div>
            <div class="field">
                <label for="delete-range-end">Last day</label>
                <DatePicker
                    input-id="delete-range-end"
                    :model-value="toPickerDate(end)"
                    :date-format="pickerDateFormat"
                    show-icon
                    class="w-full"
                    @update:model-value="end = fromPickerDate($event)"
                />
            </div>
            <Message v-if="endBeforeStart" severity="error" :closable="false">
                The end date is before the start date.
            </Message>
            <div v-else-if="hasRange && isLoading" class="text-color-secondary">
                <i class="ti ti-loader-2 spin-icon"></i> Counting the days…
            </div>
            <Message v-else-if="hasRange && isError" severity="error" :closable="false">
                The days could not be counted.
            </Message>
            <strong v-else-if="isCounted">{{ formatDays(count) }} will be deleted</strong>
        </div>
        <template #footer>
            <Button
                label="Cancel"
                text
                severity="secondary"
                @click="emit('update:visible', false)"
            />
            <Button
                label="OK"
                icon="ti ti-trash"
                severity="danger"
                :disabled="!isCounted || count === 0"
                @click="askConfirm"
            />
        </template>
    </Dialog>

    <ConfirmDialog
        :visible="confirmVisible"
        title="Delete prices"
        :message="confirmMessage"
        :error="deleteError"
        :loading="isDeleting"
        @update:visible="setConfirmVisible"
        @confirm="confirmDelete"
    />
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

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}
</style>
