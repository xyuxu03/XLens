<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NTag, NProgress, NButton, NPopconfirm, NTooltip } from 'naive-ui';
import SvgIcon from '@/components/custom/svg-icon.vue';
import { useRouter } from 'vue-router';
import {
  fetchListScansPaged,
  fetchListProjects,
  fetchListStrategies,
  fetchCancelScan,
  fetchPauseScan,
  fetchResumeScan,
  fetchRetryScan,
  fetchRestartScan,
  fetchDeleteScan,
  fetchBatchScans
} from '@/service/api';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';
import { strategyMetaOf } from '@/constants/scan';
import type { HeroStat } from '@/components/custom/layout/page-hero.vue';
import PageHero from '@/components/custom/layout/page-hero.vue';
import StatusTag from '@/components/custom/ui/status-tag.vue';
import { usePagedQuery } from '@/composables/usePagedQuery';
import { usePolling } from '@/composables/usePolling';
import { enumQuery, stringQuery, useRouteQueryState } from '@/composables/useRouteQueryState';

const router = useRouter();

const projects = ref<Api.Project.Project[]>([]);
const strategyTitles = ref<Record<string, string>>({});

const SCAN_STATUSES = [
  '',
  'pending',
  'running',
  'pausing',
  'paused',
  'cancelling',
  'completed',
  'failed',
  'cancelled'
] as const;

/**
 * The URL owns every filter that must survive a refresh or a deep link from the
 * dashboard. Selections and dialogs stay component-local.
 */
const filters = useRouteQueryState({
  project_id: stringQuery(),
  status: enumQuery(SCAN_STATUSES, ''),
  batch_id: stringQuery()
});

function clearBatchFilter() {
  filters.batch_id = '';
}

/** 各状态的全局任务数：hero 指标用，与当前分页无关。 */
const statusCounts = reactive({ running: 0, pending: 0, completed: 0, failed: 0 });

async function loadStatusCounts() {
  const statuses = ['running', 'pending', 'completed', 'failed'] as const;
  const results = await Promise.all(
    statuses.map(status =>
      fetchListScansPaged({ status, limit: 1, offset: 0, project_id: filters.project_id || undefined })
    )
  );
  statuses.forEach((status, index) => {
    const res = results[index];
    if (!res.error && res.data) statusCounts[status] = res.data.total;
  });
}

const {
  items: scans,
  total,
  page,
  pageSize,
  pageSizes,
  loading,
  load,
  reload
} = usePagedQuery<Api.Scan.Scan, Api.Scan.ListScansParams>({
  filters: computed(() => ({
    project_id: filters.project_id || undefined,
    status: (filters.status || undefined) as Api.Scan.ScanStatus | undefined,
    batch_id: filters.batch_id || undefined
  })),
  fetcher: async q => {
    const { data, error } = await fetchListScansPaged(q);
    return { data, error };
  }
});

/** Deliberately client-only: the backend list endpoint has no keyword parameter. */
const clientPageKeyword = ref('');
const clientStrategy = ref('');
const clientPageFilteredScans = computed(() => {
  const keyword = clientPageKeyword.value.trim().toLowerCase();
  return scans.value.filter(scan => {
    if (clientStrategy.value && scan.pipeline !== clientStrategy.value) return false;
    if (!keyword) return true;
    const searchText = [
      scan.name,
      scan.pipeline,
      strategyTitles.value[scan.pipeline],
      scan.target_set_id,
      ...(scan.targets ?? [])
    ]
      .filter(Boolean)
      .join(' ')
      .toLowerCase();
    return searchText.includes(keyword);
  });
});

const strategyOptions = computed(() => [
  { label: '全部策略', value: '' },
  ...Object.entries(strategyTitles.value).map(([name, title]) => ({ label: title, value: name }))
]);

const autoRefresh = ref(true);
const polling = usePolling(
  async () => {
    await load();
  },
  { interval: 9000, immediate: false }
);
watch(
  autoRefresh,
  enabled => {
    if (enabled) polling.start();
    else polling.stop();
  },
  { immediate: true }
);

const projectOptions = computed(() => [
  { label: '全部项目', value: '' },
  ...projects.value.map(p => ({ label: p.name, value: p.id }))
]);
const statusOptions = [
  { label: '全部', value: '' },
  { label: '等待中', value: 'pending' },
  { label: '运行中', value: 'running' },
  { label: '暂停中', value: 'pausing' },
  { label: '已暂停', value: 'paused' },
  { label: '取消中', value: 'cancelling' },
  { label: '已完成', value: 'completed' },
  { label: '失败', value: 'failed' },
  { label: '已取消', value: 'cancelled' }
];

