<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue';
import { NTag } from 'naive-ui';
import { useRouter } from 'vue-router';
import { fetchListProjects, fetchSystemHealth } from '@/service/api';
import {
  fetchDashboardLatestEvents,
  fetchDashboardOverview,
  fetchDashboardRecentEvents
} from '@/service/api/dashboard';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';
import { useEcharts, type ECOption } from '@/hooks/common/echarts';
import { SEVERITY_STYLE } from '@/components/custom/asset/catalog';
import { usePolling } from '@/composables/usePolling';

const router = useRouter();
const loading = ref(false);
const days = ref<Api.Dashboard.TrendDays>(7);
const projectId = ref('');
const projects = ref<Api.Project.Project[]>([]);
const overview = ref<Api.Dashboard.Overview | null>(null);
const health = ref<Api.System.Health | null>(null);
function formatBytes(value?: number) {
  if (value == null) return '—';
  if (value >= 1 << 30) return `${(value / (1 << 30)).toFixed(1)} GB`;
  return `${(value / (1 << 20)).toFixed(1)} MB`;
}
async function loadHealth() {
  const { data, error } = await fetchSystemHealth();
  if (!error && data) health.value = data;
}

const counts = computed(() => overview.value?.asset_counts ?? {});
const statusCounts = computed(() => overview.value?.scan_status_counts ?? {});
const severityCounts = computed(() => overview.value?.severity_counts ?? {});
const topTech = computed(() => overview.value?.technology_top5 ?? []);
const scans = computed(() => overview.value?.recent_scans ?? []);
const assetTrend = computed(() => overview.value?.asset_trend ?? []);
const scanTrend = computed(() => overview.value?.scan_trend ?? []);

const totalAssets = computed(() => Object.values(counts.value).reduce((sum, value) => sum + value, 0));
const scanTotal = computed(() => Object.values(statusCounts.value).reduce((sum, value) => sum + value, 0));
const totalVulns = computed(() => counts.value.vulnerability ?? 0);
const runningScans = computed(() => statusCounts.value.running ?? 0);
const criticalVulns = computed(() => (severityCounts.value.critical ?? 0) + (severityCounts.value.high ?? 0));

const projectOptions = computed(() => [
  { label: '全部资产组', value: '' },
  ...projects.value.map(project => ({ label: project.name, value: project.id }))
]);

const cards = computed(() => [
  { key: 'assets', label: '资产总量', value: totalAssets.value, icon: 'mdi:database-outline', color: '#0ea5e9' },
  { key: 'scans', label: '扫描任务', value: scanTotal.value, icon: 'mdi:radar', color: '#6366f1' },
  { key: 'vulnerabilities', label: '漏洞风险', value: totalVulns.value, icon: 'mdi:shield-alert-outline', color: '#dc2626' },
  { key: 'running', label: '运行中任务', value: runningScans.value, icon: 'mdi:play-circle-outline', color: '#16a34a' }
]);

function openOverviewCard(key: string) {
  if (key === 'vulnerabilities') {
    drillAsset('vulnerability');
    return;
  }
  if (key === 'assets') {
    void router.push({ path: '/asset-search', query: { project_id: projectId.value || undefined } });
    return;
  }
  void router.push({
    path: '/tasks',
    query: { status: key === 'running' ? 'running' : undefined, project_id: projectId.value || undefined }
  });
}

const statusOrder: Api.Scan.ScanStatus[] = [
  'pending',
  'running',
  'pausing',
  'paused',
  'cancelling',
  'completed',
  'failed',
  'cancelled'
];
const statusCards = computed(() =>
  statusOrder.map(status => ({
    status,
    value: statusCounts.value[status] ?? 0,
    meta: scanStatusMeta(status)
  }))
);

const shortDay = (date: string) => date.slice(5);
const trendGrid = { left: 8, right: 16, top: 36, bottom: 8, containLabel: true };

const assetRiskOption = computed<ECOption>(() => ({
  tooltip: { trigger: 'axis' },
  legend: { top: 0, right: 0, data: ['新增资产', '新增漏洞'] },
  grid: trendGrid,
  xAxis: { type: 'category', boundaryGap: false, data: assetTrend.value.map(point => shortDay(point.date)) },
  yAxis: { type: 'value', minInterval: 1 },
  series: [
    {
      name: '新增资产',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: assetTrend.value.map(point => point.count),
      itemStyle: { color: '#0ea5e9' },
      lineStyle: { width: 2 },
      areaStyle: { opacity: 0.08 }
    },
    {
      name: '新增漏洞',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: assetTrend.value.map(point => point.vulnerability_count),
      itemStyle: { color: '#dc2626' },
      lineStyle: { width: 2 }
    }
  ]
}));
const { domRef: assetRiskChart, updateOptions: updateAssetRiskChart } = useEcharts(() => assetRiskOption.value);

