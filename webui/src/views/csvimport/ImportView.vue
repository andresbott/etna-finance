<script setup>
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useQueryClient } from '@tanstack/vue-query'
import { useToast } from 'primevue/usetoast'

import Button from 'primevue/button'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Card from 'primevue/card'
import Message from 'primevue/message'
import Checkbox from 'primevue/checkbox'
import FileInput from '@/components/common/FileInput.vue'

import { parseCSV, submitImport } from '@/lib/api/CsvImport'
import { useAccounts } from '@/composables/useAccounts'
import { useCategoryUtils } from '@/utils/categoryUtils'
import { useDateFormat } from '@/composables/useDateFormat'
import { invalidateAndRefetch } from '@/composables/queryUtils'
import { getEntryTypeIcon } from '@/utils/entryDisplay'
import { getApiErrorMessage } from '@/utils/apiError'

/* --- Route & Navigation --- */
const route = useRoute()
const router = useRouter()
const toast = useToast()
const queryClient = useQueryClient()
const accountId = computed(() => route.params.accountId)

/* --- Accounts --- */
const { accounts } = useAccounts()

const account = computed(() => {
    if (!accountId.value || !accounts?.value) return null
    for (const provider of accounts.value) {
        if (provider.accounts) {
            for (const acct of provider.accounts) {
                if (String(acct.id) === String(accountId.value)) {
                    return acct
                }
            }
        }
    }
    return null
})

const accountName = computed(() => account.value?.name ?? 'Loading...')
const accountCurrency = computed(() => account.value?.currency ?? '')
const accountTitle = computed(() => {
    if (accountCurrency.value) {
        return `${accountName.value} (${accountCurrency.value})`
    }
    return accountName.value
})

