<template>
    <div class="sidebar-wrapper" :class="{ narrow: uiStore.isNarrow }">
        <Transition name="fade">
            <div
                v-if="uiStore.sidebarOverPage"
                class="sidebar-backdrop"
                @click="uiStore.collapseSidebar()"
            ></div>
        </Transition>
        <div class="sidebar-panel" :class="{ collapsed: uiStore.sidebarCollapsed }">
            <ul class="menu-list" @click="onMenuClick">
                <!-- REPORTS SECTION -->
                <li class="menu-section">
                    <div class="menu-section-label">Reports</div>
                </li>
                <li>
                    <router-link
                        v-tooltip.right="entryTooltip('Reports: Overview')"
                        to="/reports/overview"
                        class="menu-item"
                    >
                        <i class="ti ti-home menu-icon"></i>
                        <span class="menu-label">Overview</span>
                    </router-link>
                </li>
                <li>
                    <router-link
                        v-tooltip.right="entryTooltip('Income/Expense')"
                        to="/reports/income-expense"
                        class="menu-item"
                    >
                        <i class="ti ti-arrows-down-up menu-icon"></i>
                        <span class="menu-label">Income/Expense</span>
                    </router-link>
                </li>
                <li v-if="settings.investmentInstruments">
                    <router-link
                        v-tooltip.right="entryTooltip('Investment Portfolio')"
                        to="/reports/investment"
                        class="menu-item"
                    >
                        <i class="ti ti-chart-pie menu-icon"></i>
                        <span class="menu-label">Investment Portfolio</span>
                    </router-link>
                </li>
                <li class="menu-spacer"></li>

                <!-- ACCOUNTS SECTION -->
                <li class="menu-section">
                    <div class="menu-section-label">Accounts</div>
                </li>
                <li>
                    <router-link
                        v-tooltip.right="entryTooltip('Accounts: Overview')"
                        to="/nav/accounts"
                        class="menu-item"
                    >
                        <i class="ti ti-building-bank menu-icon"></i>
                        <span class="menu-label">Overview</span>
                    </router-link>
                </li>
                <li class="menu-spacer only-collapsed"></li>

                <!-- TRANSACTIONS SECTION -->
                <li class="menu-section">
                    <div class="menu-section-label">Transactions</div>
                </li>
                <li>
                    <router-link
                        v-tooltip.right="entryTooltip('Transactions: All Accounts')"
                        to="/entries"
                        class="menu-item"
                    >
                        <i class="ti ti-layout-grid menu-icon"></i>
                        <span class="menu-label">All Accounts</span>
                    </router-link>
                </li>
                <li v-for="fav in favoriteAccounts" :key="'fav-' + fav.id">
                    <router-link
                        v-tooltip.right="entryTooltip(fav.name)"
                        :to="`/entries/${fav.id}`"
                        class="menu-item favorite-item"
                    >
                        <i :class="['ti', `ti-${fav.icon || 'wallet'}`, 'menu-icon']"></i>
                        <span class="menu-label">{{ fav.name }}</span>
                    </router-link>
                </li>

                <li class="menu-spacer"></li>

                <!-- MARKET DATA SECTION -->
                <li class="menu-section">
                    <div class="menu-section-label">Market Data</div>
                </li>
                <li>
                    <router-link
                        v-tooltip.right="entryTooltip('Currency Exchange')"
                        to="/market-data/currency-exchange"
                        class="menu-item"
                    >
                        <i class="ti ti-currency-dollar menu-icon"></i>
                        <span class="menu-label">Currency Exchange</span>
                    </router-link>
                </li>
                <li v-if="settings.investmentInstruments">
                    <router-link
                        v-tooltip.right="entryTooltip('Stock Market')"
                        to="/market-data/stock-market"
                        class="menu-item"
                    >
                        <i class="ti ti-chart-line menu-icon"></i>
                        <span class="menu-label">Stock Market</span>
                    </router-link>
                </li>

                <template
                    v-if="
                        settings.financialSimulator ||
                        settings.taxSimulator ||
                        settings.paperTrading ||
                        settings.pensionSimulator ||
                        settings.mortgageSimulator
                    "
                >
                    <li class="menu-spacer"></li>

                    <!-- TOOLS SECTION -->
                    <li class="menu-section">
                        <div class="menu-section-label">Tools</div>
                    </li>
                    <li v-if="settings.financialSimulator">
                        <router-link
                            v-tooltip.right="entryTooltip('Financial Simulator')"
                            to="/financial-simulator"
                            class="menu-item"
                        >
                            <i class="ti ti-calculator menu-icon"></i>
                            <span class="menu-label">Financial Simulator</span>
                        </router-link>
                    </li>
                    <li v-if="settings.taxSimulator">
                        <router-link
                            v-tooltip.right="entryTooltip('Tax Simulator')"
                            to="/tax-simulator"
                            class="menu-item"
                        >
                            <i class="ti ti-receipt-tax menu-icon"></i>
                            <span class="menu-label">Tax Simulator</span>
                        </router-link>
                    </li>
                    <li v-if="settings.paperTrading">
                        <router-link
                            v-tooltip.right="entryTooltip('Paper Trading')"
                            to="/paper-trading"
                            class="menu-item"
                        >
                            <i class="ti ti-test-pipe menu-icon"></i>
                            <span class="menu-label">Paper Trading</span>
                        </router-link>
                    </li>
                    <li v-if="settings.pensionSimulator">
                        <router-link
                            v-tooltip.right="entryTooltip('Pension Simulator')"
                            to="/pension-simulator"
                            class="menu-item"
                        >
                            <i class="ti ti-beach menu-icon"></i>
                            <span class="menu-label">Pension Simulator</span>
                        </router-link>
                    </li>
                    <li v-if="settings.mortgageSimulator">
                        <router-link
                            v-tooltip.right="entryTooltip('Mortgage Simulator')"
                            to="/mortgage-simulator"
                            class="menu-item"
                        >
                            <i class="ti ti-home-dollar menu-icon"></i>
                            <span class="menu-label">Mortgage Simulator</span>
                        </router-link>
                    </li>
                </template>
            </ul>
            <div v-if="settings.version && !uiStore.sidebarCollapsed" class="sidebar-footer">
                Version {{ settings.version }}
            </div>
        </div>
    </div>
