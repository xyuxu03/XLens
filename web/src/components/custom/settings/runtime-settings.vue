<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NCard, NForm, NFormItem, NInput, NSpin, NTag } from 'naive-ui';
import { fetchPolicyPresets, fetchScanRuntimeConfig, fetchUpdateScanRuntimeConfig } from '@/service/api';

const loading = ref(false);
const saving = ref(false);
const dirty = ref(false);
let applying = false;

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
const presetDetails = ref<Api.System.PresetDetail[]>([]);

// 档位的展示文案（参数值来自后端，避免前后端两套数字）
const PRESET_META: Record<string, { label: string; hint: string }> = {
  stealth: { label: 'Stealth', hint: '低速率，适合生产环境' },
  normal: { label: 'Normal', hint: '默认平衡' },
  aggressive: { label: 'Aggressive', hint: '高速，适合授权测试' }
};

function fmtNum(value: number | undefined) {
  return value && value > 0 ? value.toLocaleString() : '—';
}

/** 把后端返回的每档真实参数压成两行摘要（端口扫描 / 域名解析）。 */
const presetCards = computed(() =>
  presetDetails.value.map(preset => {
    const port = preset.execution.port_scan;
    const resolve = preset.execution.resolve;
    return {
      name: preset.name,
      label: PRESET_META[preset.name]?.label ?? preset.name,
      hint: PRESET_META[preset.name]?.hint ?? '',
      rows: [
        `端口扫描 ${fmtNum(port?.concurrency)} 并发 · ${fmtNum(port?.pps)} PPS`,
        `域名解析 ${fmtNum(resolve?.concurrency)} 并发 · ${fmtNum(resolve?.qps)} QPS`
      ]
    };
  })
);

function splitLines(value: string) {
  return value
    .split('\n')
    .map(item => item.trim())
    .filter(Boolean);
}

function markDirty() {
  if (!applying) dirty.value = true;
}

watch(
  () => [form.default_preset, blockedDomains.value, blockedCIDRs.value],
  markDirty,
  { flush: 'sync' }
);

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value) return;
  event.preventDefault();
  event.returnValue = '';
}

function applyConfig(data: Api.System.RuntimeConfig) {
  applying = true;
  Object.assign(form, data);
  blockedDomains.value = (data.blocked_domains ?? []).join('\n');
  blockedCIDRs.value = (data.blocked_cidrs ?? []).join('\n');
  dirty.value = false;
  applying = false;
}

async function load() {
  loading.value = true;
  const [cfgRes, presetRes] = await Promise.all([fetchScanRuntimeConfig(), fetchPolicyPresets()]);
  loading.value = false;
  if (!presetRes.error && presetRes.data) presetDetails.value = presetRes.data.presets;
  if (!cfgRes.error && cfgRes.data) applyConfig(cfgRes.data);
}

async function save() {
  if (saving.value || !dirty.value) return;
  saving.value = true;
  const payload: Api.System.RuntimeConfig = {
    ...form,
    blocked_domains: splitLines(blockedDomains.value),
    blocked_cidrs: splitLines(blockedCIDRs.value)
  };
  const { data, error } = await fetchUpdateScanRuntimeConfig(payload);
  saving.value = false;
  if (error || !data) {
    window.$message?.error('保存失败');
    return;
  }
  applyConfig(data);
  window.$message?.success('扫描设置已保存');
}

onMounted(() => {
  window.addEventListener('beforeunload', beforeUnload);
  void load();
});
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload));
</script>

<template>
  <div class="max-w-1200px">
    <NCard size="small" :segmented="{ content: true }" class="xl-panel">
      <NSpin :show="loading">
        <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-12px">
          <div class="text-sm font-600">扫描速度</div>
          <NFormItem label="默认速度档位">
            <div class="grid w-full grid-cols-1 gap-12px sm:grid-cols-3">
              <button
                v-for="preset in presetCards"
                :key="preset.name"
                type="button"
                class="rounded-lg border px-4 py-3 text-left transition-colors"
                :class="
                  form.default_preset === preset.name
                    ? 'border-[rgb(var(--primary-color) / 0.45)] bg-[rgb(var(--primary-color) / 0.06)]'
                    : 'border-[var(--xl-border)] hover:border-[rgb(var(--primary-color) / 0.28)]'
                "
                @click="form.default_preset = preset.name"
              >
                <div class="flex items-center justify-between gap-8px">
                  <span class="text-sm font-600">{{ preset.label }}</span>
                  <SvgIcon
                    v-if="form.default_preset === preset.name"
                    icon="mdi:check-circle"
                    class="shrink-0 text-16px text-primary"
                  />
                </div>
                <div class="mt-2px text-xs text-tertiary">{{ preset.hint }}</div>
                <div class="mt-8px flex flex-col gap-2px text-xs text-secondary">
                  <span v-for="row in preset.rows" :key="row" class="tabular-nums">{{ row }}</span>
                </div>
              </button>
            </div>
          </NFormItem>

          <div class="mt-4px border-t border-[var(--xl-border)] pt-16px text-sm font-600">禁扫名单</div>
          <div class="grid grid-cols-1 gap-12px sm:grid-cols-2">
            <NFormItem label="禁扫域名">
              <NInput
                v-model:value="blockedDomains"
                type="textarea"
                :rows="6"
                class="font-mono"
                placeholder="internal.example.com&#10;*.corp.example"
              />
            </NFormItem>

            <NFormItem label="禁扫 IP / CIDR">
              <NInput
                v-model:value="blockedCIDRs"
                type="textarea"
                :rows="6"
                class="font-mono"
                placeholder="10.0.0.0/8&#10;192.168.1.1"
              />
            </NFormItem>
          </div>
          <div class="text-xs leading-relaxed text-tertiary">每行一条，保存时自动去空行；命中的目标和资产不会进入扫描队列。</div>

          <div class="flex items-center justify-end gap-8px border-t border-[var(--xl-border)] pt-16px">
            <NTag v-if="dirty" size="small" type="warning" :bordered="false" class="mr-auto">未保存</NTag>
            <NButton :disabled="loading" @click="load">刷新</NButton>
            <NButton type="primary" :loading="saving" :disabled="!dirty || loading" @click="save">保存配置</NButton>
          </div>
        </NForm>
      </NSpin>
    </NCard>
  </div>
</template>

<style scoped></style>
