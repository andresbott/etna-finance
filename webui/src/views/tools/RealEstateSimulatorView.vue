<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { ref, computed, watch, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import InputNumber from 'primevue/inputnumber'
import Slider from 'primevue/slider'
import InputText from 'primevue/inputtext'
import Textarea from 'primevue/textarea'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import TabView from 'primevue/tabview'
import TabPanel from 'primevue/tabpanel'
import ToggleSwitch from 'primevue/toggleswitch'
import Divider from 'primevue/divider'
import ProgressBar from 'primevue/progressbar'
import VChart from 'vue-echarts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { LineChart, BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import { getCase, createCase, updateCase, uploadCaseAttachment, getCaseAttachmentUrl, deleteCaseAttachment } from '@/lib/api/ToolsData'
import type { RealEstateSimulatorParams } from '@/lib/api/ToolsData'
import {
    computeAmortizationSchedule,
    computeRealEstateSnapshot,
    defaultRealEstateParams,
    normalizeRealEstateParams,
    swissMortgageRules,
} from '@/lib/simulators/realEstate'
import { splitsAfterAdd, splitsAfterChange, splitsAfterRemove } from '@/lib/simulators/property'
import FileInput from '@/components/common/FileInput.vue'
import { useToast } from 'primevue/usetoast'

const props = defineProps<{ caseId: number }>()

const router = useRouter()

use([CanvasRenderer, LineChart, BarChart, GridComponent, TooltipComponent, LegendComponent])

const leftSidebarCollapsed = ref(true)

// ── Form inputs (defaults) ──────────────────────────────────────────
const defaults = defaultRealEstateParams()
const purchasePrice = ref(defaults.purchasePrice)
const marketValue = ref(defaults.marketValue)
const squareMeters = ref(defaults.squareMeters)
const monthlyRent = ref(defaults.monthlyRent)
const isRental = ref(defaults.isRental)
const propertyTax = ref(defaults.propertyTax)
const insurance = ref(defaults.insurance)
const maintenancePct = ref(defaults.maintenancePct)
const otherCosts = ref(defaults.otherCosts)
const vacancyPct = ref(defaults.vacancyPct)
const managementPct = ref(defaults.managementPct)
const useSimpleCosts = ref(defaults.useSimpleCosts)
const renovationFund = ref(defaults.renovationFund)
const incidentalPct = ref(defaults.incidentalPct)
const transferTaxPct = ref(defaults.transferTaxPct)
const notaryFeePct = ref(defaults.notaryFeePct)
const landRegistryPct = ref(defaults.landRegistryPct)
const mortgageDeedCost = ref(defaults.mortgageDeedCost)
const cashEquity = ref(defaults.cashEquity)
const additionalEquity = ref(defaults.additionalEquity)
const mortgages = ref(defaults.mortgages)
const grossAnnualIncome = ref(defaults.grossAnnualIncome)
const housingPriceIncreasePct = ref(defaults.housingPriceIncreasePct)

// ── Dynamic list helpers ────────────────────────────────────────────
function addEquitySource() {
    additionalEquity.value.push({ name: '', amount: 0 })
}

function removeEquitySource(index: number) {
    additionalEquity.value.splice(index, 1)
}

function currentSplits(): number[] {
    return mortgages.value.map(m => m.splitPct)
}

function applySplits(splits: number[]) {
    mortgages.value.forEach((m, i) => { m.splitPct = splits[i] })
}

function addMortgage() {
    const splits = splitsAfterAdd(currentSplits())
    applySplits(splits)
    mortgages.value.push({
        name: `Mortgage ${splits.length}`,
        splitPct: splits[splits.length - 1],
        interestRate: 1.5,
        termYears: 25,
        amortize: true
    })
}

function removeMortgage(index: number) {
    const splits = splitsAfterRemove(currentSplits(), index)
    mortgages.value.splice(index, 1)
    applySplits(splits)
}

function updateSplitPct(index: number, value: number) {
    applySplits(splitsAfterChange(currentSplits(), index, value))
}

function updatePrincipal(index: number, value: number) {
    const needed = snapshot.value.totalMortgageNeeded
    if (needed <= 0) return
    updateSplitPct(index, (value / needed) * 100)
}

// ── Derived values (all computed in lib/simulators/realEstate.ts) ───
const snapshot = computed(() => computeRealEstateSnapshot(getCurrentParams()))

// Warns when the mortgages don't finance exactly the price minus the equity; a gap under 1 is rounding
const financingWarning = computed(() => {
    const { financingGap, totalSplitPct } = snapshot.value
    if (Math.abs(financingGap) < 1) return ''
    if (mortgages.value.length === 0) return `No mortgage covers the ${formatCurrency(financingGap)} to finance`
    const gap = formatCurrency(Math.abs(financingGap))
    return `Split total: ${totalSplitPct.toFixed(0)}% (should be 100%) — `
        + (financingGap > 0 ? `${gap} is not financed` : `${gap} more is borrowed than needed`)
})

function interestRatioColor(ratio: number): string {
    if (ratio <= 20) return 'var(--c-green-500)'
    if (ratio <= 40) return 'var(--c-orange-500)'
    return 'var(--c-red-500)'
}

// ── Swiss mortgage reference (limits at the minimum down payment) ───
const swissRules = computed(() => swissMortgageRules(isRental.value))
const propertyUseLabel = computed(() => isRental.value ? 'rental property' : 'own use')

const swissReferenceHelp = computed(() => {
    const r = swissRules.value
    const current = isRental.value ? 'a <strong>rental property</strong>' : '<strong>own use</strong> (you live in it)'
    return '<p>Under Swiss banking rules, a mortgage is split at 2/3 of the lending value (the lower of the purchase price and the market value):</p>'
        + '<ul><li><strong>1st Mortgage</strong> — the part of the loan up to 2/3. Does not need to be amortized (interest-only).</li>'
        + '<li><strong>2nd Mortgage</strong> — the part of the loan above 2/3. Must be amortized within 15 years; for a rental property banks usually want it within 10 years. Many banks also want it paid off by retirement.</li>'
        + '<li><strong>Minimum Equity</strong> — at least 10% of the lending value must be a direct contribution, not pension funds (2nd pillar). For a home you live in, banks usually lend at most 80%, so at least 20% is your own money and pension funds can cover the rest. For a rental property banks usually lend at most 75%, so at least 25% is your own money, and pension funds cannot be used at all. More equity is needed if the price is above the market value.</li></ul>'
        + '<p><strong>Rentals since 2025:</strong> the 25% equity and 10-year limits were Swiss Bankers Association rules from 2020 to 2024. Since 2025 the minimum rules are the same for all properties, but FINMA asks banks to be stricter with rentals, and many still apply these limits.</p>'
        + `<p>This case is set as ${current}; change it with the <strong>Rented out</strong> switch in the Income section of the Cash Flow tab. `
        + `The amounts shown are the limits for this purchase price at the minimum ${r.minEquityPct}% down payment: the 2nd mortgage then covers 2/3 to ${r.maxLtvPct}%. `
        + 'A bigger down payment makes the 2nd mortgage smaller, and with a down payment of 1/3 or more there is no 2nd mortgage.</p>'
})

// ── Affordability and LTV display ───────────────────────────────────
const affordabilityHelp = '<p>The share of your gross income that goes into the property each month: mortgage payments plus recurring costs, minus the rent if you rent it out.</p>'
    + '<p>For a home you live in, it should not be more than <strong>33%</strong>.</p>'
    + '<p>For a rental property, the rent pays the costs first, and only what it doesn\'t cover comes out of your income. Banks check a rental differently: the rent alone must cover the costs, with the interest computed at about 5%.</p>'

function affordabilityColor(ratio: number): string {
    if (ratio < 25) return 'var(--c-green-500)'
    if (ratio <= 33) return 'var(--c-orange-500)'
    return 'var(--c-red-500)'
}

function ltvColor(pct: number): string {
    if (pct <= 66.7) return 'var(--c-green-500)'
    if (pct <= swissRules.value.maxLtvPct) return 'var(--c-orange-500)'
    return 'var(--c-red-500)'
}

const ltvHelp = computed(() => {
    const r = swissRules.value
    const equity = isRental.value
        ? `<li>For a property you rent out, banks usually require at least <strong>${r.minEquityPct}%</strong> equity, i.e. a maximum LTV of <strong>${r.maxLtvPct}%</strong>.</li>`
            + '<li>Pension funds (2nd pillar) can only be used for a home you live in, so all the equity must be a direct contribution.</li>'
        : '<li>Since 2012, Swiss banking guidelines prohibit the financing of mortgages without a minimum of <strong>10%</strong> of a home\'s collateral value as a down payment.</li>'
            + `<li>Most banks will require a <strong>${r.minEquityPct}%</strong> down payment, i.e. a maximum LTV of <strong>${r.maxLtvPct}%</strong>.</li>`
            + '<li>While you can use the 2nd pillar to finance, at least <strong>10%</strong> needs to be a direct contribution.</li>'
    return '<p>The share of the property value financed by the mortgage. Lower is safer.</p>'
        + '<p><strong>Formula:</strong> Mortgage / Lending Value</p>'
        + '<p><strong>Lending value</strong> is the lower of the purchase price and the market value. Banks lend against this value, so anything paid above the market value must be covered by your own equity.</p>'
        + `<p><strong>Thresholds</strong> (${propertyUseLabel.value}):</p>`
        + '<ul><li><strong>Up to 66.7% (2/3)</strong> — 1st mortgage only, no mandatory amortization.</li>'
        + `<li><strong>66.7% – ${r.maxLtvPct}%</strong> — the part above 2/3 is a 2nd mortgage, to be amortized within ${r.amortizationYears} years.</li>`
        + `<li><strong>Above ${r.maxLtvPct}%</strong> — more than banks normally lend; more equity is needed.</li></ul>`
        + `<p><strong>Equity considerations:</strong></p><ul>${equity}</ul>`
})

// ── Amortization schedule (delegated to shared utility) ──────────────

const amortizationSchedule = computed(() => computeAmortizationSchedule(getCurrentParams()))

const amortizationChartOption = computed(() => {
    const schedule = amortizationSchedule.value
    if (schedule.length === 0) return {}
    return {
        animation: true,
        legend: {
            bottom: 0,
            data: ['Interest Paid', 'Principal Paid', 'Ending Balance']
        },
        grid: { left: '3%', right: '4%', bottom: '15%', top: '6%', containLabel: true },
        tooltip: {
            trigger: 'axis',
            formatter: (params: Array<{ dataIndex: number }>) => {
                const idx = params[0].dataIndex
                const yr = schedule[idx]
                return [
                    `Year <strong>${yr.year}</strong>`,
                    `Beginning Balance: ${formatCurrency(yr.totalBeginning)}`,
                    `Interest Paid: ${formatCurrency(yr.totalInterest)}`,
                    `Principal Paid: ${formatCurrency(yr.totalPrincipal)}`,
                    `Ending Balance: ${formatCurrency(yr.totalEnding)}`
                ].join('<br/>')
            }
        },
        xAxis: {
            type: 'category',
            name: 'Year',
            nameLocation: 'middle',
            nameGap: 25,
            data: schedule.map(s => s.year),
            splitLine: { lineStyle: { type: 'dashed', opacity: 0.4 } }
        },
        yAxis: {
            type: 'value',
            name: 'Value',
            axisLabel: { formatter: (v: number) => formatCurrencyShort(v) },
            splitLine: { lineStyle: { type: 'dashed', opacity: 0.4 } }
        },
        series: [
            {
                type: 'bar',
                name: 'Interest Paid',
                stack: 'payment',
                data: schedule.map(s => s.totalInterest),
                itemStyle: { color: '#ef4444' }
            },
            {
                type: 'bar',
                name: 'Principal Paid',
                stack: 'payment',
                data: schedule.map(s => s.totalPrincipal),
                itemStyle: { color: '#3b82f6' }
            },
            {
                type: 'line',
                name: 'Ending Balance',
                data: schedule.map(s => s.totalEnding),
                smooth: 0.2,
                showSymbol: false,
                lineStyle: { color: '#64748b', width: 2 },
                itemStyle: { color: '#64748b' }
            }
        ]
    }
})

// ── Scenario management ─────────────────────────────────────────────
const TOOL_TYPE = 'real-estate-simulator'
const showSaveDialog = ref(false)
const showHelpDialog = ref(false)
const helpDialogTitle = ref('')
const helpDialogContent = ref('')

function openHelp(title: string, content: string) {
    helpDialogTitle.value = title
    helpDialogContent.value = content
    showHelpDialog.value = true
}
const saveName = ref('')
const saveDescription = ref('')
const activeCaseName = ref('')
const activeCaseDescription = ref('')
const activeCaseAttachmentId = ref<number | null>(null)
const toast = useToast()

function getCurrentParams(): RealEstateSimulatorParams {
    return {
        purchasePrice: purchasePrice.value,
        marketValue: marketValue.value,
        squareMeters: squareMeters.value,
        monthlyRent: monthlyRent.value,
        isRental: isRental.value,
        propertyTax: propertyTax.value,
        insurance: insurance.value,
        maintenancePct: maintenancePct.value,
        otherCosts: otherCosts.value,
        useSimpleCosts: useSimpleCosts.value,
        vacancyPct: vacancyPct.value,
        managementPct: managementPct.value,
        renovationFund: renovationFund.value,
        incidentalPct: incidentalPct.value,
        transferTaxPct: transferTaxPct.value,
        notaryFeePct: notaryFeePct.value,
        landRegistryPct: landRegistryPct.value,
        mortgageDeedCost: mortgageDeedCost.value,
        cashEquity: cashEquity.value,
        additionalEquity: additionalEquity.value.map(e => ({ ...e })),
        mortgages: mortgages.value.map(m => ({ ...m })),
        grossAnnualIncome: grossAnnualIncome.value,
        housingPriceIncreasePct: housingPriceIncreasePct.value
    }
}

const showEditDialog = ref(false)
const showPrintView = ref(false)

function handlePrint() {
    showPrintView.value = true
    setTimeout(() => {
        window.print()
        showPrintView.value = false
    }, 500)
}

function openSaveAsDialog() {
    saveName.value = activeCaseName.value ? activeCaseName.value + ' (copy)' : ''
    saveDescription.value = activeCaseDescription.value
    showSaveDialog.value = true
}

async function handleSave() {
    const payload = {
        expectedAnnualReturn: snapshot.value.totalLeveredYield,
        params: getCurrentParams(),
    }
    try {
        await updateCase<RealEstateSimulatorParams>(TOOL_TYPE, props.caseId, {
            ...payload,
            name: activeCaseName.value,
            description: activeCaseDescription.value,
        })
        toast.add({ severity: 'success', summary: 'Saved', detail: `"${activeCaseName.value}" updated`, life: 3000 })
    } catch (e) {
        console.error('Failed to save scenario:', e)
    }
}

async function handleSaveAs() {
    const payload = {
        expectedAnnualReturn: snapshot.value.totalLeveredYield,
        params: getCurrentParams(),
    }
    try {
        const created = await createCase<RealEstateSimulatorParams>(TOOL_TYPE, {
            ...payload,
            name: saveName.value,
            description: saveDescription.value,
        })
        showSaveDialog.value = false
        toast.add({ severity: 'success', summary: 'Created', detail: `"${created.name}" saved`, life: 3000 })
        router.push(`/financial-simulator/${TOOL_TYPE}/${created.id}`)
    } catch (e) {
        console.error('Failed to save scenario:', e)
    }
}

function loadCaseData(cs: { name: string; description?: string; params: RealEstateSimulatorParams; attachmentId?: number }) {
    if (cs.params) {
        const p = normalizeRealEstateParams(cs.params)
        purchasePrice.value = p.purchasePrice
        marketValue.value = p.marketValue
        squareMeters.value = p.squareMeters
        monthlyRent.value = p.monthlyRent
        isRental.value = p.isRental
        propertyTax.value = p.propertyTax
        insurance.value = p.insurance
        maintenancePct.value = p.maintenancePct
        otherCosts.value = p.otherCosts
        useSimpleCosts.value = p.useSimpleCosts
        vacancyPct.value = p.vacancyPct
        managementPct.value = p.managementPct
        renovationFund.value = p.renovationFund
        incidentalPct.value = p.incidentalPct
        transferTaxPct.value = p.transferTaxPct
        notaryFeePct.value = p.notaryFeePct
        landRegistryPct.value = p.landRegistryPct
        mortgageDeedCost.value = p.mortgageDeedCost
        cashEquity.value = p.cashEquity
        additionalEquity.value = p.additionalEquity
        mortgages.value = p.mortgages
        grossAnnualIncome.value = p.grossAnnualIncome
        housingPriceIncreasePct.value = p.housingPriceIncreasePct
    }
    activeCaseName.value = cs.name
    activeCaseDescription.value = cs.description ?? ''
    activeCaseAttachmentId.value = cs.attachmentId ?? null
}

const selectedAttachmentFile = ref<File | null>(null)

watch(selectedAttachmentFile, async (file) => {
    if (!file) return
    try {
        const result = await uploadCaseAttachment(TOOL_TYPE, props.caseId, file)
        activeCaseAttachmentId.value = result.id
        toast.add({ severity: 'success', summary: 'Uploaded', detail: `"${result.originalName}" attached`, life: 3000 })
    } catch (e) {
        console.error('Failed to upload attachment:', e)
        toast.add({ severity: 'error', summary: 'Error', detail: 'Failed to upload attachment', life: 3000 })
    }
    selectedAttachmentFile.value = null
})

async function handleAttachmentDelete() {
    try {
        await deleteCaseAttachment(TOOL_TYPE, props.caseId)
        activeCaseAttachmentId.value = null
        toast.add({ severity: 'success', summary: 'Removed', detail: 'Attachment removed', life: 3000 })
    } catch (e) {
        console.error('Failed to delete attachment:', e)
    }
}

function getAttachmentUrl(): string {
    return getCaseAttachmentUrl(TOOL_TYPE, props.caseId)
}

function viewAttachment() {
    window.open(getAttachmentUrl(), '_blank')
}

onMounted(async () => {
    try {
        const cs = await getCase<RealEstateSimulatorParams>(TOOL_TYPE, props.caseId)
        loadCaseData(cs)
    } catch (e) {
        console.error('Failed to load case:', e)
    }
})


// ── Formatters ──────────────────────────────────────────────────────
function formatCurrency(value: number): string {
    const n = Number(value)
    if (n !== n) return '0'
    return new Intl.NumberFormat('en-US', {
        style: 'decimal',
        minimumFractionDigits: 0,
        maximumFractionDigits: 0
    }).format(n)
}

function formatCurrencyShort(value: number): string {
    if (value >= 1_000_000) return (value / 1_000_000).toFixed(1) + 'M'
    if (value >= 1_000) return (value / 1_000).toFixed(0) + 'k'
    return formatCurrency(value)
}

function formatPct(value: number): string {
    return value.toFixed(2) + '%'
}

// There is no breakeven rent when vacancy and management take the whole rent
function formatBreakevenRent(value: number | null): string {
    return value === null ? '—' : formatCurrency(value) + ' / mo'
}
</script>

<template>
    <ResponsiveHorizontal :leftSidebarCollapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <div class="flex align-items-center justify-content-between mb-3">
                    <div class="flex align-items-center gap-2">
                        <Button icon="ti ti-arrow-left" label="Back" text @click="router.push('/tools')" />
                        <span class="text-xl font-bold">Real Estate Simulator : {{ activeCaseName }}</span>
                    </div>
                    <div class="flex align-items-center gap-2">
                        <Button label="Edit" icon="ti ti-pencil" size="small" outlined @click="showEditDialog = true" />
                        <Button label="Save" icon="ti ti-device-floppy" size="small" @click="handleSave()" />
                        <Button label="Save As" icon="ti ti-copy" size="small" outlined @click="openSaveAsDialog()" />
                        <Button label="Print" icon="ti ti-printer" size="small" outlined @click="handlePrint()" />
                    </div>
                </div>

                <div class="grid">
                    <!-- Left panel: Inputs -->
                    <div class="col-12 md:col-4">
                        <Card>
                            <template #title>Parameters</template>
                            <template #content>
                                <TabView>
                                    <!-- Tab: Property -->
                                    <TabPanel header="Property" value="property">
                                        <div class="form-grid">
                                            <div class="field">
                                                <label>Purchase Price
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Purchase Price', '<p>The price you actually pay the seller.</p><p><strong>It is used to calculate:</strong></p><ul><li>How much you need to borrow: purchase price minus your equity.</li><li>The one-time purchase costs (transfer tax, notary, land registry), which are a percentage of it.</li><li>The yearly incidental costs in the simplified cost mode.</li><li>The price per m² and the Swiss mortgage reference.</li></ul><p>For the Loan-to-Value, banks use the lower of the purchase price and the market value.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="purchasePrice" :min="0" :max="10000000" :step="10000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="purchasePrice" :min="0" :max="2000000" :step="10000" class="field-slider" />
                                                </div>
                                            </div>
                                            <div class="field">
                                                <label>Market Value
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Market Value', '<p>What the property is really worth today, e.g. a bank valuation or what similar properties sell for. Usually the same as the purchase price, unless you buy below or above the market.</p><p><strong>It is used to calculate:</strong></p><ul><li>How much the property gains in value each year (market value × appreciation %). This feeds into the Total Levered Yield (ROI) and the comparison chart.</li><li>The yearly maintenance reserve in the detailed cost mode.</li><li>The Gross Annual Return and the Cap Rate.</li></ul><p>For the Loan-to-Value, banks use the lower of the purchase price and the market value: if you pay more than the property is worth, the bank will not finance the difference and it must come from your own equity.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="marketValue" :min="0" :max="10000000" :step="10000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="marketValue" :min="0" :max="2000000" :step="10000" class="field-slider" />
                                                </div>
                                            </div>
                                            <div class="field">
                                                <label>Square Meters</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="squareMeters" :min="0" :max="1000" class="field-input" />
                                                    <Slider v-model="squareMeters" :min="0" :max="500" :step="5" class="field-slider" />
                                                </div>
                                            </div>

                                            <Divider />
                                            <div class="section-header">One-time Purchase Costs</div>
                                            <div class="field">
                                                <label>Transfer Tax (%)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Transfer Tax', '<p>Typically a percentage of the purchase price, often split between buyer and seller by custom.</p><p><strong>Note:</strong> the split is negotiable — the seller could push more to you.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="transferTaxPct" :min="0" :max="20" :step="0.1" :minFractionDigits="1" :maxFractionDigits="1" suffix="%" class="field-input" />
                                                    <Slider v-model="transferTaxPct" :min="0" :max="15" :step="0.1" class="field-slider" />
                                                </div>
                                                <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.transferTaxCost) }}</span>
                                            </div>
                                            <div class="field">
                                                <label>Notary / Land Registry Office (%)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Notary / Land Registry Office', '<p>Notary fees typically follow a degressive tariff — the percentage decreases as the purchase price increases. Usually around 0.1–0.3% of the purchase price.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="notaryFeePct" :min="0" :max="2" :step="0.05" :minFractionDigits="1" :maxFractionDigits="2" suffix="%" class="field-input" />
                                                    <Slider v-model="notaryFeePct" :min="0" :max="1" :step="0.05" class="field-slider" />
                                                </div>
                                                <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.notaryFeeCost) }}</span>
                                            </div>
                                            <div class="field">
                                                <label>Land Registry Entry (%)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Land Registry Entry', '<p>~0.1% of purchase price for the land registry entry.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="landRegistryPct" :min="0" :max="1" :step="0.05" :minFractionDigits="1" :maxFractionDigits="2" suffix="%" class="field-input" />
                                                    <Slider v-model="landRegistryPct" :min="0" :max="0.5" :step="0.05" class="field-slider" />
                                                </div>
                                                <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.landRegistryCost) }}</span>
                                            </div>
                                            <div class="field">
                                                <label>Mortgage Deed
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Mortgage Deed', '<p>Cost if a new mortgage deed needs to be issued. If an existing deed transfers with the property, this can be zero.</p><p><strong>Important unknown:</strong> Ask the seller if there is an existing mortgage deed on the property. If it covers your mortgage amount, you save on issuance fees.</p>')" />
                                                </label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="mortgageDeedCost" :min="0" :max="10000" :step="100" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="mortgageDeedCost" :min="0" :max="5000" :step="100" class="field-slider" />
                                                </div>
                                            </div>
                                            <div class="field">
                                                <span class="text-color-secondary text-sm font-semibold">Total Purchase Cost: {{ formatCurrency(snapshot.totalPurchaseCost) }}</span>
                                            </div>
                                        </div>
                                    </TabPanel>

                                    <!-- Tab: Financing -->
                                    <TabPanel header="Financing" value="financing">
                                        <div class="form-grid">
                                            <div class="section-header">Income</div>
                                            <div class="field">
                                                <label>Gross Annual Income</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="grossAnnualIncome" :min="0" :max="1000000" :step="1000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="grossAnnualIncome" :min="0" :max="300000" :step="1000" class="field-slider" />
                                                </div>
                                            </div>

                                            <Divider />
                                            <div class="section-header">Personal Contribution</div>
                                            <div class="field">
                                                <label>Cash Equity</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="cashEquity" :min="0" :max="5000000" :step="10000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="cashEquity" :min="0" :max="1000000" :step="10000" class="field-slider" />
                                                </div>
                                            </div>
                                            <div v-for="(eq, idx) in additionalEquity" :key="'eq-' + idx" class="field dynamic-item">
                                                <div class="flex justify-content-between align-items-center">
                                                    <label>Source Name</label>
                                                    <Button icon="ti ti-trash" severity="danger" text size="small" @click="removeEquitySource(idx)" />
                                                </div>
                                                <InputText v-model="eq.name" class="w-full" placeholder="e.g. 2nd Pillar" />
                                                <label>Amount</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="eq.amount" :min="0" :max="5000000" :step="1000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="eq.amount" :min="0" :max="500000" :step="1000" class="field-slider" />
                                                </div>
                                            </div>
                                            <Button label="Add Equity Source" icon="ti ti-plus" size="small" text @click="addEquitySource" />
                                            <div class="field-summary">
                                                Total Equity: <strong>{{ formatCurrency(snapshot.totalEquity) }}</strong>
                                            </div>

                                            <Divider />
                                            <div class="section-header">Mortgages</div>
                                            <div v-if="financingWarning" class="financing-warning">
                                                {{ financingWarning }}
                                            </div>
                                            <div class="field-summary" v-if="mortgages.length > 0">
                                                Total to finance: <strong>{{ formatCurrency(snapshot.totalMortgageNeeded) }}</strong>
                                            </div>
                                            <div v-for="(m, idx) in mortgages" :key="'m-' + idx" class="mortgage-block">
                                                <div class="flex justify-content-between align-items-center mb-2">
                                                    <InputText v-model="m.name" class="mortgage-name" />
                                                    <Button v-if="mortgages.length > 1" icon="ti ti-trash" severity="danger" text size="small" @click="removeMortgage(idx)" />
                                                </div>
                                                <div class="field" v-if="mortgages.length > 1">
                                                    <label>Principal</label>
                                                    <div class="field-controls">
                                                        <InputNumber :modelValue="Math.round(snapshot.mortgageDetails[idx].principal)" @update:modelValue="v => updatePrincipal(idx, v ?? 0)" :min="0" :max="10000000" :step="10000" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    </div>
                                                </div>
                                                <div class="field" v-if="mortgages.length > 1">
                                                    <label>Split (%)</label>
                                                    <div class="field-controls">
                                                        <InputNumber :modelValue="m.splitPct" @update:modelValue="v => updateSplitPct(idx, v ?? 0)" :min="0" :max="100" :step="1" :maxFractionDigits="0" suffix="%" class="field-input" />
                                                        <Slider :modelValue="m.splitPct" @update:modelValue="v => updateSplitPct(idx, Array.isArray(v) ? v[0] : v)" :min="0" :max="100" :step="1" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field-summary" v-if="mortgages.length === 1">
                                                    Principal: <strong>{{ formatCurrency(snapshot.mortgageDetails[idx].principal) }}</strong>
                                                </div>
                                                <div class="field">
                                                    <label>Interest Rate (%)</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="m.interestRate" :min="0" :max="15" :minFractionDigits="1" :maxFractionDigits="2" class="field-input" />
                                                        <Slider v-model="m.interestRate" :min="0" :max="10" :step="0.1" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field" v-if="m.amortize">
                                                    <label>Term (years)</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="m.termYears" :min="1" :max="50" class="field-input" />
                                                        <Slider v-model="m.termYears" :min="1" :max="50" :step="1" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field flex align-items-center gap-2">
                                                    <ToggleSwitch v-model="m.amortize" />
                                                    <label>Amortize (pay down principal)</label>
                                                </div>
                                            </div>
                                            <Button label="Add Mortgage" icon="ti ti-plus" size="small" text @click="addMortgage" />
                                        </div>
                                    </TabPanel>

                                    <!-- Tab: Cash Flow -->
                                    <TabPanel header="Cash Flow" value="cashflow">
                                        <div class="form-grid">
                                            <div class="section-header" style="display: flex; align-items: center; justify-content: space-between;">
                                                <span>Recurring Costs (yearly)</span>
                                                <div style="display: flex; align-items: center; gap: 0.5rem;">
                                                    <span class="text-sm">Simplified</span>
                                                    <ToggleSwitch v-model="useSimpleCosts" />
                                                </div>
                                            </div>

                                            <!-- Simplified mode: Incidental + Other Costs -->
                                            <template v-if="useSimpleCosts">
                                                <div class="field">
                                                    <label>Incidental (%)</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="incidentalPct" :min="0" :max="5" :step="0.1" :minFractionDigits="1" :maxFractionDigits="1" suffix="%" class="field-input" />
                                                        <Slider v-model="incidentalPct" :min="0" :max="5" :step="0.1" class="field-slider" />
                                                    </div>
                                                    <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.incidentalCost) }} / yr</span>
                                                </div>
                                                <div class="field">
                                                    <label>Other Costs</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="otherCosts" :min="0" :max="20000" :step="100" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                        <Slider v-model="otherCosts" :min="0" :max="5000" :step="100" class="field-slider" />
                                                    </div>
                                                </div>
                                            </template>

                                            <!-- Detailed mode: all individual costs -->
                                            <template v-else>
                                                <div class="field">
                                                    <label>Property Tax</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="propertyTax" :min="0" :max="50000" :step="100" mode="decimal" :minFractionDigits="0" :maxFractionDigits="2" class="field-input" />
                                                        <Slider v-model="propertyTax" :min="0" :max="10000" :step="100" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label>Insurance</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="insurance" :min="0" :max="20000" :step="100" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                        <Slider v-model="insurance" :min="0" :max="5000" :step="100" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field">
                                                    <label>Maintenance Reserve (%)
                                                        <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                           @click="openHelp('Maintenance Reserve', '<p>Industry rule: 0.5–1.5% of property value/year. Lower for new buildings, higher for old.</p><p>Covers in-unit items only (not building-level, which is the renovation fund):</p><ul><li>Kitchen appliances (12–15 yr lifespan)</li><li>Kitchen cabinetry (20–25 yr)</li><li>Bathroom fixtures (20–25 yr)</li><li>Flooring (15–25 yr)</li><li>Interior paint (every tenant change)</li><li>Washing machine/dryer (10–15 yr)</li></ul><p><strong>Special assessments:</strong> The owners\' association can charge one-off levies for major unplanned repairs (e.g. roof, façade, plumbing). These are unpredictable but can be significant. Consider increasing this percentage to absorb them.</p>')" />
                                                    </label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="maintenancePct" :min="0" :max="5" :step="0.01" :minFractionDigits="1" :maxFractionDigits="2" suffix="%" class="field-input" />
                                                        <Slider v-model="maintenancePct" :min="0" :max="3" :step="0.1" class="field-slider" />
                                                    </div>
                                                    <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.maintenanceCost) }} / yr</span>
                                                </div>
                                                <div class="field">
                                                    <label>Renovation Fund
                                                        <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                           @click="openHelp('Renovation Fund', '<p>Owner-only cost that cannot be passed to tenants. Covers building-level repairs and upgrades (roof, façade, common areas).</p><p>Typical rate: 1.50–3.00/m²/month, depending on building age, condition, and planned works.</p><p>Older buildings (50+ years) tend to have higher contributions.</p>')" />
                                                    </label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="renovationFund" :min="0" :max="20000" :step="100" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                        <Slider v-model="renovationFund" :min="0" :max="10000" :step="100" class="field-slider" />
                                                    </div>
                                                </div>
                                                <div class="field" v-if="isRental">
                                                    <label>Vacancy Allowance (%)
                                                        <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                           @click="openHelp('Vacancy Allowance', '<p>Percentage of gross annual rent deducted to account for periods without a tenant (turnover, renovations between tenants, market slowdowns).</p><p><strong>Typical values:</strong></p><ul><li>1–2% — prime urban locations with high demand</li><li>3–5% — standard urban apartments</li><li>5–10% — suburban or less desirable locations</li><li>10%+ — rural, niche, or oversupplied markets</li></ul>')" />
                                                    </label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="vacancyPct" :min="0" :max="100" :step="0.1" :minFractionDigits="1" :maxFractionDigits="1" suffix="%" class="field-input" />
                                                        <Slider v-model="vacancyPct" :min="0" :max="25" :step="0.1" class="field-slider" />
                                                    </div>
                                                    <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.vacancyCost) }} / yr</span>
                                                </div>
                                                <div class="field" v-if="isRental">
                                                    <label>Property Management (%)</label>
                                                    <div class="field-controls">
                                                        <InputNumber v-model="managementPct" :min="0" :max="30" :step="0.1" :minFractionDigits="1" :maxFractionDigits="1" suffix="%" class="field-input" />
                                                        <Slider v-model="managementPct" :min="0" :max="15" :step="0.1" class="field-slider" />
                                                    </div>
                                                    <span class="text-color-secondary text-sm">= {{ formatCurrency(snapshot.managementCost) }} / yr</span>
                                                </div>
                                            </template>

                                            <Divider />
                                            <div class="section-header">Income</div>
                                            <div class="field flex align-items-center gap-2">
                                                <ToggleSwitch v-model="isRental" />
                                                <label>Rented out
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Rented Out', '<p>Turn this on if you rent the property out, off if you live in it yourself.</p><p><strong>Rented out:</strong> the monthly rent counts as income, and banks are stricter than for a home you live in: they usually want at least 25% equity, none of it from pension funds, and the mortgage paid down to 2/3 of the lending value within 10 years.</p><p><strong>Lived in:</strong> there is no rent income, so the rent, vacancy and management fields are hidden. Banks usually want at least 20% equity, and the part above 2/3 paid down within 15 years.</p><p>The Swiss Mortgage Reference and the Loan-to-Value thresholds follow this setting.</p>')" />
                                                </label>
                                            </div>
                                            <div class="field" v-if="isRental">
                                                <label>Monthly Rent</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="monthlyRent" :min="0" :max="20000" :step="100" mode="decimal" :maxFractionDigits="0" class="field-input" />
                                                    <Slider v-model="monthlyRent" :min="0" :max="10000" :step="100" class="field-slider" />
                                                </div>
                                            </div>
                                            <div class="field">
                                                <label>Property Appreciation (%/yr)</label>
                                                <div class="field-controls">
                                                    <InputNumber v-model="housingPriceIncreasePct" :min="-10" :max="20" :step="0.1" mode="decimal" :maxFractionDigits="1" suffix="%" class="field-input" />
                                                    <Slider v-model="housingPriceIncreasePct" :min="-5" :max="10" :step="0.1" class="field-slider" />
                                                </div>
                                            </div>
                                        </div>
                                    </TabPanel>
                                </TabView>
                            </template>
                        </Card>
                    </div>

                    <!-- Right panel: Reports -->
                    <div class="col-12 md:col-8">
                        <Card>
                            <template #title>Analysis</template>
                            <template #content>
                                <TabView>
                                    <!-- Tab 1: Overview Chart -->
                                    <TabPanel header="Overview" value="overview">
                                        <div class="results">
                                            <h4>Financing</h4>
                                            <div class="result-row">
                                                <span class="result-label flex align-items-center gap-2">
                                                    Affordability Ratio
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Affordability Ratio', affordabilityHelp)" />
                                                    <ProgressBar :value="Math.min(snapshot.affordabilityRatio, 100)" :showValue="false" :pt="{ root: { style: { width: '5rem', height: '0.5rem' } }, value: { style: { background: affordabilityColor(snapshot.affordabilityRatio) } } }" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.affordabilityRatio) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label flex align-items-center gap-2">
                                                    Loan-to-Value (LTV)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Loan-to-Value (LTV)', ltvHelp)" />
                                                    <ProgressBar :value="Math.min(snapshot.loanToValuePct, 100)" :showValue="false" :pt="{ root: { style: { width: '5rem', height: '0.5rem' } }, value: { style: { background: ltvColor(snapshot.loanToValuePct) } } }" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.loanToValuePct) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Total Invested (Equity + Costs)</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.totalInvested) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Total Housing Cost</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.totalMonthlyHousingCost * 12) }} / yr</span>
                                            </div>
                                            <h4>Buy vs Rent</h4>
                                            <div class="result-row">
                                                <span class="result-label">Rent Equivalent
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Rent Equivalent', '<p>The monthly <strong>dead money</strong> — real lost money that does not build any equity.</p><p><strong>Includes:</strong> mortgage interest (all tranches) + recurring costs (maintenance, incidentals, etc.). Vacancy and management are left out: only a landlord pays them.</p><p><strong>Note:</strong> Uses a simplified linear interest calculation, since actual amortization schedules are front-loaded with interest.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatCurrency(snapshot.monthlyRentEquivalent) }} / mo</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Monthly Principal
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Monthly Principal', '<p>The monthly amount that goes toward paying down the mortgage principal.</p><p>This money builds equity in the property — comparable to investing this amount monthly in the market instead.</p><p><strong>Note:</strong> Uses a simplified linear calculation (total principal ÷ term).</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatCurrency(snapshot.monthlyLinearPrincipal) }} / mo</span>
                                            </div>
                                            <h4>Property Reference</h4>
                                            <div class="result-row">
                                                <span class="result-label">Price / m²</span>
                                                <span class="result-value">{{ snapshot.pricePerSquareMeter === null ? '—' : formatCurrency(snapshot.pricePerSquareMeter) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Simplified Taxable Income
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Simplified Taxable Income', '<p>Rough estimate of additional taxable income from rental revenue, assuming 20% of gross annual rent is taxable after deductions.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatCurrency(snapshot.simplifiedTaxableIncome) }} / yr</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Breakeven Rent
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Breakeven Rent', '<p>The minimum monthly rent needed to cover all costs (recurring costs + mortgage payments) and achieve a net cash flow of zero.</p><p>Vacancy and management are a share of the rent, so they are counted on the breakeven rent itself.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatBreakevenRent(snapshot.breakevenMonthlyRent) }}</span>
                                            </div>
                                            <h4>Investment Returns</h4>
                                            <div class="result-row">
                                                <span class="result-label">Monthly Cash Flow</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.leveragedCashFlow / 12) }} / mo</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label font-bold">Total Levered Yield (ROI)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Total Levered Yield (ROI)', '<p>The total year-1 return on your cash invested, including net cash flow, equity buildup, and property appreciation.</p><p><strong>Formula:</strong> (Net Cash Flow + Year-1 Equity Buildup + Annual Appreciation) / Total Equity</p><p>This is the most complete metric for comparing against alternative investments (e.g. putting the same equity into an ETF).</p>')" />
                                                </span>
                                                <span class="result-value font-bold">{{ formatPct(snapshot.totalLeveredYield) }}</span>
                                            </div>
                                        </div>
                                    </TabPanel>

                                    <!-- Tab 2: Affordability -->
                                    <TabPanel header="Affordability" value="affordability">
                                        <div class="report-section">
                                            <h4>Total Housing Cost</h4>
                                            <div class="cost-table">
                                                <div class="cost-table-header">
                                                    <span></span>
                                                    <span class="cost-col-header">Month</span>
                                                    <span class="cost-col-header">Year</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label">Mortgage Payments</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalMonthlyMortgagePayments) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalAnnualMortgagePayments) }}</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label">Recurring Costs</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalRecurringCosts / 12) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalRecurringCosts) }}</span>
                                                </div>
                                                <div class="cost-table-row" :class="{ 'font-bold': !isRental }">
                                                    <span class="cost-table-label">Total</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalMonthlyHousingCost) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalMonthlyHousingCost * 12) }}</span>
                                                </div>
                                                <template v-if="isRental">
                                                    <div class="cost-table-row">
                                                        <span class="cost-table-label">Rent Income</span>
                                                        <span class="cost-table-value">−{{ formatCurrency(snapshot.annualRent / 12) }}</span>
                                                        <span class="cost-table-value">−{{ formatCurrency(snapshot.annualRent) }}</span>
                                                    </div>
                                                    <div class="cost-table-row font-bold">
                                                        <span class="cost-table-label">Paid From Your Income</span>
                                                        <span class="cost-table-value">{{ formatCurrency(snapshot.monthlyPaidFromIncome) }}</span>
                                                        <span class="cost-table-value">{{ formatCurrency(snapshot.monthlyPaidFromIncome * 12) }}</span>
                                                    </div>
                                                </template>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <div class="result-row">
                                                <span class="result-label flex align-items-center gap-2">
                                                    Affordability Ratio
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Affordability Ratio', affordabilityHelp)" />
                                                    <ProgressBar :value="Math.min(snapshot.affordabilityRatio, 100)" :showValue="false" :pt="{ root: { style: { width: '5rem', height: '0.5rem' } }, value: { style: { background: affordabilityColor(snapshot.affordabilityRatio) } } }" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.affordabilityRatio) }}</span>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <div class="result-row">
                                                <span class="result-label flex align-items-center gap-2">
                                                    Loan-to-Value (LTV)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Loan-to-Value (LTV)', ltvHelp)" />
                                                    <ProgressBar :value="Math.min(snapshot.loanToValuePct, 100)" :showValue="false" :pt="{ root: { style: { width: '5rem', height: '0.5rem' } }, value: { style: { background: ltvColor(snapshot.loanToValuePct) } } }" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.loanToValuePct) }}</span>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>Swiss Mortgage Reference
                                                <span class="text-color-secondary text-sm font-normal">({{ propertyUseLabel }})</span>
                                                <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                   @click="openHelp('Swiss Mortgage Reference', swissReferenceHelp)" />
                                            </h4>
                                            <div class="result-row">
                                                <span class="result-label">Maximum 1st Mortgage (2/3 — no amortization)</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.swissFirstMortgage) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Maximum 2nd Mortgage (above 2/3 — amortize within {{ swissRules.amortizationYears }} years)</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.swissSecondMortgage) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Minimum Equity ({{ swissRules.minEquityPct }}%)</span>
                                                <span class="result-value">{{ formatCurrency(snapshot.swissMinEquity) }}</span>
                                            </div>
                                        </div>
                                    </TabPanel>

                                    <!-- Tab 3: Amortization -->
                                    <TabPanel header="Amortization" value="amortization">
                                        <div class="report-section" v-if="amortizationSchedule.length > 0">
                                            <div class="chart-wrap">
                                                <VChart :option="amortizationChartOption" autoresize class="chart" />
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>
                                                Swiss Mortgage Rules
                                                <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer ml-2"
                                                   @click="openHelp('Swiss Mortgage Rules', '<p>In Switzerland, when a mortgage covers more than <strong>2/3</strong> of the property value, it is split into two tranches:</p><h4>First Mortgage (up to 2/3)</h4><ul><li>Covers up to 66.7% of the property value.</li><li>Can be amortized, but the borrower is <strong>under no obligation</strong> to do so — you can just pay interest.</li></ul><h4>Second Mortgage (above 2/3)</h4><ul><li>Covers the portion between your equity and the 2/3 mark.</li><li>Banks often charge <strong>higher interest rates</strong> on this tranche.</li><li>Must be <strong>fully amortized within 15 years</strong>; for a rental property banks usually want <strong>10 years</strong>.</li><li>Many banks also want it paid off before the borrower turns <strong>65</strong> (retirement age).</li></ul><h4>Equity Requirements</h4><ul><li>Banks usually want at least <strong>20%</strong> equity for a home you live in (some accept 10% in specific cases), and <strong>25%</strong> for a rental property.</li><li>At least <strong>10%</strong> must be a direct cash contribution (not from pension funds).</li><li>2nd pillar (pension) funds can be used for the remaining equity, but only for a home you live in.</li></ul>')" />
                                            </h4>
                                        </div>

                                        <div class="report-section">
                                            <div class="cost-table">
                                                <div class="cost-table-header">
                                                    <span class="cost-table-label"><h4 style="margin: 0">Total Payments</h4></span>
                                                    <span class="cost-col-header">Month</span>
                                                    <span class="cost-col-header">Year</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label"></span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalMonthlyMortgagePayments) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.totalAnnualMortgagePayments) }}</span>
                                                </div>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>Mortgage Summary</h4>
                                            <div v-for="md in snapshot.mortgageDetails" :key="'sum-' + md.name" class="mortgage-summary">
                                                <div class="result-row font-bold">
                                                    <span>{{ md.name }}</span>
                                                </div>
                                                <div class="result-row">
                                                    <span class="result-label">Principal</span>
                                                    <span class="result-value">{{ formatCurrency(md.principal) }}</span>
                                                </div>
                                                <div class="result-row">
                                                    <span class="result-label">{{ md.amortize ? 'Total Interest' : 'Annual Interest' }}</span>
                                                    <span class="result-value">{{ formatCurrency(md.totalInterest) }}</span>
                                                </div>
                                                <div class="result-row" v-if="md.amortize">
                                                    <span class="result-label flex align-items-center gap-2">
                                                        Interest / Principal
                                                        <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                           @click="openHelp('Interest / Principal', '<p>Shows how much total interest you pay relative to the borrowed principal.</p><p>Lower is better — e.g. <strong>30%</strong> means you pay 30 cents of interest for every euro borrowed.</p>')" />
                                                        <ProgressBar :value="Math.min(md.interestToPrincipalRatio, 100)" :showValue="false" :pt="{ root: { style: { width: '5rem', height: '0.5rem' } }, value: { style: { background: interestRatioColor(md.interestToPrincipalRatio) } } }" />
                                                    </span>
                                                    <span class="result-value">{{ md.interestToPrincipalRatio.toFixed(1) }}%</span>
                                                </div>
                                                <div class="cost-table">
                                                    <div class="cost-table-header">
                                                        <span></span>
                                                        <span class="cost-col-header">Month</span>
                                                        <span class="cost-col-header">Year</span>
                                                    </div>
                                                    <div class="cost-table-row">
                                                        <span class="cost-table-label">Payment</span>
                                                        <span class="cost-table-value">{{ formatCurrency(md.monthlyPayment) }}</span>
                                                        <span class="cost-table-value">{{ formatCurrency(md.annualPayment) }}</span>
                                                    </div>
                                                </div>
                                            </div>
                                        </div>

                                    </TabPanel>

                                    <!-- Tab 4: Rentability -->
                                    <TabPanel header="Rentability" value="rentability">
                                        <div class="report-section">
                                            <h4>Income vs Expenses</h4>
                                            <div class="cost-table">
                                                <div class="cost-table-header">
                                                    <span></span>
                                                    <span class="cost-col-header">Month</span>
                                                    <span class="cost-col-header">Year</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label">Rent Income</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.annualRent / 12) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.annualRent) }}</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label">Recurring Costs
                                                        <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                           @click="openHelp('Recurring Costs', '<p>Includes property tax, insurance, maintenance, incidental (' + incidentalPct.toFixed(1) + '% = ' + formatCurrency(snapshot.incidentalCost) + '/yr), and other costs.</p><p><strong>Incidental</strong> is a yearly reserve for bigger expenses (e.g. repairs). A common rule of thumb is <strong>1%</strong> of the property value, though this should be evaluated more thoroughly.</p>')" />
                                                    </span>
                                                    <span class="cost-table-value">−{{ formatCurrency(snapshot.totalRecurringCosts / 12) }}</span>
                                                    <span class="cost-table-value">−{{ formatCurrency(snapshot.totalRecurringCosts) }}</span>
                                                </div>
                                                <div class="cost-table-row">
                                                    <span class="cost-table-label">Mortgage Payments</span>
                                                    <span class="cost-table-value">−{{ formatCurrency(snapshot.totalMonthlyMortgagePayments) }}</span>
                                                    <span class="cost-table-value">−{{ formatCurrency(snapshot.totalAnnualMortgagePayments) }}</span>
                                                </div>
                                                <div class="cost-table-row font-bold">
                                                    <span class="cost-table-label">Net Cash Flow</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.leveragedCashFlow / 12) }}</span>
                                                    <span class="cost-table-value">{{ formatCurrency(snapshot.leveragedCashFlow) }}</span>
                                                </div>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>Property Metrics (unlevered)</h4>
                                            <div class="result-row">
                                                <span class="result-label">Gross Annual Return
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Gross Annual Return', '<p>Annual rent income as a percentage of the market value, before any expenses.</p><p><strong>Formula:</strong> Annual Rent / Market Value</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.grossAnnualReturn) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Net Operating Income (NOI)
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Net Operating Income (NOI)', '<p>Rental income minus all recurring operating costs, but before mortgage payments.</p><p><strong>Formula:</strong> Annual Rent − Recurring Costs</p><p>NOI is useful for comparing properties regardless of how they are financed.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatCurrency(snapshot.noi) }} / yr</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Cap Rate
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Cap Rate', '<p>The capitalization rate measures the property\'s return independent of financing.</p><p><strong>Formula:</strong> NOI / Market Value</p><p>A higher cap rate indicates a potentially better investment, but may also reflect higher risk.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.capRate) }}</span>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>Levered Yield (cash flow + equity buildup)</h4>
                                            <div class="result-row">
                                                <span class="result-label">Year-1
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Levered Yield (Year-1)', '<p>The return on your actual cash invested (equity), including net cash flow and equity buildup from mortgage principal repayment.</p><p><strong>Formula:</strong> (Net Cash Flow + Annual Equity Buildup) / Total Equity</p><p><strong>Note:</strong> Equity buildup uses the actual year-1 principal repayment from the amortization schedule. In early years, most of the mortgage payment goes to interest, so this value will be lower than a simple average over the loan term.</p><p>This metric is useful for comparing against alternative investments (e.g. putting the same equity into an ETF).</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.leveredYield) }}</span>
                                            </div>
                                            <div class="result-row">
                                                <span class="result-label">Average
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Levered Yield (Average)', '<p>Same as year-1 Levered Yield but using a linear average of equity buildup over the full mortgage term, instead of the year-1 value.</p><p><strong>Formula:</strong> (Net Cash Flow + Principal / Term Years) / Total Equity</p><p>This gives a sense of the average annual return over the life of the mortgage. Compare with the year-1 value to see how returns improve as more principal is repaid each year.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.avgLeveredYield) }}</span>
                                            </div>
                                        </div>

                                        <div class="report-section">
                                            <h4>Total Levered Yield (+ appreciation)</h4>
                                            <div class="result-row font-bold">
                                                <span class="result-label">Year-1
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Total Levered Yield (Year-1)', '<p>Levered Yield plus property appreciation, using year-1 equity buildup.</p><p><strong>Formula:</strong> (Net Cash Flow + Year-1 Equity Buildup + Annual Appreciation) / Total Equity</p><p>Annual appreciation is calculated as Market Value × Property Appreciation %. This is the most complete year-1 return metric for comparing against an ETF.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.totalLeveredYield) }}</span>
                                            </div>
                                            <div class="result-row font-bold">
                                                <span class="result-label">Average
                                                    <i class="ti ti-help-circle text-color-secondary text-sm cursor-pointer"
                                                       @click="openHelp('Total Levered Yield (Average)', '<p>Same as year-1 Total Levered Yield but using a linear average of equity buildup over the full mortgage term.</p><p><strong>Formula:</strong> (Net Cash Flow + Principal / Term Years + Annual Appreciation) / Total Equity</p><p>This represents the average total annual return over the life of the mortgage, including property appreciation.</p>')" />
                                                </span>
                                                <span class="result-value">{{ formatPct(snapshot.avgTotalLeveredYield) }}</span>
                                            </div>
                                        </div>
                                    </TabPanel>
                                </TabView>
                            </template>
                        </Card>
                    </div>
                </div>

                <!-- Save As Dialog -->
                <Dialog v-model:visible="showSaveDialog" header="Save as New Scenario" :modal="true" :style="{ width: '30rem' }">
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="caseName">Name</label>
                            <InputText id="caseName" v-model="saveName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="caseDesc">Description</label>
                            <Textarea id="caseDesc" v-model="saveDescription" rows="3" class="w-full" />
                        </div>
                    </div>
                    <template #footer>
                        <Button label="Save" @click="handleSaveAs" :disabled="!saveName" />
                        <Button label="Cancel" text @click="showSaveDialog = false" />
                    </template>
                </Dialog>

                <!-- Edit Name & Description Dialog -->
                <Dialog v-model:visible="showEditDialog" header="Edit Scenario" :modal="true" :style="{ width: '35rem' }">
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="editName">Name</label>
                            <InputText id="editName" v-model="activeCaseName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="editDesc">Description</label>
                            <Textarea id="editDesc" v-model="activeCaseDescription" rows="3" class="w-full" />
                        </div>
                        <div class="field">
                            <label>Attachment</label>
                            <div v-if="activeCaseAttachmentId" class="flex align-items-center gap-2">
                                <Button
                                    icon="ti ti-paperclip"
                                    label="View attachment"
                                    text
                                    size="small"
                                    @click="viewAttachment"
                                />
                                <Button icon="ti ti-trash" text rounded severity="danger" size="small" @click="handleAttachmentDelete" v-tooltip.bottom="'Remove attachment'" />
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

                <Dialog v-model:visible="showHelpDialog" :header="helpDialogTitle" :modal="true" :style="{ width: '40rem' }">
                    <div v-html="helpDialogContent"></div>
                </Dialog>

            </div>
        </template>
    </ResponsiveHorizontal>

    <!-- Print View -->
    <div v-show="showPrintView" class="print-view">
        <h1>{{ activeCaseName }}</h1>
        <p v-if="activeCaseDescription" class="print-description">{{ activeCaseDescription }}</p>

        <!-- Section: Overview -->
        <div class="print-section print-overview">
            <h2>Overview</h2>
            <table class="print-table">
                <tbody>
                <tr><td>Affordability Ratio</td><td>{{ formatPct(snapshot.affordabilityRatio) }}</td><td class="print-note">Housing cost the rent doesn't cover, as % of gross income — should be below 33% for a home you live in</td></tr>
                <tr><td>Loan-to-Value (LTV)</td><td>{{ formatPct(snapshot.loanToValuePct) }}</td><td class="print-note">Mortgage as % of the lending value (lower of purchase price and market value) — typically {{ swissRules.maxLtvPct }}% maximum ({{ propertyUseLabel }})</td></tr>
                <tr><td>Total Invested (Equity + Costs)</td><td>{{ formatCurrency(snapshot.totalInvested) }}</td><td class="print-note">Total cash outlay at closing</td></tr>
                <tr><td>Total Housing Cost</td><td>{{ formatCurrency(snapshot.totalMonthlyHousingCost * 12) }} / yr</td><td class="print-note">Mortgage payments + recurring costs</td></tr>
                <tr><td>Price / m²</td><td>{{ snapshot.pricePerSquareMeter === null ? '—' : formatCurrency(snapshot.pricePerSquareMeter) }}</td><td class="print-note">Useful for comparing with local market averages</td></tr>
                <tr><td>Simplified Taxable Income</td><td>{{ formatCurrency(snapshot.simplifiedTaxableIncome) }} / yr</td><td class="print-note">Rough estimate — 20% of gross rent after deductions</td></tr>
                <tr><td>Breakeven Rent</td><td>{{ formatBreakevenRent(snapshot.breakevenMonthlyRent) }}</td><td class="print-note">Minimum rent to cover all costs with zero cash flow</td></tr>
                <tr><td>Monthly Cash Flow</td><td>{{ formatCurrency(snapshot.leveragedCashFlow / 12) }} / mo</td><td class="print-note">Net income after all expenses and mortgage payments</td></tr>
                <tr class="print-total"><td>Total Levered Yield (ROI)</td><td>{{ formatPct(snapshot.totalLeveredYield) }}</td><td class="print-note">Year-1 return on equity: cash flow + equity buildup + appreciation</td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Property & Purchase Costs -->
        <div class="print-section">
            <h2>Property</h2>
            <table class="print-table">
                <tbody>
                <tr><td>Use</td><td>{{ isRental ? 'Rental property' : 'Own use' }}</td><td class="print-note">Typical bank limits: at least {{ swissRules.minEquityPct }}% equity, and the mortgage above 2/3 amortized within {{ swissRules.amortizationYears }} years</td></tr>
                <tr><td>Purchase Price</td><td>{{ formatCurrency(purchasePrice) }}</td><td class="print-note">Agreed transaction price</td></tr>
                <tr><td>Market Value</td><td>{{ formatCurrency(marketValue) }}</td><td class="print-note">Appraised or estimated current value — used for appreciation, maintenance, gross return, cap rate and loan-to-value</td></tr>
                <tr><td>Square Meters</td><td>{{ squareMeters }} m²</td><td class="print-note"></td></tr>
                <tr><td>Price / m²</td><td>{{ snapshot.pricePerSquareMeter === null ? '—' : formatCurrency(snapshot.pricePerSquareMeter) }}</td><td class="print-note">Useful for comparing with local market averages</td></tr>
                </tbody>
            </table>
        </div>

        <div class="print-section">
            <h2>One-time Purchase Costs</h2>
            <p class="print-hint">Fees paid once at closing, on top of the purchase price.</p>
            <table class="print-table">
                <tbody>
                <tr><td>Transfer Tax ({{ transferTaxPct }}%)</td><td>{{ formatCurrency(snapshot.transferTaxCost) }}</td><td class="print-note">Tax on the property transfer, often split between buyer and seller</td></tr>
                <tr><td>Notary ({{ notaryFeePct }}%)</td><td>{{ formatCurrency(snapshot.notaryFeeCost) }}</td><td class="print-note">Land registry office fees for the deed</td></tr>
                <tr><td>Land Registry ({{ landRegistryPct }}%)</td><td>{{ formatCurrency(snapshot.landRegistryCost) }}</td><td class="print-note">Fee for registering the ownership change</td></tr>
                <tr><td>Mortgage Deed</td><td>{{ formatCurrency(mortgageDeedCost) }}</td><td class="print-note">Issuance of a new mortgage deed, if needed</td></tr>
                <tr class="print-total"><td>Total One-time Costs</td><td>{{ formatCurrency(snapshot.totalOneTimeCosts) }}</td><td></td></tr>
                <tr class="print-total"><td>Total Purchase Cost (Price + Fees)</td><td>{{ formatCurrency(snapshot.totalPurchaseCost) }}</td><td></td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Financing -->
        <div class="print-section">
            <h2>Financing</h2>
            <p class="print-hint">How the purchase is funded — equity contribution and mortgage structure.</p>
            <table class="print-table">
                <tbody>
                <tr><td>Gross Annual Income</td><td>{{ formatCurrency(grossAnnualIncome) }}</td><td class="print-note">Used for affordability ratio calculation</td></tr>
                <tr><td>Cash Equity</td><td>{{ formatCurrency(cashEquity) }}</td><td class="print-note">Direct cash contribution</td></tr>
                <tr v-for="eq in additionalEquity" :key="'print-eq-' + eq.name"><td>{{ eq.name }}</td><td>{{ formatCurrency(eq.amount) }}</td><td class="print-note"></td></tr>
                <tr class="print-total"><td>Total Equity</td><td>{{ formatCurrency(snapshot.totalEquity) }}</td><td class="print-note">{{ formatPct(snapshot.equityContributionPct) }} of purchase price</td></tr>
                <tr class="print-total"><td>Total Invested (Equity + Costs)</td><td>{{ formatCurrency(snapshot.totalInvested) }}</td><td class="print-note">Total cash outlay at closing</td></tr>
                </tbody>
            </table>
        </div>

        <div class="print-section">
            <h3>Mortgages</h3>
            <div v-for="md in snapshot.mortgageDetails" :key="'print-m-' + md.name" class="print-mortgage">
                <h4>{{ md.name }}</h4>
                <table class="print-table">
                    <tbody>
                    <tr><td>Principal</td><td>{{ formatCurrency(md.principal) }}</td><td class="print-note">{{ md.splitPct.toFixed(0) }}% of total mortgage needed</td></tr>
                    <tr><td>Interest Rate</td><td>{{ md.interestRate }}%</td><td class="print-note"></td></tr>
                    <tr><td>Term</td><td>{{ md.termYears }} years</td><td class="print-note"></td></tr>
                    <tr><td>Type</td><td>{{ md.amortize ? 'Amortizing' : 'Interest-only' }}</td><td class="print-note">{{ md.amortize ? 'Principal repaid over the term' : 'Only interest paid — principal due at maturity or refinance' }}</td></tr>
                    <tr><td>Monthly Payment</td><td>{{ formatCurrency(md.monthlyPayment) }}</td><td class="print-note"></td></tr>
                    <tr><td>Annual Payment</td><td>{{ formatCurrency(md.annualPayment) }}</td><td class="print-note"></td></tr>
                    <tr v-if="md.amortize"><td>Total Interest Paid</td><td>{{ formatCurrency(md.totalInterest) }}</td><td class="print-note">Over the full {{ md.termYears }}-year term</td></tr>
                    <tr v-if="md.amortize"><td>Interest / Principal Ratio</td><td>{{ md.interestToPrincipalRatio.toFixed(1) }}%</td><td class="print-note">How much interest you pay per unit borrowed — lower is better</td></tr>
                    </tbody>
                </table>
            </div>
            <table class="print-table">
                <tbody>
                <tr class="print-total"><td>Total Monthly Payments</td><td>{{ formatCurrency(snapshot.totalMonthlyMortgagePayments) }}</td><td></td></tr>
                <tr class="print-total"><td>Total Annual Payments</td><td>{{ formatCurrency(snapshot.totalAnnualMortgagePayments) }}</td><td></td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Recurring Costs -->
        <div class="print-section">
            <h2>Recurring Costs (yearly)</h2>
            <p class="print-hint">Ongoing annual expenses for owning and operating the property.</p>
            <table class="print-table" v-if="useSimpleCosts">
                <tbody>
                <tr><td>Incidental ({{ incidentalPct }}%)</td><td>{{ formatCurrency(snapshot.incidentalCost) }}</td><td class="print-note">Simplified estimate — {{ incidentalPct }}% of purchase price covers maintenance, insurance, taxes, etc.</td></tr>
                <tr><td>Other Costs</td><td>{{ formatCurrency(otherCosts) }}</td><td class="print-note">Any additional recurring expenses not captured above</td></tr>
                <tr class="print-total"><td>Total Recurring Costs</td><td>{{ formatCurrency(snapshot.totalRecurringCosts) }}</td><td></td></tr>
                </tbody>
            </table>
            <table class="print-table" v-else>
                <tbody>
                <tr><td>Property Tax</td><td>{{ formatCurrency(propertyTax) }}</td><td class="print-note">Annual property / real estate tax</td></tr>
                <tr><td>Insurance</td><td>{{ formatCurrency(insurance) }}</td><td class="print-note">Building and liability insurance</td></tr>
                <tr><td>Maintenance Reserve ({{ maintenancePct }}%)</td><td>{{ formatCurrency(snapshot.maintenanceCost) }}</td><td class="print-note">{{ maintenancePct }}% of market value — covers in-unit repairs (appliances, fixtures, paint)</td></tr>
                <tr><td>Renovation Fund</td><td>{{ formatCurrency(renovationFund) }}</td><td class="print-note">Building-level reserve for major works (roof, façade, common areas)</td></tr>
                <tr v-if="isRental"><td>Vacancy Allowance ({{ vacancyPct }}%)</td><td>{{ formatCurrency(snapshot.vacancyCost) }}</td><td class="print-note">{{ vacancyPct }}% of gross rent — reserve for tenant turnover periods</td></tr>
                <tr v-if="isRental"><td>Property Management ({{ managementPct }}%)</td><td>{{ formatCurrency(snapshot.managementCost) }}</td><td class="print-note">{{ managementPct }}% of gross rent — professional management fees</td></tr>
                <tr class="print-total"><td>Total Recurring Costs</td><td>{{ formatCurrency(snapshot.totalRecurringCosts) }}</td><td></td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Affordability -->
        <div class="print-section">
            <h2>Affordability</h2>
            <p class="print-hint">Can you comfortably carry this property? Total housing cost vs. income, and equity position.</p>
            <table class="print-table">
                <tbody>
                <tr><td>Monthly Housing Cost</td><td>{{ formatCurrency(snapshot.totalMonthlyHousingCost) }} / mo</td><td class="print-note">Mortgage payments + recurring costs</td></tr>
                <tr><td>Annual Housing Cost</td><td>{{ formatCurrency(snapshot.totalMonthlyHousingCost * 12) }} / yr</td><td class="print-note"></td></tr>
                <tr v-if="isRental"><td>Paid From Your Income</td><td>{{ formatCurrency(snapshot.monthlyPaidFromIncome) }} / mo</td><td class="print-note">Housing cost minus the rent income</td></tr>
                <tr><td>Affordability Ratio</td><td>{{ formatPct(snapshot.affordabilityRatio) }}</td><td class="print-note">Housing cost the rent doesn't cover, as % of gross income — should be below 33% for a home you live in</td></tr>
                <tr><td>Loan-to-Value (LTV)</td><td>{{ formatPct(snapshot.loanToValuePct) }}</td><td class="print-note">Mortgage as % of the lending value (lower of purchase price and market value) — typically {{ swissRules.maxLtvPct }}% maximum allowed ({{ propertyUseLabel }})</td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Income vs Expenses -->
        <div class="print-section">
            <h2>Income vs Expenses</h2>
            <p class="print-hint">Annual cash flow from the rental property — what comes in vs. what goes out.</p>
            <table class="print-table">
                <tbody>
                <tr><td>Gross Rent Income</td><td>{{ formatCurrency(snapshot.annualRent) }} / yr</td><td class="print-note">{{ formatCurrency(snapshot.annualRent / 12) }} / mo</td></tr>
                <tr><td>Recurring Costs</td><td>−{{ formatCurrency(snapshot.totalRecurringCosts) }} / yr</td><td class="print-note">All operating expenses</td></tr>
                <tr><td>Mortgage Payments</td><td>−{{ formatCurrency(snapshot.totalAnnualMortgagePayments) }} / yr</td><td class="print-note">Interest + principal repayment</td></tr>
                <tr class="print-total"><td>Net Cash Flow</td><td>{{ formatCurrency(snapshot.leveragedCashFlow) }} / yr</td><td class="print-note">{{ formatCurrency(snapshot.leveragedCashFlow / 12) }} / mo — money left after all costs</td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Property Metrics -->
        <div class="print-section">
            <h2>Property Metrics (unlevered)</h2>
            <p class="print-hint">Performance indicators independent of financing — useful for comparing properties.</p>
            <table class="print-table">
                <tbody>
                <tr><td>Gross Annual Return</td><td>{{ formatPct(snapshot.grossAnnualReturn) }}</td><td class="print-note">Annual Rent / Market Value — before any expenses</td></tr>
                <tr><td>Net Operating Income (NOI)</td><td>{{ formatCurrency(snapshot.noi) }} / yr</td><td class="print-note">Rent − Recurring Costs — before mortgage payments</td></tr>
                <tr><td>Cap Rate</td><td>{{ formatPct(snapshot.capRate) }}</td><td class="print-note">NOI / Market Value — the property's return regardless of how it's financed</td></tr>
                <tr><td>Breakeven Rent</td><td>{{ formatBreakevenRent(snapshot.breakevenMonthlyRent) }}</td><td class="print-note">Minimum rent to cover all costs and achieve zero cash flow</td></tr>
                <tr><td>Simplified Taxable Income (20%)</td><td>{{ formatCurrency(snapshot.simplifiedTaxableIncome) }} / yr</td><td class="print-note">Rough estimate — 20% of gross rent after deductions</td></tr>
                </tbody>
            </table>
        </div>

        <!-- Section: Investment Returns -->
        <div class="print-section">
            <h2>Investment Returns (levered)</h2>
            <p class="print-hint">Return on your actual cash invested (equity), factoring in leverage, equity buildup, and appreciation.</p>

            <h3>Levered Yield (cash flow + equity buildup)</h3>
            <table class="print-table">
                <tbody>
                <tr><td>Year-1</td><td>{{ formatPct(snapshot.leveredYield) }}</td><td class="print-note">(Net Cash Flow + Year-1 Equity Buildup) / Total Equity</td></tr>
                <tr><td>Average</td><td>{{ formatPct(snapshot.avgLeveredYield) }}</td><td class="print-note">Using linear average of equity buildup over the mortgage term</td></tr>
                </tbody>
            </table>

            <h3>Total Levered Yield (+ property appreciation at {{ housingPriceIncreasePct }}%/yr)</h3>
            <table class="print-table">
                <tbody>
                <tr class="print-total"><td>Year-1</td><td>{{ formatPct(snapshot.totalLeveredYield) }}</td><td class="print-note">(Net Cash Flow + Equity Buildup + Appreciation) / Total Equity — best single metric for ROI comparison</td></tr>
                <tr class="print-total"><td>Average</td><td>{{ formatPct(snapshot.avgTotalLeveredYield) }}</td><td class="print-note">Average annual total return over the mortgage term</td></tr>
                </tbody>
            </table>
        </div>
    </div>
