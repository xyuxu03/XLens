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
  fetchRestartScan,
  fetchExportScanReport,
  fetchListStrategies,
  fetchScanDiff
} from '@/service/api';
import { scanStatusMeta, stageStatusMeta, formatDuration, formatDateTime } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';
import { usePolling } from '@/composables/usePolling';

const route = useRoute();
const router = useRouter();
const scanId = route.params.id as string;

const loading = ref(false);
const detail = ref<Api.Scan.ScanDetail | null>(null);
const inputTargets = ref<Api.Scan.TargetSetView | null>(null);
const strategyTitles = ref<Record<string, string>>({});
const activeTab = ref('assets');
const scanDiff = ref<Api.Scan.ScanDiff | null>(null);
const diffLoading = ref(false);
const diffLoaded = ref(false);

async function loadDiff(force = false) {
  if (diffLoading.value || (diffLoaded.value && !force)) return;
  diffLoading.value = true;
  const { data, error } = await fetchScanDiff(scanId);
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
  const { data, error } = await fetchGetScan(scanId);
  if (!error && data) detail.value = data;
}

onMounted(async () => {
  loading.value = true;
  await loadDetail();
  loading.value = false;
  void Promise.allSettled([fetchScanTargets(scanId), fetchListStrategies(), loadEvents(true)]).then(results => {
    const [targets, strategies] = results;
    if (targets.status === 'fulfilled' && !targets.value.error && targets.value.data)
      inputTargets.value = targets.value.data;
    if (strategies.status === 'fulfilled' && !strategies.value.error && strategies.value.data) {
      const map: Record<string, string> = {};
      for (const st of strategies.value.data.strategies) map[st.name] = st.title;
      strategyTitles.value = map;
    }
  });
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
  const { data, error } = await fetchScanEvents(scanId, lastSeq, 300);
  if (error || !data?.length) return;
  events.value = [...events.value, ...data].slice(-1000);
  lastSeq = data[data.length - 1]!.seq;
  if (!logHover.value) {
    await nextTick();
    if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight;
  }
}

usePolling(
  async () => {
    await loadDetail();
    await loadEvents();
  },
  { interval: 5000, stopWhen: () => Boolean(detail.value && !isActive.value) }
);

// ---------------------------------------------------------------------------
// lifecycle + report
// ---------------------------------------------------------------------------
type LifecycleAction = 'cancel' | 'pause' | 'resume' | 'retry';
async function doAction(action: LifecycleAction) {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scanId);
  if (!error) await loadDetail();
}

async function restart() {
  const { data, error } = await fetchRestartScan(scanId);
  if (!error && data?.scan) router.push(`/scan-detail/${data.scan.seq}`);
}

const reportOptions: DropdownOption[] = [
  { label: 'Markdown 报告', key: 'md' },
  { label: 'HTML 报告', key: 'html' },
  { label: 'JSON 数据', key: 'json' }
];
async function exportReport(format: string) {
  const { data, error } = await fetchExportScanReport(scanId, format as 'md' | 'html' | 'json');
  if (error || !data) {
    window.$message?.error('报告导出失败');
    return;
  }
  const url = URL.createObjectURL(data);
  const a = document.createElement('a');
  a.href = url;
  a.download = `xlens-scan-${scanId}.${format}`;
  a.click();
  URL.revokeObjectURL(url);
}

