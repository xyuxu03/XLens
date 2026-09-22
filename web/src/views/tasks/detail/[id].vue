<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NTag, NProgress, NButton } from 'naive-ui';
import ScanAssetTable from '@/components/custom/scan-asset-table/index.vue';
import {
  fetchGetScan,
  fetchScanResults,
  fetchCancelScan,
  fetchPauseScan,
  fetchResumeScan,
  fetchRetryScan
} from '@/service/api';
import { scanStatusMeta, stageStatusMeta, formatDuration, formatFromNow } from '@/utils/format';

const route = useRoute();
const router = useRouter();
const scanId = route.params.id as string;

const loading = ref(false);
const detail = ref<Api.Scan.ScanDetail | null>(null);
const results = ref<Api.Scan.ScanResults | null>(null);
const activeTab = ref('overview');
let poll: ReturnType<typeof setInterval> | null = null;

async function load() {
  loading.value = true;
  const [scanRes, resRes] = await Promise.all([fetchGetScan(scanId), fetchScanResults(scanId)]);
  if (!scanRes.error && scanRes.data) detail.value = scanRes.data;
  if (!resRes.error && resRes.data) results.value = resRes.data;
  loading.value = false;
  // Live progress while the scan runs (the raw event stream was removed from
  // the UI; a light poll keeps progress/stage tables fresh).
  const st = detail.value?.status;
  if (poll && (!st || st === 'completed' || st === 'failed' || st === 'cancelled')) {
    if (poll) clearInterval(poll);
    poll = null;
  }
}

onMounted(() => {
  load();
  poll = setInterval(load, 5000);
});

onUnmounted(() => {
  if (poll) clearInterval(poll);
});

async function doAction(action: 'cancel' | 'pause' | 'resume' | 'retry') {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scanId);
  if (!error) load();
}

const scan = computed(() => detail.value);
const stages = computed(() => detail.value?.stages ?? []);
const assets = computed(() => results.value?.assets ?? []);

const progressPercent = computed(() => {
  if (!scan.value || !scan.value.progress.total_jobs) return 0;
  return Math.round((scan.value.progress.done / scan.value.progress.total_jobs) * 100);
});

/** fixed recon-phase tabs → asset type filter */
const tabs: { name: string; label: string; types: Api.Asset.AssetType[] }[] = [
  { name: 'root', label: '根域名', types: ['domain'] },
  { name: 'subdomain', label: '子域名', types: ['subdomain'] },
  { name: 'dns', label: 'DNS', types: ['ip', 'cdn', 'asn'] },
  { name: 'ipport', label: 'IP端口', types: ['ip', 'port'] },
  { name: 'web', label: 'WEB路径', types: ['url', 'webapp', 'service', 'endpoint'] },
  { name: 'vuln', label: '漏洞', types: ['vulnerability'] }
];

function assetsOf(types: Api.Asset.AssetType[]) {
  return assets.value.filter(a => types.includes(a.type));
}

function tabCount(types: Api.Asset.AssetType[]) {
  return assetsOf(types).length;
}

/** per-type counts for the overview */
const typeCounts = computed(() => {
  const map = new Map<Api.Asset.AssetType, number>();
  for (const a of assets.value) map.set(a.type, (map.get(a.type) || 0) + 1);
  return [...map.entries()].map(([type, count]) => ({ type, count })).sort((a, b) => b.count - a.count);
});

/** target overview: the scan's root target (first domain/subdomain asset) */
const target = computed(() => {
  const d = assets.value.find(a => a.type === 'domain' || a.type === 'subdomain');
  return d?.value || scanId;
});

