<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchListProjects,
  fetchListPolicies,
  fetchListStrategies,
  fetchParseTargets,
  fetchEstimateScan,
  fetchCreateDiscovery
} from '@/service/api';
import { formatCount, formatNsDuration } from '@/utils/format';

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

/** advanced panel (ADR 0009): zero values = strategy defaults */
const advanced = reactive({
  max_rounds: null as number | null,
  max_jobs_per_stage: null as number | null,
  tags: '' as string
});

const parsePreview = ref<Api.Target.ParsePreview | null>(null);
const estimate = ref<Api.Policy.ExpansionEstimate | null>(null);
const skipped = ref<Api.Scan.Skipped[]>([]);
const estimating = ref(false);
const creating = ref(false);
const confirmVisible = ref(false);

const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const presetOptions = computed(() => presets.value.map(p => ({ label: p, value: p })));

const currentStrategy = computed(() => strategies.value.find(s => s.name === form.strategy));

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

const targets = computed(() => form.targetsText.split('\n').map(s => s.trim()).filter(Boolean));

const typeColor: Record<string, string> = {
  domain: 'text-blue-500',
  subdomain: 'text-blue-400',
  ip: 'text-green-500',
  ip_range: 'text-green-400',
  cidr: 'text-green-600',
  asn: 'text-purple-500',
  url: 'text-orange-500'
};

/** apply project_id from query (project detail → new discovery) */
function applyQueryProject() {
  const q = route.query.project_id as string | undefined;
  if (q) form.project_id = q;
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
  }
  if (!stratRes.error && stratRes.data) {
    strategies.value = stratRes.data.strategies;
    if (!strategies.value.some(s => s.name === form.strategy) && strategies.value.length) {
      form.strategy = strategies.value[0].name;
    }
  }
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
});

watch(() => route.query.project_id, applyQueryProject);

/** discovery params: only the fields the user actually set (zero = defaults) */
function buildParams(): Api.Meta.DiscoveryParams {
  const params: Api.Meta.DiscoveryParams = {};
  if (advanced.max_rounds && advanced.max_rounds > 0) params.max_rounds = advanced.max_rounds;
  if (advanced.max_jobs_per_stage && advanced.max_jobs_per_stage > 0)
    params.max_jobs_per_stage = advanced.max_jobs_per_stage;
  if (form.strategy === 'vuln' && advanced.tags.trim()) {
    params.tags = advanced.tags
      .split(/[,，\s]+/)
      .map(t => t.trim())
      .filter(Boolean);
  }
  return params;
}

async function preview() {
  if (!targets.value.length) return;
  const { data, error } = await fetchParseTargets(targets.value);
  if (!error && data) {
    parsePreview.value = data;
    skipped.value = data.skipped ?? [];
  }
}

async function estimateDiscovery() {
  if (!targets.value.length || !form.project_id) return;
  estimating.value = true;
  const { data, error } = await fetchEstimateScan({
    project_id: form.project_id,
    name: form.name,
    targets: targets.value,
    preset: form.preset as Api.Policy.PolicyPreset,
    strategy: form.strategy,
    params: buildParams()
  });
  estimating.value = false;
  if (!error && data) {
    estimate.value = data.estimate ?? null;
    skipped.value = data.skipped ?? [];
  }
}

async function createDiscovery(confirm: boolean) {
  creating.value = true;
  const { data, error } = await fetchCreateDiscovery({
    project_id: form.project_id,
    name: form.name,
    targets: targets.value,
    preset: form.preset as Api.Policy.PolicyPreset,
    strategy: form.strategy,
    params: buildParams(),
    confirm
  });
  creating.value = false;
  if (error) return;
  if (data?.requires_confirmation && !confirm) {
    estimate.value = data.estimate ?? estimate.value;
    skipped.value = data.skipped ?? skipped.value;
    confirmVisible.value = true;
    return;
  }
  if (data?.scan?.id) {
    window.$message?.success('发现任务已启动');
    router.push(`/tasks/detail/${data.scan.id}`);
  }
}

function confirmAndCreate() {
  confirmVisible.value = false;
  createDiscovery(true);
}
</script>

