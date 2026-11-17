<script setup lang="ts">
import { computed, h, nextTick, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NTag, NProgress, NButton, NDropdown, type DropdownOption } from 'naive-ui';
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
import {
  fetchGetScan,
  fetchScanTargets,
  fetchScanEvents,
  fetchCancelScan,
  fetchPauseScan,
  fetchResumeScan,
  fetchRetryScan,
  fetchExportScanReport,
  fetchListStrategies,
  fetchListProjects,
  fetchScanDiff,
  fetchScanSummary
} from '@/service/api';
import { scanStatusMeta, stageStatusMeta, formatDuration, formatDateTime, formatCount } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';
import { usePolling } from '@/composables/usePolling';
import { enumQuery, useRouteQueryState } from '@/composables/useRouteQueryState';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite } = useCapabilities();
const route = useRoute();
const router = useRouter();
const scanId = computed(() => String(route.params.id ?? ''));

const loading = ref(false);
const detail = ref<Api.Scan.ScanDetail | null>(null);
const summary = ref<Api.Scan.ScanSummary | null>(null);
const inputTargets = ref<Api.Scan.TargetSetView | null>(null);
const strategyTitles = ref<Record<string, string>>({});
const projects = ref<Api.Project.Project[]>([]);
const TAB_KEYS = ['overview', 'assets', 'diff', 'stages', 'log'] as const;
const tabQuery = useRouteQueryState({
  tab: enumQuery(TAB_KEYS, 'overview')
});
const activeTab = computed<string>({
  get: () => tabQuery.tab,
  set: value => {
    tabQuery.tab = TAB_KEYS.includes(value as (typeof TAB_KEYS)[number])
      ? (value as (typeof TAB_KEYS)[number])
      : 'assets';
  }
});
const scanDiff = ref<Api.Scan.ScanDiff | null>(null);
const diffLoading = ref(false);
const diffLoaded = ref(false);

async function loadDiff(force = false) {
  if (diffLoading.value || (diffLoaded.value && !force)) return;
  diffLoading.value = true;
  const { data, error } = await fetchScanDiff(scanId.value);
  diffLoading.value = false;
  if (error) {
    window.$message?.error('新增资产加载失败');
    return;
  }
  scanDiff.value = data ?? null;
  diffLoaded.value = true;
}

watch(activeTab, tab => {
  if (tab === 'diff') void loadDiff();
});

const isActive = computed(() => ['running', 'pending', 'pausing', 'cancelling'].includes(detail.value?.status ?? ''));

async function copyRawId() {
  if (!detail.value?.id) return;
  const ok = await copyToClipboard(detail.value.id);
  if (ok) window.$message?.success('原始 ID 已复制');
}

async function loadDetail() {
  const { data, error } = await fetchGetScan(scanId.value);
  if (!error && data) detail.value = data;
}

async function loadSummary() {
  const { data, error } = await fetchScanSummary(scanId.value);
  if (!error && data) summary.value = data;
}

async function loadAuxiliary(resetEvents = true) {
  const results = await Promise.allSettled([
    fetchScanTargets(scanId.value),
    fetchListStrategies(),
    fetchListProjects(),
    loadEvents(resetEvents)
  ]);
  const [targets, strategies, projectList] = results;
  if (targets.status === 'fulfilled' && !targets.value.error && targets.value.data) {
    inputTargets.value = targets.value.data;
  }
  if (strategies.status === 'fulfilled' && !strategies.value.error && strategies.value.data) {
    const map: Record<string, string> = {};
    for (const st of strategies.value.data.strategies) map[st.name] = st.title;
    strategyTitles.value = map;
  }
  if (projectList.status === 'fulfilled' && !projectList.value.error && projectList.value.data) {
    projects.value = projectList.value.data;
  }
}

onMounted(async () => {
  loading.value = true;
  await Promise.all([loadDetail(), loadSummary()]);
  loading.value = false;
  void loadAuxiliary();
});

