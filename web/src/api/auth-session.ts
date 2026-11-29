/**
 * Session token storage shared by the axios client, native `authFetch` and
 * the Zustand auth store.
 *
 * Keys are intentionally the legacy XLens keys (`token`, `refreshToken`) so a
 * session created before the React migration keeps working.
 */
export const ACCESS_TOKEN_KEY = 'token'
export const REFRESH_TOKEN_KEY = 'refreshToken'

export interface StoredSession {
  accessToken: string
  refreshToken: string
}

type SessionListener = (session: StoredSession) => void

const listeners = new Set<SessionListener>()

function storage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage
  } catch {
    return null
  }
}

export function getStoredSession(): StoredSession {
  const store = storage()
  return {
    accessToken: store?.getItem(ACCESS_TOKEN_KEY) ?? '',
    refreshToken: store?.getItem(REFRESH_TOKEN_KEY) ?? '',
  }
}

function notify(session: StoredSession): void {
  for (const listener of listeners) listener(session)
}

export function setStoredSession(session: StoredSession): void {
  const store = storage()
  store?.setItem(ACCESS_TOKEN_KEY, session.accessToken)
  store?.setItem(REFRESH_TOKEN_KEY, session.refreshToken)
  notify({ ...session })
}

export function clearStoredSession(): void {
  const store = storage()
  store?.removeItem(ACCESS_TOKEN_KEY)
  store?.removeItem(REFRESH_TOKEN_KEY)
  notify({ accessToken: '', refreshToken: '' })
}

/** Returns `Bearer <token>` or null when the caller is anonymous. */
export function getAuthorization(): string | null {
  const { accessToken } = getStoredSession()
  return accessToken ? `Bearer ${accessToken}` : null
}

export function hasRefreshToken(): boolean {
  return Boolean(getStoredSession().refreshToken)
}

/** Subscribe to writes/clears performed by the API layer (refresh/logout). */
export function subscribeSession(listener: SessionListener): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}
