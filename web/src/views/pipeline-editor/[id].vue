<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue';
import { VueFlow, MarkerType } from '@vue-flow/core';
import type { Edge, Node } from '@vue-flow/core';
import { Background } from '@vue-flow/background';
import { Controls } from '@vue-flow/controls';
import dagre from 'dagre';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchCreateScan,
  fetchCreateCustomPipeline,
  fetchExportPipelineYAML,
  fetchGetCapabilities,
  fetchGetCustomPipeline,
  fetchListConverters,
  fetchListProjects,
  fetchUpdateCustomPipeline,
  fetchValidatePipeline
} from '@/service/api';

import '@vue-flow/core/dist/style.css';
import '@vue-flow/core/dist/theme-default.css';
import '@vue-flow/controls/dist/style.css';

const route = useRoute();
const router = useRouter();
const isNew = computed(() => String(route.params.id) === 'new');
const refId = computed(() => String(route.params.id));

const spec = ref<Api.Pipeline.Spec>({
  schema_version: 1,
  name: '',
  title: '',
  description: '',
  stages: []
});
const capabilities = ref<Api.Meta.CapabilityInfo[]>([]);
const converters = ref<Api.Pipeline.ConverterInfo[]>([]);
const diagnostics = ref<Api.Pipeline.Diagnostic[]>([]);
const selected = ref('');
const saving = ref(false);
const validating = ref(false);
const projects = ref<Api.Project.Project[]>([]);

const nodes = ref<Node[]>([]);
const edges = ref<Edge[]>([]);

// ----- registry helpers ----------------------------------------------------

const B = 'target_set';

function capInfo(name: string) {
  return capabilities.value.find(c => c.name === name);
}

/** capability → accent color + glyph (Dify-style node badge) */
const CAP_STYLE: Record<string, { color: string; icon: string }> = {
  target_set: { color: '#10b981', icon: 'mdi:target' },
  subdomain: { color: '#06b6d4', icon: 'mdi:web' },
  asn_resolve: { color: '#8b5cf6', icon: 'mdi:earth' },
  resolve: { color: '#3b82f6', icon: 'mdi:dns' },
  port_scan: { color: '#2563eb', icon: 'mdi:lan' },
  http_probe: { color: '#6366f1', icon: 'mdi:link-variant' },
  tls_inspect: { color: '#7c3aed', icon: 'mdi:lock-check' },
  crawl: { color: '#4f46e5', icon: 'mdi:spider-web' },
  api_extract: { color: '#0891b2', icon: 'mdi:api' },
  generate: { color: '#f59e0b', icon: 'mdi:creation' },
  service_fingerprint: { color: '#22c55e', icon: 'mdi:fingerprint' },
  vuln_scan: { color: '#ef4444', icon: 'mdi:bug-check-outline' }
};

function capStyle(name: string) {
  return CAP_STYLE[name] || { color: '#94a3b8', icon: 'mdi:cog' };
}

/** record kind a source produces (for converter filtering) */
function sourceKind(from: string): string {
  if (from === B) return 'targets';
  const st = spec.value.stages.find(s => s.name === from);
  if (!st) return '';
  return capInfo(st.capability)?.output || '';
}

function converterOptions(stage: Api.Pipeline.StageSpec) {
  const to = capInfo(stage.capability)?.input || '';
  return converters.value.filter(c => c.to === to);
}

function edgeLabel(inp: Api.Pipeline.InputEdge, stage: Api.Pipeline.StageSpec): string {
  if (inp.convert) return inp.convert;
  const from = sourceKind(inp.from);
  const to = capInfo(stage.capability)?.input || '';
  return from && from === to ? 'identity' : 'auto';
}

// ----- graph build + dagre layout -----------------------------------------

function errorForStage(name: string): string {
  const d = diagnostics.value.find(x => x.severity === 'error' && x.stage === name);
  return d ? `${d.field}: ${d.message}` : '';
}