// ---------------------------------------------------------------------------
// incremental event log (seq cursor — never replays the whole stream)
// ---------------------------------------------------------------------------
const events = ref<Api.Event.ScanEvent[]>([]);
const logEl = ref<HTMLElement>();
const logHover = ref(false);
let lastSeq = 0;

async function loadEvents(reset = false) {
  if (reset) {
    lastSeq = 0;
    events.value = [];
  }
  const { data, error } = await fetchScanEvents(scanId.value, lastSeq, 300);
  if (error || !data?.length) return;
  events.value = [...events.value, ...data].slice(-1000);
  lastSeq = data[data.length - 1]!.seq;
  if (!logHover.value) {
    await nextTick();
    if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight;
  }
}

const polling = usePolling(
  async () => {
    await Promise.all([loadDetail(), loadSummary(), loadEvents()]);
  },
  {
    interval: 5000,
    immediate: false,
    stopWhen: () => Boolean(detail.value && !isActive.value)
  }
);

// Detail load flips isActive once the first snapshot lands; start polling then
// (keeps the lexical `polling` reference after its declaration).
watch(isActive, active => {
  if (active) polling.start();
});

/** Re-arm the live poller after a resume/retry or a scan id change. */
function syncPolling() {
  if (isActive.value) {
    polling.start();
    polling.refresh();
    return;
  }
  polling.stop();
}

watch(
  () => route.params.id,
  async (next, previous) => {
    if (!next || next === previous) return;
    detail.value = null;
    inputTargets.value = null;
    scanDiff.value = null;
    diffLoaded.value = false;
    events.value = [];
    lastSeq = 0;
    loading.value = true;
    await Promise.all([loadDetail(), loadSummary()]);
    loading.value = false;
    void loadAuxiliary();
    if (activeTab.value === 'diff') void loadDiff(true);
    syncPolling();
  }
);

// ---------------------------------------------------------------------------
// lifecycle + report
// ---------------------------------------------------------------------------
type LifecycleAction = 'cancel' | 'pause' | 'resume' | 'retry';
async function doAction(action: LifecycleAction) {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scanId.value);
  if (error) return;
  await loadDetail();
  syncPolling();
}

const reportOptions: DropdownOption[] = [
  { label: 'Markdown 报告', key: 'md' },
  { label: 'HTML 报告', key: 'html' },
  { label: 'JSON 数据', key: 'json' }
];
async function exportReport(format: string) {
  const { data, error } = await fetchExportScanReport(scanId.value, format as 'md' | 'html' | 'json');
  if (error || !data) {
    window.$message?.error('报告导出失败');
    return;
  }
  const url = URL.createObjectURL(data);
  const a = document.createElement('a');
  a.href = url;
  a.download = `xlens-scan-${scanId.value}.${format}`;
  a.click();
  URL.revokeObjectURL(url);
}

const statusMeta = computed(() => scanStatusMeta(detail.value?.status ?? 'pending'));
const progressPct = computed(() => {
  const p = detail.value?.progress;
  if (!p?.total_jobs) return 0;
  return Math.round((p.done / p.total_jobs) * 100);
});
const assetCounts = computed(() => summary.value?.asset_counts ?? {});
/** 页头「目标范围」：优先展示前两个目标，超出用 +N 表示。 */
const targetSummary = computed(() => {
  const targets = (inputTargets.value?.targets ?? []).map(t => t.value);
  if (!targets.length) return '—';
  const shown = targets.slice(0, 2).join('、');
  return targets.length > 2 ? `${shown} +${targets.length - 2}` : shown;
});
const totalAssets = computed(() => Object.values(assetCounts.value).reduce((sum, n) => sum + n, 0));

/** 去掉 `scan_` 前缀后的短 ID（展示与复制都用它） */
const shortId = computed(() => (detail.value?.id ?? scanId.value).replace(/^scan_/, '').slice(0, 8));
const projectName = computed(() => projects.value.find(project => project.id === detail.value?.project_id)?.name ?? '—');

