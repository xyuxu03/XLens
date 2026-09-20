<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchListProjects,
  fetchListPipelines,
  fetchListPolicies,
  fetchParseTargets,
  fetchEstimateScan,
  fetchCreateScan
} from '@/service/api';
import { formatCount, formatNsDuration } from '@/utils/format';

const route = useRoute();
const router = useRouter();

const projects = ref<Api.Project.Project[]>([]);
const pipelines = ref<Api.Meta.PipelineInfo[]>([]);
const presets = ref<string[]>([]);

const form = ref({
  project_id: '',
  name: '',
  targetsText: '',
  pipeline: 'full_recon',
  preset: 'normal' as string
});

const parsePreview = ref<Api.Target.ParsePreview | null>(null);
const estimate = ref<Api.Policy.ExpansionEstimate | null>(null);
const skipped = ref<Api.Scan.Skipped[]>([]);
const estimating = ref(false);
const creating = ref(false);
const confirmVisible = ref(false);

const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const pipelineOptions = computed(() => pipelines.value.map(p => ({ label: p.name, value: p.name })));
const presetOptions = computed(() => presets.value.map(p => ({ label: p, value: p })));

const targets = computed(() => form.value.targetsText.split('\n').map(s => s.trim()).filter(Boolean));

const typeColor: Record<string, string> = {
  domain: 'text-blue-500',
  subdomain: 'text-blue-400',
  ip: 'text-green-500',
  ip_range: 'text-green-400',
  cidr: 'text-green-600',
  asn: 'text-purple-500',
  url: 'text-orange-500'
};

/** apply project_id from query (project detail → new scan) */
function applyQueryProject() {
  const q = route.query.project_id as string | undefined;
  if (q) form.value.project_id = q;
}

onMounted(async () => {
  const [projRes, pipeRes, polRes] = await Promise.all([fetchListProjects(), fetchListPipelines(), fetchListPolicies()]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
    applyQueryProject();
    if (!form.value.project_id && projRes.data.length) form.value.project_id = projRes.data[0].id;
  }
  if (!pipeRes.error && pipeRes.data) pipelines.value = pipeRes.data.pipelines;
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
});

watch(() => route.query.project_id, applyQueryProject);

async function preview() {
  if (!targets.value.length) return;
  const { data, error } = await fetchParseTargets(targets.value);
  if (!error && data) {
    parsePreview.value = data;
    skipped.value = data.skipped ?? [];
  }
}

async function estimateScan() {
  if (!targets.value.length || !form.value.project_id) return;
  estimating.value = true;
  const { data, error } = await fetchEstimateScan({
    project_id: form.value.project_id,
    name: form.value.name,
    targets: targets.value,
    preset: form.value.preset as Api.Policy.PolicyPreset,
    pipeline: form.value.pipeline
  });
  estimating.value = false;
  if (!error && data) {
    estimate.value = data.estimate ?? null;
    skipped.value = data.skipped ?? [];
  }
}

async function createScan(confirm: boolean) {
  creating.value = true;
  const { data, error } = await fetchCreateScan({
    project_id: form.value.project_id,
    name: form.value.name,
    targets: targets.value,
    preset: form.value.preset as Api.Policy.PolicyPreset,
    pipeline: form.value.pipeline,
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
    window.$message?.success('扫描已创建');
    router.push(`/tasks/detail/${data.scan.id}`);
  }
}

function confirmAndCreate() {
  confirmVisible.value = false;
  createScan(true);
}
</script>

<template>
  <div class="h-full p-4">
    <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 l:2">
      <NGi>
        <NCard title="新建扫描" :bordered="false" class="card-wrapper">
          <NSpace vertical :size="16">
            <NFormItem label="项目">
              <NSelect v-model:value="form.project_id" :options="projectOptions" placeholder="选择项目" />
            </NFormItem>
            <NFormItem label="名称（可选）">
              <NInput v-model:value="form.name" placeholder="扫描名称" />
            </NFormItem>
            <NFormItem label="目标（每行一个）">
              <NInput
                v-model:value="form.targetsText"
                type="textarea"
                :rows="10"
                class="font-mono"
                placeholder="demo.corp&#10;192.168.0.0/24&#10;AS64500&#10;https://demo.corp&#10;203.0.113.10"
              />
            </NFormItem>
            <NGrid :x-gap="16" cols="2">
              <NGi>
                <NFormItem label="Pipeline">
                  <NSelect v-model:value="form.pipeline" :options="pipelineOptions" />
                </NFormItem>
              </NGi>
              <NGi>
                <NFormItem label="策略 Preset">
                  <NSelect v-model:value="form.preset" :options="presetOptions" />
                </NFormItem>
              </NGi>
            </NGrid>
            <NSpace :size="12">
              <NButton size="small" :disabled="!targets.length" @click="preview">解析预览</NButton>
              <NButton size="small" :loading="estimating" :disabled="!targets.length || !form.project_id" @click="estimateScan">预估</NButton>
              <NButton type="primary" :loading="creating" :disabled="!targets.length || !form.project_id" @click="createScan(false)">创建扫描</NButton>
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
          该扫描将展开为 <b class="tabular-nums">{{ formatCount(estimate.addresses) }}</b> 个地址 /
          <b class="tabular-nums">{{ formatCount(estimate.targets) }}</b> 个目标，预估时长
          <b>{{ formatNsDuration(estimate.est_duration) }}</b>。
        </p>
        <p v-if="estimate.reasons?.length" class="mt-2 text-xs text-gray-500">{{ estimate.reasons.join('；') }}</p>
        <p class="mt-2 text-xs text-gray-500">这是一个安全/法律约束的二次确认（architecture §8.7）。</p>
      </div>
      <template #action>
        <NButton @click="confirmVisible = false">取消</NButton>
        <NButton type="primary" @click="confirmAndCreate">确认创建</NButton>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>
