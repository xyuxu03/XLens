<script setup lang="ts">
import { useCapabilities } from '@/composables/useCapabilities';
import { computed, h, onMounted, ref, watch } from 'vue';
import { NButton, NDataTable, NProgress, NRadioButton, NRadioGroup, NSelect, NSpin } from 'naive-ui';
import { useRouter } from 'vue-router';
import { fetchListProjects, fetchSystemHealth } from '@/service/api';
import { fetchDashboardOverview } from '@/service/api/dashboard';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';
import { useEcharts, type ECOption } from '@/hooks/common/echarts';
import { SEVERITY_STYLE } from '@/components/custom/asset/catalog';
import { SEVERITY_CHART_COLORS, SEVERITY_ORDER } from '@/constants/severity';
import { usePolling } from '@/composables/usePolling';
import { useThemeStore } from '@/store/modules/theme';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import SectionCard from '@/components/custom/ui/section-card.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';
import StatusTag from '@/components/custom/ui/status-tag.vue';

const router = useRouter();
const { canWrite } = useCapabilities();
const themeStore = useThemeStore();
// 图表画到 canvas 上不吃 CSS var，颜色必须从主题 store 取具体值
const themeColors = computed(() => themeStore.themeColors);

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
  { label: '全部项目', value: '' },
  ...projects.value.map(project => ({ label: project.name, value: project.id }))
]);

const heroStats = computed<HeroStat[]>(() => [
  {
    icon: 'mdi:database-outline',
    label: '资产总量',
    value: totalAssets.value.toLocaleString(),
    tone: 'primary',
    clickable: true
  },
  { icon: 'mdi:radar', label: '扫描任务', value: scanTotal.value.toLocaleString(), tone: 'info', clickable: true },
  {
    icon: 'mdi:shield-alert-outline',
    label: '漏洞风险',
    value: totalVulns.value.toLocaleString(),
    tone: 'error',
    clickable: true
  },
  {
    icon: 'mdi:play-circle-outline',
    label: '运行中任务',
    value: runningScans.value.toLocaleString(),
    tone: 'success',
    clickable: true
  }
]);

const statKey: Record<string, string> = {
  资产总量: 'assets',
  扫描任务: 'scans',
  漏洞风险: 'vulnerabilities',
  运行中任务: 'running'
};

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

function onStatClick(stat: HeroStat) {
  const key = statKey[stat.label];
  if (key) openOverviewCard(key);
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
      itemStyle: { color: themeColors.value.info },
      lineStyle: { width: 2 },
      areaStyle: { opacity: 0.08 }
    },
    {
      name: '新增漏洞',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: assetTrend.value.map(point => point.vulnerability_count),
      itemStyle: { color: themeColors.value.error },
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
      itemStyle: { color: themeColors.value.primary, borderRadius: [3, 3, 0, 0] },
      barMaxWidth: 16
    },
    {
      name: '完成',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: scanTrend.value.map(point => point.completed),
      itemStyle: { color: themeColors.value.success }
    },
    {
      name: '失败',
      type: 'line',
      smooth: true,
      showSymbol: false,
      data: scanTrend.value.map(point => point.failed),
      itemStyle: { color: themeColors.value.error }
    }
  ]
}));
const { domRef: scanTrendChart, updateOptions: updateScanTrendChart } = useEcharts(() => scanTrendOption.value);

