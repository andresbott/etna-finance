import { computed, ref } from 'vue'
import { defineStore } from 'pinia'

// Below this width the expanded sidebar lies over the page instead of beside it.
const WIDE_MIN_WIDTH = 1024

const isNarrowWindow = () => window.innerWidth < WIDE_MIN_WIDTH

export const useUiStore = defineStore('ui', () => {
    const isNarrow = ref(isNarrowWindow())

    // Wide and narrow screens keep separate states, so a visit to a narrow width
    // does not change the choice made on the wide one.
    const expandedOnWide = ref(true)
    const expandedOnNarrow = ref(false)

    const sidebarCollapsed = computed(() =>
        isNarrow.value ? !expandedOnNarrow.value : !expandedOnWide.value
    )

    // True while the expanded sidebar covers the page, which only happens on narrow screens.
    const sidebarOverPage = computed(() => isNarrow.value && !sidebarCollapsed.value)

    const setExpanded = (expanded: boolean) => {
        const state = isNarrow.value ? expandedOnNarrow : expandedOnWide
        state.value = expanded
    }

    const expandSidebar = () => setExpanded(true)
    const collapseSidebar = () => setExpanded(false)
    const toggleSidebar = () => setExpanded(sidebarCollapsed.value)

    const syncWidth = () => {
        isNarrow.value = isNarrowWindow()
        expandedOnNarrow.value = false
    }

    const onResize = () => {
        if (isNarrowWindow() !== isNarrow.value) {
            syncWidth()
        }
    }

    const initUi = () => {
        syncWidth()
        window.addEventListener('resize', onResize)
    }

    const cleanupUi = () => {
        window.removeEventListener('resize', onResize)
    }

    return {
        isNarrow,
        sidebarCollapsed,
        sidebarOverPage,
        expandSidebar,
        collapseSidebar,
        toggleSidebar,
        initUi,
        cleanupUi
    }
})
