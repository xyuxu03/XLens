import { fetchGetUserInfo } from '@/api'
import {
  type AuthRole,
  type AuthSessionPayload,
  useAuthStore,
} from '@/stores/auth-store'

const roles: AuthRole[] = ['system_admin', 'admin', 'viewer']

export function toAuthUser(info: Api.Auth.UserInfo) {
  const role = roles.find((candidate) => info.roles.includes(candidate))
  if (!role) throw new Error('当前账号没有有效的控制台角色')
  return {
    id: info.userId,
    username: info.userName,
    role,
  }
}

export async function establishSession(
  session: Omit<AuthSessionPayload, 'user'>
) {
  const { auth } = useAuthStore.getState()
  auth.setSession(session)
  try {
    const user = toAuthUser(await fetchGetUserInfo())
    auth.setUser(user)
    return user
  } catch (error) {
    auth.reset()
    throw error
  }
}

export function safeInternalRedirect(redirect?: string) {
  return redirect?.startsWith('/') && !redirect.startsWith('//')
    ? redirect
    : '/dashboard'
}
