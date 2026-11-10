<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { NTag, type DataTableColumns } from 'naive-ui';
import {
  cancelAIRun,
  createAIAssistRun,
  createAIRun,
  decideAIAction,
  fetchAIActions,
  fetchAIConfig,
  fetchAIInsights,
  fetchAIRuns,
  fetchListAssets,
  fetchListProjects,
  stopAIAction,
  testAIConfig,
  updateAIConfig
} from '@/service/api';
import { formatDateTime } from '@/utils/format';

const config = reactive<Api.AI.Config>({
  enabled: false,
  provider: 'openai',
  base_url: 'https://api.openai.com/v1',
  model: '',
  api_key: '',
  timeout_seconds: 60,
  max_output_tokens: 2048
});
const configLoading = ref(false);
const saving = ref(false);
const testing = ref(false);
const testMessage = ref('');
const apiKeySet = ref(false);

const projects = ref<Api.Project.Project[]>([]);
const assets = ref<Api.Asset.Asset[]>([]);
const selectedProject = ref('');
const selectedAsset = ref('');
const assetsLoading = ref(false);
const analyzing = ref(false);
const latestInsight = ref<Api.AI.Insight | null>(null);
const insights = ref<Api.AI.Insight[]>([]);
const runs = ref<Api.AI.Run[]>([]);
const listLoading = ref(false);
const assisting = ref(false);
const deciding = ref('');
const assistRun = ref<Api.AI.Run | null>(null);
const assistActions = ref<Api.AI.Action[]>([]);
let pollTimer: number | undefined;

const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const assetOptions = computed(() =>
  assets.value.map(a => ({ label: `${a.value} · ${a.type}`, value: a.id }))
);
const selectedAssetValue = computed(() => assets.value.find(a => a.id === selectedAsset.value)?.value || '');

async function loadConfig() {
  configLoading.value = true;
  const { data, error } = await fetchAIConfig();
  if (!error && data) {
    config.enabled = data.enabled;
    config.provider = data.provider;
    config.base_url = data.base_url;
    config.model = data.model;
    config.timeout_seconds = data.timeout_seconds;
    config.max_output_tokens = data.max_output_tokens;
    apiKeySet.value = data.api_key_set;
  }
  configLoading.value = false;
}

async function saveConfig(showMessage = true) {
  saving.value = true;
  const payload: Api.AI.Config = { ...config, api_key: config.api_key || undefined };
  const { data, error } = await updateAIConfig(payload);
  saving.value = false;
  if (error || !data) return false;
  apiKeySet.value = data.api_key_set;
  config.api_key = '';
  if (showMessage) window.$message?.success('AI 配置已保存');
  return true;
}

async function testConnection() {
  if (!(await saveConfig(false))) return;
  testing.value = true;
  testMessage.value = '';
  const { data, error } = await testAIConfig();
  testing.value = false;
  if (error) return;
  testMessage.value = data?.content || '连接成功';
  window.$message?.success('模型连接成功');
}

async function loadProjects() {
  const { data, error } = await fetchListProjects();
  if (!error && data) {
    projects.value = data;
    if (!selectedProject.value && data.length) selectedProject.value = data[0].id;
  }
}

async function loadAssets() {
  if (!selectedProject.value) {
    assets.value = [];
    return;
  }
  assetsLoading.value = true;
  const { data, error } = await fetchListAssets({
    project_id: selectedProject.value,
    type: 'service,webapp,url,certificate',
    limit: 200
  });
  assetsLoading.value = false;
  assets.value = !error && data ? data : [];
  if (!assets.value.some(a => a.id === selectedAsset.value)) selectedAsset.value = '';
}

async function loadResults() {
  listLoading.value = true;
  const params = { project_id: selectedProject.value || undefined, limit: 50 };
  const [insightRes, runRes] = await Promise.all([fetchAIInsights(params), fetchAIRuns(params)]);
  if (!insightRes.error && insightRes.data) insights.value = insightRes.data;
  if (!runRes.error && runRes.data) {
    runs.value = runRes.data;
    const current = assistRun.value && runRes.data.find(run => run.id === assistRun.value?.id);
    assistRun.value = current || runRes.data.find(run => run.kind === 'recon_planner') || null;
  }
  listLoading.value = false;
}

async function analyze() {
  if (!selectedAsset.value) return;
  analyzing.value = true;
  const { data, error } = await createAIRun(selectedAsset.value);
  analyzing.value = false;
  if (error || !data) return;
  latestInsight.value = data.insight;
  window.$message?.success(data.run.cache_hit ? '已命中证据缓存，未重复调用模型' : 'AI 分析完成');
  await loadResults();
}

