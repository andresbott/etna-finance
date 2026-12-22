<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import Message from 'primevue/message'
import Select from 'primevue/select'
import DateInput from '@/components/common/DateInput'
import { useDateFormat } from '@/composables/useDateFormat'
import { usePaperTrades } from '@/composables/usePaperTrading'
import { getApiErrorMessage } from '@/utils/apiError'
import { toLocalDateString } from '@/utils/date'
import type { RecurringInterval } from '@/types/paperTrading'
import InstrumentSelect from './InstrumentSelect.vue'

const props = defineProps<{ scenarioId: number }>()
const visible = defineModel<boolean>('visible', { default: false })
const emit = defineEmits<{ created: [count: number] }>()

const { pickerDateFormat } = useDateFormat()
const { createRecurringBuys } = usePaperTrades(() => props.scenarioId)

const intervals: { label: string; value: RecurringInterval }[] = [
    { label: 'Weekly', value: 'weekly' },
    { label: 'Monthly', value: 'monthly' },
    { label: 'Quarterly', value: 'quarterly' },
    { label: 'Yearly', value: 'yearly' }
]

const today = ref(new Date())
const instrumentId = ref<number | null>(null)
const currency = ref('')
const amount = ref<number | null>(null)
const start = ref<Date | null>(null)
const end = ref<Date | null>(null)
const interval = ref<RecurringInterval>('monthly')

const submitted = ref(false)
const saving = ref(false)
const error = ref('')

watch(
    visible,
    (open) => {
        if (!open) return
        today.value = new Date()
        instrumentId.value = null
        currency.value = ''
        amount.value = null
        start.value = null
        end.value = today.value
        interval.value = 'monthly'
        submitted.value = false
        error.value = ''
    },
    { immediate: true }
)

const errors = computed(() => ({
    instrument: instrumentId.value == null ? 'Choose an instrument' : '',
    amount: amount.value != null && amount.value > 0 ? '' : 'Enter an amount',
    start: start.value ? '' : 'Choose a start date',
    end: end.value ? '' : 'Choose an end date'
}))

async function save() {
    submitted.value = true
    error.value = ''
    if (Object.values(errors.value).some(Boolean) || saving.value) return
    saving.value = true
    try {
        const count = await createRecurringBuys({
            instrumentId: instrumentId.value!,
            amount: amount.value!,
            start: toLocalDateString(start.value),
            end: toLocalDateString(end.value),
            interval: interval.value
        })
        emit('created', count)
        visible.value = false
    } catch (e) {
        error.value = getApiErrorMessage(e)
    } finally {
        saving.value = false
    }
}
</script>

<template>
    <Dialog v-model:visible="visible" header="Add recurring buy" modal :style="{ width: '32rem' }">
        <div class="flex flex-column gap-3">
            <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>
            <div class="paper-field">
                <label for="recurring-instrument">Instrument</label>
                <InstrumentSelect
                    v-model="instrumentId"
                    v-model:currency="currency"
                    input-id="recurring-instrument"
                />
                <small v-if="submitted && errors.instrument" class="paper-error">{{
                    errors.instrument
                }}</small>
            </div>
            <div class="paper-field">
                <label for="recurring-amount"
                    >Amount per buy {{ currency && `(${currency})` }}</label
                >
                <InputNumber
                    v-model="amount"
                    input-id="recurring-amount"
                    :min-fraction-digits="2"
                    :max-fraction-digits="2"
                    class="w-full"
                />
                <small v-if="submitted && errors.amount" class="paper-error">{{
                    errors.amount
                }}</small>
            </div>
            <div class="grid">
                <div class="paper-field col-6">
                    <label for="recurring-start">Start date</label>
                    <DateInput
                        v-model="start"
                        input-id="recurring-start"
                        :date-format="pickerDateFormat"
                        :max-date="today"
                        show-icon
                        fluid
                    />
                    <small v-if="submitted && errors.start" class="paper-error">{{
                        errors.start
                    }}</small>
                </div>
                <div class="paper-field col-6">
                    <label for="recurring-end">End date</label>
                    <DateInput
                        v-model="end"
                        input-id="recurring-end"
                        :date-format="pickerDateFormat"
                        :max-date="today"
                        show-icon
                        fluid
                    />
                    <small v-if="submitted && errors.end" class="paper-error">{{
                        errors.end
                    }}</small>
                </div>
            </div>
            <div class="paper-field">
                <label for="recurring-interval">Interval</label>
                <Select
                    v-model="interval"
                    label-id="recurring-interval"
                    :options="intervals"
                    option-label="label"
                    option-value="value"
                    class="w-full"
                />
            </div>
            <small class="text-color-secondary">
                Each buy uses the closing price of its day, or of the next day with a price. You can
                edit or delete each trade later.
            </small>
        </div>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button label="Create" icon="ti ti-check" :loading="saving" @click="save" />
        </template>
    </Dialog>
</template>

<style scoped src="./form.css"></style>
