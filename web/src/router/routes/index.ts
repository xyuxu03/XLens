import type { CustomRoute, ElegantConstRoute, ElegantRoute } from '@elegant-router/types';
import { generatedRoutes } from '../elegant/routes';
import { layouts, views } from '../elegant/imports';
import { transformElegantRoutesToVueRoutes } from '../elegant/transform';

/**
 * custom routes
 *
 * @link https://github.com/soybeanjs/elegant-router?tab=readme-ov-file#custom-route
 */
const customRoutes: CustomRoute[] = [];

/** create routes when the auth route mode is static */
export function createStaticRoutes() {
  const constantRoutes: ElegantRoute[] = [];

  const authRoutes: ElegantRoute[] = [];

  [...customRoutes, ...generatedRoutes].forEach(item => {
    if (item.meta?.constant) {
      constantRoutes.push(normalizeConstantRoute(item));
    } else {
      authRoutes.push(item);
    }
  });

  return {
    constantRoutes,
    authRoutes
  };
}

/**
 * Constant routes (login, 403/404/500) must render in the blank layout and
 * stay out of the menu. The elegant-router generator only tags them with
 * `meta.constant=true` and otherwise defaults to `layout.base` (which wraps
 * them in the sidebar/header and leaks them into the menu). Regenerating
 * `routes.ts` has reverted these twice, so we enforce the contract here at
 * the consumption layer: blank layout + hideInMenu, regardless of what the
 * generator emitted.
 */
function normalizeConstantRoute(route: ElegantRoute): ElegantRoute {
  const next: ElegantRoute = { ...route };
  if (typeof next.component === 'string') {
    next.component = next.component.replace(/^layout\.base(?=\$view\.)/, 'layout.blank') as ElegantRoute['component'];
  }
  next.meta = { ...next.meta, hideInMenu: true } as ElegantRoute['meta'];
  return next;
}

/**
 * Get auth vue routes
 *
 * @param routes Elegant routes
 */
export function getAuthVueRoutes(routes: ElegantConstRoute[]) {
  return transformElegantRoutesToVueRoutes(routes, layouts, views);
}
