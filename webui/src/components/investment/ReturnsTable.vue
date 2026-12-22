<script setup lang="ts">
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Tag from 'primevue/tag'
import SignedNumber from './SignedNumber.vue'
import { formatAmount } from '@/utils/currency'
import type { ReturnRow, ReturnTotals } from './rows'

defineProps<{
    rows: ReturnRow[]
    totals: ReturnTotals
    loading?: boolean
    /** Adds the column with the annualized return in the currency of the totals. */
    showMainAnnualized?: boolean
}>()

const statusSeverity = (status: ReturnRow['status']) => {
    if (status === 'closed') return 'danger'
    if (status === 'mixed') return 'warning'
    return 'success'
}
const statusLabel = (status: ReturnRow['status']) => {
    if (status === 'closed') return 'Closed'
    if (status === 'mixed') return 'Partial'
    return 'Open'
}

/** A number of a row, or null when it has no meaning. */
const valueOf = (row: ReturnRow, value: number | null | undefined) =>
    row.problem ? null : (value ?? null)
/** Like valueOf, for the gains, where the table shows a zero as a dash. */
const gainOf = (row: ReturnRow, value: number) => valueOf(row, value === 0 ? null : value)
</script>

<template>
    <div v-if="loading" class="text-center p-4 text-500">Loading returns…</div>
    <div v-else-if="rows.length === 0" class="text-center p-4 text-500">No investment activity</div>
    <template v-else>
        <DataTable :value="rows" :pt="{ bodyRow: { class: 'cursor-default' } }">
            <Column field="symbol" header="Instrument" style="min-width: 150px">
                <template #body="{ data }">
                    <span class="font-semibold">{{ data.symbol }}</span>
                    <div v-if="data.problem" class="text-orange-500 text-sm">
                        {{ data.problem }}
                    </div>
                </template>
            </Column>

            <Column header="Status" style="min-width: 80px">
                <template #body="{ data }">
                    <span v-if="data.problem" class="text-500">—</span>
                    <Tag
                        v-else
                        :value="statusLabel(data.status)"
                        :severity="statusSeverity(data.status)"
                    />
                </template>
            </Column>

            <Column header="Invested" style="min-width: 120px">
                <template #body="{ data }">
                    <span v-if="data.problem" class="text-500">—</span>
                    <template v-else>
                        {{ formatAmount(data.totalInvested) }} {{ data.currency }}
                    </template>
                </template>
            </Column>

            <Column header="Realized" style="min-width: 120px">
                <template #body="{ data }">
                    <SignedNumber
                        :value="gainOf(data, data.realizedGL)"
                        :currency="data.currency"
                    />
                </template>
            </Column>

            <Column header="Unrealized" style="min-width: 120px">
                <template #body="{ data }">
                    <SignedNumber
                        :value="gainOf(data, data.unrealizedGL)"
                        :currency="data.currency"
                    />
                </template>
            </Column>

            <Column header="Total Return" style="min-width: 130px">
                <template #body="{ data }">
                    <SignedNumber
                        class="font-semibold"
                        :value="valueOf(data, data.totalReturn)"
                        :currency="data.currency"
                    />
                </template>
            </Column>

            <Column header="ROI" style="min-width: 80px">
                <template #body="{ data }">
                    <SignedNumber :value="valueOf(data, data.roi)" />
                </template>
            </Column>

            <Column header="Annualized" style="min-width: 100px">
                <template #body="{ data }">
                    <SignedNumber :value="valueOf(data, data.annualizedReturn)" />
                </template>
            </Column>

            <Column
                v-if="showMainAnnualized"
                :header="`Annualized (${totals.currency})`"
                style="min-width: 100px"
            >
                <template #body="{ data }">
                    <SignedNumber :value="valueOf(data, data.annualizedMain)" />
                    <span
                        v-if="!data.problem && data.annualizedMain == null && data.mainProblem"
                        class="text-orange-500 text-sm"
                    >
                        {{ data.mainProblem }}
                    </span>
                </template>
            </Column>
        </DataTable>

        <div
            class="flex justify-content-between align-items-center flex-wrap gap-2 mt-3 pt-3 border-top-1 surface-border"
        >
            <span class="text-500">
                {{ rows.length }} instrument{{ rows.length === 1 ? '' : 's' }}
            </span>
            <div
                v-if="totals.unavailable || totals.missingRateCurrencies.length > 0"
                class="flex align-items-center gap-2 text-orange-500 text-sm"
            >
                <i class="ti ti-alert-triangle"></i>
                <span v-if="totals.unavailable">{{ totals.unavailable }}</span>
                <span v-else>
                    Totals unavailable — no FX rate to {{ totals.currency }} for
                    {{ totals.missingRateCurrencies.join(', ') }}. Add the missing rate to see
                    converted totals.
                </span>
            </div>
            <div v-else class="flex align-items-center gap-4 flex-wrap">
                <span class="text-sm">
                    Invested:
                    <span class="font-semibold"
                        >{{ formatAmount(totals.totalInvested) }} {{ totals.currency }}</span
                    >
                </span>
                <span class="text-sm">
                    Return:
                    <SignedNumber
                        class="font-semibold"
                        :value="totals.totalReturn"
                        :currency="totals.currency"
                    />
                </span>
                <span v-if="totals.annualizedReturn != null" class="text-sm">
                    Annualized:
                    <SignedNumber class="font-semibold" :value="totals.annualizedReturn" />
                </span>
            </div>
        </div>
    </template>
</template>