async function refreshAssist(refreshRuns = true) {
  if (refreshRuns) await loadResults();
  if (!assistRun.value) {
    assistActions.value = [];
    return;
  }
  const { data, error } = await fetchAIActions({ run_id: assistRun.value.id, limit: 10 });
  if (!error && data) assistActions.value = data;
}

async function startAssist() {
  if (!selectedAsset.value) return;
  assisting.value = true;
  const { data, error } = await createAIAssistRun(selectedAsset.value);
  assisting.value = false;
  if (error || !data) return;
  assistRun.value = data.run;
  assistActions.value = data.actions;
  window.$message?.success(data.run.status === 'waiting_approval' ? '补测建议已生成，请核对目标后审批' : '补测规划已完成');
  await loadResults();
}

async function decide(action: Api.AI.Action, approved: boolean) {
  deciding.value = action.id;
  const { data, error } = await decideAIAction(action.id, approved);
  deciding.value = '';
  if (error || !data) return;
  assistRun.value = data.run;
  assistActions.value = data.actions;
  window.$message?.success(approved ? '已批准，扫描将由现有任务链执行' : '已拒绝，不会创建扫描');
  await loadResults();
}

async function cancelAssist() {
  if (!assistRun.value) return;
  deciding.value = assistRun.value.id;
  const { error } = await cancelAIRun(assistRun.value.id);
  deciding.value = '';
  if (!error) window.$message?.success('AI 运行已取消；已开始的独立扫描不会被隐式停止');
  await refreshAssist();
}

async function stopAction(action: Api.AI.Action) {
  deciding.value = action.id;
  const { error } = await stopAIAction(action.id);
  deciding.value = '';
  if (!error) window.$message?.success('已请求停止关联扫描');
  await refreshAssist();
}

watch(selectedProject, async () => {
  latestInsight.value = null;
  assistRun.value = null;
  assistActions.value = [];
  await Promise.all([loadAssets(), loadResults()]);
  await refreshAssist(false);
});

onMounted(async () => {
  await Promise.all([loadConfig(), loadProjects()]);
  await Promise.all([loadAssets(), loadResults()]);
  await refreshAssist(false);
  pollTimer = window.setInterval(() => {
    if (assistRun.value && ['running', 'waiting_action'].includes(assistRun.value.status)) void refreshAssist();
  }, 3000);
});

onUnmounted(() => {
  if (pollTimer !== undefined) window.clearInterval(pollTimer);
});

const runColumns: DataTableColumns<Api.AI.Run> = [
  {
    title: '状态',
    key: 'status',
    width: 135,
    render: row => h(NTag, { size: 'small', type: row.status === 'completed' ? 'success' : row.status === 'failed' ? 'error' : row.status.startsWith('waiting') ? 'warning' : 'info', bordered: false }, { default: () => row.status })
  },
  { title: '类型', key: 'kind', width: 125, render: row => (row.kind === 'recon_planner' ? `Assist · ${row.action_round}/2 轮` : '服务理解') },
  { title: '资产', key: 'asset_id', minWidth: 180, render: row => row.asset_id || '—' },
  { title: '模型', key: 'model', minWidth: 130 },
  { title: '调用', key: 'model_calls', width: 70 },
  { title: '输入 Token', key: 'input_tokens', width: 105 },
  { title: '输出 Token', key: 'output_tokens', width: 105 },
  {
    title: '缓存',
    key: 'cache_hit',
    width: 75,
    render: row => (row.cache_hit ? '命中' : '—')
  },
  { title: '时间', key: 'created_at', width: 170, render: row => formatDateTime(row.created_at) }
];
</script>

