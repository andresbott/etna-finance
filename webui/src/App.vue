<script setup>

import { onMounted, onUnmounted } from 'vue'
import { VerticalLayout } from '@/components/layout'
import Topbar from './views/TopBar.vue'
import SidebarMenu from './components/SidebarMenu.vue'
import { useUiStore } from '@/store/uiStore.js'
import { useUserStore } from '@/store/userStore'
import { authReload } from '@/lib/authReload'
import ServerNotice from '@/components/common/ServerNotice.vue'
import Toast from 'primevue/toast'
// import { VueQueryDevtools } from '@tanstack/vue-query-devtools'

const uiStore = useUiStore()
const user = useUserStore()
const { signedOut } = authReload

onMounted(() => {
    uiStore.initUi()
})

onUnmounted(() => {
    uiStore.cleanupUi()
})
</script>

<template>
    <ServerNotice v-if="signedOut" />
    <template v-else>
        <Toast />
        <VerticalLayout :center-content="false" :fullHeight="true">
            <template #header>
                <Topbar v-if="user.isLoggedIn" />
            </template>
            <template #default>
                <div class="content">
                    <SidebarMenu v-if="user.isLoggedIn" id="sidebar-menu" />
                    <router-view />
                </div>
            </template>
        </VerticalLayout>
    </template>
<!--    <VueQueryDevtools  />-->
</template>

<style lang="css">
.content {
    position: relative;
    display: flex;
    height: 100%;
}
</style>
