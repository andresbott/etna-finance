<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import Message from 'primevue/message'
import SelectButton from 'primevue/selectbutton'
import DateInput from '@/components/common/DateInput'
import { useDateFormat } from '@/composables/useDateFormat'
import { usePaperTrades } from '@/composables/usePaperTrading'
import { getSuggestedPrice } from '@/lib/api/PaperTrading'
import { getApiErrorMessage } from '@/utils/apiError'
import { formatAmount } from '@/utils/currency'
import { parseLocalDate, toLocalDateString } from '@/utils/date'
import type { PaperTrade, TradeType } from '@/types/paperTrading'
import InstrumentSelect from './InstrumentSelect.vue'

const props = defineProps<{
    scenarioId: number
    /** The trade to change, or null for a new one. */
    trade: PaperTrade | null
}>()
const visible = defineModel<boolean>('visible', { default: false })

const { formatDate, pickerDateFormat } = useDateFormat()
const { createTrade, updateTrade } = usePaperTrades(() => props.scenarioId)

const types: { label: string; value: TradeType }[] = [
    { label: 'Buy', value: 'buy' },
    { label: 'Sell', value: 'sell' }
]
const DECIMALS = { quantity: 6, price: 6, amount: 2 }
type NumberField = keyof typeof DECIMALS

const today = ref(new Date())
const type = ref<TradeType>('buy')
const instrumentId = ref<number | null>(null)
const currency = ref('')
const date = ref<Date | null>(null)
const numbers = ref<Record<NumberField, number | null>>({
    quantity: null,
    price: null,
    amount: null
})
/** Of the shares and the amount, the one that the user typed last. The form calculates the other. */
const leading = ref<'quantity' | 'amount'>('quantity')
const priceTyped = ref(false)

const submitted = ref(false)
const saving = ref(false)
const error = ref('')

/** The stored price for the instrument and the date. */
const suggestion = ref<{ price: number; date: string } | null>(null)
const priceNote = ref('')
let request = 0

function calculate() {
    const n = numbers.value
    if (leading.value === 'quantity') {
        n.amount =
            n.quantity == null || n.price == null
                ? null
                : Math.round(n.quantity * n.price * 100) / 100
    } else {
        n.quantity = n.amount == null || !n.price ? null : n.amount / n.price
    }
}

// A field sends its rounded text back when it loses the focus. That is no input of the user, and
// it would round the shares.
function isEcho(field: NumberField, value: number | null) {
    const current = numbers.value[field]
    if (value == null || current == null) return value === current
    return Math.abs(value - current) <= 0.5000001 * 10 ** -DECIMALS[field]
}

function setNumber(field: NumberField, value: number | null) {
    if (isEcho(field, value)) return
    numbers.value[field] = value
    if (field === 'price') priceTyped.value = value != null
    else leading.value = field
    calculate()
}

function applySuggestion() {
    numbers.value.price = suggestion.value?.price ?? null
    priceTyped.value = false
    calculate()
}

async function loadSuggestion() {
    const current = ++request
    suggestion.value = null
    priceNote.value = ''
    if (!priceTyped.value) applySuggestion()
    if (instrumentId.value == null || !date.value) return
    try {
        const answer = await getSuggestedPrice(instrumentId.value, toLocalDateString(date.value))
        if (current !== request) return
        if (answer.price == null || answer.date == null) {
            priceNote.value = 'No stored price for this date'
            return
        }
        suggestion.value = { price: answer.price, date: answer.date }
        if (!priceTyped.value) applySuggestion()
    } catch (e) {
        if (current === request) {
            priceNote.value = `The stored price did not load: ${getApiErrorMessage(e)}`
        }
    }
}

function setInstrument(id: number | null) {
    instrumentId.value = id
    loadSuggestion()
}

function setDate(value: unknown) {
    date.value = value instanceof Date ? value : null
    loadSuggestion()
}

function reset() {
    const t = props.trade
    today.value = new Date()
    type.value = t?.type ?? 'buy'
    instrumentId.value = t?.instrumentId ?? null
    currency.value = t?.currency ?? ''
    date.value = t ? parseLocalDate(t.date) : null
    numbers.value = {
        quantity: t?.quantity ?? null,
        price: t?.price ?? null,
        amount: t?.amount ?? null
    }
    leading.value = 'quantity'
    priceTyped.value = t != null
    submitted.value = false
    error.value = ''
    loadSuggestion()
}

