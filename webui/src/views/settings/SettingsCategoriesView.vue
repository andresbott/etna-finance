<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Tabs from 'primevue/tabs'
import TabList from 'primevue/tablist'
import Tab from 'primevue/tab'
import TabPanels from 'primevue/tabpanels'
import TabPanel from 'primevue/tabpanel'
import Button from 'primevue/button'
import CategoryTreeTable from '@/views/categories/CategoryTreeTable.vue'

const route = useRoute()
const router = useRouter()

/** The tab lives in the address, so that a return to this page opens it again. */
const activeTab = computed({
    get: () => (route.params.tab === 'income' ? 'income' : 'expense'),
    set: (tab) => router.replace({ name: 'settings-categories', params: { tab } })
})
</script>

<template>
    <div>
        <div class="flex justify-content-between align-items-start mb-4 gap-3">
            <div>
                <h1 class="text-2xl font-bold mb-2 text-color">Categories</h1>
                <p class="text-color-secondary m-0 text-base">
                    Manage expense and income categories to organize your transactions
                </p>
            </div>
            <Button
                label="Re-apply rules"
                icon="ti ti-refresh"
                severity="secondary"
                class="flex-shrink-0"
                @click="router.push({ name: 'reapply-rules', query: { redirect: route.fullPath } })"
            />
        </div>
        <Tabs v-model:value="activeTab">
            <TabList>
                <Tab value="expense">Expense</Tab>
                <Tab value="income">Income</Tab>
            </TabList>
            <TabPanels>
                <TabPanel value="expense">
                    <CategoryTreeTable type="expense" />
                </TabPanel>
                <TabPanel value="income">
                    <CategoryTreeTable type="income" />
                </TabPanel>
            </TabPanels>
        </Tabs>
    </div>
</template>
