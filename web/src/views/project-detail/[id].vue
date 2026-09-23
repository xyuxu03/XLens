<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import AssetTypeList from '@/components/custom/asset-type-list/index.vue';
import { fetchGetProject } from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';

const route = useRoute();
const router = useRouter();
const projectId = route.params.id as string;

const loading = ref(false);
const project = ref<Api.Project.Project | null>(null);

/** Copy the raw UUID id (API/script addressing) without occupying the visual field. */
async function copyRawId() {
  if (!project.value?.id) return;
  const ok = await copyToClipboard(project.value.id);
  if (ok) window.$message?.success('原始 ID 已复制');
  else window.$message?.error('复制失败，请手动选择复制');
}

async function load() {
  loading.value = true;
  const { data, error } = await fetchGetProject(projectId);
  if (!error && data) project.value = data;
  loading.value = false;
}

onMounted(load);

/** recon-phase tabs → asset type groups (mirrors the scan detail mapping) */
const tabs: { name: string; label: string; types: Api.Asset.AssetType[] }[] = [
  { name: 'root', label: '根域名', types: ['domain'] },
  { name: 'subdomain', label: '子域名', types: ['subdomain'] },
  { name: 'dns', label: 'DNS', types: ['ip', 'cdn'] },
  { name: 'ip', label: 'IP', types: ['cidr'] },
  { name: 'port', label: '端口', types: ['port'] },
  { name: 'web', label: 'WEB', types: ['url', 'webapp', 'service'] },
  { name: 'api', label: 'API', types: ['endpoint'] },
  { name: 'vuln', label: '漏洞', types: ['vulnerability'] }
];
const activeTab = ref('root');
</script>

<template>
  <div class="h-full overflow-y-auto p-4">
    <NSpace vertical :size="16">
      <!-- header -->
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-start justify-between">
          <div>
            <div class="flex items-center gap-3">
              <div class="text-lg font-medium">{{ project?.name || (loading ? '…' : '—') }}</div>
              <span v-if="project" class="font-mono text-sm font-medium">ID {{ project.seq }}</span>
              <NButton v-if="project" size="tiny" quaternary title="复制原始 ID" @click="copyRawId">
                <span class="text-xs text-gray-400">⧉</span>
              </NButton>
            </div>
            <div class="mt-1 font-mono text-xs text-gray-400">
              创建于 {{ formatFromNow(project?.created_at) }} ·
              {{ project?.egress_policy?.use_proxy ? '经代理扫描' : '直连扫描' }}
            </div>
          </div>
          <NSpace :size="8">
            <NButton size="small" @click="router.push({ path: '/tasks/scans', query: { project_id: projectId } })">
              <template #icon><SvgIcon icon="mdi:history" /></template>
              扫描历史
            </NButton>
            <NButton size="small" type="primary" @click="router.push({ path: '/tasks/new', query: { project_id: projectId } })">
              <template #icon><SvgIcon icon="mdi:radar" /></template>
              新建扫描
            </NButton>
          </NSpace>
        </div>
      </NCard>

      <!-- asset tabs: select a tab → the project's scanned assets of that kind -->
      <NCard :bordered="false" class="card-wrapper">
        <NTabs v-model:value="activeTab" type="line" size="small" animated>
          <NTabPane v-for="t in tabs" :key="t.name" :name="t.name" :tab="t.label">
            <div class="pt-2">
              <AssetTypeList :types="t.types" :project-id="projectId" />
            </div>
          </NTabPane>
        </NTabs>
      </NCard>
    </NSpace>
  </div>
</template>

<style scoped></style>
