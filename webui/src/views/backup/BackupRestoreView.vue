<script setup>
import { ref, watch } from 'vue'
import Card from 'primevue/card'
import Button from 'primevue/button'
import Message from 'primevue/message'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Dialog from 'primevue/dialog'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import FileInput from '@/components/common/FileInput.vue'
import { useBackups } from '@/composables/useBackups'
import { useBackupTask } from '@/composables/useBackupTask'
import { useDateFormat } from '@/composables/useDateFormat'
import { getApiErrorMessage } from '@/utils/apiError'

const { formatDateTime } = useDateFormat()

const successMessage = ref('')
const errorMessage = ref('')
const deleteDialogVisible = ref(false)
const backupToDelete = ref(null)
const restoreDialogVisible = ref(false)
const backupToRestore = ref(null)
const uploadRestoreDialogVisible = ref(false)
const selectedFile = ref(null)

// Use the composable
const {
    backupFiles,
    isLoading,
    deleteBackup,
    downloadBackup,
    restoreBackup,
    restoreBackupFromExisting,
    isDeleting,
    isDownloading,
    isRestoring
} = useBackups()

const { runBackup, isBackupRunning, isTriggering, lastBackupStatus } = useBackupTask()

const handleBackup = async () => {
    successMessage.value = ''
    errorMessage.value = ''

    try {
        // Resolves when the task is accepted (202); completion is handled by the watcher below.
        await runBackup()
    } catch (error) {
        errorMessage.value = 'Failed to start backup: ' + error.message
    }
}

// The backup runs in the background; surface the outcome when it finishes.
watch(lastBackupStatus, (status) => {
    if (status === 'complete') {
        successMessage.value = 'Backup created successfully!'
    } else if (status === 'failed' || status === 'panicked') {
        errorMessage.value = 'Backup failed or is incomplete. Check the Tasks page for details.'
    }
})

// The server starts its answer with the same words, and the message shows them once.
const restoreErrorMessage = (error) =>
    'Failed to restore backup: ' +
    getApiErrorMessage(error).replace(/^failed to restore backup: /i, '')

const openUploadRestoreDialog = () => {
    selectedFile.value = null
    uploadRestoreDialogVisible.value = true
}

const handleUploadRestore = async () => {
    successMessage.value = ''
    errorMessage.value = ''

    try {
        await restoreBackup(selectedFile.value)
        successMessage.value = 'Data restored successfully from uploaded backup!'
    } catch (error) {
        errorMessage.value = restoreErrorMessage(error)
    } finally {
        uploadRestoreDialogVisible.value = false // after an error too, or it covers the message
        selectedFile.value = null
    }
}

const openDeleteDialog = (backup) => {
    backupToDelete.value = backup
    deleteDialogVisible.value = true
}

const handleDeleteBackup = async () => {
    try {
        await deleteBackup(backupToDelete.value.id)
        deleteDialogVisible.value = false
        successMessage.value = `Backup "${backupToDelete.value.filename}" deleted successfully!`
    } catch (error) {
        errorMessage.value = 'Failed to delete backup: ' + error.message
    }
}

const handleDownloadBackup = async (backup) => {
    successMessage.value = ''
    errorMessage.value = ''

    try {
        await downloadBackup({ id: backup.id, filename: backup.filename })
        successMessage.value = `Backup "${backup.filename}" downloaded successfully!`
    } catch (error) {
        errorMessage.value = 'Failed to download backup: ' + error.message
    }
}

const openRestoreDialog = (backup) => {
    backupToRestore.value = backup
    restoreDialogVisible.value = true
}

const handleRestoreBackup = async () => {
    successMessage.value = ''
    errorMessage.value = ''

    try {
        await restoreBackupFromExisting(backupToRestore.value.id)
        successMessage.value = `Data restored successfully from "${backupToRestore.value.filename}"!`
    } catch (error) {
        errorMessage.value = restoreErrorMessage(error)
    } finally {
        restoreDialogVisible.value = false // after an error too, or it covers the message
    }
}

const formatFileSize = (bytes) => {
    if (bytes === 0) return '0 Bytes'

    const k = 1024
    const sizes = ['Bytes', 'KB', 'MB', 'GB', 'TB']
    const i = Math.floor(Math.log(bytes) / Math.log(k))

    return Math.round((bytes / Math.pow(k, i)) * 100) / 100 + ' ' + sizes[i]
}
</script>