const scanTrendOption = computed<ECOption>(() => ({
  tooltip: { trigger: 'axis' },
  legend: { top: 0, right: 0, data: ['创建', '完成', '失败'] },
  grid: trendGrid,
  xAxis: { type: 'category', data: scanTrend.value.map(point => shortDay(point.date)) },
  yAxis: { type: 'value', minInterval: 1 },
  series: [
    {
      name: '创建',
      type: 'bar',
      data: scanTrend.value.map(point => point.created),
      itemStyle: { color: '#6366f1', borderRadius: [3, 3, 0, 0] },
      barMaxWidth: 16
    },
    {
      name: '完成',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: scanTrend.value.map(point => point.completed),
      itemStyle: { color: '#16a34a' }
    },
    {
      name: '失败',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: scanTrend.value.map(point => point.failed),
      itemStyle: { color: '#dc2626' }
    }
  ]
}));
const { domRef: scanTrendChart, updateOptions: updateScanTrendChart } = useEcharts(() => scanTrendOption.value);

const severityOrder = ['critical', 'high', 'medium', 'low', 'info'];
const severityColors: Record<string, string> = {
  critical: '#b91c1c',
  high: '#dc2626',
  medium: '#d97706',
  low: '#0ea5e9',
  info: '#64748b'
};
const severityOption = computed<ECOption>(() => ({
  tooltip: { trigger: 'item' },
  legend: { bottom: 0 },
  series: [
    {
      type: 'pie',
      radius: ['45%', '68%'],
      center: ['50%', '44%'],
      itemStyle: { borderRadius: 6, borderWidth: 2 },
      label: { show: false },
      data: severityOrder.map(severity => ({
        name: SEVERITY_STYLE[severity]!.label,
        value: severityCounts.value[severity] ?? 0,
        severity,
        itemStyle: { color: severityColors[severity] }
      }))
    }
  ]
}));

function assetTabForType(type: string) {
  if (type === 'domain') return 'subdomain';
  return type;
}

function drillAsset(type: string, severity?: string) {
  void router.push({
    path: '/asset-search',
    query: {
      tab: assetTabForType(type),
      type,
      severity: severity || undefined,
      project_id: projectId.value || undefined
    }
  });
}

const { domRef: severityChart, updateOptions: updateSeverityChart } = useEcharts(() => severityOption.value, {
  onRender: instance => {
    instance.on('click', params => {
      const severity = (params.data as { severity?: string } | undefined)?.severity;
      if (severity) drillAsset('vulnerability', severity);
    });
  }
});

const techOption = computed<ECOption>(() => ({
  tooltip: { trigger: 'axis' },
  grid: { left: 8, right: 16, top: 16, bottom: 8, containLabel: true },
  xAxis: { type: 'value', minInterval: 1 },
  yAxis: { type: 'category', data: topTech.value.map(item => item.name).reverse() },
  series: [
    {
      type: 'bar',
      data: topTech.value.map(item => item.value).reverse(),
      itemStyle: { color: '#0ea5e9', borderRadius: 4 },
      barMaxWidth: 18
    }
  ]
}));
const { domRef: techChart, updateOptions: updateTechChart } = useEcharts(() => techOption.value, {
  onRender: instance => {
    instance.on('click', () => drillAsset('technology'));
  }
});

async function loadOverview() {
  if (!overview.value) loading.value = true;
  const { data, error } = await fetchDashboardOverview({
    project_id: projectId.value || undefined,
    days: days.value
  });
  loading.value = false;
  if (error || !data) return;
  overview.value = data;
  await Promise.all([
    updateSeverityChart(() => severityOption.value),
    updateTechChart(() => techOption.value),
    updateAssetRiskChart(() => assetRiskOption.value),
    updateScanTrendChart(() => scanTrendOption.value)
  ]);
}

const columns = [
  { title: 'ID', key: 'seq', width: 60, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono tabular-nums' }, `#${row.seq}`) },
  {
    title: 'Pipeline',
    key: 'pipeline',
    minWidth: 110,
    render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono text-sm' }, row.pipeline)
  },
  {
    title: '状态',
    key: 'status',
    width: 90,
    render: (row: Api.Scan.Scan) => {
      const meta = scanStatusMeta(row.status);
      return h(NTag, { size: 'small', type: meta.color, bordered: false }, { default: () => meta.label });
    }
  },
  { title: '发现', key: 'findings', width: 65, render: (row: Api.Scan.Scan) => row.progress.findings },
  {
    title: '耗时',
    key: 'duration',
    width: 95,
    render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at)
  },
  {
    title: '创建',
    key: 'created_at',
    width: 100,
    render: (row: Api.Scan.Scan) => formatFromNow(row.created_at)
  }
];

