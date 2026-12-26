<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Dialog from 'primevue/dialog'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import { listCases, createCase, deleteCase, getCaseAttachmentUrl } from '@/lib/api/ToolsData'
import type { CaseStudy, PensionSimulatorParams } from '@/lib/api/ToolsData'
import {
    PENSION_TOOL_TYPE,
    computePensionPlan,
    defaultPensionParams,
    normalizePensionParams
} from '@/lib/simulators/pension'
import DeleteDialog from '@/components/common/ConfirmDialog.vue'

const router = useRouter()
const leftSidebarCollapsed = ref(true)

const cases = ref<CaseStudy[]>([])
const loading = ref(false)

// Same format as the editor page, so both show an amount alike
function formatCurrency(value: number): string {
    const n = Number(value)
    if (Number.isNaN(n)) return '0'
    return new Intl.NumberFormat('en-US', {
        style: 'decimal',
        minimumFractionDigits: 0,
        maximumFractionDigits: 0
    }).format(n)
}

function storedParams(cs: CaseStudy): PensionSimulatorParams {
    return normalizePensionParams(cs.params as unknown as Partial<PensionSimulatorParams>)
}

// The monthly amount from 65, computed from the case's inputs so it can't go stale. A dash when
// the plan can't be kept up.
function formatFromPension(cs: CaseStudy): string {
    const plan = computePensionPlan(storedParams(cs))
    return plan.feasible ? formatCurrency(plan.fromPensionMonthly) : '—'
}

async function loadAll() {
    loading.value = true
    try {
        cases.value = await listCases(PENSION_TOOL_TYPE)
    } catch (e) {
        console.error('Failed to load pension scenarios:', e)
    } finally {
        loading.value = false
    }
}

loadAll()

// --- Add Dialog ---
const showAddDialog = ref(false)
const newName = ref('')
const newDescription = ref('')

function openAddDialog() {
    newName.value = ''
    newDescription.value = ''
    showAddDialog.value = true
}

async function handleCreate() {
    if (!newName.value) return
    try {
        const cs = await createCase(PENSION_TOOL_TYPE, {
            name: newName.value,
            description: newDescription.value,
            expectedAnnualReturn: 0,
            params: defaultPensionParams() as unknown as Record<string, unknown>
        })
        showAddDialog.value = false
        router.push(`/pension-simulator/${cs.id}`)
    } catch (e) {
        console.error('Failed to create scenario:', e)
    }
}

// --- Delete ---
const deleteDialogVisible = ref(false)
const entryToDelete = ref<CaseStudy | null>(null)

function openDeleteDialog(cs: CaseStudy) {
    entryToDelete.value = cs
    deleteDialogVisible.value = true
}

async function handleConfirmDelete() {
    if (!entryToDelete.value) return
    try {
        await deleteCase(PENSION_TOOL_TYPE, entryToDelete.value.id)
        deleteDialogVisible.value = false
        entryToDelete.value = null
        await loadAll()
    } catch (e) {
        console.error('Failed to delete scenario:', e)
    }
}

// --- Duplicate ---
const showDuplicateDialog = ref(false)
const duplicateSource = ref<CaseStudy | null>(null)
const duplicateName = ref('')
const duplicateDescription = ref('')

function handleDuplicate(cs: CaseStudy) {
    duplicateSource.value = cs
    const baseName = cs.name.replace(/\s*\(copy(?:\s+\d+)?\)$/, '')
    const existingNames = new Set(cases.value.map((c) => c.name))

    let copyName = `${baseName} (copy)`
    if (existingNames.has(copyName)) {
        let i = 2
        while (existingNames.has(`${baseName} (copy ${i})`)) i++
        copyName = `${baseName} (copy ${i})`
    }

    duplicateName.value = copyName
    duplicateDescription.value = cs.description
    showDuplicateDialog.value = true
}

async function handleConfirmDuplicate() {
    if (!duplicateSource.value || !duplicateName.value) return
    const cs = duplicateSource.value
    try {
        await createCase(PENSION_TOOL_TYPE, {
            name: duplicateName.value,
            description: duplicateDescription.value,
            expectedAnnualReturn: cs.expectedAnnualReturn,
            params: cs.params
        })
        showDuplicateDialog.value = false
        duplicateSource.value = null
        await loadAll()
    } catch (e) {
        console.error('Failed to duplicate scenario:', e)
    }
}

