import { computed } from 'vue';
import { useAuthStore } from '@/store/modules/auth';

export const WRITE_ROLES = ['admin', 'system_admin'];
export const SYSTEM_ADMIN_ROLES = ['system_admin'];

export interface ConsoleCapabilities {
  canWrite: boolean;
  canManageSystem: boolean;
  isViewer: boolean;
}

/** Keep role-to-capability mapping in one place for routes and action buttons. */
export function capabilitiesForRoles(roles: readonly string[], isStaticSuper = false): ConsoleCapabilities {
  const isSystemAdmin = isStaticSuper || roles.includes('system_admin') || roles.includes('R_SUPER');
  const canWrite = isSystemAdmin || roles.includes('admin');
  return {
    canWrite,
    canManageSystem: isSystemAdmin,
    isViewer: !canWrite
  };
}

export function useCapabilities() {
  const authStore = useAuthStore();
  const capabilities = computed(() => capabilitiesForRoles(authStore.userInfo.roles, authStore.isStaticSuper));

  return {
    canWrite: computed(() => capabilities.value.canWrite),
    canManageSystem: computed(() => capabilities.value.canManageSystem),
    isViewer: computed(() => capabilities.value.isViewer)
  };
}
