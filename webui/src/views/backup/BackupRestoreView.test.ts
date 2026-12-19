import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import Button from 'primevue/button'
import { getBackupFiles, restoreBackup, restoreBackupFromExisting } from '@/lib/api/Backup'
import { listExecutions, triggerTask } from '@/lib/api/Tasks'
import { createTestQueryClient } from '@/test/helpers'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import FileInput from '@/components/common/FileInput.vue'
import BackupRestoreView from './BackupRestoreView.vue'

vi.mock('@/lib/api/Backup', () => ({
    getBackupFiles: vi.fn(),
    deleteBackupFile: vi.fn(),
    restoreBackup: vi.fn(),
    restoreBackupFromExisting: vi.fn(),
    downloadBackupFile: vi.fn()
}))

vi.mock('@/lib/api/Tasks', () => ({
    listExecutions: vi.fn(),
    triggerTask: vi.fn()
}))

enableAutoUnmount(afterEach)

function mountView() {
    return mount(BackupRestoreView, {
        global: {
            plugins: [
                PrimeVue,
                createPinia(),
                [VueQueryPlugin, { queryClient: createTestQueryClient() }]
            ],
            directives: { tooltip: {} }
        }
    })
}

const backupFile = {
    id: 'a',
    filename: 'incomplete.zip',
    size: 10,
    modified: '2026-06-06T10:00:00Z'
}

// The server answers with plain text
const reason = 'failed to restore backup: invalid backup file: accounts.json: not found in zip'
const refused = Object.assign(new Error('Request failed with status code 400'), {
    response: { status: 400, data: reason + '\n' }
})

describe('BackupRestoreView', () => {
    it('says that a failed backup can be incomplete and lists its file', async () => {
        const execution = { id: 'exec-1', task_name: 'backup', status: 'failed' }
        vi.mocked(triggerTask).mockResolvedValue('exec-1')
        vi.mocked(listExecutions).mockResolvedValue([execution] as never)
        vi.mocked(getBackupFiles).mockResolvedValue([])

        const wrapper = mountView()
        await flushPromises()
        expect(wrapper.text()).toContain('No backup files found')

        vi.mocked(getBackupFiles).mockResolvedValue([backupFile])
        await wrapper.get('button[aria-label="Create Backup"]').trigger('click')

        await vi.waitFor(() =>
            expect(wrapper.text()).toContain(
                'Backup failed or is incomplete. Check the Tasks page for details.'
            )
        )
        await vi.waitFor(() => expect(wrapper.text()).toContain('incomplete.zip'))
    })

    it('shows why the server refuses to restore a backup of the list', async () => {
        vi.mocked(listExecutions).mockResolvedValue([])
        vi.mocked(getBackupFiles).mockResolvedValue([backupFile])
        vi.mocked(restoreBackupFromExisting).mockRejectedValue(refused)

        const wrapper = mountView()
        await vi.waitFor(() => expect(wrapper.find('button .ti-rotate').exists()).toBe(true))
        await wrapper.get('button:has(.ti-rotate)').trigger('click')
        const dialog = wrapper
            .findAllComponents(ConfirmDialog)
            .find((d) => d.props('title') === 'Restore Backup')
        dialog?.vm.$emit('confirm')
        await flushPromises()

        expect(restoreBackupFromExisting).toHaveBeenCalledWith('a')
        expect(wrapper.text()).toContain('Failed to restore backup: ' + reason)
    })

    it('shows why the server refuses to restore an uploaded backup', async () => {
        vi.mocked(listExecutions).mockResolvedValue([])
        vi.mocked(getBackupFiles).mockResolvedValue([])
        vi.mocked(restoreBackup).mockRejectedValue(refused)

        const wrapper = mountView()
        await flushPromises()
        await wrapper.get('button[aria-label="Upload & Restore"]').trigger('click')
        const file = new File(['x'], 'damaged.zip')
        wrapper.getComponent(FileInput).vm.$emit('update:modelValue', file)
        await flushPromises()
        const button = wrapper.findAllComponents(Button).find((b) => b.props('label') === 'Restore')
        await button?.trigger('click')
        await flushPromises()

        expect(vi.mocked(restoreBackup).mock.calls[0]?.[0]).toBe(file)
        expect(wrapper.text()).toContain('Failed to restore data: ' + reason)
    })
})
