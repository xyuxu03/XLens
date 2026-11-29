/**
 * Resolve the XLens REST base URL.
 *
 * The Go backend exposes every endpoint under `/api/v1` and returns bare JSON
 * with HTTP status codes.
 *
 * - development: same-origin `/api/v1` (the Vite dev server proxies it)
 * - production: `${VITE_SERVICE_BASE_URL}/api/v1`; an empty value stays
 *   same-origin so the console can be deployed behind a reverse proxy
 */
const API_PREFIX = '/api/v1'

function trimTrailingSlash(value: string): string {
  return value.replace(/\/+$/, '')
}

export function resolveApiBaseURL(): string {
  if (import.meta.env.DEV) return API_PREFIX

  const configured = trimTrailingSlash(
    String(import.meta.env.VITE_SERVICE_BASE_URL ?? '')
  )
  return `${configured}${API_PREFIX}`
}

export const API_BASE_URL = resolveApiBaseURL()

/** Join the api base with a backend path (`/scans`, `/ai/chat`, …). */
export function apiUrl(
  path: string,
  params?: Record<string, string | number | boolean | null | undefined>
): string {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`
  const search = new URLSearchParams()

  if (params) {
    for (const [key, value] of Object.entries(params)) {
      if (value === undefined || value === null || value === '') continue
      search.set(key, String(value))
    }
  }

  const query = search.toString()
  return `${API_BASE_URL}${normalizedPath}${query ? `?${query}` : ''}`
}
