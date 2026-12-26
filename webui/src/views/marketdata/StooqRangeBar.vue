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

// The bar has three parts, cut at the handles: before the range, the range, and after it. The
// minimum width of a small block takes room only from its own part, so the cuts stay at the handles.
// A part that is too small for its blocks grows to one side: the outer parts away from the range,
// and the range over the larger half of the bar.
const parts = computed(() => {
    const total = axis.value.length
    const [first, last] = bounds.value
        ? rangeToHandles(axis.value, start.value, end.value)
        : [total, total]
    const percent = (days: number) => `${(days / total) * 100}%`

    return [
        { name: 'before', from: 0, to: first, growsLeft: true },
        { name: 'range', from: first, to: last, growsLeft: first > total / 2 },
        { name: 'after', from: last, to: total, growsLeft: false }
    ]
        .filter((p) => p.to > p.from)
        .map((p) => {
            const days = axis.value.slice(p.from, p.to)
            const blocks = barSegments(props.preview, start.value, end.value, days)
            return {
                name: p.name,
                blocks: blocks.map((s) => ({
                    kind: s.kind,
                    days: s.days,
                    title: `${LABELS[s.kind]}: ${formatDate(s.from)} – ${formatDate(s.to)}`
                })),
                style: {
                    '--blocks': blocks.length,
                    width: percent(days.length),
                    ...(p.growsLeft ? { right: percent(total - p.to) } : { left: percent(p.from) })
                }
            }
        })
})

const handles = ref<Handles>([0, 0])
watch(
    [axis, start, end],
    () => {
        if (bounds.value) handles.value = rangeToHandles(axis.value, start.value, end.value)
    },
    { immediate: true }
)

// Where both handles overlap, the mouse gets only the one on top. That is the last moved one, which
// can go back. A handle at its own end of the range has no room there, so the other one goes on top.
const startMovedLast = ref(false)
const startOnTop = computed(() => {
    if (!bounds.value) return false
    const [first, last] = rangeToHandles(axis.value, bounds.value.min, bounds.value.max)
    if (handles.value[0] === first) return false
    return handles.value[1] === last || startMovedLast.value
})

// The slider keeps its own copy of the value and takes ours only when it gets a new array, so
// each move assigns one, also when the clamped handles did not change.
function moveHandles(next: number | number[]) {
    if (!bounds.value || !Array.isArray(next)) return
    const [start, end] = handles.value
    handles.value = clampHandles(axis.value, bounds.value, handles.value, [next[0], next[1]])
    if (handles.value[0] !== start) startMovedLast.value = true
    else if (handles.value[1] !== end) startMovedLast.value = false
    range.value = handlesToRange(axis.value, handles.value)
}
</script>

<template>
    <div class="range-bar">
        <div class="range-blocks">
            <div
                v-for="part in parts"
                :key="part.name"
                class="range-part"
                :data-part="part.name"
                :style="part.style"
            >
                <div
                    v-for="(block, i) in part.blocks"
                    :key="i"
                    class="range-block"
                    :data-kind="block.kind"
                    :style="{ flexGrow: block.days }"
                    :title="block.title"
                ></div>
            </div>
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
    position: relative;
    height: 1.5rem;
}

/* A small part at an end of the bar grows into the padding of the bar, and not further. */
.range-part {
    position: absolute;
    top: 0;
    bottom: 0;
    display: flex;
    min-width: min(calc(var(--blocks) * 3px), 0.75rem);
    overflow: hidden;
}

/* The outer parts round the corners, because a small one can be wider than its place in the bar. */
.range-part:first-child {
    border-top-left-radius: var(--c-border-radius-sm);
    border-bottom-left-radius: var(--c-border-radius-sm);
}

.range-part:last-child {
    border-top-right-radius: var(--c-border-radius-sm);
    border-bottom-right-radius: var(--c-border-radius-sm);
}

/* The range grows only so far that it can be seen, because both handles are at its edges. */
.range-part[data-part='range'] {
    z-index: 1;
    min-width: 3px;
}

/* With many blocks, half of the part is still shared by days, and the blocks never overflow it. */
.range-block {
    flex: 1 1 0;
    min-width: min(3px, calc(50% / var(--blocks)));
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