/** 执行指标：只展示本次扫描真实产出的资产类型，缺失类型不强行补 0 卡。 */
const statCards = computed(() => [
  { label: '总资产', value: formatCount(totalAssets.value), icon: 'mdi:database-outline', color: 'rgb(var(--info-color))' },
  { label: '站点', value: formatCount(assetCounts.value.webapp ?? 0), icon: 'mdi:web', color: 'rgb(var(--primary-color))' },
  {
    label: '子域名',
    value: formatCount((assetCounts.value.subdomain ?? 0) + (assetCounts.value.domain ?? 0)),
    icon: 'mdi:sitemap-outline',
    color: 'rgb(var(--primary-color))'
  },
  { label: 'IP', value: formatCount(assetCounts.value.ip ?? 0), icon: 'mdi:ip-outline', color: 'rgb(var(--info-color))' },
  { label: '端口', value: formatCount(assetCounts.value.port ?? 0), icon: 'mdi:ethernet-cable', color: 'rgb(var(--success-color))' },
  { label: '服务', value: formatCount(assetCounts.value.service ?? 0), icon: 'mdi:server-network-outline', color: 'rgb(var(--success-color))' },
  { label: 'URL / 端点', value: formatCount((assetCounts.value.url ?? 0) + (assetCounts.value.endpoint ?? 0)), icon: 'mdi:link-variant', color: 'rgb(var(--warning-color))' },
  { label: '漏洞', value: formatCount(assetCounts.value.vulnerability ?? 0), icon: 'mdi:shield-alert-outline', color: 'rgb(var(--error-color))' }
]);

/** 当前阶段高亮 */
function stageRowClass(row: Api.Scan.Stage) {
  return row.status === 'running' ? 'scan-stage-row--active' : '';
}

/** 当前正在执行的阶段（用于「阶段进度」高亮） */
const currentStage = computed(() => (detail.value?.stages ?? []).find(stage => stage.status === 'running'));
const stageProgress = computed(() => {
  const stages = detail.value?.stages ?? [];
  return { done: stages.filter(s => s.status === 'done').length, total: stages.length };
});
/** 已运行时长：运行中按当前时间算，结束的按 finished_at 算 */
const runDuration = computed(() => formatDuration(detail.value?.started_at, detail.value?.finished_at));

