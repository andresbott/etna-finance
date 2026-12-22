<script setup lang="ts">
import { ref, computed } from 'vue'
import TreeTable from 'primevue/treetable'
import Column from 'primevue/column'
import Button from 'primevue/button'
import type { TreeNode } from 'primevue/treenode'
import SignedNumber from './SignedNumber.vue'
import { formatAmount } from '@/utils/currency'
import { useDateFormat } from '@/composables/useDateFormat'

const props = defineProps<{
    /** One node per instrument, with a child per lot. */
    nodes: TreeNode[]
    totalByCurrency: { currency: string; value: number }[]
    /** The value of all positions in `currency`. */
    total: number | null
    currency: string
    loading?: boolean
    /** When set, there is no total. The table shows this text in its place. */
    unavailable?: string
}>()

const { formatDate } = useDateFormat()

const formatQuantity = (v: number) => v.toLocaleString(undefined, { maximumFractionDigits: 4 })

const expandedKeys = ref<Record<string, boolean>>({})

const expandableKeys = computed(() => {
    const keys: Record<string, boolean> = {}
    for (const node of props.nodes) {
        if (!node.leaf) keys[node.key] = true
    }
    return keys
})

const isFullyExpanded = computed(
    () =>
        Object.keys(expandedKeys.value).length === Object.keys(expandableKeys.value).length &&
        Object.keys(expandableKeys.value).length > 0
)

const toggleExpand = () => {
    expandedKeys.value = isFullyExpanded.value ? {} : { ...expandableKeys.value }
}
</script>

<template>
    <div class="section-header">
        <h2 class="report-title"><i class="ti ti-chart-line mr-2"></i>Current position</h2>
        <Button
            v-if="!loading && nodes.length > 0"
            :icon="isFullyExpanded ? 'ti ti-minus' : 'ti ti-plus'"
            :label="isFullyExpanded ? 'Collapse' : 'Expand'"
            class="p-button-sm p-button-text"
            @click="toggleExpand"
        />
    </div>
    <div v-if="loading" class="text-center p-4 text-500">Loading positions…</div>
    <div v-else-if="nodes.length === 0" class="text-center p-4 text-500">
        No investment products with positions
    </div>
    <template v-else>
        <TreeTable
            v-model:expanded-keys="expandedKeys"
            :value="nodes"
            :pt="{ bodyRow: { class: 'cursor-default' } }"
        >
            <Column field="symbol" header="Name" :expander="true" style="min-width: 160px">
                <template #body="{ node }">
                    <span v-if="node.data.rowType === 'instrument'" class="font-semibold">{{
                        node.data.symbol
                    }}</span>
                    <template v-else>
                        <span class="text-sm">{{ formatDate(node.data.openDate) }}</span>
                        <span v-if="node.data.accountName" class="text-500 text-sm ml-1">
                            {{ node.data.accountName }}
                        </span>
                    </template>
                </template>
            </Column>

            <Column header="Quantity">
                <template #body="{ node }">
                    <template v-if="node.data.rowType === 'instrument'">
                        {{ formatQuantity(node.data.totalQuantity) }}
                    </template>
                    <template v-else>
                        {{ formatQuantity(node.data.quantity) }}
                        <span v-if="node.data.isPartial" class="text-500 text-sm">
                            / {{ formatQuantity(node.data.originalQty) }}
                        </span>
                    </template>
                </template>
            </Column>

            <Column header="Cost/Share" style="min-width: 120px">
                <template #body="{ node }">
                    <template v-if="node.data.rowType === 'instrument'">
                        <span v-if="node.data.avgCostPerShare != null">
                            {{ formatAmount(node.data.avgCostPerShare) }} {{ node.data.currency }}
                        </span>
                        <span v-else class="text-500">—</span>
                    </template>
                    <template v-else>
                        {{ formatAmount(node.data.costPerShare) }} {{ node.data.currency }}
                    </template>
                </template>
            </Column>

            <Column header="Cost Basis" style="min-width: 130px">
                <template #body="{ node }">
                    {{
                        formatAmount(
                            node.data.rowType === 'instrument'
                                ? node.data.investedAmount
                                : node.data.costBasis
                        )
                    }}
                    {{ node.data.currency }}
                </template>
            </Column>

            <Column header="Market Value" style="min-width: 140px">
                <template #body="{ node }">
                    <span v-if="node.data.rowType === 'instrument'" class="font-semibold"
                        >{{ formatAmount(node.data.totalValue) }} {{ node.data.currency }}</span
                    >
                    <template v-else>
                        {{ formatAmount(node.data.marketValue) }} {{ node.data.currency }}
                    </template>
                </template>
            </Column>

            <Column header="%" style="min-width: 70px">
                <template #body="{ node }">
                    <SignedNumber
                        :value="
                            node.data.rowType === 'instrument'
                                ? node.data.winLossPercent
                                : node.data.lotGainLossPct
                        "
                    />
                </template>
            </Column>

            <Column header="Gain/Loss" style="min-width: 130px">
                <template #body="{ node }">
                    <SignedNumber
                        :value="
                            node.data.rowType === 'instrument'
                                ? node.data.winLoss
                                : node.data.lotGainLoss
                        "
                        :currency="node.data.currency"
                    />
                </template>
            </Column>

            <Column header="Annualized" style="min-width: 100px">
                <template #body="{ node }">
                    <SignedNumber
                        :value="
                            node.data.rowType === 'instrument'
                                ? node.data.annualized
                                : node.data.lotAnnualized
                        "
                    />
                </template>
            </Column>
        </TreeTable>

        <div
            class="flex justify-content-between align-items-center flex-wrap gap-2 mt-3 pt-3 border-top-1 surface-border"
        >
            <span class="text-500">
                {{ nodes.length }} product{{ nodes.length === 1 ? '' : 's' }} with positions
            </span>
            <div
                v-if="unavailable || total == null"
                class="flex align-items-center gap-2 text-orange-500 text-sm"
            >
                <i class="ti ti-alert-triangle"></i>
                <span>{{ unavailable || 'Totals unavailable' }}</span>
            </div>
            <div v-else class="flex align-items-center gap-3 flex-wrap">
                <span class="font-semibold text-lg">
                    {{ formatAmount(total) }} {{ currency }}
                </span>
                <span
                    v-for="t in totalByCurrency"
                    v-show="totalByCurrency.length > 1"
                    :key="t.currency"
                    class="text-500 text-sm"
                >
                    {{ formatAmount(t.value) }} {{ t.currency }}
                </span>
            </div>
        </div>
    </template>
</template>

<style scoped>
.section-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 1rem;
}

.report-title {
    color: var(--c-surface-700);
    margin: 0;
    font-size: 1.1rem;
}
</style>
