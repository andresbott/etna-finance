<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import InputText from 'primevue/inputtext'
import InputNumber from 'primevue/inputnumber'
import SelectButton from 'primevue/selectbutton'
import Slider from 'primevue/slider'
import MultiSelect from 'primevue/multiselect'
import Button from 'primevue/button'
import Card from 'primevue/card'
import Tooltip from 'primevue/tooltip'
import { ResponsiveHorizontal } from '@/components/layout'
import Message from 'primevue/message'
import { useAccounts } from '@/composables/useAccounts'
import { useTaxEntryPreview } from '@/composables/useTaxPreview'
import { formatCurrency } from '@/utils/currency'
import { useSettingsStore } from '@/store/settingsStore'
import { invalidateAndRefetch } from '@/composables/queryUtils'
import {
    createCase,
    getCase,
    updateCase,
    type TaxCurve,
    type TaxEntryParams
} from '@/lib/api/ToolsData'
import { computeTax, isValidCurve, normalizeTaxParams } from '@/lib/simulators/tax'
import TaxCurveHelperDialog from './TaxCurveHelperDialog.vue'

const vTooltip = Tooltip

const TOOL_TYPE = 'tax-simulator'
const LIST_PATH = '/tax-simulator'

const route = useRoute()
const router = useRouter()
const queryClient = useQueryClient()
const { accounts } = useAccounts()

const caseId = computed(() => (route.params.id ? Number(route.params.id) : undefined))

const name = ref('')
const kind = ref<TaxEntryParams['kind']>('income')
const accountIds = ref<number[]>([])
const allowance = ref<number | null>(0)
const rateMode = ref<TaxEntryParams['rateMode']>('fixed')
const fixedRatePct = ref<number | null>(0)
const topRatePct = ref<number | null>(null)
const midpoint = ref<number | null>(null)
const steepness = ref<number | null>(null)
const helperVisible = ref(false)
const saving = ref(false)
const loadFailed = ref(false)
// The form stays hidden until the stored entry is in, so its defaults never show
const loading = ref(caseId.value !== undefined)
const saveError = ref('')

const kindOptions = [
    { label: 'Wealth', value: 'wealth' },
    { label: 'Income', value: 'income' }
]
const rateModeOptions = [
    { label: 'Fixed', value: 'fixed' },
    { label: 'Curve', value: 'curve' }
]

const allowanceLabel = computed(() => (kind.value === 'wealth' ? 'Free margin' : 'Deductions'))

// The slider covers the usual range; the input above it still takes any amount
const allowanceSliderRange = computed(() =>
    kind.value === 'wealth' ? { max: 500000, step: 1000 } : { max: 100000, step: 500 }
)
const allowanceSlider = computed<number>({
    get: () => allowance.value ?? 0,
    set: (value) => {
        allowance.value = value
    }
})

const curve = computed<TaxCurve>(() => ({
    topRatePct: topRatePct.value ?? 0,
    midpoint: midpoint.value ?? 0,
    steepness: steepness.value ?? 0
}))

// The first curve field that is out of range, for the inline message
const curveProblem = computed(() => {
    if (rateMode.value !== 'curve' || isValidCurve(curve.value)) return ''
    if (!(curve.value.topRatePct > 0 && curve.value.topRatePct <= 100))
        return 'Top rate must be above 0 and at most 100'
    if (!(curve.value.midpoint > 0)) return 'Midpoint must be above 0'
    return 'Steepness must be above 0'
})

const canSave = computed(() => name.value.trim() !== '' && !curveProblem.value && !saving.value)

onMounted(async () => {
    if (caseId.value === undefined) return
    try {
        const stored = await getCase<Partial<TaxEntryParams>>(TOOL_TYPE, caseId.value)
        const p = normalizeTaxParams(stored.params ?? {})
        name.value = stored.name
        kind.value = p.kind
        accountIds.value = p.accountIds
        allowance.value = p.allowance
        rateMode.value = p.rateMode
        fixedRatePct.value = p.fixedRatePct
        topRatePct.value = p.curve.topRatePct
        midpoint.value = p.curve.midpoint
        steepness.value = p.curve.steepness
    } catch {
        loadFailed.value = true
    } finally {
        loading.value = false
    }
})

const settings = useSettingsStore()
const mainCurrency = computed(() => settings.mainCurrency)

const preview = useTaxEntryPreview(kind, accountIds)

// Applied here, not in the fetch: the numbers follow every keystroke without a new request
const previewTax = computed(() => {
    const raw = preview.rawBase.value
    if (raw === undefined) return undefined
    const result = computeTax(raw, {
        kind: kind.value,
        accountIds: accountIds.value,
        allowance: allowance.value ?? 0,
        rateMode: rateMode.value,
        fixedRatePct: fixedRatePct.value ?? 0,
        curve: curve.value
    })
    return { raw, ...result }
})
const formatPct = (value: number) => `${formatCurrency(value, 0, 4)}%`
const pageTitle = computed(
    () => name.value.trim() || (caseId.value === undefined ? 'New tax entry' : 'Edit tax entry')
)

