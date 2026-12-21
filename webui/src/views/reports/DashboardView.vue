<script setup>
import { ResponsiveHorizontal } from '@/components/layout'
import { ref } from 'vue'
import TimeBalance from './TimeBalance.vue'
import AccountTypesList from './AccountTypesList.vue'
import AccountDistribution from './AccountDistribution.vue'
const leftSidebarCollapsed = ref(true)
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="grid mx-0 p-3">
                <!-- Financial Overview -->
                <div class="col-12">
                    <TimeBalance />
                </div>

                <!-- Account Types List + Account Distribution (same row, 50% each) -->
                <div class="col-12 lg:col-6">
                    <AccountTypesList />
                </div>
                <div class="col-12 lg:col-6">
                    <AccountDistribution />
                </div>
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.card {
    height: 100%;
}
</style>