function rebuildGraph() {
  const ns: Node[] = [];
  const hasTargetSet = spec.value.stages.some(s => (s.inputs || []).some(i => i.from === B));
  if (hasTargetSet) {
    ns.push({ id: B, type: 'stage', position: { x: 0, y: 0 }, data: { kind: 'target' } });
  }
  for (const st of spec.value.stages) {
    ns.push({ id: st.name, type: 'stage', position: { x: 0, y: 0 }, data: { kind: 'stage', stage: st, error: errorForStage(st.name) } });
  }
  const es: Edge[] = [];
  for (const st of spec.value.stages) {
    for (const inp of st.inputs || []) {
      es.push({
        id: `${inp.from}->${st.name}`,
        source: inp.from,
        target: st.name,
        type: 'smoothstep',
        animated: !!inp.feedback,
        label: edgeLabel(inp, st),
        labelStyle: { fontSize: '10px', fill: '#94a3b8' },
        markerEnd: MarkerType.ArrowClosed,
        style: inp.feedback ? { strokeDasharray: '5 5' } : undefined
      });
    }
  }
  nodes.value = ns;
  edges.value = es;
  nextTick(layout);
}

function layout() {
  const g = new dagre.graphlib.Graph();
  g.setDefaultEdgeLabel(() => ({}));
  g.setGraph({ rankdir: 'LR', nodesep: 32, ranksep: 90, marginx: 20, marginy: 20 });
  for (const n of nodes.value) g.setNode(n.id, { width: 190, height: 66 });
  for (const e of edges.value) g.setEdge(e.source, e.target);
  dagre.layout(g);
  const laid: Node[] = [];
  for (const n of nodes.value) {
    const p = g.node(n.id);
    // Rebuild explicitly (no spread) to avoid a vue-flow Node type blow-up.
    laid.push({
      id: n.id,
      type: n.type,
      data: n.data,
      position: { x: p.x - 95, y: p.y - 33 },
      label: n.label,
      class: n.class,
      style: n.style
    } as Node);
  }
  nodes.value = laid;
}

function onNodeClick(e: { node: Node }) {
  if (e.node.id === B) return;
  selected.value = e.node.id;
}

const selectedStage = computed(() => spec.value.stages.find(s => s.name === selected.value));

// ----- stage editing -------------------------------------------------------

function addStage(capName: string) {
  const info = capInfo(capName);
  if (!info) return;
  let n = 1;
  while (spec.value.stages.some(s => s.name === `${capName}_${n}`)) n++;
  const name = `${capName}_${n}`;
  const inputs: Api.Pipeline.InputEdge[] = [];
  if (info.input === 'targets') {
    inputs.push({ from: B });
  } else {
    const prev = [...spec.value.stages].reverse().find(s => capInfo(s.capability)?.output === info.input);
    inputs.push({ from: prev ? prev.name : B });
  }
  spec.value.stages.push({ name, capability: capName, inputs, optional: false, on_failure: 'abort' });
  selected.value = name;
  rebuildGraph();
  validate();
}

function removeStage(name: string) {
  spec.value.stages = spec.value.stages.filter(s => s.name !== name);
  for (const st of spec.value.stages) {
    st.inputs = (st.inputs || []).filter(i => i.from !== name);
  }
  if (selected.value === name) selected.value = '';
  rebuildGraph();
  validate();
}

function renameStage(stage: Api.Pipeline.StageSpec, newName: string) {
  const old = stage.name;
  if (!newName || newName === old || spec.value.stages.some(s => s.name === newName)) return;
  stage.name = newName;
  for (const st of spec.value.stages) {
    for (const i of st.inputs || []) if (i.from === old) i.from = newName;
    if (st.feedback) continue;
  }
  if (selected.value === old) selected.value = newName;
  rebuildGraph();
}

