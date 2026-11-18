<script setup lang="ts">
import { computed, ref } from 'vue';
import { NButton, NCode, NEmpty, NSpin, NTag, NTooltip } from 'naive-ui';
import { createAITargetJS } from '@/service/api';
import { copyToClipboard } from '@/utils/clipboard';

/**
 * 资产详情内嵌的「AI API 发现」面板：服务端抓取目标同源 JS，交给模型
 * 提取接口候选（source=agent），结果仅入 ai_endpoint_candidate（规则
 * 复现才会提升为正式资产），面板内提供 cURL 复制便于人工复测。
 */
const props = defineProps<{
  asset: Api.Asset.Asset;
}>();

const loading = ref(false);
const result = ref<Api.AI.JSAnalyzeResult | null>(null);
const error = ref('');

const origin = computed<string>(() => {
  const raw = props.asset.value;
  try {
    const u = new URL(raw.startsWith('http') ? raw : `https://${raw}`);
    return `${u.protocol}//${u.host}`;
  } catch {
    return '';
  }
});

const endpoints = computed<Api.AI.JSEndpoint[]>(() => result.value?.endpoints ?? []);

async function run() {
  loading.value = true;
  error.value = '';
  result.value = null;
  const { data, error: err } = await createAITargetJS({ project_id: props.asset.project_id, asset_id: props.asset.id });
  loading.value = false;
  if (err) {
    error.value = typeof err === 'string' ? err : (err as { message?: string })?.message || 'AI 分析失败';
    return;
  }
  result.value = data ?? null;
  if (data && !data.endpoints.length) {
    error.value = '未从 JS 中发现可确认的接口调用';
  }
}

function fullURL(ep: Api.AI.JSEndpoint) {
  return ep.url.startsWith('http') ? ep.url : origin.value + ep.url;
}

function buildCurl(ep: Api.AI.JSEndpoint) {
  const url = fullURL(ep);
  const params = ep.params ?? [];
  const query = params.filter(p => p.in === 'query');
  const body = params.filter(p => p.in === 'body');
  let curl = `curl -X ${ep.method} '${url}${query.length ? '?' + query.map(p => `${p.name}=`).join('&') : ''}'`;
  if (ep.auth_required) curl += " \\\n  -H 'Authorization: Bearer <token>'";
  if (body.length && ['POST', 'PUT', 'PATCH'].includes(ep.method)) {
    curl += ` \\\n  -H 'Content-Type: application/json' \\\n  -d '{ ${body.map(p => `"${p.name}": null`).join(', ')} }'`;
  }
  return curl;
}

async function copyCurl(ep: Api.AI.JSEndpoint) {
  if (await copyToClipboard(buildCurl(ep))) window.$message?.success('cURL 已复制');
}
</script>

<template>
  <div class="ai-js-panel flex-col gap-8px">
    <div class="flex-y-center justify-between gap-8px">
      <span class="text-sm font-600">AI API 发现</span>
      <NButton size="tiny" type="primary" secondary :loading="loading" @click="run">
        {{ loading ? '分析中…' : result ? '重新分析' : '开始分析' }}
      </NButton>
    </div>

    <div v-if="loading" class="flex-y-center gap-8px text-sm text-secondary">
      <NSpin size="small" :stroke-width="14" />
      抓取同源 JS 并交由模型提取接口（最长可达 1-2 分钟）…
    </div>
    <div v-else-if="error" class="text-sm text-error">{{ error }}</div>

    <template v-if="endpoints.length">
      <div class="flex-y-center gap-6px text-xs text-secondary">
        <NTag size="tiny" type="info" :bordered="false">agent</NTag>
        <span>发现 {{ endpoints.length }} 个接口候选（规则复现后才入库为正式资产）</span>
        <NTag v-if="result?.run?.cache_hit" size="tiny" :bordered="false">缓存命中</NTag>
      </div>
      <div class="flex-col gap-6px">
        <div v-for="(ep, i) in endpoints" :key="i" class="rounded-4px border border-solid border-[var(--n-border-color)] p-8px">
          <div class="flex-y-center gap-6px flex-wrap">
            <NTag size="tiny" :type="ep.method === 'GET' ? 'success' : 'warning'" :bordered="false" class="font-mono">
              {{ ep.method }}
            </NTag>
            <NTooltip trigger="hover">
              <template #trigger>
                <span class="font-mono text-sm break-all">{{ ep.url }}</span>
              </template>
              <span class="font-mono">{{ fullURL(ep) }}</span>
            </NTooltip>
            <NTag v-if="ep.confidence === 'weak'" size="tiny" type="warning" :bordered="false">推测</NTag>
            <NTag v-if="ep.auth_required" size="tiny" type="error" :bordered="false">需认证</NTag>
            <span class="flex-1"></span>
            <NButton size="tiny" text @click="copyCurl(ep)">cURL</NButton>
          </div>
          <div v-if="ep.params?.length" class="mt-4px flex flex-wrap gap-4px">
            <NTag v-for="p in ep.params" :key="`${p.in}-${p.name}`" size="tiny" :bordered="false" class="font-mono">
              {{ p.in }}:{{ p.name }}{{ p.type ? `:${p.type}` : '' }}
            </NTag>
          </div>
          <NCode v-if="ep.from" :code="ep.from" language="text" class="mt-4px block text-xs" />
        </div>
      </div>
    </template>
    <NEmpty v-else-if="!loading && !error" description="尚未分析" size="small" />
  </div>
</template>
