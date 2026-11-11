<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NPopconfirm, NSpace, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import {
  fetchBatchExportICPTasks,
  fetchBatchICPTasks,
  fetchCreateICPTask,
  fetchDeleteICPTask,
  fetchExportICPTask,
  fetchGetICPTask,
  fetchListICPTasks,
  fetchRetryICPTask,
  fetchStopICPTask
} from '@/service/api';
import { formatDuration, formatFromNow } from '@/utils/format';
import { usePagedQuery } from '@/composables/usePagedQuery';
import { usePolling } from '@/composables/usePolling';

const statusMeta: Record<Api.Enrich.TaskStatus, { label: string; type: 'default' | 'info' | 'success' | 'warning' | 'error' }> = {
  pending: { label: '排队中', type: 'warning' },
  running: { label: '查询中', type: 'info' },
  completed: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'error' },
  stopped: { label: '已停止', type: 'default' }
};

const filters = reactive({ status: '', q: '' });
const stats = ref<Record<string, number>>({});

const { items, total, page, pageSize, pageSizes, loading, load, reload } = usePagedQuery<Api.Enrich.Task, { status?: string; q?: string }>({
  filters: computed(() => ({ status: filters.status || undefined, q: filters.q || undefined })),
  fetcher: async q => {
    const { data, error } = await fetchListICPTasks(q);
    if (data?.stats) stats.value = data.stats;
    return error ? { error } : { data };
  }
});

const autoRefresh = ref(true);
const polling = usePolling(() => load(), { interval: 5000, immediate: false });
watch(
  [autoRefresh, items],
  () => {
    const active = items.value.some(t => t.status === 'pending' || t.status === 'running');
    if (autoRefresh.value && active) polling.start();
    else polling.stop();
  },
  { immediate: true }
);

function queryTypeLabel(t: string) {
  return ({ web: '网站', app: 'APP', mapp: '小程序', kapp: '快应用' } as Record<string, string>)[t] ?? t;
}

const statusCards = computed(() => [
  { key: '', label: '全部任务', value: total.value, icon: 'mdi:clipboard-list-outline', color: '#0ea5e9' },
  { key: 'running', label: '查询中', value: stats.value.running ?? 0, icon: 'mdi:progress-clock', color: '#2080f0' },
  { key: 'completed', label: '已完成', value: stats.value.completed ?? 0, icon: 'mdi:check-circle-outline', color: '#16a34a' },
  { key: 'failed', label: '异常 / 停止', value: (stats.value.failed ?? 0) + (stats.value.stopped ?? 0), icon: 'mdi:alert-circle-outline', color: '#dc2626' }
]);

function requestErrorMessage(error: unknown) {
  return String(
    (error as { msg?: string; message?: string })?.msg || (error as { message?: string })?.message || '请求失败'
  );
}

async function refresh() {
  await load();
}

// ---------------------------------------------------------------------------
// create
// ---------------------------------------------------------------------------
const createVisible = ref(false);
const creating = ref(false);
const queryTypeOptions = [
  { label: '网站', value: 'web' },
  { label: 'APP', value: 'app' },
  { label: '小程序', value: 'mapp' },
  { label: '快应用', value: 'kapp' }
];
const form = reactive({ query: '', name: '', query_type: 'web' as Api.Enrich.ICPQueryType, max_pages: 10 });

function openCreate() {
  form.query = '';
  form.name = '';
  form.query_type = 'web';
  form.max_pages = 10;
  createVisible.value = true;
}

async function submitCreate() {
  const query = form.query.trim();
  if (!query) {
    window.$message?.warning('请输入域名或企业名称');
    return;
  }
  creating.value = true;
  const { data, error } = await fetchCreateICPTask({
    query,
    name: form.name.trim() || undefined,
    query_type: form.query_type,
    max_pages: form.max_pages || 10
  });
  creating.value = false;
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  createVisible.value = false;
  window.$message?.success('查询任务已创建');
  if (data) void openDetail(data);
  await reload();
}