function addInput(stage: Api.Pipeline.StageSpec) {
  stage.inputs = stage.inputs || [];
  const candidates = [B, ...spec.value.stages.filter(s => s.name !== stage.name).map(s => s.name)];
  stage.inputs.push({ from: candidates[0] || B, feedback: false });
  validate();
}

function removeInput(stage: Api.Pipeline.StageSpec, idx: number) {
  stage.inputs.splice(idx, 1);
  rebuildGraph();
  validate();
}

/** option controls bind to stage.options[name], clearing on default */
function getOpt(stage: Api.Pipeline.StageSpec, key: string) {
  return stage.options?.[key];
}
function setOpt(stage: Api.Pipeline.StageSpec, key: string, value: unknown) {
  const next: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(stage.options || {})) {
    if (k !== key) next[k] = v;
  }
  if (value !== undefined && value !== null && value !== '') next[key] = value;
  stage.options = Object.keys(next).length ? next : undefined;
}

function getExec(stage: Api.Pipeline.StageSpec, key: keyof Api.Pipeline.ExecutionOverride) {
  return stage.execution?.[key];
}
function setExec(stage: Api.Pipeline.StageSpec, key: keyof Api.Pipeline.ExecutionOverride, value: unknown) {
  const next: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(stage.execution || {})) {
    if (k !== key) next[k] = v;
  }
  if (value !== undefined && value !== null && value !== '') next[key] = value;
  stage.execution = Object.keys(next).length ? (next as Api.Pipeline.ExecutionOverride) : undefined;
}

// ----- validate / save / export / run -------------------------------------

async function validate() {
  validating.value = true;
  const { data, error } = await fetchValidatePipeline(cleanSpec());
  if (error) {
    diagnostics.value = [{ severity: 'error', code: 'transport', message: String((error as { msg?: string }).msg || '校验失败') }];
  } else if (data) {
    diagnostics.value = data.diagnostics || [];
  }
  validating.value = false;
  rebuildGraph();
}

function cleanSpec(): Api.Pipeline.Spec {
  const s: Api.Pipeline.Spec = {
    schema_version: 1,
    name: spec.value.name,
    title: spec.value.title || undefined,
    description: spec.value.description || undefined,
    stages: spec.value.stages.map(st => {
      const out: Api.Pipeline.StageSpec = {
        name: st.name,
        capability: st.capability,
        inputs: (st.inputs || []).map(i => ({ from: i.from, convert: i.convert || undefined, feedback: i.feedback || undefined })),
        optional: st.optional || undefined,
        on_failure: st.on_failure || undefined,
        batch: st.batch || undefined
      };
      if (st.feedback && st.feedback.enabled) out.feedback = st.feedback;
      if (st.options && Object.keys(st.options).length) out.options = st.options;
      if (st.execution && Object.keys(st.execution).length) out.execution = st.execution;
      return out;
    })
  };
  return s;
}

async function save() {
  if (!spec.value.name) {
    window.$message?.error('请填写 pipeline 名称');
    return;
  }
  await validate();
  if (diagnostics.value.some(d => d.severity === 'error')) {
    window.$message?.error('校验未通过，请先修正诊断');
    return;
  }
  saving.value = true;
  const payload: Api.Pipeline.Request = { spec: cleanSpec() };
  const { data, error } = isNew.value
    ? await fetchCreateCustomPipeline(payload)
    : await fetchUpdateCustomPipeline(refId.value, payload);
  saving.value = false;
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '保存失败'));
    return;
  }
  window.$message?.success('已保存');
  if (isNew.value && data) {
    router.replace(`/pipeline-editor/${data.pipeline.seq}`);
    spec.value = data.pipeline.spec;
    rebuildGraph();
  }
}

