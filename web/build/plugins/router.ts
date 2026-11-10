import type { RouteMeta } from 'vue-router';
import ElegantVueRouter from '@elegant-router/vue/vite';
import type { RouteKey } from '@elegant-router/types';

export function setupElegantRouter() {
  return ElegantVueRouter({
    layouts: {
      base: 'src/layouts/base-layout/index.vue',
      blank: 'src/layouts/blank-layout/index.vue'
    },
    routePathTransformer(routeName, routePath) {
      const key = routeName as RouteKey;

      if (key === 'login') {
        const modules: UnionKey.LoginModule[] = ['pwd-login', 'code-login', 'register', 'reset-pwd', 'bind-wechat'];

        const moduleReg = modules.join('|');

        return `/login/:module(${moduleReg})?`;
      }

      return routePath;
    },
    onRouteMetaGen(routeName) {
      const key = routeName as RouteKey;

      const constantRoutes: RouteKey[] = ['login', '403', '404', '500'];

      /**
       * ARL-style flat IA with an optional AI analysis workspace.
       * Detail / editor pages stay hidden but highlight their parent menu.
       */
      const hiddenRoutes: Partial<Record<RouteKey, RouteKey>> = {
        'group-detail': 'groups',
        'scan-detail': 'tasks',
        'task-new': 'tasks',
        profile: 'asset-search',
        'iframe-page': 'dashboard',
        'pipeline-editor': 'pipelines'
      };

      const iconMap: Partial<Record<RouteKey, string>> = {
        dashboard: 'mdi:view-dashboard-outline',
        groups: 'mdi:folder-outline',
        tasks: 'mdi:radar',
        'asset-search': 'mdi:magnify-scan',
        schedules: 'mdi:calendar-clock-outline',
        policies: 'mdi:tune-vertical',
        rules: 'mdi:library-outline',
        pipelines: 'mdi:sitemap-outline',
        ai: 'mdi:brain',
        mcp: 'mdi:console-network-outline',
        'system-settings': 'mdi:cog-outline'
      };

      const orderMap: Partial<Record<RouteKey, number>> = {
        dashboard: 1,
        groups: 2,
        tasks: 3,
        'asset-search': 4,
        schedules: 5,
        policies: 6,
        rules: 7,
        pipelines: 8,
        ai: 9,
        mcp: 10,
        'system-settings': 11
      };

      /** primary list views stay alive across tab switches (ARL tab memory) */
      const keepAliveRoutes: RouteKey[] = ['groups', 'tasks', 'asset-search', 'schedules'];

      const meta: Partial<RouteMeta> = {
        title: key,
        i18nKey: `route.${key}` as App.I18n.I18nKey
      };

      if (constantRoutes.includes(key)) {
        meta.constant = true;
        // constant routes (login, error pages) never belong in the menu and
        // render in the blank layout — enforced again in createStaticRoutes.
        meta.hideInMenu = true;
      }

      if (hiddenRoutes[key]) {
        meta.hideInMenu = true;
        meta.activeMenu = hiddenRoutes[key];
      }

      if (iconMap[key]) {
        meta.icon = iconMap[key];
      }

      if (orderMap[key]) {
        meta.order = orderMap[key];
      }

      if (keepAliveRoutes.includes(key)) {
        meta.keepAlive = true;
      }

      return meta;
    }
  });
}
