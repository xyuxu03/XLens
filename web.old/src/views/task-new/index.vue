<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useMediaQuery } from '@vueuse/core';
import type { FormInst, FormRules } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchCreateBatch,
  fetchCreateDiscovery,
  fetchListPolicies,
  fetchListProjects,
  fetchListStrategies
} from '@/service/api';
import { formatCount, formatNsDuration } from '@/utils/format';
import { strategyMetaOf } from '@/constants/scan';
import PageHero from '@/components/custom/layout/page-hero.vue';
import SectionCard from '@/components/custom/ui/section-card.vue';

const route = useRoute();
const router = useRouter();

const projects = ref<Api.Project.Project[]>([]);
const strategies = ref<Api.Meta.StrategyInfo[]>([]);
const presets = ref<string[]>([]);

const form = reactive({
  project_id: '',
  name: '',
  targetsText: '',
  strategy: 'web',
  preset: 'normal' as string
});
const formRef = ref<FormInst | null>(null);
const isMobile = useMediaQuery('(max-width: 640px)');
const labelPlacement = computed<'top' | 'left'>(() => (isMobile.value ? 'top' : 'left'));
const rules: FormRules = {
  project_id: { required: true, message: '请选择项目', trigger: ['change', 'blur'] },
  targetsText: {
    required: true,
    trigger: ['blur', 'change'],
    validator: (_rule, value: string) => (value?.trim() ? true : new Error('请输入至少一个扫描目标'))
  }
};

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
const batchEstimates = ref<Record<string, Api.Scan.CreateScanResult>>({});
const confirmationEstimates = computed(() =>
  Object.entries(batchEstimates.value)
    .filter(([, result]) => result.requires_confirmation && result.estimate)
    .map(([target, result]) => ({ target, estimate: result.estimate! }))
);
const creating = ref(false);
const confirmVisible = ref(false);

const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const presetOptions = computed(() => presets.value.map(preset => ({ label: preset, value: preset })));
const strategyOptions = computed(() =>
  strategies.value.map(strategy => ({ label: `${strategy.title} (${strategy.name})`, value: strategy.name }))
);

const currentStrategy = computed(() => strategies.value.find(s => s.name === form.strategy));
const supportsBrute = computed(() => ['subdomain', 'web', 'full', 'vuln'].includes(form.strategy));
const hasAdvanced = computed(() => form.strategy === 'vuln' || supportsBrute.value);

const targets = computed(() =>
  form.targetsText
    .split(/[\n,]+/)
    .map(s => s.trim())
    .filter(Boolean)
);
/**
 * 项目范围是可选白名单：新建任务时自动带入，用户仍可修改。
 * 只在本字段为空或仍是上次自动带入值时覆盖，避免冲掉手输目标。
 */
const targetsFromProject = ref(false);
let autoTargetsText = '';
const selectedProjectScope = computed(() => {
  const project = projects.value.find(p => p.id === form.project_id);
  return project ? [...(project.scope_domains ?? []), ...(project.scope_cidrs ?? [])] : [];
});

function applyProjectScope() {
  const scope = selectedProjectScope.value;
  if (scope.length && (form.targetsText.trim() === '' || targetsFromProject.value)) {
    autoTargetsText = scope.join('\n');
    form.targetsText = autoTargetsText;
    targetsFromProject.value = true;
    return;
  }
  if (!scope.length && targetsFromProject.value) {
    form.targetsText = '';
    autoTargetsText = '';
    targetsFromProject.value = false;
  }
}

function clearPrefilledTargets() {
  form.targetsText = '';
  autoTargetsText = '';
  targetsFromProject.value = false;
}

watch(
  () => form.targetsText,
  value => {
    if (targetsFromProject.value && value !== autoTargetsText) targetsFromProject.value = false;
  }
);
watch(
  () => form.project_id,
  () => applyProjectScope()
);

/** apply project_id from query (project detail → new discovery) */
function applyQueryProject() {
  const q = route.query.project_id as string | undefined;
  if (q) form.project_id = q;
}

function applyQueryPreset() {
  const q = route.query.preset;
  if (typeof q !== 'string') return;
  if (presets.value.includes(q)) form.preset = q;
}

onMounted(async () => {
  const [projRes, stratRes, polRes] = await Promise.all([
    fetchListProjects(),
    fetchListStrategies(),
    fetchListPolicies()
  ]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
    applyQueryProject();
    if (!form.project_id && projRes.data.length) form.project_id = projRes.data[0].id;
    applyProjectScope();
  }
  if (!stratRes.error && stratRes.data) {
    strategies.value = stratRes.data.strategies;
    if (!strategies.value.some(s => s.name === form.strategy) && strategies.value.length) {
      form.strategy = strategies.value[0].name;
    }
  }
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  applyQueryPreset();
});

