<script setup lang="ts">
import { h, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchListAssetsPaged } from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';
import AssetGraphDrawer from '@/components/custom/asset-graph-drawer/index.vue';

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
const total = ref(0);
const graphVisible = ref(false);
const graphAssetId = ref<string | undefined>(undefined);

function openGraph(asset: Api.Asset.Asset) {
  graphAssetId.value = asset.id;
  graphVisible.value = true;
}

/** server-side paging with the total envelope (with_total=1) */
async function load() {
  loading.value = true;
  const { data, error } = await fetchListAssetsPaged({
    limit: PAGE,
    offset: (page.value - 1) * PAGE,
    type: props.types.join(','),
    project_id: props.projectId,
    search: search.value || undefined
  });
  if (!error && data) {
    assets.value = data.items ?? [];
    total.value = data.total ?? 0;
  } else if (error) {
    assets.value = [];
    total.value = 0;
  }
  loading.value = false;
}

onMounted(load);
watch(() => [props.types, props.projectId], () => {
  page.value = 1;
  load();
});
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
  if (asset.type === 'secret' && asset.attrs?.from) {
    try {
      const u = new URL(String(asset.attrs.from));
      const scheme = u.protocol.replace(/:$/, '');
      router.push({ path: '/profile', query: { kind: 'webapp', subject: `${scheme}://${u.host}` } });
      return;
    } catch {
      /* fall through to the default mapping */
    }
  }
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
  { title: '最近发现', key: 'last_seen', width: 130, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) },
  {
    title: '操作',
    key: 'actions',
    width: 110,
    render: (row: Api.Asset.Asset) =>
      h('div', { class: 'flex gap-2' }, [
        h('a', { class: 'text-sm text-primary', onClick: () => goProfile(row) }, '画像'),
        h('a', { class: 'text-sm text-primary', onClick: () => openGraph(row) }, '图谱')
      ])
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

      <!-- server-side pager with the real total (hidden on empty/single page) -->
      <div v-if="total > PAGE" class="mt-3 flex items-center justify-end">
        <NPagination v-model:page="page" :item-count="total" :page-size="PAGE" size="small" />
      </div>
    </div>
    <AssetGraphDrawer v-model:show="graphVisible" :asset-id="graphAssetId" />
  </NCard>
</template>

<style scoped></style>
