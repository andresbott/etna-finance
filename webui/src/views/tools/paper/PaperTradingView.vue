<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import Button from 'primevue/button'
import Column from 'primevue/column'
import DataTable from 'primevue/datatable'
import Message from 'primevue/message'
import VChart from 'vue-echarts'
import { format, use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import { ResponsiveHorizontal } from '@/components/layout'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import SignedNumber from '@/components/investment/SignedNumber.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { usePaperScenarios } from '@/composables/usePaperTrading'
import { getApiErrorMessage } from '@/utils/apiError'
import { formatAmount } from '@/utils/currency'
import { parseLocalDate } from '@/utils/date'
import type { PaperScenarioSummary, ScenarioInput } from '@/types/paperTrading'
import CopyScenarioDialog from './CopyScenarioDialog.vue'
import ScenarioDialog from './ScenarioDialog.vue'
import { problemText } from './problems'

use([CanvasRenderer, LineChart, GridComponent, TooltipComponent, LegendComponent])

const router = useRouter()
const { formatDate } = useDateFormat()
const leftSidebarCollapsed = ref(true)
const { scenarios, isLoading, error, chartLines, chartError, createScenario, deleteScenario } =
    usePaperScenarios()

const notes = (s: PaperScenarioSummary) =>
    [...s.problems, ...s.warnings].map((p) => problemText(p, formatDate))

const open = (id: number) => router.push({ name: 'paper-trading-scenario', params: { id } })

const createVisible = ref(false)
async function create(input: ScenarioInput) {
    const created = await createScenario(input)
    open(created.id)
}

const copyVisible = ref(false)
const copySource = ref<PaperScenarioSummary | null>(null)
const copyName = ref('')

function openCopy(s: PaperScenarioSummary) {
    const base = s.name.replace(/\s*\(copy(?:\s+\d+)?\)$/, '')
    const names = new Set(scenarios.value?.map((other) => other.name))
    let name = `${base} (copy)`
    for (let i = 2; names.has(name); i++) name = `${base} (copy ${i})`
    copyName.value = name
    copySource.value = s
    copyVisible.value = true
}

const deleteVisible = ref(false)
const deleteTarget = ref<PaperScenarioSummary | null>(null)
const deleteError = ref('')

function openDelete(s: PaperScenarioSummary) {
    deleteTarget.value = s
    deleteError.value = ''
    deleteVisible.value = true
}

async function confirmDelete() {
    if (!deleteTarget.value) return
    try {
        await deleteScenario(deleteTarget.value.id)
        deleteVisible.value = false
    } catch (e) {
        deleteError.value = getApiErrorMessage(e)
    }
}

const percent = (v: number) => `${v >= 0 ? '+' : ''}${v.toFixed(1)}%`

interface TooltipParam {
    seriesName: string
    color: string
    value: [string, number | null]
}

const chartOption = computed(() => {
    const lines = (chartLines.value ?? []).filter((l) => l.points.length > 0)
    if (lines.length === 0) return undefined
    return {
        legend: { type: 'scroll', bottom: 0 },
        grid: { left: 60, right: 20, top: 20, bottom: 60 },
        tooltip: {
            trigger: 'axis',
            formatter: (params: TooltipParam[]) => {
                if (params.length === 0) return ''
                const rows = params.map(
                    (p) =>
                        `<span style="display:inline-block;width:10px;height:10px;border-radius:50%;background:${p.color};margin-right:4px"></span>` +
                        `${format.encodeHTML(p.seriesName)}: ${p.value[1] == null ? '—' : percent(p.value[1])}`
                )
                return [formatDate(parseLocalDate(params[0].value[0])), ...rows].join('<br/>')
            }
        },
        xAxis: {
            type: 'time',
            axisLabel: { formatter: (v: number) => formatDate(new Date(v)), hideOverlap: true },
            splitLine: { show: false }
        },
        yAxis: {
            type: 'value',
            axisLabel: { formatter: '{value}%' },
            splitLine: { lineStyle: { type: 'dashed', opacity: 0.4 } }
        },
        series: lines.map((l) => ({
            type: 'line' as const,
            name: l.name,
            // The symbols keep a point visible that has a gap on both sides
            symbolSize: 4,
            data: l.points.map((p) => [p.date, p.returnPct])
        }))
    }
})
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <Card class="mb-3">
                    <template #title>
                        <div class="flex align-items-center justify-content-between">
                            <span>Paper Trading</span>
                            <Button
                                label="New scenario"
                                icon="ti ti-plus"
                                size="small"
                                @click="createVisible = true"
                            />
                        </div>
                    </template>
                    <template #content>
                        <Message v-if="error" severity="error" :closable="false">{{
                            getApiErrorMessage(error)
                        }}</Message>
                        <DataTable
                            v-else-if="isLoading || (scenarios?.length ?? 0) > 0"
                            :value="scenarios"
                            :loading="isLoading"
                            data-key="id"
                            size="small"
                        >
                            <Column header="Name">
                                <template #body="{ data }">
                                    <RouterLink
                                        :to="{
                                            name: 'paper-trading-scenario',
                                            params: { id: data.id }
                                        }"
                                        class="scenario-link"
                                        >{{ data.name }}</RouterLink
                                    >
                                    <div v-if="data.description" class="text-500 text-sm">
                                        {{ data.description }}
                                    </div>
                                    <div
                                        v-for="note in notes(data)"
                                        :key="note"
                                        class="text-orange-500 text-sm"
                                    >
                                        <i class="ti ti-alert-triangle"></i> {{ note }}
                                    </div>
                                </template>
                            </Column>
                            <Column header="Invested">
                                <template #body="{ data }">
                                    <template v-if="data.totals">
                                        {{ formatAmount(data.totals.invested) }}
                                        {{ data.totals.currency }}
                                    </template>
                                    <span v-else class="text-500">—</span>
                                </template>
                            </Column>
                            <Column header="Value">
                                <template #body="{ data }">
                                    <template v-if="data.totals">
                                        {{ formatAmount(data.totals.value) }}
                                        {{ data.totals.currency }}
                                    </template>
                                    <span v-else class="text-500">—</span>
                                </template>
                            </Column>
                            <Column header="Return">
                                <template #body="{ data }">
                                    <SignedNumber
                                        :value="data.totals?.return"
                                        :currency="data.totals?.currency"
                                    />
                                </template>
                            </Column>
                            <Column header="Annualized">
                                <template #body="{ data }">
                                    <SignedNumber
                                        class="font-semibold"
                                        :value="data.totals?.annualized"
                                    />
                                </template>
                            </Column>
                            <Column header="Actions" style="width: 120px">
                                <template #body="{ data }">
                                    <div class="flex gap-2">
                                        <Button
                                            v-tooltip.bottom="'Edit'"
                                            aria-label="Edit"
                                            icon="ti ti-pencil"
                                            text
                                            rounded
                                            class="p-1"
                                            @click="open(data.id)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Copy'"
                                            aria-label="Copy"
                                            icon="ti ti-copy"
                                            text
                                            rounded
                                            class="p-1"
                                            @click="openCopy(data)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Delete'"
                                            aria-label="Delete"
                                            icon="ti ti-trash"
                                            text
                                            rounded
                                            severity="danger"
                                            class="p-1"
                                            @click="openDelete(data)"
                                        />
                                    </div>
                                </template>
                            </Column>
                        </DataTable>
                        <p v-else class="text-color-secondary m-0">
                            No scenarios yet. Create one to simulate trades on past dates.
                        </p>
                        <p class="text-500 text-sm mt-3 mb-0">
                            <i class="ti ti-info-circle"></i> Dividends are not counted.
                        </p>
                    </template>
                </Card>

                <Card v-if="chartOption || chartError">
                    <template #title>Return on the invested money</template>
                    <template #content>
                        <Message v-if="chartError" severity="error" :closable="false">{{
                            getApiErrorMessage(chartError)
                        }}</Message>
                        <VChart v-else :option="chartOption" autoresize class="chart" />
                    </template>
                </Card>

                <ScenarioDialog
                    v-model:visible="createVisible"
                    header="New scenario"
                    save-label="Create"
                    :save="create"
                />
                <CopyScenarioDialog
                    v-if="copySource"
                    v-model:visible="copyVisible"
                    :scenario-id="copySource.id"
                    :suggested-name="copyName"
                    :suggested-description="copySource.description"
                />
                <ConfirmDialog
                    v-model:visible="deleteVisible"
                    title="Delete scenario"
                    message="Delete this scenario and all of its trades?"
                    :name="deleteTarget?.name"
                    :error="deleteError"
                    @confirm="confirmDelete"
                />
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.chart {
    height: 380px;
    width: 100%;
}

.scenario-link {
    font-weight: 600;
    color: var(--c-primary-500);
    text-decoration: none;
}

.scenario-link:hover {
    text-decoration: underline;
}
</style>
