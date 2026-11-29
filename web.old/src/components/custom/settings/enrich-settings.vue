<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue';
import { NButton, NCard, NForm, NFormItem, NInput, NTag, useMessage } from 'naive-ui';
import { fetchGetEnrichment, fetchUpdateEnrichment } from '@/service/api';

const message = useMessage();
const loading = ref(false);
const saving = ref(false);
const status = reactive<Api.Enrich.EnrichmentStatus>({ github_configured: false, cve_configured: false });
const form = reactive({ github_token: '', cve_api_key: '' });

async function load() {
  loading.value = true;
  const { data, error } = await fetchGetEnrichment();
  loading.value = false;
  if (!error && data) Object.assign(status, data);
}

async function save() {
  saving.value = true;
  const { data, error } = await fetchUpdateEnrichment({
    github_token: form.github_token.trim() || (status.github_configured ? '******' : ''),
    cve_api_key: form.cve_api_key.trim() || (status.cve_configured ? '******' : '')
  });
  saving.value = false;
  if (error) {
    message.error('保存失败');
    return;
  }
  if (data) Object.assign(status, data);
  form.github_token = '';
  form.cve_api_key = '';
  message.success('已保存，立即生效');
}

async function clear(kind: 'github' | 'cve') {
  saving.value = true;
  const { data, error } = await fetchUpdateEnrichment(
    kind === 'github'
      ? { github_token: '', cve_api_key: status.cve_configured ? '******' : '' }
      : { github_token: status.github_configured ? '******' : '', cve_api_key: '' }
  );
  saving.value = false;
  if (error) {
    message.error('清除失败');
    return;
  }
  if (data) Object.assign(status, data);
  message.success('已清除');
}

onMounted(load);
</script>

<template>
  <div class="flex-col gap-16px max-w-1200px">
    <NCard size="small" :segmented="{ content: true }" class="xl-panel">
      <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-12px">
        <div class="text-sm font-600">GitHub 代码泄露搜索</div>
        <NFormItem label="GitHub Token">
          <div class="flex w-full items-center gap-8px">
            <NInput
              v-model:value="form.github_token"
              type="password"
              show-password-on="click"
              placeholder="ghp_... 留空表示保持现有 Token"
              :disabled="loading"
              class="font-mono"
            />
            <NTag :type="status.github_configured ? 'success' : 'default'" size="small" :bordered="false" class="shrink-0">
              {{ status.github_configured ? '已配置' : '未配置' }}
            </NTag>
            <NButton v-if="status.github_configured" size="tiny" text type="error" :disabled="saving" @click="clear('github')">
              清除
            </NButton>
          </div>
        </NFormItem>

        <div class="mt-4px border-t border-[var(--xl-border)] pt-16px text-sm font-600">NVD CVE 查询</div>
        <NFormItem label="NVD API Key（可选）">
          <div class="flex w-full items-center gap-8px">
            <NInput
              v-model:value="form.cve_api_key"
              type="password"
              show-password-on="click"
              placeholder="留空表示保持现有 Key"
              :disabled="loading"
              class="font-mono"
            />
            <NTag :type="status.cve_configured ? 'success' : 'default'" size="small" :bordered="false" class="shrink-0">
              {{ status.cve_configured ? '已配置' : '未配置' }}
            </NTag>
            <NButton v-if="status.cve_configured" size="tiny" text type="error" :disabled="saving" @click="clear('cve')">
              清除
            </NButton>
          </div>
        </NFormItem>
      </NForm>

      <div class="mt-16px flex justify-end border-t border-[var(--xl-border)] pt-16px">
        <NButton type="primary" :loading="saving" @click="save">保存配置</NButton>
      </div>
    </NCard>
  </div>
</template>