// ---------------------------------------------------------------------------
// actions
// ---------------------------------------------------------------------------
async function stopTask(task: Api.Enrich.Task) {
  const { error } = await fetchStopICPTask(task.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  window.$message?.success('已请求停止');
  await load();
}

async function retryTask(task: Api.Enrich.Task) {
  const { error } = await fetchRetryICPTask(task.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  window.$message?.success('已重新排队');
  await load();
}

async function removeTask(task: Api.Enrich.Task) {
  const { error } = await fetchDeleteICPTask(task.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  window.$message?.success('任务已删除');
  await load();
}

async function exportTask(task: Api.Enrich.Task, format: 'csv' | 'json') {
  const { data, error } = await fetchExportICPTask(task.id, format);
  if (error || !data) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  const url = URL.createObjectURL(data);
  const link = document.createElement('a');
  link.href = url;
  link.download = `icp-${task.seq}.${format}`;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

// ---------------------------------------------------------------------------
// detail
// ---------------------------------------------------------------------------
const detailVisible = ref(false);
const detailLoading = ref(false);
const detail = ref<Api.Enrich.Task | null>(null);

async function openDetail(task: Api.Enrich.Task) {
  detailVisible.value = true;
  detailLoading.value = true;
  const { data, error } = await fetchGetICPTask(task.id);
  detailLoading.value = false;
  if (!error && data) detail.value = data;
}

const detailRecords = computed(() => detail.value?.records ?? []);

const detailColumns: DataTableColumns<Api.Enrich.ICPRecord> = [
  { title: '类型', key: 'type', width: 80, render: () => detail.value ? queryTypeLabel(detail.value.query_type) : '—' },
  { title: '域名 / 名称', key: 'domain', minWidth: 190, render: row => h('span', { class: 'font-mono text-xs' }, row.domain || row.service_name || row.app_name || '—') },
  { title: '包名 / 版本', key: 'package_name', minWidth: 180, render: row => h('span', { class: 'font-mono text-xs' }, [row.package_name, row.version].filter(Boolean).join(' / ') || '—') },
  { title: '备案主体', key: 'unit_name', minWidth: 220, render: row => row.unit_name || '—' },
  { title: '主体性质', key: 'nature_name', width: 100, render: row => row.nature_name || '—' },
  { title: '服务备案号', key: 'service_licence', width: 190, render: row => h('span', { class: 'font-mono text-xs' }, row.service_licence || '—') },
  { title: '主备案号', key: 'main_licence', width: 170, render: row => h('span', { class: 'font-mono text-xs' }, row.main_licence || '—') },
  { title: '审核时间', key: 'update_record_time', width: 150, render: row => row.update_record_time || '—' }
];

// ---------------------------------------------------------------------------
// batch
// ---------------------------------------------------------------------------
const checkedRowKeys = ref<string[]>([]);
const batchBusy = ref(false);

async function runBatch(action: 'stop' | 'retry' | 'delete') {
  if (!checkedRowKeys.value.length || batchBusy.value) return;
  batchBusy.value = true;
  const { data, error } = await fetchBatchICPTasks(action, checkedRowKeys.value);
  batchBusy.value = false;
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  const labels = { stop: '停止', retry: '重试', delete: '删除' };
  window.$message?.[data?.failed ? 'warning' : 'success'](
    `${labels[action]}成功 ${data?.succeeded ?? 0} 项${data?.failed ? `，失败 ${data.failed} 项` : ''}`
  );
  checkedRowKeys.value = [];
  await load();
}

async function exportBatch() {
  if (!checkedRowKeys.value.length) return;
  const { data, error } = await fetchBatchExportICPTasks(checkedRowKeys.value);
  if (error || !data) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  const url = URL.createObjectURL(data);
  const link = document.createElement('a');
  link.href = url;
  link.download = 'icp-tasks.csv';
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

// ---------------------------------------------------------------------------
// table
// ---------------------------------------------------------------------------
const columns: DataTableColumns<Api.Enrich.Task> = [
  { type: 'selection', width: 40 },
  { title: 'ID', key: 'seq', width: 60, render: row => h('span', { class: 'font-mono tabular-nums' }, `${row.seq}`) },
  { title: '类型', key: 'query_type', width: 80, render: row => queryTypeLabel(row.query_type) },
  {
    title: '查询内容',
    key: 'query',
    minWidth: 220,
    render: row =>
      h('div', { class: 'flex-col' }, [
        h('a', { class: 'font-medium text-primary', onClick: () => openDetail(row) }, row.query || '—'),
        row.name ? h('span', { class: 'text-xs opacity-50' }, row.name) : null
      ])
  },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: row => {
      const meta = statusMeta[row.status] ?? statusMeta.pending;
      return h(NTag, { size: 'small', type: meta.type, bordered: false }, { default: () => meta.label });
    }
  },
  {
    title: '备案记录',
    key: 'record_count',
    width: 110,
    render: row => h('span', { class: 'tabular-nums' }, `${row.record_count}${row.total > row.record_count ? ` / ${row.total}` : ''}`)
  },
  { title: '页数', key: 'pages', width: 70, render: row => row.pages || '—' },
  {
    title: '耗时',
    key: 'duration',
    width: 100,
    render: row => formatDuration(row.started_at, row.finished_at)
  },
  { title: '创建', key: 'created_at', width: 120, render: row => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 230,
    fixed: 'right',
    render: row => {
      const btns = [
        h(NButton, { size: 'tiny', onClick: () => openDetail(row) }, { default: () => '详情' }),
        h(NButton, { size: 'tiny', onClick: () => exportTask(row, 'csv') }, { default: () => '导出' })
      ];
      if (row.status === 'pending' || row.status === 'running') {
        btns.push(h(NButton, { size: 'tiny', onClick: () => stopTask(row) }, { default: () => '停止' }));
      } else {
        btns.push(h(NButton, { size: 'tiny', onClick: () => retryTask(row) }, { default: () => '重试' }));
      }
      btns.push(
        h(
          NPopconfirm,
          { onPositiveClick: () => removeTask(row) },
          {
            trigger: () => h(NButton, { size: 'tiny' }, { default: () => '删除' }),
            default: () => `删除查询「${row.query}」？`
          }
        )
      );
      return h('div', { class: 'xl-row-actions' }, btns);
    }
  }
];

onMounted(() => void refresh());
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
      <div class="xl-page-header">
        <span class="xl-page-title">
          <SvgIcon icon="mdi:file-certificate-outline" class="text-20px" />
          ICP 备案
        </span>
        <div class="xl-page-actions">
          <div class="flex-y-center gap-6px text-xs opacity-70">
            <NSwitch v-model:value="autoRefresh" size="small" />
            自动刷新
          </div>
          <NButton size="small" @click="refresh">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
            刷新
          </NButton>
          <NButton size="small" type="primary" @click="openCreate">
            <template #icon><SvgIcon icon="mdi:plus" /></template>
            新建查询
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

      <div v-if="checkedRowKeys.length" class="xl-selection-bar">
        <span class="text-sm">已选 {{ checkedRowKeys.length }} 项</span>
        <NButton size="small" :disabled="batchBusy" @click="runBatch('stop')">停止</NButton>
        <NButton size="small" :disabled="batchBusy" @click="runBatch('retry')">重试</NButton>
        <NButton size="small" :disabled="batchBusy" @click="exportBatch">导出</NButton>
        <NPopconfirm @positive-click="runBatch('delete')">
          <template #trigger>
            <NButton size="small" :disabled="batchBusy">删除</NButton>
          </template>
          删除选中的 {{ checkedRowKeys.length }} 项查询？
        </NPopconfirm>
        <NButton size="small" :disabled="batchBusy" @click="checkedRowKeys = []">清空</NButton>
        <NTag v-if="batchBusy" size="small" type="info" :bordered="false">处理中…</NTag>
      </div>

      <div class="xl-filter-panel">
        <NInput v-model:value="filters.q" size="small" clearable placeholder="域名 / 企业名称" style="width: 260px" />
        <NSelect
          v-model:value="filters.status"
          size="small"
          clearable
          placeholder="状态"
          :options="Object.entries(statusMeta).map(([value, meta]) => ({ label: meta.label, value }))"
          style="width: 130px"
        />
      </div>

      <div class="xl-data-region">
        <NDataTable
          v-model:checked-row-keys="checkedRowKeys"
          :columns="columns"
          :data="items"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
          flex-height
          class="h-full"
          :scroll-x="1180"
          :row-key="(row: Api.Enrich.Task) => row.id"
        >
          <template #empty><NEmpty description="暂无查询任务" /></template>
        </NDataTable>
      </div>

      <div class="xl-pagination">
        <div class="flex-1" />
        <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
          <template #prefix>共 {{ total }} 条</template>
        </NPagination>
      </div>

      <NModal v-model:show="createVisible" preset="card" title="新建 ICP 查询" style="width: 480px; max-width: calc(100vw - 32px)" :bordered="false">
        <NForm label-placement="top" :show-feedback="false" size="small">
          <NFormItem label="查询类型">
            <NSelect v-model:value="form.query_type" :options="queryTypeOptions" />
          </NFormItem>
          <NFormItem label="查询内容">
            <NInput v-model:value="form.query" class="font-mono" placeholder="example.com 或 企业名称" @keyup.enter="submitCreate" />
          </NFormItem>
          <NFormItem label="名称">
            <NInput v-model:value="form.name" placeholder="可选" />
          </NFormItem>
          <NFormItem label="最多页数">
            <NInputNumber v-model:value="form.max_pages" :min="1" :max="30" class="w-full" />
          </NFormItem>
        </NForm>
        <template #footer>
          <div class="flex justify-end gap-8px">
            <NButton @click="createVisible = false">取消</NButton>
            <NButton type="primary" :loading="creating" @click="submitCreate">开始查询</NButton>
          </div>
        </template>
      </NModal>

      <NDrawer v-model:show="detailVisible" width="980" placement="right">
        <NDrawerContent :title="detail ? `#${detail.seq} · ${detail.query}` : 'ICP 查询详情'" closable>
          <div v-if="detail" class="flex-col gap-12px">
            <div class="flex-y-center gap-8px flex-wrap">
              <NTag :type="statusMeta[detail.status]?.type ?? 'default'" size="small" :bordered="false">
                {{ statusMeta[detail.status]?.label ?? detail.status }}
              </NTag>
              <span class="text-sm opacity-70">{{ detail.record_count }} 条记录 · {{ detail.pages || 0 }} 页</span>
              <span v-if="detail.error" class="text-sm text-red-500">{{ detail.error }}</span>
              <div class="flex-1" />
              <NButton size="small" @click="exportTask(detail, 'csv')">导出 CSV</NButton>
              <NButton size="small" @click="exportTask(detail, 'json')">导出 JSON</NButton>
            </div>
            <NDataTable
              :columns="detailColumns"
              :data="detailRecords"
              :loading="detailLoading"
              :bordered="false"
              size="small"
              :single-line="false"
              :max-height="620"
              :scroll-x="1050"
            />
          </div>
        </NDrawerContent>
      </NDrawer>
    </NCard>
  </div>
</template>

<style scoped></style>
