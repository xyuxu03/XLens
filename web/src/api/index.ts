/**
 * XLens API layer.
 *
 * Framework-agnostic transport over the Go backend (`/api/v1`): bare JSON,
 * HTTP status codes, Promise success/data and thrown failures.
 */
export { API_BASE_URL, apiUrl, resolveApiBaseURL } from './base-url'
export {
  clearStoredSession,
  getAuthorization,
  getStoredSession,
  hasRefreshToken,
  setStoredSession,
  subscribeSession,
  type StoredSession,
} from './auth-session'
export {
  authFetch,
  authFetchBlob,
  authFetchJson,
  type AuthFetchInit,
} from './auth-fetch'
export { ApiError, apiErrorFromResponse, normalizeAxiosError } from './errors'
export { http, request } from './http'
export { refreshSession, requestRefreshToken } from './refresh-session'
export { queryKeys, type QueryKey } from './query-keys'

export * from './auth'
export * from './project'
export * from './target'
export * from './scan'
export * from './asset'
export * from './endpoint'
export * from './meta'
export * from './policy'
export * from './pipeline'
export * from './schedule'
export * from './notify'
export * from './event'
export * from './user'
export * from './mcp'
export * from './audit'
export * from './proxy'
export * from './rules'
export * from './screenshot'
export * from './icp'
export * from './intel'
export * from './system'
export * from './cdn'
export * from './dashboard'
export * from './ai'
