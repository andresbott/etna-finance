<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate } from 'vue-router'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'

// Asks before leaving the page while it has unsaved changes: this dialog when the user navigates
// inside the app (to another page, or to another case on this one), the browser's own prompt when
// they close or reload the tab
const props = defineProps<{ dirty: boolean }>()

const visible = ref(false)
let answer: ((leave: boolean) => void) | null = null

function reply(leave: boolean) {
    visible.value = false
    answer?.(leave)
    answer = null
}

function ask(): Promise<boolean> {
    // A navigation started while asking replaces the one asked about
    answer?.(false)
    visible.value = true
    return new Promise((resolve) => {
        answer = resolve
    })
}

function guard(): boolean | Promise<boolean> {
    return props.dirty ? ask() : true
}

onBeforeRouteLeave(guard)
onBeforeRouteUpdate(guard)

function onBeforeUnload(event: BeforeUnloadEvent) {
    if (!props.dirty) return
    event.preventDefault()
    // Some browsers only ask when returnValue is set
    event.returnValue = ''
}

onMounted(() => window.addEventListener('beforeunload', onBeforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', onBeforeUnload))
</script>

<template>
    <Dialog
        :visible="visible"
        header="Unsaved Changes"
        modal
        :draggable="false"
        :style="{ width: '28rem' }"
        @update:visible="
            (open) => {
                if (!open) reply(false)
            }
        "
    >
        <p class="m-0">You have changes that are not saved. Leave without saving them?</p>
        <template #footer>
            <Button label="Leave without saving" severity="danger" text @click="reply(true)" />
            <Button label="Stay" @click="reply(false)" />
        </template>
    </Dialog>
</template>
