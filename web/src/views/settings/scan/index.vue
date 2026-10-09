<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import {
  fetchListPolicies,
  fetchListPipelines,
  fetchGetCapabilities,
  fetchGetProxySettings,
  fetchSetProxySettings,
  fetchClearProxySettings
} from '@/service/api';

const loading = ref(false);
const presets = ref<string[]>([]);
const pipelines = ref<Api.Meta.PipelineInfo[]>([]);
const capabilities = ref<Api.Meta.CapabilityInfo[]>([]);

// ---- 全局代理（运行时覆盖，DB > yaml，新扫描立即生效）----
const proxy = ref<Api.Settings.ProxySetting | null>(null);
const proxyInput = ref('');
const proxySaving = ref(false);
const proxyErr = ref('');

async function loadProxy() {
  const { data } = await fetchGetProxySettings();
  if (data) {
    proxy.value = data;
    proxyInput.value = data.source === 'override' ? data.url : '';
  }
}

async function saveProxy() {
  proxySaving.value = true;
  proxyErr.value = '';
  const { data, error } = await fetchSetProxySettings(proxyInput.value.trim());
  proxySaving.value = false;
  if (error) {
    proxyErr.value = (error as { response?: { data?: { error?: string } } } | null)?.response?.data?.error || error.message || '保存失败';
    return;
  }
  proxy.value = data ?? null;
  window.$message?.success('已保存，新扫描立即生效');
}

async function clearProxy() {
  const { data, error } = await fetchClearProxySettings();
  if (!error && data) {
    proxy.value = data;
    proxyInput.value = '';
    window.$message?.success('已清除覆盖，回退到 xlens.yaml 配置');
  }
}

const proxySourceMeta = computed(() => {
  switch (proxy.value?.source) {
    case 'override':
      return { label: '运行时覆盖', type: 'warning' as const };
    case 'yaml':
      return { label: 'xlens.yaml', type: 'info' as const };
    default:
      return { label: '未配置（直连）', type: 'default' as const };
  }
});

async function load() {
  loading.value = true;
  const [polRes, pipeRes, capRes] = await Promise.all([
    fetchListPolicies(),
    fetchListPipelines(),
    fetchGetCapabilities(),
    loadProxy()
  ]);
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!pipeRes.error && pipeRes.data) pipelines.value = pipeRes.data.pipelines;
  if (!capRes.error && capRes.data) capabilities.value = capRes.data.capabilities;
  loading.value = false;
}

onMounted(load);

const presetMeta: Record<string, { desc: string; icon: string; color: string; exec: string }> = {
  stealth: { desc: '低速、低频、低并发，适合敏感目标', icon: 'mdi:incognito', color: '#64748b', exec: '低 QPS/PPS · 高延迟' },
  normal: { desc: '默认均衡策略', icon: 'mdi:scale-balance', color: '#16a34a', exec: '中等 QPS/PPS' },
  aggressive: { desc: '高并发、高频率，追求速度', icon: 'mdi:flash', color: '#d97706', exec: '高 QPS/PPS · 全端口' },
  custom: { desc: '请求级 override 自定义策略', icon: 'mdi:tune-variant', color: '#646cff', exec: '由请求指定' }
};

function pmeta(name: string) {
  return presetMeta[name] || { desc: '自定义预设', icon: 'mdi:cog', color: '#64748b', exec: '—' };
}

/** capability name → registry entry (input/output/phase) for the pipeline tooltips */
const capByName = computed(() => new Map(capabilities.value.map(c => [c.name, c])));

