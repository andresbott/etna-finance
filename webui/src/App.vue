<script setup>
import { onMounted, onUnmounted } from 'vue'
import { VerticalLayout } from '@/components/layout'
import Topbar from './views/TopBar.vue'
import SidebarMenu from './components/SidebarMenu.vue'
import { useUiStore } from '@/store/uiStore.js'
import { useUserStore } from '@/store/userStore'
import ServerNotice from '@/components/common/ServerNotice.vue'
import Toast from 'primevue/toast'
// import { VueQueryDevtools } from '@tanstack/vue-query-devtools'

const uiStore = useUiStore()
const user = useUserStore()

onMounted(() => {
    uiStore.initUi()
})

onUnmounted(() => {
    uiStore.cleanupUi()
})
</script>

<template>
    <template v-if="user.status === 'ready'">
        <Toast />
        <VerticalLayout :center-content="false" :full-height="true">
            <template #header>
                <Topbar />
            </template>
            <template #default>
                <div class="content">
                    <SidebarMenu id="sidebar-menu" />
                    <div class="app-page" :inert="uiStore.sidebarOverPage || undefined">
                        <router-view />
                    </div>
                </div>
            </template>
        </VerticalLayout>
    </template>
    <ServerNotice
        v-else-if="user.status !== 'loading'"
        :reason="user.status"
        :http-status="user.httpStatus"
    />
    <!--    <VueQueryDevtools  />-->
</template>

<style lang="css">
/* Shared by the sidebar and the block above it in the top bar, so both keep the same
   width. On small screens the 80px leave room for the profile button and for a scrollbar,
   which is part of 100vw. */
:root {
    --sidebar-width-expanded: min(300px, 100vw - 80px);
    --sidebar-width-collapsed: 60px;
    --sidebar-transition: 0.3s ease;
}

.content {
    position: relative;
    display: flex;
    height: 100%;
}

/* Only carries "inert", so the keyboard focus cannot go behind the sidebar's backdrop.
   The router view cannot carry it: an attribute on a page with several root elements
   is lost. */
.app-page {
    display: contents;
}
</style>
