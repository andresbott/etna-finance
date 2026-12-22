<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Button from 'primevue/button'
import Card from 'primevue/card'
import Message from 'primevue/message'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import { ResponsiveHorizontal } from '@/components/layout'
import PositionsTable from '@/components/investment/PositionsTable.vue'
import ReturnsTable from '@/components/investment/ReturnsTable.vue'
import { useDateFormat } from '@/composables/useDateFormat'
import { usePaperScenario } from '@/composables/usePaperTrading'
import { useSettingsStore } from '@/store/settingsStore'
import { getApiErrorMessage } from '@/utils/apiError'
import ScenarioDialog from './ScenarioDialog.vue'
import TradesTab from './TradesTab.vue'
import { problemText } from './problems'
import { toPositionNodes, toReturnRows, toReturnTotals, toTotalByCurrency } from './scenarioRows'

const route = useRoute()
const settings = useSettingsStore()
const { formatDate } = useDateFormat()
const leftSidebarCollapsed = ref(true)

const id = computed(() => Number(route.params.id))
const validId = computed(() => Number.isInteger(id.value) && id.value > 0)
const { scenario, isLoading, error, updateScenario } = usePaperScenario(id, validId)
const notFound = computed(() => !validId.value || scenario.value === null)

const mainCurrency = computed(() => settings.mainCurrency || 'CHF')
const texts = computed(() => ({
    problems: (scenario.value?.problems ?? []).map((p) => problemText(p, formatDate)),
    warnings: (scenario.value?.warnings ?? []).map((p) => problemText(p, formatDate))
}))
const returns = computed(
    () =>
        scenario.value && {
            rows: toReturnRows(scenario.value, formatDate),
            totals: toReturnTotals(scenario.value, mainCurrency.value, formatDate)
        }
)
const positions = computed(
    () =>
        scenario.value && {
            nodes: toPositionNodes(scenario.value),
            totalByCurrency: toTotalByCurrency(scenario.value)
        }
)

// A scenario without trades has nothing to show but the place to add them
const tab = ref('returns')
watch(
    () => scenario.value?.id,
    (loaded) => {
        if (loaded != null) tab.value = scenario.value?.trades.length ? 'returns' : 'trades'
    },
    { immediate: true }
)

const editVisible = ref(false)
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <RouterLink :to="{ name: 'paper-trading' }" class="back-link">
                    <i class="ti ti-arrow-left"></i> All scenarios
                </RouterLink>
                <Card class="mt-2">
                    <template v-if="scenario" #title>
                        <div class="flex align-items-center gap-2">
                            <span>{{ scenario.name }}</span>
                            <Button
                                v-tooltip.bottom="'Edit name and description'"
                                aria-label="Edit scenario"
                                icon="ti ti-pencil"
                                text
                                rounded
                                size="small"
                                @click="editVisible = true"
                            />
                        </div>
                    </template>
                    <template #content>
                        <div v-if="notFound" class="text-center p-4 text-500">
                            Scenario not found
                        </div>
                        <Message v-else-if="error" severity="error" :closable="false">{{
                            getApiErrorMessage(error)
                        }}</Message>
                        <div v-else-if="isLoading" class="text-center p-4 text-500">
                            Loading scenario…
                        </div>
                        <template v-else-if="scenario && returns && positions">
                            <p v-if="scenario.description" class="mt-0">
                                {{ scenario.description }}
                            </p>
                            <p class="text-500 text-sm mt-0">
                                <i class="ti ti-info-circle"></i> Dividends are not counted.
                            </p>
                            <Message
                                v-for="text in texts.problems"
                                :key="text"
                                severity="error"
                                :closable="false"
                                class="mb-2"
                                >{{ text }}</Message
                            >
                            <Message
                                v-for="text in texts.warnings"
                                :key="text"
                                severity="warn"
                                :closable="false"
                                class="mb-2"
                                >{{ text }}</Message
                            >
                            <Tabs v-model:value="tab">
                                <TabList>
                                    <Tab value="returns">Returns</Tab>
                                    <Tab value="positions">Open Positions</Tab>
                                    <Tab value="trades">Trades</Tab>
                                </TabList>
                                <TabPanels>
                                    <TabPanel value="returns">
                                        <ReturnsTable
                                            :rows="returns.rows"
                                            :totals="returns.totals"
                                            show-main-annualized
                                        />
                                    </TabPanel>
                                    <TabPanel value="positions">
                                        <PositionsTable
                                            :nodes="positions.nodes"
                                            :total-by-currency="positions.totalByCurrency"
                                            :total="scenario.totals?.value ?? null"
                                            :currency="mainCurrency"
                                            :unavailable="returns.totals.unavailable"
                                        />
                                    </TabPanel>
                                    <TabPanel value="trades">
                                        <TradesTab :scenario="scenario" />
                                    </TabPanel>
                                </TabPanels>
                            </Tabs>
                        </template>
                    </template>
                </Card>

                <ScenarioDialog
                    v-model:visible="editVisible"
                    header="Edit scenario"
                    save-label="Save"
                    :initial="scenario ?? undefined"
                    :save="updateScenario"
                />
            </div>
        </template>
    </ResponsiveHorizontal>
</template>

<style scoped>
.back-link {
    color: var(--c-primary-500);
    text-decoration: none;
}

.back-link:hover {
    text-decoration: underline;
}
</style>
