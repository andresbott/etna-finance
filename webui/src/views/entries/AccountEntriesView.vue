<script setup>
import { ref, computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import Button from 'primevue/button'

import DateRangePicker from '@/components/common/DateRangePicker.vue'
import EntryFilters from '@/components/entries/EntryFilters.vue'
import AdHocCategoryRuleDialog from '@/components/common/AdHocCategoryRuleDialog.vue'
import AccountEntriesTable from './AccountEntriesTable.vue'
import EntryDialogs from './EntryDialogs.vue'

import { useEntries } from '@/composables/useEntries.ts'
import { useEntryDialogs } from '@/composables/useEntryDialogs'
import { useRouteState } from '@/composables/useRouteState'
import AddEntryMenu from '@/views/entries/AddEntryMenu.vue'
import { useAccounts } from '@/composables/useAccounts'
import { findAccountById } from '@/utils/accountUtils'
import { useBalance } from '@/composables/useGetBalanceReport'
import { toLocalDateString } from '@/utils/date'

/* --- Route --- */
const route = useRoute()
const accountId = computed(() => route.params.id)

/* --- Reactive State (synced with URL query params) --- */
const today = new Date()
const { startDate, endDate, page, limit, categoryIds, types, hasAttachment, search } =
    useRouteState({
        startDate: new Date(today.getFullYear(), today.getMonth(), today.getDate() - 35),
        endDate: new Date(),
        limit: 25
    })

// Create accountIds array for the API query - filters entries server-side
const accountIds = computed(() => (accountId.value ? [String(accountId.value)] : []))
const first = computed(() => (page.value - 1) * limit.value)

const {
    entries: fetchedEntries,
    totalRecords,
    priorBalance,
    isLoading,
    isFetching,
    deleteEntry,
    isDeleting,
    refetch
} = useEntries({
    startDate,
    endDate,
    accountIds,
    page,
    limit,
    categoryIds,
    types,
    hasAttachment,
    search
})

/* --- Computed pagination values for template --- */
const paginationRows = computed(() => limit.value)
const paginationFirst = computed(() => first.value)
const paginationTotal = computed(() => (totalRecords.value || 0) + 1) // +1 for opening balance entry

/* --- Pagination Handler --- */
const handlePage = (event) => {
    page.value = event.page + 1 // PrimeVue uses 0-based page, API uses 1-based
    limit.value = event.rows
}

/* --- Reset pagination when date range or account changes --- */
watch([startDate, endDate, accountId, categoryIds, types, hasAttachment, search], () => {
    page.value = 1
})

/* --- Accounts --- */
const { accounts } = useAccounts()

/* --- Balance API --- */
const { accountBalance } = useBalance()
const openingBalance = ref(0)
const isLoadingBalance = ref(false)

/* --- Account Name and Currency --- */
const accountName = computed(() => {
    if (!accountId.value) return 'Unknown Account'
    if (!accounts?.value) return 'Loading...'
    return currentAccount.value?.name ?? 'Unknown Account'
})

const accountCurrency = computed(() => currentAccount.value?.currency ?? '')

const currentAccount = computed(() => {
    if (!accountId.value || !accounts?.value) return null
    return findAccountById(accounts.value, accountId.value)
})

const accountType = computed(() => currentAccount.value?.type ?? null)

const accountTitle = computed(() => {
    if (accountCurrency.value) {
        return `${accountName.value} (${accountCurrency.value})`
    }
    return accountName.value
})

/* --- Entries with Opening Balance --- */
const entries = computed(() => {
    if (!accountId.value || !fetchedEntries.value) return []

    // Create opening balance entry using the API-fetched balance + prior page balance
    // priorBalance accounts for entries on older pages not visible on the current page
    const openingBalanceEntry = {
        id: 'opening-balance',
        type: 'opening-balance',
        description: 'Balance at beginning of period',
        date: startDate.value,
        Amount: openingBalance.value + priorBalance.value,
        accountId: accountId.value,
        isOpeningBalance: true
    }

    // Return fetched entries (already filtered by backend) followed by opening balance at the end
    return [...fetchedEntries.value, openingBalanceEntry]
})

// Watch for changes in accountId or startDate to fetch the opening balance
watch(
    [accountId, startDate],
    async ([newAccountId, newStartDate]) => {
        if (!newAccountId || !newStartDate) {
            openingBalance.value = 0
            return
        }

        try {
            isLoadingBalance.value = true
            // Use the day before startDate so the opening balance excludes
            // entries that will already appear in the visible entries list.
            const dayBefore = new Date(newStartDate)
            dayBefore.setDate(dayBefore.getDate() - 1)
            const dateStr = toLocalDateString(dayBefore)
            const balance = await accountBalance.mutateAsync({
                accountId: Number(newAccountId),
                date: dateStr
            })
            openingBalance.value = balance || 0
        } catch (error) {
            console.error('Failed to fetch opening balance:', error)
            openingBalance.value = 0
        } finally {
            isLoadingBalance.value = false
        }
    },
    { immediate: true }
)

const {
    selectedEntry,
    isEditMode,
    isDuplicateMode,
    dialogs,
    deleteDialogVisible,
    entryToDelete,
    deleteError,
    openEditEntryDialog,
    openDuplicateEntryDialog,
    openDeleteDialog,
    handleDeleteEntry,
    openTransformToTransfer,
    transformDeleteId
} = useEntryDialogs(deleteEntry)

const filtersExpanded = ref(
    categoryIds.value.length > 0 ||
        types.value.length > 0 ||
        hasAttachment.value ||
        search.value !== ''
)

/* --- Ad-hoc category rule dialog --- */
const adhocDialogRef = ref(null)
</script>

<template>
    <div class="main-app-content">
        <div class="entries-content">
            <div class="toolbar">
                <h2 class="account-title">
                    {{ accountTitle }}
                </h2>
                <div class="date-filters">
                    <DateRangePicker
                        v-model:start-date="startDate"
                        v-model:end-date="endDate"
                        @change="refetch"
                    />
                    <Button
                        v-tooltip.bottom="'Filters'"
                        :icon="filtersExpanded ? 'ti ti-filter-off' : 'ti ti-filter'"
                        :severity="filtersExpanded ? 'primary' : 'secondary'"
                        :outlined="!filtersExpanded"
                        class="toolbar-btn"
                        @click="filtersExpanded = !filtersExpanded"
                    />
                    <Button
                        v-tooltip.bottom="'Apply Ad-hoc Rule'"
                        icon="ti ti-bolt"
                        severity="secondary"
                        outlined
                        class="toolbar-btn"
                        @click="adhocDialogRef?.open()"
                    />
                </div>
                <div class="add-entry-menu">
                    <AddEntryMenu
                        :default-account-id="Number(accountId)"
                        :default-origin-account-id="Number(accountId)"
                        :account-type="accountType"
                        :has-import-profile="!!currentAccount?.importProfileId"
                    />
                </div>
            </div>

            <div class="filter-bar">
                <EntryFilters
                    v-model:category-ids="categoryIds"
                    v-model:types="types"
                    v-model:has-attachment="hasAttachment"
                    v-model:search="search"
                    v-model:expanded="filtersExpanded"
                    :account-type="accountType"
                />
            </div>

            <div class="entries-view">
                <AccountEntriesTable
                    :entries="entries"
                    :is-loading="isLoading || isFetching"
                    :is-deleting="isDeleting"
                    :account-id="accountId"
                    :account-type="accountType"
                    :total-records="paginationTotal"
                    :rows="paginationRows"
                    :first="paginationFirst"
                    :filters-active="
                        categoryIds.length > 0 || types.length > 0 || hasAttachment || search !== ''
                    "
                    @edit="openEditEntryDialog"
                    @duplicate="openDuplicateEntryDialog"
                    @delete="openDeleteDialog"
                    @page="handlePage"
                />
            </div>
        </div>
    </div>

    <EntryDialogs
        :selected-entry="selectedEntry"
        :is-edit-mode="isEditMode"
        :is-duplicate-mode="isDuplicateMode"
        :dialogs="dialogs"
        :delete-dialog-visible="deleteDialogVisible"
        :entry-to-delete="entryToDelete"
        :delete-error="deleteError"
        :transform-delete-id="transformDeleteId"
        @update:delete-dialog-visible="deleteDialogVisible = $event"
        @confirm-delete="handleDeleteEntry"
        @transform-to-transfer="openTransformToTransfer"
    />

    <AdHocCategoryRuleDialog ref="adhocDialogRef" />
</template>

<style scoped>
.main-app-content {
    display: flex;
    flex-direction: column;
    height: 100%;
}

.entries-content {
    display: flex;
    flex-direction: column;
    flex: 1;
    overflow: hidden;
}

.toolbar {
    display: flex;
    align-items: center;
    padding: 1rem;
    gap: 1rem;
    background-color: var(--surface-ground);
    border-bottom: 1px solid var(--surface-border);
}

.account-title {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 600;
    color: var(--c-primary-700);
}

.date-filters {
    display: flex;
    gap: 1rem;
    align-items: center;
}

.add-entry-menu {
    display: flex;
    align-items: center;
    margin-left: auto;
    gap: 0.5rem;
}

.filter-bar {
    padding: 0 1rem;
    background-color: var(--surface-ground);
    border-bottom: 1px solid var(--surface-border);
}

.entries-view {
    flex: 1;
    overflow: auto;
    padding: 1rem;
}
</style>
