import { apiClient } from './client'

export interface Me {
    /** The name of the user. It is missing if a proxy answered with its login page. */
    subject?: string
}

export const getMe = async (): Promise<Me> => {
    const { data } = await apiClient.get<Me>('/me')
    return data
}