</template>

<script setup>
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useUiStore } from '@/store/uiStore.js'
import { useAccounts } from '@/composables/useAccounts'
import { useSettingsStore } from '@/store/settingsStore.js'

const route = useRoute()
const uiStore = useUiStore()
const settings = useSettingsStore()
const { accounts } = useAccounts()

// Flat list of all favorited accounts across all providers
const favoriteAccounts = computed(() => {
    const list = accounts.value
    if (!list) return []
    return list.flatMap((provider) =>
        (provider.accounts || [])
            .filter((acc) => acc.favorite)
            .map((acc) => ({ ...acc, providerIcon: provider.icon }))
    )
})

// The icon column has no visible labels, so a hover names the entry.
const entryTooltip = (value) => ({ value, disabled: !uiStore.sidebarCollapsed })

// On narrow screens the expanded sidebar lies over the page. It closes after a route
// change, a click on an entry, a click outside (the backdrop), or Escape.
watch(
    () => route.fullPath,
    () => {
        if (uiStore.sidebarOverPage) {
            uiStore.collapseSidebar()
        }
    }
)

// A click on the current entry does not change the route.
const onMenuClick = (event) => {
    if (uiStore.sidebarOverPage && event.target.closest('a')) {
        uiStore.collapseSidebar()
    }
}

const onKeydown = (event) => {
    if (event.key === 'Escape') {
        uiStore.collapseSidebar()
    }
}

watch(
    () => uiStore.sidebarOverPage,
    (overPage, _, onCleanup) => {
        if (!overPage) return
        window.addEventListener('keydown', onKeydown)
        onCleanup(() => window.removeEventListener('keydown', onKeydown))
    },
    { immediate: true }
)
</script>

<style scoped>
/* The --sidebar-* variables are defined in App.vue; the top bar uses them too. */

/* The pages are 100% wide, so the sidebar must refuse to shrink */
.sidebar-wrapper {
    flex-shrink: 0;
}

/* Narrow screens: the page keeps its place beside the icon column, and the expanded
   panel overflows the wrapper, over the page. The panel stays in the flow, so a short
   page still grows to the panel's height. */
.sidebar-wrapper.narrow {
    width: var(--sidebar-width-collapsed);
}

/* Below PrimeVue's overlays, which start at 1000 */
.narrow .sidebar-panel {
    z-index: 900;
}

/* Fixed, because a page wider than the window can scroll sideways, out of a backdrop that
   is only as wide as .content. The top bar lies above it (TopBar.vue). */
.sidebar-backdrop {
    position: fixed;
    inset: 0;
    z-index: 899;
    background: var(--c-mask-background);
}

.fade-enter-active,
.fade-leave-active {
    transition: opacity var(--sidebar-transition);
}

.fade-enter-from,
.fade-leave-to {
    opacity: 0;
}

