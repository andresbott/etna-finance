<script setup lang="ts">
/**
 * Category add/edit dialog, with the patterns of the category in a second tab. It saves both in one request, and stays
 * open with the input when the request fails.
 */
import { computed, ref, watch } from 'vue'
import Button from 'primevue/button'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Message from 'primevue/message'
import Tab from 'primevue/tab'
import TabList from 'primevue/tablist'
import TabPanel from 'primevue/tabpanel'
import TabPanels from 'primevue/tabpanels'
import Tabs from 'primevue/tabs'
import CategorySelect from '@/components/common/CategorySelect.vue'
import IconSelect from '@/components/common/IconSelect.vue'
import { useCategories } from '@/composables/useCategories'
import type { Category, CategoryPattern } from '@/types/category'
import { getApiErrorMessage } from '@/utils/apiError'
import PatternList from './PatternList.vue'

const props = withDefaults(
    defineProps<{
        type: 'income' | 'expense'
        /** The category to edit. Without it, the dialog creates one. */
        category?: Category | null
        /** The parent of a new category. */
        parentId?: number
    }>(),
    { category: null, parentId: 0 }
)
const visible = defineModel<boolean>('visible', { required: true })

/** The server answers with this status when a pattern is invalid. */
const INVALID_PATTERN = 422

const { createIncomeCategory, updateIncomeMutation, createExpenseMutation, updateExpenseMutation } =
    useCategories()

const emptyPattern = (): CategoryPattern => ({ pattern: '', isRegex: false })

const activeTab = ref('basic')
const form = ref({ name: '', description: '', icon: 'tag', parentId: 0 })
const patterns = ref<CategoryPattern[]>([])
const draft = ref(emptyPattern())
const error = ref('')
const isSaving = ref(false)

const title = computed(() => {
    const action = props.category ? 'Edit' : 'Add New'
    return `${action} ${props.type === 'income' ? 'Income' : 'Expense'} Category`
})

watch(
    visible,
    (isVisible) => {
        if (!isVisible) return
        const { category } = props
        form.value = {
            name: category?.name ?? '',
            description: category?.description ?? '',
            icon: category?.icon || 'tag',
            parentId: (category ? category.parentId : props.parentId) ?? 0
        }
        patterns.value = (category?.patterns ?? []).map((p) => ({ ...p }))
        draft.value = emptyPattern()
        activeTab.value = 'basic'
        error.value = ''
    },
    { immediate: true }
)

function send() {
    const payload = {
        name: form.value.name,
        description: form.value.description || undefined,
        icon: form.value.icon || 'tag',
        parentId: form.value.parentId,
        // The text of the add row counts too, and a cleared pattern is a removed one
        patterns: [...patterns.value, draft.value]
            .map((p) => ({ ...p, pattern: p.pattern.trim() }))
            .filter((p) => p.pattern !== '')
    }
    const isIncome = props.type === 'income'
    if (props.category) {
        const update = isIncome ? updateIncomeMutation : updateExpenseMutation
        return update.mutateAsync({ id: props.category.id, payload })
    }
    const create = isIncome ? createIncomeCategory : createExpenseMutation
    return create.mutateAsync(payload)
}

async function save() {
    error.value = ''
    isSaving.value = true
    try {
        await send()
        visible.value = false
    } catch (err) {
        error.value = getApiErrorMessage(err)
        const status = (err as { response?: { status?: number } }).response?.status
        if (status === INVALID_PATTERN) activeTab.value = 'rules'
    } finally {
        isSaving.value = false
    }
}
</script>

<template>
    <Dialog
        v-model:visible="visible"
        modal
        :header="title"
        :draggable="false"
        :closable="!isSaving"
        :close-on-escape="!isSaving"
        class="entry-dialog entry-dialog--wide"
    >
        <Tabs v-model:value="activeTab">
            <TabList>
                <Tab value="basic">Basic</Tab>
                <Tab value="rules">Rules</Tab>
            </TabList>
            <TabPanels class="px-0">
                <TabPanel value="basic">
                    <div class="field">
                        <label for="category-name" class="form-label">Name</label>
                        <InputText id="category-name" v-model="form.name" />
                    </div>
                    <div class="field">
                        <label for="category-description" class="form-label">Description</label>
                        <InputText id="category-description" v-model="form.description" />
                    </div>
                    <div class="field">
                        <label for="category-icon" class="form-label">Icon</label>
                        <IconSelect v-model="form.icon" />
                    </div>
                    <CategorySelect v-if="category" v-model="form.parentId" :type="type" />
                </TabPanel>
                <TabPanel value="rules">
                    <PatternList v-model="patterns" v-model:draft="draft" />
                </TabPanel>
            </TabPanels>
        </Tabs>

        <Message v-if="error" severity="error" :closable="false">{{ error }}</Message>

        <template #footer>
            <Button
                label="Save"
                icon="ti ti-check"
                :disabled="!form.name || isSaving"
                :loading="isSaving"
                @click="save"
            />
            <Button
                label="Cancel"
                icon="ti ti-x"
                text
                :disabled="isSaving"
                @click="visible = false"
            />
        </template>
    </Dialog>
</template>
