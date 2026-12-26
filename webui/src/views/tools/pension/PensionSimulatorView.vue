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
import Tabs from 'primevue/tabs'
import TabList from 'primevue/tablist'
import Tab from 'primevue/tab'
import TabPanels from 'primevue/tabpanels'
import TabPanel from 'primevue/tabpanel'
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

// The texts of the "?" dialogs, written here: the dialog renders them as HTML
const HELP = {
    bvg: {
        title: '2nd pillar',
        html: '<p>The tool grows your pension fund savings with the yearly interest. Your yearly contribution (employee and employer) is added until the stop age. At 65 the savings turn into a monthly pension with the conversion rate.</p><p>If you leave your employer before about 58, the pension fund usually moves your savings to a <strong>vested benefits account</strong>, which pays only a lump sum.</p><p>Lump sum and mixed options are not covered yet.</p>'
    },
    bvgInterest: {
        title: 'Yearly interest',
        html: '<p>The interest your pension fund credits on your savings each year.</p><p>For the mandatory part, the Federal Council sets a minimum rate (1.25 % in recent years). Many funds pay more in good years, and some pay less on the part above the mandatory minimum. Take the rate from your <strong>pension fund statement</strong>, or use a cautious average.</p><p>The tool applies this rate every year until 65, also after the stop age: the savings stay invested even when you no longer contribute.</p>'
    },
    bvgConversion: {
        title: 'Conversion rate',
        html: '<p>The share of your savings at 65 that the pension fund pays you each year as a pension, for life.</p><p>Example: 500,000 × 5.4 % = 27,000 per year, or 2,250 per month.</p><p>The legal minimum of <strong>6.8 %</strong> applies only to the mandatory part of your savings. Most funds apply a lower mixed rate to the whole savings, often between 5 and 6 %. Take the rate from your pension fund statement.</p>'
    },
    start: {
        title: 'Pension start',
        html: '<p>The AHV and the 2nd pillar both start at 65.</p><p>Early or late pension start is not covered yet.</p>'
    },
    savings: {
        title: 'Savings per month until stop age',
        html: '<p>The money you still put aside each month while you work, until the stop age.</p><p>The tool adds it to your buckets in proportion to their size, so your wealth at the stop age grows.</p><p>It is a fixed amount in francs and does not rise with inflation.</p><p>2nd pillar contributions do not belong here: they have their own field in the Pensions tab.</p>'
    }
}
type HelpKey = keyof typeof HELP
const helpKey = ref<HelpKey | null>(null)
const showHelpDialog = computed({
    get: () => helpKey.value !== null,
    set: (open: boolean) => {
        if (!open) helpKey.value = null
    }
})
// The slider's range; the field next to it takes larger values
const BUCKET_VALUE_MAX = 2_000_000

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
    if (!plan.value.feasible || plan.value.bucketMonthlyBridge === null) return null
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
            // A point is the wealth at the end of a year; the other lines are the money of that year
            formatter: (items: { dataIndex: number }[]) => {
                const y = years[items[0].dataIndex]
                const lines = [
                    `Age <strong>${y.age} → ${y.age + 1}</strong>`,
                    `Wealth at year end: ${formatCurrency(y.wealth)}`,
                    `Spending: ${formatCurrency(y.spending)}`
                ]
                if (y.ahv > 0) lines.push(`AHV: ${formatCurrency(y.ahv)}`)
                if (y.bvg > 0) lines.push(`2nd pillar: ${formatCurrency(y.bvg)}`)
                if (y.ahvContribution > 0)
                    lines.push(`AHV contribution: ${formatCurrency(y.ahvContribution)}`)
                return lines.join('<br/>')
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
                                <Tabs value="basic">
                                    <TabList>
                                        <Tab value="basic">Basic</Tab>
                                        <Tab value="wealth">Wealth</Tab>
                                        <Tab value="pensions">Pensions</Tab>
                                    </TabList>
                                    <TabPanels>
                                        <TabPanel value="basic">
                                            <div class="form-grid">
                                                <div class="field">
                                                    <label id="ageTodayLabel" for="ageToday"
                                                        >Age today</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.ageToday"
                                                            input-id="ageToday"
                                                            :min="18"
                                                            :max="64"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.ageToday"
                                                            :min="18"
                                                            :max="64"
                                                            :step="1"
                                                            class="field-slider"
                                                            aria-labelledby="ageTodayLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label id="stopAgeLabel" for="stopAge"
                                                        >Stop working at</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.stopAge"
                                                            input-id="stopAge"
                                                            :min="params.ageToday"
                                                            :max="PENSION_START_AGE"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.stopAge"
                                                            :min="params.ageToday"
                                                            :max="PENSION_START_AGE"
                                                            :step="1"
                                                            class="field-slider"
                                                            aria-labelledby="stopAgeLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label for="pensionStart">
                                                        Pension start
                                                        <i
                                                            class="ti ti-help-circle help"
                                                            data-testid="start-help"
                                                            @click="helpKey = 'start'"
                                                        />
                                                    </label>
                                                    <InputNumber
                                                        :model-value="PENSION_START_AGE"
                                                        input-id="pensionStart"
                                                        disabled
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
                                                    <label id="bufferAmountLabel" for="bufferAmount"
                                                        >Buffer at the target age (today's
                                                        CHF)</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.bufferAmount"
                                                            input-id="bufferAmount"
                                                            :min="0"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.bufferAmount"
                                                            :min="0"
                                                            :max="1_000_000"
                                                            :step="5000"
                                                            class="field-slider"
                                                            aria-labelledby="bufferAmountLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label id="inflationLabel"
                                                        >Inflation:
                                                        {{ params.inflationPct.toFixed(1) }}
                                                        %</label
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
                                        </TabPanel>

                                        <TabPanel value="wealth">
                                            <div class="form-grid">
                                                <div
                                                    v-for="(bucket, i) in params.buckets"
                                                    :key="i"
                                                    class="bucket"
                                                >
                                                    <div class="bucket-header">
                                                        <InputText
                                                            v-model="bucket.name"
                                                            :aria-label="`Bucket ${i + 1} name`"
                                                            class="bucket-name"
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
                                                    <div class="field">
                                                        <label
                                                            :id="`bucketValueLabel${i}`"
                                                            :for="`bucketValue${i}`"
                                                            >Value</label
                                                        >
                                                        <div class="field-controls">
                                                            <InputNumber
                                                                v-model="bucket.value"
                                                                :input-id="`bucketValue${i}`"
                                                                :min="0"
                                                                :max-fraction-digits="0"
                                                                class="field-input"
                                                            />
                                                            <Slider
                                                                v-model="bucket.value"
                                                                :min="0"
                                                                :max="BUCKET_VALUE_MAX"
                                                                :step="5000"
                                                                class="field-slider"
                                                                :aria-labelledby="`bucketValueLabel${i}`"
                                                            />
                                                        </div>
                                                    </div>
                                                    <div class="field">
                                                        <label
                                                            :id="`bucketReturnLabel${i}`"
                                                            :for="`bucketReturn${i}`"
                                                            >Yearly return (%)</label
                                                        >
                                                        <div class="field-controls">
                                                            <InputNumber
                                                                v-model="bucket.returnPct"
                                                                :input-id="`bucketReturn${i}`"
                                                                suffix=" %"
                                                                :min-fraction-digits="1"
                                                                :max-fraction-digits="2"
                                                                class="field-input"
                                                            />
                                                            <Slider
                                                                v-model="bucket.returnPct"
                                                                :min="-5"
                                                                :max="15"
                                                                :step="0.5"
                                                                class="field-slider"
                                                                :aria-labelledby="`bucketReturnLabel${i}`"
                                                            />
                                                        </div>
                                                    </div>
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
                                                    <label
                                                        id="monthlySavingsLabel"
                                                        for="monthlySavings"
                                                        >Savings per month until stop age
                                                        <i
                                                            class="ti ti-help-circle help"
                                                            data-testid="savings-help"
                                                            @click.prevent="helpKey = 'savings'"
                                                    /></label>
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.monthlySavings"
                                                            input-id="monthlySavings"
                                                            :min="0"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.monthlySavings"
                                                            :min="0"
                                                            :max="20_000"
                                                            :step="100"
                                                            class="field-slider"
                                                            aria-labelledby="monthlySavingsLabel"
                                                        />
                                                    </div>
                                                </div>
                                            </div>
                                        </TabPanel>

                                        <TabPanel value="pensions">
                                            <div class="form-grid">
                                                <h4 class="section">AHV (1st pillar)</h4>
                                                <div class="field">
                                                    <label
                                                        id="ahvAverageIncomeLabel"
                                                        for="ahvAverageIncome"
                                                        >Average yearly income (today's CHF)</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.ahvAverageIncome"
                                                            input-id="ahvAverageIncome"
                                                            :min="0"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.ahvAverageIncome"
                                                            :min="0"
                                                            :max="150_000"
                                                            :step="1000"
                                                            class="field-slider"
                                                            aria-labelledby="ahvAverageIncomeLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label
                                                        id="ahvYearsSoFarLabel"
                                                        for="ahvYearsSoFar"
                                                        >Contribution years so far</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.ahvYearsSoFar"
                                                            input-id="ahvYearsSoFar"
                                                            :min="0"
                                                            :max="44"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.ahvYearsSoFar"
                                                            :min="0"
                                                            :max="44"
                                                            :step="1"
                                                            class="field-slider"
                                                            aria-labelledby="ahvYearsSoFarLabel"
                                                        />
                                                    </div>
                                                </div>

                                                <h4 class="section">
                                                    2nd pillar
                                                    <i
                                                        class="ti ti-help-circle help"
                                                        data-testid="bvg-help"
                                                        @click="helpKey = 'bvg'"
                                                    />
                                                </h4>
                                                <div class="field">
                                                    <label id="bvgSavingsLabel" for="bvgSavings"
                                                        >Savings today</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.bvgSavings"
                                                            input-id="bvgSavings"
                                                            :min="0"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.bvgSavings"
                                                            :min="0"
                                                            :max="2_000_000"
                                                            :step="5000"
                                                            class="field-slider"
                                                            aria-labelledby="bvgSavingsLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label
                                                        id="bvgYearlyContributionLabel"
                                                        for="bvgYearlyContribution"
                                                        >Yearly contribution (employee +
                                                        employer)</label
                                                    >
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.bvgYearlyContribution"
                                                            input-id="bvgYearlyContribution"
                                                            :min="0"
                                                            :max-fraction-digits="0"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.bvgYearlyContribution"
                                                            :min="0"
                                                            :max="100_000"
                                                            :step="500"
                                                            class="field-slider"
                                                            aria-labelledby="bvgYearlyContributionLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label
                                                        id="bvgInterestPctLabel"
                                                        for="bvgInterestPct"
                                                        >Yearly interest (%)
                                                        <i
                                                            class="ti ti-help-circle help"
                                                            data-testid="bvg-interest-help"
                                                            @click.prevent="
                                                                helpKey = 'bvgInterest'
                                                            "
                                                    /></label>
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.bvgInterestPct"
                                                            input-id="bvgInterestPct"
                                                            :min-fraction-digits="1"
                                                            :max-fraction-digits="2"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.bvgInterestPct"
                                                            :min="0"
                                                            :max="5"
                                                            :step="0.1"
                                                            class="field-slider"
                                                            aria-labelledby="bvgInterestPctLabel"
                                                        />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label
                                                        id="bvgConversionRatePctLabel"
                                                        for="bvgConversionRatePct"
                                                        >Conversion rate (%)
                                                        <i
                                                            class="ti ti-help-circle help"
                                                            data-testid="bvg-conversion-help"
                                                            @click.prevent="
                                                                helpKey = 'bvgConversion'
                                                            "
                                                    /></label>
                                                    <div class="field-controls">
                                                        <InputNumber
                                                            v-model="params.bvgConversionRatePct"
                                                            input-id="bvgConversionRatePct"
                                                            :min="0"
                                                            :min-fraction-digits="1"
                                                            :max-fraction-digits="2"
                                                            class="field-input"
                                                        />
                                                        <Slider
                                                            v-model="params.bvgConversionRatePct"
                                                            :min="3"
                                                            :max="8"
                                                            :step="0.1"
                                                            class="field-slider"
                                                            aria-labelledby="bvgConversionRatePctLabel"
                                                        />
                                                    </div>
                                                </div>
                                            </div>
                                        </TabPanel>
                                    </TabPanels>
                                </Tabs>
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
                                                >Monthly budget, from age
                                                {{ getCurrentParams().stopAge }} to
                                                {{ getCurrentParams().targetAge }}</span
                                            >
                                            <span
                                                class="headline-value"
                                                data-testid="budget-amount"
                                            >
                                                {{ formatCurrency(plan.monthlyBudget) }}
                                            </span>
                                            <span class="result-label">per month, today's CHF</span>
                                        </div>
                                    </div>

                                    <div class="results">
                                        <div
                                            v-if="plan.bucketMonthlyBridge !== null"
                                            class="result-row"
                                        >
                                            <span class="result-label"
                                                >Bridge years (to 65): from the buckets</span
                                            >
                                            <span
                                                class="result-value"
                                                data-testid="bucket-bridge"
                                                >{{
                                                    formatCurrency(plan.bucketMonthlyBridge)
                                                }}</span
                                            >
                                        </div>
                                        <h5 class="result-heading">From 65</h5>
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
                                            <span class="result-label">{{
                                                plan.bucketMonthlyAt65 >= 0
                                                    ? 'From the buckets per month'
                                                    : 'Pension surplus back into the buckets'
                                            }}</span>
                                            <span class="result-value" data-testid="bucket-at65">{{
                                                formatCurrency(Math.abs(plan.bucketMonthlyAt65))
                                            }}</span>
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
                                </template>
                            </template>
                        </Card>
                    </div>
                </div>

                <!-- Help Dialog of the "?" icons -->
                <Dialog
                    v-model:visible="showHelpDialog"
                    :header="helpKey ? HELP[helpKey].title : ''"
                    :modal="true"
                    :style="{ width: '40rem' }"
                >
                    <!-- eslint-disable-next-line vue/no-v-html -- help texts written in this file, nothing inserted -->
                    <div v-if="helpKey" v-html="HELP[helpKey].html"></div>
                </Dialog>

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

.field-controls {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    width: 100%;
}

.field-input,
.field-input :deep(.p-inputnumber),
.field-input :deep(input),
.field-slider {
    width: 100%;
}

.help {
    color: var(--text-color-secondary);
    cursor: pointer;
}

.bucket {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 1rem;
    border: 1px solid var(--surface-200);
    border-radius: 6px;
}

.bucket-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
}

.bucket-name {
    flex: 1;
    min-width: 0;
    font-weight: 600;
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

.result-heading {
    margin: 0.5rem 0 0;
    font-size: 0.95rem;
}

.result-label {
    color: var(--text-color-secondary);
}

.result-value {
    font-weight: 600;
}
</style>
