<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { ref, computed, watch, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import Select from 'primevue/select'
import DatePicker from 'primevue/datepicker'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Textarea from 'primevue/textarea'
import Dialog from 'primevue/dialog'
import Tabs from 'primevue/tabs'
import TabList from 'primevue/tablist'
import Tab from 'primevue/tab'
import TabPanels from 'primevue/tabpanels'
import TabPanel from 'primevue/tabpanel'
import { useToast } from 'primevue/usetoast'
import {
    getCase,
    createCase,
    updateCase,
    uploadCaseAttachment,
    getCaseAttachmentUrl,
    deleteCaseAttachment,
    type MortgageSimulatorParams
} from '@/lib/api/ToolsData'
import {
    LIFE_INSURANCES,
    MAX_TERM_YEARS,
    MIN_TERM_YEARS,
    MORTGAGE_METHODS,
    MORTGAGE_TOOL_TYPE,
    computeMortgage,
    defaultMortgageParams,
    normalizeMortgageParams
} from '@/lib/simulators/mortgage'
import FileInput from '@/components/common/FileInput.vue'
import UnsavedChangesGuard from '@/components/common/UnsavedChangesGuard.vue'
import { useUnsavedChanges } from '@/composables/useUnsavedChanges'
import { useDateFormat } from '@/composables/useDateFormat'
import { parseLocalDate, toLocalDateString } from '@/utils/date'
import SliderField from './SliderField.vue'
import MortgageOverview from './MortgageOverview.vue'
import MortgagePayments from './MortgagePayments.vue'

const props = defineProps<{ caseId: number }>()

const METHOD_HINTS: Record<MortgageSimulatorParams['method'], string> = {
    annuity:
        'You pay the same amount each month. At first most of it is interest, later most of it is principal. Most banks and websites use this formula.',
    linear: 'You pay back the same principal each month, plus the interest on what is still owed. The payment falls each month, and the total interest is lower than with the annuity.',
    simple: 'A rough approximation: the interest stays at the amount of the first month until the end. It overstates the total interest.'
}

const router = useRouter()
const toast = useToast()
const { pickerDateFormat } = useDateFormat()
const leftSidebarCollapsed = ref(true)

const params = ref<MortgageSimulatorParams>(defaultMortgageParams())

const activeCaseName = ref('')
const activeCaseDescription = ref('')
const activeCaseAttachmentId = ref<number | null>(null)
const selectedAttachmentFile = ref<File | null>(null)

// Cleared fields are fixed here, so what is shown and saved is always valid
const currentParams = computed(() => normalizeMortgageParams(params.value))
const result = computed(() => computeMortgage(currentParams.value))

const startDate = computed({
    get: () => parseLocalDate(params.value.startDate),
    // The picker emits null, or text while the user types
    set: (date: unknown) => {
        if (date instanceof Date) params.value.startDate = toLocalDateString(date)
    }
})

// What Save stores; leaving with changes to it asks first
const { isDirty, markSaved } = useUnsavedChanges(() => ({
    name: activeCaseName.value,
    description: activeCaseDescription.value,
    params: currentParams.value
}))

const showSaveDialog = ref(false)
const saveName = ref('')
const saveDescription = ref('')
const showEditDialog = ref(false)

function notify(severity: 'success' | 'error', summary: string, detail: string) {
    toast.add({ severity, summary, detail, life: 3000 })
}

function openSaveAsDialog() {
    saveName.value = activeCaseName.value ? activeCaseName.value + ' (copy)' : ''
    saveDescription.value = activeCaseDescription.value
    showSaveDialog.value = true
}

async function handleSaveAs() {
    try {
        const created = await createCase(MORTGAGE_TOOL_TYPE, {
            name: saveName.value,
            description: saveDescription.value,
            expectedAnnualReturn: 0,
            params: currentParams.value
        })
        showSaveDialog.value = false
        notify('success', 'Created', `"${created.name}" saved`)
        // The changes went into the new scenario, which opens next
        markSaved()
        router.push(`/mortgage-simulator/${created.id}`)
    } catch (e) {
        console.error('Failed to save scenario:', e)
        notify('error', 'Error', 'Failed to save the scenario')
    }
}

async function handleSave() {
    try {
        await updateCase(MORTGAGE_TOOL_TYPE, props.caseId, {
            name: activeCaseName.value,
            description: activeCaseDescription.value,
            expectedAnnualReturn: 0,
            params: currentParams.value
        })
        markSaved()
        notify('success', 'Saved', `"${activeCaseName.value}" updated`)
    } catch (e) {
        console.error('Failed to save scenario:', e)
        notify('error', 'Error', 'Failed to save the scenario')
    }
}

async function loadCase() {
    try {
        const cs = await getCase<Partial<MortgageSimulatorParams>>(MORTGAGE_TOOL_TYPE, props.caseId)
        params.value = normalizeMortgageParams(cs.params ?? {})
        activeCaseName.value = cs.name
        activeCaseDescription.value = cs.description ?? ''
        activeCaseAttachmentId.value = cs.attachmentId ?? null
        markSaved()
    } catch (e) {
        console.error('Failed to load scenario:', e)
    }
}

onMounted(loadCase)
// Save As opens the new scenario on this same route, so the page loads again for it
watch(() => props.caseId, loadCase)

watch(selectedAttachmentFile, async (file) => {
    if (!file) return
    try {
        const uploaded = await uploadCaseAttachment(MORTGAGE_TOOL_TYPE, props.caseId, file)
        activeCaseAttachmentId.value = uploaded.id
        notify('success', 'Uploaded', `"${uploaded.originalName}" attached`)
    } catch (e) {
        console.error('Failed to upload attachment:', e)
        notify('error', 'Error', 'Failed to upload attachment')
    }
    selectedAttachmentFile.value = null
})

async function handleAttachmentDelete() {
    try {
        await deleteCaseAttachment(MORTGAGE_TOOL_TYPE, props.caseId)
        activeCaseAttachmentId.value = null
        notify('success', 'Removed', 'Attachment removed')
    } catch (e) {
        console.error('Failed to delete attachment:', e)
    }
}

function viewAttachment() {
    window.open(getCaseAttachmentUrl(MORTGAGE_TOOL_TYPE, props.caseId), '_blank')
}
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
                            @click="router.push('/mortgage-simulator')"
                        />
                        <span class="text-xl font-bold"
                            >Mortgage Simulator : {{ activeCaseName }}</span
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
                                    <div class="field">
                                        <label for="method">Payment method</label>
                                        <Select
                                            v-model="params.method"
                                            label-id="method"
                                            :options="MORTGAGE_METHODS"
                                            option-label="label"
                                            option-value="value"
                                            class="w-full"
                                        />
                                        <small class="hint">{{
                                            METHOD_HINTS[params.method]
                                        }}</small>
                                    </div>
                                    <SliderField
                                        id="loanAmount"
                                        v-model="params.loanAmount"
                                        label="Loan amount"
                                        :slider-max="2_000_000"
                                        :step="5000"
                                    />
                                    <SliderField
                                        id="interestRatePct"
                                        v-model="params.interestRatePct"
                                        label="Yearly interest rate"
                                        suffix=" %"
                                        :decimals="3"
                                        :slider-max="10"
                                        :step="0.05"
                                    />
                                    <SliderField
                                        id="termYears"
                                        v-model="params.termYears"
                                        label="Term in years"
                                        :min="MIN_TERM_YEARS"
                                        :max="MAX_TERM_YEARS"
                                        :decimals="2"
                                        :slider-min="1"
                                        :slider-max="40"
                                        :step="1"
                                    />
                                    <div class="field">
                                        <label for="startDate">Day the loan is paid out</label>
                                        <DatePicker
                                            v-model="startDate"
                                            input-id="startDate"
                                            :date-format="pickerDateFormat"
                                            show-icon
                                            icon-display="input"
                                            class="w-full"
                                        />
                                        <small class="hint"
                                            >The first payment is one month later.</small
                                        >
                                    </div>
                                    <div class="field">
                                        <label for="lifeInsurance">Life insurance</label>
                                        <Select
                                            v-model="params.lifeInsurance"
                                            label-id="lifeInsurance"
                                            :options="LIFE_INSURANCES"
                                            option-label="label"
                                            option-value="value"
                                            class="w-full"
                                        />
                                        <small class="hint"
                                            >Some banks require it to give you the loan.</small
                                        >
                                    </div>
                                    <SliderField
                                        v-if="params.lifeInsurance === 'fixed'"
                                        id="lifeInsuranceMonthly"
                                        v-model="params.lifeInsuranceMonthly"
                                        label="Life insurance per month"
                                        :decimals="2"
                                        :slider-max="500"
                                        :step="5"
                                    />
                                    <SliderField
                                        v-if="params.lifeInsurance === 'percent'"
                                        id="lifeInsurancePct"
                                        v-model="params.lifeInsurancePct"
                                        label="Life insurance per year, of what you still owe"
                                        suffix=" %"
                                        :decimals="3"
                                        :slider-max="2"
                                        :step="0.05"
                                    />
                                </div>
                            </template>
                        </Card>
                    </div>
                    <div class="col-12 md:col-8">
                        <Card>
                            <template #content>
                                <Tabs value="overview">
                                    <TabList>
                                        <Tab value="overview">Overview</Tab>
                                        <Tab value="payments">Payments per month</Tab>
                                    </TabList>
                                    <TabPanels>
                                        <TabPanel value="overview">
                                            <MortgageOverview
                                                :params="currentParams"
                                                :result="result"
                                            />
                                        </TabPanel>
                                        <TabPanel value="payments">
                                            <MortgagePayments
                                                :months="result.months"
                                                :insured="currentParams.lifeInsurance !== 'none'"
                                            />
                                        </TabPanel>
                                    </TabPanels>
                                </Tabs>
                                <p class="estimate-note">
                                    Estimate for planning. It is not an offer of a bank.
                                </p>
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
    gap: 1.25rem;
}

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.hint {
    display: block;
    margin-top: 0.35rem;
    color: var(--text-color-secondary);
}

.estimate-note {
    margin: 1rem 0 0;
    color: var(--text-color-secondary);
    font-size: 0.9rem;
}

:deep(.p-card-content) {
    overflow: visible;
}
</style>