onMounted(async () => {
  void loadStatusCounts();
  const [projRes, stratRes] = await Promise.all([fetchListProjects(), fetchListStrategies()]);
  if (!projRes.error && projRes.data) projects.value = projRes.data;
  if (!stratRes.error && stratRes.data) {
    const map: Record<string, string> = {};
    for (const st of stratRes.data.strategies) map[st.name] = st.title;
    strategyTitles.value = map;
  }
});

const heroStats = computed<HeroStat[]>(() => [
  {
    icon: 'mdi:clipboard-list-outline',
    label: '全部任务',
    value: total.value,
    tone: 'primary',
    clickable: true,
    active: !filters.status
  },
  {
    icon: 'mdi:progress-clock',
    label: '运行中',
    value: statusCounts.running,
    tone: 'info',
    clickable: true,
    active: filters.status === 'running'
  },
  {
    icon: 'mdi:timer-sand',
    label: '等待执行',
    value: statusCounts.pending,
    tone: 'warning',
    clickable: true,
    active: filters.status === 'pending'
  },
  {
    icon: 'mdi:check-circle-outline',
    label: '已完成',
    value: statusCounts.completed,
    tone: 'success',
    clickable: true,
    active: filters.status === 'completed'
  },
  {
    icon: 'mdi:alert-circle-outline',
    label: '执行失败',
    value: statusCounts.failed,
    tone: 'error',
    clickable: true,
    active: filters.status === 'failed'
  }
]);

const statStatus: Record<string, string> = {
  全部任务: '',
  运行中: 'running',
  等待执行: 'pending',
  已完成: 'completed',
  执行失败: 'failed'
};

function onStatClick(stat: HeroStat) {
  filters.status = (statStatus[stat.label] ?? '') as (typeof SCAN_STATUSES)[number];
  void reload();
}

function resetFilters() {
  filters.project_id = '';
  filters.status = '';
  filters.batch_id = '';
  clientPageKeyword.value = '';
  clientStrategy.value = '';
  void reload();
  void loadStatusCounts();
}

function requestErrorMessage(error: unknown) {
  return String(
    (error as { msg?: string; message?: string })?.msg || (error as { message?: string })?.message || '请求失败'
  );
}

type LifecycleAction = 'cancel' | 'pause' | 'resume' | 'retry';
async function doAction(scan: Api.Scan.Scan, action: LifecycleAction) {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scan.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  await load();
}
async function removeScan(scan: Api.Scan.Scan) {
  const { error } = await fetchDeleteScan(scan.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error) || '删除失败');
    return;
  }
  window.$message?.success('扫描记录已删除');
  await load();
}

// Selection keys and row snapshots are independent of the current server page.
const checkedRowKeys = ref<string[]>([]);
const selectedScanMap = reactive<Record<string, Api.Scan.Scan>>({});
watch([checkedRowKeys, scans], ([keys, rows]) => {
  const selected = new Set(keys);
  for (const row of rows) {
    if (selected.has(row.id)) selectedScanMap[row.id] = row;
  }
});

async function restartScan(scan: Api.Scan.Scan) {
  const { data, error } = await fetchRestartScan(scan.id);
  if (!error && data?.scan) router.push(`/scan-detail/${data.scan.seq}`);
}

const batchRunning = ref<Api.Scan.BatchScanAction | null>(null);
const batchBusy = computed(() => batchRunning.value !== null);
const failureVisible = ref(false);
const batchFailures = ref<Api.Scan.BatchScanItem[]>([]);
const batchLabels: Record<Api.Scan.BatchScanAction, string> = {
  pause: '暂停',
  resume: '恢复',
  cancel: '停止',
  retry: '重试',
  delete: '删除'
};

async function runBatchAction(action: Api.Scan.BatchScanAction) {
  const ids = [...checkedRowKeys.value];
  if (!ids.length || batchBusy.value) return;
  batchRunning.value = action;
  const succeededIds: string[] = [];
  const failures: Api.Scan.BatchScanItem[] = [];
  for (let offset = 0; offset < ids.length; offset += 100) {
    const chunk = ids.slice(offset, offset + 100);
    const { data, error } = await fetchBatchScans({
      action,
      ids: chunk,
      mode: action === 'pause' ? 'drain' : undefined
    });
    if (error || !data) {
      const message = requestErrorMessage(error);
      failures.push(...chunk.map(id => ({ id, ok: false, error: message })));
      continue;
    }
    const returnedIds = new Set(data.items.map(item => item.id));
    for (const item of data.items) {
      if (item.ok) succeededIds.push(item.id);
      else failures.push(item);
    }
    for (const id of chunk) {
      if (!returnedIds.has(id)) failures.push({ id, ok: false, error: '未返回处理结果' });
    }
  }
  batchRunning.value = null;

  const succeeded = new Set(succeededIds);
  checkedRowKeys.value = checkedRowKeys.value.filter(id => !succeeded.has(id));
  for (const id of succeededIds) Reflect.deleteProperty(selectedScanMap, id);
  if (succeededIds.length) window.$message?.success(`${batchLabels[action]}成功 ${succeededIds.length} 项`);
  if (failures.length) {
    batchFailures.value = failures;
    failureVisible.value = true;
    window.$message?.error(`${batchLabels[action]}失败 ${failures.length} 项`);
  }
  await load();
}

