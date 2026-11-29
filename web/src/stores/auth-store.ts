import { create } from 'zustand'
import {
  clearStoredSession,
  getStoredSession,
  setStoredSession,
  subscribeSession,
} from '@/api/auth-session'

export type AuthRole = 'system_admin' | 'admin' | 'viewer'

/** XLens console account shape used by layout/navigation guards. */
export interface AuthUser {
  id?: string
  username: string
  role: AuthRole
  disabled?: boolean
}

export interface AuthSessionPayload {
  accessToken: string
  refreshToken: string
  user?: AuthUser | null
}

interface AuthState {
  auth: {
    user: AuthUser | null
    accessToken: string
    refreshToken: string
    setUser: (user: AuthUser | null) => void
    setSession: (session: AuthSessionPayload) => void
    /** Legacy setter kept for the sign-in screen. */
    setAccessToken: (accessToken: string) => void
    resetAccessToken: () => void
    reset: () => void
  }
}

/**
 * Build a store instance from the currently persisted session. Exported for
 * focused tests and non-React entry points; the app uses `useAuthStore`.
 */
export function createAuthStore() {
  const initialSession = getStoredSession()

  return create<AuthState>()((set) => ({
    auth: {
      user: null,
      accessToken: initialSession.accessToken,
      refreshToken: initialSession.refreshToken,
      setUser: (user) =>
        set((state) => ({ ...state, auth: { ...state.auth, user } })),
      setSession: ({ accessToken, refreshToken, user }) => {
        setStoredSession({ accessToken, refreshToken })
        set((state) => ({
          ...state,
          auth: {
            ...state.auth,
            accessToken,
            refreshToken,
            user: user === undefined ? state.auth.user : user,
          },
        }))
      },
      setAccessToken: (accessToken) => {
        const refreshToken = getStoredSession().refreshToken
        setStoredSession({ accessToken, refreshToken })
        set((state) => ({ ...state, auth: { ...state.auth, accessToken } }))
      },
      resetAccessToken: () => {
        const refreshToken = getStoredSession().refreshToken
        setStoredSession({ accessToken: '', refreshToken })
        set((state) => ({ ...state, auth: { ...state.auth, accessToken: '' } }))
      },
      reset: () => {
        clearStoredSession()
        set((state) => ({
          ...state,
          auth: {
            ...state.auth,
            user: null,
            accessToken: '',
            refreshToken: '',
          },
        }))
      },
    },
  }))
}

export const useAuthStore = createAuthStore()

// Keep the store in sync when the API layer refreshes or clears a session.
const unsubscribe = subscribeSession((session) => {
  useAuthStore.setState((state) => ({
    auth: {
      ...state.auth,
      accessToken: session.accessToken,
      refreshToken: session.refreshToken,
      user: session.accessToken ? state.auth.user : null,
    },
  }))
})

if (import.meta.hot) import.meta.hot.dispose(unsubscribe)
