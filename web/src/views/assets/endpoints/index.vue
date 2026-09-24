<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import { NTag } from 'naive-ui';
import { fetchListEndpointsPaged } from '@/service/api';
import { formatFromNow } from '@/utils/format';

const route = useRoute();
const loading = ref(false);
const endpoints = ref<Api.Endpoint.Endpoint[]>([]);
const page = ref(1);
const total = ref(0);
const PAGE = 100;

async function load() {
  loading.value = true;
  const { data, error } = await fetchListEndpointsPaged({
    limit: PAGE,
    offset: (page.value - 1) * PAGE
  });
  if (!error && data) {
    endpoints.value = data.items ?? [];
    total.value = data.total ?? 0;
  }
  loading.value = false;
}

onMounted(load);

const confidenceColor: Record<Api.Endpoint.EndpointConfidence, 'default' | 'success' | 'warning'> = {
  authoritative: 'success',
  candidate: 'warning',
  weak: 'default'
};

const sourceColor: Record<Api.Endpoint.EndpointSource, string> = {
  openapi: 'text-green-500',
  graphql: 'text-purple-500',
  katana: 'text-blue-500',
  js: 'text-orange-500',
  form: 'text-yellow-500',
  response: 'text-gray-500',
  manual: 'text-gray-400'
};

const columns = [
  {
    title: '方法',
    key: 'method',
    width: 80,
    render: (row: Api.Endpoint.Endpoint) => h('span', { class: 'font-mono text-xs font-medium' }, row.method)
  },
  { title: 'URL', key: 'url', render: (row: Api.Endpoint.Endpoint) => h('span', { class: 'font-mono text-sm' }, row.url) },
  {
    title: '参数',
    key: 'params',
    width: 160,
    render: (row: Api.Endpoint.Endpoint) =>
      h('span', { class: 'font-mono text-xs text-gray-500' }, row.params?.map(p => p.name).join(', ') || '—')
  },
  { title: '状态码', key: 'status_code', width: 80, render: (row: Api.Endpoint.Endpoint) => row.status_code || '—' },
  {
    title: '来源',
    key: 'source',
    width: 100,
    render: (row: Api.Endpoint.Endpoint) => h('span', { class: `font-mono text-xs ${sourceColor[row.source]}` }, row.source)
  },
  {
    title: '来源文件',
    key: 'from',
    width: 220,
    ellipsis: { tooltip: true },
    render: (row: Api.Endpoint.Endpoint) =>
      row.from ? h('a', { class: 'font-mono text-xs text-primary', href: row.from, target: '_blank' }, row.from) : '—'
  },
  {
    title: '置信度',
    key: 'confidence',
    width: 110,
    render: (row: Api.Endpoint.Endpoint) => h(NTag, { size: 'small', type: confidenceColor[row.confidence], bordered: false }, { default: () => row.confidence })
  },
  { title: '最近发现', key: 'last_seen', width: 120, render: (row: Api.Endpoint.Endpoint) => formatFromNow(row.last_seen) }
];
</script>

<template>
  <div class="h-full p-4">
    <NCard :bordered="false" class="card-wrapper">
      <template #header>
        <div class="flex items-center gap-2">
          <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-xl" />
          <span class="text-base font-medium">端点 / API</span>
        </div>
      </template>
      <template #header-extra>
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
      </template>
      <NDataTable :columns="columns" :data="endpoints" :loading="loading" :bordered="false" size="small" :single-line="false">
        <template #empty><NEmpty description="暂无端点" /></template>
      </NDataTable>
      <div v-if="total > PAGE" class="mt-3 flex justify-end">
        <NPagination v-model:page="page" :item-count="total" :page-size="PAGE" size="small" @update:page="load" />
      </div>
    </NCard>
  </div>
</template>

<style scoped></style>