const columns = [
  { type: 'selection' as const, width: 36, fixed: 'left' as const },
  {
    title: 'ID',
    key: 'seq',
    width: 50,
    render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono tabular-nums' }, `${row.seq}`)
  },
  {
    title: '任务',
    key: 'name',
    minWidth: 140,
    ellipsis: { tooltip: true },
    render: (row: Api.Scan.Scan) => {
      const title = row.name || strategyTitles.value[row.pipeline] || row.pipeline;
      return h('a', {
        class: 'block truncate font-medium text-primary',
        title,
        onClick: () => router.push(`/scan-detail/${row.seq}`)
      }, title);
    }
  },
  {
    title: '策略',
    key: 'strategy',
    width: 100,
    render: (row: Api.Scan.Scan) => {
      const meta = strategyMetaOf(row.pipeline);
      return h('div', { class: 'flex items-center gap-2' }, [
        h(SvgIcon, { icon: meta.icon, class: 'text-14px shrink-0', style: { color: meta.color } }),
        h('span', { class: 'truncate text-xs' }, strategyTitles.value[row.pipeline] || row.pipeline)
      ]);
    }
  },
  {
    title: '目标',
    key: 'targets',
    minWidth: 140,
    render: (row: Api.Scan.Scan) => {
      const targets = row.targets ?? [];
      if (!targets.length) return h('span', { class: 'opacity-40' }, '—');
      const label = targets.length > 1 ? `${targets[0]} +${targets.length - 1}` : targets[0];
      return h(
        NTooltip,
        { trigger: 'hover', style: { maxWidth: '520px' } },
        {
          trigger: () => h('span', { class: 'block max-w-220px truncate font-mono text-xs' }, label),
          default: () => h('div', { class: 'max-h-240px overflow-y-auto whitespace-pre-wrap break-all font-mono text-xs' }, targets.join('\n'))
        }
      );
    }
  },
  {
    title: '所属项目',
    key: 'project_id',
    width: 120,
    ellipsis: { tooltip: true },
    render: (row: Api.Scan.Scan) => projects.value.find(p => p.id === row.project_id)?.name ?? '—'
  },
  {
    title: '状态',
    key: 'status',
    width: 90,
    render: (row: Api.Scan.Scan) => {
      const m = scanStatusMeta(row.status);
      return h(StatusTag, { label: m.label, tone: m.color });
    }
  },
  {
    title: '进度',
    key: 'progress',
    width: 140,
    render: (row: Api.Scan.Scan) =>
      h('div', { class: 'flex items-center gap-2' }, [
        h(NProgress, {
          type: 'line',
          percentage: row.progress.total_jobs ? Math.round((row.progress.done / row.progress.total_jobs) * 100) : 0,
          height: 6,
          showIndicator: false,
          class: 'flex-1'
        }),
        h(
          'span',
          { class: 'xl-mono opacity-70 tabular-nums' },
          `${row.progress.done}/${row.progress.total_jobs}`
        )
      ])
  },
  { title: '发现', key: 'findings', width: 60, render: (row: Api.Scan.Scan) => row.progress.findings },
  {
    title: '耗时',
    key: 'duration',
    width: 82,
    render: (row: Api.Scan.Scan) => {
      const duration = formatDuration(row.started_at, row.finished_at).replaceAll(' ', '');
      return h('span', { class: 'block whitespace-nowrap font-mono text-xs tabular-nums', title: duration }, duration);
    }
  },
  { title: '创建', key: 'created_at', width: 78, render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 160,
    fixed: 'right' as const,
    render: (row: Api.Scan.Scan) => {
      const rowBtn = (label: string, onClick: () => void, danger = false) =>
        h(NButton, { size: 'tiny', quaternary: true, ...(danger ? { type: 'error' as const } : {}), onClick }, { default: () => label });
      const btns = [rowBtn('详情', () => router.push(`/scan-detail/${row.seq}`))];
      if (['running', 'pending'].includes(row.status)) btns.push(rowBtn('暂停', () => doAction(row, 'pause')));
      if (row.status === 'paused') btns.push(rowBtn('恢复', () => doAction(row, 'resume')));
      if (row.status === 'failed') btns.push(rowBtn('重试', () => doAction(row, 'retry')));
      if (['running', 'paused', 'pending'].includes(row.status)) btns.push(rowBtn('停止', () => doAction(row, 'cancel')));
      if (['completed', 'failed', 'cancelled'].includes(row.status)) {
        btns.push(rowBtn('重跑', () => restartScan(row)));
        btns.push(
          h(
            NPopconfirm,
            { onPositiveClick: () => removeScan(row) },
            {
              trigger: () =>
                h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, { default: () => '删除' }),
              default: () => h('span', {}, `删除扫描 #${row.seq} 的记录？`)
            }
          )
        );
      }
      return h('div', { class: 'xl-row-actions' }, btns);
    }
  }
];
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
    <PageHero
      title="任务管理"
      description="统一管理扫描任务，实时掌握任务状态与进度"
      icon="mdi:clipboard-text-clock-outline"
      :stats="heroStats"
      @stat-click="onStatClick"
    />

    <div class="xl-filter-bar xl-filter-bar--card">
      <NSelect
        v-model:value="filters.project_id"
        :options="projectOptions"
        size="small"
        placeholder="项目"
        class="xl-control-input"
      />
      <NSelect
        v-model:value="filters.status"
        :options="statusOptions"
        size="small"
        placeholder="状态"
        class="xl-control-select"
      />
      <NSelect
        v-model:value="clientStrategy"
        :options="strategyOptions"
        size="small"
        placeholder="扫描策略"
        class="xl-control-select"
      />
      <NInput
        v-model:value="clientPageKeyword"
        size="small"
        clearable
        placeholder="搜索任务名 / 目标 / Pipeline"
        class="xl-control-search"
      >
        <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
      </NInput>
      <NTag
        v-if="filters.batch_id"
        size="small"
        type="info"
        :bordered="false"
        closable
        @close="clearBatchFilter"
      >
        批次 {{ filters.batch_id }}
      </NTag>
      <div class="flex-1" />
      <div class="flex-y-center shrink-0 gap-6px whitespace-nowrap text-xs text-secondary">
        <NSwitch v-model:value="autoRefresh" size="small" />
        自动刷新
      </div>
      <NButton size="small" @click="resetFilters">
        <template #icon><SvgIcon icon="mdi:filter-off-outline" /></template>
        重置
      </NButton>
      <NButton size="small" type="primary" @click="router.push('/task-new')">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        新建任务
      </NButton>
    </div>

    <div
      v-if="checkedRowKeys.length"
      class="xl-selection-bar"
    >
      <span class="text-sm">跨页已选 {{ checkedRowKeys.length }} 项</span>
      <NButton size="small" :disabled="batchBusy" @click="runBatchAction('pause')">暂停</NButton>
      <NButton size="small" :disabled="batchBusy" @click="runBatchAction('resume')">恢复</NButton>
      <NButton size="small" :disabled="batchBusy" @click="runBatchAction('cancel')">停止</NButton>
      <NButton size="small" :disabled="batchBusy" @click="runBatchAction('retry')">重试</NButton>
      <NPopconfirm @positive-click="runBatchAction('delete')">
        <template #trigger>
          <NButton size="small" type="error" :disabled="batchBusy">删除</NButton>
        </template>
        删除选中的 {{ checkedRowKeys.length }} 项扫描记录？
      </NPopconfirm>
      <NButton size="small" :disabled="batchBusy" @click="checkedRowKeys = []">清空</NButton>
      <NTag v-if="batchRunning" size="small" type="info" :bordered="false">{{ batchLabels[batchRunning] }}中…</NTag>
    </div>

    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checkedRowKeys"
        :columns="columns"
        :data="clientPageFilteredScans"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
        :scroll-x="1196"
        :row-key="(row: Api.Scan.Scan) => row.id"
      >
        <template #empty>
          <EmptyState
            compact
            icon="mdi:clipboard-text-clock-outline"
            title="暂无任务"
            description="调整筛选条件，或新建一个资产发现任务。"
          >
            <NButton size="small" type="primary" @click="router.push('/task-new')">新建任务</NButton>
          </EmptyState>
        </template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <div class="flex-1" />
      <NPagination
        v-model:page="page"
        v-model:page-size="pageSize"
        :item-count="total"
        :page-sizes="pageSizes"
        show-size-picker
      >
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal
      v-model:show="failureVisible"
      preset="card"
      title="批量操作失败项"
      style="width: 680px; max-width: calc(100vw - 32px)"
    >
      <div class="max-h-300px overflow-y-auto flex-col gap-8px">
        <div v-for="item in batchFailures" :key="item.id" class="text-sm">
          <span class="font-mono text-xs opacity-60">#{{ selectedScanMap[item.id]?.seq ?? item.id }}</span>
          <span class="ml-8px">{{ item.error || '操作失败' }}</span>
        </div>
      </div>
    </NModal>
    </NCard>
  </div>
</template>
