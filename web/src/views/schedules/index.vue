<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NPopconfirm, NSpace, NSwitch, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchCreateSchedule,
  fetchDeleteSchedule,
  fetchListAssetsPaged,
  fetchListCustomPolicies,
  fetchListCustomPipelines,
  fetchListPolicies,
  fetchListProjects,
  fetchListSchedules,
  fetchListStrategies,
  fetchRunScheduleNow,
  fetchScheduleChanges,
  fetchSetScheduleEnabled,
  fetchUpdateSchedule
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { useTablePage } from '@/composables/useTablePage';

const router = useRouter();
const route = useRoute();
const activeTab = ref(route.query.tab === 'monitor' ? 'monitor' : 'planning');
const loading = ref(false);
const rows = ref<Api.Schedule.Schedule[]>([]);
const projects = ref<Api.Project.Project[]>([]);
const presets = ref<string[]>([]);
const strategies = ref<Api.Meta.StrategyInfo[]>([]);
const customPipelines = ref<Api.Pipeline.Detail[]>([]);

async function load() {
  loading.value = true;
  const [sRes, pRes, polRes, stRes, cpRes] = await Promise.all([
    fetchListSchedules(),
    fetchListProjects(),
    fetchListPolicies(),
    fetchListStrategies(),
    fetchListCustomPipelines()
  ]);
  if (!sRes.error && sRes.data) rows.value = sRes.data;
  if (!pRes.error && pRes.data) projects.value = pRes.data;
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!stRes.error && stRes.data) strategies.value = stRes.data.strategies;
  if (!cpRes.error && cpRes.data) customPipelines.value = cpRes.data;
  loading.value = false;
}
onMounted(load);

const filters = reactive({ project: (route.query.project_id as string) || '', keyword: '', target: '', status: '', kind: '' });
const projectOptions = computed(() => [{ label: '全部资产组', value: '' }, ...projects.value.map(p => ({ label: p.name, value: p.id }))]);
const projectName = computed(() => new Map(projects.value.map(p => [p.id, p.name])));
const filteredRows = computed(() => rows.value.filter(row => {
  if (activeTab.value === 'monitor' ? row.kind !== 'monitor' : row.kind === 'monitor') return false;
  if (filters.project && row.project_id !== filters.project) return false;
  if (filters.keyword && !`${row.name} ${row.strategy || ''} ${row.pipeline || ''}`.toLowerCase().includes(filters.keyword.toLowerCase())) return false;
  if (filters.target && !row.targets.some(t => t.includes(filters.target))) return false;
  if (filters.status && String(row.enabled) !== filters.status) return false;
  if (activeTab.value === 'planning' && filters.kind && row.kind !== filters.kind) return false;
  return true;
}));
const { page, pageSize, paged, total, pageSizes } = useTablePage(() => filteredRows.value);
watch(activeTab, () => {
  checkedRowKeys.value = [];
  filters.kind = '';
});

// ----- edit modal ---------------------------------------------------------
const modal = ref(false);
const saving = ref(false);
const editing = ref<Api.Schedule.Schedule | null>(null);
const customPolicies = ref<Api.Policy.CustomPolicy[]>([]);
const form = reactive({
  name: '',
  project_id: '',
  source: 'strategy' as 'strategy' | 'pipeline',
  strategy: 'subdomain',
  pipeline: '',
  preset: 'normal',
  targets: '',
  kind: 'cron' as Api.Schedule.Schedule['kind'],
  cron: '0 3 * * *',
  run_at: null as number | null,
  enabled: true
});
const presetOptions = computed(() => [
  ...presets.value.map(value => ({ label: value, value })),
  ...customPolicies.value.map(policy => ({ label: `自定义 · ${policy.name}`, value: `custom:${policy.id}` }))
]);
watch(() => form.project_id, async projectId => {
  customPolicies.value = [];
  if (!projectId) return;
  const { data, error } = await fetchListCustomPolicies({ project_id: projectId });
  if (!error && data) customPolicies.value = data;
});

