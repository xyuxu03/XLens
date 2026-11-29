import { createFileRoute, redirect } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'

/** `/settings` 按角色跳转到第一个可用子页。 */
export const Route = createFileRoute('/_authenticated/settings/')({
  beforeLoad: () => {
    const role = useAuthStore.getState().auth.user?.role
    throw redirect({
      to:
        role === 'system_admin'
          ? '/settings/runtime'
          : '/settings/notifications',
      replace: true,
    })
  },
})
