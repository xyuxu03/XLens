<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { NButton, NPopconfirm, NSpace, NSwitch, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchCreateSchedule,
  fetchDeleteSchedule,
  fetchListCustomPipelines,
  fetchListPolicies,
  fetchListProjects,
  fetchListSchedules,
  fetchListStrategies,
  fetchRunScheduleNow,
  fetchSetScheduleEnabled,
  fetchUpdateSchedule
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { useTablePage } from '@/composables/useTablePage';

const router = useRouter();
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

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => rows.value);

const projectName = computed(() => new Map(projects.value.map(p => [p.id, p.name])));

// ----- edit modal ---------------------------------------------------------

const modal = ref(false);
const editing = ref<Api.Schedule.Schedule | null>(null);
const form = reactive({
  name: '',
  project_id: '',
  source: 'strategy' as 'strategy' | 'pipeline',
  strategy: 'subdomain',
  pipeline: '',
  preset: 'normal',
  targets: '',
  cron: '0 3 * * *',
  enabled: true
});

function openCreate() {
  editing.value = null;
  Object.assign(form, {
    name: '', project_id: projects.value[0]?.id || '', source: 'strategy',
    strategy: strategies.value[0]?.name || 'subdomain', pipeline: '', preset: 'normal',
    targets: '', cron: '0 3 * * *', enabled: true
  });
  modal.value = true;
}

function openEdit(s: Api.Schedule.Schedule) {
  editing.value = s;
  Object.assign(form, {
    name: s.name,
    project_id: s.project_id,
    source: s.strategy ? 'strategy' : 'pipeline',
    strategy: s.strategy || 'subdomain',
    pipeline: s.pipeline || '',
    preset: s.preset,
    targets: (s.targets || []).join('\n'),
    cron: s.cron,
    enabled: s.enabled
  });
  modal.value = true;
}

const pipelineOptions = computed(() => {
  const custom = customPipelines.value.map(p => ({ label: `自定义 · ${p.pipeline.title || p.pipeline.name}`, value: p.pipeline.name }));
  return [{ label: '内置模板', value: '', disabled: true }, ...custom];
});

async function save() {
  const targets = form.targets.split('\n').map(t => t.trim()).filter(Boolean);
  if (!targets.length || !form.project_id || !form.cron.trim()) {
    window.$message?.error('请填写项目、目标与 cron 表达式');
    return;
  }
  const payload: Api.Schedule.Request = {
    name: form.name,
    project_id: form.project_id,
    preset: form.preset as Api.Policy.PolicyPreset,
    targets,
    cron: form.cron.trim(),
    enabled: form.enabled
  };
  if (form.source === 'strategy') payload.strategy = form.strategy;
  else payload.pipeline = form.pipeline;
  const { error } = editing.value
    ? await fetchUpdateSchedule(editing.value.id, payload)
    : await fetchCreateSchedule(payload);
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '保存失败'));
    return;
  }
  window.$message?.success('已保存');
  modal.value = false;
  load();
}

async function toggle(s: Api.Schedule.Schedule, enabled: boolean) {
  const { error } = await fetchSetScheduleEnabled(s.id, enabled);
  if (!error) {
    s.enabled = enabled;
    load();
  }
}

async function runNow(s: Api.Schedule.Schedule) {
  const { data, error } = await fetchRunScheduleNow(s.id);
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '执行失败'));
    return;
  }
  window.$message?.success('已触发扫描');
  if (data?.last_scan_id) router.push(`/tasks/detail/${data.last_scan_id}`);
  load();
}