function openCreate() {
  editing.value = null;
  Object.assign(form, {
    name: '', project_id: projects.value[0]?.id || '', source: 'strategy',
    strategy: strategies.value[0]?.name || 'subdomain', pipeline: '', preset: 'normal', targets: '',
    kind: activeTab.value === 'monitor' ? 'monitor' : 'cron', cron: '0 3 * * *', run_at: null, enabled: true
  });
  modal.value = true;
}

function openEdit(row: Api.Schedule.Schedule) {
  editing.value = row;
  Object.assign(form, {
    name: row.name,
    project_id: row.project_id,
    source: row.strategy ? 'strategy' : 'pipeline',
    strategy: row.strategy || 'subdomain',
    pipeline: row.pipeline || '',
    preset: row.preset,
    targets: row.targets.join('\n'),
    kind: row.kind,
    cron: row.cron || '0 3 * * *',
    run_at: row.run_at ? new Date(row.run_at).getTime() : null,
    enabled: row.enabled
  });
  modal.value = true;
}

const pipelineOptions = computed(() => customPipelines.value.map(p => ({
  label: p.pipeline.title || p.pipeline.name,
  value: p.pipeline.name
})));

function dateDisabled(timestamp: number) {
  return timestamp < Date.now() - 86400000;
}

async function save() {
  const targets = form.targets.split('\n').map(t => t.trim()).filter(Boolean);
  if (!targets.length || !form.project_id || (form.kind !== 'once' && !form.cron.trim()) || (form.kind === 'once' && !form.run_at)) {
    window.$message?.error('请完整填写任务配置');
    return;
  }
  saving.value = true;
  const payload: Api.Schedule.Request = {
    name: form.name,
    project_id: form.project_id,
    preset: form.preset as Api.Policy.PolicyPreset,
    targets,
    kind: form.kind,
    cron: form.kind === 'once' ? undefined : form.cron.trim(),
    run_at: form.kind === 'once' && form.run_at ? new Date(form.run_at).toISOString() : undefined,
    enabled: form.enabled
  };
  if (form.source === 'strategy') payload.strategy = form.strategy;
  else payload.pipeline = form.pipeline;
  const { error } = editing.value
    ? await fetchUpdateSchedule(editing.value.id, payload)
    : await fetchCreateSchedule(payload);
  saving.value = false;
  if (error) return;
  window.$message?.success('已保存');
  modal.value = false;
  await load();
}

async function toggle(row: Api.Schedule.Schedule, enabled: boolean) {
  const { error } = await fetchSetScheduleEnabled(row.id, enabled);
  if (!error) await load();
}
async function runNow(row: Api.Schedule.Schedule) {
  const { data, error } = await fetchRunScheduleNow(row.id);
  if (error) return;
  window.$message?.success('已触发扫描');
  if (data?.last_scan_id) router.push(`/scan-detail/${data.last_scan_id}`);
  await load();
}

const checkedRowKeys = ref<string[]>([]);
const batchRunning = ref(false);
async function batch(action: 'disable' | 'delete') {
  batchRunning.value = true;
  let succeeded = 0;
  let failed = 0;
  for (const id of checkedRowKeys.value) {
    const { error } = action === 'delete' ? await fetchDeleteSchedule(id) : await fetchSetScheduleEnabled(id, false);
    if (error) failed += 1;
    else succeeded += 1;
  }
  batchRunning.value = false;
  window.$message?.[failed ? 'warning' : 'success'](`成功 ${succeeded} 项${failed ? `，失败 ${failed} 项` : ''}`);
  checkedRowKeys.value = [];
  await load();
}

