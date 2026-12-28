<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import Button from 'primevue/button'
import Column from 'primevue/column'
import Message from 'primevue/message'
import Tag from 'primevue/tag'
import TreeTable, { type TreeTableExpandedKeys } from 'primevue/treetable'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { useCategories } from '@/composables/useCategories'
import { useCategoryTree } from '@/composables/useCategoryTree'
import type { Category } from '@/types/category'
import { getApiErrorMessage } from '@/utils/apiError'
import type { TableTreeNode } from '@/utils/convertToTree'
import CategoryDialog from './dialogs/CategoryDialog.vue'

const props = defineProps<{ type: 'income' | 'expense' }>()

const route = useRoute()
const router = useRouter()
const { incomeCategories, expenseCategories, deleteIncomeMutation, deleteExpenseMutation } =
    useCategories()
const { IncomeTreeData, ExpenseTreeData } = useCategoryTree()

/* --- State of the list --- */
const query = computed(() => (props.type === 'income' ? incomeCategories : expenseCategories))
const isPending = computed(() => query.value.isPending.value)
const loadError = computed(() => query.value.error.value)
// After a failed refetch, the table keeps the categories of the last answer
const hasTable = computed(() => !loadError.value || query.value.data.value !== undefined)

const nodes = computed(() =>
    props.type === 'income' ? IncomeTreeData.value : ExpenseTreeData.value
)

/* --- Tree --- */
const expandedKeys = ref<TreeTableExpandedKeys>({})

function expandAll(list: TableTreeNode<Category>[]): TreeTableExpandedKeys {
    const expanded: TreeTableExpandedKeys = {}
    for (const node of list) {
        if (node.children?.length) {
            expanded[node.key] = true
            Object.assign(expanded, expandAll(node.children))
        }
    }
    return expanded
}

watch(nodes, (list) => (expandedKeys.value = expandAll(list)), { immediate: true })

/* --- Add and edit --- */
const dialogVisible = ref(false)
const editedCategory = ref<Category | null>(null)
const newParentId = ref(0)

function openAdd(parentId: number) {
    editedCategory.value = null
    newParentId.value = parentId
    dialogVisible.value = true
}

function openEdit(category: Category) {
    editedCategory.value = category
    dialogVisible.value = true
}

/* --- Delete --- */
const deletedCategory = ref<Category | null>(null)
const deleteError = ref<string | null>(null)
const isDeleting = ref(false)

function openDelete(category: Category) {
    deleteError.value = null
    deletedCategory.value = category
}

async function confirmDelete() {
    if (!deletedCategory.value) return
    const mutation = props.type === 'income' ? deleteIncomeMutation : deleteExpenseMutation
    deleteError.value = null
    isDeleting.value = true
    try {
        await mutation.mutateAsync(deletedCategory.value.id)
        deletedCategory.value = null
    } catch (err) {
        deleteError.value = getApiErrorMessage(err)
    } finally {
        isDeleting.value = false
    }
}
</script>

<template>
    <div>
        <Message v-if="loadError" severity="error" :closable="false" class="mb-3">
            <div class="flex align-items-center gap-2 flex-wrap">
                <i class="ti ti-alert-triangle"></i>
                <span>Failed to load categories: {{ getApiErrorMessage(loadError) }}</span>
                <Button
                    label="Retry"
                    icon="ti ti-refresh"
                    text
                    size="small"
                    @click="query.refetch()"
                />
            </div>
        </Message>

        <TreeTable
            v-if="hasTable"
            :value="nodes"
            :expanded-keys="expandedKeys"
            :loading="isPending"
        >
            <Column field="name" header="Name" expander>
                <template #body="{ node }">
                    <span class="inline-flex align-items-center gap-2">
                        <i :class="['ti', `ti-${node.data.icon || 'tag'}`]"></i>
                        <span v-tooltip.top="node.data.description" class="category-name">{{
                            node.data.name
                        }}</span>
                        <Tag
                            v-if="node.data.patterns.length > 0"
                            v-tooltip.top="'Number of patterns'"
                            :value="String(node.data.patterns.length)"
                            severity="secondary"
                        />
                    </span>
                </template>
            </Column>
            <Column style="width: 13rem">
                <template #header>
                    <div class="flex gap-1 justify-content-end w-full">
                        <Button
                            label="Add"
                            aria-label="Add category"
                            icon="ti ti-plus"
                            class="white-space-nowrap flex-shrink-0"
                            @click="openAdd(0)"
                        />
                    </div>
                </template>
                <template #body="{ node }">
                    <div class="flex gap-1 justify-content-end w-full">
                        <Button
                            aria-label="Add subcategory"
                            icon="ti ti-plus"
                            text
                            rounded
                            class="p-1"
                            @click="openAdd(node.data.id)"
                        />
                        <Button
                            aria-label="Edit category"
                            icon="ti ti-pencil"
                            text
                            rounded
                            class="p-1"
                            @click="openEdit(node.data)"
                        />
                        <Button
                            v-tooltip.top="'Re-apply rules of this category'"
                            aria-label="Re-apply rules of this category"
                            icon="ti ti-refresh"
                            text
                            rounded
                            class="p-1"
                            :disabled="node.data.patterns.length === 0"
                            @click="
                                router.push({
                                    name: 'reapply-rules',
                                    query: {
                                        categoryId: node.data.id,
                                        redirect: route.fullPath
                                    }
                                })
                            "
                        />
                        <Button
                            aria-label="Delete category"
                            icon="ti ti-trash"
                            text
                            rounded
                            severity="danger"
                            class="p-1"
                            @click="openDelete(node.data)"
                        />
                    </div>
                </template>
            </Column>
        </TreeTable>

        <CategoryDialog
            v-model:visible="dialogVisible"
            :type="type"
            :category="editedCategory"
            :parent-id="newParentId"
        />

        <ConfirmDialog
            v-if="deletedCategory"
            :visible="true"
            :name="deletedCategory.name"
            title="Delete Category"
            message="Are you sure you want to delete this category with its subcategories and patterns?"
            :error="deleteError ?? undefined"
            :loading="isDeleting"
            @update:visible="deletedCategory = null"
            @confirm="confirmDelete"
        />
    </div>
</template>