function capOf(name: string) {
  return capByName.value.get(name);
}
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <NSpace vertical :size="16">
      <!-- 全局代理（运行时覆盖，新扫描立即生效） -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>全局代理</span>
            <NTag size="small" :bordered="false" :type="proxySourceMeta.type">{{ proxySourceMeta.label }}</NTag>
          </div>
        </template>
        <template #header-extra>
          <span v-if="proxy?.source === 'override'" class="text-xs text-gray-400">yaml 值: {{ proxy.yaml_url || '（空）' }}</span>
        </template>
        <div class="space-y-3">
          <div class="text-sm text-gray-600">
            当前生效：
            <span class="font-mono">{{ proxy?.url || '直连（未配置代理）' }}</span>
          </div>
          <div class="flex items-center gap-2">
            <NInput
              v-model:value="proxyInput"
              class="max-w-md"
              placeholder="http://127.0.0.1:7890 或 socks5://127.0.0.1:1080（空 = 显式直连）"
              clearable
              @keyup.enter="saveProxy"
            />
            <NButton type="primary" :loading="proxySaving" @click="saveProxy">保存</NButton>
            <NPopconfirm v-if="proxy?.source === 'override'" @positive-click="clearProxy">
              <template #trigger>
                <NButton>清除覆盖</NButton>
              </template>
              清除运行时覆盖，回退到 xlens.yaml 的 proxy.url？
            </NPopconfirm>
          </div>
          <div v-if="proxyErr" class="text-sm text-error">{{ proxyErr }}</div>
          <NAlert :bordered="false" type="info" class="!text-xs">
            支持 http://、https://、socks5://。代理只在项目开启「经代理扫描」（use_proxy）后对该项目生效；
            naabu 仅支持 socks5，dnsx/tlsx 不走代理。
            <b>正在运行的扫描不受影响</b>（其策略快照已固化），新扫描立即使用新代理。
            流量捕获代理（capture_*）的变更仍需重启服务。
          </NAlert>
        </div>
      </NCard>

      <!-- 策略 Preset -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>策略 Preset</template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
          <NCard v-for="p in presets" :key="p" :bordered="false" class="card-wrapper" size="small">
            <div class="flex items-center gap-3">
              <div
                class="flex h-10 w-10 items-center justify-center rounded-lg"
                :style="{ background: `${pmeta(p).color}14`, color: pmeta(p).color }"
              >
                <SvgIcon :icon="pmeta(p).icon" class="text-xl" />
              </div>
              <div>
                <div class="font-mono font-medium">{{ p }}</div>
                <div class="text-xs text-gray-400">{{ pmeta(p).exec }}</div>
              </div>
            </div>
            <p class="mt-3 text-sm text-gray-600">{{ pmeta(p).desc }}</p>
          </NCard>
        </div>
        <NEmpty v-if="!presets.length && !loading" description="暂无策略预设" />
      </NCard>

      <!-- Pipeline 模板（只读） -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>Pipeline 模板</span>
            <NTag size="small" :bordered="false" type="default">只读</NTag>
          </div>
        </template>
        <template #header-extra>
          <span class="text-xs text-gray-400">编辑能力后续版本开放</span>
        </template>
        <NEmpty v-if="!pipelines.length && !loading" description="暂无 Pipeline 模板" />
        <NSpace v-else vertical :size="12">
          <div v-for="pl in pipelines" :key="pl.name" class="rounded-lg border border-gray-100 p-3">
            <div class="mb-3 flex items-center gap-2">
              <SvgIcon icon="mdi:sitemap-outline" class="text-base text-primary" />
              <span class="font-mono text-sm font-medium">{{ pl.name }}</span>
              <span class="text-xs text-gray-400">{{ pl.stages.length }} 阶段</span>
            </div>
            <div class="flex flex-wrap items-center gap-1">
              <template v-for="(st, i) in pl.stages" :key="st.name">
                <NTooltip v-if="capOf(st.capability)" trigger="hover">
                  <template #trigger>
                    <div
                      class="flex items-center gap-1.5 rounded border px-2 py-1 text-xs"
                      :class="st.optional ? 'border-dashed border-gray-300 text-gray-500' : 'border-gray-200 text-gray-700'"
                    >
                      <span class="font-mono">{{ st.capability }}</span>
                      <NTag v-if="st.feedback" size="tiny" :bordered="false" type="info">反馈</NTag>
                      <NTag v-if="st.optional" size="tiny" :bordered="false">可选</NTag>
                    </div>
                  </template>
                  <div class="text-xs">
                    <div class="font-mono font-medium">{{ st.capability }}</div>
                    <div class="mt-1 text-gray-300">输入：{{ capOf(st.capability)?.input || '—' }}</div>
                    <div class="text-gray-300">输出：{{ capOf(st.capability)?.output || '—' }}</div>
                    <div class="text-gray-300">阶段：phase {{ capOf(st.capability)?.phase }}</div>
                  </div>
                </NTooltip>
                <div v-else class="rounded border border-gray-200 px-2 py-1 font-mono text-xs text-gray-700">
                  {{ st.capability }}
                </div>
                <SvgIcon v-if="i < pl.stages.length - 1" icon="mdi:chevron-right" class="text-sm text-gray-300" />
              </template>
            </div>
          </div>
        </NSpace>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>