const severityOption = computed<ECOption>(() => ({
  tooltip: { trigger: 'item' },
  legend: { bottom: 0, itemWidth: 8, itemHeight: 8, textStyle: { fontSize: 11 } },
  series: [
    {
      type: 'pie',
      radius: ['52%', '72%'],
      center: ['50%', '46%'],
      itemStyle: { borderRadius: 6, borderWidth: 2 },
      label: { show: false },
      data: SEVERITY_ORDER.map(severity => ({
        name: SEVERITY_STYLE[severity]!.label,
        value: severityCounts.value[severity] ?? 0,
        severity,
        itemStyle: { color: SEVERITY_CHART_COLORS[severity] }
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
  grid: { left: 8, right: 16, top: 8, bottom: 8, containLabel: true },
  xAxis: { type: 'value', minInterval: 1 },
  yAxis: { type: 'category', data: topTech.value.map(item => item.name).reverse() },
  series: [
    {
      type: 'bar',
      data: topTech.value.map(item => item.value).reverse(),
      itemStyle: { color: themeColors.value.info, borderRadius: 4 },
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

// 图表首屏等待数据时给一个 spin，而不是空白
const chartLoading = computed(() => loading.value && !overview.value);

const columns = [
  {
    title: 'ID',
    key: 'seq',
    width: 64,
    render: (row: Api.Scan.Scan) => h('span', { class: 'xl-mono xl-num' }, `#${row.seq}`)
  },
  {
    title: 'Pipeline',
    key: 'pipeline',
    minWidth: 140,
    ellipsis: { tooltip: true },
    render: (row: Api.Scan.Scan) => h('span', { class: 'xl-mono' }, row.pipeline)
  },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (row: Api.Scan.Scan) => {
      const meta = scanStatusMeta(row.status);
      return h(StatusTag, { label: meta.label, tone: meta.color });
    }
  },
  {
    title: '发现',
    key: 'findings',
    width: 70,
    render: (row: Api.Scan.Scan) => h('span', { class: 'xl-num' }, row.progress.findings)
  },
  {
    title: '耗时',
    key: 'duration',
    width: 100,
    render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at)
  },
  {
    title: '创建',
    key: 'created_at',
    width: 110,
    render: (row: Api.Scan.Scan) => formatFromNow(row.created_at)
  }
];

const assetTypeTop = computed(() =>
  Object.entries(counts.value)
    .map(([type, count]) => ({ type, count }))
    .sort((a, b) => b.count - a.count || a.type.localeCompare(b.type))
    .slice(0, 10)
);

const healthItems = computed(
  () =>
    [
      {
        label: '数据库',
        value: health.value
          ? health.value.db.ok
            ? `正常 · ${health.value.db.latency_ms.toFixed(1)} ms`
            : '不可用'
          : '—',
        tone: health.value ? (health.value.db.ok ? 'success' : 'error') : 'default'
      },
      {
        label: '任务队列',
        value: health.value
          ? `排队 ${health.value.jobs.queued} · 执行 ${health.value.jobs.running} · 失败 ${health.value.jobs.failed}`
          : '—',
        tone: health.value?.jobs.failed ? 'warning' : 'default'
      },
      { label: 'Go 堆已分配', value: formatBytes(health.value?.memory.alloc_bytes), tone: 'default' },
      { label: '数据盘可用', value: formatBytes(health.value?.disk?.available_bytes), tone: 'default' },
      { label: 'Goroutines', value: health.value?.goroutines ?? '—', tone: 'default' }
    ] as const
);

const polling = usePolling(
  async () => {
    await Promise.all([loadOverview(), loadHealth()]);
  },
  { interval: 12000 }
);

watch([days, projectId], () => polling.refresh());

onMounted(async () => {
  const { data, error } = await fetchListProjects();
  if (!error && data) projects.value = data;
});
</script>

<template>
  <div class="dashboard h-full overflow-y-auto">
    <div class="flex-col gap-16px pb-12px">
      <PageHero
        title="业务总览"
        description="资产、任务与漏洞风险实时概览"
        icon="mdi:view-dashboard-outline"
        :stats="heroStats"
        @stat-click="onStatClick"
      >
        <template #actions>
          <NSelect v-model:value="projectId" :options="projectOptions" size="small" class="w-160px" />
          <NRadioGroup v-model:value="days" size="small">
            <NRadioButton :value="7">近 7 天</NRadioButton>
            <NRadioButton :value="30">近 30 天</NRadioButton>
          </NRadioGroup>
        </template>
      </PageHero>

      <SectionCard title="趋势分析" icon="mdi:chart-timeline-variant" description="资产、漏洞与任务的每日变化">
        <div class="trend-grid">
          <section class="trend-item">
            <h4 class="subsection-title">资产 / 风险</h4>
            <NSpin :show="chartLoading" content-class="h-full">
              <div ref="assetRiskChart" class="h-220px" />
            </NSpin>
          </section>
          <section class="trend-item">
            <h4 class="subsection-title">任务趋势</h4>
            <NSpin :show="chartLoading" content-class="h-full">
              <div ref="scanTrendChart" class="h-220px" />
            </NSpin>
          </section>
        </div>
      </SectionCard>

      <div class="grid grid-cols-1 gap-16px xl:grid-cols-3">
        <SectionCard class="xl:col-span-2" title="最近扫描" icon="mdi:radar" :flush="true">
          <template #extra>
            <NButton size="tiny" quaternary @click="router.push('/tasks')">全部任务</NButton>
          </template>
          <NDataTable
            :columns="columns"
            :data="scans"
            :loading="loading"
            :bordered="false"
            size="small"
            :row-key="(row: Api.Scan.Scan) => row.id"
          >
            <template #empty>
              <EmptyState
                compact
                icon="mdi:radar"
                title="暂无扫描记录"
                description="发起第一次扫描，资产与漏洞会自动汇总到总览。"
              >
                <NButton v-if="canWrite" size="small" type="primary" @click="router.push('/task-new')">
                  发起第一次扫描
                </NButton>
              </EmptyState>
            </template>
          </NDataTable>
        </SectionCard>

        <SectionCard title="任务状态" icon="mdi:list-status" description="点击查看对应任务">
          <div class="grid grid-cols-2 gap-4px">
            <button
              v-for="card in statusCards"
              :key="card.status"
              type="button"
              class="status-row"
              @click="
                router.push({ path: '/tasks', query: { status: card.status, project_id: projectId || undefined } })
              "
            >
              <StatusTag :label="card.meta.label" :tone="card.meta.color" />
              <span class="xl-num status-row__value">{{ card.value }}</span>
            </button>
          </div>
        </SectionCard>
      </div>

      <SectionCard title="风险与资产洞察" icon="mdi:shield-search-outline" description="漏洞、指纹与资产类型分布">
        <div class="insight-grid">
          <section class="insight-item">
            <div class="insight-item__head">
              <h4 class="subsection-title">漏洞严重度</h4>
              <span v-if="criticalVulns" class="sev-badge">严重+高危 {{ criticalVulns }}</span>
            </div>
            <NSpin :show="chartLoading" content-class="h-full">
              <div ref="severityChart" class="h-210px" />
            </NSpin>
          </section>

          <section class="insight-item">
            <h4 class="subsection-title">Web 指纹 TOP 5</h4>
            <NSpin :show="chartLoading" content-class="h-full">
              <div ref="techChart" class="h-210px" />
            </NSpin>
          </section>

          <section class="insight-item">
            <h4 class="subsection-title">资产类型</h4>
            <div class="asset-type-list">
              <button
                v-for="item in assetTypeTop"
                :key="item.type"
                type="button"
                class="asset-type-row"
                @click="drillAsset(item.type)"
              >
                <span class="asset-type-row__name xl-mono">{{ item.type }}</span>
                <NProgress
                  type="line"
                  :percentage="totalAssets ? Math.round((item.count / totalAssets) * 100) : 0"
                  :show-indicator="false"
                  :height="6"
                  class="flex-1"
                />
                <span class="asset-type-row__value xl-num">{{ item.count }}</span>
              </button>
              <EmptyState
                v-if="!assetTypeTop.length"
                compact
                icon="mdi:shape-outline"
                title="暂无资产"
                description="完成一次扫描后即可看到资产类型分布。"
              />
            </div>
          </section>
        </div>
      </SectionCard>

      <div class="system-strip">
        <div class="system-strip__title">
          <SvgIcon icon="mdi:server-network" />
          系统状态
        </div>
        <div class="health-grid">
          <div v-for="item in healthItems" :key="item.label" class="health-item">
            <span class="health-item__label">{{ item.label }}</span>
            <span class="health-item__value" :class="`xl-status--${item.tone}`">{{ item.value }}</span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.trend-grid,
.insight-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 20px;
}

.insight-grid {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.trend-item + .trend-item,
.insight-item + .insight-item {
  padding-left: 20px;
  border-left: 1px solid var(--xl-border);
}

.subsection-title {
  margin: 0 0 10px;
  color: var(--xl-text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.insight-item__head {
  display: flex;
  min-height: 24px;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.system-strip {
  display: flex;
  align-items: center;
  gap: 20px;
  padding: 0 2px 8px;
}

.system-strip__title {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 6px;
  color: var(--xl-text-secondary);
  font-size: 12px;
  font-weight: 600;
}

/* 任务状态：一行两列，状态用圆点，数字右对齐 */
.status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 8px;
  text-align: left;
  background: transparent;
  border: 1px solid transparent;
  border-radius: var(--xl-radius-sm);
  cursor: pointer;
  transition:
    background-color 0.18s ease,
    border-color 0.18s ease;
}

.status-row:hover {
  background: var(--xl-hover);
  border-color: var(--xl-border);
}

.status-row__value {
  color: var(--xl-text);
  font-size: 15px;
  font-weight: 600;
}

.sev-badge {
  padding: 1px 8px;
  color: rgb(var(--error-color));
  font-size: 11px;
  font-weight: 500;
  background: var(--xl-error-soft);
  border-radius: 999px;
}

/* 按内容高度自然撑开，8 类全部可见，不再内部滚动截断 */
.asset-type-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.asset-type-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 2px 4px;
  background: transparent;
  border: 0;
  border-radius: var(--xl-radius-sm);
  cursor: pointer;
  transition: background-color 0.18s ease;
}

.asset-type-row:hover {
  background: var(--xl-hover);
}

.asset-type-row__name {
  width: 88px;
  flex-shrink: 0;
  overflow: hidden;
  color: var(--xl-text-secondary);
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.asset-type-row__value {
  width: 52px;
  flex-shrink: 0;
  color: var(--xl-text);
  font-size: 12px;
  font-weight: 500;
  text-align: right;
}

.health-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

.health-item {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.health-item__label {
  color: var(--xl-text-secondary);
  font-size: 11px;
}

.health-item__value {
  overflow: hidden;
  font-family: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, monospace;
  font-size: 12px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 1280px) {
  .health-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 1100px) {
  .insight-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .insight-item + .insight-item {
    padding-top: 16px;
    padding-left: 0;
    border-top: 1px solid var(--xl-border);
    border-left: 0;
  }
}

@media (max-width: 768px) {
  .trend-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .trend-item + .trend-item {
    padding-top: 16px;
    padding-left: 0;
    border-top: 1px solid var(--xl-border);
    border-left: 0;
  }

  .system-strip {
    flex-direction: column;
    align-items: flex-start;
    gap: 10px;
  }

  .health-grid {
    width: 100%;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
