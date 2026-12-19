import axios, {
  type AxiosError,
  type AxiosRequestConfig,
  type InternalAxiosRequestConfig,
} from 'axios'
import {
  clearStoredSession,
  getAuthorization,
  getStoredSession,
} from './auth-session'
import { API_BASE_URL } from './base-url'
import { normalizeAxiosError } from './errors'
import { refreshSession } from './refresh-session'

declare module 'axios' {
  interface AxiosRequestConfig {
    /** Skip the silent 401 refresh (login/register/refresh endpoints). */
    skipAuthRetry?: boolean
    /** Internal replay guard so a failed retry cannot loop forever. */
    _authRetry?: boolean
  }

  interface InternalAxiosRequestConfig {
    skipAuthRetry?: boolean
    _authRetry?: boolean
  }
}

/** Options accepted by every read-only `fetch*` helper. */
export interface RequestOptions {
  /** React Query cancellation signal, forwarded to the underlying axios call. */
  signal?: AbortSignal
}

export const http = axios.create({
  baseURL: API_BASE_URL,
  headers: {
    'Content-Type': 'application/json',
  },
})

http.interceptors.request.use((config) => {
  const authorization = getAuthorization()
  if (authorization) config.headers.set('Authorization', authorization)
  else config.headers.delete('Authorization')
  return config
})

http.interceptors.response.use(
  (response) => response.data,
  async (error: AxiosError) => {
    normalizeAxiosError(error)

    const config: InternalAxiosRequestConfig | undefined = error.config
    const status = error.response?.status

    if (
      status === 401 &&
      config &&
      !config.skipAuthRetry &&
      !config._authRetry
    ) {
      config._authRetry = true

      if (getStoredSession().refreshToken) {
        const refreshed = await refreshSession()
        if (refreshed) return http.request(config)
      }
    }

    // Refresh failed or the replay was still unauthorized: drop the session.
    if (status === 401) clearStoredSession()

    throw error
  }
)

/**
 * Thin data-returning wrapper over the axios instance. Successful calls
 * resolve to the bare backend JSON; non-2xx responses reject with AxiosError.
 */
export function request<T = unknown>(config: AxiosRequestConfig): Promise<T> {
  return http.request<T, T>(config)
}
