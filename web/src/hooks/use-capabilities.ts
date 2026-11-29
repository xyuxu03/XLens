import { useCallback } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useAuthStore } from '@/stores/auth-store'

/**
 * 角色能力（基于 XLens 的三种角色：viewer / admin / system_admin）。
 * 无已登录用户时所有能力均为 false。
 */
export type Capabilities = {
  /** 只读角色（viewer） */
  isViewer: boolean
  /** 可执行写操作（admin 或 system_admin） */
  canWrite: boolean
  /** 可管理平台级资源（system_admin） */
  canManageSystem: boolean
}

const NO_CAPABILITIES: Capabilities = {
  isViewer: false,
  canWrite: false,
  canManageSystem: false,
}

const ROLE_LABELS: Record<string, string> = {
  viewer: '只读成员',
  admin: '管理员',
  system_admin: '系统管理员',
}

/** 角色的中文展示名，未识别的角色原样返回 */
export function getRoleLabel(role?: string | null): string | null {
  if (!role) return null
  return ROLE_LABELS[role] ?? role
}

/** 已登录用户的展示视图 */
export type AuthUserView = {
  /** 展示名（username） */
  name: string
  /** 角色 */
  role: string | null
  /** 角色中文展示名 */
  roleLabel: string | null
}

/** 读取当前登录用户的展示视图，未登录时返回 null */
export function useAuthUserView(): AuthUserView | null {
  const user = useAuthStore((s) => s.auth)?.user
  if (!user) return null
  return {
    name: user.username || '未命名用户',
    role: user.role,
    roleLabel: getRoleLabel(user.role),
  }
}

/** 当前登录用户的角色能力，未登录时全部为 false */
export function useCapabilities(): Capabilities {
  const role = useAuthUserView()?.role
  if (!role) return NO_CAPABILITIES
  return {
    isViewer: role === 'viewer',
    canWrite: role === 'admin' || role === 'system_admin',
    canManageSystem: role === 'system_admin',
  }
}

/**
 * 退出登录。默认行为：调用 auth.reset() 并跳转 /sign-in。
 * 可通过 onSignOut 参数覆盖（由调用方自行处理后续跳转）。
 */
export function useSignOut() {
  const navigate = useNavigate()
  const auth = useAuthStore((s) => s.auth)
  return useCallback(
    (onSignOut?: () => void) => {
      if (onSignOut) {
        onSignOut()
        return
      }
      auth.reset()
      navigate({ to: '/sign-in', replace: true })
    },
    [auth, navigate]
  )
}
