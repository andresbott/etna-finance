import { apiClient } from '@/lib/api/client'
import type { Settings, UserSettings } from '@/types/settings'

const SETTINGS_ENDPOINT = '/settings'

export const getSettings = async (): Promise<Settings> => {
    const { data } = await apiClient.get<Settings>(SETTINGS_ENDPOINT)
    return data
}

/** Changes the given settings and returns all settings. */
export const updateSettings = async (changes: Partial<UserSettings>): Promise<Settings> => {
    const { data } = await apiClient.patch<Settings>(SETTINGS_ENDPOINT, changes)
    return data
}
