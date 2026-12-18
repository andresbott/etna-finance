<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import Menu from 'primevue/menu'
import type { MenuItem } from 'primevue/menuitem'

// The round button at the right end of the top bar. It opens a menu with the
// user name and the links that are not part of the left bar.
const props = defineProps<{
    userName: string
}>()

const items: MenuItem[] = [
    { label: 'Settings', icon: 'ti ti-settings', route: '/settings' },
    { label: 'Documentation', icon: 'ti ti-book', route: '/docs' }
]

const route = useRoute()
const menu = ref<InstanceType<typeof Menu>>()
const isOpen = ref(false)

const initial = computed(() => [...props.userName][0]?.toUpperCase() ?? '?')

// True on the pages that the menu links to, and on the pages below them.
const isActive = computed(() =>
    items.some((item) => route.path === item.route || route.path.startsWith(`${item.route}/`))
)
</script>

<template>
    <button
        type="button"
        class="profile-button"
        :class="{ active: isActive }"
        aria-haspopup="menu"
        aria-controls="profile-menu"
        :aria-expanded="isOpen"
        :aria-label="`Profile: ${userName}`"
        :title="userName"
        @click="menu?.toggle($event)"
    >
        {{ initial }}
    </button>
    <Menu
        id="profile-menu"
        ref="menu"
        :model="items"
        popup
        aria-label="Profile"
        @show="isOpen = true"
        @hide="isOpen = false"
    >
        <template #start>
            <div class="profile-name">{{ userName }}</div>
        </template>
        <template #item="{ item, props: itemProps }">
            <router-link v-slot="{ href, navigate }" :to="item.route" custom>
                <a :href="href" v-bind="itemProps.action" @click="navigate">
                    <span v-bind="itemProps.icon" aria-hidden="true" />
                    <span v-bind="itemProps.label">{{ item.label }}</span>
                </a>
            </router-link>
        </template>
    </Menu>
</template>

<style scoped>
.profile-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    height: 2.25rem;
    padding: 0;
    border: 1px solid var(--c-primary-300);
    border-radius: 50%;
    background-color: var(--c-primary-500);
    color: var(--c-primary-50);
    font-family: inherit;
    font-size: 1rem;
    font-weight: 600;
    line-height: 1;
    cursor: pointer;
    transition: all 0.2s ease;
}

.profile-button:hover {
    background-color: var(--c-primary-400);
    color: white;
}

/* The same look as the active entry of the left bar. */
.profile-button.active {
    background-color: var(--c-primary-300);
    border-color: var(--c-primary-50);
    color: var(--c-primary-900);
}

.profile-button:focus-visible {
    outline: 2px solid var(--c-focus-ring-color);
    outline-offset: 2px;
}

.profile-name {
    max-width: 16rem;
    padding: 0.5rem 1rem;
    border-bottom: 1px solid var(--c-content-border-color);
    font-weight: 600;
    overflow-wrap: anywhere;
}
</style>
