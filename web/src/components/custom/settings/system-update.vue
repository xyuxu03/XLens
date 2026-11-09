<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { fetchSystemUpdateCheck, fetchSystemVersion } from '@/service/api';
import { formatFromNow } from '@/utils/format';

const loading = ref(false);
const checking = ref(false);
const version = ref<Api.System.Version | null>(null);
const update = ref<Api.System.UpdateInfo | null>(null);
async function load() {
  loading.value = true;
  const { data, error } = await fetchSystemVersion();
  if (!error && data) version.value = data;
  loading.value = false;
}
onMounted(load);
async function check() {
  checking.value = true;
  const { data, error } = await fetchSystemUpdateCheck();
  checking.value = false;
  if (!error && data) update.value = data;
}
function openRelease() {
  if (update.value?.html_url) window.open(update.value.html_url, '_blank', 'noopener,noreferrer');
}
</script>

<template>
  <div class="h-full overflow-y-auto">
    <NSpin :show="loading">
      <div class="grid grid-cols-1 gap-12px xl:grid-cols-2">
        <NCard size="small" title="当前版本" :bordered="false" class="card-wrapper">
          <NDescriptions v-if="version" :column="1" label-placement="left" size="small" bordered>
            <NDescriptionsItem label="XLens">{{ version.version }}</NDescriptionsItem>
            <NDescriptionsItem label="构建">{{ version.go_version }} · {{ version.goos }}/{{ version.goarch }}</NDescriptionsItem>
            <NDescriptionsItem label="Revision"><span class="font-mono text-xs">{{ version.build_revision || '—' }}</span></NDescriptionsItem>
            <NDescriptionsItem label="Schema">v{{ version.schema_version }}</NDescriptionsItem>
            <NDescriptionsItem label="Chrome">
              <NTag :type="version.chrome_available ? 'success' : 'default'" size="small" :bordered="false">
                {{ version.chrome_available ? '可用' : '未安装' }}
              </NTag>
            </NDescriptionsItem>
          </NDescriptions>
          <div class="mt-16px flex gap-8px">
            <NButton size="small" type="primary" :loading="checking" @click="check">检查更新</NButton>
            <NButton size="small" @click="load">刷新</NButton>
          </div>
        </NCard>

        <NCard size="small" title="最新发布" :bordered="false" class="card-wrapper">
          <div v-if="update" class="flex-col gap-12px">
            <div class="flex-y-center gap-8px">
              <span class="text-18px font-600">{{ update.latest_version }}</span>
              <NTag :type="update.update_available ? 'warning' : 'success'" size="small" :bordered="false">
                {{ update.update_available ? '有新版本' : '已是最新' }}
              </NTag>
              <span class="text-xs opacity-50">{{ formatFromNow(update.published_at) }}</span>
            </div>
            <pre v-if="update.notes" class="max-h-300px overflow-auto whitespace-pre-wrap rounded bg-gray-50 p-12px text-xs leading-relaxed">{{ update.notes }}</pre>
            <div>
              <NButton size="small" type="primary" @click="openRelease">打开发布页</NButton>
            </div>
          </div>
          <NEmpty v-else description="尚未检查更新" class="py-32px" />
        </NCard>
      </div>
    </NSpin>
  </div>
</template>
