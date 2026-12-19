<!-- webui/src/components/marketdata/IndicatorSettings.vue -->
<script setup lang="ts">
import { ref } from 'vue'
import Button from 'primevue/button'
import Popover from 'primevue/popover'
import InputNumber from 'primevue/inputnumber'
import Slider from 'primevue/slider'
import Checkbox from 'primevue/checkbox'

// The settings of all five indicators: each one uses the fields its section shows.
// A number is null after the user empties its field: InputNumber emits null then, though its type says number.
interface IndicatorSettingValues {
    period1?: number | null
    period2?: number | null
    showSecond?: boolean
    period?: number | null
    stdDev?: number | null
    fast?: number | null
    slow?: number | null
    signal?: number | null
}

defineProps<{
    type: 'sma' | 'ema' | 'bollinger' | 'rsi' | 'macd'
    params: IndicatorSettingValues
}>()

defineEmits<{
    (e: 'update:params', value: IndicatorSettingValues): void
}>()

const popoverRef = ref()

// A Slider without `range` emits one number; its type also allows the pair of a range. The type of its value
// refuses null, so the template passes undefined, which puts the handle at the minimum just the same.
const single = (value: number | number[]) => (Array.isArray(value) ? value[0] : value)

function toggle(event: Event) {
    popoverRef.value.toggle(event)
}
</script>

<template>
    <Button
        icon="ti ti-settings"
        text
        size="small"
        severity="secondary"
        class="indicator-settings-btn"
        @click="toggle"
    />
    <Popover ref="popoverRef">
        <div class="indicator-settings">
            <!-- SMA -->
            <template v-if="type === 'sma'">
                <div class="setting-field">
                    <label>Period 1</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period1 ?? undefined"
                            :min="2"
                            :max="500"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period1: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period1"
                            :min="2"
                            :max="500"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period1: $event })
                            "
                        />
                    </div>
                </div>
                <div class="setting-row">
                    <Checkbox
                        :model-value="params.showSecond"
                        :binary="true"
                        input-id="sma-second"
                        @update:model-value="
                            $emit('update:params', { ...params, showSecond: $event })
                        "
                    />
                    <label for="sma-second">Second line</label>
                </div>
                <div v-if="params.showSecond" class="setting-field">
                    <label>Period 2</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period2 ?? undefined"
                            :min="2"
                            :max="500"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period2: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period2"
                            :min="2"
                            :max="500"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period2: $event })
                            "
                        />
                    </div>
                </div>
            </template>

            <!-- EMA -->
            <template v-if="type === 'ema'">
                <div class="setting-field">
                    <label>Period 1</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period1 ?? undefined"
                            :min="2"
                            :max="500"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period1: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period1"
                            :min="2"
                            :max="500"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period1: $event })
                            "
                        />
                    </div>
                </div>
                <div class="setting-row">
                    <Checkbox
                        :model-value="params.showSecond"
                        :binary="true"
                        input-id="ema-second"
                        @update:model-value="
                            $emit('update:params', { ...params, showSecond: $event })
                        "
                    />
                    <label for="ema-second">Second line</label>
                </div>
                <div v-if="params.showSecond" class="setting-field">
                    <label>Period 2</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period2 ?? undefined"
                            :min="2"
                            :max="500"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period2: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period2"
                            :min="2"
                            :max="500"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period2: $event })
                            "
                        />
                    </div>
                </div>
            </template>

            <!-- Bollinger -->
            <template v-if="type === 'bollinger'">
                <div class="setting-field">
                    <label>Period</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period ?? undefined"
                            :min="2"
                            :max="500"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period"
                            :min="2"
                            :max="500"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period: $event })
                            "
                        />
                    </div>
                </div>
                <div class="setting-field">
                    <label>Std Dev</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.stdDev ?? undefined"
                            :min="0.5"
                            :max="5"
                            :step="0.5"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, stdDev: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.stdDev"
                            :min="0.5"
                            :max="5"
                            :step="0.5"
                            :min-fraction-digits="1"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, stdDev: $event })
                            "
                        />
                    </div>
                </div>
            </template>

            <!-- RSI -->
            <template v-if="type === 'rsi'">
                <div class="setting-field">
                    <label>Period</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.period ?? undefined"
                            :min="2"
                            :max="100"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, period: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.period"
                            :min="2"
                            :max="100"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, period: $event })
                            "
                        />
                    </div>
                </div>
            </template>

            <!-- MACD -->
            <template v-if="type === 'macd'">
                <div class="setting-field">
                    <label>Fast</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.fast ?? undefined"
                            :min="2"
                            :max="100"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, fast: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.fast"
                            :min="2"
                            :max="100"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, fast: $event })
                            "
                        />
                    </div>
                </div>
                <div class="setting-field">
                    <label>Slow</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.slow ?? undefined"
                            :min="2"
                            :max="200"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, slow: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.slow"
                            :min="2"
                            :max="200"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, slow: $event })
                            "
                        />
                    </div>
                </div>
                <div class="setting-field">
                    <label>Signal</label>
                    <div class="slider-input-row">
                        <Slider
                            :model-value="params.signal ?? undefined"
                            :min="2"
                            :max="100"
                            class="setting-slider"
                            @update:model-value="
                                $emit('update:params', { ...params, signal: single($event) })
                            "
                        />
                        <InputNumber
                            :model-value="params.signal"
                            :min="2"
                            :max="100"
                            class="setting-input"
                            @update:model-value="
                                $emit('update:params', { ...params, signal: $event })
                            "
                        />
                    </div>
                </div>
            </template>
        </div>
    </Popover>
</template>

<style scoped>
.indicator-settings-btn {
    padding: 0.15rem;
}

.indicator-settings {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    min-width: 260px;
    padding: 0.25rem;
}

.setting-field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
}

.setting-field > label {
    font-size: 0.85rem;
    font-weight: 500;
}

.slider-input-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
}

.setting-slider {
    flex: 1;
}

.setting-input {
    width: 72px;
    flex-shrink: 0;
}

.setting-input :deep(.p-inputnumber-input) {
    width: 72px;
    padding: 0.35rem 0.5rem;
    font-size: 0.85rem;
}

.setting-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
}

.setting-row label {
    font-size: 0.85rem;
    font-weight: 500;
}
</style>
