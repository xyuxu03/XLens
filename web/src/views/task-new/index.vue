<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchCreateBatch,
  fetchCreateDiscovery,
  fetchCreateScan,
  fetchListCustomPipelines,
  fetchListCustomPolicies,
  fetchListPolicies,
  fetchListProjects,
  fetchListStrategies
} from '@/service/api';
import { formatCount, formatNsDuration } from '@/utils/format';
import { customPolicyPreset, customPolicyRef, findCustomPolicy } from '@/components/custom/policy/model';

const route = useRoute();
const router = useRouter();

const projects = ref<Api.Project.Project[]>([]);
const strategies = ref<Api.Meta.StrategyInfo[]>([]);
const presets = ref<string[]>([]);
const customPipelines = ref<Api.Pipeline.Detail[]>([]);
const customPolicies = ref<Api.Policy.CustomPolicy[]>([]);
const customPoliciesLoading = ref(false);
const customPoliciesLoadedFor = ref('');
const customPoliciesLoadFailed = ref(false);
let customPolicySequence = 0;

const form = reactive({
  project_id: '',
  name: '',
  targetsText: '',
  /** source: 发现策略（默认）或自定义 Pipeline（ADR 0010） */
  source: 'strategy' as 'strategy' | 'pipeline',
  strategy: 'web',
  pipeline: '',
  preset: 'normal' as string
});

/** advanced panel (ADR 0009): zero values = strategy defaults */
const advanced = reactive({
  max_rounds: null as number | null,
  max_jobs_per_stage: null as number | null,
  tags: '' as string,
  severities: '' as string,
  brute: true as boolean,
  dast: false as boolean
});

const estimate = ref<Api.Policy.ExpansionEstimate | null>(null);
const creating = ref(false);
const confirmVisible = ref(false);

const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const presetOptions = computed(() => {
  const options = [
    ...presets.value.map(preset => ({ label: `内置 · ${preset}`, value: preset })),
    ...customPolicies.value.map(policy => ({
      label: `自定义 · ${policy.name}（${policy.preset}）`,
      value: customPolicyPreset(policy.id) as string
    }))
  ];
  if (customPolicyRef(form.preset) && !options.some(option => option.value === form.preset)) {
    options.push({ label: `自定义 · ${customPolicyRef(form.preset)}（未加载）`, value: form.preset });
  }
  return options;
});
const selectedCustomPolicy = computed(() => findCustomPolicy(customPolicies.value, form.preset));
const customPresetUnavailable = computed(
  () =>
    Boolean(customPolicyRef(form.preset)) &&
    customPoliciesLoadedFor.value === form.project_id &&
    !customPoliciesLoading.value &&
    !selectedCustomPolicy.value
);

const currentStrategy = computed(() => strategies.value.find(s => s.name === form.strategy));
const supportsBrute = computed(() => ['subdomain', 'web', 'full', 'vuln'].includes(form.strategy));
const hasAdvanced = computed(() => form.strategy === 'vuln' || supportsBrute.value);

const strategyMeta: Record<string, { icon: string; color: string }> = {
  subdomain: { icon: 'mdi:domain', color: '#3b82f6' },
  web: { icon: 'mdi:web', color: '#6366f1' },
  network: { icon: 'mdi:ip-network', color: '#16a34a' },
  full: { icon: 'mdi:radar', color: '#d97706' },
  tls: { icon: 'mdi:shield-key', color: '#0ea5e9' },
  vuln: { icon: 'mdi:shield-alert', color: '#dc2626' }
};

function smeta(name: string) {
  return strategyMeta[name] || { icon: 'mdi:radar', color: '#64748b' };
}

const customPipelineOptions = computed(() =>
  customPipelines.value.map(p => ({ label: p.pipeline.title || p.pipeline.name, value: p.pipeline.name }))
);

const targets = computed(() =>
  form.targetsText
    .split(/[\n,]+/)
    .map(s => s.trim())
    .filter(Boolean)
);
const canStart = computed(() => {
  if (!targets.value.length || !form.project_id) return false;
  if (form.source === 'pipeline' && !form.pipeline) return false;
  if (customPolicyRef(form.preset) && (!selectedCustomPolicy.value || customPoliciesLoading.value)) return false;
  return true;
});

