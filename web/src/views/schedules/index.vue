<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { useMediaQuery } from '@vueuse/core';
import { NButton, NDropdown, NPopconfirm, NSwitch, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchCreateSchedule,
  fetchDeleteSchedule,
  fetchListAssetsPaged,
  fetchListPolicies,
  fetchListProjects,
  fetchListSchedules,
  fetchListStrategies,
  fetchRunScheduleNow,
  fetchScheduleChanges,
  fetchSetScheduleEnabled,
  fetchUpdateSchedule
} from '@/service/api';
import { formatFromNow, formatDateTime } from '@/utils/format';
import { DRAWER_WIDTH, MODAL_WIDTH } from '@/constants/ui';
import { useTablePage } from '@/composables/useTablePage';
import { enumQuery, stringQuery, useRouteQueryState } from '@/composables/useRouteQueryState';
import PageHero from '@/components/custom/layout/page-hero.vue';
import { useCapabilities } from '@/composables/useCapabilities';

const router = useRouter();
const { canWrite } = useCapabilities();
const isMobile = useMediaQuery('(max-width: 640px)');
const responsiveDrawerWidth = computed(() => (isMobile.value ? '100%' : DRAWER_WIDTH.wide));

/** Tab and asset-group scope are shareable; free-text filters stay local. */
const query = useRouteQueryState({
  tab: enumQuery(['planning', 'monitor'] as const, 'planning'),
  project_id: stringQuery()
});
const activeTab = computed<string>({
  get: () => query.tab,
  set: value => {
    query.tab = value === 'monitor' ? 'monitor' : 'planning';
  }
});
const loading = ref(false);
const rows = ref<Api.Schedule.Schedule[]>([]);
const projects = ref<Api.Project.Project[]>([]);
const presets = ref<string[]>([]);
const strategies = ref<Api.Meta.StrategyInfo[]>([]);

async function load() {
  loading.value = true;
  const [sRes, pRes, polRes, stRes] = await Promise.all([
    fetchListSchedules(),
    fetchListProjects(),
    fetchListPolicies(),
    fetchListStrategies()
  ]);
  if (!sRes.error && sRes.data) rows.value = sRes.data;
  if (!pRes.error && pRes.data) projects.value = pRes.data;
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!stRes.error && stRes.data) strategies.value = stRes.data.strategies;
  loading.value = false;
}
onMounted(load);

const filters = reactive({ keyword: '', status: '', kind: '' });
const projectOptions = computed(() => [
  { label: '全部项目', value: '' },
  ...projects.value.map(p => ({ label: p.name, value: p.id }))
]);
const projectName = computed(() => new Map(projects.value.map(p => [p.id, p.name])));
const filteredRows = computed(() =>
  rows.value.filter(row => {
    if (activeTab.value === 'monitor' ? row.kind !== 'monitor' : row.kind === 'monitor') return false;
    if (query.project_id && row.project_id !== query.project_id) return false;
    const searchText = `${row.name} ${row.strategy || ''} ${row.pipeline || ''} ${row.targets.join(' ')}`.toLowerCase();
    if (filters.keyword && !searchText.includes(filters.keyword.toLowerCase())) return false;
    if (filters.status && String(row.enabled) !== filters.status) return false;
    if (activeTab.value === 'planning' && filters.kind && row.kind !== filters.kind) return false;
    return true;
  })
);
const { page, pageSize, paged, total, pageSizes } = useTablePage(() => filteredRows.value);
const checkedRowKeys = ref<string[]>([]);
watch(activeTab, () => {
  checkedRowKeys.value = [];
  filters.kind = '';
});

// ----- edit modal ---------------------------------------------------------
const modal = ref(false);
const saving = ref(false);
const editing = ref<Api.Schedule.Schedule | null>(null);
const form = reactive({
  name: '',
  project_id: '',
  strategy: 'subdomain',
  preset: 'normal',
  targets: '',
  kind: 'cron' as Api.Schedule.Schedule['kind'],
  cron: '0 3 * * *',
  run_at: null as number | null,
  enabled: true
});
const presetOptions = computed(() => presets.value.map(value => ({ label: value, value })));

function openCreate() {
  editing.value = null;
  Object.assign(form, {
    name: '',
    project_id: projects.value[0]?.id || '',
    strategy: strategies.value[0]?.name || 'subdomain',
    preset: 'normal',
    targets: '',
    kind: activeTab.value === 'monitor' ? 'monitor' : 'cron',
    cron: '0 3 * * *',
    run_at: null,
    enabled: true
  });
  modal.value = true;
}

