<script setup lang="ts">
import { ResponsiveHorizontal } from '@/components/layout'
import { ref, computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import Card from 'primevue/card'
import Button from 'primevue/button'
import Select from 'primevue/select'
import SelectButton from 'primevue/selectbutton'
import Message from 'primevue/message'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Tooltip from 'primevue/tooltip'
import DeleteDialog from '@/components/common/ConfirmDialog.vue'
import { listCases, deleteCase, type TaxEntryParams } from '@/lib/api/ToolsData'
import { useTaxPreview } from '@/composables/useTaxPreview'
import { invalidateAndRefetch } from '@/composables/queryUtils'
import { canExtrapolate, normalizeTaxParams } from '@/lib/simulators/tax'
import { formatCurrency } from '@/utils/currency'
import { useSettingsStore } from '@/store/settingsStore'

const vTooltip = Tooltip

const TOOL_TYPE = 'tax-simulator'
const router = useRouter()
const queryClient = useQueryClient()

const currentYear = new Date().getFullYear()
const yearOptions = Array.from({ length: 10 }, (_, i) => currentYear - i)
const year = ref(currentYear)
// The user's choice: it stays while the extrapolation is unavailable for a year
const extrapolate = ref(true)
const extrapolationAvailable = computed(() => canExtrapolate(year.value, new Date()))
// What the page shows and the preview uses
const effectiveExtrapolate = computed({
    get: () => extrapolate.value && extrapolationAvailable.value,
    set: (value: boolean) => {
        extrapolate.value = value
    }
})

const { rows, total, error, isLoading } = useTaxPreview(year, effectiveExtrapolate)
const settings = useSettingsStore()
const mainCurrency = computed(() => settings.mainCurrency)

const modeOptions = computed(() => [
    { label: 'Existing data', value: false },
    { label: 'Extrapolate', value: true, disabled: !extrapolationAvailable.value }
])

const { data: cases } = useQuery({
    queryKey: ['tool-cases', TOOL_TYPE],
    queryFn: () => listCases<TaxEntryParams>(TOOL_TYPE)
})

const entries = computed(() =>
    (cases.value ?? []).map((c) => {
        const params = normalizeTaxParams(c.params)
        return {
            id: c.id,
            name: c.name,
            kind: params.kind === 'wealth' ? 'Wealth' : 'Income',
            rateMode: params.rateMode === 'fixed' ? 'Fixed' : 'Curve'
        }
    })
)

const formatPct = (value: number) => `${formatCurrency(value, 0, 4)}%`

// --- Delete ---
const deleteDialogVisible = ref(false)
const entryToDelete = ref<{ id: number; name: string } | null>(null)

function openDeleteDialog(entry: { id: number; name: string }) {
    entryToDelete.value = entry
    deleteDialogVisible.value = true
}

async function handleConfirmDelete() {
    if (!entryToDelete.value) return
    try {
        await deleteCase(TOOL_TYPE, entryToDelete.value.id)
        deleteDialogVisible.value = false
        entryToDelete.value = null
        invalidateAndRefetch(queryClient, ['tool-cases', TOOL_TYPE])
        invalidateAndRefetch(queryClient, ['tax-preview'])
    } catch (e) {
        console.error('Failed to delete tax entry:', e)
    }
}
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="true">
        <template #default>
            <div class="p-3">
                <Card class="mb-3">
                    <template #title>Tax overview</template>
                    <template #content>
                        <div class="flex align-items-center gap-3 flex-wrap mb-3">
                            <Select
                                v-model="year"
                                :options="yearOptions"
                                aria-label="Year"
                                class="year-select"
                            />
                            <SelectButton
                                v-model="effectiveExtrapolate"
                                :options="modeOptions"
                                option-label="label"
                                option-value="value"
                                option-disabled="disabled"
                                :allow-empty="false"
                            />
                        </div>
                        <p
                            v-if="year === currentYear && !extrapolationAvailable"
                            class="text-color-secondary mt-0"
                        >
                            Extrapolation needs at least 3 complete months of data.
                        </p>
                        <Message v-if="error" severity="error" :closable="false" class="mb-3">
                            The tax preview could not be loaded completely. The total may be too
                            low.
                        </Message>
                        <div v-if="rows.length > 0" class="cost-table">
                            <div class="cost-table-header">
                                <span class="cost-col-header cost-col-left">Tax</span>
                                <span class="cost-col-header">Taxed base ({{ mainCurrency }})</span>
                                <span class="cost-col-header">Rate</span>
                                <span class="cost-col-header">Tax value ({{ mainCurrency }})</span>
                            </div>
                            <div v-for="row in rows" :key="row.id" class="cost-table-row">
                                <span class="cost-table-label">
                                    {{ row.name }}
                                    <i
                                        v-if="row.partlyUnconverted"
                                        v-tooltip.bottom="
                                            'Some amounts have no exchange rate and are not converted.'
                                        "
                                        class="ti ti-alert-triangle"
                                    />
                                </span>
                                <span class="cost-table-value">{{
                                    formatCurrency(row.taxedBase)
                                }}</span>
                                <span class="cost-table-value">{{ formatPct(row.ratePct) }}</span>
                                <span class="cost-table-value">{{ formatCurrency(row.tax) }}</span>
                            </div>
                            <div class="cost-table-row font-bold">
                                <span class="cost-table-label">Total</span>
                                <span class="cost-table-value"></span>
                                <span class="cost-table-value"></span>
                                <span class="cost-table-value">{{ formatCurrency(total) }}</span>
                            </div>
                        </div>
                        <p v-else-if="isLoading" class="text-color-secondary m-0">Loading...</p>
                        <p v-else class="text-color-secondary m-0">No tax entries to report.</p>
                    </template>
                </Card>

                <Card>
                    <template #title>
                        <div class="flex align-items-center justify-content-between">
                            <span>Tax entries</span>
                            <Button
                                label="New"
                                icon="ti ti-plus"
                                size="small"
                                @click="router.push('/tax-simulator/new')"
                            />
                        </div>
                    </template>
                    <template #content>
                        <DataTable v-if="entries.length > 0" :value="entries" size="small">
                            <Column field="name" header="Name" />
                            <Column field="kind" header="Kind" />
                            <Column field="rateMode" header="Rate mode" />
                            <Column header="Actions" style="width: 120px">
                                <template #body="{ data }">
                                    <div class="flex gap-2 justify-content-start">
                                        <Button
                                            v-tooltip.bottom="'Edit'"
                                            aria-label="Edit"
                                            icon="ti ti-pencil"
                                            text
                                            rounded
                                            class="p-1"
                                            @click="router.push(`/tax-simulator/${data.id}`)"
                                        />
                                        <Button
                                            v-tooltip.bottom="'Delete'"
                                            aria-label="Delete"
                                            icon="ti ti-trash"
                                            text
                                            rounded
                                            severity="danger"
                                            class="p-1"
                                            @click="openDeleteDialog(data)"
                                        />
                                    </div>
                                </template>
                            </Column>
                        </DataTable>
                        <p v-else class="text-color-secondary m-0">No tax entries yet.</p>
                    </template>
                </Card>

                <DeleteDialog
                    v-model:visible="deleteDialogVisible"
                    :name="entryToDelete?.name"
                    message="Are you sure you want to delete this tax entry?"
                    @confirm="handleConfirmDelete"
                />
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.year-select {
    min-width: 7rem;
}

.cost-table {
    display: flex;
    flex-direction: column;
}

.cost-table-header,
.cost-table-row {
    display: grid;
    grid-template-columns: 1fr 9rem 6rem 9rem;
    align-items: center;
    min-height: 1.75rem;
}

.cost-col-header {
    font-weight: 700;
    text-align: right;
}

.cost-col-left {
    text-align: left;
}

.cost-table-label {
    color: var(--text-color-secondary);
}

.cost-table-value {
    text-align: right;
    font-weight: 600;
}
</style>
