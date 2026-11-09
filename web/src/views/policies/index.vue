<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue';
import { NButton, NPopconfirm, NSpace, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchDeleteCustomPolicy,
  fetchGetCapabilities,
  fetchListCustomPolicies,
  fetchListPipelines,
  fetchListPolicies,
  fetchListProjects,
  fetchListStrategies
} from '@/service/api';
import { useTablePage } from '@/composables/useTablePage';
import { formatDateTime } from '@/utils/format';
import PolicyEditorModal from '@/components/custom/policy/policy-editor-modal.vue';
import PolicySummary from '@/components/custom/policy/policy-summary.vue';
import { customPolicyPreset, policyBrief } from '@/components/custom/policy/model';

const router = useRouter();
const activeTab = ref('custom');
const projects = ref<Api.Project.Project[]>([]);
const projectId = ref('');
const search = ref('');
const rows = ref<Api.Policy.CustomPolicy[]>([]);
const loading = ref(false);
const deleting = ref(false);
const checkedRowKeys = ref<string[]>([]);
const editorVisible = ref(false);
const editingPolicy = ref<Api.Policy.CustomPolicy | null>(null);
let loadSequence = 0;

const builtinLoading = ref(false);
const presets = ref<string[]>([]);
const pipelines = ref<Api.Meta.PipelineInfo[]>([]);
const capabilities = ref<Api.Meta.CapabilityInfo[]>([]);
const strategies = ref<Api.Meta.StrategyInfo[]>([]);
const readiness = ref<Api.Meta.CapabilitiesResponse | null>(null);

const projectOptions = computed(() => projects.value.map(project => ({ label: project.name, value: project.id })));
const selectedProjectName = computed(() => projects.value.find(project => project.id === projectId.value)?.name);
const filteredRows = computed(() => {
  const keyword = search.value.trim().toLowerCase();
  return keyword ? rows.value.filter(row => row.name.toLowerCase().includes(keyword)) : rows.value;
});
const selectedRows = computed(() => rows.value.filter(row => checkedRowKeys.value.includes(row.id)));
const { page, pageSize, paged, total, pageSizes } = useTablePage(() => filteredRows.value, {
  resetOn: [search, projectId]
});

async function loadCustomPolicies() {
  const currentProject = projectId.value;
  const sequence = ++loadSequence;
  if (!currentProject) {
    rows.value = [];
    loading.value = false;
    return;
  }
  loading.value = true;
  const { data, error } = await fetchListCustomPolicies({ project_id: currentProject });
  if (sequence !== loadSequence || currentProject !== projectId.value) return;
  rows.value = !error && data ? data : [];
  loading.value = false;
}

async function loadProjects() {
  const { data, error } = await fetchListProjects();
  if (error || !data) return;
  projects.value = data;
  if (data.length) projectId.value = data[0].id;
}

async function loadBuiltins() {
  builtinLoading.value = true;
  const [polRes, pipeRes, capRes, stratRes] = await Promise.all([
    fetchListPolicies(),
    fetchListPipelines(),
    fetchGetCapabilities(),
    fetchListStrategies()
  ]);
  if (!stratRes.error && stratRes.data) strategies.value = stratRes.data.strategies;
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!pipeRes.error && pipeRes.data) pipelines.value = pipeRes.data.pipelines;
  if (!capRes.error && capRes.data) {
    capabilities.value = capRes.data.capabilities;
    readiness.value = capRes.data;
  }
  builtinLoading.value = false;
}

watch(projectId, () => {
  checkedRowKeys.value = [];
  void loadCustomPolicies();
});

onMounted(() => {
  void loadProjects();
  void loadBuiltins();
});

function openCreate() {
  editingPolicy.value = null;
  editorVisible.value = true;
}

function openEdit(row: Api.Policy.CustomPolicy) {
  editingPolicy.value = row;
  editorVisible.value = true;
}

function rowKey(row: Api.Policy.CustomPolicy) {
  return row.id;
}

function dispatch(row: Api.Policy.CustomPolicy) {
  router.push({
    path: '/task-new',
    query: { project_id: row.project_id, preset: customPolicyPreset(row.id) }
  });
}

