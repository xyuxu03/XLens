<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue';
import { NTag, NProgress, NButton, NPopconfirm } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { fetchListScansPaged, fetchListProjects, fetchListStrategies, fetchCancelScan, fetchPauseScan, fetchResumeScan, fetchRetryScan, fetchDeleteScan } from '@/service/api';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';

const route = useRoute();
const router = useRouter();
const loading = ref(false);
const scans = ref<Api.Scan.Scan[]>([]);
const statusFilter = ref<Api.Scan.ScanStatus | ''>('');
/** project filter: preset from ?project_id= (project detail "扫描历史" entry) */
const projectFilter = ref<string>((route.query.project_id as string) || '');
const projects = ref<Api.Project.Project[]>([]);
const page = ref(1);
const total = ref(0);
const pageSizes = [50, 100, 200];
const pageSize = ref(50);

async function load() {
  loading.value = true;
  const params: Api.Scan.ListScansParams = { limit: pageSize.value, offset: (page.value - 1) * pageSize.value };
  if (statusFilter.value) params.status = statusFilter.value;
  if (projectFilter.value) params.project_id = projectFilter.value;
  const { data, error } = await fetchListScansPaged(params);
  if (!error && data) {
    scans.value = data.items || [];
    total.value = data.total || 0;
  }
  loading.value = false;
}

/** filters reset paging */
function reload() {
  page.value = 1;
  load();
}

/** strategy name → title (discovery runs carry the strategy name in pipeline) */
const strategyTitles = ref<Record<string, string>>({});

onMounted(async () => {
  load();
  const [projRes, stratRes] = await Promise.all([fetchListProjects(), fetchListStrategies()]);
  if (!projRes.error && projRes.data) projects.value = projRes.data;
  if (!stratRes.error && stratRes.data) {
    const map: Record<string, string> = {};
    for (const st of stratRes.data.strategies) map[st.name] = st.title;
    strategyTitles.value = map;
  }
});

const projectOptions = computed(() => [
  { label: '全部项目', value: '' },
  ...projects.value.map(p => ({ label: p.name, value: p.id }))
]);

const statusOptions = computed(() => [
  { label: '全部', value: '' },
  { label: '运行中', value: 'running' },
  { label: '已暂停', value: 'paused' },
  { label: '已完成', value: 'completed' },
  { label: '失败', value: 'failed' },
  { label: '已取消', value: 'cancelled' }
]);

type LifecycleAction = 'cancel' | 'pause' | 'resume' | 'retry';

async function doAction(scan: Api.Scan.Scan, action: LifecycleAction) {
  const fn = { cancel: fetchCancelScan, pause: fetchPauseScan, resume: fetchResumeScan, retry: fetchRetryScan }[action];
  const { error } = await fn(scan.id);
  if (!error) load();
}

async function removeScan(scan: Api.Scan.Scan) {
  const { error } = await fetchDeleteScan(scan.id);
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '删除失败'));
    return;
  }
  window.$message?.success('扫描记录已删除（资产保留）');
  load();
}

const columns = [
  { title: 'ID', key: 'seq', width: 70, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono font-medium tabular-nums' }, `${row.seq}`) },
  { title: '策略', key: 'pipeline', width: 140, render: (row: Api.Scan.Scan) => h('span', {}, strategyTitles.value[row.pipeline] || row.pipeline) },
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
        h('span', { class: 'font-mono text-xs opacity-70 tabular-nums' }, `${row.progress.done}/${row.progress.total_jobs}`)
      ])
  },
  { title: '发现', key: 'findings', width: 70, render: (row: Api.Scan.Scan) => row.progress.findings },
  { title: '耗时', key: 'duration', width: 100, render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at) },
  { title: '创建', key: 'created_at', width: 120, render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 190,
    fixed: 'right' as const,
    render: (row: Api.Scan.Scan) => {
      const btns = [];
      btns.push(h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push(`/tasks/detail/${row.seq}`) }, { default: () => '详情' }));
      if (row.status === 'running') {
        btns.push(h(NButton, { size: 'tiny', quaternary: true, type: 'warning', onClick: () => doAction(row, 'pause') }, { default: () => '暂停' }));
      }
      if (row.status === 'paused') {
        btns.push(h(NButton, { size: 'tiny', quaternary: true, type: 'info', onClick: () => doAction(row, 'resume') }, { default: () => '恢复' }));
      }
      if (row.status === 'failed') {
        btns.push(h(NButton, { size: 'tiny', quaternary: true, type: 'warning', onClick: () => doAction(row, 'retry') }, { default: () => '重试' }));
      }
      if (['running', 'paused', 'pending'].includes(row.status)) {
        btns.push(h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => doAction(row, 'cancel') }, { default: () => '取消' }));
      }
      if (['completed', 'failed', 'cancelled'].includes(row.status)) {
        btns.push(
          h(
            NPopconfirm,
            { onPositiveClick: () => removeScan(row) },
            {
              trigger: () => h(NButton, { size: 'tiny', type: 'error', quaternary: true }, { default: () => '删除' }),
              default: () => h('span', {}, `删除扫描 #${row.seq} 的记录？已发现的资产会保留在项目资产图中。`)
            }
          )
        );
      }
      return h('div', { class: 'flex gap-1' }, btns);
    }
  }
];
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        扫描任务
      </span>
      <NSelect v-model:value="projectFilter" :options="projectOptions" size="small" placeholder="项目筛选" style="width: 180px" class="shrink-0" @update:value="reload" />
      <NSelect v-model:value="statusFilter" :options="statusOptions" size="small" placeholder="状态筛选" style="width: 140px" class="shrink-0" @update:value="reload" />
      <div class="flex-1" />
      <NSpace :size="12" class="shrink-0" :wrap="false">
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton size="small" type="primary" @click="router.push('/tasks/new')">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建发现
        </NButton>
      </NSpace>
    </div>

    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="scans"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
        :scroll-x="1280"
      >
        <template #empty><NEmpty description="暂无扫描任务" /></template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker @update:page-size="page = 1; load()">
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>
  </div>
</template>

<style scoped></style>