const statusMeta = computed(() => scanStatusMeta(detail.value?.status ?? 'pending'));
const progressPct = computed(() => {
  const p = detail.value?.progress;
  if (!p?.total_jobs) return 0;
  return Math.round((p.done / p.total_jobs) * 100);
});
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <!-- hero -->
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <NButton size="small" @click="router.push('/tasks')">
        <template #icon><SvgIcon icon="mdi:arrow-left" /></template>
        返回
      </NButton>
      <span class="text-16px font-600">
        {{ strategyTitles[detail?.pipeline ?? ''] || detail?.pipeline || '扫描详情' }}
      </span>
      <span v-if="detail" class="font-mono text-xs opacity-60 cursor-pointer" title="复制原始 ID" @click="copyRawId">
        #{{ detail.seq }}
      </span>
      <NTag size="small" :type="statusMeta.color" :bordered="false">{{ statusMeta.label }}</NTag>
      <NTag v-if="detail?.execution_mode === 'recipe'" size="small" type="info" :bordered="false">固定流程</NTag>
      <span v-if="detail" class="text-xs opacity-50">
        耗时 {{ formatDuration(detail.started_at, detail.finished_at) }}
      </span>
      <div class="flex-1" />
      <NButton v-if="detail?.status === 'running'" size="small" @click="doAction('pause')">暂停</NButton>
      <NButton v-if="detail?.status === 'paused'" size="small" @click="doAction('resume')">恢复</NButton>
      <NButton v-if="detail?.status === 'failed'" size="small" @click="doAction('retry')">重试</NButton>
      <NButton v-if="detail && ['completed', 'failed', 'cancelled'].includes(detail.status)" size="small" @click="restart">重跑</NButton>
      <NButton v-if="isActive || detail?.status === 'paused'" size="small" @click="doAction('cancel')">
        取消
      </NButton>
      <NDropdown :options="reportOptions" @select="exportReport">
        <NButton size="small">
          <template #icon><SvgIcon icon="mdi:download-outline" /></template>
          报告
        </NButton>
      </NDropdown>
    </div>

    <div class="flex-y-center gap-12px shrink-0">
      <NProgress type="line" :percentage="progressPct" :height="6" class="flex-1" />
      <span class="font-mono text-xs opacity-70 tabular-nums shrink-0">
        {{ detail?.progress.done ?? 0 }}/{{ detail?.progress.total_jobs ?? 0 }} · 发现
        {{ detail?.progress.findings ?? 0 }}
      </span>
    </div>

    <NTabs v-model:value="activeTab" type="line" size="small" class="shrink-0">
      <NTab name="assets">资产结果</NTab>
      <NTab name="diff">新增资产</NTab>
      <NTab name="stages">阶段进度</NTab>
      <NTab name="log">任务日志</NTab>
      <NTab name="targets">输入目标</NTab>
    </NTabs>

    <div v-show="activeTab === 'assets'" class="flex-1 min-h-0">
      <AssetExplorer v-if="detail" scope="scan" :scan-id="detail.id" :project-id="detail.project_id" compact />
    </div>

    <div v-if="activeTab === 'diff'" class="flex-col flex-1 min-h-0 gap-12px">
      <div class="flex-y-center gap-8px shrink-0 flex-wrap">
        <NTag v-for="(count, type) in scanDiff?.by_type ?? {}" :key="type" size="small" :bordered="false">
          {{ type }} {{ count }}
        </NTag>
        <span v-if="scanDiff" class="text-xs opacity-60">
          共 {{ scanDiff.total }} 条 · 始于 {{ formatDateTime(scanDiff.since) }}
        </span>
        <div class="flex-1" />
        <NButton size="small" :loading="diffLoading" @click="loadDiff(true)">刷新</NButton>
      </div>
      <NSpin :show="diffLoading" class="flex-1 min-h-0">
        <NDataTable
          :columns="[
            { title: '类型', key: 'type', width: 130 },
            { title: '资产', key: 'value', minWidth: 280 },
            { title: '来源', key: 'source', width: 140, render: (row: Api.Asset.Asset) => row.source || '—' },
            {
              title: '首次发现',
              key: 'first_seen',
              width: 170,
              render: (row: Api.Asset.Asset) => formatDateTime(row.first_seen)
            },
            {
              title: '最近发现',
              key: 'last_seen',
              width: 170,
              render: (row: Api.Asset.Asset) => formatDateTime(row.last_seen)
            }
          ]"
          :data="scanDiff?.assets ?? []"
          :bordered="false"
          size="small"
          :scroll-x="900"
          flex-height
        >
          <template #empty><NEmpty description="暂无新增资产" /></template>
        </NDataTable>
      </NSpin>
    </div>

    <div v-if="activeTab === 'stages'" class="flex-1 min-h-0 overflow-y-auto">
      <NDataTable
        :columns="[
          {
            title: '#',
            key: 'ordinal',
            width: 56,
            render: (row: Api.Scan.Stage) => (row.ordinal ? String(row.ordinal).padStart(2, '0') : '—')
          },
          { title: '阶段', key: 'name', minWidth: 160 },
          { title: '能力', key: 'capability', minWidth: 160 },
          {
            title: '状态',
            key: 'status',
            width: 110,
            render: (row: Api.Scan.Stage) => {
              const m = stageStatusMeta(row.status);
              return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label });
            }
          },
          {
            title: '进度',
            key: 'progress',
            width: 160,
            render: (row: Api.Scan.Stage) => `${row.done_jobs}/${row.total_jobs}`
          },
          {
            title: '耗时',
            key: 'duration',
            width: 120,
            render: (row: Api.Scan.Stage) => formatDuration(row.started_at, row.finished_at)
          }
        ]"
        :data="detail?.stages ?? []"
        :bordered="false"
        size="small"
      />
    </div>

    <div
      v-if="activeTab === 'log'"
      ref="logEl"
      class="flex-1 min-h-0 overflow-y-auto rounded bg-[#0f172a] p-12px font-mono text-xs text-slate-200"
      @mouseenter="logHover = true"
      @mouseleave="logHover = false"
    >
      <div v-for="e in events" :key="e.seq" class="leading-relaxed">
        <span class="opacity-50">{{ formatDateTime(e.created_at) }}</span>
        <span class="ml-2 text-sky-300">{{ e.type }}</span>
        <span v-if="e.payload" class="ml-2 opacity-70">{{ JSON.stringify(e.payload) }}</span>
      </div>
      <NEmpty v-if="!events.length" description="暂无日志" class="py-12" />
    </div>

    <div v-if="activeTab === 'targets'" class="flex-1 min-h-0 overflow-y-auto">
      <NDataTable
        :columns="[
          { title: '目标', key: 'value', minWidth: 240 },
          {
            title: '类型',
            key: 'kind',
            width: 120,
            render: (row: Api.Scan.Target) => String(row.kind ?? row.type ?? '—')
          }
        ]"
        :data="inputTargets?.targets ?? []"
        :bordered="false"
        size="small"
      />
    </div>
  </div>
</template>
