<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import PortfolioSimulatorView from './PortfolioSimulatorView.vue'
import RealEstateSimulatorView from './RealEstateSimulatorView.vue'
import BuyVsRentSimulatorView from './BuyVsRentSimulatorView.vue'
import BondsSimulatorView from './BondsSimulatorView.vue'

const route = useRoute()
const toolType = computed(() => route.params.toolType as string)
const caseId = computed(() => Number(route.params.id))
</script>

<template>
    <!-- Keyed by case: Save As opens the new case, which loads like any other -->
    <PortfolioSimulatorView
        v-if="toolType === 'portfolio-simulator'"
        :key="caseId"
        :caseId="caseId"
    />
    <RealEstateSimulatorView
        v-else-if="toolType === 'real-estate-simulator'"
        :key="caseId"
        :caseId="caseId"
    />
    <BuyVsRentSimulatorView
        v-else-if="toolType === 'buy-vs-rent-simulator'"
        :key="caseId"
        :caseId="caseId"
    />
    <BondsSimulatorView v-else-if="toolType === 'bonds-simulator'" :key="caseId" :caseId="caseId" />
    <div v-else>Unknown simulation type: {{ toolType }}</div>
</template>
