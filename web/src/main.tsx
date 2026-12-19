import { StrictMode } from 'react'
import ReactDOM from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider, createRouter } from '@tanstack/react-router'
import { toast } from 'sonner'
import { subscribeSession } from '@/api/auth-session'
import { useAuthStore } from '@/stores/auth-store'
import { createQueryClient } from '@/lib/query/query-client'
import { clearUserScopedCache } from '@/lib/query/query-invalidation'
import { DirectionProvider } from './context/direction-provider'
import { ThemeProvider } from './context/theme-provider'
import { routeTree } from './routeTree.gen'
import './styles/index.css'

function handleUnauthorized() {
  const { auth } = useAuthStore.getState()
  if (!auth.accessToken && !auth.user) return
  auth.reset()
  toast.error('会话已过期，请重新登录')
  const redirect = router.history.location.href
  void router.navigate({ to: '/sign-in', search: { redirect } })
}

const queryClient = createQueryClient({ onUnauthorized: handleUnauthorized })

// Drop account-scoped caches on logout, failed refresh or account switch. The
// query cache is otherwise shared between sessions (and over HMR reloads).
let currentIdentity = (() => {
  const user = useAuthStore.getState().auth.user
  return user ? `${user.id}:${user.role ?? ''}` : null
})()

const unsubscribeAuth = useAuthStore.subscribe((state) => {
  const user = state.auth.user
  const nextIdentity = user ? `${user.id}:${user.role ?? ''}` : null
  if (nextIdentity === currentIdentity) return
  currentIdentity = nextIdentity
  clearUserScopedCache(queryClient)
})

const unsubscribeSession = subscribeSession((session) => {
  // `clearStoredSession` (401 refresh failure / logout) empties the access
  // token; a successful refresh keeps it populated, so it never clears here.
  if (!session.accessToken) clearUserScopedCache(queryClient)
})

if (import.meta.hot) {
  import.meta.hot.dispose(() => {
    unsubscribeAuth()
    unsubscribeSession()
  })
}

const router = createRouter({
  routeTree,
  context: { queryClient },
  defaultPreload: 'intent',
  defaultPreloadStaleTime: 0,
  // The authenticated layout owns scroll resets on committed pathname changes.
  // Returning false disables the router's fallback scroll-to-top, so query-only
  // updates keep their position and pathname changes reset before paint.
  scrollRestoration: () => false,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

const rootElement = document.getElementById('root')!
if (!rootElement.innerHTML) {
  const root = ReactDOM.createRoot(rootElement)
  root.render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <ThemeProvider>
          <DirectionProvider>
            <RouterProvider router={router} />
          </DirectionProvider>
        </ThemeProvider>
      </QueryClientProvider>
    </StrictMode>
  )
}