const columns = computed<DataTableColumns<Api.Schedule.Schedule>>(() => [
  { type: 'selection', width: 36 },
  {
    title: '任务名称',
    key: 'name',
    minWidth: 180,
    render: row => h('div', {}, [
      h('div', { class: 'font-medium' }, row.name || '—'),
      h('div', { class: 'font-mono text-xs opacity-50' }, `#${row.seq} · ${projectName.value.get(row.project_id) || row.project_id}`)
    ])
  },
  {
    title: '目标',
    key: 'targets',
    minWidth: 180,
    ellipsis: { tooltip: true },
    render: row => h('span', { class: 'font-mono text-xs' }, row.targets.join(', '))
  },
  {
    title: '扫描配置',
    key: 'source',
    width: 170,
    render: row => h('div', {}, [
      h(NTag, { size: 'tiny', bordered: false, type: row.strategy ? 'info' : 'warning' }, { default: () => row.strategy || row.pipeline }),
      h('span', { class: 'ml-2 text-xs opacity-60' }, row.preset)
    ])
  },
  {
    title: '计划类型',
    key: 'kind',
    width: 120,
    render: row => h(NTag, { size: 'small', bordered: false }, {
      default: () => ({ cron: '周期任务', once: '单次任务', monitor: '资产监控' })[row.kind]
    })
  },
  {
    title: activeTab.value === 'monitor' ? '运行间隔' : '执行规则',
    key: 'cron',
    width: 150,
    render: row => h('span', { class: 'font-mono text-xs' }, row.kind === 'once' ? row.run_at : row.cron)
  },
  { title: '上次运行', key: 'last_run_at', width: 120, render: row => (row.last_run_at ? formatFromNow(row.last_run_at) : '—') },
  { title: '下次运行', key: 'next_run_at', width: 120, render: row => (row.enabled && row.next_run_at ? formatFromNow(row.next_run_at) : '—') },
  {
    title: '运行次数',
    key: 'run_count',
    width: 90,
    render: row => h('div', {}, [
      h('span', { class: 'text-xs tabular-nums' }, row.run_count),
      row.last_error ? h('div', { class: 'max-w-160px truncate text-xs text-red-500', title: row.last_error }, row.last_error) : null
    ])
  },
  {
    title: '状态',
    key: 'enabled',
    width: 70,
    render: row => h(NSwitch, { size: 'small', value: row.enabled, 'onUpdate:value': (v: boolean) => toggle(row, v) })
  },
  {
    title: '操作',
    key: 'actions',
    width: 230,
    fixed: 'right',
    render: row => h(NSpace, { size: 4 }, {
      default: () => [
        h(NButton, { size: 'small', onClick: () => runNow(row) }, { default: () => '执行' }),
        h(NButton, { size: 'small', onClick: () => openChanges(row) }, { default: () => '变更' }),
        h(NButton, { size: 'small', disabled: row.kind === 'once' && row.run_count > 0, onClick: () => openEdit(row) }, { default: () => '编辑' }),
        h(NPopconfirm, { onPositiveClick: async () => { await fetchDeleteSchedule(row.id); await load(); } }, {
          trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
          default: () => '确认删除该调度？'
        })
      ]
    })
  }
]);

// ----- recent new assets --------------------------------------------------
const assetDrawer = ref(false);
const monitorSince = ref('24h');
const monitorRows = ref<Api.Asset.Asset[]>([]);
const monitorTotal = ref(0);
const monitorLoading = ref(false);
async function loadMonitorAssets() {
  monitorLoading.value = true;
  const { data, error } = await fetchListAssetsPaged({ since: monitorSince.value, limit: 200 });
  if (!error && data) {
    monitorRows.value = data.items;
    monitorTotal.value = data.total;
  }
  monitorLoading.value = false;
}
function openMonitorAssets() {
  assetDrawer.value = true;
  void loadMonitorAssets();
}
watch(monitorSince, () => void loadMonitorAssets());
const monitorColumns: DataTableColumns<Api.Asset.Asset> = [
  { title: '类型', key: 'type', width: 100 },
  { title: '资产', key: 'value', minWidth: 240, render: row => h('span', { class: 'font-mono text-xs' }, row.value) },
  { title: '来源', key: 'source', width: 120 },
  { title: '发现时间', key: 'last_seen', width: 130, render: row => formatFromNow(row.last_seen) }
];

