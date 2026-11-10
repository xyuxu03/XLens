<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NTag, NProgress, NButton, NPopconfirm } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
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
import { usePagedQuery } from '@/composables/usePagedQuery';
import { usePolling } from '@/composables/usePolling';
import { fetchDashboardOverview } from '@/service/api/dashboard';

const route = useRoute();
const router = useRouter();

const projects = ref<Api.Project.Project[]>([]);
const strategyTitles = ref<Record<string, string>>({});

const filters = reactive<{ project_id: string; status: string; batch_id: string }>({
  project_id: (route.query.project_id as string) || '',
  status: (route.query.status as string) || '',
  batch_id: (route.query.batch_id as string) || ''
});

watch(
  () => route.query.batch_id,
  value => {
    filters.batch_id = typeof value === 'string' ? value : '';
  }
);

function clearBatchFilter() {
  filters.batch_id = '';
  const query = { ...route.query };
  delete query.batch_id;
  router.replace({ path: route.path, query });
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
const clientPageFilteredScans = computed(() => {
  const keyword = clientPageKeyword.value.trim().toLowerCase();
  if (!keyword) return scans.value;
  return scans.value.filter(scan => {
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

const autoRefresh = ref(true);
const polling = usePolling(
  async () => {
    await Promise.all([load(), loadStatusCounts()]);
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
  { label: '全部资产组', value: '' },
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

const globalStatusCounts = ref<Record<string, number>>({});
const allTasksTotal = computed(() => Object.values(globalStatusCounts.value).reduce((sum, value) => sum + value, 0));
async function loadStatusCounts() {
  const { data, error } = await fetchDashboardOverview({ project_id: filters.project_id || undefined, days: 7 });
  if (!error && data) globalStatusCounts.value = data.scan_status_counts;
}
watch(() => filters.project_id, () => void loadStatusCounts(), { immediate: true });

/** ARL-style status metric cards: click to filter */
const statusCards = computed(() => [
  { key: '', label: '全部任务', value: allTasksTotal.value, icon: 'mdi:clipboard-list-outline', color: '#0ea5e9' },
  {
    key: 'running',
    label: '进行中',
    value: ['pending', 'running', 'pausing'].reduce((sum, status) => sum + (globalStatusCounts.value[status] ?? 0), 0),
    icon: 'mdi:play-circle-outline',
    color: '#2080f0'
  },
  {
    key: 'completed',
    label: '已完成',
    value: globalStatusCounts.value.completed ?? 0,
    icon: 'mdi:check-circle-outline',
    color: '#16a34a'
  },
  {
    key: 'failed',
    label: '异常 / 停止',
    value: (globalStatusCounts.value.failed ?? 0) + (globalStatusCounts.value.cancelled ?? 0),
    icon: 'mdi:alert-circle-outline',
    color: '#dc2626'
  }
]);

onMounted(async () => {
  const [projRes, stratRes] = await Promise.all([fetchListProjects(), fetchListStrategies()]);
  if (!projRes.error && projRes.data) projects.value = projRes.data;
  if (!stratRes.error && stratRes.data) {
    const map: Record<string, string> = {};
    for (const st of stratRes.data.strategies) map[st.name] = st.title;
    strategyTitles.value = map;
  }
});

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
  await Promise.all([load(), loadStatusCounts()]);
}

const columns = [
  { type: 'selection' as const, width: 40, fixed: 'left' as const },
  {
    title: 'ID',
    key: 'seq',
    width: 60,
    render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono tabular-nums' }, `${row.seq}`)
  },
  {
    title: '任务',
    key: 'pipeline',
    minWidth: 180,
    render: (row: Api.Scan.Scan) => {
      const title = row.name || strategyTitles.value[row.pipeline] || row.pipeline;
      return h('div', { class: 'flex-col' }, [
        h('a', { class: 'font-medium text-primary', onClick: () => router.push(`/scan-detail/${row.seq}`) }, title),
        row.name ? h('span', { class: 'font-mono text-xs opacity-50' }, row.pipeline) : null,
        row.targets?.length ? h('span', { class: 'text-xs opacity-50 truncate' }, row.targets.join(' ')) : null
      ]);
    }
  },
  {
    title: '所属资产组',
    key: 'project_id',
    width: 150,
    render: (row: Api.Scan.Scan) => projects.value.find(p => p.id === row.project_id)?.name ?? '—'
  },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (row: Api.Scan.Scan) => {
      const m = scanStatusMeta(row.status);
      return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label });
    }
  },
  {
    title: '进度',
    key: 'progress',
    width: 170,
    render: (row: Api.Scan.Scan) =>
      h('div', { class: 'flex items-center gap-2' }, [
        h(NProgress, {
          type: 'line',
          percentage: row.progress.total_jobs ? Math.round((row.progress.done / row.progress.total_jobs) * 100) : 0,
          height: 4,
          showIndicator: false,
          class: 'flex-1'
        }),
        h(
          'span',
          { class: 'font-mono text-xs opacity-70 tabular-nums' },
          `${row.progress.done}/${row.progress.total_jobs}`
        )
      ])
  },
  { title: '发现', key: 'findings', width: 70, render: (row: Api.Scan.Scan) => row.progress.findings },
  {
    title: '耗时',
    key: 'duration',
    width: 100,
    render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at)
  },
  { title: '创建', key: 'created_at', width: 110, render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 210,
    fixed: 'right' as const,
    render: (row: Api.Scan.Scan) => {
      const btns = [
        h(
          NButton,
          { size: 'tiny', onClick: () => router.push(`/scan-detail/${row.seq}`) },
          { default: () => '详情' }
        )
      ];
      if (['running', 'pending'].includes(row.status)) {
        btns.push(
          h(
            NButton,
            { size: 'tiny', onClick: () => doAction(row, 'pause') },
            { default: () => '暂停' }
          )
        );
      }
      if (row.status === 'paused') {
        btns.push(
          h(
            NButton,
            { size: 'tiny', onClick: () => doAction(row, 'resume') },
            { default: () => '恢复' }
          )
        );
      }
      if (row.status === 'failed') {
        btns.push(
          h(
            NButton,
            { size: 'tiny', onClick: () => doAction(row, 'retry') },
            { default: () => '重试' }
          )
        );
      }
      if (['running', 'paused', 'pending'].includes(row.status)) {
        btns.push(
          h(
            NButton,
            { size: 'tiny', onClick: () => doAction(row, 'cancel') },
            { default: () => '停止' }
          )
        );
      }
      if (['completed', 'failed', 'cancelled'].includes(row.status)) {
        btns.push(
          h(NButton, { size: 'small', onClick: () => restartScan(row) }, { default: () => '重跑' })
        );
        btns.push(
          h(
            NPopconfirm,
            { onPositiveClick: () => removeScan(row) },
            {
              trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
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
    <div class="xl-page-header">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:radar" class="text-20px" />
        任务管理
      </span>
      <div class="xl-page-actions">
        <div class="flex-y-center gap-6px text-xs opacity-70">
          <NSwitch v-model:value="autoRefresh" size="small" />
          自动刷新
        </div>
        <NButton size="small" @click="reload">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton size="small" type="primary" @click="router.push('/task-new')">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建任务
        </NButton>
      </div>
    </div>

    <div class="grid grid-cols-2 gap-12px shrink-0 md:grid-cols-4">
      <div
        v-for="card in statusCards"
        :key="card.key"
        class="xl-stat-card"
        :class="{ 'is-active': filters.status === card.key }"
        @click="filters.status = card.key"
      >
        <SvgIcon :icon="card.icon" class="text-26px shrink-0" :style="{ color: card.color }" />
        <div class="flex-col">
          <div class="text-20px font-600 tabular-nums leading-tight">{{ card.value }}</div>
          <div class="text-xs opacity-60">{{ card.label }}</div>
        </div>
      </div>
    </div>

    <div class="xl-filter-panel">
      <NSelect
        v-model:value="filters.project_id"
        :options="projectOptions"
        size="small"
        placeholder="资产组"
        style="width: 180px"
      />
      <NSelect
        v-model:value="filters.status"
        :options="statusOptions"
        size="small"
        placeholder="状态"
        style="width: 150px"
      />
      <NInput
        v-model:value="clientPageKeyword"
        size="small"
        clearable
        placeholder="当前页：任务名 / 目标 / Pipeline"
        style="width: 280px"
      />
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
          <NButton size="small" :disabled="batchBusy">删除</NButton>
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
        :scroll-x="1400"
        :row-key="(row: Api.Scan.Scan) => row.id"
      >
        <template #empty><NEmpty description="暂无任务" /></template>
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
      size="small"
      style="width: 560px; max-width: calc(100vw - 32px)"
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
