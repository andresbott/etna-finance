<script setup lang="ts">
import { computed } from 'vue'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import type { MortgageSimulatorParams } from '@/lib/api/ToolsData'
import { mortgageYears, type MortgageResult } from '@/lib/simulators/mortgage'
import { useDateFormat } from '@/composables/useDateFormat'
import { getGreenColor, getRedColor, getTextColor } from '@/utils/chartColors'
import { formatAmount } from './format'

use([CanvasRenderer, BarChart, GridComponent, TooltipComponent, LegendComponent])

const props = defineProps<{ params: MortgageSimulatorParams; result: MortgageResult }>()

const { formatDate } = useDateFormat()

const lastMonth = computed(() => props.result.months[props.result.months.length - 1])

const insured = computed(() => props.params.lifeInsurance !== 'none')
const paymentLabel = computed(() =>
    props.params.method === 'linear' ? 'First monthly payment' : 'Monthly payment'
)

function formatRate(rate: number | null): string {
    // Adding 0 turns the -0 of a tiny negative rate into 0
    return rate === null ? '—' : `${(Math.round(rate * 100) / 100 + 0).toFixed(2)} %`
}

const chartOption = computed(() => {
    const years = mortgageYears(props.result.months)
    const bar = (name: string, data: number[], color: string) => ({
        type: 'bar',
        name,
        stack: 'payment',
        data,
        itemStyle: { color }
    })
    return {
        grid: { left: '3%', right: '4%', bottom: '18%', top: '6%', containLabel: true },
        legend: { bottom: 0, textStyle: { color: getTextColor() } },
        tooltip: {
            trigger: 'axis',
            formatter: (items: { dataIndex: number }[]) => {
                const y = years[items[0].dataIndex]
                return [
                    `Year <strong>${y.year}</strong>`,
                    `Principal: ${formatAmount(y.principal)}`,
                    `Interest: ${formatAmount(y.interest)}`
                ].join('<br/>')
            }
        },
        xAxis: {
            type: 'category',
            name: 'Year',
            nameLocation: 'middle',
            nameGap: 25,
            data: years.map((y) => String(y.year)),
            axisLabel: { color: getTextColor() }
        },
        yAxis: {
            type: 'value',
            axisLabel: { formatter: (v: number) => formatAmount(v), color: getTextColor() },
            splitLine: { lineStyle: { type: 'dashed', opacity: 0.4 } }
        },
        series: [
            bar(
                'Principal',
                years.map((y) => y.principal),
                getGreenColor()
            ),
            bar(
                'Interest',
                years.map((y) => y.interest),
                getRedColor()
            )
        ]
    }
})
</script>

<template>
    <div class="results">
        <div class="result-row">
            <span class="result-label">{{ paymentLabel }}</span>
            <span class="main-value" data-testid="monthly-payment">{{
                formatAmount(result.firstTotal, 2)
            }}</span>
        </div>
        <div v-if="insured" class="result-row">
            <span class="result-label">{{ paymentLabel }} without life insurance</span>
            <span class="result-value" data-testid="uninsured-payment">{{
                formatAmount(result.firstPayment, 2)
            }}</span>
        </div>
        <div v-if="params.method === 'linear'" class="result-row">
            <span class="result-label">Last monthly payment</span>
            <span class="result-value" data-testid="last-payment">{{
                formatAmount(result.lastTotal, 2)
            }}</span>
        </div>
        <div class="result-row">
            <span class="result-label">Total interest</span>
            <span class="result-value" data-testid="total-interest">{{
                formatAmount(result.totalInterest)
            }}</span>
        </div>
        <div class="result-row">
            <span class="result-label">Loan and interest paid back</span>
            <span class="result-value">{{ formatAmount(result.totalPaid) }}</span>
        </div>
        <div v-if="insured" class="result-row">
            <span class="result-label">Total life insurance</span>
            <span class="result-value" data-testid="total-insurance">{{
                formatAmount(result.totalInsurance)
            }}</span>
        </div>
        <div class="result-row">
            <span class="result-label">Effective yearly rate</span>
            <span class="result-value" data-testid="effective-rate">{{
                formatRate(result.effectiveRatePct)
            }}</span>
        </div>
        <div v-if="insured" class="result-row">
            <span class="result-label">Effective yearly rate with life insurance</span>
            <span class="result-value" data-testid="insured-rate">{{
                formatRate(result.insuredRatePct)
            }}</span>
        </div>
        <div class="result-row">
            <span class="result-label">Payments</span>
            <span class="result-value"
                >{{ result.months.length }}, the last on {{ formatDate(lastMonth.date) }}</span
            >
        </div>
    </div>

    <VChart :option="chartOption" autoresize class="chart" />
</template>

<style scoped>
.main-value {
    font-size: 1.5rem;
    font-weight: 700;
}

.results {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
}

.result-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 1rem;
}

.result-label {
    color: var(--text-color-secondary);
}

.result-value {
    font-weight: 600;
}

.chart {
    height: 320px;
    width: 100%;
    margin-top: 1.5rem;
}
</style>
