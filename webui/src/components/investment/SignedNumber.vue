<script setup lang="ts">
import { computed } from 'vue'
import { formatAmount } from '@/utils/currency'

const props = defineProps<{
    /** null shows a dash. */
    value: number | null | undefined
    /** The unit of an amount. Without it, the value is a percentage. */
    currency?: string
}>()

const text = computed(() => {
    const v = props.value
    if (v == null) return ''
    const sign = v >= 0 ? '+' : ''
    return sign + (props.currency ? `${formatAmount(v)} ${props.currency}` : `${v.toFixed(1)}%`)
})
</script>

<template>
    <span
        v-if="value != null"
        class="amount"
        :class="value >= 0 ? 'amount-positive' : 'amount-negative'"
        >{{ text }}</span
    >
    <span v-else class="text-500">—</span>
</template>
