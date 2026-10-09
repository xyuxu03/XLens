<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NTag, NProgress, NButton, NDropdown, type DropdownOption } from 'naive-ui';
import ScanAssetTable from '@/components/custom/scan-asset-table/index.vue';
import {
  fetchGetScan,
  fetchScanResults,
  fetchScanTargets,
  fetchScanEvents,
  fetchCancelScan,
  fetchPauseScan,
  fetchResumeScan,
  fetchRetryScan,
  fetchScanDiff,
  fetchExportScanReport,
  fetchListStrategies
} from '@/service/api';
import { scanStatusMeta, stageStatusMeta, formatDuration, formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';

const route = useRoute();
const router = useRouter();
const scanId = route.params.id as string;

const loading = ref(false);
const detail = ref<Api.Scan.ScanDetail | null>(null);

/** Copy the raw UUID id (API/script addressing) without occupying the visual field. */
async function copyRawId() {
  if (!detail.value?.id) return;
  const ok = await copyToClipboard(detail.value.id);
  if (ok) window.$message?.success('原始 ID 已复制');
  else window.$message?.error('复制失败，请手动选择复制');
}

const results = ref<Api.Scan.ScanResults | null>(null);
const diff = ref<Api.Scan.ScanDiff | null>(null);
const events = ref<Api.Event.ScanEvent[]>([]);
/** the operator-entered input targets (for the 目标概览 field) */
const inputTargets = ref<Api.Scan.TargetSetView | null>(null);
const activeTab = ref('overview');
let poll: ReturnType<typeof setInterval> | null = null;

/** strategy name → title (discovery runs carry the strategy name in pipeline) */
const strategyTitles = ref<Record<string, string>>({});

async function load() {
  loading.value = true;
  const [scanRes, resRes, evRes, diffRes, targetsRes] = await Promise.all([
    fetchGetScan(scanId),
    fetchScanResults(scanId),
    fetchScanEvents(scanId, 0, 300),
    fetchScanDiff(scanId),
    fetchScanTargets(scanId)
  ]);
  if (!scanRes.error && scanRes.data) detail.value = scanRes.data;
  if (!resRes.error && resRes.data) results.value = resRes.data;
  if (!diffRes.error && diffRes.data) diff.value = diffRes.data;
  if (!targetsRes.error && targetsRes.data) inputTargets.value = targetsRes.data;
  if (!evRes.error && evRes.data) {
    // newest last for the timeline; cap the display list
    events.value = evRes.data.slice(-300);
  }
  loading.value = false;
  // Live progress while the scan runs (the raw event stream was removed from
  // the UI; a light poll keeps progress/stage tables fresh).
  const st = detail.value?.status;
  if (poll && (!st || st === 'completed' || st === 'failed' || st === 'cancelled')) {
    if (poll) clearInterval(poll);
    poll = null;
  }
}

onMounted(async () => {
  load();
  poll = setInterval(load, 5000);
  const { data, error } = await fetchListStrategies();
  if (!error && data) {
    const map: Record<string, string> = {};
    for (const s of data.strategies) map[s.name] = s.title;
    strategyTitles.value = map;
  }
});

onUnmounted(() => {
  if (poll) clearInterval(poll);
});

async function doAction(action: 'cancel' | 'pause' | 'resume' | 'retry') {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scanId);
  if (!error) load();
}

/** M11d 导出报告：md / json / html 三格式，后端附件下载。 */
const exporting = ref(false);
const exportOptions: DropdownOption[] = [
  { label: 'Markdown', key: 'md' },
  { label: 'JSON', key: 'json' },
  { label: 'HTML', key: 'html' }
];

