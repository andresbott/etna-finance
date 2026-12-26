<script setup>
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import Message from 'primevue/message'

const props = defineProps({
    name: {
        type: String,
        default: ''
    },
    title: {
        type: String,
        default: 'Confirm Deletion'
    },
    message: {
        type: String,
        default: 'Are you sure you want to delete this item?'
    },
    error: {
        type: String,
        default: null
    },
    /** The confirmed action runs: Ok shows it, and the dialog cannot close. */
    loading: {
        type: Boolean,
        default: false
    }
})

const visible = defineModel('visible', { type: Boolean, default: false })
const emit = defineEmits(['confirm'])

function handleConfirm() {
    emit('confirm')
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        modal
        :closable="!loading"
        :close-on-escape="!loading"
        :draggable="false"
        :header="title"
        class="entry-dialog"
    >
        <span class="block mb-4">{{ message }} {{ name ? `"${name}"` : '' }}</span>
        <Message v-if="props.error" severity="error" :closable="false" class="mb-2">{{
            props.error
        }}</Message>
        <div class="flex justify-content-end gap-3">
            <!-- The focus makes Enter confirm when the dialog opens -->
            <Button
                type="button"
                label="Ok"
                icon="ti ti-check"
                autofocus
                :loading="loading"
                @click="handleConfirm"
            ></Button>
            <Button
                type="button"
                label="Cancel"
                icon="ti ti-x"
                severity="secondary"
                :disabled="loading"
                @click="visible = false"
            ></Button>
        </div>
    </Dialog>
</template>

<style></style>