<template>
  <div class="flex flex-col gap-4 p-4">
    <div>
      <h1 class="text-xl font-semibold">AI 暴露面分析</h1>
      <p class="mt-1 text-sm opacity-60">固定扫描产生证据，AI 只做服务理解与信息补充，不执行 Bash，不直接修改资产事实。</p>
    </div>

    <NAlert type="info" :bordered="false">
      所有理解结果均标记为“AI 推断”。补测最多两轮，每个 Action 均需人工审批并由现有扫描链执行；取消 AI 不会隐式停止已运行扫描。
    </NAlert>

    <NGrid :x-gap="16" :y-gap="16" cols="1 l:2" responsive="screen">
      <NGridItem>
        <NCard title="模型配置" size="small" :segmented="{ content: true }">
          <NSpin :show="configLoading">
            <NForm label-placement="left" label-width="110" @submit.prevent>
              <NFormItem label="启用 AI">
                <NSwitch v-model:value="config.enabled" />
                <span class="ml-2 text-xs opacity-55">启用后才会调用所配置的模型端点</span>
              </NFormItem>
              <NFormItem label="接口类型">
                <NInput value="OpenAI 兼容接口" disabled />
              </NFormItem>
              <NFormItem label="Base URL">
                <NInput v-model:value="config.base_url" placeholder="http://127.0.0.1:11434/v1" />
              </NFormItem>
              <NFormItem label="模型">
                <NInput v-model:value="config.model" placeholder="模型 ID" />
              </NFormItem>
              <NFormItem label="API Key">
                <NInput
                  v-model:value="config.api_key"
                  type="password"
                  show-password-on="click"
                  :placeholder="apiKeySet ? '已配置，留空保持不变' : '本地无鉴权端点可留空'"
                />
              </NFormItem>
              <NGrid :x-gap="12" cols="2">
                <NGridItem>
                  <NFormItem label="超时 s">
                    <NInputNumber v-model:value="config.timeout_seconds" :min="5" :max="600" class="w-full" />
                  </NFormItem>
                </NGridItem>
                <NGridItem>
                  <NFormItem label="输出 Token">
                    <NInputNumber v-model:value="config.max_output_tokens" :min="128" :max="32768" class="w-full" />
                  </NFormItem>
                </NGridItem>
              </NGrid>
              <div class="flex items-center gap-2">
                <NButton type="primary" :loading="saving" @click="saveConfig()">保存配置</NButton>
                <NButton :loading="testing" @click="testConnection">测试连接</NButton>
              </div>
              <div v-if="testMessage" class="mt-3 rounded bg-success-50 p-2 font-mono text-xs text-success-700">{{ testMessage }}</div>
            </NForm>
          </NSpin>
        </NCard>
      </NGridItem>

      <NGridItem>
        <NCard title="分析资产" size="small" :segmented="{ content: true }">
          <div class="flex flex-col gap-4">
            <NForm label-placement="top" @submit.prevent>
              <NFormItem label="项目">
                <NSelect v-model:value="selectedProject" :options="projectOptions" filterable placeholder="选择项目" />
              </NFormItem>
              <NFormItem label="Service / WebApp / URL / Certificate 资产">
                <NSelect
                  v-model:value="selectedAsset"
                  :options="assetOptions"
                  :loading="assetsLoading"
                  filterable
                  placeholder="选择一项已有扫描证据"
                />
              </NFormItem>
              <div class="flex flex-wrap gap-2">
                <NButton type="primary" :disabled="!selectedAsset || !config.enabled" :loading="analyzing" @click="analyze">
                  开始证据分析
                </NButton>
                <NButton :disabled="!selectedAsset || !config.enabled" :loading="assisting" @click="startAssist">
                  有界补测规划 · 需审批
                </NButton>
              </div>
              <div v-if="!config.enabled" class="mt-2 text-xs opacity-55">请先在左侧启用并保存模型配置。</div>
            </NForm>

            <NCard v-if="latestInsight" size="small" embedded class="border border-primary-200 bg-primary-50">
              <div class="mb-2 flex flex-wrap items-center gap-2">
                <NTag size="small" type="warning" :bordered="false">AI 推断 · 未验证</NTag>
                <NTag size="small" :bordered="false">{{ latestInsight.payload.service_name }}</NTag>
                <NTag size="small" type="info" :bordered="false">{{ latestInsight.confidence }}</NTag>
              </div>
              <div class="text-sm font-medium">{{ selectedAssetValue }}</div>
              <p class="mt-2 whitespace-pre-wrap text-sm leading-6">{{ latestInsight.summary }}</p>
              <p class="mt-2 text-xs leading-5 opacity-60">{{ latestInsight.payload.rationale }}</p>
            </NCard>
            <NEmpty v-else description="选择一项资产，分析结果会显示在这里" />
          </div>
        </NCard>
      </NGridItem>
    </NGrid>

    <NCard v-if="assistRun" size="small" :segmented="{ content: true }">
      <template #header>
        <div class="flex flex-wrap items-center gap-2">
          <span>Assist 有界补测</span>
          <NTag size="small" :type="assistRun.status === 'completed' ? 'success' : assistRun.status === 'failed' ? 'error' : 'warning'" :bordered="false">
            {{ assistRun.status }}
          </NTag>
          <span class="text-xs opacity-50">已完成 {{ assistRun.action_round }} / 2 轮</span>
        </div>
      </template>
      <template #header-extra>
        <div class="flex gap-2">
          <NButton size="small" @click="refreshAssist()">刷新</NButton>
          <NButton
            v-if="!['completed', 'failed', 'cancelled'].includes(assistRun.status)"
            size="small"
            type="error"
            ghost
            :loading="deciding === assistRun.id"
            @click="cancelAssist"
          >
            取消 AI 运行
          </NButton>
        </div>
      </template>
      <p v-if="assistRun.summary" class="mb-3 text-sm leading-6 opacity-70">{{ assistRun.summary }}</p>
      <NAlert v-if="assistRun.error" type="error" :bordered="false" class="mb-3">{{ assistRun.error }}</NAlert>
      <NList v-if="assistActions.length" divided>
        <NListItem v-for="action in assistActions" :key="action.id">
          <div class="flex flex-col gap-3 py-2">
            <div class="flex flex-wrap items-center gap-2">
              <NTag size="small" type="warning" :bordered="false">第 {{ action.round }} 轮 · AI 建议</NTag>
              <NTag size="small" type="info" :bordered="false">{{ action.capability }} · {{ action.rate }}</NTag>
              <NTag size="small" :bordered="false">{{ action.status }}</NTag>
              <span class="ml-auto font-mono text-xs opacity-45">{{ action.id }}</span>
            </div>
            <div>
              <div class="mb-1 text-xs opacity-50">审批目标</div>
              <div v-for="target in action.targets" :key="target" class="font-mono text-sm">{{ target }}</div>
            </div>
            <div class="text-sm leading-6">{{ action.reason }}</div>
            <div class="font-mono text-xs opacity-45">证据：{{ action.evidence_refs.join(', ') }}</div>
            <div v-if="action.recon_run_id" class="text-xs opacity-60">
              扫描 ID：<span class="font-mono">{{ action.recon_run_id }}</span>（由扫描器执行并写回真实资产）
            </div>
            <NAlert v-if="action.error" type="error" :bordered="false">{{ action.error }}</NAlert>
            <div v-if="action.result_summary" class="rounded bg-gray-50 p-3 text-sm dark:bg-gray-800">
              扫描状态 {{ action.result_summary.status }}，本次扫描关联资产 {{ action.result_summary.asset_total }} 项。
              <div v-for="item in action.result_summary.assets.slice(0, 5)" :key="item.id" class="mt-1 font-mono text-xs opacity-60">
                {{ item.type }} · {{ item.value }}
              </div>
            </div>
            <div class="flex flex-wrap gap-2">
              <template v-if="action.status === 'proposed'">
                <NButton size="small" type="primary" :loading="deciding === action.id" @click="decide(action, true)">批准此 Action</NButton>
                <NButton size="small" :disabled="deciding === action.id" @click="decide(action, false)">拒绝</NButton>
              </template>
              <NButton
                v-if="action.status === 'running' && action.recon_run_id"
                size="small"
                type="error"
                ghost
                :loading="deciding === action.id"
                @click="stopAction(action)"
              >
                停止关联扫描
              </NButton>
            </div>
          </div>
        </NListItem>
      </NList>
      <NEmpty v-else description="本轮没有需要补测的明确覆盖缺口" />
    </NCard>

    <NCard size="small" :segmented="{ content: true }">
      <NTabs type="line" animated>
        <NTabPane name="insights" tab="AI 分析结果">
          <NSpin :show="listLoading">
            <NList v-if="insights.length" divided>
              <NListItem v-for="item in insights" :key="item.id">
                <div class="flex flex-col gap-2 py-2">
                  <div class="flex flex-wrap items-center gap-2">
                    <NTag size="small" type="warning" :bordered="false">AI 推断</NTag>
                    <NTag size="small" :bordered="false">{{ item.payload.service_name }}</NTag>
                    <NTag v-for="label in item.labels" :key="label" size="tiny" type="info" :bordered="false">{{ label }}</NTag>
                    <span class="ml-auto text-xs opacity-45">{{ formatDateTime(item.created_at) }}</span>
                  </div>
                  <div class="text-sm leading-6">{{ item.summary }}</div>
                  <div class="text-xs leading-5 opacity-55">{{ item.payload.rationale }}</div>
                  <div class="font-mono text-xs opacity-45">{{ item.evidence_refs.join(', ') }}</div>
                </div>
              </NListItem>
            </NList>
            <NEmpty v-else description="暂无 AI 分析结果" />
          </NSpin>
        </NTabPane>
        <NTabPane name="runs" tab="运行与 Token">
          <NDataTable :columns="runColumns" :data="runs" :loading="listLoading" :pagination="{ pageSize: 10 }" size="small" />
        </NTabPane>
      </NTabs>
    </NCard>
  </div>
</template>
