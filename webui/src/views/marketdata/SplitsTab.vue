<script setup lang="ts">
import { computed, ref } from 'vue'
import Button from 'primevue/button'
import Column from 'primevue/column'
import DataTable from 'primevue/datatable'
import DatePicker from 'primevue/datepicker'
import Dialog from 'primevue/dialog'
import InputNumber from 'primevue/inputnumber'
import Message from 'primevue/message'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { useSplits } from '@/composables/useSplits'
import { toLocalDateString } from '@/utils/date'
import type { Split } from '@/lib/api/MarketData'

const props = defineProps<{ symbol: string }>()

const { formatDate, pickerDateFormat } = useDateFormat()
const { splits, createSplit, updateSplit, deleteSplit, isCreating, isUpdating, isDeleting } =
    useSplits(() => props.symbol)

const rows = computed(() => [...splits.value].sort((a, b) => b.date.localeCompare(a.date)))

function formatRatio(s: Split): string {
    return `${s.from} → ${s.to}`
}

function formatSource(s: Split): string {
    return s.source === 'import' ? 'Imported' : 'Manual'
}

const dialogVisible = ref(false)
const editId = ref<number | null>(null)
const form = ref<{ date: string; from: number | null; to: number | null }>({
    date: '',
    from: null,
    to: null
})
const submitted = ref(false)
const saveError = ref('')
const today = new Date()

const errors = computed(() => {
    const out: { date?: string; from?: string; to?: string } = {}
    if (!form.value.date) out.date = 'Date is required'
    else if (form.value.date > toLocalDateString(new Date()))
        out.date = 'Date cannot be in the future'
    if (form.value.from == null || !(form.value.from > 0)) out.from = 'From must be greater than 0'
    if (form.value.to == null || !(form.value.to > 0)) out.to = 'To must be greater than 0'
    return out
})

function openAdd() {
    editId.value = null
    form.value = { date: '', from: null, to: null }
    submitted.value = false
    saveError.value = ''
    dialogVisible.value = true
}

function openEdit(s: Split) {
    editId.value = s.id
    form.value = { date: s.date, from: s.from, to: s.to }
    submitted.value = false
    saveError.value = ''
    dialogVisible.value = true
}

function errorText(e: unknown): string {
    const err = e as { response?: { data?: unknown }; message?: string }
    const data = err.response?.data
    if (typeof data === 'string' && data.trim()) return data.trim()
    return err.message || 'Failed to save the split'
}

async function save() {
    submitted.value = true
    saveError.value = ''
    if (Object.keys(errors.value).length > 0) return
    const payload = { date: form.value.date, from: form.value.from!, to: form.value.to! }
    try {
        if (editId.value == null) {
            await createSplit(payload)
        } else {
            await updateSplit({ id: editId.value, payload })
        }
        dialogVisible.value = false
    } catch (e) {
        saveError.value = errorText(e)
    }
}

const deleteVisible = ref(false)
const deleteTarget = ref<Split | null>(null)
const deleteError = ref('')

const deleteMessage = computed(() =>
    deleteTarget.value?.source === 'import'
        ? 'Remove this split? It was imported, and the import will not add it again.'
        : 'Remove this split?'
)

function openDelete(s: Split) {
    deleteTarget.value = s
    deleteError.value = ''
    deleteVisible.value = true
}

async function confirmDelete() {
    const target = deleteTarget.value
    if (!target) return
    try {
        await deleteSplit(target.id)
        deleteTarget.value = null
        deleteVisible.value = false
    } catch (e) {
        deleteError.value = errorText(e)
    }
}
</script>

<template>
    <div>
        <div class="splits-toolbar mb-3">
            <Button label="Add" icon="ti ti-plus" :loading="isCreating" @click="openAdd" />
        </div>
        <DataTable :value="rows" striped-rows data-key="id" class="p-datatable-sm">
            <template #empty>
                <div class="text-center p-3 text-color-secondary">No splits.</div>
            </template>
            <Column field="date" header="Date">
                <template #body="{ data }">
                    {{ formatDate(data.date) }}
                </template>
            </Column>
            <Column header="Ratio">
                <template #body="{ data }">
                    {{ formatRatio(data) }}
                </template>
            </Column>
            <Column header="Source">
                <template #body="{ data }">
                    {{ formatSource(data) }}
                </template>
            </Column>
            <Column header="Actions" style="width: 120px">
                <template #body="{ data }">
                    <Button
                        icon="ti ti-pencil"
                        text
                        size="small"
                        severity="secondary"
                        :loading="isUpdating"
                        @click="openEdit(data)"
                    />
                    <Button
                        icon="ti ti-trash"
                        text
                        size="small"
                        severity="danger"
                        :loading="isDeleting"
                        @click="openDelete(data)"
                    />
                </template>
            </Column>
        </DataTable>

        <Dialog
            v-model:visible="dialogVisible"
            :header="editId == null ? 'Add split' : 'Edit split'"
            modal
            class="entry-dialog"
        >
            <div class="flex flex-column gap-3 py-2">
                <Message v-if="saveError" severity="error" :closable="false">{{
                    saveError
                }}</Message>
                <div class="field">
                    <label for="split-date">Date</label>
                    <DatePicker
                        input-id="split-date"
                        :model-value="form.date ? new Date(form.date + 'T12:00:00') : null"
                        :date-format="pickerDateFormat"
                        :max-date="today"
                        show-icon
                        class="w-full"
                        @update:model-value="
                            (d) => {
                                form.date = d instanceof Date ? toLocalDateString(d) : ''
                            }
                        "
                    />
                    <small v-if="submitted && errors.date" class="split-error">{{
                        errors.date
                    }}</small>
                </div>
                <div class="field">
                    <label for="split-from">From</label>
                    <InputNumber
                        v-model="form.from"
                        input-id="split-from"
                        mode="decimal"
                        :min-fraction-digits="0"
                        :max-fraction-digits="6"
                        class="w-full"
                    />
                    <small v-if="submitted && errors.from" class="split-error">{{
                        errors.from
                    }}</small>
                </div>
                <div class="field">
                    <label for="split-to">To</label>
                    <InputNumber
                        v-model="form.to"
                        input-id="split-to"
                        mode="decimal"
                        :min-fraction-digits="0"
                        :max-fraction-digits="6"
                        class="w-full"
                    />
                    <small v-if="submitted && errors.to" class="split-error">{{ errors.to }}</small>
                </div>
            </div>
            <template #footer>
                <Button label="Cancel" text severity="secondary" @click="dialogVisible = false" />
                <Button
                    label="Save"
                    icon="ti ti-check"
                    :loading="isCreating || isUpdating"
                    @click="save"
                />
            </template>
        </Dialog>

        <ConfirmDialog
            v-model:visible="deleteVisible"
            title="Delete split"
            :message="deleteMessage"
            :error="deleteError"
            @confirm="confirmDelete"
        />
    </div>
</template>

<style scoped>
.splits-toolbar {
    display: flex;
    align-items: center;
}

.field label {
    display: block;
    font-weight: 600;
    margin-bottom: 0.35rem;
    font-size: 0.9rem;
}

.split-error {
    color: var(--p-red-500);
}
</style>