async function exportYAML() {
  if (isNew.value) {
    window.$message?.warning('请先保存后再导出');
    return;
  }
  try {
    const yaml = await fetchExportPipelineYAML(refId.value);
    const blob = new Blob([yaml], { type: 'application/yaml' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${spec.value.name}.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  } catch (e) {
    window.$message?.error((e as Error).message);
  }
}

const runModal = ref(false);
const runProject = ref('');
const runTargets = ref('');
const runPreset = ref<'stealth' | 'normal' | 'aggressive' | 'custom'>('normal');
const estimate = ref<Api.Scan.CreateScanResult | null>(null);

function openRun() {
  estimate.value = null;
  runModal.value = true;
}

async function doRun(confirm: boolean) {
  const targets = runTargets.value.split('\n').map(t => t.trim()).filter(Boolean);
  if (!runProject.value || !targets.length) {
    window.$message?.error('请选择项目并填写目标');
    return;
  }
  const { data, error } = await fetchCreateScan({
    project_id: runProject.value,
    pipeline: spec.value.name,
    targets,
    preset: runPreset.value,
    confirm
  });
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '创建失败'));
    return;
  }
  if (data?.requires_confirmation && !confirm) {
    estimate.value = data;
    return;
  }
  window.$message?.success('扫描已创建');
  runModal.value = false;
  if (data?.scan) router.push(`/tasks/detail/${data.scan.id}`);
}

// ----- init ----------------------------------------------------------------

onMounted(async () => {
  const [capRes, convRes, projRes] = await Promise.all([
    fetchGetCapabilities(),
    fetchListConverters(),
    fetchListProjects()
  ]);
  if (!capRes.error && capRes.data) capabilities.value = capRes.data.capabilities.filter(c => c.phase === 1 && c.name !== 'oob');
  if (!convRes.error && convRes.data) converters.value = convRes.data.converters;
  if (!projRes.error && projRes.data) projects.value = projRes.data;

  if (!isNew.value) {
    const { data, error } = await fetchGetCustomPipeline(refId.value);
    if (!error && data) {
      spec.value = data.pipeline.spec;
      diagnostics.value = data.compiled.diagnostics || [];
      selected.value = spec.value.stages[0]?.name || '';
    }
  }
  rebuildGraph();
});

const errorList = computed(() => diagnostics.value.filter(d => d.severity === 'error'));
</script>

