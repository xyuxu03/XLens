import { useAuthStore } from '@/store/modules/auth';
import { localStg } from '@/utils/storage';
import { fetchRefreshToken } from '../api';
import type { RequestInstanceState } from './type';

export function getAuthorization() {
  const token = localStg.get('token');
  const Authorization = token ? `Bearer ${token}` : null;

  return Authorization;
}

/** refresh token */
async function handleRefreshToken() {
  const { resetStore } = useAuthStore();

  const rToken = localStg.get('refreshToken') || '';
  const { error, data } = await fetchRefreshToken(rToken);
  if (!error) {
    localStg.set('token', data.token);
    localStg.set('refreshToken', data.refreshToken);
    return true;
  }

  resetStore();

  return false;
}

export async function handleExpiredRequest(state: RequestInstanceState) {
  if (!state.refreshTokenPromise) {
    state.refreshTokenPromise = handleRefreshToken();
  }

  const success = await state.refreshTokenPromise;

  setTimeout(() => {
    state.refreshTokenPromise = null;
  }, 1000);

  return success;
}

export function showErrorMsg(state: RequestInstanceState, message: string) {
  if (!state.errMsgStack?.length) {
    state.errMsgStack = [];
  }

  const isExist = state.errMsgStack.includes(message);

  if (!isExist) {
    state.errMsgStack.push(message);

    window.$message?.error(message, {
      onLeave: () => {
        state.errMsgStack = state.errMsgStack.filter(msg => msg !== message);

        setTimeout(() => {
          state.errMsgStack = [];
        }, 5000);
      }
    });
  }
}

/**
 * A fetch wrapper for endpoints that bypass the axios instance (SSE streams,
 * file downloads, multipart uploads). It mirrors the axios layer's 401
 * refresh-and-retry behavior: on 401 it attempts one silent refresh (shared
 * promise, no recursion) and retries the original request; if the refresh
 * fails it logs out via resetStore. Without this, native-fetch paths stayed
 * 401 forever and never logged the user out.
 *
 * The returned Response is the final response (after retry if any). Callers
 * must still check res.ok and parse the body.
 */
let authFetchRefreshPromise: Promise<boolean> | null = null;

export async function authFetch(input: string, init?: RequestInit): Promise<Response> {
  const buildInit = (): RequestInit => {
    const headers = new Headers(init?.headers);
    const authorization = getAuthorization();
    if (authorization) headers.set('Authorization', authorization);
    else headers.delete('Authorization');
    return { ...init, headers };
  };

  let resp = await fetch(input, buildInit());

  if (resp.status !== 401) return resp;

  // 401: attempt one silent refresh (skipAuthRetry avoids recursion on the
  // refresh request itself). The shared promise deduplicates concurrent 401s.
  const skipAuthRetry = (init as { skipAuthRetry?: boolean } | undefined)?.skipAuthRetry;
  const hasRefreshToken = Boolean(localStg.get('refreshToken'));
  if (skipAuthRetry || !hasRefreshToken) {
    // Refresh request itself failed, or no refresh token: log out.
    if (!skipAuthRetry) {
      useAuthStore().resetStore();
    }
    return resp;
  }

  if (!authFetchRefreshPromise) {
    authFetchRefreshPromise = handleRefreshToken();
  }
  const refreshed = await authFetchRefreshPromise;
  setTimeout(() => {
    authFetchRefreshPromise = null;
  }, 1000);

  if (!refreshed) return resp;

  // Retry the original request with the new token.
  resp = await fetch(input, buildInit());
  return resp;
}