watch(
  () => route.query.project_id,
  () => {
    applyQueryProject();
    applyQueryPreset();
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
  if (!confirm) {
    estimate.value = null;
    batchEstimates.value = {};
  }
  // 多目标按目标拆成独立任务，与 ARL 的任务模型一致：单个目标失败/停止不影响其他目标。
  if (targets.value.length > 1) {
    const { data, error } = await fetchCreateBatch({
      project_id: form.project_id,
      name: form.name,
      targets: targets.value,
      strategy: form.strategy,
      preset: form.preset as Api.Policy.PolicyPreset,
      params: buildParams(),
      confirm
    });
    creating.value = false;
    if (error) return;
    if (data?.requires_confirmation && !confirm) {
      batchEstimates.value = data.estimates ?? {};
      confirmVisible.value = true;
      return;
    }
    const started = data?.scans.length ?? 0;
    if (!started) {
      window.$message?.error('没有任务被创建，请检查目标是否有效');
      return;
    }
    window.$message?.success(`已拆分为 ${started} 个任务`);
    router.push(data?.batch?.id ? `/tasks?batch_id=${encodeURIComponent(data.batch.id)}` : '/tasks');
    return;
  }
  const base = {
    project_id: form.project_id,
    name: form.name,
    targets: targets.value,
    preset: form.preset as Api.Policy.PolicyPreset,
    confirm
  };
  const { data, error } = await fetchCreateDiscovery({
    ...base,
    strategy: form.strategy,
    params: buildParams()
  });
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

async function submitForm() {
  try {
    await formRef.value?.validate();
  } catch {
    return;
  }
  await createDiscovery(false);
}

function confirmAndCreate() {
  confirmVisible.value = false;
  createDiscovery(true);
}
</script>

<template>
  <div class="h-full overflow-y-auto">
    <div class="mx-auto w-full max-w-1040px flex-col gap-16px px-2px pb-16px">
      <PageHero title="新建任务" description="选择项目与扫描策略，批量下发资产发现任务" icon="mdi:radar" />

      <SectionCard
        class="task-form w-full"
        title="任务配置"
        icon="mdi:tune-variant"
        description="填写目标并选择策略，高级选项可保持默认"
      >
        <NForm
          ref="formRef"
          :model="form"
          :rules="rules"
          :label-placement="labelPlacement"
          :label-width="isMobile ? undefined : 96"
          @submit.prevent="submitForm"
        >
          <div class="form-section">
            <div class="form-section__heading">基本信息</div>
            <NGrid :x-gap="16" :y-gap="12" cols="1 640:2">
              <NGi>
                <NFormItem label="项目" path="project_id">
                  <NSelect v-model:value="form.project_id" :options="projectOptions" placeholder="选择项目" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="任务名称" :show-feedback="false">
                  <NInput v-model:value="form.name" placeholder="发现任务名称（可选）" />
                </NFormItem>
              </NGi>
            </NGrid>
            <NFormItem label="目标" path="targetsText">
              <NInput
                v-model:value="form.targetsText"
                type="textarea"
                :autosize="{ minRows: 6, maxRows: 12 }"
                class="font-mono"
                placeholder="example.com&#10;api.example.com&#10;1.2.3.0/24"
              />
            </NFormItem>
            <div class="field-hint">
              <span>
                {{
                  targets.length
                    ? `将创建 ${targets.length} 个目标${targets.length > 1 ? '（拆分为独立任务）' : ''}`
                    : '每行一个目标，支持域名 / IP / CIDR'
                }}
              </span>
              <template v-if="targetsFromProject">
                <NTag size="tiny" :bordered="false" type="info">已带入项目范围</NTag>
                <NButton text size="tiny" @click="clearPrefilledTargets">清除</NButton>
              </template>
              <span v-else-if="selectedProjectScope.length">目标需在项目扫描范围约束内</span>
            </div>
          </div>

          <NDivider class="form-divider" />

          <div class="form-section">
            <div class="form-section__heading">扫描策略</div>
            <NGrid :x-gap="16" :y-gap="12" cols="1 640:2">
              <NGi>
                <NFormItem label="发现策略" :show-feedback="false">
                  <div class="w-full">
                    <NSelect v-model:value="form.strategy" :options="strategyOptions" placeholder="选择发现策略" />
                    <div v-if="currentStrategy" class="strategy-description">
                      <SvgIcon :icon="strategyMetaOf(currentStrategy.name).icon" />
                      <span>{{ currentStrategy.description }}</span>
                    </div>
                  </div>
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="规则预设" :show-feedback="false">
                  <NSelect v-model:value="form.preset" :options="presetOptions" filterable placeholder="选择规则预设" />
                </NFormItem>
              </NGi>
            </NGrid>
          </div>

          <NCollapse v-if="hasAdvanced" class="advanced-settings">
            <NCollapseItem title="高级设置（可选）" name="advanced">
              <div class="advanced-settings__body">
                <NGrid v-if="form.strategy === 'vuln'" :x-gap="16" :y-gap="12" cols="1 640:2">
                  <NGi>
                    <NFormItem label="扩展深度" :show-feedback="false">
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
                    <NFormItem label="作业预算" :show-feedback="false">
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
                <NFormItem v-if="form.strategy === 'vuln'" label="模板 Tags" :show-feedback="false">
                  <NInput
                    v-model:value="advanced.tags"
                    placeholder="默认精选：unauth, exposure, misconfig, default-login"
                  />
                </NFormItem>
                <NFormItem v-if="form.strategy === 'vuln'" label="严重度过滤" :show-feedback="false">
                  <NInput v-model:value="advanced.severities" placeholder="例：critical, high；留空不过滤" />
                </NFormItem>
                <div class="flex flex-wrap items-center gap-24px">
                  <NFormItem v-if="form.strategy === 'vuln'" label="DAST 深度检测" :show-feedback="false" class="!mb-0">
                    <NSwitch v-model:value="advanced.dast" size="small" />
                  </NFormItem>
                  <NFormItem v-if="supportsBrute" label="子域爆破" :show-feedback="false" class="!mb-0">
                    <div class="flex items-center gap-8px">
                      <NSwitch v-model:value="advanced.brute" size="small" />
                      <span class="text-xs text-secondary">{{ advanced.brute ? '开' : '关' }}</span>
                    </div>
                  </NFormItem>
                </div>
              </div>
            </NCollapseItem>
          </NCollapse>

          <div class="task-form__footer">
            <NButton @click="router.push('/tasks')">取消</NButton>
            <NButton type="primary" :loading="creating" attr-type="submit">
              <template #icon><SvgIcon icon="mdi:play" /></template>
              开始扫描
            </NButton>
          </div>
        </NForm>
      </SectionCard>
    </div>

    <NModal v-model:show="confirmVisible" preset="dialog" type="warning" title="超出展开预算，确认继续？">
      <div v-if="confirmationEstimates.length" class="text-sm text-secondary">
        <div v-for="item in confirmationEstimates" :key="item.target" class="mb-12px">
          <p class="font-mono break-all">{{ item.target }}</p>
          <p>
            将展开为
            <b class="tabular-nums">{{ formatCount(item.estimate.addresses) }}</b>
            个地址 /
            <b class="tabular-nums">{{ formatCount(item.estimate.targets) }}</b>
            个目标，预估时长
            <b>{{ formatNsDuration(item.estimate.est_duration) }}</b>
            。
          </p>
          <p v-if="item.estimate.reasons?.length" class="mt-2 text-xs">{{ item.estimate.reasons.join('；') }}</p>
        </div>
        <p class="mt-2 text-xs">确认后将按上述目标创建批次任务。这是一个安全/法律约束的二次确认。</p>
      </div>
      <div v-else-if="estimate" class="text-sm text-secondary">
        <p>
          该发现任务将展开为
          <b class="tabular-nums">{{ formatCount(estimate.addresses) }}</b>
          个地址 /
          <b class="tabular-nums">{{ formatCount(estimate.targets) }}</b>
          个目标，预估时长
          <b>{{ formatNsDuration(estimate.est_duration) }}</b>
          。
        </p>
        <p v-if="estimate.reasons?.length" class="mt-2 text-xs">{{ estimate.reasons.join('；') }}</p>
        <p class="mt-2 text-xs">这是一个安全/法律约束的二次确认。</p>
      </div>
      <template #action>
        <NButton @click="confirmVisible = false">取消</NButton>
        <NButton type="primary" @click="confirmAndCreate">确认开始</NButton>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.task-form {
  width: 100%;
}

.form-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.form-section__heading {
  color: var(--xl-text);
  font-size: 13px;
  font-weight: 600;
}

.field-hint {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-top: -4px;
  padding-left: 96px;
  color: var(--xl-text-tertiary);
  font-size: 12px;
}

.form-divider {
  margin: 18px 0;
}

.strategy-description {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin-top: 6px;
  color: var(--xl-text-secondary);
  font-size: 12px;
  line-height: 1.5;
}

.strategy-description svg {
  flex-shrink: 0;
  margin-top: 2px;
  color: rgb(var(--primary-color));
}

.advanced-settings {
  margin-top: 16px;
  border-top: 1px solid var(--xl-border);
}

.advanced-settings__body {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding-top: 16px;
}

.task-form__footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 18px;
  padding-top: 16px;
  border-top: 1px solid var(--xl-border);
}

@media (max-width: 640px) {
  .field-hint {
    padding-left: 0;
  }
}
</style>