const assetTypeTop = computed(() =>
  Object.entries(counts.value)
    .map(([type, count]) => ({ type, count }))
    .sort((a, b) => b.count - a.count || a.type.localeCompare(b.type))
    .slice(0, 8)
);

// ---------------------------------------------------------------------------
// Global event feed: backwards paging + forwards incremental polling.
// ---------------------------------------------------------------------------
const events = ref<Api.Event.ScanEvent[]>([]);
const eventsLoading = ref(false);
const earlierLoading = ref(false);
const hasEarlierEvents = ref(true);
const eventType = ref('');
let latestEventSeq = 0;
let eventGeneration = 0;

const eventTypeOptions = [
  { label: '全部事件', value: '' },
  { label: '资产发现', value: 'asset_discovered' },
  { label: '扫描开始', value: 'scan_started' },
  { label: '扫描完成', value: 'scan_completed' },
  { label: '扫描失败', value: 'scan_failed' }
];

function mergeEvents(rows: Api.Event.ScanEvent[]) {
  const bySeq = new Map(events.value.map(event => [event.seq, event]));
  for (const event of rows) bySeq.set(event.seq, event);
  events.value = [...bySeq.values()].sort((a, b) => b.seq - a.seq).slice(0, 100);
  for (const event of rows) latestEventSeq = Math.max(latestEventSeq, event.seq);
}

function resetEvents() {
  eventGeneration += 1;
  events.value = [];
  latestEventSeq = 0;
  hasEarlierEvents.value = true;
}

async function loadEvents() {
  if (eventsLoading.value) return;
  eventsLoading.value = true;
  const generation = eventGeneration;
  const incremental = latestEventSeq > 0;
  const response = incremental
    ? await fetchDashboardLatestEvents({ since_seq: latestEventSeq, limit: 100, type: eventType.value || undefined })
    : await fetchDashboardRecentEvents({ limit: 20, type: eventType.value || undefined });
  if (generation === eventGeneration && !response.error && response.data) {
    if (!incremental) hasEarlierEvents.value = response.data.length >= 20;
    mergeEvents(response.data);
  }
  eventsLoading.value = false;
}

async function loadEarlierEvents() {
  const oldest = events.value[events.value.length - 1];
  if (!oldest || earlierLoading.value) return;
  earlierLoading.value = true;
  const generation = eventGeneration;
  const { data, error } = await fetchDashboardRecentEvents({
    before_seq: oldest.seq,
    limit: 20,
    type: eventType.value || undefined
  });
  if (generation === eventGeneration && !error && data) {
    hasEarlierEvents.value = data.length >= 20;
    mergeEvents(data);
  }
  earlierLoading.value = false;
}

const eventLabels: Record<string, string> = {
  scan_started: '扫描开始',
  scan_completed: '扫描完成',
  scan_failed: '扫描失败',
  scan_cancelled: '扫描取消',
  scan_paused: '扫描暂停',
  scan_resumed: '扫描恢复',
  stage_started: '阶段开始',
  stage_done: '阶段完成',
  stage_failed: '阶段失败',
  stage_cancelled: '阶段取消',
  stage_appended: '追加阶段',
  stage_feedback: '阶段反馈',
  jobs_enqueued: '任务入队',
  asset_discovered: '资产发现'
};

function eventLabel(type: string) {
  return eventLabels[type] ?? type;
}

function eventTagType(type: string): 'default' | 'info' | 'success' | 'warning' | 'error' {
  if (type.includes('failed') || type.includes('cancelled')) return 'error';
  if (type.includes('completed') || type === 'stage_done') return 'success';
  if (type === 'asset_discovered') return 'info';
  if (type.includes('paused')) return 'warning';
  return 'default';
}

function eventSummary(event: Api.Event.ScanEvent) {
  const payload = event.payload ?? {};
  const parts: string[] = [];
  for (const [key, value] of Object.entries(payload)) {
    if (value == null || typeof value === 'object') continue;
    parts.push(`${key}=${String(value)}`);
    if (parts.length === 3) break;
  }
  return parts.join(' · ') || event.scan_id;
}

function openEventScan(event: Api.Event.ScanEvent) {
  if (event.scan_id) void router.push(`/scan-detail/${encodeURIComponent(event.scan_id)}`);
}