<template>
  <div class="h-full flex flex-col overflow-hidden">
    <!-- toolbar -->
    <div class="flex items-center justify-between border-b border-[rgba(128,128,128,0.15)] px-4 py-2">
      <div class="flex items-center gap-2">
        <NButton size="small" quaternary @click="router.push('/settings/pipelines')">
          <template #icon><SvgIcon icon="mdi:arrow-left" /></template>
          返回
        </NButton>
        <NInput v-model:value="spec.name" size="small" placeholder="pipeline 名称（唯一）" style="width: 220px" />
        <NInput v-model:value="spec.title" size="small" placeholder="标题（可选）" style="width: 200px" />
      </div>
      <NSpace :size="8">
        <NTag v-if="errorList.length" type="error" size="small">{{ errorList.length }} 个错误</NTag>
        <NTag v-else type="success" size="small">校验通过</NTag>
        <NButton size="small" :loading="validating" @click="validate">校验</NButton>
        <NButton size="small" @click="openRun">运行</NButton>
        <NButton size="small" @click="exportYAML">导出 YAML</NButton>
        <NButton type="primary" :loading="saving" @click="save">保存</NButton>
      </NSpace>
    </div>

    <div class="min-h-0 flex flex-1">
      <!-- capability palette -->
      <div class="w-52 shrink-0 overflow-y-auto border-r border-[rgba(128,128,128,0.15)] bg-gray-50/70 p-2">
        <div class="mb-2 px-1 text-xs font-medium opacity-60">能力（点击添加）</div>
        <div
          v-for="c in capabilities"
          :key="c.name"
          class="mb-1 cursor-pointer rounded-lg border border-transparent bg-white px-2 py-1.5 shadow-xs transition-all hover:-translate-y-px hover:border-primary/40 hover:shadow-sm"
          @click="addStage(c.name)"
        >
          <div class="flex items-center gap-1.5">
            <span
              class="flex h-5 w-5 shrink-0 items-center justify-center rounded"
              :style="{ background: `${capStyle(c.name).color}1a`, color: capStyle(c.name).color }"
            >
              <SvgIcon :icon="capStyle(c.name).icon" class="text-11px" />
            </span>
            <span class="truncate font-mono text-xs font-medium">{{ c.name }}</span>
          </div>
          <div class="mt-0.5 pl-6 text-[10px] opacity-60">{{ c.input }} → {{ c.output || '终' }}</div>
        </div>
      </div>

      <!-- flow canvas -->
      <div class="relative min-w-0 flex-1 bg-[#f2f4f9]">
        <VueFlow
          :nodes="nodes"
          :edges="edges"
          fit-view-on-init
          :min-zoom="0.2"
          :max-zoom="1.5"
          @node-click="onNodeClick"
        >
          <template #node-stage="{ data }">
            <div
              class="group rounded-xl border-2 bg-white pb-2.5 shadow-sm transition-all hover:shadow-md"
              :class="[
                data.kind === 'target' ? 'border-emerald-300' : selected === data.stage?.name ? 'border-primary shadow-md ring-2 ring-primary/15' : 'border-[rgba(128,128,128,0.2)]',
                data.error ? '!border-red-400' : ''
              ]"
              style="width: 184px"
            >
              <template v-if="data.kind === 'target'">
                <div class="flex items-center gap-1.5 px-2.5 pt-2.5">
                  <span class="flex h-6 w-6 items-center justify-center rounded-md text-white" style="background: #10b981">
                    <SvgIcon icon="mdi:target" class="text-sm" />
                  </span>
                  <div class="min-w-0">
                    <div class="truncate font-mono text-xs font-medium text-emerald-700">target_set</div>
                    <div class="text-[10px] opacity-60">扫描目标集</div>
                  </div>
                </div>
              </template>
              <template v-else>
                <div class="flex items-center gap-1.5 px-2.5 pt-2.5">
                  <span
                    class="flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-white"
                    :style="{ background: capStyle(data.stage.capability).color }"
                  >
                    <SvgIcon :icon="capStyle(data.stage.capability).icon" class="text-sm" />
                  </span>
                  <div class="min-w-0 flex-1">
                    <div class="flex items-center justify-between gap-1">
                      <span class="truncate font-mono text-xs font-medium">{{ data.stage.name }}</span>
                      <NTag v-if="data.stage.optional" size="tiny" :bordered="false">可选</NTag>
                    </div>
                    <div class="truncate text-[10px] opacity-70">{{ data.stage.capability }}</div>
                  </div>
                </div>
                <div v-if="data.stage.feedback?.enabled" class="px-2.5 text-[10px] text-blue-500">
                  反馈 ×{{ data.stage.feedback.max_rounds || '∞' }}
                </div>
                <div v-if="data.error" class="truncate px-2.5 pt-0.5 text-[10px] text-red-500" :title="data.error">{{ data.error }}</div>
              </template>
            </div>
          </template>
          <Background :gap="[14, 14]" :size="1.6" pattern-color="#d5dbe7" />
          <Controls />
        </VueFlow>
      </div>

      <!-- property panel -->
      <div class="w-80 shrink-0 overflow-y-auto border-l border-[rgba(128,128,128,0.15)] bg-gray-50/70 p-3">
        <NEmpty v-if="!selectedStage" size="small" description="点击节点编辑属性" />
        <template v-else>
          <div class="mb-2 flex items-center justify-between">
            <span class="font-mono text-sm font-medium">{{ selectedStage.name }}</span>
            <NButton size="tiny" type="error" quaternary @click="removeStage(selectedStage.name)">删除阶段</NButton>
          </div>

          <NForm label-placement="top" :show-feedback="false" size="small">
            <NFormItem label="名称">
              <NInput :value="selectedStage.name" @update:value="v => renameStage(selectedStage!, v)" />
            </NFormItem>
            <NFormItem label="能力">
              <NInput :value="selectedStage.capability" disabled  size="small" />
            </NFormItem>
            <NFormItem label="可选">
              <NSwitch v-model:value="selectedStage.optional" />
            </NFormItem>
            <NFormItem label="失败策略">
              <NSelect
                v-model:value="selectedStage.on_failure"
                :options="[{ label: '中止(abort)', value: 'abort' }, { label: '继续(continue)', value: 'continue' }]"
              />
            </NFormItem>
            <NFormItem label="批大小">
              <NInputNumber v-model:value="selectedStage.batch" :min="0" placeholder="默认" style="width: 100%" />
            </NFormItem>
          </NForm>

          <!-- inputs -->
          <NDivider title-placement="left" class="!my-2">输入边</NDivider>
          <div v-for="(inp, idx) in selectedStage.inputs" :key="idx" class="mb-2 rounded border border-[rgba(128,128,128,0.15)] p-2">
            <div class="flex items-center gap-1">
              <NSelect
                v-model:value="inp.from"
                size="small"
                :options="[B, ...spec.stages.filter(s => s.name !== selectedStage!.name).map(s => s.name)].map(x => ({ label: x, value: x }))"
                @update:value="() => validate()"
              />
              <NButton size="tiny" quaternary type="error" @click="removeInput(selectedStage!, idx)">×</NButton>
            </div>
            <div class="mt-1">
              <NSelect
                v-model:value="inp.convert"
                size="small"
                clearable
                placeholder="converter（留空自动推断）"
                :options="converterOptions(selectedStage!).map(c => ({ label: c.name, value: c.name }))"
                @update:value="() => validate()"
              />
            </div>
            <div class="mt-1 flex items-center gap-2 text-xs">
              <NSwitch v-model:value="inp.feedback" size="small" @update:value="rebuildGraph" />
              <span class="opacity-70">反馈边</span>
            </div>
          </div>
          <NButton size="tiny" dashed block @click="addInput(selectedStage!)">+ 添加输入</NButton>

          <!-- feedback policy -->
          <NDivider title-placement="left" class="!my-2">反馈策略</NDivider>
          <div class="flex items-center gap-2">
            <NSwitch
              :value="selectedStage.feedback?.enabled || false"
              @update:value="(v: boolean) => (selectedStage!.feedback = v ? { enabled: true, max_rounds: 2, budget: 1000 } : undefined)"
            />
            <span class="text-xs">启用反馈循环</span>
          </div>
          <template v-if="selectedStage.feedback?.enabled">
            <NForm label-placement="top" :show-feedback="false" size="small" class="mt-2">
              <NFormItem label="最大轮次">
                <NInputNumber v-model:value="selectedStage.feedback!.max_rounds" :min="0" style="width: 100%" />
              </NFormItem>
              <NFormItem label="预算">
                <NInputNumber v-model:value="selectedStage.feedback!.budget" :min="0" style="width: 100%" />
              </NFormItem>
            </NForm>
          </template>

          <!-- options -->
          <NDivider title-placement="left" class="!my-2">能力选项</NDivider>
          <NEmpty v-if="!capInfo(selectedStage.capability)?.options?.length" size="tiny" description="无可覆盖选项" />
          <NForm v-else label-placement="top" :show-feedback="false" size="small">
            <NFormItem v-for="opt in capInfo(selectedStage.capability)!.options" :key="opt.name" :label="opt.name">
              <NSwitch
                v-if="opt.kind === 'bool'"
                :value="!!getOpt(selectedStage!, opt.name)"
                @update:value="(v: string) => setOpt(selectedStage!, opt.name, v || undefined)"
              />
              <NInputNumber
                v-else-if="opt.kind === 'int' || opt.kind === 'number'"
                :value="(getOpt(selectedStage!, opt.name) as number | undefined)"
                style="width: 100%"
                @update:value="(v: number | null) => setOpt(selectedStage!, opt.name, v ?? undefined)"
              />
              <NDynamicTags
                v-else-if="opt.kind === 'strings'"
                :value="(getOpt(selectedStage!, opt.name) as string[] | undefined) || []"
                @update:value="(v: string[]) => setOpt(selectedStage!, opt.name, v.length ? v : undefined)"
              />
              <NInput
                v-else
                :value="(getOpt(selectedStage!, opt.name) as string | undefined)"
                :placeholder="opt.desc"
                @update:value="(v: string) => setOpt(selectedStage!, opt.name, v || undefined)"
              />
            </NFormItem>
          </NForm>

          <!-- execution -->
          <NDivider title-placement="left" class="!my-2">执行覆盖</NDivider>
          <NForm label-placement="top" :show-feedback="false" size="small">
            <NFormItem label="并发">
              <NInputNumber :value="getExec(selectedStage!, 'concurrency') as number" :min="0" style="width: 100%" @update:value="(v: number | null) => setExec(selectedStage!, 'concurrency', v ?? undefined)" />
            </NFormItem>
            <NFormItem label="超时">
              <NInput :value="getExec(selectedStage!, 'timeout') as string" placeholder="如 5m" @update:value="(v: string) => setExec(selectedStage!, 'timeout', v || undefined)" />
            </NFormItem>
            <NFormItem label="重试">
              <NInputNumber :value="getExec(selectedStage!, 'retry') as number" :min="0" style="width: 100%" @update:value="(v: number | null) => setExec(selectedStage!, 'retry', v ?? undefined)" />
            </NFormItem>
          </NForm>
        </template>

        <!-- diagnostics -->
        <template v-if="diagnostics.length">
          <NDivider title-placement="left" class="!my-2">诊断</NDivider>
          <div v-for="(d, i) in diagnostics" :key="i" class="mb-1 rounded border-l-2 pl-2 text-xs" :class="d.severity === 'error' ? 'border-red-400' : 'border-amber-400'">
            <div class="font-medium">{{ d.stage ? `${d.stage} · ` : '' }}{{ d.field || d.code }}</div>
            <div class="opacity-70">{{ d.message }}</div>
            <div v-if="d.candidates?.length" class="opacity-60">候选：{{ d.candidates.join(', ') }}</div>
          </div>
        </template>
      </div>
    </div>

    <!-- run modal -->
    <NModal v-model:show="runModal" preset="card" title="运行 Pipeline" style="width: 560px">
      <NForm label-placement="top" size="small":show-feedback="false">>
        <NFormItem label="项目">
          <NSelect v-model:value="runProject" :options="projects.map(p => ({ label: p.name, value: p.id }))" placeholder="选择项目" />
        </NFormItem>
        <NFormItem label="目标（每行一个）">
          <NInput v-model:value="runTargets" type="textarea" :rows="5" placeholder="example.com&#10;1.2.3.0/24"  size="small" />
        </NFormItem>
        <NFormItem label="速度档位">
          <NSelect v-model:value="runPreset" :options="['stealth', 'normal', 'aggressive', 'custom'].map(x => ({ label: x, value: x }))" />
        </NFormItem>
      </NForm>
      <template v-if="estimate">
        <NAlert type="warning" :bordered="false" class="mt-2">
          目标展开超出预算：{{ estimate.estimate?.targets }} 目标 / {{ estimate.estimate?.addresses }} 地址。
          <template v-if="estimate.estimate?.reasons?.length">原因：{{ estimate.estimate.reasons.join('；') }}</template>
        </NAlert>
      </template>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="runModal = false">取消</NButton>
          <NButton v-if="!estimate" type="primary" @click="doRun(false)">开始扫描</NButton>
          <NButton v-else type="warning" @click="doRun(true)">确认并扫描</NButton>
        </NSpace>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
/* VueFlow needs an explicit height */
:deep(.vue-flow) {
  height: 100%;
}
</style>