async function removePolicies(items: Api.Policy.CustomPolicy[]) {
  if (!items.length || !projectId.value) return;
  deleting.value = true;
  const deleted: string[] = [];
  let failed = 0;
  for (const item of items) {
    const { error } = await fetchDeleteCustomPolicy(item.id, { project_id: item.project_id });
    if (error) failed += 1;
    else deleted.push(item.id);
  }
  deleting.value = false;
  checkedRowKeys.value = checkedRowKeys.value.filter(id => !deleted.includes(id));
  if (deleted.length) window.$message?.success(`已删除 ${deleted.length} 个策略`);
  if (failed) window.$message?.warning(`${failed} 个策略删除失败，请检查后端提示`);
  await loadCustomPolicies();
}

const columns: DataTableColumns<Api.Policy.CustomPolicy> = [
  { type: 'selection', width: 42 },
  {
    type: 'expand',
    width: 42,
    renderExpand: row => h(PolicySummary, { policy: row })
  },
  {
    title: '策略名称',
    key: 'name',
    minWidth: 180,
    render: row =>
      h('div', [
        h('div', { class: 'font-medium' }, row.name),
        h('div', { class: 'mt-0.5 font-mono text-[10px] opacity-45' }, `custom:${row.id}`)
      ])
  },
  {
    title: '基础 Preset',
    key: 'preset',
    width: 125,
    render: row =>
      h(
        NTag,
        { size: 'small', bordered: false, type: row.preset === 'aggressive' ? 'warning' : 'info' },
        { default: () => row.preset }
      )
  },
  {
    title: '配置摘要',
    key: 'summary',
    minWidth: 250,
    render: row => h('span', { class: 'text-xs opacity-70' }, policyBrief(row.spec))
  },
  {
    title: '创建时间',
    key: 'created_at',
    width: 165,
    render: row => h('span', { class: 'text-xs opacity-60' }, formatDateTime(row.created_at))
  },
  {
    title: '操作',
    key: 'actions',
    width: 245,
    fixed: 'right',
    render: row =>
      h(
        NSpace,
        { size: 2, wrap: false },
        {
          default: () => [
            h(
              NButton,
              { size: 'small', onClick: () => dispatch(row) },
              { default: () => '立即下发' }
            ),
            h(NButton, { size: 'small', onClick: () => openEdit(row) }, { default: () => '编辑' }),
            h(
              NPopconfirm,
              { onPositiveClick: () => removePolicies([row]) },
              {
                trigger: () =>
                  h(
                    NButton,
                    { size: 'small', disabled: deleting.value },
                    { default: () => '删除' }
                  ),
                default: () => `确认删除策略“${row.name}”？`
              }
            )
          ]
        }
      )
  }
];

const presetMeta: Record<string, { desc: string; icon: string; color: string; exec: string }> = {
  stealth: {
    desc: '低速、低频、低并发，适合敏感目标',
    icon: 'mdi:incognito',
    color: '#64748b',
    exec: '低 QPS/PPS · 高延迟'
  },
  normal: { desc: '默认均衡策略', icon: 'mdi:scale-balance', color: '#16a34a', exec: '中等 QPS/PPS' },
  aggressive: { desc: '高并发、高频率，追求速度', icon: 'mdi:flash', color: '#d97706', exec: '高 QPS/PPS · 常用端口' },
  custom: { desc: '仅使用平台默认值，适合完整自定义', icon: 'mdi:tune-variant', color: '#0ea5e9', exec: '由策略指定' }
};

function pmeta(name: string) {
  return presetMeta[name] || { desc: '自定义预设', icon: 'mdi:cog', color: '#64748b', exec: '—' };
}

