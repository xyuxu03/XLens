<script setup lang="ts">
import { computed, onMounted } from 'vue';
import type { Component } from 'vue';
import { getPaletteColorByNumber, mixColor } from '@sa/color';
import { loginModuleRecord } from '@/constants/app';
import { useAppStore } from '@/store/modules/app';
import { useThemeStore } from '@/store/modules/theme';
import { useRouterPush } from '@/hooks/common/router';
import { fetchSetupStatus } from '@/service/api';
import { getToken } from '@/store/modules/auth/shared';
import PwdLogin from './modules/pwd-login.vue';
import CodeLogin from './modules/code-login.vue';
import Register from './modules/register.vue';
import ResetPwd from './modules/reset-pwd.vue';
import BindWechat from './modules/bind-wechat.vue';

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

const moduleMap: Record<UnionKey.LoginModule, LoginModule> = {
  'pwd-login': { label: loginModuleRecord['pwd-login'], component: PwdLogin },
  'code-login': { label: loginModuleRecord['code-login'], component: CodeLogin },
  register: { label: loginModuleRecord.register, component: Register },
  'reset-pwd': { label: loginModuleRecord['reset-pwd'], component: ResetPwd },
  'bind-wechat': { label: loginModuleRecord['bind-wechat'], component: BindWechat }
};

const activeModule = computed(() => moduleMap[props.module || 'pwd-login']);

// First-boot wizard: a fresh install (no system_admin yet) starts directly
// on the registration module so the operator creates the bootstrap account
// (ADR 0007 §6).
onMounted(async () => {
  if (props.module || getToken()) return;
  const { data } = await fetchSetupStatus();
  if (data && !data.initialized) {
    await toggleLoginModule('register');
  }
});

const bgThemeColor = computed(() =>
  themeStore.darkMode ? getPaletteColorByNumber(themeStore.themeColor, 600) : themeStore.themeColor
);

const bgColor = computed(() => {
  const COLOR_WHITE = '#ffffff';

  const ratio = themeStore.darkMode ? 0.5 : 0.2;

  return mixColor(COLOR_WHITE, themeStore.themeColor, ratio);
});
</script>

<template>
  <div class="relative size-full flex-center overflow-hidden" :style="{ backgroundColor: bgColor }">
    <WaveBg :theme-color="bgThemeColor" />
    <NCard
      :bordered="false"
      class="relative z-4 w-auto rd-12px login-card"
      content-style="background: #ffffff; border-radius: 12px; padding: 36px 40px;"
    >
      <div class="w-400px lt-sm:w-300px">
        <header class="flex-y-center justify-between">
          <div class="flex-y-center gap-8px">
            <SystemLogo class="size-64px lt-sm:size-48px" />
            <h2 class="text-16px text-primary font-bold lt-sm:text-14px">XLens</h2>
          </div>
          <div class="i-flex-col">
            <ThemeSchemaSwitch
              :theme-schema="themeStore.themeScheme"
              :show-tooltip="false"
              class="text-20px lt-sm:text-18px"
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
        </header>
        <main class="pt-24px">
          <Transition :name="themeStore.page.animateMode" mode="out-in" appear>
            <component :is="activeModule.component" />
          </Transition>
        </main>
      </div>
    </NCard>
  </div>
</template>

<style scoped>
.login-card :deep(h3),
.login-card :deep(h2),
.login-card :deep(.n-form-item-label) {
  color: #1f2937;
}
</style>
