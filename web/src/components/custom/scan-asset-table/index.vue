<script setup lang="ts">
import { h } from 'vue';
import { formatFromNow } from '@/utils/format';

defineProps<{
  assets: Api.Asset.Asset[];
}>();

const columns = [
  { title: '类型', key: 'type', width: 110, render: (row: Api.Asset.Asset) => h('span', { class: 'font-mono text-xs' }, row.type) },
  { title: '值', key: 'value', render: (row: Api.Asset.Asset) => h('span', { class: 'font-mono text-sm' }, row.value) },
  {
    title: '属性',
    key: 'attrs',
    render: (row: Api.Asset.Asset) =>
      h('span', { class: 'font-mono text-xs text-gray-500' }, row.attrs ? Object.entries(row.attrs).map(([k, v]) => `${k}=${String(v)}`).join(' ') : '—')
  },
  { title: '最近发现', key: 'last_seen', width: 120, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) }
];
</script>

<template>
  <NDataTable
    :columns="columns"
    :data="assets"
    :bordered="false"
    size="small"
    :single-line="false"
    :pagination="assets.length > 20 ? { pageSize: 20 } : false"
  >
    <template #empty><NEmpty description="暂无该类型资产" /></template>
  </NDataTable>
</template>

<style scoped></style>