function openEdit(row: Api.Schedule.Schedule) {
  editing.value = row;
  Object.assign(form, {
    name: row.name,
    project_id: row.project_id,
    strategy: row.strategy || 'subdomain',
    preset: row.preset,
    targets: row.targets.join('\n'),
    kind: row.kind,
    cron: row.cron || '0 3 * * *',
    run_at: row.run_at ? new Date(row.run_at).getTime() : null,
    enabled: row.enabled
  });
  modal.value = true;
}

function dateDisabled(timestamp: number) {
  return timestamp < Date.now() - 86400000;
}

async function save() {
  const targets = form.targets
    .split('\n')
    .map(t => t.trim())
    .filter(Boolean);
  if (
    !targets.length ||
    !form.project_id ||
    (form.kind !== 'once' && !form.cron.trim()) ||
    (form.kind === 'once' && !form.run_at)
  ) {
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
  payload.strategy = form.strategy;
  const { error } = editing.value
    ? await fetchUpdateSchedule(editing.value.id, payload)
    : await fetchCreateSchedule(payload);
  saving.value = false;
  if (error) return;
  window.$message?.success('已保存');
  modal.value = false;
  await load();
}

const toggleBusy = reactive<Record<string, boolean>>({});
const runningId = ref('');

async function toggle(row: Api.Schedule.Schedule, enabled: boolean) {
  if (toggleBusy[row.id]) return;
  toggleBusy[row.id] = true;
  const { error } = await fetchSetScheduleEnabled(row.id, enabled);
  if (!error) await load();
  toggleBusy[row.id] = false;
}

async function runNow(row: Api.Schedule.Schedule) {
  if (runningId.value) return;
  runningId.value = row.id;
  const { data, error } = await fetchRunScheduleNow(row.id);
  runningId.value = '';
  if (error) return;
  window.$message?.success('已触发扫描');
  if (data?.last_scan_id) {
    await router.push(`/scan-detail/${data.last_scan_id}`);
    return;
  }
  await load();
}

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
  ...(canWrite.value ? [{ type: 'selection' as const, width: 36 }] : []),
  {
    title: '任务名称',
    key: 'name',
    minWidth: 150,
    ellipsis: { tooltip: true },
    render: row =>
      h('div', { class: 'min-w-0' }, [
        h('div', { class: 'font-medium truncate', title: row.name || '—' }, row.name || '—'),
        h(
          'div',
          {
            class: 'font-mono text-xs opacity-50 truncate',
            title: `#${row.seq} · ${projectName.value.get(row.project_id) || row.project_id}`
          },
          `#${row.seq} · ${projectName.value.get(row.project_id) || row.project_id}`
        )
      ])
  },
  {
    title: '目标',
    key: 'targets',
    minWidth: 150,
    ellipsis: { tooltip: true },
    render: row =>
      h('span', { class: 'block truncate font-mono text-xs', title: row.targets.join(', ') }, row.targets.join(', '))
  },
  {
    title: '扫描配置',
    key: 'source',
    width: 130,
    render: row =>
      h('div', {}, [
        h(
          NTag,
          { size: 'tiny', bordered: false, type: 'info' },
          { default: () => row.strategy || row.pipeline || row.preset }
        ),
        h('span', { class: 'ml-2 text-xs opacity-60' }, row.preset)
      ])
  },
  {
    title: '计划类型',
    key: 'kind',
    width: 100,
    render: row =>
      h(
        NTag,
        { size: 'small', bordered: false },
        {
          default: () => ({ cron: '周期任务', once: '单次任务', monitor: '资产监控' })[row.kind]
        }
      )
  },
  {
    title: activeTab.value === 'monitor' ? '运行间隔' : '执行规则',
    key: 'cron',
    width: 110,
    ellipsis: { tooltip: true },
    render: row =>
      h(
        'span',
        { class: 'block truncate font-mono text-xs' },
        row.kind === 'once' ? (row.run_at ? formatDateTime(row.run_at) : '—') : row.cron
      )
  },
  {
    title: '上次运行',
    key: 'last_run_at',
    width: 100,
    render: row => (row.last_run_at ? formatFromNow(row.last_run_at) : '—')
  },
  {
    title: '下次运行',
    key: 'next_run_at',
    width: 100,
    render: row => (row.enabled && row.next_run_at ? formatFromNow(row.next_run_at) : '—')
  },
  {
    title: '次数',
    key: 'run_count',
    width: 70,
    render: row =>
      h('div', {}, [
        h('span', { class: 'text-xs tabular-nums' }, row.run_count),
        row.last_error
          ? h('div', { class: 'max-w-160px truncate text-xs text-red-500', title: row.last_error }, row.last_error)
          : null
      ])
  },
  {
    title: '状态',
    key: 'enabled',
    width: 60,
    render: row =>
      canWrite.value
        ? h(NSwitch, {
            size: 'small',
            value: row.enabled,
            loading: Boolean(toggleBusy[row.id]),
            disabled: Boolean(toggleBusy[row.id]),
            'onUpdate:value': (v: boolean) => toggle(row, v)
          })
        : h(
            NTag,
            { size: 'small', bordered: false, type: row.enabled ? 'success' : 'default' },
            { default: () => (row.enabled ? '启用' : '停用') }
          )
  },
  {
    title: '操作',
    key: 'actions',
    width: 160,
    fixed: 'right',
    render: row => {
      const rowBtn = (label: string, onClick: () => void, disabled = false, isLoading = false) =>
        h(NButton, { size: 'tiny', quaternary: true, disabled, loading: isLoading, onClick }, { default: () => label });
      if (!canWrite.value) return rowBtn('变更', () => openChanges(row));
      return h('div', { class: 'xl-row-actions' }, [
        rowBtn('执行', () => runNow(row), Boolean(runningId.value), runningId.value === row.id),
        rowBtn('编辑', () => openEdit(row), row.kind === 'once' && row.run_count > 0),
        h(
          NDropdown,
          {
            trigger: 'click',
            options: [
              { label: '变更', key: 'changes' },
              { label: () => h('span', { class: 'text-error' }, '删除'), key: 'delete' }
            ],
            onSelect: key => {
              if (key === 'changes') openChanges(row);
              if (key === 'delete') {
                window.$dialog?.warning({
                  title: '删除调度',
                  content: '确认删除该调度？此操作不可恢复。',
                  positiveText: '删除',
                  negativeText: '取消',
                  onPositiveClick: async () => {
                    await fetchDeleteSchedule(row.id);
                    await load();
                  }
                });
              }
            }
          },
          { default: () => rowBtn('更多', () => {}) }
        )
      ]);
    }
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
  {
    title: '资产',
    key: 'value',
    minWidth: 240,
    ellipsis: { tooltip: true },
    render: row => h('span', { class: 'font-mono text-xs' }, row.value)
  },
  { title: '来源', key: 'source', width: 120 },
  { title: '发现时间', key: 'last_seen', width: 130, render: row => formatFromNow(row.last_seen) }
];

// ----- monitor changes ----------------------------------------------------
const changesDrawer = ref(false);
const changesLoading = ref(false);
const changesTitle = ref('');
const changesRows = ref<Api.Schedule.AssetChange[]>([]);
const changeTypeMeta: Record<
  Api.Schedule.AssetChange['change_type'],
  { label: string; type: 'success' | 'info' | 'warning' | 'error' }
> = {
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
  {
    title: '资产',
    key: 'asset_key',
    minWidth: 240,
    ellipsis: { tooltip: true },
    render: row => h('span', { class: 'font-mono text-xs' }, row.asset_key)
  },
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
  <div class="schedule-page h-full">
    <PageHero
      title="计划与调度"
      description="按 Cron 周期自动执行扫描，持续监控资产变化"
      icon="mdi:calendar-clock-outline"
    >
      <template #actions>
        <NButton v-if="activeTab === 'monitor'" size="small" @click="openMonitorAssets">
          <template #icon><SvgIcon icon="mdi:database-plus-outline" /></template>
          新增资产
        </NButton>
        <NButton v-if="canWrite" type="primary" size="small" @click="openCreate">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          {{ activeTab === 'monitor' ? '新建监控' : '新建计划' }}
        </NButton>
      </template>
    </PageHero>

    <NCard
      size="small"
      class="card-wrapper schedule-list-card"
      :class="{ 'is-empty': !loading && !paged.length }"
      content-class="schedule-list-card__content"
    >
      <NTabs v-model:value="activeTab" type="line" size="small" class="schedule-tabs">
        <NTab name="planning">计划任务</NTab>
        <NTab name="monitor">资产持续监控</NTab>
      </NTabs>

      <NFlex :wrap="true" align="center" :size="8" class="schedule-filter">
        <NSelect
          v-model:value="query.project_id"
          :options="projectOptions"
          class="schedule-project"
          :input-props="{ 'aria-label': '按项目筛选' }"
        />
        <NInputGroup class="schedule-search">
          <NInput
            v-model:value="filters.keyword"
            clearable
            placeholder="搜索任务名 / 策略 / 目标"
            :input-props="{ 'aria-label': '搜索计划任务' }"
            @keyup.enter="load"
          >
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px text-tertiary" /></template>
          </NInput>
          <NButton @click="load">搜索</NButton>
        </NInputGroup>
        <NSelect
          v-if="activeTab === 'planning'"
          v-model:value="filters.kind"
          clearable
          placeholder="全部类型"
          :options="[
            { label: '全部类型', value: '' },
            { label: '周期任务', value: 'cron' },
            { label: '单次任务', value: 'once' }
          ]"
          class="schedule-select"
          :input-props="{ 'aria-label': '按计划类型筛选' }"
        />
        <NSelect
          v-model:value="filters.status"
          clearable
          placeholder="全部状态"
          :options="[
            { label: '全部状态', value: '' },
            { label: '启用', value: 'true' },
            { label: '停用', value: 'false' }
          ]"
          class="schedule-select"
          :input-props="{ 'aria-label': '按状态筛选' }"
        />
        <NButton quaternary @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
      </NFlex>

      <NAlert v-if="canWrite && checkedRowKeys.length" type="info" size="small" class="schedule-selection">
        <NFlex align="center" justify="space-between" :wrap="true" :size="8" class="w-full">
          <span>已选 {{ checkedRowKeys.length }} 项</span>
          <NFlex :size="8">
            <NButton size="small" :loading="batchRunning" @click="batch('disable')">批量停止</NButton>
            <NPopconfirm @positive-click="batch('delete')">
              <template #trigger>
                <NButton size="small" type="error" :loading="batchRunning">批量删除</NButton>
              </template>
              删除选中的 {{ checkedRowKeys.length }} 项调度？
            </NPopconfirm>
            <NButton size="small" @click="checkedRowKeys = []">取消选择</NButton>
          </NFlex>
        </NFlex>
      </NAlert>

      <div
        class="schedule-data-region"
        role="region"
        :aria-label="activeTab === 'monitor' ? '资产监控列表' : '计划任务列表'"
        tabindex="0"
      >
        <NDataTable
          v-model:checked-row-keys="checkedRowKeys"
          :columns="columns"
          :data="paged"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
          :row-key="row => row.id"
          :scroll-x="1166"
          flex-height
          class="h-full"
        >
          <template #empty>
            <NEmpty size="small" :description="activeTab === 'monitor' ? '暂无资产监控' : '暂无计划任务'">
              <template v-if="canWrite" #extra>
                <NButton size="small" type="primary" @click="openCreate">
                  {{ activeTab === 'monitor' ? '新建监控' : '新建计划' }}
                </NButton>
              </template>
            </NEmpty>
          </template>
        </NDataTable>
      </div>

      <template #footer>
        <NFlex justify="end" class="schedule-pagination">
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
      v-if="canWrite"
      v-model:show="modal"
      preset="card"
      :title="editing ? '编辑调度' : form.kind === 'monitor' ? '新建资产监控' : '新建计划任务'"
      :style="{ width: `${MODAL_WIDTH.wide}px`, maxWidth: 'calc(100vw - 40px)' }"
    >
      <NForm label-placement="top" :show-feedback="false">
        <NGrid :x-gap="16" :y-gap="16" cols="1 640:2">
          <NGi>
            <NFormItem label="项目">
              <NSelect v-model:value="form.project_id" :options="projects.map(p => ({ label: p.name, value: p.id }))" />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="任务名称"><NInput v-model:value="form.name" placeholder="任务名称" /></NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="发现策略">
              <NSelect
                v-model:value="form.strategy"
                :options="strategies.map(s => ({ label: s.title, value: s.name }))"
              />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="速度档位">
              <NSelect v-model:value="form.preset" :options="presetOptions" filterable />
            </NFormItem>
          </NGi>
        </NGrid>
        <NFormItem label="目标">
          <NInput
            v-model:value="form.targets"
            type="textarea"
            :autosize="{ minRows: 3, maxRows: 6 }"
            class="font-mono"
            placeholder="每行一个目标：域名、IP 或 CIDR，例如 example.com"
          />
        </NFormItem>
        <NGrid :x-gap="16" :y-gap="16" cols="1 640:2">
          <NGi>
            <NFormItem label="计划类型">
              <NSelect
                v-model:value="form.kind"
                :disabled="form.kind === 'monitor'"
                :options="[
                  { label: '周期任务', value: 'cron' },
                  { label: '单次任务', value: 'once' },
                  { label: '资产监控', value: 'monitor' }
                ]"
              />
            </NFormItem>
          </NGi>
          <NGi v-if="form.kind === 'once'">
            <NFormItem label="执行时间">
              <NDatePicker
                v-model:value="form.run_at"
                type="datetime"
                class="w-full"
                :is-date-disabled="dateDisabled"
              />
            </NFormItem>
          </NGi>
          <NGi v-else>
            <NFormItem label="Cron 表达式">
              <div class="w-full">
                <NInput v-model:value="form.cron" class="font-mono" placeholder="0 3 * * *" />
                <div class="mt-6px text-xs text-tertiary">分 时 日 月 周；示例：0 3 * * * 表示每天 03:00</div>
              </div>
            </NFormItem>
          </NGi>
        </NGrid>
      </NForm>
      <template #footer>
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-8px">
            <NSwitch v-model:value="form.enabled" />
            <span class="text-xs text-secondary">启用</span>
          </div>
          <div class="flex gap-8px">
            <NButton @click="modal = false">取消</NButton>
            <NButton type="primary" :loading="saving" @click="save">保存</NButton>
          </div>
        </div>
      </template>
    </NModal>

    <NDrawer v-model:show="assetDrawer" :width="responsiveDrawerWidth" placement="right">
      <NDrawerContent title="新增资产" closable>
        <NFlex align="center" justify="space-between" :wrap="true" :size="8" class="mb-12px">
          <NFlex align="center" :size="8">
            <NSelect
              v-model:value="monitorSince"
              :options="[
                { label: '近 24 小时', value: '24h' },
                { label: '近 7 天', value: '7d' },
                { label: '近 30 天', value: '30d' }
              ]"
              size="small"
              style="width: 140px"
            />
            <span class="text-xs text-secondary">{{ monitorTotal }} 条</span>
          </NFlex>
          <NButton size="small" @click="loadMonitorAssets">刷新</NButton>
        </NFlex>
        <NDataTable
          :columns="monitorColumns"
          :data="monitorRows"
          :loading="monitorLoading"
          :bordered="false"
          size="small"
          :max-height="640"
          :scroll-x="620"
        />
      </NDrawerContent>
    </NDrawer>

    <NDrawer v-model:show="changesDrawer" :width="responsiveDrawerWidth" placement="right">
      <NDrawerContent :title="`资产变更 · ${changesTitle}`" closable>
        <NDataTable
          :columns="changeColumns"
          :data="changesRows"
          :loading="changesLoading"
          :bordered="false"
          size="small"
          :max-height="640"
          :scroll-x="620"
        />
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.schedule-page {
  display: flex;
  min-height: 0;
  flex-direction: column;
  gap: 16px;
}

