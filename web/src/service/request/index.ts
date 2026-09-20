import type { AxiosResponse } from 'axios';
import { BACKEND_ERROR_CODE, createFlatRequest } from '@sa/axios';
import { useAuthStore } from '@/store/modules/auth';
import { $t } from '@/locales';
import { getAuthorization, showErrorMsg } from './shared';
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

      // 401: token invalid/expired → logout and redirect to login
      if (response.status === 401) {
        authStore.resetStore();
        return null;
      }

      // 403: forbidden, extract backend error message if any
      // other non-2xx: retry once if the backend returned a recoverable hint? no — just surface the error.
      // XLens error body shape: { "error": "..." } or { "message": "..." } or plain string
      const body = response.data as any;
      const message = body?.error || body?.message || (typeof body === 'string' ? body : $t('common.error'));

      // refresh-token retry path: kept for future user-DB backend; XLens single-token returns 401 (handled above).
      // If a future backend signals token expiry via a specific header/code, hook it here.
      void instance;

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