/** apply project_id from query (project detail → new discovery) */
function applyQueryProject() {
  const q = route.query.project_id as string | undefined;
  if (q) form.project_id = q;
}

function applyQueryPreset() {
  const q = route.query.preset;
  if (typeof q !== 'string') return;
  if (presets.value.includes(q) || customPolicyRef(q)) form.preset = q;
}

async function loadCustomPolicies() {
  const currentProject = form.project_id;
  const sequence = ++customPolicySequence;
  customPoliciesLoadedFor.value = '';
  customPoliciesLoadFailed.value = false;
  customPolicies.value = [];
  if (!currentProject) {
    customPoliciesLoading.value = false;
    return;
  }
  customPoliciesLoading.value = true;
  const { data, error } = await fetchListCustomPolicies({ project_id: currentProject });
  if (sequence !== customPolicySequence || currentProject !== form.project_id) return;
  customPoliciesLoading.value = false;
  customPoliciesLoadedFor.value = currentProject;
  customPoliciesLoadFailed.value = Boolean(error);
  if (!error && data) customPolicies.value = data;
}

function handleProjectSelection() {
  if (customPolicyRef(form.preset)) form.preset = 'normal';
  void loadCustomPolicies();
}

onMounted(async () => {
  const [projRes, stratRes, polRes, pipeRes] = await Promise.all([
    fetchListProjects(),
    fetchListStrategies(),
    fetchListPolicies(),
    fetchListCustomPipelines()
  ]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
    applyQueryProject();
    if (!form.project_id && projRes.data.length) form.project_id = projRes.data[0].id;
  }
  if (!stratRes.error && stratRes.data) {
    strategies.value = stratRes.data.strategies;
    if (!strategies.value.some(s => s.name === form.strategy) && strategies.value.length) {
      form.strategy = strategies.value[0].name;
    }
  }
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!pipeRes.error && pipeRes.data) {
    customPipelines.value = pipeRes.data;
    if (pipeRes.data.length) form.pipeline = pipeRes.data[0].pipeline.name;
  }
  applyQueryPreset();
  await loadCustomPolicies();
});

watch(
  () => route.query.project_id,
  async () => {
    applyQueryProject();
    applyQueryPreset();
    await loadCustomPolicies();
  }
);
watch(() => route.query.preset, applyQueryPreset);

/** discovery params: only the fields the user actually set (zero = defaults) */
function buildParams(): Api.Meta.DiscoveryParams {
  const params: Api.Meta.DiscoveryParams = {};
  if (form.strategy === 'vuln' && advanced.max_rounds && advanced.max_rounds > 0)
    params.max_rounds = advanced.max_rounds;
  if (form.strategy === 'vuln' && advanced.max_jobs_per_stage && advanced.max_jobs_per_stage > 0)
    params.max_jobs_per_stage = advanced.max_jobs_per_stage;
  if (form.strategy === 'vuln' && advanced.tags.trim()) {
    params.tags = advanced.tags
      .split(/[,，\s]+/)
      .map(t => t.trim())
      .filter(Boolean);
  }
  if (form.strategy === 'vuln' && advanced.severities.trim()) {
    params.severities = advanced.severities
      .split(/[,，\s]+/)
      .map(s => s.trim().toLowerCase())
      .filter(Boolean);
  }
  if (supportsBrute.value && !advanced.brute) params.no_brute = true;
  if (form.strategy === 'vuln' && advanced.dast) params.dast = true;
  return params;
}