// --- Open ---
function handleEdit(cs: CaseStudy) {
    router.push(`/pension-simulator/${cs.id}`)
}

function openAttachment(cs: CaseStudy) {
    window.open(getCaseAttachmentUrl(cs.toolType, cs.id), '_blank')
}
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <Card>
                    <template #title>
                        <div class="flex align-items-center justify-content-between">
                            <div>
                                <div>Pension Simulator</div>
                                <div class="subtitle text-color-secondary">
                                    Estimates in today's CHF. No taxes.
                                </div>
                            </div>
                            <Button
                                label="New scenario"
                                icon="ti ti-plus"
                                size="small"
                                @click="openAddDialog"
                            />
                        </div>
                    </template>
                    <template #content>
                        <DataTable
                            v-if="cases.length > 0"
                            :value="cases"
                            :loading="loading"
                            size="small"
                            row-hover
                            class="clickable-rows"
                            @row-click="handleEdit($event.data)"
                        >
                            <Column field="name" header="Name" />
                            <Column field="description" header="Description" />
                            <Column header="From 65 (per month)">
                                <template #body="{ data }">
                                    {{ formatFromPension(data) }}
                                </template>
                            </Column>
                            <Column header="Attachment" style="width: 6rem">
                                <template #body="{ data }">
                                    <i
                                        v-if="data.attachmentId"
                                        v-tooltip.bottom="'View Attachment'"
                                        class="ti ti-paperclip attachment-icon"
                                        @click.stop="openAttachment(data)"
                                    />
                                </template>
                            </Column>
                            <Column header="Actions" style="width: 120px">
                                <template #body="{ data }">
                                    <div class="flex gap-2 justify-content-start">
                                        <Button
                                            v-tooltip.bottom="'Open'"
                                            icon="ti ti-pencil"
                                            text
                                            rounded
                                            class="p-1"
                                            @click.stop="handleEdit(data)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Duplicate'"
                                            icon="ti ti-copy"
                                            text
                                            rounded
                                            class="p-1"
                                            @click.stop="handleDuplicate(data)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Delete'"
                                            icon="ti ti-trash"
                                            text
                                            rounded
                                            severity="danger"
                                            class="p-1"
                                            @click.stop="openDeleteDialog(data)"
                                        />
                                    </div>
                                </template>
                            </Column>
                        </DataTable>
                        <p v-else class="text-color-secondary m-0">No scenarios yet.</p>
                    </template>
                </Card>

                <DeleteDialog
                    v-model:visible="deleteDialogVisible"
                    :name="entryToDelete?.name"
                    message="Are you sure you want to delete this scenario?"
                    @confirm="handleConfirmDelete"
                />

                <Dialog
                    v-model:visible="showAddDialog"
                    header="New Scenario"
                    :modal="true"
                    :style="{ width: '30rem' }"
                >
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="pensionName">Name</label>
                            <InputText id="pensionName" v-model="newName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="pensionDesc">Description</label>
                            <InputText id="pensionDesc" v-model="newDescription" class="w-full" />
                        </div>
                    </div>
                    <template #footer>
                        <Button label="Create" :disabled="!newName" @click="handleCreate" />
                        <Button label="Cancel" text @click="showAddDialog = false" />
                    </template>
                </Dialog>

                <Dialog
                    v-model:visible="showDuplicateDialog"
                    header="Duplicate Scenario"
                    :modal="true"
                    :style="{ width: '30rem' }"
                >
                    <div class="flex flex-column gap-3">
                        <div class="field">
                            <label for="pensionDupName">Name</label>
                            <InputText id="pensionDupName" v-model="duplicateName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="pensionDupDesc">Description</label>
                            <InputText
                                id="pensionDupDesc"
                                v-model="duplicateDescription"
                                class="w-full"
                            />
                        </div>
                    </div>
                    <template #footer>
                        <Button
                            label="Duplicate"
                            :disabled="!duplicateName"
                            @click="handleConfirmDuplicate"
                        />
                        <Button label="Cancel" text @click="showDuplicateDialog = false" />
                    </template>
                </Dialog>
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.subtitle {
    font-size: 0.85rem;
    font-weight: normal;
}

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.clickable-rows :deep(tbody tr) {
    cursor: pointer;
}

.attachment-icon {
    font-size: 0.85rem;
    cursor: pointer;
    opacity: 0.6;
    font-weight: bold;
}
.attachment-icon:hover {
    opacity: 1;
}
</style>