<template>
  <div class="h-full p-4">
    <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 l:2">
      <NGi>
        <NCard title="新建发现" :bordered="false" class="card-wrapper">
          <NSpace vertical :size="16">
            <NFormItem label="项目">
              <NSelect v-model:value="form.project_id" :options="projectOptions" placeholder="选择项目" />
            </NFormItem>
            <NFormItem label="名称（可选）">
              <NInput v-model:value="form.name" placeholder="发现任务名称" />
            </NFormItem>
            <NFormItem label="目标（每行一个）">
              <NInput
                v-model:value="form.targetsText"
                type="textarea"
                :rows="8"
                class="font-mono"
                placeholder="example.com&#10;api.example.com&#10;1.2.3.0/24"
              />
            </NFormItem>

            <!-- discovery strategy picker (ADR 0009): the only product concept -->
            <NFormItem label="发现策略">
              <div class="grid w-full grid-cols-2 gap-2 md:grid-cols-3">
                <div
                  v-for="s in strategies"
                  :key="s.name"
                  class="cursor-pointer rounded-lg border p-3 transition-colors"
                  :class="form.strategy === s.name ? 'border-primary bg-primary/5' : 'border-gray-200 hover:border-gray-300'"
                  @click="form.strategy = s.name"
                >
                  <div class="flex items-center gap-2">
                    <SvgIcon :icon="smeta(s.name).icon" class="text-lg" :style="{ color: smeta(s.name).color }" />
                    <span class="text-sm font-medium">{{ s.title }}</span>
                  </div>
                  <div class="mt-1 font-mono text-[10px] text-gray-400">{{ s.name }}</div>
                </div>
              </div>
            </NFormItem>
            <div v-if="currentStrategy" class="rounded-lg bg-gray-50 px-3 py-2 text-xs text-gray-500">
              {{ currentStrategy.description }}
            </div>

            <NFormItem label="速度档位">
              <NSelect v-model:value="form.preset" :options="presetOptions" class="w-40" />
            </NFormItem>

            <!-- advanced (collapsed by default): depth / budget / vuln tags -->
            <NCollapse>
              <NCollapseItem title="高级设置" name="advanced">
                <NGrid :x-gap="12" cols="2">
                  <NGi>
                    <NFormItem label="扩展深度（反馈轮次上限）">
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
                    <NFormItem label="作业预算（每阶段上限）">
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
                <NFormItem v-if="form.strategy === 'vuln'" label="nuclei 模板 tags（自选）">
                  <NInput
                    v-model:value="advanced.tags"
                    placeholder="默认精选：unauth, exposure, misconfig, default-login"
                  />
                </NFormItem>
              </NCollapseItem>
            </NCollapse>

            <NSpace :size="12">
              <NButton size="small" :disabled="!targets.length" @click="preview">解析预览</NButton>
              <NButton size="small" :loading="estimating" :disabled="!targets.length || !form.project_id" @click="estimateDiscovery">预估</NButton>
              <NButton type="primary" :loading="creating" :disabled="!targets.length || !form.project_id" @click="createDiscovery(false)">
                开始发现
              </NButton>
            </NSpace>
          </NSpace>
        </NCard>
      </NGi>

      <NGi>
        <NSpace vertical :size="16">
          <NCard title="解析预览" :bordered="false" class="card-wrapper">
            <div v-if="parsePreview">
              <div class="mb-2 flex items-baseline gap-2">
                <span class="text-2xl font-semibold tabular-nums">{{ parsePreview.count }}</span>
                <span class="text-sm text-gray-400">有效目标</span>
              </div>
              <div class="flex flex-wrap gap-2">
                <span v-for="(n, t) in parsePreview.by_type" :key="t" class="rounded bg-gray-100 px-2 py-0.5 text-xs">
                  <span class="font-mono" :class="typeColor[t]">{{ t }}</span>
                  <span class="ml-1 tabular-nums text-gray-500">{{ n }}</span>
                </span>
              </div>
            </div>
            <NEmpty v-else size="small" description="点击「解析预览」" />
            <template v-if="skipped.length">
              <NDivider class="my-3" />
              <div class="text-xs text-gray-500">跳过 {{ skipped.length }} 条（无效 / 域外）</div>
              <div class="mt-1 max-h-32 overflow-auto font-mono text-xs text-gray-400">
                <div v-for="s in skipped" :key="s.raw">{{ s.raw }} — {{ s.reason }}</div>
              </div>
            </template>
          </NCard>

          <NCard title="展开预估" :bordered="false" class="card-wrapper">
            <div v-if="estimate" class="grid grid-cols-2 gap-3">
              <div><div class="text-xs text-gray-400">目标数</div><div class="font-mono text-lg tabular-nums">{{ formatCount(estimate.targets) }}</div></div>
              <div><div class="text-xs text-gray-400">地址数</div><div class="font-mono text-lg tabular-nums">{{ formatCount(estimate.addresses) }}</div></div>
              <div><div class="text-xs text-gray-400">前缀数</div><div class="font-mono text-lg tabular-nums">{{ formatCount(estimate.prefixes) }}</div></div>
              <div><div class="text-xs text-gray-400">预估时长</div><div class="font-mono text-lg">{{ formatNsDuration(estimate.est_duration) }}</div></div>
              <div v-if="estimate.requires_asn" class="col-span-2"><NTag size="small" type="warning" :bordered="false">需要 ASN 展开</NTag></div>
              <div v-if="estimate.exceeds" class="col-span-2"><NTag size="small" type="error" :bordered="false">超出展开预算</NTag></div>
              <div v-if="estimate.reasons?.length" class="col-span-2 text-xs text-gray-500">{{ estimate.reasons.join('；') }}</div>
            </div>
            <NEmpty v-else size="small" description="点击「预估」" />
          </NCard>
        </NSpace>
      </NGi>
    </NGrid>

    <NModal v-model:show="confirmVisible" preset="dialog" type="warning" title="超出展开预算，确认继续？">
      <div v-if="estimate" class="text-sm text-gray-600">
        <p>
          该发现任务将展开为 <b class="tabular-nums">{{ formatCount(estimate.addresses) }}</b> 个地址 /
          <b class="tabular-nums">{{ formatCount(estimate.targets) }}</b> 个目标，预估时长
          <b>{{ formatNsDuration(estimate.est_duration) }}</b>。
        </p>
        <p v-if="estimate.reasons?.length" class="mt-2 text-xs text-gray-500">{{ estimate.reasons.join('；') }}</p>
        <p class="mt-2 text-xs text-gray-500">这是一个安全/法律约束的二次确认。</p>
      </div>
      <template #action>
        <NButton @click="confirmVisible = false">取消</NButton>
        <NButton type="primary" @click="confirmAndCreate">确认开始</NButton>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>
