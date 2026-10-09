<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { fetchListPolicies, fetchListPipelines, fetchGetCapabilities } from '@/service/api';

const loading = ref(false);
const presets = ref<string[]>([]);
const pipelines = ref<Api.Meta.PipelineInfo[]>([]);
const capabilities = ref<Api.Meta.CapabilityInfo[]>([]);

async function load() {
  loading.value = true;
  const [polRes, pipeRes, capRes] = await Promise.all([
    fetchListPolicies(),
    fetchListPipelines(),
    fetchGetCapabilities()
  ]);
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!pipeRes.error && pipeRes.data) pipelines.value = pipeRes.data.pipelines;
  if (!capRes.error && capRes.data) capabilities.value = capRes.data.capabilities;
  loading.value = false;
}

onMounted(load);

const presetMeta: Record<string, { desc: string; icon: string; color: string; exec: string }> = {
  stealth: { desc: '低速、低频、低并发，适合敏感目标', icon: 'mdi:incognito', color: '#64748b', exec: '低 QPS/PPS · 高延迟' },
  normal: { desc: '默认均衡策略', icon: 'mdi:scale-balance', color: '#16a34a', exec: '中等 QPS/PPS' },
  aggressive: { desc: '高并发、高频率，追求速度', icon: 'mdi:flash', color: '#d97706', exec: '高 QPS/PPS · 全端口' },
  custom: { desc: '请求级 override 自定义策略', icon: 'mdi:tune-variant', color: '#646cff', exec: '由请求指定' }
};

function pmeta(name: string) {
  return presetMeta[name] || { desc: '自定义预设', icon: 'mdi:cog', color: '#64748b', exec: '—' };
}

/** capability name → registry entry (input/output/phase) for the pipeline tooltips */
const capByName = computed(() => new Map(capabilities.value.map(c => [c.name, c])));

function capOf(name: string) {
  return capByName.value.get(name);
}
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <NSpace vertical :size="16">
      <!-- 策略 Preset -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>策略 Preset</template>
        <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
          <NCard v-for="p in presets" :key="p" :bordered="false" class="card-wrapper" size="small">
            <div class="flex items-center gap-3">
              <div
                class="flex h-10 w-10 items-center justify-center rounded-lg"
                :style="{ background: `${pmeta(p).color}14`, color: pmeta(p).color }"
              >
                <SvgIcon :icon="pmeta(p).icon" class="text-xl" />
              </div>
              <div>
                <div class="font-mono font-medium">{{ p }}</div>
                <div class="text-xs opacity-60">{{ pmeta(p).exec }}</div>
              </div>
            </div>
            <p class="mt-3 text-sm opacity-70">{{ pmeta(p).desc }}</p>
          </NCard>
        </div>
        <NEmpty v-if="!presets.length && !loading" description="暂无策略预设" />
      </NCard>

      <!-- Pipeline 模板（只读） -->
      <NCard :bordered="false" class="card-wrapper">
        <template #header>
          <div class="flex items-center gap-2">
            <span>Pipeline 模板</span>
            <NTag size="small" :bordered="false" type="default">只读</NTag>
          </div>
        </template>
        <template #header-extra>
          <span class="text-xs opacity-60">编辑能力后续版本开放</span>
        </template>
        <NEmpty v-if="!pipelines.length && !loading" description="暂无 Pipeline 模板" />
        <NSpace v-else vertical :size="12">
          <div v-for="pl in pipelines" :key="pl.name" class="rounded-lg border border-[rgba(128,128,128,0.15)] p-3">
            <div class="mb-3 flex items-center gap-2">
              <SvgIcon icon="mdi:sitemap-outline" class="text-base text-primary" />
              <span class="font-mono text-sm font-medium">{{ pl.name }}</span>
              <span class="text-xs opacity-60">{{ pl.stages.length }} 阶段</span>
            </div>
            <div class="flex flex-wrap items-center gap-1">
              <template v-for="(st, i) in pl.stages" :key="st.name">
                <NTooltip v-if="capOf(st.capability)" trigger="hover">
                  <template #trigger>
                    <div
                      class="flex items-center gap-1.5 rounded border px-2 py-1 text-xs"
                      :class="st.optional ? 'border-dashed border-[rgba(128,128,128,0.25)] opacity-70' : 'border-[rgba(128,128,128,0.2)] opacity-70'"
                    >
                      <span class="font-mono">{{ st.capability }}</span>
                      <NTag v-if="st.feedback" size="tiny" :bordered="false" type="info">反馈</NTag>
                      <NTag v-if="st.optional" size="tiny" :bordered="false">可选</NTag>
                    </div>
                  </template>
                  <div class="text-xs">
                    <div class="font-mono font-medium">{{ st.capability }}</div>
                    <div class="mt-1 opacity-40">输入：{{ capOf(st.capability)?.input || '—' }}</div>
                    <div class="opacity-40">输出：{{ capOf(st.capability)?.output || '—' }}</div>
                    <div class="opacity-40">阶段：phase {{ capOf(st.capability)?.phase }}</div>
                  </div>
                </NTooltip>
                <div v-else class="rounded border border-[rgba(128,128,128,0.2)] px-2 py-1 font-mono text-xs opacity-70">
                  {{ st.capability }}
                </div>
                <SvgIcon v-if="i < pl.stages.length - 1" icon="mdi:chevron-right" class="text-sm opacity-40" />
              </template>
            </div>
          </div>
        </NSpace>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
