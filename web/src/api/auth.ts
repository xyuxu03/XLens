import { request } from './http'
import { requestRefreshToken } from './refresh-session'

/** Login with a console account. */
export function fetchLogin(userName: string, password: string) {
  return request<Api.Auth.LoginToken>({
    url: '/auth/login',
    method: 'post',
    skipAuthRetry: true,
    data: { userName, password },
  })
}

/** Current account profile (roles are system_admin / admin / viewer). */
export function fetchGetUserInfo() {
  return request<Api.Auth.UserInfo>({ url: '/auth/getUserInfo' })
}

/**
 * First-boot registration: the first account becomes system_admin; every
 * later self-registration is rejected (accounts are created by an admin).
 */
export function fetchRegister(userName: string, password: string) {
  return request<Api.Auth.LoginToken>({
    url: '/auth/register',
    method: 'post',
    skipAuthRetry: true,
    data: { userName, password },
  })
}

/** Whether a system_admin account already exists. */
export function fetchSetupStatus() {
  return request<Api.Auth.SetupStatus>({ url: '/auth/setup-status' })
}

/**
 * Exchange a refresh token for a new pair. Low-level callers usually use the
 * shared session refresh instead; this export preserves the legacy API.
 */
export function fetchRefreshToken(refreshToken: string) {
  return requestRefreshToken(refreshToken)
}