<template>
    <div>
        <div class="mb-4">
            <h1 class="text-2xl font-bold mb-2 text-color">Backup & Restore</h1>
            <p class="text-color-secondary m-0 mb-3 text-base">
                Create and manage backups of your application data
            </p>
            <div class="flex justify-content-end gap-2">
                <Button
                    label="Create Backup"
                    icon="ti ti-download"
                    :loading="isTriggering || isBackupRunning"
                    :disabled="isRestoring || isTriggering || isBackupRunning"
                    @click="handleBackup"
                />
                <Button
                    label="Upload & Restore"
                    icon="ti ti-upload"
                    severity="secondary"
                    :disabled="isTriggering || isBackupRunning || isRestoring"
                    @click="openUploadRestoreDialog"
                />
            </div>
        </div>

        <Message
            v-if="successMessage"
            severity="success"
            :closable="true"
            class="mb-3"
            @close="successMessage = ''"
        >
            {{ successMessage }}
        </Message>

        <Message
            v-if="errorMessage"
            severity="error"
            :closable="true"
            class="mb-3"
            @close="errorMessage = ''"
        >
            {{ errorMessage }}
        </Message>

        <Card>
            <template #content>
                <!-- Backup Files Table -->
                <div>
                    <DataTable
                        :value="backupFiles"
                        :loading="isLoading"
                        striped-rows
                        sort-field="modified"
                        :sort-order="-1"
                        :paginator="backupFiles && backupFiles.length > 10"
                        :rows="10"
                        responsive-layout="scroll"
                    >
                        <template #empty>
                            <div class="empty-state">
                                <i class="ti ti-inbox"></i>
                                <p>No backup files found</p>
                            </div>
                        </template>

                        <Column field="filename" header="Filename" :sortable="true">
                            <template #body="{ data }">
                                <span class="filename">{{ data.filename }}</span>
                            </template>
                        </Column>

                        <Column
                            field="modified"
                            header="Date"
                            :sortable="true"
                            header-style="width: 180px"
                        >
                            <template #body="{ data }">
                                {{ formatDateTime(data.modified) }}
                            </template>
                        </Column>

                        <Column
                            field="size"
                            header="Size"
                            :sortable="true"
                            header-style="width: 120px"
                        >
                            <template #body="{ data }">
                                {{ formatFileSize(data.size) }}
                            </template>
                        </Column>

                        <Column
                            header="Actions"
                            :exportable="false"
                            header-style="width: 200px; text-align: center"
                            body-style="text-align: center"
                        >
                            <template #body="{ data }">
                                <Button
                                    v-tooltip.top="'Download backup'"
                                    icon="ti ti-download"
                                    severity="info"
                                    text
                                    rounded
                                    :loading="isDownloading"
                                    class="mr-2"
                                    @click="handleDownloadBackup(data)"
                                />
                                <Button
                                    v-tooltip.top="'Restore backup'"
                                    icon="ti ti-rotate"
                                    severity="success"
                                    text
                                    rounded
                                    :loading="isRestoring"
                                    class="mr-2"
                                    @click="openRestoreDialog(data)"
                                />
                                <Button
                                    v-tooltip.top="'Delete backup'"
                                    icon="ti ti-trash"
                                    severity="danger"
                                    text
                                    rounded
                                    :loading="isDeleting"
                                    @click="openDeleteDialog(data)"
                                />
                            </template>
                        </Column>
                    </DataTable>
                </div>
            </template>
        </Card>
    </div>

    <!-- Delete Confirmation Dialog -->
    <ConfirmDialog
        v-model:visible="deleteDialogVisible"
        :name="backupToDelete?.filename"
        title="Delete Backup"
        message="Are you sure you want to delete this backup file?"
        @confirm="handleDeleteBackup"
    />

    <!-- Restore from existing backup Confirmation Dialog -->
    <ConfirmDialog
        v-model:visible="restoreDialogVisible"
        :name="backupToRestore?.filename"
        title="Restore Backup"
        message="Are you sure you want to restore this backup? This will replace all current data."
        @confirm="handleRestoreBackup"
    />

    <!-- Upload & Restore Dialog -->
    <Dialog
        v-model:visible="uploadRestoreDialogVisible"
        modal
        :closable="true"
        :draggable="false"
        header="Restore from file"
        class="entry-dialog"
    >
        <Message
            severity="warn"
            :closable="false"
            class="mb-3"
            :pt="{ transition: { name: 'none' } }"
        >
            <strong>Warning:</strong> Restoring a backup will permanently wipe all current data and
            replace it with the contents of the uploaded file. This action cannot be undone.
        </Message>

        <div class="mb-4">
            <label class="block mb-2">Select a backup file:</label>
            <FileInput v-model="selectedFile" accept=".json,.zip" label="Choose backup file" />
        </div>

        <div class="flex justify-content-end gap-3">
            <Button
                type="button"
                label="Restore"
                icon="pi pi-upload"
                severity="danger"
                :loading="isRestoring"
                :disabled="!selectedFile"
                @click="handleUploadRestore"
            />
            <Button
                type="button"
                label="Cancel"
                icon="pi pi-times"
                severity="secondary"
                :disabled="isRestoring"
                @click="uploadRestoreDialogVisible = false"
            />
        </div>
    </Dialog>
</template>

<style scoped lang="scss">
.empty-state {
    text-align: center;
    padding: 2rem;
    color: var(--text-color-secondary);

    i {
        font-size: 3rem;
        margin-bottom: 1rem;
        opacity: 0.5;
    }

    p {
        margin: 0;
        font-size: 1.1rem;
    }
}

.filename {
    font-family: monospace;
    font-size: 0.9rem;
}

:deep(.p-card-content) {
    padding-top: 0;
}
</style>
