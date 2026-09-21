<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import { useAuthStore } from '@/store/modules/auth';
import { useRouterPush } from '@/hooks/common/router';
import { useFormRules, useNaiveForm } from '@/hooks/common/form';
import { $t } from '@/locales';

defineOptions({
  name: 'PwdLogin'
});

const authStore = useAuthStore();
const { toggleLoginModule } = useRouterPush();
const { formRef, validate } = useNaiveForm();

/** Mock (dev) keeps the soybean demo accounts; the real backend has accounts. */
const isMockEnabled = computed(() => authStore.isMockEnabled);

/** Login module: account login (default) or static access token. */
const loginMode = ref<'pwd' | 'token'>('pwd');

interface FormModel {
  userName: string;
  password: string;
}

const model: FormModel = reactive({
  userName: isMockEnabled.value ? 'Soybean' : '',
  password: isMockEnabled.value ? '123456' : ''
});

/** XLens static access token (xlens.yaml → token, master/agent credential). */
const tokenModel = reactive({
  accessToken: ''
});

const rules = computed<Record<keyof FormModel, App.Global.FormRule[]>>(() => {
  // inside computed to make locale reactive, if not apply i18n, you can use it without computed
  const { formRules } = useFormRules();

  return {
    userName: formRules.userName,
    password: formRules.pwd
  };
});

const tokenRules = computed<Record<string, App.Global.FormRule[]>>(() => ({
  accessToken: [{ required: true, message: $t('form.token.required') }]
}));

function switchMode() {
  loginMode.value = loginMode.value === 'pwd' ? 'token' : 'pwd';
}

async function handleSubmit() {
  await validate();
  if (loginMode.value === 'token') {
    await authStore.loginByXlensToken(tokenModel.accessToken);
  } else {
    await authStore.login(model.userName, model.password);
  }
}

type AccountKey = 'super' | 'admin' | 'user';

interface Account {
  key: AccountKey;
  label: string;
  userName: string;
  password: string;
}

const accounts = computed<Account[]>(() => [
  {
    key: 'super',
    label: $t('page.login.pwdLogin.superAdmin'),
    userName: 'Super',
    password: '123456'
  },
  {
    key: 'admin',
    label: $t('page.login.pwdLogin.admin'),
    userName: 'Admin',
    password: '123456'
  },
  {
    key: 'user',
    label: $t('page.login.pwdLogin.user'),
    userName: 'User',
    password: '123456'
  }
]);
</script>

<template>
  <NForm
    ref="formRef"
    size="large"
    :model="loginMode === 'pwd' ? model : tokenModel"
    :rules="loginMode === 'pwd' ? rules : tokenRules"
  >
    <template v-if="loginMode === 'pwd'">
      <NFormItem name="userName">
        <NInput v-model:value="model.userName" :placeholder="$t('page.login.common.userNamePlaceholder')" />
      </NFormItem>
      <NFormItem name="password">
        <NInput
          v-model:value="model.password"
          type="password"
          show-password-on="click"
          :placeholder="$t('page.login.common.passwordPlaceholder')"
          @keyup.enter="handleSubmit"
        />
      </NFormItem>
    </template>
    <template v-else>
      <NFormItem name="accessToken">
        <NInput
          v-model:value="tokenModel.accessToken"
          type="password"
          show-password-on="click"
          :placeholder="$t('page.login.pwdLogin.tokenPlaceholder')"
          @keyup.enter="handleSubmit"
        />
      </NFormItem>
    </template>

    <NSpace vertical :size="18" class="w-full">
      <NButton type="primary" size="large" round block :loading="authStore.loginLoading" @click="handleSubmit">
        {{ $t('common.confirm') }}
      </NButton>
      <NButton v-if="!isMockEnabled" quaternary size="small" @click="switchMode">
        {{ loginMode === 'pwd' ? $t('page.login.pwdLogin.tokenSwitch') : $t('page.login.pwdLogin.pwdSwitch') }}
      </NButton>
      <NButton v-if="!isMockEnabled && loginMode === 'pwd'" quaternary size="small" @click="toggleLoginModule('register')">
        {{ $t('page.login.pwdLogin.register') }}
      </NButton>
    </NSpace>
  </NForm>

  <!-- demo accounts are only meaningful in mock mode -->
  <NDivider v-if="isMockEnabled" class="!mb-0 !text-14px !text-#666 !bg-#ddd">
    {{ $t('page.login.pwdLogin.otherAccountLogin') }}
  </NDivider>
  <div v-if="isMockEnabled" class="mt-6px flex-center gap-12px">
    <NButton
      v-for="account in accounts"
      :key="account.key"
      size="small"
      round
      type="primary"
      ghost
      @click="authStore.login(account.userName, account.password)"
    >
      {{ account.label }}
    </NButton>
  </div>
</template>

<style scoped></style>