/* --- Utils --- */
const { getCategoryPath } = useCategoryUtils()
const { formatDate } = useDateFormat()
const formatAmount = (n) =>
    n != null && !Number.isNaN(n)
        ? n.toLocaleString('es-ES', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
        : '0.00'

/* --- Upload State --- */
const selectedFile = ref(null)
const isParsing = ref(false)
const parseError = ref('')

/* --- Preview State --- */
const parsedRows = ref(null) // null = upload state, array = preview state
const checkedRows = ref({}) // rowNumber -> boolean

const isPreview = computed(() => parsedRows.value !== null)

/* --- Row status: each row has one, for its badge, the summary and its first tick --- */
const rowStatus = (row) => {
    if (row.error) return 'error'
    if (row.isDuplicate) return 'duplicate'
    if (row.categoryConflict) return 'conflict'
    return 'new'
}

/* --- Show the preview with only the new rows ticked --- */
const showPreview = (rows) => {
    parsedRows.value = rows
    checkedRows.value = Object.fromEntries(
        rows.map((row) => [row.rowNumber, rowStatus(row) === 'new'])
    )
}

/* --- Summary --- */
const summary = computed(() => {
    const counts = { new: 0, duplicate: 0, conflict: 0, error: 0 }
    for (const row of parsedRows.value ?? []) counts[rowStatus(row)]++
    return counts
})

/* --- Transformed entries for the table --- */
const tableEntries = computed(() => {
    if (!parsedRows.value) return []
    return parsedRows.value.map((row) => ({
        id: `import-${row.rowNumber}`,
        rowNumber: row.rowNumber,
        type: row.type,
        description: row.description,
        date: row.date,
        Amount: Math.abs(row.amount),
        accountId: accountId.value,
        categoryId: row.categoryId || null,
        isImportRow: true,
        isDuplicate: row.isDuplicate,
        importError: row.error,
        status: rowStatus(row),
        categoryConflict: row.categoryConflict
    }))
})

/* --- Row class helper --- */
const getRowClass = (data) => ({
    'expense-row': data.type === 'expense',
    'income-row': data.type === 'income',
    'duplicate-row': data.isDuplicate,
    'error-row': !!data.importError
})

/* --- File handling --- */

/* --- Parse --- */
const handleParse = async () => {
    if (!selectedFile.value) return
    isParsing.value = true
    parseError.value = ''
    try {
        const result = await parseCSV(Number(accountId.value), selectedFile.value)
        showPreview(result.rows)
    } catch (err) {
        parseError.value = getApiErrorMessage(err)
    } finally {
        isParsing.value = false
    }
}

/* --- Import --- */
const isSubmitting = ref(false)

// New entries change the balances and the tax previews too
const invalidateEntries = () => {
    const keys = [
        ['entries'],
        ['entries-count'],
        ['account-balances'],
        ['balanceReport'],
        ['tax-preview'],
        ['tax-entry-preview']
    ]
    for (const key of keys) invalidateAndRefetch(queryClient, key)
}

const handleImport = async () => {
    if (!parsedRows.value) return
    const selectedRows = parsedRows.value.filter(
        (row) => checkedRows.value[row.rowNumber] && !row.error
    )
    if (selectedRows.length === 0) {
        toast.add({
            severity: 'warn',
            summary: 'No rows selected',
            detail: 'Select at least one row to import.',
            life: 3000
        })
        return
    }
    isSubmitting.value = true
    try {
        const result = await submitImport(Number(accountId.value), selectedRows)
        toast.add({
            severity: 'success',
            summary: 'Import complete',
            detail: `${result.created} transactions imported successfully.`,
            life: 4000
        })
        router.push(`/entries/${accountId.value}`)
    } catch (err) {
        toast.add({
            severity: 'error',
            summary: 'Import failed',
            detail: getApiErrorMessage(err),
            life: 5000
        })
    } finally {
        // After an error too: when the answer is lost, the server can still have saved the rows
        invalidateEntries()
        isSubmitting.value = false
    }
}

/* --- Load parsed rows from router state if available --- */
onMounted(() => {
    const state = history.state
    if (state?.parsedRows) {
        try {
            showPreview(JSON.parse(state.parsedRows))
        } catch {
            // Ignore invalid state
        }
    }
})

/* --- Cancel --- */
const handleCancel = () => {
    if (isPreview.value) {
        // Go back to upload state
        parsedRows.value = null
        checkedRows.value = {}
        selectedFile.value = null
        parseError.value = ''
    } else {
        router.push(`/entries/${accountId.value}`)
    }
}

const handleBack = () => {
    router.push(`/entries/${accountId.value}`)
}

/* --- Checked rows count --- */
const checkedCount = computed(() => {
    if (!parsedRows.value) return 0
    return parsedRows.value.filter((r) => checkedRows.value[r.rowNumber] && !r.error).length
})
</script>

<template>
    <div class="main-app-content">
        <div class="import-content">
            <!-- Header -->
            <div class="toolbar">
                <div class="toolbar-left">
                    <Button
                        v-tooltip.bottom="'Back to entries'"
                        icon="ti ti-arrow-left"
                        text
                        rounded
                        class="mr-2"
                        @click="handleBack"
                    />
                    <h2 class="account-title">Import CSV — {{ accountTitle }}</h2>
                </div>
            </div>

            <!-- Upload State -->
            <div v-if="!isPreview" class="upload-section">
                <Card>
                    <template #title>Upload CSV File</template>
                    <template #content>
                        <div class="upload-form">
                            <FileInput
                                v-model="selectedFile"
                                accept=".csv"
                                label="Choose CSV file"
                            />

                            <div class="upload-actions">
                                <Button
                                    label="Parse"
                                    icon="ti ti-upload"
                                    :loading="isParsing"
                                    :disabled="!selectedFile"
                                    @click="handleParse"
                                />
                                <Button label="Cancel" severity="secondary" @click="handleBack" />
                            </div>

                            <Message
                                v-if="parseError"
                                severity="error"
                                :closable="false"
                                class="mt-3"
                            >
                                {{ parseError }}
                            </Message>
                        </div>
                    </template>
                </Card>
            </div>

            <!-- Preview State -->
            <div v-else class="preview-section">
                <!-- Summary Bar -->
                <div class="summary-bar">
                    <span class="summary-item summary-new">
                        <i class="ti ti-circle-check"></i> {{ summary.new }} new
                    </span>
                    <span class="summary-item summary-duplicate">
                        <i class="ti ti-copy"></i> {{ summary.duplicate }} duplicates
                    </span>
                    <span v-if="summary.conflict > 0" class="summary-item summary-conflict">
                        <i class="ti ti-alert-triangle"></i> {{ summary.conflict }}
                        {{ summary.conflict === 1 ? 'conflict' : 'conflicts' }}
                    </span>
                    <span class="summary-item summary-error">
                        <i class="ti ti-alert-triangle"></i> {{ summary.error }} errors
                    </span>
                </div>

                <!-- Preview Table -->
                <Card>
                    <template #content>
                        <DataTable
                            class="datatable-compact"
                            :value="tableEntries"
                            striped-rows
                            style="width: 100%"
                            :row-class="getRowClass"
                        >
                            <!-- Checkbox column -->
                            <Column header="" style="width: 2.5rem">
                                <template #body="{ data }">
                                    <Checkbox
                                        v-if="!data.importError"
                                        v-model="checkedRows[data.rowNumber]"
                                        :binary="true"
                                    />
                                    <i
                                        v-else
                                        v-tooltip.bottom="data.importError"
                                        class="ti ti-alert-triangle"
                                        style="color: var(--c-red-500)"
                                    />
                                </template>
                            </Column>

                            <!-- Type icon -->
                            <Column header="" style="width: 2rem">
                                <template #body="{ data }">
                                    <i
                                        :class="getEntryTypeIcon(data.type)"
                                        style="font-size: 0.8rem"
                                    />
                                </template>
                            </Column>

                            <!-- Description -->
                            <Column
                                field="description"
                                header="Description"
                                body-class="description-cell"
                            >
                                <template #body="{ data }">
                                    <span
                                        v-tooltip.bottom="
                                            data.categoryId
                                                ? `Category: ${getCategoryPath(data.categoryId, data.type)}`
                                                : ''
                                        "
                                    >
                                        {{ data.description }}
                                    </span>
                                    <div v-if="data.categoryConflict" class="conflict-text">
                                        {{ data.categoryConflict }}
                                    </div>
                                </template>
                            </Column>

                            <!-- Date -->
                            <Column field="date" header="Date" style="width: 7rem">
                                <template #body="{ data }">
                                    {{ formatDate(data.date) }}
                                </template>
                            </Column>

                            <!-- Amount -->
                            <Column
                                field="Amount"
                                header="Amount"
                                body-style="text-align: right"
                                style="width: 6rem"
                            >
                                <template #body="{ data }">
                                    <div
                                        class="amount"
                                        :class="data.type === 'expense' ? 'expense' : 'income'"
                                    >
                                        <template v-if="data.type === 'expense'">-</template>
                                        <template v-else>+</template>
                                        {{ formatAmount(data.Amount) }}
                                    </div>
                                </template>
                            </Column>

                            <!-- Category -->
                            <Column header="Category" style="width: 8rem">
                                <template #body="{ data }">
                                    {{
                                        data.categoryId
                                            ? getCategoryPath(data.categoryId, data.type)
                                            : '—'
                                    }}
                                </template>
                            </Column>

                            <!-- Status -->
                            <Column header="Status" style="width: 5rem">
                                <template #body="{ data }">
                                    <span
                                        v-if="data.status === 'error'"
                                        v-tooltip.bottom="data.importError"
                                        class="status-badge status-error"
                                    >
                                        Error
                                    </span>
                                    <span
                                        v-else-if="data.status === 'duplicate'"
                                        class="status-badge status-duplicate"
                                    >
                                        Duplicate
                                    </span>
                                    <span
                                        v-else-if="data.status === 'conflict'"
                                        class="status-badge status-conflict"
                                    >
                                        Conflict
                                    </span>
                                    <span v-else class="status-badge status-new"> New </span>
                                </template>
                            </Column>
                        </DataTable>
                    </template>
                </Card>

                <!-- Action buttons -->
                <div class="preview-actions">
                    <Button
                        :label="`Import Selected (${checkedCount})`"
                        icon="ti ti-check"
                        :loading="isSubmitting"
                        :disabled="checkedCount === 0"
                        @click="handleImport"
                    />
                    <Button
                        label="Cancel"
                        severity="secondary"
                        icon="ti ti-x"
                        @click="handleCancel"
                    />
                </div>
            </div>
        </div>
    </div>
</template>

<style scoped>
.main-app-content {
    display: flex;
    flex-direction: column;
    height: 100%;
}

.import-content {
    display: flex;
    flex-direction: column;
    flex: 1;
    overflow: auto;
}

.toolbar {
    display: flex;
    align-items: center;
    padding: 1rem;
    background-color: var(--surface-ground);
    border-bottom: 1px solid var(--surface-border);
}

.toolbar-left {
    display: flex;
    align-items: center;
}

.account-title {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
    color: var(--c-primary-700);
}

.upload-section {
    padding: 2rem;
    max-width: 600px;
}

.upload-form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
}

