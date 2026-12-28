<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import Tabs from 'primevue/tabs'
import TabList from 'primevue/tablist'
import Tab from 'primevue/tab'
import TabPanels from 'primevue/tabpanels'
import TabPanel from 'primevue/tabpanel'
import Button from 'primevue/button'
import CategoryTreeTable from '@/views/categories/CategoryTreeTable.vue'

const router = useRouter()
const activeTab = ref('expense')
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
                @click="router.push({ name: 'reapply-rules' })"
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
