import { computed, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';
import { defineStore } from 'pinia';
import { useLoading } from '@sa/hooks';
import { fetchGetUserInfo, fetchListPolicies, fetchLogin, fetchRegister } from '@/service/api';
import { useRouterPush } from '@/hooks/common/router';
import { localStg } from '@/utils/storage';
import { SetupStoreId } from '@/enum';
import { $t } from '@/locales';
import { useRouteStore } from '../route';
import { useTabStore } from '../tab';
import { clearAuthStorage, getToken } from './shared';

/**
 * Mock mode (dev + VITE_ENABLE_MOCK=Y) serves the soybean demo auth endpoints
 * via MSW. In any other mode the backend serves the real account system
 * (POST /auth/login, GET /auth/getUserInfo, POST /auth/refreshToken) plus the
 * static master token (xlens.yaml token) accepted alongside user sessions.
 */
const isMockEnabled = import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCK === 'Y';

export const useAuthStore = defineStore(SetupStoreId.Auth, () => {
  const route = useRoute();
  const authStore = useAuthStore();
  const routeStore = useRouteStore();
  const tabStore = useTabStore();
  const { toLogin, redirectFromLogin } = useRouterPush(false);
  const { loading: loginLoading, startLoading, endLoading } = useLoading();

  const token = ref('');

/** Last login failure reason, surfaced by the login view (see login()). */
const loginError = ref('');

  const userInfo: Api.Auth.UserInfo = reactive({
    userId: '',
    userName: '',
    roles: [],
    buttons: []
  });

  /** is super role in static route */
  const isStaticSuper = computed(() => {
    const { VITE_AUTH_ROUTE_MODE, VITE_STATIC_SUPER_ROLE } = import.meta.env;

    return VITE_AUTH_ROUTE_MODE === 'static' && userInfo.roles.includes(VITE_STATIC_SUPER_ROLE);
  });

  /** Is login */
  const isLogin = computed(() => Boolean(token.value));

  /** Reset auth store */
  async function resetStore() {
    recordUserId();

    clearAuthStorage();

    authStore.$reset();

    if (!route.meta.constant) {
      await toLogin();
    }

    tabStore.cacheTabs();
    routeStore.resetStore();
  }

  /** Record the user ID of the previous login session Used to compare with the current user ID on next login */
  function recordUserId() {
    if (!userInfo.userId) {
      return;
    }

    // Store current user ID locally for next login comparison
    localStg.set('lastLoginUserId', userInfo.userId);
  }

  /**
   * Check if current login user is different from previous login user If different, clear all tabs
   *
   * @returns {boolean} Whether to clear all tabs
   */
  function checkTabClear(): boolean {
    if (!userInfo.userId) {
      return false;
    }

    const lastLoginUserId = localStg.get('lastLoginUserId');

    // Clear all tabs if current user is different from previous user
    if (!lastLoginUserId || lastLoginUserId !== userInfo.userId) {
      localStg.remove('globalTabs');
      tabStore.clearTabs();

      localStg.remove('lastLoginUserId');
      return true;
    }

    localStg.remove('lastLoginUserId');
    return false;
  }

  /**
   * Login
   *
   * @param userName User name
   * @param password Password
   * @param [redirect=true] Whether to redirect after login. Default is `true`
   */
  async function login(userName: string, password: string, redirect = true) {
    startLoading();
    loginError.value = '';

    try {
      const { data: loginToken, error } = await fetchLogin(userName, password);

      if (error) {
        // The request layer swallows 401 (treated as an expired session), so
        // the login form would get no feedback on a wrong password. Surface
        // the backend reason here and let the view toast it.
        loginError.value = error?.response?.data?.error || error?.message || $t('page.login.pwdLogin.loginFailed');
        throw new Error(loginError.value);
      }

      const pass = await loginByToken(loginToken);

      if (!pass) {
        loginError.value = $t('page.login.pwdLogin.loginFailed');
        throw new Error(loginError.value);
      }

      // Check if the tab needs to be cleared
      const isClear = checkTabClear();
      let needRedirect = redirect;

      if (isClear) {
        // If the tab needs to be cleared,it means we don't need to redirect.
        needRedirect = false;
      }
      await redirectFromLogin(needRedirect);

      window.$notification?.success({
        title: $t('page.login.common.loginSuccess'),
        content: $t('page.login.common.welcomeBack', { userName: userInfo.userName }),
        duration: 4500
      });
    } finally {
      endLoading();
    }
  }

  async function loginByToken(loginToken: Api.Auth.LoginToken) {
    // 1. stored in the localStorage, the later requests need it in headers
    localStg.set('token', loginToken.token);
    localStg.set('refreshToken', loginToken.refreshToken);

    // 2. get user info
    const pass = await getUserInfo();

    if (pass) {
      token.value = loginToken.token;

      return true;
    }

    return false;
  }

  async function getUserInfo() {
    const { data: info, error } = await fetchGetUserInfo();

    if (!error) {
      // update store
      Object.assign(userInfo, info);

      return true;
    }

    return false;
  }

  /**
   * Login with the XLens static access token (master/agent credential).
   *
   * Stores the token first (the request layer reads it from localStorage),
   * validates it with a cheap authorized call (GET /policies), then loads the
   * user info (the backend returns the agent identity for static tokens).
   * On failure the stored token is cleared again.
   */
  async function loginByXlensToken(accessToken: string, redirect = true) {
    startLoading();

    localStg.set('token', accessToken);
    localStg.remove('refreshToken');

    const { error } = await fetchListPolicies();

    if (!error) {
      const pass = await getUserInfo();

      if (pass) {
        token.value = accessToken;

        await redirectFromLogin(redirect);

        window.$notification?.success({
          title: $t('page.login.common.loginSuccess'),
          content: $t('page.login.common.welcomeBack', { userName: userInfo.userName }),
          duration: 4500
        });
        endLoading();
        return;
      }
      clearAuthStorage();
      endLoading();
      return;
    }

    clearAuthStorage();
    // 401 is swallowed by the request layer (silent resetStore), so surface
    // it here; other errors (network/5xx) are already toasted by onError.
    const status = (error as { response?: { status?: number } } | null)?.response?.status;
    if (status === 401) {
      window.$message?.error($t('page.login.pwdLogin.tokenInvalid'));
    }
    endLoading();
  }

  async function initUserInfo() {
    const maybeToken = getToken();

    if (maybeToken) {
      token.value = maybeToken;
      const pass = await getUserInfo();

      if (!pass) {
        resetStore();
      }
    }
  }

  /**
   * Register a new account (open endpoint): the first account becomes
   * system_admin, later ones viewer. Registers are logged in directly.
   *
   * @param userName User name
   * @param password Password
   */
  async function register(userName: string, password: string) {
    startLoading();

    const { data: loginToken, error } = await fetchRegister(userName, password);

    if (error) {
      endLoading();
      throw new Error(error?.response?.data?.error || error?.message || $t('page.login.register.registerFailed'));
    }

    const pass = await loginByToken(loginToken);

    if (!pass) {
      endLoading();
      throw new Error($t('page.login.register.registerFailed'));
    }

    await redirectFromLogin(true);

    window.$notification?.success({
      title: $t('page.login.common.loginSuccess'),
      content: $t('page.login.common.welcomeBack', { userName: userInfo.userName }),
      duration: 4500
    });

    endLoading();
  }

  return {
    token,
    userInfo,
    isStaticSuper,
    isLogin,
    loginLoading,
    loginError,
    isMockEnabled,
    resetStore,
    login,
    loginByXlensToken,
    register,
    initUserInfo
  };
});
