<script setup lang="ts">
import { RouterView } from 'vue-router'
import { ResponsiveHorizontal } from '@/components/layout'
import { ref } from 'vue'
import SettingsNavSidebar from '@/components/settings/SettingsNavSidebar.vue'

const leftSidebarCollapsed = ref(true)
</script>

<template>
    <ResponsiveHorizontal :left-sidebar-collapsed="leftSidebarCollapsed">
        <template #default>
            <div class="p-3">
                <div class="grid">
                    <!-- Left panel -->
                    <div class="col-12 md:col-3">
                        <SettingsNavSidebar />
                    </div>

                    <!-- Right content panel -->
                    <div class="col-12 md:col-9">
                        <RouterView />
                    </div>
                </div>
            </div>
        </template>
    </ResponsiveHorizontal>
</template>
