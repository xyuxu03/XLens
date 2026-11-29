import { redirect } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'

/** 系统设置父级守卫：仅管理员与系统管理员可进入。 */
export function requireSettingsAccess() {
  const role = useAuthStore.getState().auth.user?.role
  if (role !== 'admin' && role !== 'system_admin') {
    throw redirect({ to: '/403' })
  }
}

/** 平台级设置守卫：仅系统管理员。 */
export function requireSystemAdmin() {
  const role = useAuthStore.getState().auth.user?.role
  if (role !== 'system_admin') {
    throw redirect({ to: '/403' })
  }
}
