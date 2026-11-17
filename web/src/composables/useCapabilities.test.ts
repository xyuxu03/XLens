import { describe, expect, it, vi } from 'vitest';
import { capabilitiesForRoles } from './useCapabilities';

vi.mock('@/store/modules/auth', () => ({ useAuthStore: vi.fn() }));

describe('console capabilities', () => {
  it('keeps viewers read-only', () => {
    expect(capabilitiesForRoles(['viewer'])).toEqual({
      canWrite: false,
      canManageSystem: false,
      isViewer: true
    });
  });

  it('allows admins to write without exposing system administration', () => {
    expect(capabilitiesForRoles(['admin'])).toEqual({
      canWrite: true,
      canManageSystem: false,
      isViewer: false
    });
  });

  it('allows system administrators and the static super role to manage the system', () => {
    expect(capabilitiesForRoles(['system_admin']).canManageSystem).toBe(true);
    expect(capabilitiesForRoles([], true)).toEqual({
      canWrite: true,
      canManageSystem: true,
      isViewer: false
    });
  });
});
