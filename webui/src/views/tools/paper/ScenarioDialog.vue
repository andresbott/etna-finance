<script setup lang="ts">
import { ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import { getApiErrorMessage } from '@/utils/apiError'
import type { ScenarioInput } from '@/types/paperTrading'

const props = defineProps<{
    header: string
    saveLabel: string
    /** The values that the dialog opens with. */
    initial?: ScenarioInput
    /** Saves the input. When it fails, the dialog stays open and shows the error. */
    save: (input: ScenarioInput) => Promise<unknown>
}>()
const visible = defineModel<boolean>('visible', { default: false })

const name = ref('')
const description = ref('')
const error = ref('')
const saving = ref(false)

watch(
    visible,
    (open) => {
        if (!open) return
        name.value = props.initial?.name ?? ''
        description.value = props.initial?.description ?? ''
        error.value = ''
    },
    { immediate: true }
)

async function submit() {
    if (!name.value.trim() || saving.value) return
    saving.value = true
    error.value = ''
    try {
        await props.save({ name: name.value.trim(), description: description.value.trim() })
        visible.value = false
    } catch (e) {
        error.value = getApiErrorMessage(e)
    } finally {
        saving.value = false
    }
}
</script>

<template>
    <Dialog v-model:visible="visible" :header="header" modal :style="{ width: '30rem' }">
        <form id="scenario-form" class="flex flex-column gap-3" @submit.prevent="submit">
            <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>
            <div class="paper-field">
                <label for="scenario-name">Name</label>
                <InputText id="scenario-name" v-model="name" class="w-full" autofocus />
            </div>
            <div class="paper-field">
                <label for="scenario-description">Description</label>
                <InputText id="scenario-description" v-model="description" class="w-full" />
            </div>
        </form>
        <template #footer>
            <Button label="Cancel" text severity="secondary" @click="visible = false" />
            <Button
                :label="saveLabel"
                type="submit"
                form="scenario-form"
                :disabled="!name.trim()"
                :loading="saving"
            />
        </template>
    </Dialog>
</template>

<style scoped src="./form.css"></style>
