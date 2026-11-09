<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchCreateScan, fetchListCustomPolicies, fetchListPolicies, fetchListProjects } from '@/service/api';
import { SEVERITY_OPTIONS } from './catalog';
import { buildRiskCruiseRequest, splitFilterValues } from './asset-query';

const props = defineProps<{
  show: boolean;
  scope: 'global' | 'project' | 'scan';
  projectId?: string;
  dimensionLabel: string;
  selectedIds: string[];
  filteredCount: number;
  assetQuery: Api.Scan.AssetSelectionQuery;
}>();
const emit = defineEmits<{ (e: 'update:show', value: boolean): void }>();
const router = useRouter();

const visible = computed({
  get: () => props.show,
  set: value => emit('update:show', value)
});
const projects = ref<Api.Project.Project[]>([]);
const creating = ref(false);
const confirmVisible = ref(false);
const estimate = ref<Api.Policy.ExpansionEstimate | null>(null);
const range = ref<'selected' | 'filtered'>('filtered');
const tagsInput = ref('');
const form = reactive({
  name: '',
  project_id: '',
  preset: 'normal' as Api.Policy.PolicyPreset,
  severities: [] as string[]
});
const presetOptions = ref([
  { label: 'stealth', value: 'stealth' },
  { label: 'normal', value: 'normal' },
  { label: 'aggressive', value: 'aggressive' }
]);

const customPolicies = ref<Api.Policy.CustomPolicy[]>([]);
const allPresetOptions = computed(() => [
  ...presetOptions.value,
  ...customPolicies.value.map(policy => ({ label: `自定义 · ${policy.name}`, value: `custom:${policy.id}` }))
]);
watch(() => form.project_id, async projectId => {
  customPolicies.value = [];
  if (!projectId) return;
  const { data, error } = await fetchListCustomPolicies({ project_id: projectId });
  if (!error && data) customPolicies.value = data;
});

const projectOptions = computed(() => {
  const options = projects.value.map(project => ({ label: project.name, value: project.id }));
  if (form.project_id && !options.some(option => option.value === form.project_id)) {
    options.unshift({ label: form.project_id, value: form.project_id });
  }
  return options;
});
const projectLocked = computed(() => props.scope !== 'global');
const canSubmit = computed(() => {
  if (!form.project_id) return false;
  return range.value === 'selected' ? props.selectedIds.length > 0 : props.filteredCount > 0;
});

watch(
  () => props.show,
  show => {
    if (!show) return;
    form.name = `风险巡航-${props.dimensionLabel}`;
    form.project_id = props.projectId ?? '';
    form.preset = 'normal';
    form.severities = props.assetQuery.severity?.split(',').filter(Boolean) ?? [];
    tagsInput.value = '';
    range.value = props.selectedIds.length ? 'selected' : 'filtered';
    estimate.value = null;
    void fetchListProjects().then(({ data, error }) => {
      if (!error && data) projects.value = data;
    });
    void fetchListPolicies().then(({ data, error }) => {
      if (!error && data?.presets.length) {
        presetOptions.value = data.presets.map(preset => ({ label: preset, value: preset }));
      }
    });
  }
);

watch(
  () => props.selectedIds.length,
  count => {
    if (!count && range.value === 'selected') range.value = 'filtered';
  }
);

async function createRiskScan(confirm = false) {
  if (!canSubmit.value) return;
  creating.value = true;
  const payload = buildRiskCruiseRequest({
    projectId: form.project_id,
    name: form.name,
    preset: form.preset,
    tags: splitFilterValues(tagsInput.value),
    severities: form.severities,
    mode: range.value,
    assetIds: props.selectedIds,
    assetQuery: props.assetQuery,
    confirm
  });
  const { data, error } = await fetchCreateScan(payload);
  creating.value = false;
  if (error) {
    window.$message?.error('风险巡航创建失败');
    return;
  }
  if (data?.requires_confirmation && !confirm) {
    estimate.value = data.estimate ?? null;
    confirmVisible.value = true;
    return;
  }
  if (!data?.scan?.id) {
    window.$message?.error('风险巡航创建失败');
    return;
  }
  confirmVisible.value = false;
  visible.value = false;
  window.$message?.success(data.skipped?.length ? `任务已启动，跳过 ${data.skipped.length} 项` : '任务已启动');
  void router.push(`/scan-detail/${data.scan.id}`);
}
</script>

<template>
  <NModal
    v-model:show="visible"
    preset="card"
    title="风险巡航"
    size="small"
    style="width: 520px; max-width: calc(100vw - 32px)"
  >
    <NForm size="small" label-placement="top" :show-feedback="false">
      <NGrid :x-gap="12" :y-gap="8" cols="2">
        <NGi :span="2">
          <NFormItem label="任务名">
            <NInput v-model:value="form.name" placeholder="风险巡航任务" clearable />
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="资产组" required>
            <NSelect
              v-model:value="form.project_id"
              :options="projectOptions"
              :disabled="projectLocked"
              placeholder="必选"
              filterable
            />
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="Preset">
            <NSelect v-model:value="form.preset" :options="allPresetOptions" filterable />
          </NFormItem>
        </NGi>
        <NGi :span="2">
          <NFormItem label="范围">
            <NRadioGroup v-model:value="range" size="small">
              <NRadioButton v-if="selectedIds.length" value="selected">选中资产 {{ selectedIds.length }}</NRadioButton>
              <NRadioButton value="filtered" :disabled="!filteredCount">当前筛选 {{ filteredCount }}</NRadioButton>
            </NRadioGroup>
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="模板 tags">
            <NInput v-model:value="tagsInput" placeholder="cve, exposure" clearable />
          </NFormItem>
        </NGi>
        <NGi>
          <NFormItem label="扫描 severity">
            <NSelect
              v-model:value="form.severities"
              :options="SEVERITY_OPTIONS"
              multiple
              clearable
              :max-tag-count="2"
            />
          </NFormItem>
        </NGi>
      </NGrid>
    </NForm>
    <template #footer>
      <div class="flex justify-end gap-8px">
        <NButton size="small" @click="visible = false">取消</NButton>
        <NButton size="small" type="primary" :loading="creating" :disabled="!canSubmit" @click="createRiskScan(false)">
          开始巡航
        </NButton>
      </div>
    </template>
  </NModal>

  <NModal v-model:show="confirmVisible" preset="dialog" type="warning" title="确认开始风险巡航？">
    <div class="text-sm">预计 {{ estimate?.targets ?? 0 }} 个目标 / {{ estimate?.addresses ?? 0 }} 个地址。</div>
    <template #action>
      <NButton size="small" @click="confirmVisible = false">取消</NButton>
      <NButton size="small" type="primary" :loading="creating" @click="createRiskScan(true)">确认</NButton>
    </template>
  </NModal>
</template>
