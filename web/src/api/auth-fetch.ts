import {
  clearStoredSession,
  getAuthorization,
  getStoredSession,
} from './auth-session'
import { apiErrorFromResponse } from './errors'
import { refreshSession } from './refresh-session'

export interface AuthFetchInit extends RequestInit {
  /**
   * Set on endpoints that mint credentials (login/register/refresh) so a 401
   * is returned to the caller instead of triggering a session refresh.
   */
  skipAuthRetry?: boolean
}

function buildRequestInit(init: RequestInit): RequestInit {
  const headers = new Headers(init.headers)
  const authorization = getAuthorization()

  if (authorization) headers.set('Authorization', authorization)
  else headers.delete('Authorization')

  return { ...init, headers }
}

/**
 * Native-fetch wrapper for endpoints that cannot use the axios instance:
 * SSE streams, Blob downloads and multipart uploads.
 *
 * It mirrors the axios client: a 401 attempts one silent refresh (the same
 * single-flight promise) and replays the original request. If refresh is not
 * possible or still yields 401, the stored session is cleared.
 */
export async function authFetch(
  input: string,
  init: AuthFetchInit = {}
): Promise<Response> {
  const { skipAuthRetry = false, ...requestInit } = init

  let response = await fetch(input, buildRequestInit(requestInit))
  if (response.status !== 401 || skipAuthRetry) return response

  if (!getStoredSession().refreshToken) {
    clearStoredSession()
    return response
  }

  const refreshed = await refreshSession()
  if (!refreshed) return response

  response = await fetch(input, buildRequestInit(requestInit))
  if (response.status === 401) clearStoredSession()

  return response
}

export async function authFetchBlob(
  input: string,
  init: AuthFetchInit = {}
): Promise<Blob> {
  const response = await authFetch(input, init)
  if (!response.ok) throw await apiErrorFromResponse(response)
  return response.blob()
}

export async function authFetchJson<T>(
  input: string,
  init: AuthFetchInit = {}
): Promise<T> {
  const response = await authFetch(input, init)
  if (!response.ok) throw await apiErrorFromResponse(response)
  if (response.status === 204) return undefined as T

  const text = await response.text()
  return (text ? JSON.parse(text) : undefined) as T
}
