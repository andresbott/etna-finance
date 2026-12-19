<script setup lang="ts">
import Button from 'primevue/button'
import Card from 'primevue/card'
import { reloadPage } from '@/lib/authReload'

// Takes the place of the app when there is no identity.
defineProps<{
    reason: 'signed-out' | 'unreachable'
    httpStatus?: number
}>()
</script>

<template>
    <main class="server-notice">
        <Card>
            <template #content>
                <div class="flex flex-column align-items-center gap-3 text-center">
                    <i class="ti ti-alert-triangle notice-icon" aria-hidden="true"></i>
                    <div role="alert">
                        <template v-if="reason === 'signed-out'">
                            <p>You are not signed in. The proxy did not send a user name.</p>
                            <p>
                                If you run this server, check <code>UserHeader</code> and
                                <code>TrustedProxies</code> in its configuration.
                            </p>
                        </template>
                        <p v-else>
                            The Etna server cannot be reached.
                            <template v-if="httpStatus">(HTTP status {{ httpStatus }})</template>
                        </p>
                    </div>
                    <Button label="Reload" icon="ti ti-refresh" @click="reloadPage" />
                </div>
            </template>
        </Card>
    </main>
</template>

<style scoped>
.server-notice {
    display: grid;
    place-items: center;
    min-height: 100vh;
    padding: 1rem;
}

.notice-icon {
    font-size: 4rem !important;
    color: var(--c-orange-500);
}
</style>
