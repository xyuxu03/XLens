declare namespace Api {
  /**
   * namespace User
   *
   * backend api module: "users" (account management, admin only)
   */
  namespace User {
    type Role = 'system_admin' | 'admin' | 'viewer';

    interface User {
      id: string;
      username: string;
      role: Role;
      disabled: boolean;
      created_at: string;
      last_login_at?: string | null;
    }

    interface CreateUserRequest {
      username: string;
      password: string;
      role: Role;
    }

    interface PatchUserRequest {
      password?: string;
      role?: Role;
      disabled?: boolean;
    }
  }
}