const capByName = computed(() => new Map(capabilities.value.map(capability => [capability.name, capability])));
function capOf(name: string) {
  return capByName.value.get(name);
}
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col overflow-y-auto">
    <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs" animated>
      <NTabPane name="custom" tab="自定义策略">
        <div class="xl-tab-stack">
          <div class="xl-filter-panel">
            <NSelect
              v-model:value="projectId"
              :options="projectOptions"
              filterable
              placeholder="选择项目"
              style="width: 224px"
              :disabled="!projects.length"
            />
            <NInput v-model:value="search" clearable placeholder="搜索策略名称" style="width: 240px">
              <template #prefix><SvgIcon icon="mdi:magnify" /></template>
            </NInput>
            <NButton size="small" :loading="loading" :disabled="!projectId" @click="loadCustomPolicies">
              <template #icon><SvgIcon icon="mdi:refresh" /></template>
              刷新
            </NButton>
            <div class="flex-1" />
            <NPopconfirm @positive-click="removePolicies(selectedRows)">
              <template #trigger>
                <NButton size="small" :disabled="!checkedRowKeys.length" :loading="deleting">
                  批量删除
                  <template v-if="checkedRowKeys.length">（{{ checkedRowKeys.length }}）</template>
                </NButton>
              </template>
              确认删除选中的 {{ checkedRowKeys.length }} 个策略？该操作不可撤销。
            </NPopconfirm>
            <NButton size="small" type="primary" :disabled="!projectId" @click="openCreate">
              <template #icon><SvgIcon icon="mdi:plus" /></template>
              新建策略
            </NButton>
          </div>
          <NDataTable
            v-model:checked-row-keys="checkedRowKeys"
            :columns="columns"
            :data="paged"
            :loading="loading"
            :bordered="false"
            :row-key="rowKey"
            :scroll-x="1120"
            size="small"
          >
            <template #empty>
              <NEmpty
                :description="projectId ? '该项目还没有自定义策略，点击右上角新建' : '请先创建项目，再维护项目策略'"
              />
            </template>
          </NDataTable>
          <div class="xl-pagination">
            <NPagination
              v-model:page="page"
              v-model:page-size="pageSize"
              :item-count="total"
              :page-sizes="pageSizes"
              show-size-picker
              size="small"
            >
              <template #prefix>共 {{ total }} 条</template>
            </NPagination>
          </div>
        </div>
      </NTabPane>

      <NTabPane name="builtin" tab="内置能力">
        <NSpin :show="builtinLoading">
          <NSpace vertical :size="12">
            <NCard :bordered="false" class="xl-section-card" size="small">
              <template #header>发现策略</template>
              <template #header-extra>
                <div class="flex items-center gap-2 text-xs">
                  <NTag size="small" :type="readiness?.vuln_configured ? 'success' : 'warning'" :bordered="false">
                    Nuclei 模板{{ readiness?.vuln_configured ? '就绪' : '缺失' }}
                  </NTag>
                  <NTag
                    size="small"
                    :type="readiness?.subfinder_providers_configured ? 'success' : 'default'"
                    :bordered="false"
                  >
                    被动源{{ readiness?.subfinder_providers_configured ? '已配置' : '免费源' }}
                  </NTag>
                  <NTag size="small" :type="readiness?.proxy_configured ? 'success' : 'default'" :bordered="false">
                    默认代理{{ readiness?.proxy_configured ? '已配置' : '未配置' }}
                  </NTag>
                </div>
              </template>
              <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
                <NCard
                  v-for="strategy in strategies"
                  :key="strategy.name"
                  size="small"
                  :bordered="false"
                  class="xl-section-card"
                >
                  <div class="flex items-center justify-between">
                    <span class="font-medium">{{ strategy.title }}</span>
                    <span class="font-mono text-xs opacity-50">{{ strategy.name }}</span>
                  </div>
                  <p class="mt-2 text-sm opacity-70">{{ strategy.description }}</p>
                  <div class="mt-2 flex flex-wrap gap-1">
                    <NTag v-if="strategy.defaults?.severities?.length" size="tiny" :bordered="false" type="warning">
                      {{ strategy.defaults.severities.join('/') }}
                    </NTag>
                    <NTag v-if="strategy.defaults?.max_rounds" size="tiny" :bordered="false">
                      轮次 {{ strategy.defaults.max_rounds }}
                    </NTag>
                    <NTag v-if="strategy.defaults?.max_jobs_per_stage" size="tiny" :bordered="false">
                      预算 {{ strategy.defaults.max_jobs_per_stage }}
                    </NTag>
                  </div>
                </NCard>
              </div>
              <NEmpty v-if="!strategies.length && !builtinLoading" description="暂无发现策略" />
            </NCard>

            <NCard :bordered="false" class="xl-section-card" size="small">
              <template #header>策略 Preset</template>
              <div class="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-4">
                <NCard v-for="preset in presets" :key="preset" :bordered="false" class="xl-section-card" size="small">
                  <div class="flex items-center gap-3">
                    <div
                      class="flex h-10 w-10 items-center justify-center rounded-lg"
                      :style="{ background: `${pmeta(preset).color}14`, color: pmeta(preset).color }"
                    >
                      <SvgIcon :icon="pmeta(preset).icon" class="text-xl" />
                    </div>
                    <div>
                      <div class="font-mono font-medium">{{ preset }}</div>
                      <div class="text-xs opacity-60">{{ pmeta(preset).exec }}</div>
                    </div>
                  </div>
                  <p class="mt-3 text-sm opacity-70">{{ pmeta(preset).desc }}</p>
                </NCard>
              </div>
              <NEmpty v-if="!presets.length && !builtinLoading" description="暂无策略预设" />
            </NCard>

            <NCard :bordered="false" class="xl-section-card" size="small">
              <template #header>
                <div class="flex items-center gap-2">
                  <span>Pipeline 模板</span>
                  <NTag size="small" :bordered="false" type="default">只读</NTag>
                </div>
              </template>
              <NEmpty v-if="!pipelines.length && !builtinLoading" description="暂无 Pipeline 模板" />
              <NSpace v-else vertical :size="12">
                <div
                  v-for="pipeline in pipelines"
                  :key="pipeline.name"
                  class="rounded-lg border border-[rgba(128,128,128,0.15)] p-3"
                >
                  <div class="mb-3 flex items-center gap-2">
                    <SvgIcon icon="mdi:sitemap-outline" class="text-base text-primary" />
                    <span class="font-mono text-sm font-medium">{{ pipeline.name }}</span>
                    <span class="text-xs opacity-60">{{ pipeline.stages.length }} 阶段</span>
                  </div>
                  <div class="flex flex-wrap items-center gap-1">
                    <template v-for="(stage, index) in pipeline.stages" :key="stage.name">
                      <NTooltip v-if="capOf(stage.capability)" trigger="hover">
                        <template #trigger>
                          <div
                            class="flex items-center gap-1.5 rounded border px-2 py-1 text-xs"
                            :class="
                              stage.optional
                                ? 'border-dashed border-[rgba(128,128,128,0.25)] opacity-70'
                                : 'border-[rgba(128,128,128,0.2)] opacity-70'
                            "
                          >
                            <span class="font-mono">{{ stage.capability }}</span>
                            <NTag v-if="stage.feedback" size="tiny" :bordered="false" type="info">反馈</NTag>
                            <NTag v-if="stage.optional" size="tiny" :bordered="false">可选</NTag>
                          </div>
                        </template>
                        <div class="text-xs">
                          <div class="font-mono font-medium">{{ stage.capability }}</div>
                          <div class="mt-1 opacity-40">输入：{{ capOf(stage.capability)?.input || '—' }}</div>
                          <div class="opacity-40">输出：{{ capOf(stage.capability)?.output || '—' }}</div>
                          <div class="opacity-40">阶段：phase {{ capOf(stage.capability)?.phase }}</div>
                        </div>
                      </NTooltip>
                      <div
                        v-else
                        class="rounded border border-[rgba(128,128,128,0.2)] px-2 py-1 font-mono text-xs opacity-70"
                      >
                        {{ stage.capability }}
                      </div>
                      <SvgIcon
                        v-if="index < pipeline.stages.length - 1"
                        icon="mdi:chevron-right"
                        class="text-sm opacity-40"
                      />
                    </template>
                  </div>
                </div>
              </NSpace>
            </NCard>
          </NSpace>
        </NSpin>
      </NTabPane>
    </NTabs>

    <PolicyEditorModal
      v-model:show="editorVisible"
      :project-id="projectId"
      :project-name="selectedProjectName"
      :policy="editingPolicy"
      @saved="loadCustomPolicies"
    />
    </NCard>
  </div>
</template>
