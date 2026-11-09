<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue';
import { fetchScanRuntimeConfig, fetchUpdateScanRuntimeConfig } from '@/service/api';

const loading = ref(false);
const saving = ref(false);
const original = ref('');
const form = reactive<Api.System.RuntimeConfig>({
  default_preset: 'normal',
  concurrency: 0,
  qps: 0,
  pps: 0,
  blocked_domains: [],
  blocked_cidrs: []
});
const blockedDomains = ref('');
const blockedCIDRs = ref('');
function snapshot() {
  return JSON.stringify({ ...form, domains: blockedDomains.value, cidrs: blockedCIDRs.value });
}
const dirty = computed(() => original.value !== snapshot());
function beforeUnload(event: BeforeUnloadEvent) {
  if (dirty.value) event.preventDefault();
}
onMounted(async () => {
  window.addEventListener('beforeunload', beforeUnload);
  loading.value = true;
  const { data, error } = await fetchScanRuntimeConfig();
  if (!error && data) {
    Object.assign(form, data);
    blockedDomains.value = data.blocked_domains.join('\n');
    blockedCIDRs.value = data.blocked_cidrs.join('\n');
    original.value = snapshot();
  }
  loading.value = false;
});
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload));
function lines(value: string) {
  return value.split('\n').map(item => item.trim()).filter(Boolean);
}
async function save() {
  saving.value = true;
  const payload: Api.System.RuntimeConfig = {
    ...form,
    blocked_domains: lines(blockedDomains.value),
    blocked_cidrs: lines(blockedCIDRs.value)
  };
  const { data, error } = await fetchUpdateScanRuntimeConfig(payload);
  saving.value = false;
  if (!error && data) {
    Object.assign(form, data);
    original.value = snapshot();
    window.$message?.success('扫描设置已保存');
  }
}
</script>

<template>
  <div class="h-full overflow-y-auto">
    <NSpin :show="loading">
      <NCard size="small" title="扫描与并发" :bordered="false" class="card-wrapper">
        <template #header-extra>
          <div class="flex-y-center gap-8px">
            <NTag v-if="dirty" size="small" type="warning" :bordered="false">未保存</NTag>
            <NButton size="small" type="primary" :loading="saving" :disabled="!dirty" @click="save">保存</NButton>
          </div>
        </template>
        <NForm label-placement="top" size="small" :show-feedback="false" class="max-w-900px">
          <NGrid :x-gap="16" cols="1 m:3" responsive="screen">
            <NGi>
              <NFormItem label="默认速度档位">
                <NSelect v-model:value="form.default_preset" :options="['stealth', 'normal', 'aggressive', 'custom'].map(value => ({ label: value, value }))" />
              </NFormItem>
            </NGi>
            <NGi><NFormItem label="执行并发（0 继承）"><NInputNumber v-model:value="form.concurrency" :min="0" :max="10000" class="w-full" /></NFormItem></NGi>
            <NGi><NFormItem label="全局 QPS（0 继承）"><NInputNumber v-model:value="form.qps" :min="0" :precision="2" class="w-full" /></NFormItem></NGi>
            <NGi><NFormItem label="端口 PPS（0 继承）"><NInputNumber v-model:value="form.pps" :min="0" class="w-full" /></NFormItem></NGi>
          </NGrid>
        </NForm>
      </NCard>

      <NCard size="small" title="安全策略" :bordered="false" class="card-wrapper mt-12px">
        <NGrid :x-gap="16" cols="1 m:2" responsive="screen">
          <NGi>
            <NFormItem label="禁扫域名（每行一个，包含子域名）">
              <NInput v-model:value="blockedDomains" type="textarea" :rows="8" class="font-mono" placeholder="internal.example.com" />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="禁扫 IP / CIDR（每行一个）">
              <NInput v-model:value="blockedCIDRs" type="textarea" :rows="8" class="font-mono" placeholder="10.0.0.0/8" />
            </NFormItem>
          </NGi>
        </NGrid>
      </NCard>
    </NSpin>
  </div>
</template>
