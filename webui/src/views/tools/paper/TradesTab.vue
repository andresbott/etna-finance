<script setup lang="ts">
import { computed, ref } from 'vue'
import Button from 'primevue/button'
import Column from 'primevue/column'
import DataTable from 'primevue/datatable'
import Message from 'primevue/message'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { usePaperTrades } from '@/composables/usePaperTrading'
import { getApiErrorMessage } from '@/utils/apiError'
import { formatAmount } from '@/utils/currency'
import { parseLocalDate } from '@/utils/date'
import type { PaperScenario, PaperTrade } from '@/types/paperTrading'
import RecurringBuyDialog from './RecurringBuyDialog.vue'
import TradeDialog from './TradeDialog.vue'

const props = defineProps<{ scenario: PaperScenario }>()

const { formatDate } = useDateFormat()
const { deleteTrade } = usePaperTrades(() => props.scenario.id)

const deletedInstruments = computed(
    () =>
        new Set(
            props.scenario.instruments
                .filter((i) => i.problem?.code === 'deleted_instrument')
                .map((i) => i.instrumentId)
        )
)

const tradeVisible = ref(false)
const editedTrade = ref<PaperTrade | null>(null)
const recurringVisible = ref(false)
const createdCount = ref<number | null>(null)

function openTrade(t: PaperTrade | null) {
    createdCount.value = null
    editedTrade.value = t
    tradeVisible.value = true
}

function openRecurring() {
    createdCount.value = null
    recurringVisible.value = true
}

const deleteVisible = ref(false)
const deleteTarget = ref<PaperTrade | null>(null)
const deleteError = ref('')

function openDelete(t: PaperTrade) {
    createdCount.value = null
    deleteTarget.value = t
    deleteError.value = ''
    deleteVisible.value = true
}

async function confirmDelete() {
    if (!deleteTarget.value) return
    try {
        await deleteTrade(deleteTarget.value.id)
        deleteVisible.value = false
    } catch (e) {
        deleteError.value = getApiErrorMessage(e)
    }
}
</script>

<template>
    <div>
        <div class="flex gap-2 mb-3">
            <Button label="Trade" icon="ti ti-plus" size="small" @click="openTrade(null)" />
            <Button
                label="Recurring buy"
                icon="ti ti-repeat"
                size="small"
                outlined
                @click="openRecurring"
            />
        </div>
        <Message v-if="createdCount != null" severity="success" class="mb-3">
            {{ createdCount }} trade{{ createdCount === 1 ? '' : 's' }} created
        </Message>
        <DataTable
            :value="scenario.trades"
            data-key="id"
            size="small"
            striped-rows
            paginator
            :always-show-paginator="false"
            :rows="50"
        >
            <template #empty>
                <div class="text-center p-3 text-color-secondary">No trades yet.</div>
            </template>
            <Column header="Date">
                <template #body="{ data }">{{ formatDate(parseLocalDate(data.date)) }}</template>
            </Column>
            <Column header="Type">
                <template #body="{ data }">{{ data.type === 'buy' ? 'Buy' : 'Sell' }}</template>
            </Column>
            <Column field="symbol" header="Instrument" />
            <Column header="Shares">
                <template #body="{ data }">
                    {{ data.quantity.toLocaleString(undefined, { maximumFractionDigits: 4 }) }}
                </template>
            </Column>
            <Column header="Price">
                <template #body="{ data }">
                    {{ formatAmount(data.price) }} {{ data.currency }}
                </template>
            </Column>
            <Column header="Amount">
                <template #body="{ data }">
                    {{ formatAmount(data.amount) }} {{ data.currency }}
                </template>
            </Column>
            <Column header="Actions" style="width: 120px">
                <template #body="{ data }">
                    <Button
                        v-if="!deletedInstruments.has(data.instrumentId)"
                        v-tooltip.bottom="'Edit'"
                        aria-label="Edit trade"
                        icon="ti ti-pencil"
                        text
                        size="small"
                        severity="secondary"
                        @click="openTrade(data)"
                    />
                    <Button
                        v-tooltip.bottom="'Delete'"
                        aria-label="Delete trade"
                        icon="ti ti-trash"
                        text
                        size="small"
                        severity="danger"
                        @click="openDelete(data)"
                    />
                </template>
            </Column>
        </DataTable>

        <TradeDialog
            v-model:visible="tradeVisible"
            :scenario-id="scenario.id"
            :trade="editedTrade"
        />
        <RecurringBuyDialog
            v-model:visible="recurringVisible"
            :scenario-id="scenario.id"
            @created="(count) => (createdCount = count)"
        />
        <ConfirmDialog
            v-model:visible="deleteVisible"
            title="Delete trade"
            message="Delete this trade?"
            :error="deleteError"
            @confirm="confirmDelete"
        />
    </div>
</template>
