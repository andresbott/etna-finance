<script setup lang="ts">
import { computed } from 'vue'
import Select from 'primevue/select'
import { useInstruments } from '@/composables/useInstruments'

defineProps<{ inputId: string }>()
const model = defineModel<number | null>({ default: null })
/** The currency of the chosen instrument, or an empty text. */
const currency = defineModel<string>('currency', { default: '' })

const { instruments } = useInstruments()
const options = computed(() =>
    (instruments.value ?? []).map((i) => ({
        value: i.id,
        label: `${i.symbol} — ${i.name} (${i.currency})`
    }))
)

function choose(id: number | null) {
    model.value = id
    currency.value = instruments.value?.find((i) => i.id === id)?.currency ?? ''
}
</script>

<template>
    <Select
        :model-value="model"
        :label-id="inputId"
        :options="options"
        option-label="label"
        option-value="value"
        placeholder="Choose an instrument of the stock market"
        filter
        class="w-full"
        @update:model-value="choose"
    />
</template>