watch(
    visible,
    (open) => {
        if (open) reset()
        else request++
    },
    { immediate: true }
)

const positive = (v: number | null) => v != null && v > 0
const errors = computed(() => ({
    instrument: instrumentId.value == null ? 'Choose an instrument' : '',
    date: date.value ? '' : 'Choose a date',
    price: positive(numbers.value.price) ? '' : 'Enter a price',
    // The other field needs the price, which has its own message
    quantity: positive(numbers.value[leading.value]) ? '' : 'Enter the shares or the amount'
}))

async function save() {
    submitted.value = true
    error.value = ''
    if (Object.values(errors.value).some(Boolean) || saving.value) return
    const input = {
        type: type.value,
        instrumentId: instrumentId.value!,
        date: toLocalDateString(date.value),
        quantity: numbers.value.quantity!,
        price: numbers.value.price!
    }
    saving.value = true
    try {
        if (props.trade) await updateTrade({ tradeId: props.trade.id, input })
        else await createTrade(input)
        visible.value = false
    } catch (e) {
        error.value = getApiErrorMessage(e)
    } finally {
        saving.value = false
    }
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        :header="trade ? 'Edit trade' : 'Add trade'"
        modal
        :style="{ width: '32rem' }"
    >
        <div class="flex flex-column gap-3">
            <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>
            <SelectButton
                v-model="type"
                :options="types"
                option-label="label"
                option-value="value"
                :allow-empty="false"
                aria-label="Type"
            />
            <div class="paper-field">
                <label for="trade-instrument">Instrument</label>
                <InstrumentSelect
                    v-model:currency="currency"
                    :model-value="instrumentId"
                    input-id="trade-instrument"
                    @update:model-value="setInstrument"
                />
                <small v-if="submitted && errors.instrument" class="paper-error">{{
                    errors.instrument
                }}</small>
            </div>
            <div class="paper-field">
                <label for="trade-date">Date</label>
                <DateInput
                    input-id="trade-date"
                    :model-value="date"
                    :date-format="pickerDateFormat"
                    :max-date="today"
                    show-icon
                    class="w-full"
                    @update:model-value="setDate"
                />
                <small v-if="submitted && errors.date" class="paper-error">{{ errors.date }}</small>
            </div>
            <div class="paper-field">
                <label for="trade-price">Price per share {{ currency && `(${currency})` }}</label>
                <InputNumber
                    :model-value="numbers.price"
                    input-id="trade-price"
                    :min-fraction-digits="2"
                    :max-fraction-digits="DECIMALS.price"
                    class="w-full"
                    @update:model-value="(v) => setNumber('price', v)"
                />
                <small v-if="suggestion" class="text-color-secondary">
                    Closing price on {{ formatDate(parseLocalDate(suggestion.date)) }}:
                    {{ formatAmount(suggestion.price) }}
                    <Button
                        v-if="priceTyped && numbers.price !== suggestion.price"
                        label="Use"
                        link
                        size="small"
                        class="p-0"
                        @click="applySuggestion"
                    />
                </small>
                <small v-else-if="priceNote" class="text-orange-500">{{ priceNote }}</small>
                <small v-if="submitted && errors.price" class="paper-error block">{{
                    errors.price
                }}</small>
            </div>
            <div class="grid">
                <div class="paper-field col-6">
                    <label for="trade-quantity">Shares</label>
                    <InputNumber
                        :model-value="numbers.quantity"
                        input-id="trade-quantity"
                        :min-fraction-digits="0"
                        :max-fraction-digits="DECIMALS.quantity"
                        fluid
                        @update:model-value="(v) => setNumber('quantity', v)"
                    />
                </div>
                <div class="paper-field col-6">
                    <label for="trade-amount">Amount {{ currency && `(${currency})` }}</label>
                    <InputNumber
                        :model-value="numbers.amount"
                        input-id="trade-amount"
                        :min-fraction-digits="2"
                        :max-fraction-digits="DECIMALS.amount"
                        fluid
                        @update:model-value="(v) => setNumber('amount', v)"
                    />
                </div>
                <small v-if="submitted && errors.quantity" class="paper-error col-12 pt-0">{{
                    errors.quantity
                }}</small>
            </div>
        </div>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button label="Save" icon="ti ti-check" :loading="saving" @click="save" />
        </template>
    </Dialog>
</template>

<style scoped src="./form.css"></style>
