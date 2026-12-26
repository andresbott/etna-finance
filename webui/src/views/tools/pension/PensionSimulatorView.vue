<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { ref, computed, watch, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import InputNumber from 'primevue/inputnumber'
import Slider from 'primevue/slider'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Textarea from 'primevue/textarea'
import Dialog from 'primevue/dialog'
import Message from 'primevue/message'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart } from 'echarts/charts'
import {
    GridComponent,
    TooltipComponent,
    MarkAreaComponent,
    MarkLineComponent
} from 'echarts/components'
import { useToast } from 'primevue/usetoast'
import {
    getCase,
    createCase,
    updateCase,
    uploadCaseAttachment,
    getCaseAttachmentUrl,
    deleteCaseAttachment,
    type PensionSimulatorParams
} from '@/lib/api/ToolsData'
import {
    PENSION_TOOL_TYPE,
    computePensionPlan,
    defaultPensionParams,
    normalizePensionParams
} from '@/lib/simulators/pension'
import { PENSION_START_AGE } from '@/lib/simulators/ahv'
import FileInput from '@/components/common/FileInput.vue'
import UnsavedChangesGuard from '@/components/common/UnsavedChangesGuard.vue'
import { useUnsavedChanges } from '@/composables/useUnsavedChanges'
import {
    getGreenColor,
    getGreenAreaColor,
    getRedColor,
    getRedAreaColor,
    getTextColor
} from '@/utils/chartColors'

use([
    CanvasRenderer,
    LineChart,
    GridComponent,
    TooltipComponent,
    MarkAreaComponent,
    MarkLineComponent
])

const props = defineProps<{ caseId: number }>()

const BVG_HELP =
    'If you leave your employer before about 58, the pension fund usually moves your savings to a vested benefits account, which pays only a lump sum. Lump sum and mixed options are not covered yet.'
const START_HELP = 'Early or late pension start is not covered yet.'

const router = useRouter()
const toast = useToast()
const leftSidebarCollapsed = ref(true)

const params = ref<PensionSimulatorParams>(defaultPensionParams())

const activeCaseName = ref('')
const activeCaseDescription = ref('')
const activeCaseAttachmentId = ref<number | null>(null)
const selectedAttachmentFile = ref<File | null>(null)

// Cleared fields and the ages' order are fixed here, so what is shown and saved is always valid
function getCurrentParams(): PensionSimulatorParams {
    return normalizePensionParams(params.value)
}

// What Save stores; leaving with changes to it asks first
const { isDirty, markSaved } = useUnsavedChanges(() => ({
    name: activeCaseName.value,
    description: activeCaseDescription.value,
    params: getCurrentParams()
}))

const plan = computed(() => computePensionPlan(getCurrentParams()))

const showSaveDialog = ref(false)
const saveName = ref('')
const saveDescription = ref('')
const showEditDialog = ref(false)

function openSaveAsDialog() {
    saveName.value = activeCaseName.value ? activeCaseName.value + ' (copy)' : ''
    saveDescription.value = activeCaseDescription.value
    showSaveDialog.value = true
}

async function handleSaveAs() {
    try {
        const created = await createCase(PENSION_TOOL_TYPE, {
            name: saveName.value,
            description: saveDescription.value,
            expectedAnnualReturn: 0,
            params: getCurrentParams()
        })
        showSaveDialog.value = false
        toast.add({
            severity: 'success',
            summary: 'Created',
            detail: `"${created.name}" saved`,
            life: 3000
        })
        // The changes went into the new case, which opens next
        markSaved()
        router.push(`/pension-simulator/${created.id}`)
    } catch (e) {
        console.error('Failed to save scenario:', e)
    }
}

async function handleSave() {
    try {
        await updateCase(PENSION_TOOL_TYPE, props.caseId, {
            name: activeCaseName.value,
            description: activeCaseDescription.value,
            expectedAnnualReturn: 0,
            params: getCurrentParams()
        })
        markSaved()
        toast.add({
            severity: 'success',
            summary: 'Saved',
            detail: `"${activeCaseName.value}" updated`,
            life: 3000
        })
    } catch (e) {
        console.error('Failed to save scenario:', e)
    }
}

