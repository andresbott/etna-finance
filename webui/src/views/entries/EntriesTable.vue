<script setup>
import { computed } from 'vue'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import Button from 'primevue/button'
import Card from 'primevue/card'
import { useCategoryUtils } from '@/utils/categoryUtils'
import { useAccountUtils } from '@/utils/accountUtils'
import { useInstruments } from '@/composables/useInstruments'
import { useDateFormat } from '@/composables/useDateFormat'
import { getAttachmentUrl } from '@/lib/api/Attachment'
import { formatAmount, formatCurrency } from '@/utils/currency'
import { SHORT_AFTER_SPLIT_TEXT } from '@/utils/splits'

/* --- Props --- */
defineProps({
    entries: {
        type: Array,
        required: true
    },
    isLoading: {
        type: Boolean,
        default: false
    },
    isDeleting: {
        type: Boolean,
        default: false
    },
    totalRecords: {
        type: Number,
        default: 0
    },
    rows: {
        type: Number,
        default: 25
    },
    first: {
        type: Number,
        default: 0
    },
    /** When true, show simplified columns: Description, Date, Amount, Price, Actions (for Financial Transactions view). */
    financialColumns: {
        type: Boolean,
        default: false
    }
})

/* --- Emits --- */
const emit = defineEmits(['edit', 'duplicate', 'delete', 'page'])

/* --- Utils --- */
const { getCategoryPath } = useCategoryUtils()
const { getAccountCurrency, getAccountName } = useAccountUtils()
const { instruments: instrumentsData } = useInstruments()
const { formatDate } = useDateFormat()

const instrumentsMap = computed(() => {
    const list = instrumentsData.value ?? []
    return Object.fromEntries(list.map((i) => [i.id, i]))
})

const getInstrument = (instrumentId) => instrumentsMap.value[instrumentId]
const getInstrumentSymbol = (instrumentId) => getInstrument(instrumentId)?.symbol ?? '—'
const getInstrumentCurrency = (instrumentId) => getInstrument(instrumentId)?.currency ?? ''

/** True when this row is a stock sell (in the stock-trade block we only have buy or sell, so not-buy => sell) */
const isStockSell = (data) => {
    const t = data.type ?? data.Type
    if (t == null) return false
    return String(t).toLowerCase() !== 'stockbuy'
}

/** Amount to show for stock trade total: negative for buy (cash out), positive for sell (cash in). */
const stockTradeTotalAmount = (data) =>
    isStockSell(data) ? data.totalAmount || 0 : -(data.totalAmount || 0)

/** Price per share/unit for financial view (stock buy/sell/grant); null if not applicable. */
const financialPrice = (data) => {
    if (data.type === 'stocksell') {
        if (data.pricePerShare) return data.pricePerShare
        if (data.quantity && data.totalAmount != null) return data.totalAmount / data.quantity
        return null
    }
    if (data.type === 'stockbuy') {
        if (data.quantity && (data.costBasis != null || data.StockAmount != null))
            return (data.costBasis ?? data.StockAmount) / data.quantity
        if (data.quantity && data.totalAmount != null) return data.totalAmount / data.quantity
        return null
    }
    if (data.type === 'stockgrant') return data.fairMarketValue ?? null
    return null
}

const financialPriceCurrency = (data) => {
    if (data.type === 'stockgrant' || data.type === 'stockbuy' || data.type === 'stocksell')
        return getInstrumentCurrency(data.instrumentId)
    return ''
}

/** Gain/loss for financial view: only for stocksell (net proceeds - cost basis). Returns { value, currency } or null. */
const financialGainLoss = (data) => {
    if (data.type !== 'stocksell') return null
    const costBasis = data.costBasis ?? data.StockAmount ?? null
    if (costBasis == null) return null
    const netProceeds = (data.totalAmount ?? 0) - (data.fees ?? 0)
    return {
        value: netProceeds - costBasis,
        currency: getAccountCurrency(data.cashAccountId)
    }
}

