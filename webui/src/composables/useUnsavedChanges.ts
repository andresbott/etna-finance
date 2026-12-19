import { computed, ref } from 'vue'

// Whether what a page shows differs from what it last loaded or saved. current returns the state
// to compare; call markSaved after loading it and after each save. Until the first markSaved there
// is nothing to lose, e.g. when loading failed.
export function useUnsavedChanges(current: () => unknown) {
    const saved = ref<string | null>(null)
    const isDirty = computed(
        () => saved.value !== null && JSON.stringify(current()) !== saved.value
    )

    function markSaved() {
        saved.value = JSON.stringify(current())
    }

    return { isDirty, markSaved }
}
