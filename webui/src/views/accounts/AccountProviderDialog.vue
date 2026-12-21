<script setup>
import { ref, watch } from 'vue'
import Dialog from 'primevue/dialog'
import InputText from 'primevue/inputtext'
import Button from 'primevue/button'
import { Form } from '@primevue/forms'
import Message from 'primevue/message'
import { zodResolver } from '@primevue/forms/resolvers/zod'
import { z } from 'zod'
import { useAccounts } from '@/composables/useAccounts'
import { getApiErrorMessage } from '@/utils/apiError'
import IconSelect from '@/components/common/IconSelect.vue'

const { createAccountProvider, updateAccountProvider, isCreating, isUpdating } = useAccounts()
const backendError = ref('')

const props = defineProps({
    isEdit: { type: Boolean, default: false },
    providerId: { type: Number, default: null },
    name: { type: String, default: '' },
    description: { type: String, default: '' },
    icon: { type: String, default: 'building-bank' },
    visible: { type: Boolean, default: false }
})

const emit = defineEmits(['update:visible'])
watch(
    () => props.visible,
    (v) => {
        if (!v) backendError.value = ''
    }
)

// Separate ref for icon since it's not managed by the Form
const selectedIcon = ref(props.icon)

const formValues = ref({
    providerId: props.providerId,
    name: props.name,
    description: props.description
})

// Watch props to update form values when editing
watch(props, (newProps) => {
    formValues.value = { ...newProps }
    selectedIcon.value = newProps.icon || 'building-bank'
})

const resolver = ref(
    zodResolver(
        z.object({
            name: z.string().min(1, { message: 'Name is required' }),
            description: z.string().optional()
        })
    )
)

const onFormSubmit = async (e) => {
    if (e.valid) {
        const formData = {
            ...e.values,
            icon: selectedIcon.value,
            providerId: props.providerId
        }

        backendError.value = ''
        if (props.isEdit) {
            try {
                await updateAccountProvider({
                    id: formData.providerId,
                    name: formData.name,
                    description: formData.description,
                    icon: formData.icon
                })
                emit('update:visible', false)
            } catch (error) {
                backendError.value = getApiErrorMessage(error)
                console.error('Failed to update account provider:', error)
            }
        } else {
            try {
                await createAccountProvider({
                    name: formData.name,
                    description: formData.description,
                    icon: formData.icon
                })
                emit('update:visible', false)
            } catch (error) {
                backendError.value = getApiErrorMessage(error)
                console.error('Failed to create account provider:', error)
            }
        }
    }
}
</script>

<template>
    <Dialog
        :visible="visible"
        :draggable="false"
        modal
        :header="isEdit ? 'Edit Account Provider' : 'Add New Account Provider'"
        class="entry-dialog"
        @update:visible="$emit('update:visible', $event)"
    >
        <Message v-if="backendError" severity="error" :closable="false" class="mb-2 mx-3 mt-2">{{
            backendError
        }}</Message>
        <Form
            v-slot="$form"
            :resolver="resolver"
            :initial-values="formValues"
            :validate-on-value-update="false"
            :validate-on-blur="true"
            @submit="onFormSubmit"
        >
            <div v-focustrap class="flex flex-column gap-3">
                <div>
                    <label for="name" class="form-label">Name</label>
                    <InputText name="name" placeholder="Provider Name" />
                    <Message v-if="$form.name?.invalid" severity="error" size="small">{{
                        $form.name.error?.message
                    }}</Message>
                </div>
                <div>
                    <label for="description" class="form-label">Description</label>
                    <InputText name="description" placeholder="Description" />
                    <Message v-if="$form.description?.invalid" severity="error" size="small">{{
                        $form.description.error?.message
                    }}</Message>
                </div>
                <div>
                    <label for="icon" class="form-label">Icon</label>
                    <IconSelect v-model="selectedIcon" />
                </div>
                <div class="flex justify-content-end gap-2">
                    <Button
                        type="submit"
                        :label="isEdit ? 'Update' : 'Create'"
                        :loading="isCreating || isUpdating"
                    />
                    <Button
                        label="Cancel"
                        severity="secondary"
                        text
                        @click="$emit('update:visible', false)"
                    />
                </div>
            </div>
        </Form>
    </Dialog>
</template>
