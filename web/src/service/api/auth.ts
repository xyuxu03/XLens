import { request } from '../request';

/**
 * Login
 *
 * @param userName User name
 * @param password Password
 */
export function fetchLogin(userName: string, password: string) {
  return request<Api.Auth.LoginToken>({
    url: '/auth/login',
    method: 'post',
    data: {
      userName,
      password
    }
  });
}

/** Get user info */
export function fetchGetUserInfo() {
  return request<Api.Auth.UserInfo>({ url: '/auth/getUserInfo' });
}

/**
 * Register (open endpoint). The first account atomically becomes
 * system_admin; later registrations are viewer (ADR 0007).
 *
 * @param userName User name
 * @param password Password
 */
export function fetchRegister(userName: string, password: string) {
  return request<Api.Auth.LoginToken>({
    url: '/auth/register',
    method: 'post',
    data: {
      userName,
      password
    }
  });
}

/** First-boot setup status (a system_admin exists?) */
export function fetchSetupStatus() {
  return request<Api.Auth.SetupStatus>({ url: '/auth/setup-status' });
}

/**
 * Refresh token
 *
 * @param refreshToken Refresh token
 */
export function fetchRefreshToken(refreshToken: string) {
  return request<Api.Auth.LoginToken>({
    url: '/auth/refreshToken',
    method: 'post',
    skipAuthRetry: true,
    data: {
      refreshToken
    }
  });
}
