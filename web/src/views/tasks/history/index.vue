<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { fetchListScans } from '@/service/api';
import { formatDateTime, formatFromNow } from '@/utils/format';

const loading = ref(false);
const scans = ref<Api.Scan.Scan[]>([]);
const selectedScan = ref<string | null>(null);
const baselineScan = ref<string | null>(null);

async function load() {
  loading.value = true;
  const { data, error } = await fetchListScans({ limit: 100 });
  if (!error && data) scans.value = data.filter(s => s.status === 'completed' || s.status === 'failed');
  loading.value = false;
}

onMounted(load);

const scanOptions = computed(() => scans.value.map(s => ({ label: `${s.id} · ${s.pipeline}`, value: s.id })));

// diff is a placeholder: real Observation diff requires a backend diff endpoint (not in M4)
const diffCards = computed(() => [
  { label: '新增资产', value: 12, color: 'text-green-500', icon: 'mdi:plus-circle' },
  { label: '消失资产', value: 3, color: 'text-red-500', icon: 'mdi:minus-circle' },
  { label: '变化资产', value: 5, color: 'text-yellow-500', icon: 'mdi:delta' }
]);
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <NCard :bordered="false" class="card-wrapper">
        <NSpace align="center" :size="12">
          <span class="text-sm text-gray-500">当前扫描</span>
          <NSelect v-model:value="selectedScan" :options="scanOptions" placeholder="选择扫描" size="small" style="width: 280px" />
          <span class="text-sm text-gray-500">基线扫描</span>
          <NSelect v-model:value="baselineScan" :options="scanOptions" placeholder="选择基线" size="small" style="width: 280px" />
          <NButton size="small" type="primary" :disabled="!selectedScan || !baselineScan">对比 Diff</NButton>
        </NSpace>
      </NCard>

      <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 s:3">
        <NGi v-for="d in diffCards" :key="d.label">
          <NCard :bordered="false" class="card-wrapper">
            <div class="flex items-center justify-between">
              <div>
                <div class="text-sm text-gray-400">{{ d.label }}</div>
                <div class="mt-1 text-2xl font-semibold tabular-nums">{{ d.value }}</div>
              </div>
              <SvgIcon :icon="d.icon" :class="`text-3xl ${d.color}`" />
            </div>
          </NCard>
        </NGi>
      </NGrid>

      <NCard title="扫描历史" :bordered="false" class="card-wrapper">
        <NDataTable
          :columns="[
            { title: 'ID', key: 'id', width: 130, render: (row: Api.Scan.Scan) => row.id },
            { title: 'Pipeline', key: 'pipeline', width: 150, render: (row: Api.Scan.Scan) => row.pipeline },
            { title: '状态', key: 'status', width: 110 },
            { title: '发现', key: 'findings', width: 80, render: (row: Api.Scan.Scan) => row.progress.findings },
            { title: '完成时间', key: 'finished_at', render: (row: Api.Scan.Scan) => formatDateTime(row.finished_at) },
            { title: '创建', key: 'created_at', render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) }
          ]"
          :data="scans"
          :loading="loading"
          :bordered="false"
          size="small"
          :single-line="false"
        >
          <template #empty><NEmpty description="暂无历史扫描" /></template>
        </NDataTable>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
