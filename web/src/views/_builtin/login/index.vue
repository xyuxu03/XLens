<script setup lang="ts">
import { computed, onMounted } from 'vue';
import type { Component } from 'vue';
import { loginModuleRecord } from '@/constants/app';
import { useAppStore } from '@/store/modules/app';
import { useThemeStore } from '@/store/modules/theme';
import { useRouterPush } from '@/hooks/common/router';
import { fetchSetupStatus } from '@/service/api';
import { getToken } from '@/store/modules/auth/shared';
import PwdLogin from './modules/pwd-login.vue';
import Register from './modules/register.vue';

interface Props {
  /** The login module */
  module?: UnionKey.LoginModule;
}

const props = defineProps<Props>();

const appStore = useAppStore();
const themeStore = useThemeStore();
const { toggleLoginModule } = useRouterPush(false);

interface LoginModule {
  label: App.I18n.I18nKey;
  component: Component;
}

/**
 * Only two modules are real: password login and first-boot registration.
 * The remaining UnionKey.LoginModule values alias to them so stale deep
 * links (?module=code-login) still render a valid form.
 */
const moduleMap: Record<UnionKey.LoginModule, LoginModule> = {
  'pwd-login': { label: loginModuleRecord['pwd-login'], component: PwdLogin },
  'code-login': { label: loginModuleRecord['pwd-login'], component: PwdLogin },
  register: { label: loginModuleRecord.register, component: Register },
  'reset-pwd': { label: loginModuleRecord['pwd-login'], component: PwdLogin },
  'bind-wechat': { label: loginModuleRecord['pwd-login'], component: PwdLogin }
};

const activeModule = computed(() => moduleMap[props.module || 'pwd-login']);

// First-boot wizard: a fresh install (no system_admin yet) starts directly on
// the registration module so the operator creates the bootstrap account
// (ADR 0007 §6). Skip when an explicit module or an existing session is present.
onMounted(async () => {
  if (props.module || getToken()) return;
  const { data } = await fetchSetupStatus();
  if (data && !data.initialized) {
    await toggleLoginModule('register');
  }
});
</script>

<template>
  <div class="relative size-full flex-center overflow-hidden login-bg">
    <!-- 主题/语言切换：页面右上角，卡片内只做居中内容 -->
    <div class="absolute right-16px top-16px flex-y-center gap-8px z-5">
      <ThemeSchemaSwitch
        :theme-schema="themeStore.themeScheme"
        :show-tooltip="false"
        class="text-20px"
        @switch="themeStore.toggleThemeScheme"
      />
      <LangSwitch
        v-if="themeStore.header.multilingual.visible"
        :lang="appStore.locale"
        :lang-options="appStore.localeOptions"
        :show-tooltip="false"
        @change-lang="appStore.changeLocale"
      />
    </div>

    <NCard
      :bordered="false"
      class="relative z-4 w-440px lt-sm:w-320px rd-12px shadow-lg"
      :content-style="{ padding: '44px 40px 36px' }"
    >
      <header class="flex-col items-center gap-12px">
        <SystemLogo class="size-88px lt-sm:size-64px" />
        <h2 class="text-20px text-primary font-600">{{ $t('system.title') }}</h2>
      </header>
      <main class="pt-32px">
        <Transition :name="themeStore.page.animateMode" mode="out-in" appear>
          <component :is="activeModule.component" />
        </Transition>
      </main>
    </NCard>

    <!-- 版权与合规 -->
    <footer class="absolute bottom-20px inset-x-0 flex-col items-center gap-2px">
      <NText depth="3" class="text-13px">
        Copyright © 2026 <strong>xlens</strong>. Developed by Xyuxu.
      </NText>
      <NText depth="3" class="text-12px opacity-70">本工具仅供合法合规的安全学习使用，请遵守当地法律法规。</NText>
    </footer>
  </div>
</template>

<style scoped>
/* 页面底色：近白布局色 + 主色微光斑（纯主题变量驱动，深浅色模式自适应） */
.login-bg {
  background:
    radial-gradient(48% 60% at 12% 15%, rgb(var(--primary-500-color) / 0.07), transparent 65%),
    radial-gradient(42% 55% at 88% 85%, rgb(var(--primary-500-color) / 0.07), transparent 65%),
    rgb(var(--layout-bg-color));
}
</style>