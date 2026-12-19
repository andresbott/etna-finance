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
        <VerticalLayout :center-content="false" :fullHeight="true">
            <template #header>
                <Topbar />
            </template>
            <template #default>
                <div class="content">
                    <SidebarMenu id="sidebar-menu" />
                    <router-view />
                </div>
            </template>
        </VerticalLayout>
    </template>
    <ServerNotice
        v-else-if="user.status !== 'loading'"
        :reason="user.status"
        :httpStatus="user.httpStatus"
    />
<!--    <VueQueryDevtools  />-->
</template>

<style lang="css">
.content {
    position: relative;
    display: flex;
    height: 100%;
}
</style>
