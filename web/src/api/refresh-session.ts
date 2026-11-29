import {
  clearStoredSession,
  getStoredSession,
  setStoredSession,
} from './auth-session'
import { apiUrl } from './base-url'
import { ApiError, apiErrorFromResponse } from './errors'

/**
 * Raw refresh call. It deliberately bypasses axios so the refresh request can
 * never recursively enter the 401 interceptor.
 */
export async function requestRefreshToken(
  refreshToken: string
): Promise<Api.Auth.LoginToken> {
  const response = await fetch(apiUrl('/auth/refreshToken'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ refreshToken }),
  })

  if (!response.ok) throw await apiErrorFromResponse(response)

  const body = (await response.json()) as Partial<Api.Auth.LoginToken>
  if (!body.token || !body.refreshToken) {
    throw new ApiError(500, '刷新登录状态失败：响应缺少 token')
  }
  return { token: body.token, refreshToken: body.refreshToken }
}

let refreshPromise: Promise<boolean> | null = null

async function performRefresh(): Promise<boolean> {
  const { refreshToken } = getStoredSession()
  if (!refreshToken) {
    clearStoredSession()
    return false
  }

  try {
    const session = await requestRefreshToken(refreshToken)
    setStoredSession({
      accessToken: session.token,
      refreshToken: session.refreshToken,
    })
    return true
  } catch {
    clearStoredSession()
    return false
  }
}

/**
 * One refresh at a time: axios 401 handlers and native `authFetch` share this
 * promise, so a burst of expired requests produces exactly one refresh call.
 * A failed refresh clears the session and returns false.
 */
export function refreshSession(): Promise<boolean> {
  if (!refreshPromise) {
    const current = performRefresh()
    refreshPromise = current
    void current.finally(() => {
      if (refreshPromise === current) refreshPromise = null
    })
  }
  return refreshPromise
}
