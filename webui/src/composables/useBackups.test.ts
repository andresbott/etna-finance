import { describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { getSettings } from '@/lib/api/Settings'
import { renderComposable } from '@/test/helpers'
import { useSettingsStore } from '@/store/settingsStore'
import { useBackups } from './useBackups'

vi.mock('@/lib/api/Backup', () => ({
    getBackupFiles: vi.fn().mockResolvedValue([]),
    restoreBackup: vi.fn().mockResolvedValue(undefined),
    restoreBackupFromExisting: vi.fn().mockResolvedValue(undefined),
    deleteBackupFile: vi.fn(),
    downloadBackupFile: vi.fn()
}))
vi.mock('@/lib/api/Settings', () => ({ getSettings: vi.fn(), updateSettings: vi.fn() }))

describe('useBackups', () => {
    beforeEach(() => {
        vi.mocked(getSettings).mockResolvedValue({
            dateFormat: 'DD.MM.YYYY',
            mainCurrency: 'CHF',
            currencies: ['CHF'],
            maxAttachmentSizeMB: 10,
            version: '',
            investmentInstruments: false,
            rsu: false,
            financialSimulator: true,
            taxSimulator: false,
            paperTrading: false,
            pensionSimulator: false,
            mortgageSimulator: false
        })
    })

    // A backup contains the settings of the user.
    it.each([
        [
            'an uploaded',
            (b: ReturnType<typeof useBackups>) => b.restoreBackup(new File([], 'b.zip'))
        ],
        ['an existing', (b: ReturnType<typeof useBackups>) => b.restoreBackupFromExisting('1')]
    ])('loads the settings again after the restore of %s backup', async (_, restore) => {
        const { result, unmount } = renderComposable(() => useBackups())
        const settings = useSettingsStore()

        await restore(result)
        await flushPromises()

        expect(settings.dateFormat).toBe('DD.MM.YYYY')
        expect(settings.financialSimulator).toBe(true)
        unmount()
    })
})
