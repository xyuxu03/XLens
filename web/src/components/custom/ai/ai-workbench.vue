<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, ref } from 'vue';
import { NButton, NPopconfirm, NTag, type DataTableColumns } from 'naive-ui';
import {
  analyzeAIJS,
  approveAIAction,
  cancelAIRun,
  createAIAnalysis,
  createAIAssist,
  fetchAIActions,
  fetchAIEndpointCandidates,
  fetchAIInsights,
  fetchAIRuns,
  rejectAIAction,
  stopAIAction
} from '@/service/api';
import { useAuthStore } from '@/store/modules/auth';
import { formatDateTime } from '@/utils/format';
import SectionCard from '@/components/custom/ui/section-card.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';

const props = defineProps<{ enabled: boolean }>();
const authStore = useAuthStore();
const canWrite = computed(() => !authStore.userInfo.roles.includes('viewer'));

const projectId = ref('');
const assetId = ref('');
const runs = ref<Api.AI.Run[]>([]);
const insights = ref<Api.AI.Insight[]>([]);
const actions = ref<Api.AI.Action[]>([]);
const candidates = ref<Api.AI.EndpointCandidate[]>([]);
const loading = ref(false);
const actionBusy = ref('');
const errorMessage = ref('');
const jsOrigin = ref('');
const jsSourceURL = ref('');
const jsContent = ref('');
const candidateTotal = ref(0);

function showError(error: unknown, fallback: string) {
  errorMessage.value = error instanceof Error ? error.message : fallback;
}

async function refresh() {
  loading.value = true;
  errorMessage.value = '';
  try {
    const params = { project_id: projectId.value || undefined, limit: 100 };
    const [runRes, insightRes, actionRes, candidateRes] = await Promise.all([
      fetchAIRuns(params),
      fetchAIInsights(params),
      fetchAIActions(params),
      fetchAIEndpointCandidates({ project_id: params.project_id, limit: 100 })
    ]);
    const firstError = runRes.error || insightRes.error || actionRes.error || candidateRes.error;
    if (firstError) {
      showError(firstError, 'AI 数据加载失败');
      return;
    }
    runs.value = runRes.data ?? [];
    insights.value = insightRes.data ?? [];
    actions.value = actionRes.data ?? [];
    candidates.value = candidateRes.data?.items ?? [];
    candidateTotal.value = candidateRes.data?.total ?? 0;
  } finally {
    loading.value = false;
  }
}

async function analyzeAsset() {
  if (!assetId.value.trim()) {
    window.$message?.warning('请输入要分析的资产 ID');
    return;
  }
  actionBusy.value = 'analyze';
  errorMessage.value = '';
  const { data, error } = await createAIAnalysis(assetId.value.trim());
  actionBusy.value = '';
  if (error) {
    showError(error, '资产分析失败');
    return;
  }
  if (data?.run.project_id && !projectId.value) projectId.value = data.run.project_id;
  window.$message?.success('资产分析已完成');
  await refresh();
}

async function startAssist() {
  if (!assetId.value.trim()) {
    window.$message?.warning('请输入 Assist 的起始资产 ID');
    return;
  }
  actionBusy.value = 'assist';
  errorMessage.value = '';
  const { data, error } = await createAIAssist(assetId.value.trim());
  actionBusy.value = '';
  if (error) {
    showError(error, 'Assist 启动失败');
    return;
  }
  if (data?.run.project_id && !projectId.value) projectId.value = data.run.project_id;
  window.$message?.success('Assist 已启动，请在审批列表处理建议动作');
  await refresh();
}

async function runJSAnalysis() {
  if (!projectId.value.trim() || !jsSourceURL.value.trim() || !jsContent.value.trim()) {
    window.$message?.warning('项目 ID、JS URL 和 JS 内容均不能为空');
    return;
  }
  actionBusy.value = 'js';
  errorMessage.value = '';
  const { data, error } = await analyzeAIJS({
    project_id: projectId.value.trim(),
    base_origin: jsOrigin.value.trim() || undefined,
    sources: [{ url: jsSourceURL.value.trim(), content: jsContent.value }]
  });
  actionBusy.value = '';
  if (error) {
    showError(error, 'JS 分析失败');
    return;
  }
  window.$message?.success(`JS 分析完成，写入 ${data?.written ?? 0} 条候选`);
  await refresh();
}

async function decide(action: Api.AI.Action, approved: boolean) {
  actionBusy.value = action.id;
  const request = approved ? approveAIAction : rejectAIAction;
  const { error } = await request(action.id);
  actionBusy.value = '';
  if (error) {
    showError(error, '审批操作失败');
    return;
  }
  window.$message?.success(approved ? '动作已批准' : '动作已拒绝');
  await refresh();
}

