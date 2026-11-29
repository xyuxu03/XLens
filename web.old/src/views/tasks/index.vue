<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NTag, NProgress, NButton, NPopconfirm, NTooltip, NDropdown } from 'naive-ui';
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
import PageHero from '@/components/custom/layout/page-hero.vue';
import StatusTag from '@/components/custom/ui/status-tag.vue';
import { usePagedQuery } from '@/composables/usePagedQuery';
import { usePolling } from '@/composables/usePolling';
import { enumQuery, stringQuery, useRouteQueryState } from '@/composables/useRouteQueryState';
import { useCapabilities } from '@/composables/useCapabilities';

const router = useRouter();
const { canWrite } = useCapabilities();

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
  search: stringQuery(),
  strategy: stringQuery(),
  batch_id: stringQuery()
});

function clearBatchFilter() {
  filters.batch_id = '';
}

/** 各状态的全局任务数：状态 Tabs 使用，与当前分页和搜索条件无关。 */
const statusCounts = reactive({ all: 0, running: 0, pending: 0, completed: 0, failed: 0 });

async function loadStatusCounts() {
  const statuses = ['running', 'pending', 'completed', 'failed'] as const;
  const [allResult, ...results] = await Promise.all([
    fetchListScansPaged({ limit: 1, offset: 0, project_id: filters.project_id || undefined }),
    ...statuses.map(status =>
      fetchListScansPaged({ status, limit: 1, offset: 0, project_id: filters.project_id || undefined })
    )
  ]);
  if (!allResult.error && allResult.data) statusCounts.all = allResult.data.total;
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
    search: filters.search.trim() || undefined,
    strategy: filters.strategy || undefined,
    batch_id: filters.batch_id || undefined
  })),
  filterDebounce: 350,
  fetcher: async q => {
    const { data, error } = await fetchListScansPaged(q);
    return { data, error };
  }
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

watch(
  () => filters.project_id,
  () => void loadStatusCounts()
);

const statusTabs = computed(() => {
  const counts: Record<string, number | undefined> = {
    '': statusCounts.all,
    running: statusCounts.running,
    pending: statusCounts.pending,
    completed: statusCounts.completed,
    failed: statusCounts.failed
  };
  return statusOptions.map(item => ({ ...item, count: counts[item.value] }));
});

function onStatusChange(value: string | number) {
  filters.status = String(value) as (typeof SCAN_STATUSES)[number];
  void reload();
}