function applyCurve(c: TaxCurve) {
    topRatePct.value = c.topRatePct
    midpoint.value = c.midpoint
    steepness.value = c.steepness
}

async function save() {
    if (!canSave.value) return
    saving.value = true
    saveError.value = ''
    const payload = {
        name: name.value.trim(),
        description: '',
        expectedAnnualReturn: 0,
        params: {
            kind: kind.value,
            accountIds: accountIds.value,
            allowance: allowance.value ?? 0,
            rateMode: rateMode.value,
            fixedRatePct: fixedRatePct.value ?? 0,
            curve: curve.value
        } satisfies TaxEntryParams
    }
    try {
        if (caseId.value === undefined) await createCase(TOOL_TYPE, payload)
        else await updateCase(TOOL_TYPE, caseId.value, payload)
        invalidateAndRefetch(queryClient, ['tool-cases', TOOL_TYPE])
        invalidateAndRefetch(queryClient, ['tax-preview'])
        await router.push(LIST_PATH)
    } catch {
        saveError.value = 'The entry could not be saved'
    } finally {
        saving.value = false
    }
}

function cancel() {
    router.push(LIST_PATH)
}
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="true">
        <template #default>
            <div class="tax-entry-editor p-3">
                <div class="flex align-items-center justify-content-between mb-3">
                    <div class="flex align-items-center gap-2">
                        <Button icon="ti ti-arrow-left" label="Back" text @click="cancel" />
                        <span class="text-xl font-bold">{{ pageTitle }}</span>
                    </div>
                    <Button
                        v-if="!loadFailed && !loading"
                        label="Save"
                        icon="ti ti-device-floppy"
                        size="small"
                        :disabled="!canSave"
                        @click="save"
                    />
                </div>
                <Message v-if="loadFailed" severity="error">The entry could not be loaded</Message>
                <p v-else-if="loading" class="m-0">Loading...</p>
                <div v-else class="grid">
                    <div class="col-12 md:col-5">
                        <Card>
                            <template #title>Parameters</template>
                            <template #content>
                                <div class="flex flex-column gap-3">
                                    <Message v-if="saveError" severity="error">{{
                                        saveError
                                    }}</Message>

                                    <h4 class="m-0">General</h4>
                                    <div class="flex flex-column gap-1">
                                        <label for="taxName">Name</label>
                                        <InputText id="taxName" v-model="name" fluid />
                                    </div>
                                    <div class="flex flex-column gap-1">
                                        <label>Kind</label>
                                        <SelectButton
                                            v-model="kind"
                                            :options="kindOptions"
                                            option-label="label"
                                            option-value="value"
                                            :allow-empty="false"
                                        />
                                    </div>
                                    <div class="flex flex-column gap-1">
                                        <label for="taxAccounts">Accounts</label>
                                        <MultiSelect
                                            v-model="accountIds"
                                            input-id="taxAccounts"
                                            :options="accounts ?? []"
                                            option-group-label="name"
                                            option-group-children="accounts"
                                            option-label="name"
                                            option-value="id"
                                            placeholder="Select accounts"
                                            filter
                                            fluid
                                        />
                                    </div>

                                    <h4 class="m-0 mt-2">Taxable amount</h4>
                                    <div class="flex flex-column gap-1">
                                        <label for="taxAllowance">{{ allowanceLabel }}</label>
                                        <InputNumber
                                            v-model="allowance"
                                            input-id="taxAllowance"
                                            :min="0"
                                            :max-fraction-digits="2"
                                            fluid
                                        />
                                        <Slider
                                            v-model="allowanceSlider"
                                            :min="0"
                                            :max="allowanceSliderRange.max"
                                            :step="allowanceSliderRange.step"
                                            class="w-full mt-3 mb-2"
                                            :aria-label="`${allowanceLabel} slider`"
                                        />
                                    </div>

                                    <h4 class="m-0 mt-2">Rate</h4>
                                    <div class="flex flex-column gap-1">
                                        <label>Rate mode</label>
                                        <SelectButton
                                            v-model="rateMode"
                                            :options="rateModeOptions"
                                            option-label="label"
                                            option-value="value"
                                            :allow-empty="false"
                                        />
                                    </div>

                                    <div v-if="rateMode === 'fixed'" class="flex flex-column gap-1">
                                        <label for="taxFixedRate">Rate (%)</label>
                                        <InputNumber
                                            v-model="fixedRatePct"
                                            input-id="taxFixedRate"
                                            :min="0"
                                            :max="100"
                                            :max-fraction-digits="4"
                                            fluid
                                        />
                                    </div>
                                    <template v-else>
                                        <div class="flex flex-column gap-1">
                                            <label for="taxTopRate">Top rate (%)</label>
                                            <InputNumber
                                                v-model="topRatePct"
                                                input-id="taxTopRate"
                                                :min="0"
                                                :max="100"
                                                :max-fraction-digits="4"
                                                fluid
                                            />
                                        </div>
                                        <div class="flex flex-column gap-1">
                                            <label for="taxMidpoint">Midpoint</label>
                                            <InputNumber
                                                v-model="midpoint"
                                                input-id="taxMidpoint"
                                                :min="0"
                                                :max-fraction-digits="2"
                                                fluid
                                            />
                                        </div>
                                        <div class="flex flex-column gap-1">
                                            <label for="taxSteepness">Steepness</label>
                                            <InputNumber
                                                v-model="steepness"
                                                input-id="taxSteepness"
                                                :min="0"
                                                :max-fraction-digits="4"
                                                fluid
                                            />
                                        </div>
                                        <Message
                                            v-if="curveProblem"
                                            severity="warn"
                                            :closable="false"
                                        >
                                            {{ curveProblem }}
                                        </Message>
                                        <div>
                                            <Button
                                                label="Fit from tax calculator…"
                                                icon="ti ti-chart-line"
                                                severity="secondary"
                                                @click="helperVisible = true"
                                            />
                                        </div>
                                    </template>
                                </div>
                            </template>
                        </Card>
                    </div>

                    <div class="col-12 md:col-7">
                        <Card>
                            <template #title>Preview</template>
                            <template #content>
                                <p
                                    v-if="!preview.hasAccounts.value"
                                    class="text-color-secondary m-0"
                                >
                                    Select at least one account to see the tax of this entry.
                                </p>
                                <template v-else>
                                    <Message
                                        v-if="preview.error.value"
                                        severity="error"
                                        :closable="false"
                                    >
                                        The preview could not be loaded.
                                    </Message>
                                    <div v-if="previewTax" class="cost-table">
                                        <div class="cost-table-row">
                                            <span class="cost-table-label">
                                                Raw amount ({{ mainCurrency }})
                                                <i
                                                    v-if="preview.partlyUnconverted.value"
                                                    v-tooltip.bottom="
                                                        'Some amounts have no exchange rate and are not converted.'
                                                    "
                                                    class="ti ti-alert-triangle"
                                                />
                                            </span>
                                            <span class="cost-table-value">{{
                                                formatCurrency(previewTax.raw)
                                            }}</span>
                                        </div>
                                        <div class="cost-table-row">
                                            <span class="cost-table-label"
                                                >{{ allowanceLabel }} ({{ mainCurrency }})</span
                                            >
                                            <span class="cost-table-value">{{
                                                formatCurrency(allowance ?? 0)
                                            }}</span>
                                        </div>
                                        <div class="cost-table-row">
                                            <span class="cost-table-label"
                                                >Taxed base ({{ mainCurrency }})</span
                                            >
                                            <span class="cost-table-value">{{
                                                formatCurrency(previewTax.taxedBase)
                                            }}</span>
                                        </div>
                                        <div class="cost-table-row">
                                            <span class="cost-table-label">Rate</span>
                                            <span class="cost-table-value">{{
                                                formatPct(previewTax.ratePct)
                                            }}</span>
                                        </div>
                                        <div class="cost-table-row font-bold">
                                            <span class="cost-table-label"
                                                >Tax ({{ mainCurrency }})</span
                                            >
                                            <span class="cost-table-value">{{
                                                formatCurrency(previewTax.tax)
                                            }}</span>
                                        </div>
                                    </div>
                                    <p
                                        v-else-if="preview.isLoading.value"
                                        class="text-color-secondary m-0"
                                    >
                                        Loading...
                                    </p>
                                    <p v-if="previewTax" class="text-color-secondary mb-0 mt-3">
                                        {{
                                            preview.extrapolated
                                                ? 'Current year, extrapolated to the year end.'
                                                : 'Current year, from existing data.'
                                        }}
                                    </p>
                                </template>
                            </template>
                        </Card>
                    </div>
                </div>

                <TaxCurveHelperDialog
                    v-if="!loadFailed && !loading"
                    v-model:visible="helperVisible"
                    :start="isValidCurve(curve) ? curve : undefined"
                    @apply="applyCurve"
                />
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.cost-table {
    display: flex;
    flex-direction: column;
}

.cost-table-row {
    display: grid;
    grid-template-columns: 1fr 10rem;
    align-items: center;
    min-height: 1.75rem;
}

.cost-table-label {
    color: var(--text-color-secondary);
}

.cost-table-value {
    text-align: right;
    font-weight: 600;
}
</style>
