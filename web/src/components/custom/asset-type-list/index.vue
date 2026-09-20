<script setup lang="ts">
import { h, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchListAssets } from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';

const props = defineProps<{
  type: Api.Asset.AssetType;
}>();

const router = useRouter();
const loading = ref(false);
const assets = ref<Api.Asset.Asset[]>([]);
const search = ref('');

async function load() {
  loading.value = true;
  const { data, error } = await fetchListAssets({ limit: 200, type: props.type, search: search.value || undefined });
  if (!error && data) assets.value = data;
  loading.value = false;
}

onMounted(load);
watch(() => props.type, load);

function goProfile(asset: Api.Asset.Asset) {
  router.push({ path: '/profile', query: { kind: profileKindForAssetType(asset.type), subject: asset.value } });
}

const columns = [
  {
    title: '值',
    key: 'value',
    render: (row: Api.Asset.Asset) => h('span', { class: 'font-mono text-sm' }, row.value)
  },
  {
    title: '属性',
    key: 'attrs',
    render: (row: Api.Asset.Asset) =>
      h(
        'div',
        { class: 'flex flex-wrap gap-1' },
        row.attrs
          ? Object.entries(row.attrs).map(([k, v]) => h('span', { class: 'rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs text-gray-500' }, `${k}: ${String(v)}`))
          : '—'
      )
  },
  {
    title: '来源扫描',
    key: 'source_scan_id',
    width: 120,
    render: (row: Api.Asset.Asset) => h('span', { class: 'font-mono text-xs text-gray-500' }, row.source_scan_id || '—')
  },
  { title: '最近发现', key: 'last_seen', width: 130, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) },
  {
    title: '操作',
    key: 'actions',
    width: 80,
    render: (row: Api.Asset.Asset) => h('a', { class: 'text-sm text-primary', onClick: () => goProfile(row) }, '画像')
  }
];
</script>

<template>
  <div class="h-full p-4">
    <NCard :bordered="false" class="card-wrapper">
      <template #header-extra>
        <NSpace :size="12" align="center">
          <NInput v-model:value="search" placeholder="搜索…" size="small" clearable style="width: 200px" @update:value="load" />
          <NButton size="small" @click="load">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
            刷新
          </NButton>
        </NSpace>
      </template>
      <NDataTable :columns="columns" :data="assets" :loading="loading" :bordered="false" size="small" :single-line="false" flex-height class="h-full">
        <template #empty><NEmpty description="暂无资产" /></template>
      </NDataTable>
    </NCard>
  </div>
</template>

<style scoped></style>