// ----- monitor changes ----------------------------------------------------
const changesDrawer = ref(false);
const changesLoading = ref(false);
const changesTitle = ref('');
const changesRows = ref<Api.Schedule.AssetChange[]>([]);
const changeTypeMeta: Record<Api.Schedule.AssetChange['change_type'], { label: string; type: 'success' | 'info' | 'warning' | 'error' }> = {
  new: { label: '新增', type: 'success' },
  update: { label: '变更', type: 'info' },
  removed: { label: '消失', type: 'error' },
  reappeared: { label: '恢复', type: 'warning' }
};
async function openChanges(row: Api.Schedule.Schedule) {
  changesDrawer.value = true;
  changesTitle.value = row.name;
  changesLoading.value = true;
  const { data, error } = await fetchScheduleChanges(row.id);
  if (!error && data) changesRows.value = data.items;
  changesLoading.value = false;
}
const changeColumns: DataTableColumns<Api.Schedule.AssetChange> = [
  { title: '类型', key: 'asset_type', width: 110 },
  { title: '资产', key: 'asset_key', minWidth: 240, render: row => h('span', { class: 'font-mono text-xs' }, row.asset_key) },
  {
    title: '变更',
    key: 'change_type',
    width: 90,
    render: row => {
      const meta = changeTypeMeta[row.change_type] ?? { label: row.change_type, type: 'info' as const };
      return h(NTag, { size: 'tiny', bordered: false, type: meta.type }, { default: () => meta.label });
    }
  },
  { title: '时间', key: 'created_at', width: 150, render: row => formatFromNow(row.created_at) }
];
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
    <div class="xl-toolbar">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:calendar-clock-outline" />
        计划与调度
      </span>
      <div class="flex-1" />
      <NButton v-if="activeTab === 'monitor'" size="small" @click="openMonitorAssets">新增资产</NButton>
      <NButton type="primary" size="small" @click="openCreate">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        {{ activeTab === 'monitor' ? '新建监控' : '新建计划' }}
      </NButton>
    </div>

    <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
      <NTab name="planning">计划任务</NTab>
      <NTab name="monitor">资产持续监控</NTab>
    </NTabs>

    <div class="xl-filter-bar">
      <NSelect v-model:value="filters.project" :options="projectOptions" size="small" style="width: 160px" />
      <NInput v-model:value="filters.keyword" size="small" clearable placeholder="任务名 / 策略" style="width: 170px" />
      <NInput v-model:value="filters.target" size="small" clearable placeholder="目标" style="width: 170px" />
      <NSelect
        v-if="activeTab === 'planning'"
        v-model:value="filters.kind"
        size="small"
        clearable
        placeholder="计划类型"
        :options="[{ label: '周期任务', value: 'cron' }, { label: '单次任务', value: 'once' }]"
        style="width: 120px"
      />
      <NSelect
        v-model:value="filters.status"
        size="small"
        clearable
        placeholder="状态"
        :options="[{ label: '运行中', value: 'true' }, { label: '已停止', value: 'false' }]"
        style="width: 110px"
      />
      <NButton size="small" @click="load">刷新</NButton>
      <template v-if="checkedRowKeys.length">
        <NDivider vertical />
        <span class="text-xs opacity-60">已选 {{ checkedRowKeys.length }} 项</span>
        <NButton size="small" :loading="batchRunning" @click="batch('disable')">批量停止</NButton>
        <NPopconfirm @positive-click="batch('delete')">
          <template #trigger><NButton size="small" :loading="batchRunning">批量删除</NButton></template>
          删除选中的 {{ checkedRowKeys.length }} 项调度？
        </NPopconfirm>
      </template>
    </div>

    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checkedRowKeys"
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        :row-key="row => row.id"
        :scroll-x="1450"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty :description="activeTab === 'monitor' ? '暂无资产监控' : '暂无计划任务'" /></template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="modal" preset="card" :title="editing ? '编辑调度' : form.kind === 'monitor' ? '新建资产监控' : '新建计划任务'" style="width: 620px">
      <NForm label-placement="top" size="small" :show-feedback="false">
        <NGrid :x-gap="12" cols="2">
          <NGi><NFormItem label="资产组"><NSelect v-model:value="form.project_id" :options="projects.map(p => ({ label: p.name, value: p.id }))" /></NFormItem></NGi>
          <NGi><NFormItem label="任务名称"><NInput v-model:value="form.name" placeholder="任务名称" /></NFormItem></NGi>
        </NGrid>
        <NFormItem label="扫描源">
          <NRadioGroup v-model:value="form.source" size="small">
            <NRadioButton value="strategy">发现策略</NRadioButton>
            <NRadioButton value="pipeline" :disabled="!customPipelines.length">自定义 Pipeline</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem v-if="form.source === 'strategy'" label="策略">
          <NSelect v-model:value="form.strategy" :options="strategies.map(s => ({ label: s.title, value: s.name }))" />
        </NFormItem>
        <NFormItem v-else label="Pipeline"><NSelect v-model:value="form.pipeline" :options="pipelineOptions" /></NFormItem>
        <NFormItem label="目标"><NInput v-model:value="form.targets" type="textarea" :rows="4" class="font-mono" placeholder="example.com" /></NFormItem>
        <NGrid :x-gap="12" cols="2">
          <NGi>
            <NFormItem label="计划类型">
              <NSelect
                v-model:value="form.kind"
                :disabled="form.kind === 'monitor'"
                :options="[{ label: '周期任务', value: 'cron' }, { label: '单次任务', value: 'once' }, { label: '资产监控', value: 'monitor' }]"
              />
            </NFormItem>
          </NGi>
          <NGi><NFormItem label="速度档位"><NSelect v-model:value="form.preset" :options="presetOptions" filterable /></NFormItem></NGi>
        </NGrid>
        <NFormItem v-if="form.kind === 'once'" label="执行时间">
          <NDatePicker v-model:value="form.run_at" type="datetime" class="w-full" :is-date-disabled="dateDisabled" />
        </NFormItem>
        <NFormItem v-else label="Cron 表达式"><NInput v-model:value="form.cron" class="font-mono" placeholder="0 3 * * *" /></NFormItem>
        <NFormItem label="启用"><NSwitch v-model:value="form.enabled" /></NFormItem>
      </NForm>
      <template #footer><NSpace justify="end"><NButton @click="modal = false">取消</NButton><NButton type="primary" :loading="saving" @click="save">保存</NButton></NSpace></template>
    </NModal>

    <NDrawer v-model:show="assetDrawer" width="720" placement="right">
      <NDrawerContent title="新增资产" closable>
        <div class="mb-12px flex-y-center gap-8px">
          <NSelect v-model:value="monitorSince" :options="[{ label: '近 24 小时', value: '24h' }, { label: '近 7 天', value: '7d' }, { label: '近 30 天', value: '30d' }]" size="small" style="width: 140px" />
          <span class="text-xs opacity-60">{{ monitorTotal }} 条</span>
          <div class="flex-1" />
          <NButton size="small" @click="loadMonitorAssets">刷新</NButton>
        </div>
        <NDataTable :columns="monitorColumns" :data="monitorRows" :loading="monitorLoading" :bordered="false" size="small" :max-height="640" />
      </NDrawerContent>
    </NDrawer>

    <NDrawer v-model:show="changesDrawer" width="720" placement="right">
      <NDrawerContent :title="`资产变更 · ${changesTitle}`" closable>
        <NDataTable :columns="changeColumns" :data="changesRows" :loading="changesLoading" :bordered="false" size="small" :max-height="640" />
      </NDrawerContent>
    </NDrawer>
    </NCard>
  </div>
</template>