/** 「新增资产」空状态要区分：未开始 / 执行中 / 已完成无新增 / 失败 */
const diffEmptyDescription = computed(() => {
  switch (detail.value?.status) {
    case 'pending':
      return '任务尚未开始执行，新增资产会在扫描过程中陆续出现。';
    case 'running':
    case 'pausing':
      return '扫描正在执行，发现新增资产后会实时出现在这里。';
    case 'failed':
      return '任务执行失败，没有产出可对比的新增资产。';
    case 'cancelled':
      return '任务已取消，未完成资产对比。';
    default:
      return '本次扫描相比历史任务没有发现新增资产。';
  }
});
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <NCard size="small" :bordered="false" class="xl-workbench flex-1 min-h-0" content-class="xl-workbench__content">
      <section class="scan-hero">
        <div class="scan-hero__head">
          <div class="scan-hero__ring">
            <NProgress
              type="circle"
              :percentage="progressPct"
              :stroke-width="7"
              :show-indicator="false"
              :size="76"
              :status="detail?.status === 'failed' ? 'error' : 'default'"
            />
            <span class="scan-hero__ring-text">{{ progressPct }}%</span>
          </div>

          <div class="scan-hero__copy">
            <div class="scan-hero__title-row">
              <h1 class="scan-hero__title">{{ detail?.name || `扫描任务 #${shortId}` }}</h1>
              <StatusTag :label="statusMeta.label" :tone="statusMeta.color" />
              <span class="scan-hero__chip">{{ detail?.execution_mode === 'recipe' ? '固定流程' : '自定义 Pipeline' }}</span>
            </div>

            <div class="scan-hero__sub">
              <span v-if="targetSummary !== '—'" class="scan-hero__sub-item">
                <SvgIcon icon="mdi:target" />
                <span class="truncate" :title="targetSummary">{{ targetSummary }}</span>
                <span class="scan-hero__sep">·</span>
              </span>
              <span v-if="projectName !== '—'" class="scan-hero__sub-item">
                <SvgIcon icon="mdi:folder-outline" />
                {{ projectName }}
                <span class="scan-hero__sep">·</span>
              </span>
              <button type="button" class="scan-hero__id" title="复制任务 ID" @click="copyRawId">
                <span class="xl-mono">#{{ shortId }}</span>
                <SvgIcon icon="mdi:content-copy" />
              </button>
            </div>
          </div>

          <div class="scan-hero__actions">
            <NButton v-if="canWrite && detail?.status === 'running'" size="small" @click="doAction('pause')">
              <template #icon><SvgIcon icon="mdi:pause" /></template>
              暂停
            </NButton>
            <NButton v-if="canWrite && detail?.status === 'paused'" size="small" @click="doAction('resume')">
              <template #icon><SvgIcon icon="mdi:play" /></template>
              恢复
            </NButton>
            <NButton v-if="canWrite && detail?.status === 'failed'" size="small" @click="doAction('retry')">
              <template #icon><SvgIcon icon="mdi:refresh" /></template>
              重试
            </NButton>
            <NButton v-if="canWrite && (isActive || detail?.status === 'paused')" size="small" type="error" secondary @click="doAction('cancel')">
              <template #icon><SvgIcon icon="mdi:stop" /></template>
              终止
            </NButton>
            <NDropdown :options="reportOptions" @select="exportReport">
              <NButton size="small" type="primary">
                <template #icon><SvgIcon icon="mdi:download-outline" /></template>
                下载报告
              </NButton>
            </NDropdown>
            <NButton circle size="small" title="返回任务列表" aria-label="返回任务列表" @click="router.push('/tasks')">
              <template #icon><SvgIcon icon="mdi:arrow-left" /></template>
            </NButton>
          </div>
        </div>

        <div class="scan-hero__stats">
          <div class="scan-kpi">
            <span class="scan-kpi__label">阶段进度</span>
            <span class="scan-kpi__value">
              <template v-if="currentStage">进行中 · {{ currentStage.name }}</template>
              <template v-else>{{ stageProgress.done }}/{{ stageProgress.total }} 已完成</template>
            </span>
          </div>
          <div class="scan-kpi">
            <span class="scan-kpi__label">创建时间</span>
            <span class="scan-kpi__value xl-num">{{ detail ? formatDateTime(detail.created_at) : '—' }}</span>
          </div>
          <div class="scan-kpi">
            <span class="scan-kpi__label">完成时间</span>
            <span class="scan-kpi__value xl-num">{{ detail?.finished_at ? formatDateTime(detail.finished_at) : '—' }}</span>
          </div>
          <div class="scan-kpi">
            <span class="scan-kpi__label">运行时长</span>
            <span class="scan-kpi__value xl-num">{{ runDuration }}</span>
          </div>
        </div>
      </section>

      <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs w-full">
        <NTab name="overview">任务概览</NTab>
        <NTab name="assets">资产结果</NTab>
        <NTab name="diff">新增资产</NTab>
        <NTab name="stages">阶段进度</NTab>
        <NTab name="log">执行日志</NTab>
      </NTabs>

      <div v-if="activeTab === 'overview'" class="scan-overview">
        <div class="scan-overview__col scan-overview__col--main">
          <section class="xl-panel p-16px">
            <div class="mb-14px flex-y-center gap-8px">
              <span class="text-sm font-600">任务进度</span>
              <div class="flex-1" />
              <span class="font-mono text-xs text-secondary tabular-nums">{{ detail?.progress.done ?? 0 }}/{{ detail?.progress.total_jobs ?? 0 }}</span>
            </div>
            <NProgress type="line" :percentage="progressPct" :height="8" :show-indicator="false" />
            <div class="mt-18px grid grid-cols-2 gap-10px sm:grid-cols-4">
              <div v-for="card in statCards" :key="card.label" class="scan-metric">
                <SvgIcon :icon="card.icon" class="text-20px" :style="{ color: card.color }" />
                <div class="min-w-0">
                  <div class="text-xl font-650 tabular-nums leading-tight">{{ card.value }}</div>
                  <div class="text-xs text-secondary">{{ card.label }}</div>
                </div>
              </div>
            </div>
          </section>

          <section class="xl-panel p-16px">
            <div class="mb-12px text-sm font-600">资产类型分布</div>
            <div v-if="Object.keys(assetCounts).length" class="flex flex-wrap gap-8px">
              <NTag v-for="(count, type) in assetCounts" :key="type" size="small" :bordered="false" round>
                {{ type }} <span class="ml-4px font-600 tabular-nums">{{ formatCount(count) }}</span>
              </NTag>
            </div>
            <div v-else class="py-16px text-center text-xs text-secondary">暂无资产数据</div>
          </section>
        </div>

        <div class="scan-overview__col">
          <section class="xl-panel p-16px">
            <div class="mb-12px text-sm font-600">任务详情</div>
            <dl class="scan-detail-list">
              <div><dt>任务 ID</dt><dd class="font-mono">#{{ (detail?.id ?? scanId).replace(/^scan_/, '').slice(0, 8) }}</dd></div>
              <div><dt>任务名称</dt><dd>{{ detail?.name || '—' }}</dd></div>
              <div><dt>任务类型</dt><dd>{{ detail?.execution_mode === 'recipe' ? '固定流程' : '自定义 Pipeline' }}</dd></div>
              <div><dt>目标范围</dt><dd class="truncate" :title="targetSummary">{{ targetSummary }}</dd></div>
              <div><dt>输入目标</dt><dd>{{ inputTargets?.targets.length ?? 0 }} 个</dd></div>
              <div><dt>创建时间</dt><dd class="tabular-nums">{{ detail ? formatDateTime(detail.created_at) : '—' }}</dd></div>
              <div><dt>完成时间</dt><dd class="tabular-nums">{{ detail?.finished_at ? formatDateTime(detail.finished_at) : '—' }}</dd></div>
            </dl>
          </section>

          <section class="xl-panel p-16px">
            <div class="mb-12px text-sm font-600">执行状况</div>
            <dl class="scan-detail-list">
              <div><dt>状态</dt><dd>{{ statusMeta.label }}</dd></div>
              <div><dt>完成进度</dt><dd class="tabular-nums">{{ detail?.progress.done ?? 0 }} / {{ detail?.progress.total_jobs ?? 0 }}</dd></div>
              <div><dt>发现数量</dt><dd class="tabular-nums">{{ formatCount(detail?.progress.findings ?? 0) }}</dd></div>
              <div><dt>原始 ID</dt><dd class="cursor-pointer font-mono text-xs" title="复制原始 ID" @click="copyRawId">{{ (detail?.id ?? '—').slice(0, 12) }}</dd></div>
            </dl>
          </section>
        </div>
      </div>

      <div v-show="activeTab === 'assets'" class="flex-1 min-h-0">
        <AssetExplorer v-if="detail" scope="scan" :scan-id="detail.id" :project-id="detail.project_id" compact class="scan-asset" />
      </div>

      <div v-if="activeTab === 'diff'" class="flex-col flex-1 min-h-0 gap-12px">
        <div class="xl-filter-bar xl-filter-bar--card">
          <NTag v-for="(count, type) in scanDiff?.by_type ?? {}" :key="type" size="small" :bordered="false">{{ type }} {{ count }}</NTag>
          <span v-if="scanDiff" class="text-xs text-secondary">共 {{ scanDiff.total }} 条 · 始于 {{ formatDateTime(scanDiff.since) }}</span>
          <div class="flex-1" />
          <NButton circle size="small" :loading="diffLoading" title="刷新" aria-label="刷新新增资产" @click="loadDiff(true)">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
          </NButton>
        </div>
        <div class="xl-data-region">
          <NSpin :show="diffLoading" class="h-full">
            <NDataTable
              :columns="[
                { title: '类型', key: 'type', width: 130 },
                { title: '资产', key: 'value', minWidth: 280, ellipsis: { tooltip: true } },
                { title: '来源', key: 'source', width: 140, render: (row: Api.Asset.Asset) => row.source || '—' },
                { title: '首次发现', key: 'first_seen', width: 170, render: (row: Api.Asset.Asset) => formatDateTime(row.first_seen) },
                { title: '最近发现', key: 'last_seen', width: 170, render: (row: Api.Asset.Asset) => formatDateTime(row.last_seen) }
              ]"
              :data="scanDiff?.assets ?? []"
              :bordered="false"
              size="small"
              :scroll-x="900"
              flex-height
              class="h-full"
            >
              <template #empty>
                <EmptyState
                  :compact="true"
                  icon="mdi:file-plus-outline"
                  title="暂无新增资产"
                  :description="diffEmptyDescription"
                />
              </template>
            </NDataTable>
          </NSpin>
        </div>
      </div>

      <div v-if="activeTab === 'stages'" class="xl-data-region">
        <NDataTable
          :columns="[
            { title: '#', key: 'ordinal', width: 56, render: (row: Api.Scan.Stage) => (row.ordinal ? String(row.ordinal).padStart(2, '0') : '—') },
            { title: '阶段', key: 'name', minWidth: 160, ellipsis: { tooltip: true } },
            { title: '能力', key: 'capability', minWidth: 160, ellipsis: { tooltip: true } },
            { title: '状态', key: 'status', width: 110, render: (row: Api.Scan.Stage) => { const m = stageStatusMeta(row.status); return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label }); } },
            { title: '进度', key: 'progress', width: 160, render: (row: Api.Scan.Stage) => `${row.done_jobs}/${row.total_jobs}` },
            { title: '耗时', key: 'duration', width: 120, render: (row: Api.Scan.Stage) => formatDuration(row.started_at, row.finished_at) }
          ]"
          :data="detail?.stages ?? []"
          :bordered="false"
          size="small"
          :row-class-name="stageRowClass"
          flex-height
          class="h-full"
        >
          <template #empty>
            <EmptyState compact icon="mdi:sitemap-outline" title="暂无阶段信息" description="任务开始执行后，各阶段的进度会显示在这里。" />
          </template>
        </NDataTable>
      </div>

      <div v-if="activeTab === 'log'" ref="logEl" class="flex-1 min-h-0 overflow-y-auto rounded bg-[var(--xl-terminal-bg)] p-12px font-mono text-xs text-[var(--xl-terminal-text)]" @mouseenter="logHover = true" @mouseleave="logHover = false">
        <div v-for="e in events" :key="e.seq" class="leading-relaxed">
          <span class="opacity-50">{{ formatDateTime(e.created_at) }}</span>
          <span class="ml-2 text-[var(--xl-terminal-accent)]">{{ e.type }}</span>
          <span v-if="e.payload" class="ml-2 opacity-70">{{ JSON.stringify(e.payload) }}</span>
        </div>
        <div v-if="!events.length" class="flex h-full flex-col items-center justify-center gap-6px text-xs opacity-50">
          <SvgIcon icon="mdi:console" class="text-28px" />
          任务开始执行后，事件会实时输出到这里
        </div>
      </div>
    </NCard>
  </div>