async function createDiscovery(confirm: boolean) {
  creating.value = true;
  // 多目标按目标拆成独立任务，与 ARL 的任务模型一致：单个目标失败/停止不影响其他目标。
  if (form.source === 'strategy' && targets.value.length > 1) {
    const { data, error } = await fetchCreateBatch({
      project_id: form.project_id,
      name: form.name,
      targets: targets.value,
      strategy: form.strategy,
      preset: form.preset as Api.Policy.PolicyPreset,
      params: buildParams(),
      confirm: true
    });
    creating.value = false;
    if (error) return;
    const started = data?.scans.length ?? 0;
    if (!started) {
      window.$message?.error('没有任务被创建，请检查目标是否有效');
      return;
    }
    window.$message?.success(`已拆分为 ${started} 个任务`);
    router.push(
      data?.batch?.id
        ? `/tasks?batch_id=${encodeURIComponent(data.batch.id)}`
        : '/tasks'
    );
    return;
  }
  const base = {
    project_id: form.project_id,
    name: form.name,
    targets: targets.value,
    preset: form.preset as Api.Policy.PolicyPreset,
    confirm
  };
  // 自定义 Pipeline（ADR 0010）走 create_scan；发现策略走 discoveries。
  const { data, error } =
    form.source === 'pipeline'
      ? await fetchCreateScan({ ...base, pipeline: form.pipeline })
      : await fetchCreateDiscovery({ ...base, strategy: form.strategy, params: buildParams() });
  creating.value = false;
  if (error) return;
  if (data?.requires_confirmation && !confirm) {
    estimate.value = data.estimate ?? estimate.value;
    confirmVisible.value = true;
    return;
  }
  if (data?.scan?.id) {
    window.$message?.success('任务已启动');
    router.push(`/scan-detail/${data.scan.id}`);
  }
}

function confirmAndCreate() {
  confirmVisible.value = false;
  createDiscovery(true);
}
</script>

