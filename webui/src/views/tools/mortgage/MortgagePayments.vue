<script setup lang="ts">
import { computed } from 'vue'
import DataTable from 'primevue/datatable'
import Column from 'primevue/column'
import type { MortgageMonth } from '@/lib/simulators/mortgage'
import { useDateFormat } from '@/composables/useDateFormat'
import { formatAmount } from './format'

const props = defineProps<{ months: MortgageMonth[]; insured: boolean }>()

const { formatDate } = useDateFormat()

const rows = computed(() =>
    props.months.map((m) => ({
        month: m.month,
        date: formatDate(m.date),
        payment: formatAmount(m.payment, 2),
        interest: formatAmount(m.interest, 2),
        principal: formatAmount(m.principal, 2),
        insurance: formatAmount(m.insurance, 2),
        total: formatAmount(m.payment + m.insurance, 2),
        balance: formatAmount(m.balance, 2)
    }))
)
</script>

<template>
    <!-- A page is one year of the loan -->
    <DataTable
        :value="rows"
        data-key="month"
        size="small"
        striped-rows
        scrollable
        paginator
        :rows="12"
        :rows-per-page-options="[12, 60, 120]"
    >
        <Column field="month" header="#" />
        <Column field="date" header="Date" body-style="white-space: nowrap" />
        <Column field="payment" header="Payment" />
        <Column field="interest" header="Interest" />
        <Column field="principal" header="Principal" />
        <Column v-if="insured" field="insurance" header="Life insurance" />
        <Column v-if="insured" field="total" header="Total" />
        <Column field="balance" header="Still owed" />
    </DataTable>
</template>
