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
 * First-boot wizard detection: when no system_admin exists yet, the next
 * registration becomes it (ADR 0007) — show the hint banner.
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
  await authStore.register(model.userName, model.password);
}
</script>

<template>
  <NForm
    ref="formRef"
    :model="model"
    :rules="rules"
    size="large"
    :show-label="false"
    :show-feedback="false"
    class="login-form"
    @keyup.enter="handleSubmit"
  >
    <NAlert v-if="firstUser" type="info" :show-icon="false" class="mb-18px">
      {{ $t('page.login.register.firstUserHint') }}
    </NAlert>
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
        {{ $t('common.confirm') }}
      </NButton>
      <NButton size="large" round block @click="toggleLoginModule('pwd-login')">
        {{ $t('page.login.common.back') }}
      </NButton>
    </NSpace>
  </NForm>
</template>

<style scoped>
.login-form :deep(.n-form-item) {
  margin-bottom: 12px;
}
</style>
