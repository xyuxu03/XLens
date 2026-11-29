import type { Router } from 'vue-router';
import { useTitle } from '@vueuse/core';
import { $t } from '@/locales';

export function createDocumentTitleGuard(router: Router) {
  router.afterEach(to => {
    const { i18nKey, title } = to.meta;

    const pageTitle = (i18nKey ? $t(i18nKey) : title) as string;
    const appTitle = import.meta.env.VITE_APP_TITLE as string;

    // 应用名前置：多开同系列工具（XLens / XShell）时浏览器标签一眼可区分
    useTitle(pageTitle ? `${appTitle} - ${pageTitle}` : appTitle);
  });
}
