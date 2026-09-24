<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import SvgIcon from '@/components/custom/svg-icon.vue';
import { fetchAssetTypeCounts, fetchListAssetsPaged, fetchListProjects } from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';

const route = useRoute();
const router = useRouter();
const loading = ref(false);
const assets = ref<Api.Asset.Asset[]>([]);
const projectNames = ref<Record<string, string>>({});
const page = ref(1);
const total = ref(0);
const PAGE = 100;
const typeFilter = ref<Api.Asset.AssetType | ''>('');
const sinceRange = ref<'' | '24h' | '7d' | '30d'>('');
const search = ref('');

const typeIcon: Record<Api.Asset.AssetType, string> = {
  domain: 'mdi:domain',
  subdomain: 'mdi:domain-plus',
  ip: 'mdi:ip-outline',
  cidr: 'mdi:ip-network',
  port: 'mdi:ethernet-cable',
  service: 'mdi:web',
  url: 'mdi:link-variant',
  technology: 'mdi:chip',
  certificate: 'mdi:certificate',
  asn: 'mdi:map-marker-path',
  cdn: 'mdi:cloud-outline',
  waf: 'mdi:shield-check',
  vulnerability: 'mdi:shield-alert',
  endpoint: 'mdi:api',
  webapp: 'mdi:application',
  secret: 'mdi:key-outline'
};

const typeOptions = computed(() => [
  { label: '全部类型', value: '' },
  ...Object.keys(typeIcon).map(t => ({ label: t, value: t }))
]);

/** per-type counts from the backend counts endpoint (server-side GROUP BY) */
const counts = ref<{ type: Api.Asset.AssetType; count: number }[]>([]);

async function loadCounts() {
  const { data, error } = await fetchAssetTypeCounts();
  if (!error && data) {
    counts.value = Object.entries(data)
      .map(([type, count]) => ({ type: type as Api.Asset.AssetType, count }))
      .sort((a, b) => b.count - a.count);
  }
}

async function load() {
  loading.value = true;
  const { data, error } = await fetchListAssetsPaged({
    limit: PAGE,
    offset: (page.value - 1) * PAGE,
    type: typeFilter.value || undefined,
    since: sinceRange.value || undefined,
    search: search.value || undefined
  });
  if (!error && data) {
    assets.value = data.items ?? [];
    total.value = data.total ?? 0;
  }
  loading.value = false;
}

watch(page, load);

onMounted(() => {
  loadCounts();
  load();
  fetchListProjects().then(({ data, error }) => {
    if (!error && data) {
      const map: Record<string, string> = {};
      for (const proj of data) map[proj.id] = proj.name;
      projectNames.value = map;
    }
  });
});

function onFilter() {
  page.value = 1;
  load();
}

function goProfile(asset: Api.Asset.Asset) {
  router.push({ path: '/profile', query: { kind: profileKindForAssetType(asset.type), subject: asset.value } });
}

const columns = [
  {
    title: '类型',
    key: 'type',
    width: 130,
    render: (row: Api.Asset.Asset) =>
      h('div', { class: 'flex items-center gap-2' }, [
        h(SvgIcon, { icon: typeIcon[row.type] || 'mdi:circle-medium', class: 'text-base text-gray-400' }),
        h('span', { class: 'font-mono text-xs' }, row.type)
      ])
  },
  { title: '值', key: 'value', render: (row: Api.Asset.Asset) => h('span', { class: 'font-mono text-sm' }, row.value) },
  {
    title: '属性',
    key: 'attrs',
    render: (row: Api.Asset.Asset) =>
      h('span', { class: 'font-mono text-xs text-gray-500' }, row.attrs ? Object.keys(row.attrs).slice(0, 4).join(', ') : '—')
  },
  { title: '项目', key: 'project_id', width: 120, render: (row: Api.Asset.Asset) => h('span', { class: 'text-xs text-gray-500' }, projectNames.value[row.project_id] || '—') },
  { title: '最近发现', key: 'last_seen', width: 130, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) },
  { title: '操作', key: 'actions', width: 80, render: (row: Api.Asset.Asset) => h('a', { class: 'text-sm text-primary', onClick: () => goProfile(row) }, '画像') }
];
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <NGrid :x-gap="12" :y-gap="12" responsive="screen" item-responsive cols="2 s:3 m:6 l:8">
        <NGi v-for="c in counts" :key="c.type">
          <NCard
            :bordered="false"
            class="card-wrapper cursor-pointer transition hover:shadow-md"
            @click="() => { typeFilter = c.type; onFilter(); }"
          >
            <div class="flex items-center gap-2">
              <SvgIcon :icon="typeIcon[c.type] || 'mdi:circle-medium'" class="text-xl text-gray-400" />
              <div>
                <div class="font-mono text-xs text-gray-400">{{ c.type }}</div>
                <div class="text-lg font-semibold tabular-nums">{{ c.count }}</div>
              </div>
            </div>
          </NCard>
        </NGi>
      </NGrid>

      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-xl" />
            <span class="text-base font-medium">资产列表</span>
          </div>
        </template>
        <template #header-extra>
          <NSpace :size="12" align="center">
            <NInput v-model:value="search" placeholder="搜索资产值…" size="small" clearable style="width: 200px" @update:value="onFilter" />
            <NSelect v-model:value="typeFilter" :options="typeOptions" size="small" placeholder="类型" style="width: 160px" @update:value="onFilter" />
            <NSelect
              v-model:value="sinceRange"
              size="small"
              placeholder="全部时间"
              style="width: 150px"
              clearable
              :options="[
                { label: '近 24 小时新增', value: '24h' },
                { label: '近 7 天新增', value: '7d' },
                { label: '近 30 天新增', value: '30d' }
              ]"
              @update:value="onFilter"
            />
            <NButton size="small" @click="load">
              <template #icon><SvgIcon icon="mdi:refresh" /></template>
              刷新
            </NButton>
          </NSpace>
        </template>
        <NDataTable :columns="columns" :data="assets" :loading="loading" :bordered="false" size="small" :single-line="false">
          <template #empty><NEmpty description="暂无资产" /></template>
        </NDataTable>
        <div v-if="total > PAGE" class="mt-3 flex justify-end">
          <NPagination v-model:page="page" :item-count="total" :page-size="PAGE" size="small" />
        </div>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
