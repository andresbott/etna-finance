<script setup lang="ts">
import { computed } from 'vue'
import Button from 'primevue/button'
import Checkbox from 'primevue/checkbox'
import InputText from 'primevue/inputtext'
import type { CategoryPattern } from '@/types/category'

const patterns = defineModel<CategoryPattern[]>({ required: true })
/** The add row. The parent owns it, so that a save can include a pattern that is not added yet. */
const draft = defineModel<CategoryPattern>('draft', { required: true })

const canAdd = computed(() => draft.value.pattern.trim() !== '')

function update(index: number, change: Partial<CategoryPattern>) {
    patterns.value = patterns.value.map((p, i) => (i === index ? { ...p, ...change } : p))
}

function remove(index: number) {
    patterns.value = patterns.value.filter((_, i) => i !== index)
}

function add() {
    if (!canAdd.value) return
    patterns.value = [
        ...patterns.value,
        { pattern: draft.value.pattern.trim(), isRegex: draft.value.isRegex }
    ]
    draft.value = { pattern: '', isRegex: false }
}
</script>

<template>
    <div class="flex flex-column gap-2">
        <p class="text-color-secondary text-sm m-0 mb-2">
            A transaction gets this category when its description matches one of the patterns.
        </p>
        <div v-for="(p, index) in patterns" :key="index" class="pattern-row">
            <InputText
                :model-value="p.pattern"
                aria-label="Pattern"
                class="pattern-text"
                size="small"
                @update:model-value="update(index, { pattern: $event ?? '' })"
            />
            <label class="regex-label">
                <Checkbox
                    :model-value="p.isRegex"
                    binary
                    aria-label="Pattern is a regex"
                    @update:model-value="update(index, { isRegex: $event })"
                />
                Regex
            </label>
            <Button
                v-tooltip.top="'Remove pattern'"
                aria-label="Remove pattern"
                icon="ti ti-x"
                severity="danger"
                text
                rounded
                size="small"
                class="row-action"
                @click="remove(index)"
            />
        </div>
        <div v-if="patterns.length === 0" class="text-color-secondary text-sm">
            No patterns yet. Add one below.
        </div>
        <div class="pattern-row pattern-row--new">
            <InputText
                :model-value="draft.pattern"
                aria-label="New pattern"
                placeholder="e.g., AMAZON or .*amazon.*"
                class="pattern-text"
                size="small"
                @update:model-value="draft = { ...draft, pattern: $event ?? '' }"
                @keydown.enter="add"
            />
            <label class="regex-label">
                <Checkbox
                    :model-value="draft.isRegex"
                    binary
                    aria-label="New pattern is a regex"
                    @update:model-value="draft = { ...draft, isRegex: $event }"
                />
                Regex
            </label>
            <Button
                label="Add"
                icon="ti ti-plus"
                outlined
                size="small"
                class="row-action"
                :disabled="!canAdd"
                @click="add"
            />
        </div>
    </div>
</template>

<style scoped>
.pattern-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
}

.pattern-row--new {
    margin-top: 0.5rem;
    padding-top: 1rem;
    border-top: 1px solid var(--c-content-border-color);
}

.pattern-text {
    flex: 1;
    min-width: 0;
    font-family: monospace;
}

.regex-label {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.875rem;
}

.row-action {
    flex-shrink: 0;
}
</style>
