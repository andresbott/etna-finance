<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputNumber from 'primevue/inputnumber'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart, ScatterChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import type { TaxCurve } from '@/lib/api/ToolsData'
import { curveAverageRate } from '@/lib/simulators/tax'
import { fitTaxCurve, type TaxPoint } from '@/lib/simulators/taxCurveFit'

use([CanvasRenderer, LineChart, ScatterChart, GridComponent, TooltipComponent, LegendComponent])

const props = defineProps<{ visible: boolean; start?: TaxCurve }>()
const emit = defineEmits<{
    'update:visible': [value: boolean]
    apply: [curve: TaxCurve]
}>()

interface Row {
    amount: number | null
    tax: number | null
}

const INITIAL_ROWS = 4
const MIN_FIT_ROWS = 3
const CHART_SAMPLES = 50
const CHART_SPAN = 1.5

const emptyRows = (): Row[] =>
    Array.from({ length: INITIAL_ROWS }, () => ({ amount: null, tax: null }))

const rows = ref<Row[]>(emptyRows())
const fit = ref<ReturnType<typeof fitTaxCurve>>(null)

watch(
    () => props.visible,
    (open) => {
        if (!open) return
        rows.value = emptyRows()
        fit.value = null
    }
)

// A fit belongs to the rows it was computed from: any edit drops it
watch(
    rows,
    () => {
        fit.value = null
    },
    { deep: true }
)

const validPoints = computed<TaxPoint[]>(() =>
    rows.value
        .filter((r) => r.amount !== null && r.amount > 0 && r.tax !== null && r.tax >= 0)
        .map((r) => ({ amount: r.amount as number, tax: r.tax as number }))
)
const canFit = computed(() => validPoints.value.length >= MIN_FIT_ROWS)

function addRow() {
    rows.value.push({ amount: null, tax: null })
}

function runFit() {
    fit.value = fitTaxCurve(validPoints.value, props.start)
}

function close() {
    emit('update:visible', false)
}

function apply() {
    if (!fit.value) return
    emit('apply', fit.value.curve)
    close()
}

const chartOption = computed(() => {
    if (!fit.value) return undefined
    const curve = fit.value.curve
    const maxAmount = Math.max(...fit.value.diffs.map((d) => d.amount))
    const top = maxAmount * CHART_SPAN
    const line = Array.from({ length: CHART_SAMPLES }, (_, i) => {
        const amount = (top * i) / (CHART_SAMPLES - 1)
        return [amount, amount * curveAverageRate(amount, curve)]
    })
    return {
        tooltip: { trigger: 'axis' },
        legend: { top: 0 },
        grid: { left: 60, right: 20, top: 40, bottom: 30 },
        xAxis: { type: 'value', name: 'Amount' },
        yAxis: { type: 'value', name: 'Tax' },
        series: [
            { type: 'line', name: 'Fitted', data: line, showSymbol: false, smooth: 0.2 },
            { type: 'scatter', name: 'Points', data: fit.value.diffs.map((d) => [d.amount, d.tax]) }
        ]
    }
})

const fmt = (n: number) => n.toLocaleString(undefined, { maximumFractionDigits: 2 })
</script>

<template>
    <Dialog
        :visible="visible"
        modal
        header="Fit from tax calculator"
        :style="{ width: '48rem' }"
        @update:visible="emit('update:visible', $event)"
    >
        <p class="text-color-secondary mt-0">
            Enter the tax a calculator gives for a few amounts. At least 3 rows are needed.
        </p>
        <div v-for="(row, i) in rows" :key="i" class="flex gap-2 mb-2">
            <InputNumber
                v-model="row.amount"
                :aria-label="`Amount ${i + 1}`"
                placeholder="Amount"
                :min="0"
                :max-fraction-digits="2"
                fluid
            />
            <InputNumber
                v-model="row.tax"
                :aria-label="`Tax ${i + 1}`"
                placeholder="Tax"
                :min="0"
                :max-fraction-digits="2"
                fluid
            />
        </div>
        <div class="flex gap-2 mb-3">
            <Button
                label="Add row"
                icon="ti ti-plus"
                size="small"
                severity="secondary"
                @click="addRow"
            />
            <Button label="Fit" size="small" :disabled="!canFit" @click="runFit" />
        </div>

        <template v-if="fit">
            <p class="m-0 mb-2">
                Top rate {{ fmt(fit.curve.topRatePct) }} %, midpoint {{ fmt(fit.curve.midpoint) }},
                steepness {{ fmt(fit.curve.steepness) }}
            </p>
            <DataTable :value="fit.diffs" size="small" class="mb-3">
                <Column field="amount" header="Amount">
                    <template #body="{ data }">{{ fmt(data.amount) }}</template>
                </Column>
                <Column field="tax" header="Tax">
                    <template #body="{ data }">{{ fmt(data.tax) }}</template>
                </Column>
                <Column field="fitted" header="Fitted">
                    <template #body="{ data }">{{ fmt(data.fitted) }}</template>
                </Column>
                <Column field="diff" header="Difference">
                    <template #body="{ data }">{{ fmt(data.diff) }}</template>
                </Column>
            </DataTable>
            <VChart :option="chartOption" autoresize style="height: 18rem" />
        </template>

        <template #footer>
            <Button label="Cancel" severity="secondary" @click="close" />
            <Button label="Apply" :disabled="!fit" @click="apply" />
        </template>
    </Dialog>
</template>