</template>

<style scoped>
.scan-asset :deep(.xl-workbench) {
  border: none !important;
  box-shadow: none !important;
  background: transparent !important;
}
.scan-asset :deep(.xl-workbench > .n-card__content) {
  padding: 0 !important;
}

/* 任务详情页头：第一行 进度环 + 标题/副标题 + 操作，第二行 KPI 条 */
.scan-hero {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  gap: 14px;
  padding: 16px 20px 14px;
  background:
    radial-gradient(120% 150% at 100% 0%, rgb(var(--primary-color) / 0.1), transparent 55%),
    linear-gradient(102deg, rgb(var(--primary-color) / 0.05), transparent 62%),
    rgb(var(--container-bg-color));
  border: 1px solid rgb(var(--primary-color) / 0.12);
  border-radius: 12px;
}

.scan-hero__head {
  display: flex;
  align-items: center;
  gap: 18px;
}

.scan-hero__ring {
  position: relative;
  display: flex;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
}

.scan-hero__ring-text {
  position: absolute;
  color: var(--xl-text);
  font-size: 18px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}

.scan-hero__copy {
  min-width: 0;
  flex: 1;
}

.scan-hero__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.scan-hero__title {
  overflow: hidden;
  margin: 0;
  color: var(--xl-text);
  font-size: 19px;
  font-weight: 650;
  letter-spacing: -0.01em;
  line-height: 1.35;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.scan-hero__chip {
  padding: 1px 8px;
  color: var(--xl-text-secondary);
  font-size: 11px;
  font-weight: 500;
  background: var(--xl-inset);
  border-radius: 999px;
}

.scan-hero__sub {
  display: flex;
  min-width: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 5px;
  color: var(--xl-text-secondary);
  font-size: 12.5px;
}

.scan-hero__sub-item {
  display: inline-flex;
  min-width: 0;
  align-items: center;
  gap: 4px;
}

.scan-hero__sub-item svg {
  flex-shrink: 0;
  opacity: 0.6;
}

.scan-hero__sep {
  opacity: 0.4;
}

/* 可复制的短 ID：弱化为一个小胶囊，不再和标题抢视线 */
.scan-hero__id {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 2px;
  padding: 1px 7px;
  color: var(--xl-text-secondary);
  font-size: 11px;
  background: var(--xl-surface);
  border: 1px solid var(--xl-border);
  border-radius: 5px;
  cursor: pointer;
  transition:
    color 0.18s ease,
    border-color 0.18s ease;
}

.scan-hero__id:hover {
  color: rgb(var(--primary-color));
  border-color: rgb(var(--primary-color) / 0.4);
}

.scan-hero__actions {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 8px;
}

.scan-hero__stats {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding-top: 12px;
  border-top: 1px solid var(--xl-border);
}

.scan-kpi {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
  padding-left: 16px;
  border-left: 1px solid var(--xl-border);
}

.scan-kpi:first-child {
  padding-left: 0;
  border-left: 0;
}

.scan-kpi__label {
  color: var(--xl-text-tertiary);
  font-size: 11px;
}

.scan-kpi__value {
  overflow: hidden;
  color: var(--xl-text);
  font-size: 13px;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 概览两栏：左主右辅，各自纵向堆叠，避免栅格把卡片拉出大片空白 */
.scan-overview {
  display: grid;
  min-height: 0;
  flex: 1;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 12px;
  overflow-y: auto;
  align-items: start;
}

.scan-overview__col {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 12px;
}

@media (max-width: 1024px) {
  .scan-overview {
    grid-template-columns: minmax(0, 1fr);
  }
}

/* 概览里的指标块：浅灰底 + 图标 */
.scan-metric {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  background: var(--xl-inset);
  border-radius: 8px;
}

/* 阶段进度：当前执行中的行加主色左边条 */
:deep(.scan-stage-row--active .n-data-table-td) {
  background: var(--xl-primary-soft) !important;
}

:deep(.scan-stage-row--active .n-data-table-td:first-child) {
  box-shadow: inset 3px 0 0 rgb(var(--primary-color));
}

/* 详情键值对 */
.scan-detail-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  font-size: 13px;
}

.scan-detail-list > div {
  display: flex;
  gap: 12px;
}

.scan-detail-list dt {
  width: 68px;
  flex-shrink: 0;
  color: var(--xl-muted);
}

.scan-detail-list dd {
  min-width: 0;
  margin: 0;
  color: rgb(var(--base-text-color));
}

@media (max-width: 1100px) {
  .scan-hero__head {
    flex-wrap: wrap;
  }

  .scan-hero__actions {
    width: 100%;
    justify-content: flex-end;
  }

  .scan-hero__stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px 0;
  }

  .scan-kpi:nth-child(3) {
    padding-left: 0;
    border-left: 0;
  }
}
</style>
