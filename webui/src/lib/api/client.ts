import axios from 'axios'
import { authReload } from '@/lib/authReload'

const API_BASE_URL = import.meta.env.VITE_SERVER_URL_V0

export const apiClient = axios.create({
    baseURL: API_BASE_URL,
    headers: {
        'Content-Type': 'application/json'
    }
})

// Only a 401 means "signed out". A network error or another status stays with the caller.
apiClient.interceptors.response.use(
    (response) => response,
    (error) => {
        if (error.response?.status === 401) {
            authReload.onUnauthorized()
        }
        return Promise.reject(error)
    }
)