async function stopAction(action: Api.AI.Action) {
  actionBusy.value = action.id;
  const { error } = await stopAIAction(action.id);
  actionBusy.value = '';
  if (error) {
    showError(error, '停止动作失败');
    return;
  }
  await refresh();
}

async function cancelRun(run: Api.AI.Run) {
  actionBusy.value = run.id;
  const { error } = await cancelAIRun(run.id);
  actionBusy.value = '';
  if (error) {
    showError(error, '取消 Run 失败');
    return;
  }
  await refresh();
}

function statusType(status: string): 'success' | 'warning' | 'error' | 'info' {
  if (['completed', 'done', 'approved'].includes(status)) return 'success';
  if (['failed', 'cancelled', 'rejected', 'interrupted'].includes(status)) return 'error';
  if (['running', 'waiting_action', 'waiting_approval', 'proposed'].includes(status)) return 'warning';
  return 'info';
}

const runColumns = computed<DataTableColumns<Api.AI.Run>>(() => [
  { title: '类型', key: 'kind', width: 150 },
  { title: '状态', key: 'status', width: 130, render: row => h(NTag, { size: 'small', type: statusType(row.status) }, { default: () => row.status }) },
  { title: '模型', key: 'model', minWidth: 140, ellipsis: { tooltip: true } },
  { title: 'Token', key: 'tokens', width: 130, render: row => `${row.input_tokens} / ${row.output_tokens}` },
  { title: '创建时间', key: 'created_at', width: 170, render: row => formatDateTime(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 90,
    render: row =>
      !['completed', 'failed', 'cancelled'].includes(row.status) && canWrite.value
        ? h(
            NPopconfirm,
            { onPositiveClick: () => cancelRun(row) },
            {
              trigger: () => h(NButton, { size: 'tiny', secondary: true, loading: actionBusy.value === row.id }, { default: () => '取消' }),
              default: () => '取消该 Run 及其模型调用？'
            }
          )
        : null
  }
]);

const actionColumns = computed<DataTableColumns<Api.AI.Action>>(() => [
  { title: '轮次', key: 'round', width: 65 },
  { title: '能力', key: 'capability', width: 130, render: row => row.tool_name || row.capability },
  { title: '目标', key: 'targets', minWidth: 220, render: row => row.targets.join(', ') || pretty(row.preview?.args) },
  { title: '速率', key: 'rate', width: 80 },
  { title: '状态', key: 'status', width: 105, render: row => h(NTag, { size: 'small', type: statusType(row.status) }, { default: () => row.status }) },
  { title: '理由', key: 'reason', minWidth: 220, ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 210,
    fixed: 'right',
    render: row => {
      if (!canWrite.value) return null;
      const buttons = [];
      if (row.status === 'proposed') {
        buttons.push(
          h(NButton, { size: 'tiny', type: 'primary', loading: actionBusy.value === row.id, onClick: () => decide(row, true) }, { default: () => '批准' }),
          h(NButton, { size: 'tiny', secondary: true, onClick: () => decide(row, false) }, { default: () => '拒绝' })
        );
      }
      if (['approved', 'running'].includes(row.status) && row.recon_run_id) {
        buttons.push(h(NButton, { size: 'tiny', type: 'error', secondary: true, onClick: () => stopAction(row) }, { default: () => '停止扫描' }));
      }
      return h('div', { class: 'flex gap-2' }, buttons);
    }
  }
]);

const candidateColumns: DataTableColumns<Api.AI.EndpointCandidate> = [
  { title: '方法', key: 'method', width: 85 },
  { title: 'URL', key: 'url', minWidth: 300, ellipsis: { tooltip: true } },
  { title: '置信度', key: 'confidence', width: 100 },
  { title: '来源', key: 'from_url', minWidth: 200, ellipsis: { tooltip: true } },
  {
    title: '规则复现',
    key: 'promoted_endpoint_id',
    width: 110,
    render: row => h(NTag, { size: 'small', type: row.promoted_endpoint_id ? 'success' : 'warning' }, { default: () => (row.promoted_endpoint_id ? '已晋升' : '待复现') })
  },
  { title: '证据引用', key: 'evidence_refs', minWidth: 180, render: row => row.evidence_refs?.join(', ') || '—' }
];

function pretty(value: unknown) {
  return JSON.stringify(value ?? {}, null, 2);
}

onMounted(() => {
  window.addEventListener('xlens:ai-refresh', refresh);
  void refresh();
});

onUnmounted(() => window.removeEventListener('xlens:ai-refresh', refresh));
</script>

<template>
  <div class="ai-workbench overflow-y-auto p-4">
    <NAlert v-if="!props.enabled" type="warning" :bordered="false" class="mb-4">
      AI 尚未启用。可查看已有记录，但新的分析和 Assist 需要先在系统设置中启用模型。
    </NAlert>
    <NAlert v-if="errorMessage" type="error" :bordered="false" class="mb-4" role="alert" closable @close="errorMessage = ''">
      {{ errorMessage }}
    </NAlert>

    <SectionCard title="资产分析与 Assist" class="mb-4">
      <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <NFormItem label="项目 ID（可选，用于筛选）">
          <NInput v-model:value="projectId" placeholder="proj_..." clearable @keyup.enter="refresh" />
        </NFormItem>
        <NFormItem label="起始资产 ID">
          <NInput v-model:value="assetId" placeholder="资产的完整 SHA-256 ID" clearable />
        </NFormItem>
      </div>
      <NSpace>
        <NButton type="primary" :disabled="!props.enabled || !canWrite" :loading="actionBusy === 'analyze'" @click="analyzeAsset">
          分析资产
        </NButton>
        <NButton secondary :disabled="!props.enabled || !canWrite" :loading="actionBusy === 'assist'" @click="startAssist">
          启动 Assist
        </NButton>
        <NButton quaternary :loading="loading" @click="refresh">刷新</NButton>
      </NSpace>
      <div v-if="!canWrite" class="mt-2 text-xs opacity-60">viewer 为只读角色，不能启动、审批或取消 AI 操作。</div>
    </SectionCard>

    <SectionCard title="Run 与 Insight" class="mb-4">
      <NDataTable :columns="runColumns" :data="runs" :loading="loading" :scroll-x="1050" :pagination="{ pageSize: 8 }" size="small" />
      <NCollapse v-if="insights.length" class="mt-4">
        <NCollapseItem v-for="insight in insights" :key="insight.id" :name="insight.id">
          <template #header>
            <span class="mr-2">{{ insight.kind }} · {{ insight.summary || insight.id }}</span>
            <NTag size="small" :type="insight.confidence === 'high' ? 'success' : 'warning'">{{ insight.confidence }}</NTag>
          </template>
          <NDescriptions bordered size="small" :column="2" class="mb-3">
            <NDescriptionsItem label="Run">{{ insight.run_id }}</NDescriptionsItem>
            <NDescriptionsItem label="证据哈希">{{ insight.evidence_hash }}</NDescriptionsItem>
            <NDescriptionsItem label="证据引用">{{ insight.evidence_refs?.join(', ') || '—' }}</NDescriptionsItem>
            <NDescriptionsItem label="验证状态">{{ insight.verification }}</NDescriptionsItem>
          </NDescriptions>
          <NCode :code="pretty(insight.payload)" language="json" show-line-numbers />
        </NCollapseItem>
      </NCollapse>
      <EmptyState v-else-if="!loading" title="暂无 Insight" description="完成一次资产或 JS 分析后，结构化结果会显示在这里。" />
    </SectionCard>

    <SectionCard title="Assist 人工审批" class="mb-4">
      <NAlert type="info" :bordered="false" class="mb-3">
        批准会创建真实扫描；拒绝不会执行动作。运行中的动作只能停止其关联扫描，不会被 AI 隐式取消。
      </NAlert>
      <NDataTable :columns="actionColumns" :data="actions" :loading="loading" :scroll-x="1350" :pagination="{ pageSize: 8 }" size="small" />
    </SectionCard>

    <SectionCard title="JavaScript → Endpoint Candidate" class="mb-4">
      <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <NFormItem label="Base Origin">
          <NInput v-model:value="jsOrigin" placeholder="https://example.com" clearable />
        </NFormItem>
        <NFormItem label="JS Source URL" required>
          <NInput v-model:value="jsSourceURL" placeholder="https://example.com/app.js" clearable />
        </NFormItem>
      </div>
      <NFormItem label="JavaScript 内容" required>
        <NInput v-model:value="jsContent" type="textarea" :autosize="{ minRows: 4, maxRows: 10 }" placeholder="粘贴需要分析的 JS；敏感内容会在服务端脱敏后再发送给模型" />
      </NFormItem>
      <NButton type="primary" :disabled="!props.enabled || !canWrite" :loading="actionBusy === 'js'" @click="runJSAnalysis">
        分析并生成候选
      </NButton>
    </SectionCard>

    <SectionCard :title="`Endpoint 候选（${candidateTotal}）`">
      <NAlert type="info" :bordered="false" class="mb-3">
        候选与正式 Endpoint 分表保存；只有确定性规则复现后才会显示“已晋升”。
      </NAlert>
      <NDataTable :columns="candidateColumns" :data="candidates" :loading="loading" :scroll-x="1200" :pagination="{ pageSize: 10 }" size="small" />
    </SectionCard>
  </div>
</template>

<style scoped>
.ai-workbench {
  min-height: 0;
}
</style>
