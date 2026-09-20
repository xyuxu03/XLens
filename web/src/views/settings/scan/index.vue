<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { fetchListPipelines, fetchListPolicies } from '@/service/api';

const loading = ref(false);
const activeTab = ref('preset');
const presets = ref<string[]>([]);
const pipelines = ref<Api.Meta.PipelineInfo[]>([]);

async function load() {
  loading.value = true;
  const [polRes, pipeRes] = await Promise.all([fetchListPolicies(), fetchListPipelines()]);
  if (!polRes.error && polRes.data) presets.value = polRes.data.presets;
  if (!pipeRes.error && pipeRes.data) pipelines.value = pipeRes.data.pipelines;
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
</script>

<template>
  <div class="h-full p-4">
    <NCard :bordered="false" class="card-wrapper">
      <NTabs v-model:value="activeTab" type="line" size="small">
        <NTab name="preset" tab="策略 Preset" />
        <NTab name="pipeline" tab="Pipeline 模板" />
      </NTabs>
      <div class="pt-3">
        <div v-show="activeTab === 'preset'">
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-4">
            <NCard v-for="p in presets" :key="p" :bordered="false" class="card-wrapper" size="small">
              <div class="flex items-center gap-3">
                <div class="flex h-10 w-10 items-center justify-center rounded-lg" :style="{ background: `${pmeta(p).color}14`, color: pmeta(p).color }">
                  <SvgIcon :icon="pmeta(p).icon" class="text-xl" />
                </div>
                <div>
                  <div class="font-mono font-medium">{{ p }}</div>
                  <div class="text-xs text-gray-400">{{ pmeta(p).exec }}</div>
                </div>
              </div>
              <p class="mt-3 text-sm text-gray-600">{{ pmeta(p).desc }}</p>
            </NCard>
          </div>
          <NEmpty v-if="!presets.length && !loading" description="暂无策略预设" />
        </div>
        <div v-show="activeTab === 'pipeline'">
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
            <NCard v-for="p in pipelines" :key="p.name" :bordered="false" class="card-wrapper" size="small">
              <div class="mb-3 flex items-center gap-2">
                <SvgIcon icon="mdi:sitemap-outline" class="text-lg text-primary" />
                <span class="font-mono font-medium">{{ p.name }}</span>
              </div>
              <div class="flex flex-col gap-1">
                <div v-for="(s, i) in p.stages" :key="s.name" class="flex items-center gap-2 text-sm">
                  <span class="w-5 shrink-0 text-center font-mono text-xs text-gray-400">{{ i + 1 }}</span>
                  <span class="font-mono text-xs">{{ s.name }}</span>
                  <NTag v-if="s.optional" size="tiny" :bordered="false" type="warning">optional</NTag>
                  <NTag v-if="s.feedback" size="tiny" :bordered="false" type="info">feedback</NTag>
                  <NTag size="tiny" :bordered="false" class="ml-auto">{{ s.capability }}</NTag>
                </div>
              </div>
            </NCard>
          </div>
          <NEmpty v-if="!pipelines.length && !loading" description="暂无 Pipeline" />
        </div>
      </div>
    </NCard>
  </div>
</template>

<style scoped></style>
