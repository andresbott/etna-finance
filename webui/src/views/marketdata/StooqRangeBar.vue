<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import Slider from 'primevue/slider'
import { useDateFormat } from '@/composables/useDateFormat'
import type { StooqPreview } from '@/lib/api/MarketData'
import {
    axisDays,
    barSegments,
    clampHandles,
    handlesToRange,
    importBounds,
    rangeToHandles,
    type Handles,
    type SegmentKind
} from '@/utils/stooqRange'

const props = defineProps<{ preview: StooqPreview }>()
/** The first and the last day of the import. Both are empty when nothing can be imported. */
const range = defineModel<[string, string]>({ required: true })

const { formatDate } = useDateFormat()

const LABELS: Record<SegmentKind, string> = {
    skipped: 'Skipped',
    import: 'To import',
    existing: 'Already present',
    blocked: 'Older than the retention'
}

const start = computed(() => range.value[0])
const end = computed(() => range.value[1])

const axis = computed(() => axisDays(props.preview))
const bounds = computed(() => importBounds(props.preview))

const blocks = computed(() =>
    barSegments(props.preview, start.value, end.value).map((s) => ({
        kind: s.kind,
        width: `${(s.days / axis.value.length) * 100}%`,
        title: `${LABELS[s.kind]}: ${formatDate(s.from)} – ${formatDate(s.to)}`
    }))
)

const handles = ref<Handles>([0, 0])
watch(
    [axis, start, end],
    () => {
        if (bounds.value) handles.value = rangeToHandles(axis.value, start.value, end.value)
    },
    { immediate: true }
)

// The end handle lies on top of the start handle where both overlap. There it can only move right,
// so the start handle goes on top when it has more room, or the mouse could free neither.
const startOnTop = computed(() => {
    if (!bounds.value) return false
    const [first, last] = rangeToHandles(axis.value, bounds.value.min, bounds.value.max)
    return handles.value[0] - first > last - handles.value[1]
})

// The slider keeps its own copy of the value and takes ours only when it gets a new array, so
// each move assigns one, also when the clamped handles did not change.
function moveHandles(next: number | number[]) {
    if (!bounds.value || !Array.isArray(next)) return
    handles.value = clampHandles(axis.value, bounds.value, handles.value, [next[0], next[1]])
    range.value = handlesToRange(axis.value, handles.value)
}
</script>

<template>
    <div class="range-bar">
        <div class="range-blocks">
            <div
                v-for="(block, i) in blocks"
                :key="i"
                class="range-block"
                :data-kind="block.kind"
                :style="{ width: block.width }"
                :title="block.title"
            ></div>
        </div>
        <template v-if="bounds">
            <Slider
                :model-value="handles"
                range
                :min="0"
                :max="axis.length"
                :pt="{
                    startHandler: {
                        'aria-label': 'First day to import',
                        'aria-valuetext': formatDate(start),
                        style: { zIndex: startOnTop ? 1 : 0 }
                    },
                    endHandler: {
                        'aria-label': 'Last day to import',
                        'aria-valuetext': formatDate(end)
                    }
                }"
                @update:model-value="moveHandles"
            />
            <div class="range-dates">
                <span>{{ formatDate(start) }}</span>
                <span>{{ formatDate(end) }}</span>
            </div>
        </template>
        <div class="range-legend">
            <span v-for="(label, kind) in LABELS" :key="kind" class="range-legend-item">
                <span class="range-swatch" :data-kind="kind"></span>
                {{ label }}
            </span>
        </div>
    </div>
</template>

<style scoped>
/* The handles are centred on their position, so the first and the last one need room at the
   sides. Bar and slider share the padding, which keeps the handles on the edges of the blocks. */
.range-bar {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0 0.75rem;
}

.range-blocks {
    display: flex;
    height: 1.5rem;
    border-radius: var(--c-border-radius-sm);
    overflow: hidden;
}

.range-block {
    flex: none;
}

[data-kind='skipped'] {
    background: var(--c-content-border-color);
}

[data-kind='import'] {
    background: var(--c-primary-color);
}

[data-kind='existing'] {
    background: var(--c-orange-500);
}

[data-kind='blocked'] {
    background: repeating-linear-gradient(
        45deg,
        var(--c-text-muted-color) 0 3px,
        var(--c-content-border-color) 3px 6px
    );
}

.range-dates {
    display: flex;
    justify-content: space-between;
    font-size: 0.9rem;
    font-weight: 600;
}

.range-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 1rem;
    font-size: 0.85rem;
    color: var(--c-text-muted-color);
}

.range-legend-item {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
}

.range-swatch {
    width: 0.75rem;
    height: 0.75rem;
    border-radius: 2px;
}
</style>