async function loadCase() {
    try {
        const cs = await getCase<Partial<PensionSimulatorParams>>(PENSION_TOOL_TYPE, props.caseId)
        params.value = normalizePensionParams(cs.params ?? {})
        activeCaseName.value = cs.name
        activeCaseDescription.value = cs.description ?? ''
        activeCaseAttachmentId.value = cs.attachmentId ?? null
        markSaved()
    } catch (e) {
        console.error('Failed to load case:', e)
    }
}

onMounted(loadCase)
// Save As opens the new case on this same route, so the page loads again for it
watch(() => props.caseId, loadCase)

// The tool never uses a stop age below the age today, so the field follows it up
watch(
    () => params.value.ageToday,
    (age) => {
        if (typeof age === 'number' && params.value.stopAge < age) params.value.stopAge = age
    }
)

watch(selectedAttachmentFile, async (file) => {
    if (!file) return
    try {
        const result = await uploadCaseAttachment(PENSION_TOOL_TYPE, props.caseId, file)
        activeCaseAttachmentId.value = result.id
        toast.add({
            severity: 'success',
            summary: 'Uploaded',
            detail: `"${result.originalName}" attached`,
            life: 3000
        })
    } catch (e) {
        console.error('Failed to upload attachment:', e)
        toast.add({
            severity: 'error',
            summary: 'Error',
            detail: 'Failed to upload attachment',
            life: 3000
        })
    }
    selectedAttachmentFile.value = null
})

async function handleAttachmentDelete() {
    try {
        await deleteCaseAttachment(PENSION_TOOL_TYPE, props.caseId)
        activeCaseAttachmentId.value = null
        toast.add({
            severity: 'success',
            summary: 'Removed',
            detail: 'Attachment removed',
            life: 3000
        })
    } catch (e) {
        console.error('Failed to delete attachment:', e)
    }
}

function viewAttachment() {
    window.open(getCaseAttachmentUrl(PENSION_TOOL_TYPE, props.caseId), '_blank')
}

function addBucket() {
    params.value.buckets.push({ name: 'New bucket', value: 0, returnPct: 3 })
}

function removeBucket(index: number) {
    params.value.buckets.splice(index, 1)
}

function formatCurrency(value: number): string {
    const n = Number(value)
    if (Number.isNaN(n)) return '0'
    return new Intl.NumberFormat('en-US', {
        style: 'decimal',
        minimumFractionDigits: 0,
        maximumFractionDigits: 0
    }).format(n)
}

function formatCurrencyShort(value: number): string {
    if (Math.abs(value) >= 1_000_000) return (value / 1_000_000).toFixed(1) + 'M'
    if (Math.abs(value) >= 1_000) return (value / 1_000).toFixed(0) + 'k'
    return formatCurrency(value)
}

// What the non-employed AHV contributions cost in the bridge years; null without a bridge phase
const bridgeContribution = computed(() => {
    if (!plan.value.feasible || plan.value.bridgeMonthly === null) return null
    const bridge = plan.value.years.filter(
        (y) => y.age >= getCurrentParams().stopAge && y.age < PENSION_START_AGE
    )
    if (bridge.length === 0) return null
    const total = bridge.reduce((s, y) => s + y.ahvContribution, 0)
    return { total, average: total / bridge.length }
})

