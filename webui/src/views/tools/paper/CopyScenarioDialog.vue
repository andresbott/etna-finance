<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Select from 'primevue/select'
import Message from 'primevue/message'
import { useInstruments } from '@/composables/useInstruments'
import { usePaperScenario, usePaperScenarios } from '@/composables/usePaperTrading'
import { getApiErrorMessage } from '@/utils/apiError'

const props = defineProps<{
    scenarioId: number
    suggestedName: string
    suggestedDescription: string
}>()
const visible = defineModel<boolean>('visible', { default: false })

const { scenario, isLoading, error: loadError } = usePaperScenario(() => props.scenarioId, visible)
const { copyScenario, isCopying } = usePaperScenarios()
const { instruments: allInstruments } = useInstruments()

const name = ref('')
const description = ref('')
/** The new instrument by the ID of the one that it replaces. */
const replacements = ref<Record<number, number | null>>({})
const error = ref('')

watch(
    visible,
    (open) => {
        if (!open) return
        name.value = props.suggestedName
        description.value = props.suggestedDescription
        replacements.value = {}
        error.value = ''
    },
    { immediate: true }
)

// The server has no data to replace a deleted instrument
const replaceable = computed(() =>
    (scenario.value?.instruments ?? []).filter((i) => i.problem?.code !== 'deleted_instrument')
)
const options = computed(() => {
    const used = new Set(scenario.value?.instruments.map((i) => i.instrumentId))
    return (allInstruments.value ?? [])
        .filter((i) => !used.has(i.id))
        .map((i) => ({ value: i.id, label: `${i.symbol} — ${i.name} (${i.currency})` }))
})

async function submit() {
    if (!name.value.trim() || isCopying.value) return
    error.value = ''
    const replace = replaceable.value.flatMap(({ instrumentId: from }) => {
        const to = replacements.value[from]
        return to == null ? [] : [{ from, to }]
    })
    try {
        await copyScenario({
            id: props.scenarioId,
            input: { name: name.value.trim(), description: description.value.trim(), replace }
        })
        visible.value = false
    } catch (e) {
        error.value = getApiErrorMessage(e)
    }
}
</script>

<template>
    <Dialog v-model:visible="visible" header="Copy scenario" modal :style="{ width: '32rem' }">
        <form id="copy-form" class="flex flex-column gap-3" @submit.prevent="submit">
            <Message v-if="error || loadError" severity="error" :closable="false">{{
                error || getApiErrorMessage(loadError)
            }}</Message>
            <div class="paper-field">
                <label for="copy-name">Name</label>
                <InputText id="copy-name" v-model="name" class="w-full" />
            </div>
            <div class="paper-field">
                <label for="copy-description">Description</label>
                <InputText id="copy-description" v-model="description" class="w-full" />
            </div>
            <template v-if="replaceable.length > 0">
                <div v-for="i in replaceable" :key="i.instrumentId" class="paper-field">
                    <label :for="`replace-${i.instrumentId}`">Replace {{ i.symbol }} with</label>
                    <Select
                        v-model="replacements[i.instrumentId]"
                        :label-id="`replace-${i.instrumentId}`"
                        :options="options"
                        option-label="label"
                        option-value="value"
                        :placeholder="`Keep ${i.symbol}`"
                        show-clear
                        filter
                        class="w-full"
                    />
                </div>
                <small class="text-color-secondary">
                    Each buy keeps its amount and uses the price of the new instrument. Each sell
                    keeps the fraction of the shares that it sold.
                </small>
            </template>
        </form>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button
                label="Copy"
                type="submit"
                form="copy-form"
                :disabled="!name.trim() || isLoading || !scenario"
                :loading="isCopying"
            />
        </template>
    </Dialog>
</template>

<style scoped src="./form.css"></style>
