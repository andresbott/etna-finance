<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import Card from 'primevue/card'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Dialog from 'primevue/dialog'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import { listCases, createCase, deleteCase, getCaseAttachmentUrl } from '@/lib/api/ToolsData'
import type { CaseStudy, MortgageSimulatorParams } from '@/lib/api/ToolsData'
import {
    MORTGAGE_TOOL_TYPE,
    computeMortgage,
    defaultMortgageParams,
    methodLabel,
    normalizeMortgageParams
} from '@/lib/simulators/mortgage'
import DeleteDialog from '@/components/common/ConfirmDialog.vue'
import { formatAmount } from './format'

type MortgageCase = CaseStudy<Partial<MortgageSimulatorParams>>

const router = useRouter()
const leftSidebarCollapsed = ref(true)

const cases = ref<MortgageCase[]>([])
const loading = ref(false)

// Computed from the inputs of each scenario, so the amounts can't go stale
const rows = computed(() =>
    cases.value.map((cs) => {
        const params = normalizeMortgageParams(cs.params)
        const { firstTotal, lastTotal, totalInterest } = computeMortgage(params)
        const first = formatAmount(firstTotal, 2)
        return {
            source: cs,
            name: cs.name,
            description: cs.description,
            method: methodLabel(params.method),
            loan: formatAmount(params.loanAmount),
            payment:
                params.method === 'linear' ? `${first} → ${formatAmount(lastTotal, 2)}` : first,
            interest: formatAmount(totalInterest)
        }
    })
)

async function loadAll() {
    loading.value = true
    try {
        cases.value = await listCases<Partial<MortgageSimulatorParams>>(MORTGAGE_TOOL_TYPE)
    } catch (e) {
        console.error('Failed to load mortgage scenarios:', e)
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
        const cs = await createCase(MORTGAGE_TOOL_TYPE, {
            name: newName.value,
            description: newDescription.value,
            expectedAnnualReturn: 0,
            params: defaultMortgageParams()
        })
        showAddDialog.value = false
        router.push(`/mortgage-simulator/${cs.id}`)
    } catch (e) {
        console.error('Failed to create scenario:', e)
    }
}

// --- Delete ---
const deleteDialogVisible = ref(false)
const entryToDelete = ref<MortgageCase | null>(null)

function openDeleteDialog(cs: MortgageCase) {
    entryToDelete.value = cs
    deleteDialogVisible.value = true
}

async function handleConfirmDelete() {
    if (!entryToDelete.value) return
    try {
        await deleteCase(MORTGAGE_TOOL_TYPE, entryToDelete.value.id)
        deleteDialogVisible.value = false
        entryToDelete.value = null
        await loadAll()
    } catch (e) {
        console.error('Failed to delete scenario:', e)
    }
}

// --- Duplicate ---
const showDuplicateDialog = ref(false)
const duplicateSource = ref<MortgageCase | null>(null)
const duplicateName = ref('')
const duplicateDescription = ref('')

function handleDuplicate(cs: MortgageCase) {
    duplicateSource.value = cs
    const baseName = cs.name.replace(/\s*\(copy(?:\s+\d+)?\)$/, '')
    const existingNames = new Set(cases.value.map((c) => c.name))

    let copyName = `${baseName} (copy)`
    for (let i = 2; existingNames.has(copyName); i++) copyName = `${baseName} (copy ${i})`

    duplicateName.value = copyName
    duplicateDescription.value = cs.description
    showDuplicateDialog.value = true
}

async function handleConfirmDuplicate() {
    if (!duplicateSource.value || !duplicateName.value) return
    const cs = duplicateSource.value
    try {
        await createCase(MORTGAGE_TOOL_TYPE, {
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
function handleEdit(cs: MortgageCase) {
    router.push(`/mortgage-simulator/${cs.id}`)
}

function openAttachment(cs: MortgageCase) {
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
                                <div>Mortgage Simulator</div>
                                <div class="subtitle text-color-secondary">
                                    Monthly payments of a mortgage or a private loan.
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
                            v-if="rows.length > 0"
                            :value="rows"
                            :loading="loading"
                            size="small"
                            row-hover
                            class="clickable-rows"
                            @row-click="handleEdit($event.data.source)"
                        >
                            <Column field="name" header="Name" />
                            <Column field="description" header="Description" />
                            <Column field="method" header="Method" />
                            <Column field="loan" header="Loan" />
                            <Column field="payment" header="Monthly payment" />
                            <Column field="interest" header="Total interest" />
                            <Column header="Attachment" style="width: 6rem">
                                <template #body="{ data }">
                                    <i
                                        v-if="data.source.attachmentId"
                                        v-tooltip.bottom="'View Attachment'"
                                        class="ti ti-paperclip attachment-icon"
                                        @click.stop="openAttachment(data.source)"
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
                                            @click.stop="handleEdit(data.source)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Duplicate'"
                                            icon="ti ti-copy"
                                            text
                                            rounded
                                            class="p-1"
                                            @click.stop="handleDuplicate(data.source)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Delete'"
                                            icon="ti ti-trash"
                                            text
                                            rounded
                                            severity="danger"
                                            class="p-1"
                                            @click.stop="openDeleteDialog(data.source)"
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
                            <label for="mortgageName">Name</label>
                            <InputText id="mortgageName" v-model="newName" class="w-full" />
                        </div>
                        <div class="field">
                            <label for="mortgageDesc">Description</label>
                            <InputText id="mortgageDesc" v-model="newDescription" class="w-full" />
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
                            <label for="mortgageDupName">Name</label>
                            <InputText
                                id="mortgageDupName"
                                v-model="duplicateName"
                                class="w-full"
                            />
                        </div>
                        <div class="field">
                            <label for="mortgageDupDesc">Description</label>
                            <InputText
                                id="mortgageDupDesc"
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