function resetFilters() {
  filters.project_id = '';
  filters.status = '';
  filters.batch_id = '';
  filters.search = '';
  filters.strategy = '';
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

function confirmRemoveScan(scan: Api.Scan.Scan) {
  window.$dialog?.warning({
    title: '删除扫描记录',
    content: `确认删除「${scan.name || `扫描 #${scan.seq}`}」？已发现的资产保留，扫描记录不可恢复。`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: () => removeScan(scan)
  });
}

function handleRowAction(scan: Api.Scan.Scan, action: string) {
  if (action === 'detail') {
    router.push(`/scan-detail/${scan.seq}`);
    return;
  }
  if (action === 'restart') {
    void restartScan(scan);
    return;
  }
  if (action === 'delete') {
    confirmRemoveScan(scan);
    return;
  }
  void doAction(scan, action as LifecycleAction);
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

const columns = computed(() => [
  ...(canWrite.value ? [{ type: 'selection' as const, width: 36, fixed: 'left' as const }] : []),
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
      return h(
        'a',
        {
          class: 'block truncate font-medium text-primary',
          title,
          onClick: () => router.push(`/scan-detail/${row.seq}`)
        },
        title
      );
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
          default: () =>
            h(
              'div',
              { class: 'max-h-240px overflow-y-auto whitespace-pre-wrap break-all font-mono text-xs' },
              targets.join('\n')
            )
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
        h('span', { class: 'xl-mono opacity-70 tabular-nums' }, `${row.progress.done}/${row.progress.total_jobs}`)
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
    width: 116,
    fixed: 'right' as const,
    render: (row: Api.Scan.Scan) => {
      const options: { label: string; key: string; type?: 'error' }[] = [{ label: '查看详情', key: 'detail' }];
      if (canWrite.value) {
        if (['running', 'pending'].includes(row.status)) options.push({ label: '暂停任务', key: 'pause' });
        if (row.status === 'paused') options.push({ label: '恢复任务', key: 'resume' });
        if (row.status === 'failed') options.push({ label: '重试任务', key: 'retry' });
        if (['running', 'paused', 'pending'].includes(row.status)) {
          options.push({ label: '停止任务', key: 'cancel', type: 'error' });
        }
        if (['completed', 'failed', 'cancelled'].includes(row.status)) {
          options.push({ label: '重新扫描', key: 'restart' });
          options.push({ label: '删除记录', key: 'delete', type: 'error' });
        }
      }
      return h('div', { class: 'xl-row-actions' }, [
        h(
          NButton,
          { size: 'small', text: true, type: 'primary', onClick: () => router.push(`/scan-detail/${row.seq}`) },
          { default: () => '详情' }
        ),
        h(
          NDropdown,
          { trigger: 'click', options, onSelect: (key: string) => handleRowAction(row, key) },
          {
            default: () =>
              h(
                NButton,
                { size: 'small', quaternary: true, circle: true, 'aria-label': '更多任务操作' },
                { icon: () => h(SvgIcon, { icon: 'mdi:dots-horizontal' }) }
              )
          }
        )
      ]);
    }
  }
]);
</script>

<template>
  <div class="tasks-page h-full">
    <PageHero title="任务管理" description="统一管理扫描任务与执行进度" icon="mdi:clipboard-text-clock-outline" />

    <NCard size="small" class="card-wrapper tasks-filter-card">
      <NFlex :wrap="true" align="center" :size="8">
        <NSelect
          v-model:value="filters.project_id"
          :options="projectOptions"
          placeholder="全部项目"
          class="tasks-control-select"
          :input-props="{ 'aria-label': '按项目筛选' }"
        />
        <NSelect
          v-model:value="filters.strategy"
          :options="strategyOptions"
          placeholder="全部策略"
          class="tasks-control-select"
          :input-props="{ 'aria-label': '按策略筛选' }"
        />
        <NInputGroup class="tasks-search">
          <NInput
            v-model:value="filters.search"
            clearable
            placeholder="搜索任务名 / 目标 / Pipeline"
            :input-props="{ 'aria-label': '搜索扫描任务' }"
            @keyup.enter="reload"
          >
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px text-tertiary" /></template>
          </NInput>
          <NButton @click="reload">搜索</NButton>
        </NInputGroup>
        <NTag v-if="filters.batch_id" size="small" type="info" :bordered="false" closable @close="clearBatchFilter">
          批次 {{ filters.batch_id }}
        </NTag>
        <div class="flex-1" />
        <div class="flex-y-center shrink-0 gap-6px whitespace-nowrap text-xs text-secondary">
          <NSwitch v-model:value="autoRefresh" size="small" />
          自动刷新
        </div>
        <NButton quaternary @click="resetFilters">
          <template #icon><SvgIcon icon="mdi:filter-off-outline" /></template>
          重置
        </NButton>
        <NButton v-if="canWrite" type="primary" @click="router.push('/task-new')">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建任务
        </NButton>
      </NFlex>
    </NCard>

    <NCard
      size="small"
      class="card-wrapper tasks-list-card"
      :class="{ 'is-empty': !loading && !scans.length }"
      content-class="tasks-list-card__content"
    >
      <NTabs :value="filters.status" type="line" size="small" class="tasks-tabs" @update:value="onStatusChange">
        <NTab v-for="item in statusTabs" :key="item.value" :name="item.value">
          {{ item.label }}
          <span v-if="item.count !== undefined" class="ml-4px text-xs text-tertiary">{{ item.count }}</span>
        </NTab>
      </NTabs>

      <NAlert v-if="canWrite && checkedRowKeys.length" type="info" size="small" class="tasks-selection">
        <NFlex align="center" justify="space-between" :wrap="true" :size="8" class="w-full">
          <span>跨页已选 {{ checkedRowKeys.length }} 项</span>
          <NFlex :size="8">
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
            <NTag v-if="batchRunning" size="small" type="info" :bordered="false">
              {{ batchLabels[batchRunning] }}中…
            </NTag>
          </NFlex>
        </NFlex>
      </NAlert>

      <div class="tasks-data-region" role="region" aria-label="扫描任务列表" tabindex="0">
        <NDataTable
          v-model:checked-row-keys="checkedRowKeys"
          :columns="columns"
          :data="scans"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
          flex-height
          class="h-full"
          :scroll-x="1092"
          :row-key="(row: Api.Scan.Scan) => row.id"
        >
          <template #empty>
            <NEmpty size="small" description="暂无任务，可调整筛选条件或新建资产发现任务">
              <template v-if="canWrite" #extra>
                <NButton size="small" type="primary" @click="router.push('/task-new')">新建任务</NButton>
              </template>
            </NEmpty>
          </template>
        </NDataTable>
      </div>

      <template #footer>
        <NFlex justify="end" class="tasks-pagination">
          <NPagination
            v-model:page="page"
            v-model:page-size="pageSize"
            :item-count="total"
            :page-sizes="pageSizes"
            show-size-picker
          >
            <template #prefix>共 {{ total }} 条</template>
          </NPagination>
        </NFlex>
      </template>
    </NCard>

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
  </div>
</template>

<style scoped>
.tasks-page {
  display: flex;
  min-height: 0;
  flex-direction: column;
  gap: 16px;
}

.tasks-filter-card {
  flex-shrink: 0;
  container: tasks-filter / inline-size;
}

.tasks-control-select {
  width: 150px;
  flex-shrink: 0;
}

.tasks-search {
  min-width: 260px;
  max-width: 520px;
  flex: 1 1 300px;
}

.tasks-list-card {
  min-height: 0;
  flex: 1;
}

.tasks-list-card.is-empty {
  flex: 0 0 auto;
}

:deep(.tasks-list-card__content) {
  display: flex;
  height: 100%;
  min-height: 0;
  flex-direction: column;
  padding: 0;
}

.tasks-tabs {
  flex-shrink: 0;
  padding: 0 16px;
  border-bottom: 1px solid var(--xl-border);
}

.tasks-selection {
  flex-shrink: 0;
  margin: 12px 16px 0;
}

.tasks-data-region {
  min-height: 0;
  flex: 1;
  overflow: hidden;
}

.tasks-list-card.is-empty .tasks-data-region {
  min-height: 260px;
  flex: 0 0 auto;
}

.tasks-pagination {
  overflow-x: auto;
}

@container tasks-filter (width < 680px) {
  .tasks-control-select,
  .tasks-search {
    width: 100%;
    max-width: none;
    flex-basis: 100%;
  }
}
</style>
