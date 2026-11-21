import type { AxiosResponse } from 'axios';
import { BACKEND_ERROR_CODE, createFlatRequest } from '@sa/axios';
import { useAuthStore } from '@/store/modules/auth';
import { $t } from '@/locales';
import { localStg } from '@/utils/storage';
import { getAuthorization, handleExpiredRequest, showErrorMsg } from './shared';

// SSE/原始流式请求需要自己拼 Authorization 头（axios 实例拿不到流）。
export { getAuthorization, authFetch } from './shared';
import type { RequestInstanceState } from './type';

/**
 * XLens REST API prefix.
 *
 * All XLens Go backend endpoints live under `/api/v1`.
 *
 * baseURL resolution (three modes):
 *  - mock  (VITE_ENABLE_MOCK=Y): same-origin `/api/v1` — intercepted by MSW in the browser.
 *  - proxy (dev, VITE_HTTP_PROXY=Y): `/proxy-default/api/v1` — Vite dev proxy strips the
 *    prefix and forwards to VITE_SERVICE_BASE_URL (the Go backend has no CORS middleware,
 *    so the dev proxy is required for real backend calls).
 *  - real  (build): `${VITE_SERVICE_BASE_URL}/api/v1` — deploy behind same-origin/reverse proxy.
 */
const API_PREFIX = '/api/v1';
const PROXY_PREFIX = '/proxy-default';
const isMockEnabled = import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCK === 'Y';
const isHttpProxy = import.meta.env.DEV && import.meta.env.VITE_HTTP_PROXY === 'Y';
const backendBaseURL = (import.meta.env.VITE_SERVICE_BASE_URL || '').replace(/\/$/, '');

function resolveBaseURL(): string {
  if (isMockEnabled) return API_PREFIX;
  if (isHttpProxy) return `${PROXY_PREFIX}${API_PREFIX}`;
  return `${backendBaseURL}${API_PREFIX}`;
}

const baseURL = resolveBaseURL();

/** resolved /api/v1 base (dev proxy aware) for raw-text endpoints that bypass the JSON wrapper */
export const xlensBaseURL = baseURL;

/**
 * XLens request instance
 *
 * XLens Go backend returns bare JSON and uses HTTP status codes (no {code,msg,data} envelope).
 * - success: HTTP 2xx, data = response.data (the raw payload)
 * - 401: token invalid/expired → logout
 * - other 4xx/5xx: backend error, show message
 */
export const request = createFlatRequest<any, any, RequestInstanceState>(
  {
    baseURL,
    headers: {
      'Content-Type': 'application/json'
    }
  },
  {
    defaultState: {
      errMsgStack: [],
      refreshTokenPromise: null
    } as RequestInstanceState,
    transform(response: AxiosResponse) {
      return response.data;
    },
    async onRequest(config) {
      const Authorization = getAuthorization();
      Object.assign(config.headers, { Authorization });

      return config;
    },
    isBackendSuccess(response) {
      return response.status >= 200 && response.status < 300;
    },
    async onBackendFail(response, instance) {
      const authStore = useAuthStore();

      // 401: JWT sessions attempt one silent refresh + retry (concurrent
      // failures share the refresh promise); static-token sessions carry no
      // refresh token and log out directly.
      if (response.status === 401) {
        const skipRetry = (response.config as { skipAuthRetry?: boolean } | undefined)?.skipAuthRetry;
        const hasRefreshToken = Boolean(localStg.get('refreshToken'));
        if (!skipRetry && hasRefreshToken) {
          const refreshed = await handleExpiredRequest(request.state);
          if (refreshed) {
            // Re-dispatch the original request; onRequest re-reads the
            // (new) token from localStorage.
            return instance.request(response.config) as unknown as AxiosResponse;
          }
        }
        authStore.resetStore();
        return null;
      }

      // 403: forbidden, extract backend error message if any
      // other non-2xx: retry once if the backend returned a recoverable hint? no — just surface the error.
      // XLens error body shape: { "error": "..." } or { "message": "..." } or plain string
      const body = response.data as any;
      const message = body?.error || body?.message || (typeof body === 'string' ? body : $t('common.error'));

      showErrorMsg(request.state, message);

      return null;
    },
    onError(error) {
      let message = error.message;

      if (error.code === BACKEND_ERROR_CODE) {
        const body = error.response?.data as any;
        message = body?.error || body?.message || message;
      }

      // 401 already handled in onBackendFail; avoid duplicate toast
      if (error.response?.status === 401) {
        return;
      }

      showErrorMsg(request.state, message);
    }
  }
);