<template>
  <div class="h-full p-4">
    <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1">
      <NGi>
        <NCard title="新建发现" :bordered="false" class="card-wrapper">
          <NSpace vertical :size="16">
            <NFormItem label="项目">
              <NSelect
                v-model:value="form.project_id"
                :options="projectOptions"
                placeholder="选择项目"
                @update:value="handleProjectSelection"
              />
            </NFormItem>
            <NFormItem label="名称">
              <NInput v-model:value="form.name" placeholder="发现任务名称" />
            </NFormItem>
            <NFormItem label="目标">
              <NInput
                v-model:value="form.targetsText"
                type="textarea"
                :rows="8"
                class="font-mono"
                placeholder="example.com&#10;api.example.com&#10;1.2.3.0/24"
              />
            </NFormItem>

            <!-- discovery strategy picker (ADR 0009) or custom pipeline (ADR 0010) -->
            <NFormItem label="来源">
              <NRadioGroup v-model:value="form.source" size="small">
                <NRadioButton value="strategy">发现策略</NRadioButton>
                <NRadioButton value="pipeline" :disabled="!customPipelines.length">自定义 Pipeline</NRadioButton>
              </NRadioGroup>
              <NButton
                v-if="form.source === 'pipeline'"
                text
                type="primary"
                size="tiny"
                class="ml-2"
                @click="router.push('/settings/pipelines')"
              >
                管理 Pipeline
              </NButton>
            </NFormItem>

            <NFormItem v-if="form.source === 'pipeline'" label="Pipeline">
              <NSelect
                v-model:value="form.pipeline"
                :options="customPipelineOptions"
                placeholder="选择自定义 Pipeline"
              />
            </NFormItem>

            <NFormItem v-else label="发现策略">
              <div class="grid w-full grid-cols-2 gap-2 md:grid-cols-3">
                <div
                  v-for="s in strategies"
                  :key="s.name"
                  class="cursor-pointer rounded-lg border p-3 transition-colors"
                  :class="
                    form.strategy === s.name
                      ? 'border-primary bg-primary/5'
                      : 'border-[rgba(128,128,128,0.2)] hover:border-[rgba(128,128,128,0.25)]'
                  "
                  @click="form.strategy = s.name"
                >
                  <div class="flex items-center gap-2">
                    <SvgIcon :icon="smeta(s.name).icon" class="text-lg" :style="{ color: smeta(s.name).color }" />
                    <span class="text-sm font-medium">{{ s.title }}</span>
                  </div>
                  <div class="mt-1 font-mono text-[10px] opacity-60">{{ s.name }}</div>
                </div>
              </div>
            </NFormItem>
            <NFormItem label="扫描策略">
              <div class="flex w-full items-center gap-2">
                <NSelect
                  v-model:value="form.preset"
                  :options="presetOptions"
                  :loading="customPoliciesLoading"
                  filterable
                  placeholder="内置 Preset 或当前项目的自定义策略"
                  class="flex-1"
                />
                <NButton size="small" @click="router.push('/policies')">管理策略</NButton>
              </div>
              <NAlert v-if="customPresetUnavailable" type="warning" size="small" class="mt-2">
                {{
                  customPoliciesLoadFailed
                    ? '当前项目的自定义策略加载失败，请重试或改用内置 Preset。'
                    : '未在当前项目找到该自定义策略，请重新选择，避免跨项目引用。'
                }}
              </NAlert>
            </NFormItem>

            <!-- advanced (collapsed by default): depth / budget / vuln tags -->
            <NCollapse v-if="form.source === 'strategy' && hasAdvanced">
              <NCollapseItem title="高级设置" name="advanced">
                <NGrid v-if="form.strategy === 'vuln'" :x-gap="12" cols="2">
                  <NGi>
                    <NFormItem label="扩展深度">
                      <NInputNumber
                        v-model:value="advanced.max_rounds"
                        :min="1"
                        :max="10"
                        :placeholder="`默认 ${currentStrategy?.defaults.max_rounds ?? '—'}`"
                        class="w-full"
                        clearable
                      />
                    </NFormItem>
                  </NGi>
                  <NGi>
                    <NFormItem label="作业预算">
                      <NInputNumber
                        v-model:value="advanced.max_jobs_per_stage"
                        :min="1"
                        :max="10000"
                        :placeholder="`默认 ${currentStrategy?.defaults.max_jobs_per_stage ?? '—'}`"
                        class="w-full"
                        clearable
                      />
                    </NFormItem>
                  </NGi>
                </NGrid>
                <NFormItem v-if="form.strategy === 'vuln'" label="模板 Tags">
                  <NInput
                    v-model:value="advanced.tags"
                    placeholder="默认精选：unauth, exposure, misconfig, default-login"
                  />
                </NFormItem>
                <NFormItem v-if="form.strategy === 'vuln'" label="严重度过滤">
                  <NInput
                    v-model:value="advanced.severities"
                    placeholder="例：critical, high；留空不过滤"
                  />
                </NFormItem>
                <NFormItem v-if="form.strategy === 'vuln'" label="DAST 深度检测">
                  <div class="flex items-center gap-3">
                    <NSwitch v-model:value="advanced.dast" size="small" />
                  </div>
                </NFormItem>
                <NFormItem v-if="supportsBrute" label="子域爆破">
                  <div class="flex items-center gap-3">
                    <NSwitch v-model:value="advanced.brute" size="small" />
                    <span class="text-xs opacity-60">{{ advanced.brute ? '开' : '关' }}</span>
                  </div>
                </NFormItem>
              </NCollapseItem>
            </NCollapse>

            <NButton type="primary" :loading="creating" :disabled="!canStart" @click="createDiscovery(false)">
              开始
            </NButton>
          </NSpace>
        </NCard>
      </NGi>
    </NGrid>

    <NModal v-model:show="confirmVisible" preset="dialog" type="warning" title="超出展开预算，确认继续？">
      <div v-if="estimate" class="text-sm opacity-70">
        <p>
          该发现任务将展开为
          <b class="tabular-nums">{{ formatCount(estimate.addresses) }}</b>
          个地址 /
          <b class="tabular-nums">{{ formatCount(estimate.targets) }}</b>
          个目标，预估时长
          <b>{{ formatNsDuration(estimate.est_duration) }}</b>
          。
        </p>
        <p v-if="estimate.reasons?.length" class="mt-2 text-xs opacity-70">{{ estimate.reasons.join('；') }}</p>
        <p class="mt-2 text-xs opacity-70">这是一个安全/法律约束的二次确认。</p>
      </div>
      <template #action>
        <NButton @click="confirmVisible = false">取消</NButton>
        <NButton type="primary" @click="confirmAndCreate">确认开始</NButton>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>