const stageColumns = [
  { title: 'Stage', key: 'name', width: 130, render: (row: Api.Scan.Stage) => h('span', { class: 'font-mono' }, row.name) },
  { title: '能力', key: 'capability', width: 120, render: (row: Api.Scan.Stage) => h('span', { class: 'font-mono text-xs text-gray-500' }, row.capability) },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (row: Api.Scan.Stage) => {
      const m = stageStatusMeta(row.status);
      return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label });
    }
  },
  { title: '轮次', key: 'round', width: 70 },
  {
    title: 'Jobs',
    key: 'jobs',
    width: 110,
    render: (row: Api.Scan.Stage) => h('span', { class: 'font-mono text-xs tabular-nums' }, `${row.done_jobs}/${row.total_jobs}`)
  },
  { title: '发现', key: 'findings', width: 70 },
  {
    title: '进度',
    key: 'progress',
    width: 140,
    render: (row: Api.Scan.Stage) =>
      h(NProgress, { type: 'line', percentage: row.total_jobs ? Math.round((row.done_jobs / row.total_jobs) * 100) : 0, height: 4, showIndicator: false })
  },
  { title: '耗时', key: 'duration', width: 100, render: (row: Api.Scan.Stage) => formatDuration(row.started_at, row.finished_at) }
];
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <!-- header -->
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-start justify-between">
          <div>
            <div class="flex items-center gap-3">
              <a class="text-sm text-gray-400 hover:text-primary" @click="router.back()">← 返回</a>
              <span class="font-mono text-sm text-gray-500">{{ scan?.id }}</span>
              <NTag v-if="scan" size="small" :type="scanStatusMeta(scan.status).color" :bordered="false">
                {{ scanStatusMeta(scan.status).label }}
              </NTag>
            </div>
            <div class="mt-2 text-lg font-medium">{{ scan?.pipeline || '—' }}</div>
            <div class="mt-1 text-xs text-gray-400">创建于 {{ formatFromNow(scan?.created_at) }} · 目标集 {{ scan?.target_set_id }}</div>
            <div v-if="scan?.error" class="mt-2 rounded bg-red-50 px-2 py-1 text-xs text-red-600">{{ scan.error }}</div>
          </div>
          <NSpace :size="8">
            <NButton v-if="scan?.status === 'running'" size="small" type="warning" @click="doAction('pause')">暂停</NButton>
            <NButton v-if="scan?.status === 'paused'" size="small" type="info" @click="doAction('resume')">恢复</NButton>
            <NButton v-if="scan?.status === 'failed'" size="small" type="warning" @click="doAction('retry')">重试</NButton>
            <NButton v-if="scan && ['running', 'paused', 'pending'].includes(scan.status)" size="small" type="error" @click="doAction('cancel')">取消</NButton>
            <NButton size="small" @click="load">刷新</NButton>
          </NSpace>
        </div>
      </NCard>

      <!-- tabs -->
      <NCard :bordered="false" class="card-wrapper">
        <NTabs v-model:value="activeTab" type="line" size="small">
          <NTab name="overview" tab="概览" />
          <NTab v-for="t in tabs" :key="t.name" :name="t.name" :tab="`${t.label} (${tabCount(t.types)})`" />
        </NTabs>

        <div class="pt-3">
          <!-- overview -->
          <div v-show="activeTab === 'overview'">
            <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 m:3">
              <NGi span="1 m:2">
                <NCard title="目标概览" :bordered="false" class="card-wrapper" size="small">
                  <NDescriptions :column="1" label-placement="left" size="small" bordered>
                    <NDescriptionsItem label="目标">{{ target }}</NDescriptionsItem>
                    <NDescriptionsItem label="资产总数">{{ assets.length }}</NDescriptionsItem>
                  </NDescriptions>
                </NCard>
              </NGi>
              <NGi span="1 m:1">
                <NCard title="资产分布" :bordered="false" class="card-wrapper" size="small">
                  <div class="flex max-h-44 flex-col gap-1.5 overflow-auto">
                    <div v-for="c in typeCounts" :key="c.type" class="flex items-center justify-between text-sm">
                      <span class="font-mono text-gray-600">{{ c.type }}</span>
                      <span class="tabular-nums text-gray-800">{{ c.count }}</span>
                    </div>
                    <NEmpty v-if="!typeCounts.length" size="small" />
                  </div>
                </NCard>
              </NGi>
            </NGrid>

            <NCard title="扫描进度" :bordered="false" class="card-wrapper mt-4" size="small">
              <NProgress type="line" :percentage="progressPercent" :height="8" :border-radius="4" indicator-placement="inside" />
              <div class="mt-3 grid grid-cols-4 gap-4 text-sm">
                <div><div class="text-gray-400">总数</div><div class="font-mono tabular-nums">{{ scan?.progress.total_jobs ?? 0 }}</div></div>
                <div><div class="text-gray-400">完成</div><div class="font-mono tabular-nums text-green-600">{{ scan?.progress.done ?? 0 }}</div></div>
                <div><div class="text-gray-400">运行中</div><div class="font-mono tabular-nums text-blue-500">{{ scan?.progress.running ?? 0 }}</div></div>
                <div><div class="text-gray-400">失败</div><div class="font-mono tabular-nums text-red-500">{{ scan?.progress.failed ?? 0 }}</div></div>
              </div>
            </NCard>

            <NCard title="Stage" :bordered="false" class="card-wrapper mt-4" size="small">
              <NDataTable :columns="stageColumns" :data="stages" :loading="loading" :bordered="false" size="small" :single-line="false" />
            </NCard>
          </div>

          <!-- recon-phase asset tabs -->
          <div v-for="t in tabs" v-show="activeTab === t.name" :key="t.name">
            <ScanAssetTable :assets="assetsOf(t.types)" />
          </div>
        </div>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
