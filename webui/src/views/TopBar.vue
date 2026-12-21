<script setup>
import { HorizontalLayout as HL } from '@/components/layout'

import { useUserStore } from '@/store/userStore'
import AppTitle from '@/views/parts/AppTitle.vue'
import ProfileMenu from '@/components/ProfileMenu.vue'
import { useUiStore } from '@/store/uiStore.js'

const user = useUserStore()
const uiStore = useUiStore()

// A sidebar over the page closes on a route change by itself (SidebarMenu.vue), but this
// click does not change the route when the overview is already open.
const onLogoClick = () => {
    if (uiStore.sidebarOverPage) {
        uiStore.collapseSidebar()
    }
}
</script>

<template>
    <HL class="topbar" :center-content="true" :vertical-center-content="false">
        <template #left>
            <div class="sidebar-head" :class="{ collapsed: uiStore.sidebarCollapsed }">
                <router-link
                    to="/start"
                    class="layout-topbar-logo"
                    aria-label="Etna: overview"
                    @click="onLogoClick"
                >
                    <AppTitle
                        icon="ti-cash-banknote"
                        :text="uiStore.sidebarCollapsed ? '' : 'Etna'"
                    />
                </router-link>
                <button
                    type="button"
                    class="sidebar-toggle"
                    :aria-label="uiStore.sidebarCollapsed ? 'Expand sidebar' : 'Collapse sidebar'"
                    :aria-expanded="!uiStore.sidebarCollapsed"
                    aria-controls="sidebar-menu"
                    @click="uiStore.toggleSidebar()"
                >
                    <i
                        class="ti"
                        :class="uiStore.sidebarCollapsed ? 'ti-chevron-right' : 'ti-chevron-left'"
                        aria-hidden="true"
                    ></i>
                </button>
            </div>
        </template>

        <template #right>
            <div class="pr-4 flex items-center">
                <ProfileMenu :user-name="user.subject" />
            </div>
        </template>
    </HL>
</template>

<style scoped lang="scss">
/* Above the sidebar's backdrop (899), so it stays bright and clickable, and below
   PrimeVue's overlays, which start at 1000 */
.topbar {
    position: relative;
    z-index: 900;
    background-color: var(--c-primary-600);
    padding: 5px 0;
    /* Paints the bar on to the right on a page wider than the window, so the sidebar
       backdrop does not show beside it after a sideways scroll. Adds no scroll width. */
    border-image: conic-gradient(var(--c-primary-600) 0 0) fill 0 / /0 300vw 0 0;
}

/* The block above the sidebar, always as wide as the sidebar (variables in App.vue).
   The fixed height keeps the top bar from changing when the name hides. */
.sidebar-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    width: var(--sidebar-width-expanded);
    height: 2.8rem;
    padding: 0 0.5rem 0 1.5rem;
    transition:
        width var(--sidebar-transition),
        padding var(--sidebar-transition);
}

.sidebar-head.collapsed {
    width: var(--sidebar-width-collapsed);
    padding: 0 4px;
}

/* Cuts the name off, instead of wrapping it, while the block grows */
.layout-topbar-logo {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-decoration: none;
    color: inherit;
}

.nav-menu {
    //background: transparent;
    border: none;
}

:deep(.p-menubar) {
    //background: transparent;
    border: none;
    padding: 0;
}

:deep(.p-menubar-root-list) {
    gap: 2rem;
}

.sidebar-toggle {
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 2rem;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--c-primary-50);
    cursor: pointer;
    transition: background-color 0.2s ease;
}

.sidebar-toggle:hover {
    background-color: var(--c-primary-400);
}

.sidebar-toggle:focus-visible {
    outline: 2px solid var(--c-focus-ring-color);
}

//:deep(.p-menubar .p-menuitem > .p-menuitem-link .p-menuitem-text),
//:deep(.p-menubar .p-menuitem > .p-menuitem-link) {
//    color: white !important;
//}

//:deep(.p-menuitem-link) {
//    padding: 0.5rem 0;
//}

//:deep(.p-menuitem-link:hover) {
//    background: transparent;
//    opacity: 0.8;
//}
</style>