.sidebar-panel {
    position: relative;
    display: flex;
    flex-direction: column;
    height: 100%;
    width: var(--sidebar-width-expanded);
    background: var(--c-primary-500);
    border-right: 1px solid var(--c-primary-600);
    transition: width var(--sidebar-transition);
    /* The page scrolls, not the panel. "hidden" or "auto" would make the panel a
       scroll container, and the sticky footer would no longer follow the window. */
    overflow-x: clip;
    /* No bottom padding: it would hold the sticky footer above the panel's edge. */
    padding: 1rem 0 0;
}

.sidebar-panel.collapsed {
    width: var(--sidebar-width-collapsed);
}

.menu-list {
    list-style: none;
    padding: 0 0 1rem;
    margin: 0;
}

/* Stays at the bottom of the window while the page scrolls */
.sidebar-footer {
    position: sticky;
    bottom: 0;
    /* The full inner width from the start, so the text does not wrap while the panel grows */
    width: calc(var(--sidebar-width-expanded) - 1px);
    margin-top: auto;
    padding: 0.75rem 1.5rem;
    background: var(--c-primary-500);
    border-top: 1px solid var(--c-primary-400);
    color: var(--c-primary-100);
    font-size: 0.75rem;
    overflow-wrap: anywhere;
}

/* Section Labels */
.menu-section {
    height: 2.45rem;
    margin-top: 1.5rem;
    overflow: hidden;
    transition:
        height var(--sidebar-transition),
        margin-top var(--sidebar-transition),
        opacity var(--sidebar-transition);
}

.menu-section:first-child {
    margin-top: 0.5rem;
}

/* Hidden from sight only: at 1px, screen readers still read the section names */
.collapsed .menu-section {
    height: 1px;
    margin-top: 0;
    opacity: 0;
}

.menu-section-label {
    font-size: 0.75rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    white-space: nowrap;
    color: var(--c-primary-50);
    padding: 0.5rem 1.5rem;
}

/* Section Spacer */
.menu-spacer {
    height: 1px;
    margin: 1rem 1.5rem;
    background-color: var(--c-primary-400);
    transition:
        height var(--sidebar-transition),
        margin var(--sidebar-transition);
}

.menu-spacer.only-collapsed {
    height: 0;
    margin-block: 0;
}

.collapsed .menu-spacer {
    height: 1px;
    margin: 1rem 0.75rem;
}

/* Menu Items */
.menu-item {
    display: flex;
    align-items: center;
    padding: 0.75rem 1.5rem;
    color: white;
    text-decoration: none;
    cursor: pointer;
    transition:
        all 0.2s ease,
        padding var(--sidebar-transition);
    border-left: 3px solid transparent;
    /* Keeps a focused entry clear of the sticky footer, up to two lines of version text */
    scroll-margin-bottom: 4rem;
}

/* Centers the 1.25rem icon between the panel's edges, borders included */
.collapsed .menu-item {
    padding-left: calc((var(--sidebar-width-collapsed) - 1px - 1.25rem) / 2 - 3px);
    padding-right: 0;
}

.menu-item:hover {
    background-color: var(--c-primary-400);
    color: white;
}

.menu-item.router-link-active {
    background-color: var(--c-primary-300);
    color: var(--c-primary-900);
    font-weight: 600;
    border-left-color: var(--c-primary-50);
}

/* Submenu Items */
.submenu-item {
    padding-left: 3rem;
}

.menu-item-label {
    cursor: default;
}

.menu-submenu {
    list-style: none;
    padding: 0;
    margin: 0;
    overflow: hidden;
    transition: all 0.4s ease-in-out;
    background-color: var(--c-primary-500);
}

.menu-submenu .menu-submenu {
    background-color: var(--c-primary-600);
}

.menu-submenu .menu-submenu .submenu-item {
    padding-left: 4.5rem;
}

/* Icons */
.menu-icon {
    flex-shrink: 0;
    margin-right: 0.75rem;
    font-size: 1.35rem;
    line-height: 1 !important;
    color: var(--c-primary-50);
    transition: all 0.2s ease;
}

.menu-item:hover .menu-icon {
    color: white;
}

.menu-item.router-link-active .menu-icon {
    color: var(--c-primary-900);
}

/* The width is fixed at what an expanded row leaves after its borders (4px), paddings
   (3rem) and icon (2rem), so the text does not change while the panel's width does */
.menu-label {
    flex: none;
    width: calc(var(--sidebar-width-expanded) - 4px - 5rem);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.9375rem;
    transition: opacity var(--sidebar-transition);
}

/* Hidden from sight only, so the links keep their names */
.collapsed .menu-label {
    opacity: 0;
}

.menu-toggle {
    margin-left: auto;
    font-size: 0.875rem;
    transition: transform 0.3s ease;
    line-height: 1 !important;
    color: var(--c-primary-50);
}

.rotate-180 {
    transform: rotate(180deg);
}
</style>
