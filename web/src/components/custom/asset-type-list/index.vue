<script setup lang="ts">
import { h, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchListAssets } from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';

const props = defineProps<{
  /** one or more asset types fetched as a single merged, paginated list */
  types: Api.Asset.AssetType[];
  /** project scoping (project detail tabs) */
  projectId?: string;
}>();

const router = useRouter();

const PAGE = 50;

const loading = ref(false);
const assets = ref<Api.Asset.Asset[]>([]);
const searchInput = ref('');
const search = ref('');
const page = ref(1);
const hasMore = ref(false);

/** server-side paging with a hasMore probe (limit+1) */
async function load() {
  loading.value = true;
  const { data, error } = await fetchListAssets({
    limit: PAGE + 1,
    offset: (page.value - 1) * PAGE,
    type: props.types.join(','),
    project_id: props.projectId,
    search: search.value || undefined
  });
  if (!error && data) {
    hasMore.value = data.length > PAGE;
    assets.value = data.slice(0, PAGE);
  } else if (error) {
    assets.value = [];
    hasMore.value = false;
  }
  loading.value = false;
}

onMounted(load);
watch(() => [props.types, props.projectId], load);
watch(page, load);

let debounce: ReturnType<typeof setTimeout> | null = null;
watch(searchInput, v => {
  if (debounce) clearTimeout(debounce);
  debounce = setTimeout(() => {
    search.value = v.trim();
    page.value = 1;
    if (page.value === 1) load();
  }, 400);
});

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
  <NCard :bordered="false" class="card-wrapper h-full">
    <template #header-extra>
      <NSpace :size="12" align="center">
        <NInput v-model:value="searchInput" placeholder="搜索…" size="small" clearable style="width: 200px" />
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
      </NSpace>
    </template>
    <div class="flex h-full min-h-420px flex-col">
      <NDataTable
        :columns="columns"
        :data="assets"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="min-h-0 flex-1"
      >
        <template #empty>
          <NEmpty description="暂无资产" size="large" class="py-12" />
        </template>
      </NDataTable>

      <!-- server-side pager -->
      <div class="mt-3 flex items-center justify-end gap-3 text-sm">
        <span class="text-xs text-gray-400">每页 {{ PAGE }} 条</span>
        <NSpace :size="6">
          <NButton size="small" quaternary :disabled="page <= 1" @click="page--">上一页</NButton>
          <span class="inline-flex h-26px items-center px-2 font-mono text-xs text-gray-500">第 {{ page }} 页</span>
          <NButton size="small" quaternary :disabled="!hasMore" @click="page++">下一页</NButton>
        </NSpace>
      </div>
    </div>
  </NCard>
</template>

<style scoped></style>