const polling = usePolling(
  async () => {
    await Promise.all([loadOverview(), loadEvents(), loadHealth()]);
  },
  { interval: 12000 }
);

watch([days, projectId], () => polling.refresh());
watch(eventType, () => {
  resetEvents();
  polling.refresh();
});

onMounted(async () => {
  const { data, error } = await fetchListProjects();
  if (!error && data) projects.value = data;
});
</script>

<template>
  <div class="dashboard-page h-full overflow-y-auto">
    <div class="flex-col gap-16px pb-12px">
      <div class="dashboard-toolbar flex-y-center justify-between gap-12px flex-wrap">
        <div class="text-16px font-600">业务总览</div>
        <div class="flex-y-center gap-8px flex-wrap">
          <NSelect v-model:value="projectId" :options="projectOptions" size="small" class="w-170px" />
          <NRadioGroup v-model:value="days" size="small">
            <NRadioButton :value="7">近 7 天</NRadioButton>
            <NRadioButton :value="30">近 30 天</NRadioButton>
          </NRadioGroup>
        </div>
      </div>

      <div class="grid grid-cols-2 gap-12px xl:grid-cols-4">
        <div
          v-for="card in cards"
          :key="card.label"
          class="dashboard-metric-card flex-y-center gap-14px px-18px py-16px cursor-pointer"
          :style="{ '--metric-color': card.color }"
          @click="openOverviewCard(card.key)"
        >
          <div class="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl" :style="{ background: `${card.color}14`, color: card.color }">
            <SvgIcon :icon="card.icon" class="text-24px" />
          </div>
          <div class="min-w-0 flex-col">
            <div class="text-24px font-600 tabular-nums leading-tight">{{ card.value }}</div>
            <div class="text-xs opacity-60">{{ card.label }}</div>
          </div>
        </div>
      </div>

      <NCard size="small" :bordered="false" class="card-wrapper dashboard-card" content-class="p-8px!">
        <div class="grid grid-cols-4 xl:grid-cols-8">
          <div
            v-for="card in statusCards"
            :key="card.status"
            class="flex-y-center justify-center gap-8px px-8px py-6px cursor-pointer rounded-6px hover:bg-black/5 dark:hover:bg-white/5"
            @click="router.push({ path: '/tasks', query: { status: card.status, project_id: projectId || undefined } })"
          >
            <span class="text-xs opacity-60">{{ card.meta.label }}</span>
            <span class="text-16px font-600 tabular-nums">{{ card.value }}</span>
          </div>
        </div>
      </NCard>

      <NCard title="系统状态" size="small" :bordered="false" class="card-wrapper dashboard-card" content-class="p-10px!">
        <div class="grid grid-cols-2 gap-12px md:grid-cols-5">
          <div class="flex-y-center gap-8px">
            <NTag :type="health?.db.ok ? 'success' : 'error'" size="small" :bordered="false">数据库</NTag>
            <span class="text-xs opacity-60">{{ health?.db.ok ? `${health.db.latency_ms.toFixed(1)} ms` : '不可用' }}</span>
          </div>
          <div class="flex-y-center justify-between gap-8px"><span class="text-xs opacity-60">队列</span><span class="font-mono text-xs">{{ health?.jobs.queued ?? 0 }} / {{ health?.jobs.running ?? 0 }} / {{ health?.jobs.failed ?? 0 }}</span></div>
          <div class="flex-y-center justify-between gap-8px"><span class="text-xs opacity-60">内存</span><span class="font-mono text-xs">{{ formatBytes(health?.memory.alloc_bytes) }}</span></div>
          <div class="flex-y-center justify-between gap-8px"><span class="text-xs opacity-60">可用磁盘</span><span class="font-mono text-xs">{{ formatBytes(health?.disk?.available_bytes) }}</span></div>
          <div class="flex-y-center justify-between gap-8px"><span class="text-xs opacity-60">Goroutines</span><span class="font-mono text-xs">{{ health?.goroutines ?? '—' }}</span></div>
        </div>
      </NCard>

      <NGrid cols="1 xl:2" :x-gap="12" :y-gap="12" responsive="screen">
        <NGridItem>
          <NCard title="资产 / 风险趋势" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <div ref="assetRiskChart" class="h-230px" />
          </NCard>
        </NGridItem>
        <NGridItem>
          <NCard title="任务趋势" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <div ref="scanTrendChart" class="h-230px" />
          </NCard>
        </NGridItem>
      </NGrid>

      <NGrid cols="1 xl:3" :x-gap="12" :y-gap="12" responsive="screen">
        <NGridItem :span="2">
          <NCard title="最近扫描" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <template #header-extra>
              <NButton size="tiny" @click="router.push('/tasks')">全部任务 →</NButton>
            </template>
            <NDataTable :columns="columns" :data="scans" :loading="loading" :bordered="false" size="small" />
          </NCard>
        </NGridItem>
        <NGridItem>
          <NCard title="漏洞严重度分布" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <template #header-extra>
              <NTag v-if="criticalVulns" size="small" type="error" :bordered="false">严重+高危 {{ criticalVulns }}</NTag>
            </template>
            <div ref="severityChart" class="h-260px" />
          </NCard>
        </NGridItem>
      </NGrid>

      <NGrid cols="1 xl:3" :x-gap="12" :y-gap="12" responsive="screen">
        <NGridItem>
          <NCard title="Web 指纹 TOP 5" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <div ref="techChart" class="h-240px" />
          </NCard>
        </NGridItem>
        <NGridItem>
          <NCard title="资产类型分布" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <div class="h-240px flex flex-col justify-center gap-10px overflow-y-auto pr-4px">
              <div
                v-for="item in assetTypeTop"
                :key="item.type"
                class="flex-y-center gap-10px cursor-pointer"
                @click="drillAsset(item.type)"
              >
                <span class="w-90px shrink-0 font-mono text-xs">{{ item.type }}</span>
                <NProgress
                  type="line"
                  :percentage="totalAssets ? Math.round((item.count / totalAssets) * 100) : 0"
                  :show-indicator="false"
                  :height="6"
                  class="flex-1"
                />
                <span class="w-50px shrink-0 text-right tabular-nums text-xs">{{ item.count }}</span>
              </div>
              <NEmpty v-if="!assetTypeTop.length" description="暂无资产" />
            </div>
          </NCard>
        </NGridItem>
        <NGridItem>
          <NCard title="最近事件" size="small" :bordered="false" class="card-wrapper dashboard-card">
            <template #header-extra>
              <NSelect v-model:value="eventType" :options="eventTypeOptions" size="tiny" class="w-104px" />
            </template>
            <div v-if="events.length" class="h-240px flex flex-col">
              <div class="min-h-0 flex-1 overflow-y-auto pr-4px">
                <div
                  v-for="event in events"
                  :key="event.seq"
                  class="flex-col gap-3px border-0 border-b border-solid border-gray-200/60 py-7px cursor-pointer last:border-b-0 dark:border-gray-700/60"
                  @click="openEventScan(event)"
                >
                  <div class="flex-y-center justify-between gap-8px">
                    <NTag size="tiny" :type="eventTagType(event.type)" :bordered="false">{{ eventLabel(event.type) }}</NTag>
                    <span class="shrink-0 text-11px opacity-45">{{ formatFromNow(event.created_at) }}</span>
                  </div>
                  <div class="truncate text-xs opacity-70" :title="eventSummary(event)">{{ eventSummary(event) }}</div>
                </div>
              </div>
              <NButton
                v-if="hasEarlierEvents"
                size="tiny"
                block
                class="mt-4px shrink-0"
                :loading="earlierLoading"
                @click="loadEarlierEvents"
              >
                加载更早事件
              </NButton>
            </div>
            <NEmpty v-else-if="!eventsLoading" description="暂无事件" class="h-240px justify-center" />
            <div v-else class="h-240px flex-center"><NSpin size="small" /></div>
          </NCard>
        </NGridItem>
      </NGrid>
    </div>
  </div>
</template>

<style scoped>
.dashboard-toolbar,
.dashboard-card {
  background: rgb(var(--container-bg-color)) !important;
  border: 1px solid var(--xl-border) !important;
  box-shadow: var(--xl-shadow) !important;
}

.dashboard-toolbar {
  padding: 12px 16px;
  border-radius: 8px;
}

.dashboard-card {
  border-radius: 8px;
}

.dashboard-metric-card {
  background: color-mix(in srgb, var(--metric-color) 6%, rgb(var(--container-bg-color)));
  border: 1px solid color-mix(in srgb, var(--metric-color) 20%, var(--xl-border));
  border-radius: 8px;
  box-shadow: var(--xl-shadow);
  transition: border-color 0.2s ease, box-shadow 0.2s ease;
}

.dashboard-metric-card:hover {
  border-color: color-mix(in srgb, var(--metric-color) 36%, var(--xl-border));
  box-shadow: 0 6px 20px rgba(15, 23, 42, 0.08);
}

.dark .dashboard-metric-card {
  background: color-mix(in srgb, var(--metric-color) 10%, rgb(var(--container-bg-color)));
}

@media (prefers-reduced-motion: reduce) {
  .dashboard-metric-card {
    transition: none;
  }
}
</style>
