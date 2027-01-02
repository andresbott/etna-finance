<script setup lang="ts">
import InputNumber from 'primevue/inputnumber'
import Slider from 'primevue/slider'

// A labelled number field with a slider below it. The field takes values above the slider's range.
withDefaults(
    defineProps<{
        id: string
        label: string
        min?: number
        max?: number // the most the field accepts; no limit without it
        sliderMin?: number
        sliderMax: number
        step: number
        decimals?: number
        suffix?: string
    }>(),
    { min: 0, max: undefined, sliderMin: 0, decimals: 0, suffix: undefined }
)

const value = defineModel<number>({ required: true })
</script>

<template>
    <div class="field">
        <label :id="`${id}Label`" :for="id">{{ label }}</label>
        <div class="field-controls">
            <!-- A cleared field takes its minimum, so it shows the value that the page uses -->
            <InputNumber
                :model-value="value"
                :input-id="id"
                :min="min"
                :max="max"
                :max-fraction-digits="decimals"
                :suffix="suffix"
                class="field-input"
                @update:model-value="value = $event ?? min"
            />
            <Slider
                v-model="value"
                :min="sliderMin"
                :max="sliderMax"
                :step="step"
                class="field-slider"
                :aria-labelledby="`${id}Label`"
            />
        </div>
    </div>
</template>

<style scoped>
.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.field-controls {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    width: 100%;
}

.field-input,
.field-input :deep(input),
.field-slider {
    width: 100%;
}
</style>