</template>

<style scoped>
.form-grid {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}

.section-header {
    font-weight: 700;
    font-size: 0.95rem;
    color: var(--primary-color);
    border-bottom: 1px solid var(--surface-200);
    padding-bottom: 0.25rem;
    margin-top: 0.5rem;
}

.field-controls {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    width: 100%;
}

.field-input {
    width: 100%;
}

.field-input :deep(.p-inputnumber) {
    width: 100%;
}

.field-slider {
    width: 100%;
}

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.field-summary {
    font-size: 0.9rem;
    color: var(--text-color-secondary);
    padding: 0.25rem 0;
}

.mortgage-block {
    border: 1px solid var(--surface-200);
    border-radius: 6px;
    padding: 0.75rem;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
}

.mortgage-name {
    font-weight: 600;
    width: 10rem;
}

.dynamic-item {
    padding-left: 0.5rem;
    border-left: 3px solid var(--surface-200);
}

.financing-warning {
    color: var(--c-orange-500);
    font-weight: 600;
    font-size: 0.9rem;
    padding: 0.5rem;
    background: var(--c-orange-50);
    border-radius: 4px;
}

:deep(.p-card-content) {
    overflow: visible;
}



.chart-wrap {
    margin-bottom: 1.5rem;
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
    margin-top: 1rem;
    border-top: 1px solid var(--surface-200);
}

