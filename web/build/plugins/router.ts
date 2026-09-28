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

      /** hidden detail pages: key → menu key to activate */
      const hiddenRoutes: Partial<Record<RouteKey, RouteKey>> = {
        tasks_detail: 'tasks_scans',
        'project-detail': 'projects',
        profile: 'assets_overview',
        'iframe-page': 'dashboard',
        'pipeline-editor': 'settings_pipelines'
      };

      const iconMap: Partial<Record<RouteKey, string>> = {
        dashboard: 'mdi:view-dashboard-outline',
        projects: 'mdi:folder-outline',
        'project-detail': 'mdi:folder-open-outline',
        tasks: 'mdi:radar',
        tasks_new: 'mdi:plus-box-multiple-outline',
        tasks_scans: 'mdi:clipboard-list-outline',
        tasks_schedules: 'mdi:calendar-clock-outline',
        assets: 'mdi:database-outline',
        assets_overview: 'mdi:apps',
        assets_domains: 'mdi:domain',
        assets_ips: 'mdi:ip-outline',
        assets_ports: 'mdi:ethernet-cable',
        assets_services: 'mdi:web',
        assets_webapps: 'mdi:application',
        assets_endpoints: 'mdi:api',
        assets_certificates: 'mdi:certificate',
        assets_technologies: 'mdi:chip',
        assets_findings: 'mdi:shield-alert-outline',
        assets_secrets: 'mdi:key-outline',
        settings: 'mdi:cog-outline',
        settings_scan: 'mdi:tune-vertical',
        settings_pipelines: 'mdi:sitemap-outline',
        settings_notifications: 'mdi:bell-outline',
        settings_mcp: 'mdi:console-network-outline',
        settings_audit: 'mdi:shield-account-outline'
      };

      const orderMap: Partial<Record<RouteKey, number>> = {
        dashboard: 1,
        projects: 2,
        tasks: 3,
        assets: 4,
        settings: 5,
        tasks_new: 1,
        tasks_scans: 2,
        tasks_schedules: 3,
        settings_scan: 1,
        settings_pipelines: 2,
        settings_notifications: 3,
        settings_mcp: 4,
        settings_audit: 5,
        // asset menu order: overview first, then the recon-pipeline order
        assets_overview: 1,
        assets_domains: 2,
        assets_ips: 3,
        assets_ports: 4,
        assets_services: 5,
        assets_webapps: 6,
        assets_endpoints: 7,
        assets_certificates: 8,
        assets_technologies: 9,
        assets_findings: 10,
        assets_secrets: 11
      };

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

      return meta;
    }
  });
}