const chartOption = computed(() => {
    const { years } = plan.value
    const current = getCurrentParams()
    if (years.length === 0) return {}
    // Category names are strings: a number on a category axis would be read as an index
    // Each point is the wealth at the end of its year, so it is named by the age at the end
    const ages = years.map((y) => String(y.age + 1))
    const lastAge = years[years.length - 1].age + 1
    const areas = []
    if (current.stopAge < PENSION_START_AGE) {
        areas.push([
            {
                name: 'Bridge',
                // The first point is the end of the first year
                xAxis: String(Math.max(current.stopAge, current.ageToday + 1)),
                itemStyle: { color: getRedAreaColor() }
            },
            { xAxis: String(Math.min(PENSION_START_AGE, lastAge)) }
        ])
    }
    if (PENSION_START_AGE <= lastAge) {
        areas.push([
            {
                name: 'Pension',
                xAxis: String(PENSION_START_AGE),
                itemStyle: { color: getGreenAreaColor() }
            },
            { xAxis: String(lastAge) }
        ])
    }
    return {
        animation: true,
        grid: { left: '3%', right: '4%', bottom: '10%', top: '6%', containLabel: true },
        tooltip: {
            trigger: 'axis',
            formatter: (items: { dataIndex: number }[]) => {
                const y = years[items[0].dataIndex]
                return `Age <strong>${y.age + 1}</strong><br/>Wealth: ${formatCurrency(y.wealth)}`
            }
        },
        xAxis: {
            type: 'category',
            data: ages,
            name: 'Age',
            nameLocation: 'middle',
            nameGap: 25,
            axisLabel: { color: getTextColor() }
        },
        yAxis: {
            type: 'value',
            axisLabel: { formatter: formatCurrencyShort, color: getTextColor() },
            splitLine: { lineStyle: { type: 'dashed', opacity: 0.4 } }
        },
        series: [
            {
                type: 'line',
                name: 'Wealth',
                data: years.map((y) => y.wealth),
                smooth: 0.2,
                showSymbol: false,
                lineStyle: { color: getGreenColor(), width: 2.5 },
                itemStyle: { color: getGreenColor() },
                markArea: { silent: true, data: areas },
                markLine: {
                    silent: true,
                    symbol: 'none',
                    lineStyle: { color: getRedColor(), type: 'dashed' },
                    label: { formatter: 'Buffer' },
                    data: [{ yAxis: current.bufferAmount }]
                }
            }
        ]
    }
})
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <div class="flex align-items-center justify-content-between mb-3">
                    <div class="flex align-items-center gap-2">
                        <Button
                            icon="ti ti-arrow-left"
                            label="Back"
                            text
                            @click="router.push('/pension-simulator')"
                        />
                        <span class="text-xl font-bold"
                            >Pension Simulator : {{ activeCaseName }}</span
                        >
                    </div>
                    <div class="flex align-items-center gap-2">
                        <Button
                            label="Edit"
                            icon="ti ti-pencil"
                            size="small"
                            outlined
                            @click="showEditDialog = true"
                        />
                        <Button
                            label="Save"
                            icon="ti ti-device-floppy"
                            size="small"
                            @click="handleSave()"
                        />
                        <Button
                            label="Save As"
                            icon="ti ti-copy"
                            size="small"
                            outlined
                            @click="openSaveAsDialog()"
                        />
                    </div>
                </div>

                <div class="grid">
                    <div class="col-12 md:col-4">
                        <Card>
                            <template #title>Parameters</template>
                            <template #content>
                                <div class="form-grid">
                                    <h4 class="section">Ages</h4>
                                    <div class="field">
                                        <label for="ageToday">Age today</label>
                                        <InputNumber
                                            v-model="params.ageToday"
                                            input-id="ageToday"
                                            :min="18"
                                            :max="64"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="stopAge">Stop working at</label>
                                        <InputNumber
                                            v-model="params.stopAge"
                                            input-id="stopAge"
                                            :min="params.ageToday"
                                            :max="PENSION_START_AGE"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="pensionStart">
                                            Pension start
                                            <i
                                                v-tooltip="START_HELP"
                                                class="ti ti-help-circle help"
                                                data-testid="start-help"
                                            />
                                        </label>
                                        <InputNumber
                                            :model-value="PENSION_START_AGE"
                                            input-id="pensionStart"
                                            disabled
                                            class="field-input"
                                        />
                                    </div>

                                    <h4 class="section">Wealth buckets</h4>
                                    <div
                                        v-for="(bucket, i) in params.buckets"
                                        :key="i"
                                        class="bucket"
                                    >
                                        <InputText
                                            v-model="bucket.name"
                                            :aria-label="`Bucket ${i + 1} name`"
                                            class="bucket-name"
                                        />
                                        <InputNumber
                                            v-model="bucket.value"
                                            :input-id="`bucketValue${i}`"
                                            :aria-label="`Bucket ${i + 1} value`"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="bucket-value"
                                        />
                                        <InputNumber
                                            v-model="bucket.returnPct"
                                            :input-id="`bucketReturn${i}`"
                                            :aria-label="`Bucket ${i + 1} return %`"
                                            suffix=" %"
                                            :min-fraction-digits="1"
                                            :max-fraction-digits="2"
                                            class="bucket-return"
                                        />
                                        <Button
                                            icon="ti ti-trash"
                                            text
                                            rounded
                                            severity="danger"
                                            size="small"
                                            aria-label="Remove bucket"
                                            :data-testid="`remove-bucket-${i}`"
                                            @click="removeBucket(i)"
                                        />
                                    </div>
                                    <div>
                                        <Button
                                            label="Add bucket"
                                            icon="ti ti-plus"
                                            size="small"
                                            outlined
                                            data-testid="add-bucket"
                                            @click="addBucket()"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="monthlySavings"
                                            >Savings per month until stop age</label
                                        >
                                        <InputNumber
                                            v-model="params.monthlySavings"
                                            input-id="monthlySavings"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>

                                    <h4 class="section">AHV (1st pillar)</h4>
                                    <div class="field">
                                        <label for="ahvAverageIncome"
                                            >Average yearly income (today's CHF)</label
                                        >
                                        <InputNumber
                                            v-model="params.ahvAverageIncome"
                                            input-id="ahvAverageIncome"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="ahvYearsSoFar">Contribution years so far</label>
                                        <InputNumber
                                            v-model="params.ahvYearsSoFar"
                                            input-id="ahvYearsSoFar"
                                            :min="0"
                                            :max="44"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>

                                    <h4 class="section">
                                        2nd pillar
                                        <i
                                            v-tooltip="BVG_HELP"
                                            class="ti ti-help-circle help"
                                            data-testid="bvg-help"
                                        />
                                    </h4>
                                    <div class="field">
                                        <label for="bvgSavings">Savings today</label>
                                        <InputNumber
                                            v-model="params.bvgSavings"
                                            input-id="bvgSavings"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="bvgYearlyContribution"
                                            >Yearly contribution (employee + employer)</label
                                        >
                                        <InputNumber
                                            v-model="params.bvgYearlyContribution"
                                            input-id="bvgYearlyContribution"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="bvgInterestPct">Yearly interest (%)</label>
                                        <InputNumber
                                            v-model="params.bvgInterestPct"
                                            input-id="bvgInterestPct"
                                            :min-fraction-digits="1"
                                            :max-fraction-digits="2"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="bvgConversionRatePct"
                                            >Conversion rate (%)</label
                                        >
                                        <InputNumber
                                            v-model="params.bvgConversionRatePct"
                                            input-id="bvgConversionRatePct"
                                            :min="0"
                                            :min-fraction-digits="1"
                                            :max-fraction-digits="2"
                                            class="field-input"
                                        />
                                    </div>

                                    <h4 class="section">Assumptions</h4>
                                    <div class="field">
                                        <label id="targetAgeLabel"
                                            >Target age: {{ params.targetAge }}</label
                                        >
                                        <Slider
                                            v-model="params.targetAge"
                                            :min="70"
                                            :max="100"
                                            :step="1"
                                            class="field-slider"
                                            aria-labelledby="targetAgeLabel"
                                        />
                                    </div>
                                    <div class="field">
                                        <label for="bufferAmount"
                                            >Buffer at the target age (today's CHF)</label
                                        >
                                        <InputNumber
                                            v-model="params.bufferAmount"
                                            input-id="bufferAmount"
                                            :min="0"
                                            :max-fraction-digits="0"
                                            class="field-input"
                                        />
                                    </div>
                                    <div class="field">
                                        <label id="inflationLabel"
                                            >Inflation:
                                            {{ params.inflationPct.toFixed(1) }} %</label
                                        >
                                        <Slider
                                            v-model="params.inflationPct"
                                            :min="0"
                                            :max="5"
                                            :step="0.1"
                                            class="field-slider"
                                            aria-labelledby="inflationLabel"
                                        />
                                    </div>
                                </div>
                            </template>
                        </Card>
                    </div>
                    <div class="col-12 md:col-8">
                        <Card>
                            <template #title>Projection</template>
                            <template #content>
                                <p class="estimate-note">
                                    Estimate for planning in today's CHF. Not financial advice. No
                                    taxes.
                                </p>
                                <Message v-if="!plan.feasible" severity="warn" :closable="false">
                                    Your wealth does not last until the target age with the chosen
                                    buffer.
                                </Message>
                                <template v-else>
                                    <div class="headline">
                                        <div class="headline-item">
                                            <span class="result-label"
                                                >Bridge years (stop age to 65)</span
                                            >
                                            <span
                                                class="headline-value"
                                                data-testid="bridge-amount"
                                            >
                                                {{
                                                    plan.bridgeMonthly === null
                                                        ? '—'
                                                        : formatCurrency(plan.bridgeMonthly)
                                                }}
                                            </span>
                                            <span class="result-label">per month, today's CHF</span>
                                        </div>
                                        <div class="headline-item">
                                            <span class="result-label">From 65</span>
                                            <span
                                                class="headline-value"
                                                data-testid="from65-amount"
                                            >
                                                {{ formatCurrency(plan.fromPensionMonthly) }}
                                            </span>
                                            <span class="result-label">per month, today's CHF</span>
                                        </div>
                                    </div>

                                    <div class="results">
                                        <div class="result-row">
                                            <span class="result-label"
                                                >AHV per month
                                                <small
                                                    >(incl. 13th pension spread over the
                                                    year)</small
                                                ></span
                                            >
                                            <span class="result-value" data-testid="ahv-monthly">{{
                                                formatCurrency((plan.ahvMonthly * 13) / 12)
                                            }}</span>
                                        </div>
                                        <div class="result-row">
                                            <span class="result-label">2nd pillar per month</span>
                                            <span class="result-value" data-testid="bvg-monthly">{{
                                                formatCurrency(plan.bvgMonthlyAt65)
                                            }}</span>
                                        </div>
                                        <div class="result-row">
                                            <span class="result-label">From buckets per month</span>
                                            <span
                                                class="result-value"
                                                data-testid="bucket-monthly"
                                                >{{ formatCurrency(plan.bucketMonthly) }}</span
                                            >
                                        </div>
                                        <div class="result-row">
                                            <span class="result-label">Wealth at stop age</span>
                                            <span
                                                class="result-value"
                                                data-testid="wealth-at-stop"
                                                >{{ formatCurrency(plan.wealthAtStop) }}</span
                                            >
                                        </div>
                                        <div v-if="bridgeContribution" class="result-row">
                                            <span class="result-label"
                                                >AHV contribution in the bridge years</span
                                            >
                                            <span
                                                class="result-value"
                                                data-testid="ahv-contribution"
                                                >{{ formatCurrency(bridgeContribution.total) }} in
                                                total,
                                                {{ formatCurrency(bridgeContribution.average) }} per
                                                year</span
                                            >
                                        </div>
                                    </div>

                                    <div class="chart-wrap">
                                        <VChart :option="chartOption" autoresize class="chart" />
                                    </div>

                                    <DataTable :value="plan.years" size="small" scrollable>
                                        <!-- A row holds the money of one year, so it names the age
                                             during that year; the wealth is the snapshot at its end -->
                                        <Column header="Age">
                                            <template #body="{ data }">{{ data.age }}</template>
                                        </Column>
                                        <Column header="Wealth at year end">
                                            <template #body="{ data }">{{
                                                formatCurrency(data.wealth)
                                            }}</template>
                                        </Column>
                                        <Column header="AHV">
                                            <template #body="{ data }">{{
                                                formatCurrency(data.ahv)
                                            }}</template>
                                        </Column>
                                        <Column header="2nd pillar">
                                            <template #body="{ data }">{{
                                                formatCurrency(data.bvg)
                                            }}</template>
                                        </Column>
                                        <Column header="AHV contribution">
                                            <template #body="{ data }">{{
                                                formatCurrency(data.ahvContribution)
                                            }}</template>
                                        </Column>
                                        <Column header="Spending">
                                            <template #body="{ data }">{{
                                                formatCurrency(data.spending)
                                            }}</template>
                                        </Column>
                                    </DataTable>
                                </template>
                            </template>
                        </Card>
                    </div>
                </div>

                <!-- Save As Dialog -->
                <Dialog
                    v-model:visible="showSaveDialog"
                    header="Save as New Scenario"
                    :modal="true"
                    :style="{ width: '30rem' }"
                >
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="caseName">Name</label>
                            <InputText id="caseName" v-model="saveName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="caseDesc">Description</label>
                            <Textarea
                                id="caseDesc"
                                v-model="saveDescription"
                                rows="3"
                                class="w-full"
                            />
                        </div>
                    </div>
                    <template #footer>
                        <Button label="Save" :disabled="!saveName" @click="handleSaveAs" />
                        <Button label="Cancel" text @click="showSaveDialog = false" />
                    </template>
                </Dialog>

                <!-- Edit Name & Description Dialog -->
                <Dialog
                    v-model:visible="showEditDialog"
                    header="Edit Scenario"
                    :modal="true"
                    :style="{ width: '35rem' }"
                >
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="editName">Name</label>
                            <InputText id="editName" v-model="activeCaseName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="editDesc">Description</label>
                            <Textarea
                                id="editDesc"
                                v-model="activeCaseDescription"
                                rows="3"
                                class="w-full"
                            />
                        </div>
                        <div class="field">
                            <label>Attachment</label>
                            <div
                                v-if="activeCaseAttachmentId"
                                class="flex align-items-center gap-2"
                            >
                                <Button
                                    icon="ti ti-paperclip"
                                    label="View attachment"
                                    text
                                    size="small"
                                    @click="viewAttachment"
                                />
                                <Button
                                    v-tooltip.bottom="'Remove attachment'"
                                    icon="ti ti-trash"
                                    text
                                    rounded
                                    severity="danger"
                                    size="small"
                                    @click="handleAttachmentDelete"
                                />
                            </div>
                            <FileInput
                                v-else
                                v-model="selectedAttachmentFile"
                                accept=".jpg,.jpeg,.png,.webp,.pdf"
                                label="Upload file"
                                icon="ti ti-paperclip"
                            />
                        </div>
                    </div>
                    <template #footer>
                        <Button label="Close" text @click="showEditDialog = false" />
                    </template>
                </Dialog>

                <UnsavedChangesGuard :dirty="isDirty" />
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.form-grid {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}

