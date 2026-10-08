<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { useAuthStore } from '@/store/modules/auth';
import { useRouterPush } from '@/hooks/common/router';
import { useFormRules, useNaiveForm } from '@/hooks/common/form';
import { fetchSetupStatus } from '@/service/api';
import { $t } from '@/locales';

defineOptions({
  name: 'Register'
});

const authStore = useAuthStore();
const { toggleLoginModule } = useRouterPush();
const { formRef, validate } = useNaiveForm();

/**
 * 首次启动探测：尚无 system_admin 时，本次注册将成为它（ADR 0007）——展示提示横幅。
 */
const firstUser = ref(false);

onMounted(async () => {
  const { data } = await fetchSetupStatus();
  if (data) {
    firstUser.value = !data.initialized;
  }
});

interface FormModel {
  userName: string;
  password: string;
  confirmPassword: string;
}

const model: FormModel = reactive({
  userName: '',
  password: '',
  confirmPassword: ''
});

const rules = computed<Record<keyof FormModel, App.Global.FormRule[]>>(() => {
  const { formRules, createConfirmPwdRule } = useFormRules();

  return {
    userName: formRules.userName,
    password: formRules.pwd,
    confirmPassword: createConfirmPwdRule(model.password)
  };
});

const registering = computed(() => authStore.loginLoading);

async function handleSubmit() {
  await validate();
  try {
    await authStore.register(model.userName, model.password);
  } catch (e) {
    window.$message?.error((e as Error)?.message || $t('common.error'));
  }
}
</script>

<template>
  <NForm ref="formRef" :model="model" :rules="rules" size="large" :show-label="false" @keyup.enter="handleSubmit">
    <NAlert v-if="firstUser" type="info" class="mb-16px" :bordered="false">
      {{ $t('page.login.register.firstDeployHint') }}
    </NAlert>
    <NFormItem path="userName">
      <NInput v-model:value="model.userName" :placeholder="$t('page.login.pwdLogin.accountPlaceholder')" />
    </NFormItem>
    <NFormItem path="password">
      <NInput
        v-model:value="model.password"
        type="password"
        show-password-on="click"
        :placeholder="$t('page.login.pwdLogin.passwordInputPlaceholder')"
      />
    </NFormItem>
    <NFormItem path="confirmPassword">
      <NInput
        v-model:value="model.confirmPassword"
        type="password"
        show-password-on="click"
        :placeholder="$t('page.login.common.confirmPasswordPlaceholder')"
      />
    </NFormItem>
    <NSpace vertical :size="18" class="w-full">
      <NButton type="primary" size="large" round block :loading="registering" @click="handleSubmit">
        {{ $t('page.login.register.adminTitle') }}
      </NButton>
      <NButton size="large" round block @click="toggleLoginModule('pwd-login')">
        {{ $t('page.login.register.backToLogin') }}
      </NButton>
    </NSpace>
  </NForm>
</template>

<style scoped></style>