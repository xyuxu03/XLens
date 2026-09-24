<script setup lang="ts">
import { computed, reactive } from 'vue';
import { useAuthStore } from '@/store/modules/auth';
import { useFormRules, useNaiveForm } from '@/hooks/common/form';
import { $t } from '@/locales';

defineOptions({
  name: 'PwdLogin'
});

const authStore = useAuthStore();
const { formRef, validate } = useNaiveForm();

/** Mock (dev) keeps the soybean demo accounts; the real backend has accounts. */
const isMockEnabled = computed(() => authStore.isMockEnabled);

interface FormModel {
  userName: string;
  password: string;
}

const model: FormModel = reactive({
  userName: isMockEnabled.value ? 'Soybean' : '',
  password: isMockEnabled.value ? '123456' : ''
});

const rules = computed<Record<keyof FormModel, App.Global.FormRule[]>>(() => {
  // inside computed to make locale reactive, if not apply i18n, you can use it without computed
  const { formRules } = useFormRules();

  return {
    userName: formRules.userName,
    password: formRules.pwd
  };
});

async function handleSubmit() {
  await validate();
  await authStore.login(model.userName, model.password);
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
  <div>
    <NForm
      ref="formRef"
      size="large"
      :model="model"
      :rules="rules"
      :show-label="false"
      :show-feedback="false"
      class="login-form"
      @keyup.enter="handleSubmit"
    >
      <NFormItem path="userName">
        <NInput v-model:value="model.userName" :placeholder="$t('page.login.common.userNamePlaceholder')" />
      </NFormItem>
      <NFormItem path="password">
        <NInput
          v-model:value="model.password"
          type="password"
          show-password-on="click"
          :placeholder="$t('page.login.common.passwordPlaceholder')"
        />
      </NFormItem>
    </NForm>
    <div class="mt-14px">
      <NButton type="primary" size="large" round block :loading="authStore.loginLoading" @click="handleSubmit">
        {{ $t('common.confirm') }}
      </NButton>
    </div>
  </div>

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

<style scoped>
.login-form :deep(.n-form-item) {
  margin-bottom: 12px;
}
</style>
