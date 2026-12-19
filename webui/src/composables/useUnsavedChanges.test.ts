import { describe, it, expect } from 'vitest'
import { reactive } from 'vue'
import { useUnsavedChanges } from './useUnsavedChanges'

function setup() {
    const state = reactive({ name: 'Case', mortgages: [{ rate: 1.5 }] })
    const tracker = useUnsavedChanges(() => state)
    return { state, ...tracker }
}

describe('useUnsavedChanges', () => {
    it('has no changes until the state is first marked saved', () => {
        // A case that failed to load has nothing to lose
        const { state, isDirty } = setup()
        state.name = 'Other'
        expect(isDirty.value).toBe(false)
    })

    it('has changes once the state differs from what was saved, even deep inside it', () => {
        const { state, isDirty, markSaved } = setup()
        markSaved()
        expect(isDirty.value).toBe(false)
        state.mortgages[0].rate = 2
        expect(isDirty.value).toBe(true)
    })

    it('has no changes when a change is undone', () => {
        const { state, isDirty, markSaved } = setup()
        markSaved()
        state.name = 'Other'
        state.name = 'Case'
        expect(isDirty.value).toBe(false)
    })

    it('has no changes once the changed state is marked saved', () => {
        const { state, isDirty, markSaved } = setup()
        markSaved()
        state.name = 'Other'
        markSaved()
        expect(isDirty.value).toBe(false)
    })
})