.schedule-list-card {
  min-height: 0;
  flex: 1;
}

.schedule-list-card.is-empty {
  flex: 0 0 auto;
}

:deep(.schedule-list-card__content) {
  display: flex;
  height: 100%;
  min-height: 0;
  flex-direction: column;
  padding: 0;
}

.schedule-tabs {
  flex-shrink: 0;
  padding: 0 16px;
  border-bottom: 1px solid var(--xl-border);
}

.schedule-filter {
  flex-shrink: 0;
  padding: 12px 16px;
  border-bottom: 1px solid var(--xl-border);
  container: schedule-filter / inline-size;
}

.schedule-project {
  width: 180px;
  flex-shrink: 0;
}

.schedule-search {
  min-width: 260px;
  max-width: 560px;
  flex: 1 1 320px;
}

.schedule-select {
  width: 130px;
  flex-shrink: 0;
}

.schedule-selection {
  flex-shrink: 0;
  margin: 12px 16px 0;
}

.schedule-data-region {
  min-height: 0;
  flex: 1;
  overflow: hidden;
}

.schedule-list-card.is-empty .schedule-data-region {
  min-height: 260px;
  flex: 0 0 auto;
}

.schedule-pagination {
  overflow-x: auto;
}

@container schedule-filter (width < 680px) {
  .schedule-project,
  .schedule-search {
    width: 100%;
    max-width: none;
    flex-basis: 100%;
  }
}
</style>