.section {
    margin: 0.5rem 0 0;
    font-size: 1rem;
}

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.field-input,
.field-input :deep(.p-inputnumber),
.field-slider {
    width: 100%;
}

.help {
    color: var(--text-color-secondary);
    cursor: help;
}

.bucket {
    display: flex;
    align-items: center;
    gap: 0.5rem;
}

.bucket-name {
    flex: 2;
    min-width: 0;
}

.bucket-value,
.bucket-return {
    flex: 2;
    min-width: 0;
}

.bucket-value :deep(input),
.bucket-return :deep(input) {
    width: 100%;
}

:deep(.p-card-content) {
    overflow: visible;
}

.headline {
    display: flex;
    gap: 2rem;
    flex-wrap: wrap;
    margin-bottom: 1rem;
}

.headline-item {
    display: flex;
    flex-direction: column;
}

.headline-value {
    font-size: 1.8rem;
    font-weight: 700;
}

.estimate-note {
    margin: 0 0 1rem;
    color: var(--text-color-secondary);
    font-size: 0.9rem;
}

.chart-wrap {
    margin: 1.5rem 0;
}

.chart {
    height: 380px;
    width: 100%;
}

.results {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding-top: 1rem;
    border-top: 1px solid var(--surface-200);
}

.result-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
}

.result-label {
    color: var(--text-color-secondary);
}

.result-value {
    font-weight: 600;
}
</style>