.upload-actions {
    display: flex;
    gap: 0.75rem;
}

.preview-section {
    padding: 1rem;
    display: flex;
    flex-direction: column;
    gap: 1rem;
}

.summary-bar {
    display: flex;
    gap: 1.5rem;
    padding: 0.75rem 1rem;
    background-color: var(--surface-card);
    border: 1px solid var(--surface-border);
    border-radius: var(--border-radius);
    font-weight: 600;
}

.summary-item {
    display: flex;
    align-items: center;
    gap: 0.4rem;
}

.summary-new {
    color: var(--c-green-600);
}

.summary-duplicate {
    color: var(--c-yellow-700);
}

.summary-error {
    color: var(--c-red-600);
}

.summary-conflict,
.conflict-text {
    color: var(--c-red-500);
}

.conflict-text {
    font-size: 0.875rem;
    white-space: normal;
}

.preview-actions {
    display: flex;
    gap: 0.75rem;
    padding-top: 0.5rem;
}

/* Amount styling (matches AccountEntriesTable) */
.amount.expense {
    color: var(--c-red-500);
}

.amount.income {
    color: var(--c-green-500);
}

/* Status badges */
.status-badge {
    display: inline-block;
    padding: 0.2rem 0.5rem;
    border-radius: 4px;
    font-size: 0.8rem;
    font-weight: 600;
}

.status-new {
    background-color: var(--c-green-100);
    color: var(--c-green-700);
}

.status-duplicate {
    background-color: var(--c-yellow-100);
    color: var(--c-yellow-700);
}

.status-conflict {
    background-color: var(--c-red-100);
    color: var(--c-red-700);
}

.status-error {
    background-color: var(--c-red-100);
    color: var(--c-red-700);
}

:deep(.datatable-compact .p-datatable-tbody > tr > td) {
    padding-top: 0.75rem;
    padding-bottom: 0.75rem;
}

:deep(.description-cell) {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: 1px;
}

/* Row styling for duplicates and errors */
:deep(.duplicate-row) {
    opacity: 0.6;
}

:deep(.error-row) {
    background-color: color-mix(in srgb, var(--c-red-500) 10%, transparent) !important;
}
</style>
