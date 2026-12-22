<script setup>
import { ref } from 'vue'
import { ResponsiveHorizontal } from '@/components/layout'
import Card from 'primevue/card'
import TabView from 'primevue/tabview'
import TabPanel from 'primevue/tabpanel'
import ReturnsTable from '@/components/investment/ReturnsTable.vue'
import PositionsTable from '@/components/investment/PositionsTable.vue'
import { useInvestmentReport } from '@/composables/useInvestmentReport'
import { useInvestmentReturns } from '@/composables/useInvestmentReturns'

const leftSidebarCollapsed = ref(true)
const { treeNodes, totalByCurrency, totalInMainCurrency, mainCurrency, isLoading } =
    useInvestmentReport()
const { returnRows, totals, isLoading: returnsLoading } = useInvestmentReturns()
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <Card>
                    <template #content>
                        <TabView>
                            <TabPanel header="Returns">
                                <ReturnsTable
                                    :rows="returnRows"
                                    :totals="totals"
                                    :loading="returnsLoading"
                                />
                            </TabPanel>
                            <TabPanel header="Open Positions">
                                <PositionsTable
                                    :nodes="treeNodes"
                                    :total-by-currency="totalByCurrency"
                                    :total="totalInMainCurrency"
                                    :currency="mainCurrency"
                                    :loading="isLoading"
                                />
                            </TabPanel>
                        </TabView>
                    </template>
                </Card>
            </div>
        </template>
    </ResponsiveHorizontal>
</template>