const columns: DataTableColumns<Api.Schedule.Schedule> = [
  {
    title: '任务',
    key: 'name',
    render: row =>
      h('div', {}, [
        h('div', { class: 'font-medium' }, row.name || '—'),
        h('div', { class: 'font-mono text-xs opacity-60' }, `#${row.seq} · ${projectName.value.get(row.project_id) || row.project_id}`)
      ])
  },
  {
    title: '扫描源',
    key: 'source',
    render: row =>
      h('div', {}, [
        h(NTag, { size: 'tiny', bordered: false, type: row.strategy ? 'info' : 'warning' }, { default: () => (row.strategy ? '策略' : 'Pipeline') }),
        h('span', { class: 'ml-2 font-mono text-xs' }, row.strategy || row.pipeline)
      ])
  },
  { title: 'Cron', key: 'cron', render: row => h('span', { class: 'font-mono text-xs' }, row.cron) },
  {
    title: '下次执行',
    key: 'next_run_at',
    render: row => (row.enabled && row.next_run_at ? formatFromNow(row.next_run_at) : '—')
  },
  {
    title: '运行',
    key: 'runs',
    render: row =>
      h('div', {}, [
        h('span', { class: 'tabular-nums text-xs' }, `${row.run_count} 次`),
        row.last_error ? h('div', { class: 'text-xs text-red-500' }, row.last_error) : null
      ])
  },
  {
    title: '启用',
    key: 'enabled',
    width: 80,
    render: row =>
      h(NSwitch, {
        size: 'small',
        value: row.enabled,
        'onUpdate:value': (v: boolean) => toggle(row, v)
      })
  },
  {
    title: '操作',
    key: 'actions',
    width: 200,
    render: row =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { size: 'small', type: 'primary', quaternary: true, onClick: () => runNow(row) }, { default: () => '立即执行' }),
          h(NButton, { size: 'small', quaternary: true, onClick: () => openEdit(row) }, { default: () => '编辑' }),
          h(NPopconfirm, { onPositiveClick: async () => { await fetchDeleteSchedule(row.id); load(); } }, {
            trigger: () => h(NButton, { size: 'small', type: 'error', quaternary: true }, { default: () => '删除' }),
            default: () => '确认删除该调度？'
          })
        ]
      })
  }
];
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <div class="flex-y-center gap-12px shrink-0">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon icon="mdi:calendar-clock-outline" />
        定时调度
      </span>
      <div class="flex-1" />
      <NButton type="primary" size="small" @click="openCreate" class="shrink-0">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        新建调度
      </NButton>
    </div>

    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        :row-key="r => r.id"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="还没有定时调度，点击右上角新建" /></template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="modal" preset="card" :title="editing ? '编辑调度' : '新建调度'" style="width: 620px">
      <NForm label-placement="top" size="small":show-feedback="false">>
        <NFormItem label="项目">
          <NSelect v-model:value="form.project_id" :options="projects.map(p => ({ label: p.name, value: p.id }))" />
        </NFormItem>
        <NFormItem label="名称（可选）">
          <NInput v-model:value="form.name" placeholder="调度名称"  size="small" />
        </NFormItem>
        <NFormItem label="扫描源">
          <NRadioGroup v-model:value="form.source" size="small">
            <NRadioButton value="strategy">发现策略</NRadioButton>
            <NRadioButton value="pipeline" :disabled="!customPipelines.length">自定义 Pipeline</NRadioButton>
          </NRadioGroup>
        </NFormItem>
        <NFormItem v-if="form.source === 'strategy'" label="策略">
          <NSelect v-model:value="form.strategy" :options="strategies.map(s => ({ label: s.title, value: s.name }))" />
        </NFormItem>
        <NFormItem v-else label="Pipeline">
          <NSelect v-model:value="form.pipeline" :options="pipelineOptions"  size="small" />
        </NFormItem>
        <NFormItem label="目标（每行一个）">
          <NInput v-model:value="form.targets" type="textarea" :rows="4" class="font-mono" placeholder="example.com"  size="small" />
        </NFormItem>
        <NGrid :x-gap="12" cols="2">
          <NGi>
            <NFormItem label="Cron 表达式">
              <NInput v-model:value="form.cron" class="font-mono" placeholder="0 3 * * *（每日 03:00）"  size="small" />
            </NFormItem>
          </NGi>
          <NGi>
            <NFormItem label="速度档位">
              <NSelect v-model:value="form.preset" :options="presets.map(p => ({ label: p, value: p }))" />
            </NFormItem>
          </NGi>
        </NGrid>
        <NFormItem label="创建后立即启用">
          <NSwitch v-model:value="form.enabled" />
        </NFormItem>
      </NForm>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="modal = false">取消</NButton>
          <NButton type="primary" @click="save">保存</NButton>
        </NSpace>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>