async function exportReport(format: string) {
  if (exporting.value) return;
  exporting.value = true;
  try {
    const { data, error } = await fetchExportScanReport(scanId, format as 'md' | 'json' | 'html');
    if (error || !data) {
      window.$message?.error('导出失败');
      return;
    }
    // filename from the Content-Disposition header is not exposed on the
    // flat request result; derive a stable name client-side.
    const name = `xlens-scan-${scanId.startsWith('scan_') ? scanId : 'report'}.${format === 'md' ? 'md' : format}`;
    const url = URL.createObjectURL(data);
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    a.click();
    URL.revokeObjectURL(url);
    window.$message?.success('报告已导出');
  } finally {
    exporting.value = false;
  }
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

/** target overview: the operator-entered input targets, not a discovered asset */
const target = computed(() => {
  const items = inputTargets.value?.targets ?? [];
  if (items.length === 0) return scanId;
  const first = items.slice(0, 3).map(t => t.value).join(', ');
  return items.length > 3 ? `${first} +${items.length - 3}` : first;
});

const stageColumns = [
  { title: 'Stage', key: 'name', width: 130, render: (row: Api.Scan.Stage) => h('span', { class: 'font-mono' }, row.name) },
  { title: '能力', key: 'capability', width: 120, render: (row: Api.Scan.Stage) => h('span', { class: 'font-mono text-xs opacity-70' }, row.capability) },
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

// ---------------------------------------------------------------------------
// discovery timeline (ADR 0009): asset_discovered + feedback rounds
// ---------------------------------------------------------------------------

/** timeline shows discovery progress: what was found and which round it came from */
const timeline = computed(() =>
  events.value
    .filter(e => e.type === 'asset_discovered' || e.type === 'stage_feedback' || e.type === 'scan_completed')
    .slice()
    .reverse()
);

const TIMELINE_MAX = 200;
const timelineVisible = computed(() => timeline.value.slice(0, TIMELINE_MAX));

function timelineTypeColor(type: string) {
  return type === 'asset_discovered' ? 'success' : type === 'stage_feedback' ? 'info' : 'warning';
}

function timelineText(e: Api.Event.ScanEvent) {
  if (e.type === 'asset_discovered') {
    const t = e.payload?.asset_type as string | undefined;
    const v = e.payload?.value as string | undefined;
    return `${t ?? 'asset'} · ${v ?? ''}`;
  }
  if (e.type === 'stage_feedback') {
    const st = e.payload?.stage as string | undefined;
    const round = e.payload?.round as number | undefined;
    const recs = e.payload?.records as number | undefined;
    return `${st ?? ''} 反馈轮次 ${round ?? '-'}（新增 ${recs ?? 0} 条输入）`;
  }
  return `发现完成：${(e.payload?.findings as number | undefined) ?? 0} 项发现`;
}
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <!-- header -->
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-start justify-between">
          <div>
            <div class="flex items-center gap-3">
              <a class="text-sm opacity-60 hover:text-primary" @click="router.back()">← 返回</a>
              <span v-if="scan" class="font-mono text-sm font-medium">ID {{ scan.seq }}</span>
              <NTag v-if="scan" size="small" :type="scanStatusMeta(scan.status).color" :bordered="false">
                {{ scanStatusMeta(scan.status).label }}
              </NTag>
              <NButton v-if="scan" size="tiny" quaternary title="复制原始 ID" @click="copyRawId">
                <span class="text-xs opacity-60">⧉</span>
              </NButton>
            </div>
            <div class="mt-2 text-lg font-medium">{{ strategyTitles[scan?.pipeline ?? ''] || scan?.pipeline || '—' }}</div>
            <div class="mt-1 text-xs opacity-60">创建于 {{ formatFromNow(scan?.created_at) }}</div>
            <div v-if="scan?.error" class="mt-2 rounded bg-red-50 px-2 py-1 text-xs text-red-600">{{ scan.error }}</div>
          </div>
          <NSpace :size="8">
            <NButton v-if="scan?.status === 'running'" size="small" type="warning" @click="doAction('pause')">暂停</NButton>
            <NButton v-if="scan?.status === 'paused'" size="small" type="info" @click="doAction('resume')">恢复</NButton>
            <NButton v-if="scan?.status === 'failed'" size="small" type="warning" @click="doAction('retry')">重试</NButton>
            <NButton v-if="scan && ['running', 'paused', 'pending'].includes(scan.status)" size="small" type="error" @click="doAction('cancel')">取消</NButton>
            <NDropdown :options="exportOptions" trigger="click" @select="exportReport">
              <NButton size="small" :loading="exporting" title="导出扫描报告（Markdown / JSON / HTML）">导出报告</NButton>
            </NDropdown>
            <NButton size="small" @click="load">刷新</NButton>
          </NSpace>
        </div>
      </NCard>

      <!-- tabs -->
      <NCard :bordered="false" class="card-wrapper">
        <NTabs v-model:value="activeTab" type="line" size="small">
          <NTab name="overview" tab="概览" />
          <NTab name="timeline" :tab="`发现时间线 (${timeline.length})`" />
          <NTab v-for="t in tabs" :key="t.name" :name="t.name" :tab="`${t.label} (${tabCount(t.types)})`" />
        </NTabs>

        <div class="pt-3">
          <!-- discovery timeline (ADR 0009) -->
          <div v-show="activeTab === 'timeline'">
            <NCard :bordered="false" class="card-wrapper" size="small">
              <div class="max-h-96 overflow-auto pr-2">
                <NTimeline>
                  <NTimelineItem
                    v-for="e in timelineVisible"
                    :key="e.seq"
                    :type="timelineTypeColor(e.type)"
                    :title="e.type === 'asset_discovered' ? '发现资产' : e.type === 'stage_feedback' ? '反馈扩展' : '发现完成'"
                    :content="timelineText(e)"
                    :time="formatFromNow(e.created_at)"
                  />
                </NTimeline>
                <NEmpty v-if="!timeline.length" description="暂无发现事件" />
                <div v-if="timeline.length > TIMELINE_MAX" class="pt-2 text-center text-xs opacity-60">
                  仅显示最近 {{ TIMELINE_MAX }} 条（共 {{ timeline.length }} 条）
                </div>
              </div>
            </NCard>
          </div>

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
                      <span class="font-mono opacity-70">{{ c.type }}</span>
                      <span class="tabular-nums font-medium">{{ c.count }}</span>
                    </div>
                    <NEmpty v-if="!typeCounts.length" size="small" />
                  </div>
                </NCard>
              </NGi>
            </NGrid>

            <NCard title="扫描进度" :bordered="false" class="card-wrapper mt-4" size="small">
              <NProgress type="line" :percentage="progressPercent" :height="8" :border-radius="4" indicator-placement="inside" />
              <div class="mt-3 grid grid-cols-4 gap-4 text-sm">
                <div><div class="opacity-60">总数</div><div class="font-mono tabular-nums">{{ scan?.progress.total_jobs ?? 0 }}</div></div>
                <div><div class="opacity-60">完成</div><div class="font-mono tabular-nums text-green-600">{{ scan?.progress.done ?? 0 }}</div></div>
                <div><div class="opacity-60">运行中</div><div class="font-mono tabular-nums text-blue-500">{{ scan?.progress.running ?? 0 }}</div></div>
                <div><div class="opacity-60">失败</div><div class="font-mono tabular-nums text-red-500">{{ scan?.progress.failed ?? 0 }}</div></div>
              </div>
            </NCard>

            <NCard v-if="scan?.spec_snapshot" title="自定义 Pipeline（Spec 快照）" :bordered="false" class="card-wrapper mt-4" size="small">
              <div class="mb-2 flex items-center gap-2">
                <span class="font-mono text-sm font-medium">{{ scan.spec_snapshot.name }}</span>
                <NTag size="tiny" :bordered="false">v{{ scan.spec_snapshot.schema_version || 1 }}</NTag>
              </div>
              <div class="flex flex-wrap items-center gap-1">
                <template v-for="(st, i) in scan.spec_snapshot.stages" :key="st.name">
                  <div
                    class="flex items-center gap-1 rounded border px-2 py-1 text-xs"
                    :class="st.optional ? 'border-dashed border-[rgba(128,128,128,0.25)] opacity-70' : 'border-[rgba(128,128,128,0.2)] opacity-70'"
                  >
                    <span class="font-mono">{{ st.name }}</span>
                    <span class="opacity-60">· {{ st.capability }}</span>
                    <NTag v-if="st.feedback?.enabled" size="tiny" :bordered="false" type="info">反馈</NTag>
                  </div>
                  <SvgIcon v-if="i < scan.spec_snapshot.stages.length - 1" icon="mdi:chevron-right" class="text-sm opacity-40" />
                </template>
              </div>
            </NCard>

            <NCard v-if="diff" title="本次新增资产" :bordered="false" class="card-wrapper mt-4" size="small">
              <template #header-extra>
                <span class="text-xs opacity-60">共 {{ diff.total }} 项（本次扫描首次发现）</span>
              </template>
              <NEmpty v-if="!diff.total" size="small" description="本次未发现新资产" />
              <template v-else>
                <div class="mb-2 flex flex-wrap gap-2">
                  <NTag v-for="(n, t) in diff.by_type" :key="t" size="small" :bordered="false">{{ t }} · {{ n }}</NTag>
                </div>
                <div class="max-h-40 overflow-auto font-mono text-xs opacity-70">
                  <div v-for="a in diff.assets.slice(0, 100)" :key="a.id">{{ a.type }} {{ a.value }}</div>
                  <div v-if="diff.assets.length > 100" class="opacity-60">…共 {{ diff.assets.length }} 项</div>
                </div>
              </template>
            </NCard>

            <NCard title="Stage" :bordered="false" class="card-wrapper mt-4" size="small">
              <NDataTable :columns="stageColumns" :data="stages" :loading="loading" :bordered="false" size="small" :single-line="false">
                <template #empty><NEmpty description="暂无 Stage 执行记录" /></template>
              </NDataTable>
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
