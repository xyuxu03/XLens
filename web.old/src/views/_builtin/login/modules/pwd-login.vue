<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import { useAuthStore } from '@/store/modules/auth';
import { useRouterPush } from '@/hooks/common/router';
import { useFormRules, useNaiveForm } from '@/hooks/common/form';
import { fetchSetupStatus } from '@/service/api';
import { $t } from '@/locales';

defineOptions({
  name: 'PwdLogin'
});

const authStore = useAuthStore();
const { toggleLoginModule } = useRouterPush();
const { formRef, validate } = useNaiveForm();

/** 仅首次部署（服务端尚无管理员账号）展示注册入口；注册完成后入口自动消失 */
const needSetup = ref(false);

onMounted(async () => {
  const { data } = await fetchSetupStatus();
  needSetup.value = !!data && !data.initialized;
});

interface FormModel {
  userName: string;
  password: string;
}

const model: FormModel = reactive({
  userName: '',
  password: ''
});

const rules = computed<Record<keyof FormModel, App.Global.FormRule[]>>(() => {
  const { formRules } = useFormRules();

  return {
    userName: formRules.userName,
    password: formRules.pwd
  };
});

async function handleSubmit() {
  await validate();
  try {
    await authStore.login(model.userName, model.password);
  } catch (e) {
    window.$message?.error(authStore.loginError || (e as Error)?.message || $t('common.error'));
  }
}
</script>

<template>
  <NForm ref="formRef" :model="model" :rules="rules" size="large" :show-label="false" @keyup.enter="handleSubmit">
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
    <NSpace vertical :size="24" class="w-full">
      <NButton type="primary" size="large" round block :loading="authStore.loginLoading" @click="handleSubmit">
        {{ $t('common.confirm') }}
      </NButton>
      <NButton v-if="needSetup" class="w-full" size="large" round block @click="toggleLoginModule('register')">
        {{ $t('page.login.pwdLogin.needSetup') }}
      </NButton>
    </NSpace>
  </NForm>
</template>

<style scoped></style>