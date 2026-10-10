<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue';
import { NTag, NProgress } from 'naive-ui';
import { useRouter } from 'vue-router';
import { fetchListScans, fetchListAssets } from '@/service/api';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';

const router = useRouter();
const loading = ref(false);
const scans = ref<Api.Scan.Scan[]>([]);
const assets = ref<Api.Asset.Asset[]>([]);

async function load() {
  loading.value = true;
  const [scanRes, assetRes] = await Promise.all([
    fetchListScans({ limit: 100 }),
    fetchListAssets({ limit: 1000 })
  ]);
  if (!scanRes.error && scanRes.data) scans.value = scanRes.data;
  if (!assetRes.error && assetRes.data) assets.value = assetRes.data;
  loading.value = false;
}

onMounted(load);

const metricCards = computed(() => [
  { label: '扫描总数', value: scans.value.length, icon: 'mdi:radar', color: '#0ea5e9' },
  { label: '运行中', value: scans.value.filter(s => s.status === 'running').length, icon: 'mdi:play-circle', color: '#2080f0' },
  { label: '资产总数', value: assets.value.length, icon: 'mdi:database', color: '#16a34a' },
  { label: '漏洞发现', value: assets.value.filter(a => a.type === 'vulnerability').length, icon: 'mdi:shield-alert', color: '#dc2626' }
]);

const assetTypeCounts = computed(() => {
  const counts = new Map<Api.Asset.AssetType, number>();
  for (const a of assets.value) counts.set(a.type, (counts.get(a.type) || 0) + 1);
  return [...counts.entries()]
    .map(([type, count]) => ({ type, count }))
    .sort((a, b) => b.count - a.count);
});

const scanStatusCounts = computed(() => {
  const counts = new Map<Api.Scan.ScanStatus, number>();
  for (const s of scans.value) counts.set(s.status, (counts.get(s.status) || 0) + 1);
  return [...counts.entries()].map(([status, count]) => ({ status, count, meta: scanStatusMeta(status) }));
});

const recentScans = computed(() => scans.value.slice(0, 8));

const recentScansColumns = [
  { title: 'ID', key: 'seq', width: 70, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono font-medium tabular-nums' }, `#${row.seq}`) },
  { title: 'Pipeline', key: 'pipeline', width: 140, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono' }, row.pipeline) },
  {
    title: '状态',
    key: 'status',
    width: 110,
    render: (row: Api.Scan.Scan) => {
      const m = scanStatusMeta(row.status);
      return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label });
    }
  },
  {
    title: '进度',
    key: 'progress',
    width: 140,
    render: (row: Api.Scan.Scan) =>
      h(NProgress, {
        type: 'line',
        percentage: row.progress.total_jobs ? Math.round((row.progress.done / row.progress.total_jobs) * 100) : 0,
        height: 4,
        showIndicator: false
      })
  },
  { title: '发现', key: 'findings', width: 70, render: (row: Api.Scan.Scan) => row.progress.findings },
  { title: '耗时', key: 'duration', width: 110, render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at) },
  { title: '创建', key: 'created_at', render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) }
];
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 s:2 m:4">
        <NGi v-for="card in metricCards" :key="card.label">
          <NCard :bordered="false" class="card-wrapper">
            <div class="flex items-center justify-between">
              <div>
                <div class="text-sm opacity-60">{{ card.label }}</div>
                <div class="mt-1 text-2xl font-semibold tabular-nums">{{ card.value }}</div>
              </div>
              <div class="flex h-12 w-12 items-center justify-center rounded-lg" :style="{ background: `${card.color}14`, color: card.color }">
                <SvgIcon :icon="card.icon" class="text-2xl" />
              </div>
            </div>
          </NCard>
        </NGi>
      </NGrid>

      <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 m:2">
        <NGi>
          <NCard title="扫描状态分布" :bordered="false" class="card-wrapper">
            <div v-if="scanStatusCounts.length" class="grid h-56 grid-cols-2 gap-x-6 gap-y-2 overflow-auto">
              <div v-for="s in scanStatusCounts" :key="s.status" class="flex items-center justify-between text-sm">
                <div class="flex items-center gap-2">
                  <span
                    class="inline-block h-2 w-2 rounded-full"
                    :style="{ background: s.meta.color === 'info' ? '#2080f0' : s.meta.color === 'success' ? '#16a34a' : s.meta.color === 'error' ? '#dc2626' : s.meta.color === 'warning' ? '#d97706' : '#cbd5e1' }"
                  />
                  <span class="opacity-70">{{ s.meta.label }}</span>
                </div>
                <span class="font-mono tabular-nums font-medium">{{ s.count }}</span>
              </div>
            </div>
            <NEmpty v-else class="h-56 flex-col-center" size="small" />
          </NCard>
        </NGi>
        <NGi>
          <NCard title="资产分布" :bordered="false" class="card-wrapper">
            <div v-if="assetTypeCounts.length" class="grid h-56 grid-cols-2 gap-x-6 gap-y-2 overflow-auto">
              <div v-for="item in assetTypeCounts" :key="item.type" class="flex items-center justify-between text-sm">
                <span class="font-mono opacity-70">{{ item.type }}</span>
                <span class="tabular-nums font-medium">{{ item.count }}</span>
              </div>
            </div>
            <NEmpty v-else class="h-56 flex-col-center" size="small" />
          </NCard>
        </NGi>
      </NGrid>

      <NCard title="近期扫描" :bordered="false" class="card-wrapper">
        <NDataTable
          :columns="recentScansColumns"
          :data="recentScans"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
          :row-props="(row: Api.Scan.Scan) => ({ style: 'cursor: pointer', onClick: () => router.push(`/tasks/detail/${row.id}`) })"
        >
          <template #empty><NEmpty description="暂无扫描" /></template>
        </NDataTable>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
