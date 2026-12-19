import { describe, it, expect, vi, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { VueQueryPlugin } from '@tanstack/vue-query'
import PrimeVue from 'primevue/config'
import { getBackupFiles } from '@/lib/api/Backup'
import { listExecutions, triggerTask } from '@/lib/api/Tasks'
import { createTestQueryClient } from '@/test/helpers'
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

describe('BackupRestoreView', () => {
    it('says that a failed backup can be incomplete and lists its file', async () => {
        const execution = { id: 'exec-1', task_name: 'backup', status: 'failed' }
        vi.mocked(triggerTask).mockResolvedValue('exec-1')
        vi.mocked(listExecutions).mockResolvedValue([execution] as never)
        vi.mocked(getBackupFiles).mockResolvedValue([])

        const wrapper = mount(BackupRestoreView, {
            global: {
                plugins: [
                    PrimeVue,
                    createPinia(),
                    [VueQueryPlugin, { queryClient: createTestQueryClient() }]
                ],
                directives: { tooltip: {} }
            }
        })
        await flushPromises()
        expect(wrapper.text()).toContain('No backup files found')

        const file = {
            id: 'a',
            filename: 'incomplete.zip',
            size: 10,
            modified: '2026-06-06T10:00:00Z'
        }
        vi.mocked(getBackupFiles).mockResolvedValue([file] as never)
        await wrapper.get('button[aria-label="Create Backup"]').trigger('click')

        await vi.waitFor(() =>
            expect(wrapper.text()).toContain(
                'Backup failed or is incomplete. Check the Tasks page for details.'
            )
        )
        await vi.waitFor(() => expect(wrapper.text()).toContain('incomplete.zip'))
    })
})
