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
const pageSizes = [50, 100, 200];
const pageSize = ref(100);

async function load() {
  loading.value = true;
  const { data, error } = await fetchListEndpointsPaged({
    limit: pageSize.value,
    offset: (page.value - 1) * pageSize.value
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
  response: 'opacity-70',
  manual: 'opacity-60'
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
      h('span', { class: 'font-mono text-xs opacity-70' }, row.params?.map(p => p.name).join(', ') || '—')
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
  <div class="flex-col h-full gap-12px">
    <!-- 标题栏：标题 + 刷新（XShell 三段式） -->
    <div class="flex-y-center gap-12px shrink-0">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        端点 / API
      </span>
      <div class="flex-1" />
      <NButton size="small" @click="load" class="shrink-0">
        <template #icon><SvgIcon icon="mdi:refresh" /></template>
        刷新
      </NButton>
    </div>

    <!-- 表格区撑满剩余高度 -->
    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="endpoints"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="暂无端点" /></template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker @update:page-size="page = 1; load()">
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>
  </div>
</template>

<style scoped></style>