/* --- Helpers --- */
const getRowClass = (data) => ({
    'expense-row': data.type === 'expense',
    'income-row': data.type === 'income',
    'transfer-row': data.type === 'transfer',
    'stockbuy-row': data.type === 'stockbuy',
    'stocksell-row': data.type === 'stocksell',
    'stockgrant-row': data.type === 'stockgrant',
    'stocktransfer-row': data.type === 'stocktransfer',
    'stockforfeit-row': data.type === 'stockforfeit',
    'balancestatus-row': data.type === 'balancestatus',
    'revaluation-row': data.type === 'revaluation'
})

/* --- Event Handlers --- */
const handleEdit = (entry) => {
    emit('edit', entry)
}

const handleDuplicate = (entry) => {
    emit('duplicate', entry)
}

const handleDelete = (entry) => {
    emit('delete', entry)
}

const handlePage = (event) => {
    emit('page', event)
}

const openAttachment = (data) => {
    window.open(getAttachmentUrl(data.id), '_blank')
}
</script>

<template>
    <Card>
        <template #content>
            <DataTable
                class="datatable-compact"
                :value="entries"
                :loading="isLoading"
                striped-rows
                paginator
                lazy
                style="width: 100%"
                :rows="rows"
                :first="first"
                :total-records="totalRecords"
                :rows-per-page-options="[25, 50, 100]"
                :page-link-size="11"
                :row-class="getRowClass"
                @page="handlePage"
            >
                <!-- Financial Transactions view: Description, Account, Date, Amount, Price, Actions -->
                <template v-if="financialColumns">
                    <Column field="description" header="Description" class="description-column">
                        <template #body="{ data }">
                            {{ data.description || '—' }}
                            <i
                                v-if="data.shortAfterSplit"
                                v-tooltip.bottom="SHORT_AFTER_SPLIT_TEXT"
                                class="ti ti-alert-triangle text-orange-500 ml-2"
                                data-testid="short-after-split"
                            ></i>
                        </template>
                    </Column>
                    <Column style="width: 2rem; padding: 0" body-style="text-align: center">
                        <template #body="{ data }">
                            <Button
                                v-if="data.attachmentId"
                                v-tooltip.bottom="'View Attachment'"
                                icon="ti ti-paperclip"
                                text
                                rounded
                                size="small"
                                @click="openAttachment(data)"
                            />
                        </template>
                    </Column>
                    <Column header="Account">
                        <template #body="{ data }">
                            <span v-if="data.type === 'transfer'">
                                {{ getAccountName(data.originAccountId) }}
                                <i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />
                                {{ getAccountName(data.targetAccountId) }}
                            </span>
                            <span v-else-if="data.type === 'stockbuy' || data.type === 'stocksell'">
                                {{ getAccountName(data.cashAccountId) }}
                                <i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />
                                {{ getAccountName(data.investmentAccountId) }}
                            </span>
                            <span
                                v-else-if="
                                    data.type === 'stocktransfer' || data.type === 'stockvest'
                                "
                            >
                                {{ getAccountName(data.originAccountId) }}
                                <i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />
                                {{ getAccountName(data.targetAccountId) }}
                            </span>
                            <span v-else-if="data.type === 'stockgrant'">
                                {{ getAccountName(data.accountId) }}
                            </span>
                            <span v-else-if="data.type === 'stockforfeit'">
                                {{ getAccountName(data.accountId) }}
                            </span>
                            <span v-else>—</span>
                        </template>
                    </Column>
                    <Column header="Date">
                        <template #body="{ data }">
                            {{ formatDate(data.date) }}
                        </template>
                    </Column>
                    <Column header="Amount" body-style="text-align: right" class="amount-column">
                        <template #body="{ data }">
                            <div v-if="data.type === 'transfer'" class="amount transfer">
                                {{
                                    data.originAmount != null
                                        ? formatAmount(data.originAmount)
                                        : '0.00'
                                }}
                                {{ getAccountCurrency(data.originAccountId) }}
                                <i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />
                                {{ formatAmount(data.targetAmount ?? 0) }}
                                {{ getAccountCurrency(data.targetAccountId) }}
                            </div>
                            <div
                                v-else-if="data.type === 'stockbuy' || data.type === 'stocksell'"
                                class="amount"
                                :class="isStockSell(data) ? 'amount-positive' : 'amount-negative'"
                            >
                                {{ isStockSell(data) ? '+' : ''
                                }}{{ formatAmount(stockTradeTotalAmount(data)) }}
                                {{ getAccountCurrency(data.cashAccountId) }}
                                <span
                                    v-if="isStockSell(data) && (data.fees ?? 0) > 0"
                                    class="text-color-secondary text-sm ml-1"
                                    >(fee: {{ formatCurrency(data.fees, 2, 6) }})</span
                                >
                            </div>
                            <div v-else-if="data.type === 'stockgrant'" class="amount">
                                {{
                                    formatAmount((data.fairMarketValue ?? 0) * (data.quantity ?? 0))
                                }}
                                {{ getInstrumentCurrency(data.instrumentId) }}
                            </div>
                            <div v-else-if="data.type === 'stocktransfer'" class="amount">
                                {{ data.quantity ?? 0 }} (transfer)
                            </div>
                            <div
                                v-else-if="data.type === 'stockvest'"
                                class="amount amount-positive"
                            >
                                +{{ formatAmount((data.vestingPrice ?? 0) * (data.quantity ?? 0)) }}
                                {{ getInstrumentCurrency(data.instrumentId) }}
                            </div>
                            <div
                                v-else-if="data.type === 'stockforfeit'"
                                class="amount amount-negative"
                            >
                                −{{ data.quantity ?? 0 }} shares
                            </div>
                            <div v-else class="amount">—</div>
                        </template>
                    </Column>
                    <Column header="Price" body-style="text-align: right">
                        <template #body="{ data }">
                            <span v-if="financialPrice(data) != null">
                                {{ formatAmount(financialPrice(data)) }}
                                {{ financialPriceCurrency(data) }}
                            </span>
                            <span v-else class="text-500">—</span>
                        </template>
                    </Column>
                    <Column header="Gain/Loss" body-style="text-align: right">
                        <template #body="{ data }">
                            <span
                                v-if="financialGainLoss(data)"
                                :class="
                                    financialGainLoss(data).value >= 0
                                        ? 'amount amount-positive'
                                        : 'amount amount-negative'
                                "
                            >
                                {{ financialGainLoss(data).value >= 0 ? '+' : ''
                                }}{{ formatAmount(financialGainLoss(data).value) }}
                                {{ financialGainLoss(data).currency }}
                            </span>
                            <span v-else class="text-500">—</span>
                        </template>
                    </Column>
                    <Column header="Actions" style="width: 120px">
                        <template #body="{ data }">
                            <div class="flex gap-2 justify-content-start">
                                <Button
                                    v-tooltip.bottom="'Edit'"
                                    icon="ti ti-pencil"
                                    text
                                    rounded
                                    class="p-1"
                                    @click="handleEdit(data)"
                                />
                                <Button
                                    v-tooltip.bottom="'Duplicate'"
                                    icon="ti ti-copy"
                                    text
                                    rounded
                                    class="p-1"
                                    @click="handleDuplicate(data)"
                                />
                                <Button
                                    v-tooltip.bottom="'Delete'"
                                    icon="ti ti-trash"
                                    text
                                    rounded
                                    severity="danger"
                                    class="p-1"
                                    :loading="isDeleting"
                                    @click="handleDelete(data)"
                                />
                            </div>
                        </template>
                    </Column>
                </template>

                <!-- All Transactions view: Description, Account, Date, Amount, Actions -->
                <template v-else>
                    <Column field="description" header="Description" class="description-column">
                        <template #body="{ data }">
                            <span
                                v-if="data.type === 'expense' || data.type === 'income'"
                                v-tooltip.bottom="
                                    `Category: ${getCategoryPath(data?.categoryId, data.type)}`
                                "
                            >
                                {{ data.description }}
                            </span>
                            <span v-else>{{ data.description }}</span>
                            <i
                                v-if="data.shortAfterSplit"
                                v-tooltip.bottom="SHORT_AFTER_SPLIT_TEXT"
                                class="ti ti-alert-triangle text-orange-500 ml-2"
                                data-testid="short-after-split"
                            ></i>
                        </template>
                    </Column>

                    <Column style="width: 2rem; padding: 0" body-style="text-align: center">
                        <template #body="{ data }">
                            <Button
                                v-if="data.attachmentId"
                                v-tooltip.bottom="'View Attachment'"
                                icon="ti ti-paperclip"
                                text
                                rounded
                                size="small"
                                @click="openAttachment(data)"
                            />
                        </template>
                    </Column>

                    <Column header="Account" style="white-space: nowrap">
                        <template #body="{ data }">
                            <span v-if="data.type === 'transfer'">
                                {{ getAccountName(data.originAccountId)
                                }}<i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />{{ getAccountName(data.targetAccountId) }}
                            </span>
                            <span v-else-if="data.type === 'stockbuy' || data.type === 'stocksell'">
                                {{ getAccountName(data.cashAccountId)
                                }}<i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />{{ getAccountName(data.investmentAccountId) }}
                            </span>
                            <span
                                v-else-if="
                                    data.type === 'stocktransfer' || data.type === 'stockvest'
                                "
                            >
                                {{ getAccountName(data.originAccountId)
                                }}<i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />{{ getAccountName(data.targetAccountId) }}
                            </span>
                            <span v-else-if="data.type === 'stockforfeit'">
                                {{ getAccountName(data.accountId) }}
                            </span>
                            <span v-else-if="data.type === 'balancestatus'">
                                {{ getAccountName(data.accountId) }}
                            </span>
                            <span v-else-if="data.type === 'revaluation'">
                                {{ getAccountName(data.accountId) }}
                            </span>
                            <span v-else>
                                {{ getAccountName(data.accountId) }}
                            </span>
                        </template>
                    </Column>

                    <Column field="date" header="Date" style="width: 6rem; white-space: nowrap">
                        <template #body="{ data }">
                            {{ formatDate(data.date) }}
                        </template>
                    </Column>

                    <Column
                        field="Amount"
                        header="Amount"
                        body-style="text-align: right; white-space: nowrap"
                        class="amount-column"
                    >
                        <template #body="{ data }">
                            <div v-if="data.type === 'expense'" class="amount expense">
                                -{{ formatAmount(data.Amount) }}
                                {{ getAccountCurrency(data.accountId) }}
                            </div>
                            <div v-else-if="data.type === 'income'" class="amount income">
                                +{{ formatAmount(data.Amount) }}
                                {{ getAccountCurrency(data.accountId) }}
                            </div>
                            <div v-else-if="data.type === 'transfer'" class="amount transfer">
                                {{
                                    data.originAmount != null
                                        ? formatAmount(data.originAmount)
                                        : '0.00'
                                }}
                                {{ getAccountCurrency(data.originAccountId) }}
                                <i
                                    class="ti ti-arrow-right"
                                    style="font-size: 0.9rem; margin: 0 8px"
                                />
                                {{ formatAmount(data.targetAmount) }}
                                {{ getAccountCurrency(data.targetAccountId) }}
                            </div>
                            <div
                                v-else-if="data.type === 'stockbuy' || data.type === 'stocksell'"
                                class="amount stock-trade"
                            >
                                <template
                                    v-if="
                                        data.quantity &&
                                        (data.pricePerShare ||
                                            data.StockAmount != null ||
                                            data.costBasis != null)
                                    "
                                >
                                    ({{ getInstrumentSymbol(data.instrumentId) }})
                                    {{ data.quantity }} @
                                    {{
                                        formatAmount(
                                            data.pricePerShare ||
                                                (data.costBasis ?? data.StockAmount) / data.quantity
                                        )
                                    }}
                                    {{ getInstrumentCurrency(data.instrumentId) }}
                                    <i
                                        class="ti ti-arrow-right"
                                        style="font-size: 0.9rem; margin: 0 8px"
                                    />
                                    <span
                                        :class="
                                            isStockSell(data)
                                                ? 'stock-trade-total sell'
                                                : 'stock-trade-total buy'
                                        "
                                        >{{ isStockSell(data) ? '+' : ''
                                        }}{{ formatAmount(stockTradeTotalAmount(data)) }}
                                        {{ getAccountCurrency(data.cashAccountId) }}</span
                                    >
                                    <span
                                        v-if="isStockSell(data) && data.fees > 0"
                                        class="text-color-secondary text-sm ml-1"
                                    >
                                        (fee: {{ formatCurrency(data.fees, 2, 6) }})
                                    </span>
                                </template>
                                <template v-else-if="data.quantity && data.totalAmount != null">
                                    ({{ getInstrumentSymbol(data.instrumentId) }})
                                    {{ data.quantity }}
                                    <i
                                        class="ti ti-arrow-right"
                                        style="font-size: 0.9rem; margin: 0 8px"
                                    />
                                    <span
                                        :class="
                                            isStockSell(data)
                                                ? 'stock-trade-total sell'
                                                : 'stock-trade-total buy'
                                        "
                                        >{{ isStockSell(data) ? '+' : ''
                                        }}{{ formatAmount(stockTradeTotalAmount(data)) }}
                                        {{ getAccountCurrency(data.cashAccountId) }}</span
                                    >
                                </template>
                                <template v-else>—</template>
                            </div>
                            <div v-else-if="data.type === 'stockgrant'" class="amount stock-trade">
                                <template v-if="data.quantity != null && data.instrumentId != null">
                                    ({{ getInstrumentSymbol(data.instrumentId) }})
                                    {{ data.quantity }} @
                                    {{ formatAmount(data.fairMarketValue ?? 0) }}
                                    {{ getInstrumentCurrency(data.instrumentId) }}
                                </template>
                                <template v-else>—</template>
                            </div>
                            <div v-else-if="data.type === 'stocktransfer'" class="amount">
                                {{ data.quantity }} (transfer)
                            </div>
                            <div
                                v-else-if="data.type === 'stockvest'"
                                class="amount amount-positive"
                            >
                                +{{ formatAmount((data.vestingPrice ?? 0) * (data.quantity ?? 0)) }}
                                {{ getInstrumentCurrency(data.instrumentId) }}
                            </div>
                            <div
                                v-else-if="data.type === 'stockforfeit'"
                                class="amount amount-negative"
                            >
                                −{{ data.quantity ?? 0 }} shares
                            </div>
                            <div
                                v-else-if="data.type === 'balancestatus'"
                                class="amount balance-status"
                            >
                                {{ formatAmount(data.Amount ?? 0) }}
                                {{ getAccountCurrency(data.accountId) }}
                            </div>
                            <div
                                v-else-if="data.type === 'revaluation'"
                                :class="[
                                    'amount',
                                    (data.Amount ?? 0) >= 0 ? 'amount-positive' : 'amount-negative'
                                ]"
                            >
                                {{ (data.Amount ?? 0) >= 0 ? '+' : ''
                                }}{{ formatAmount(data.Amount ?? 0) }}
                                {{ getAccountCurrency(data.accountId) }}
                            </div>
                            <div v-else class="amount">
                                {{ formatAmount(data.totalAmount || data.targetAmount || 0) }}
                            </div>
                        </template>
                    </Column>

                    <Column header="Actions" style="width: 120px">
                        <template #body="{ data }">
                            <div class="flex gap-2 justify-content-start">
                                <Button
                                    v-tooltip.bottom="'Edit'"
                                    icon="ti ti-pencil"
                                    text
                                    rounded
                                    class="p-1"
                                    @click="handleEdit(data)"
                                />
                                <Button
                                    v-tooltip.bottom="'Duplicate'"
                                    icon="ti ti-copy"
                                    text
                                    rounded
                                    class="p-1"
                                    @click="handleDuplicate(data)"
                                />
                                <Button
                                    v-tooltip.bottom="'Delete'"
                                    icon="ti ti-trash"
                                    text
                                    rounded
                                    severity="danger"
                                    class="p-1"
                                    :loading="isDeleting"
                                    @click="handleDelete(data)"
                                />
                            </div>
                        </template>
                    </Column>
                </template>
            </DataTable>
        </template>
    </Card>
</template>

<style scoped>
.attachment-icon {
    font-size: 0.85rem;
    margin-left: 0.4rem;
    cursor: pointer;
    opacity: 0.6;
    font-weight: bold;
}
.attachment-icon:hover {
    opacity: 1;
}
</style>