.result-row {
    display: flex;
    justify-content: space-between;
    align-items: center;
    min-height: 1.5rem;
}

.result-label {
    color: var(--text-color-secondary);
}

.result-label-indent {
    padding-left: 1rem;
}

.result-value {
    font-weight: 600;
}

.report-section {
    margin-bottom: 1.5rem;
}

.report-section h4 {
    margin: 0 0 0.75rem 0;
    font-size: 1rem;
}

.mortgage-summary {
    margin-bottom: 1rem;
    padding: 0.75rem;
    border: 1px solid var(--surface-200);
    border-radius: 6px;
}

.cost-table {
    display: flex;
    flex-direction: column;
}

.cost-table-header,
.cost-table-row {
    display: grid;
    grid-template-columns: 1fr 7rem 7rem;
    align-items: center;
    min-height: 1.75rem;
}

.cost-col-header {
    font-weight: 700;
    text-align: right;
}

.cost-table-label {
    color: var(--text-color-secondary);
}

.cost-table-indent {
    padding-left: 1rem;
}

.cost-table-value {
    text-align: right;
    font-weight: 600;
}

/* ── Print view (screen) ──────────────────────────────────────────── */
.print-view {
    display: none;
}
</style>

<style>
@media print {
    body * {
        visibility: hidden;
    }

    .print-view,
    .print-view * {
        visibility: visible !important;
    }

    .print-view {
        display: block !important;
        position: absolute;
        top: 0;
        left: 0;
        width: 100%;
        padding: 16px;
        font-size: 11px;
        color: #000;
        background: #fff;
    }

    .print-view h1 {
        font-size: 18px;
        margin: 0 0 4px 0;
        border-bottom: 2px solid #000;
        padding-bottom: 4px;
    }

    .print-view h2 {
        font-size: 14px;
        margin: 12px 0 4px 0;
        border-bottom: 1px solid #999;
        padding-bottom: 2px;
    }

    .print-view h3 {
        font-size: 12px;
        margin: 10px 0 4px 0;
    }

    .print-view h4 {
        font-size: 11px;
        margin: 6px 0 2px 0;
    }

    .print-view .print-description {
        color: #666;
        margin: 0 0 8px 0;
    }

    .print-view .print-section {
        margin-bottom: 12px;
        break-inside: avoid;
    }

    .print-view .print-hint {
        color: #555;
        font-style: italic;
        margin: 0 0 4px 0;
        font-size: 10px;
    }

    .print-view .print-table {
        width: 100%;
        border-collapse: collapse;
        margin-bottom: 4px;
        table-layout: fixed;
    }

    .print-view .print-table td:first-child {
        width: 35%;
    }

    .print-view .print-table td:nth-child(2) {
        width: 18%;
    }

    .print-view .print-table td:nth-child(3) {
        width: 47%;
    }

    .print-view .print-table td {
        padding: 2px 4px;
        border-bottom: 1px solid #eee;
        vertical-align: top;
    }

    .print-view .print-table td:nth-child(2) {
        text-align: right;
        font-weight: 600;
        white-space: nowrap;
    }

    .print-view .print-table td.print-note {
        text-align: left;
        font-weight: 400;
        color: #666;
        font-size: 10px;
        padding-left: 8px;
    }

    .print-view .print-total td {
        font-weight: 700 !important;
        border-top: 1px solid #999;
    }

    .print-view .print-total td.print-note {
        font-weight: 400 !important;
    }

    .print-view .print-mortgage {
        margin-bottom: 8px;
    }

}
</style>
