<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NTag, NProgress, NButton } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { fetchGetProject, fetchUpdateProjectScope, fetchListScans } from '@/service/api';
import { scanStatusMeta, formatDuration, formatFromNow } from '@/utils/format';

const route = useRoute();
const router = useRouter();
const projectId = route.params.id as string;

const loading = ref(false);
const project = ref<Api.Project.Project | null>(null);
const scans = ref<Api.Scan.Scan[]>([]);
const scopeVisible = ref(false);
const scopeForm = ref({ scope_domains: '', scope_cidrs: '' });

async function load() {
  loading.value = true;
  const [pRes, sRes] = await Promise.all([fetchGetProject(projectId), fetchListScans({ project_id: projectId, limit: 100 })]);
  if (!pRes.error && pRes.data) project.value = pRes.data;
  if (!sRes.error && sRes.data) scans.value = sRes.data;
  loading.value = false;
}

onMounted(load);

const splitLines = (s: string) => s.split('\n').map(x => x.trim()).filter(Boolean);

function openScope() {
  if (!project.value) return;
  scopeForm.value = {
    scope_domains: (project.value.scope_domains || []).join('\n'),
    scope_cidrs: (project.value.scope_cidrs || []).join('\n')
  };
  scopeVisible.value = true;
}

async function submitScope() {
  const { error } = await fetchUpdateProjectScope(projectId, {
    scope_domains: splitLines(scopeForm.value.scope_domains),
    scope_cidrs: splitLines(scopeForm.value.scope_cidrs)
  });
  if (!error) {
    scopeVisible.value = false;
    load();
  }
}

const egressLabels: Record<string, string> = {
  deny_private: '禁内网',
  deny_metadata: '禁云元数据',
  allow_cidrs: '允许 CIDR',
  deny_cidrs: '拒绝 CIDR'
};

const scanColumns = [
  { title: 'ID', key: 'id', width: 130, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono text-xs' }, row.id) },
  { title: 'Pipeline', key: 'pipeline', width: 140, render: (row: Api.Scan.Scan) => h('span', { class: 'font-mono' }, row.pipeline) },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (row: Api.Scan.Scan) => {
      const m = scanStatusMeta(row.status);
      return h(NTag, { size: 'small', type: m.color, bordered: false }, { default: () => m.label });
    }
  },
  {
    title: '进度',
    key: 'progress',
    width: 150,
    render: (row: Api.Scan.Scan) =>
      h(NProgress, { type: 'line', percentage: row.progress.total_jobs ? Math.round((row.progress.done / row.progress.total_jobs) * 100) : 0, height: 4, showIndicator: false })
  },
  { title: '发现', key: 'findings', width: 70, render: (row: Api.Scan.Scan) => row.progress.findings },
  { title: '耗时', key: 'duration', width: 110, render: (row: Api.Scan.Scan) => formatDuration(row.started_at, row.finished_at) },
  {
    title: '操作',
    key: 'actions',
    width: 80,
    render: (row: Api.Scan.Scan) =>
      h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push(`/tasks/detail/${row.id}`) }, { default: () => '详情' })
  }
];
</script>

<template>
  <div class="h-full p-4">
    <NSpace vertical :size="16">
      <NCard :bordered="false" class="card-wrapper">
        <div class="flex items-start justify-between">
          <div>
            <div class="flex items-center gap-3">
              <a class="text-sm text-gray-400 hover:text-primary" @click="router.push('/projects')">← 项目</a>
              <span class="text-lg font-medium">{{ project?.name }}</span>
            </div>
            <div class="mt-1 font-mono text-xs text-gray-400">{{ project?.id }} · 创建 {{ formatFromNow(project?.created_at) }}</div>
          </div>
          <NSpace :size="8">
            <NButton size="small" @click="openScope">编辑 Scope</NButton>
            <NButton size="small" type="primary" @click="router.push({ path: '/tasks/new', query: { project_id: projectId } })">
              新建扫描
            </NButton>
          </NSpace>
        </div>
      </NCard>

      <NGrid :x-gap="16" :y-gap="16" responsive="screen" item-responsive cols="1 m:2">
        <NGi>
          <NCard title="Scope" :bordered="false" class="card-wrapper" size="small">
            <div class="text-xs text-gray-400">域名</div>
            <div class="mt-1 flex flex-wrap gap-1">
              <NTag v-for="d in project?.scope_domains" :key="d" size="small" :bordered="false">{{ d }}</NTag>
              <span v-if="!project?.scope_domains?.length" class="text-xs text-gray-400">—</span>
            </div>
            <div class="mt-3 text-xs text-gray-400">CIDR</div>
            <div class="mt-1 flex flex-wrap gap-1">
              <NTag v-for="c in project?.scope_cidrs" :key="c" size="small" :bordered="false" type="info">{{ c }}</NTag>
              <span v-if="!project?.scope_cidrs?.length" class="text-xs text-gray-400">—</span>
            </div>
          </NCard>
        </NGi>
        <NGi>
          <NCard title="Egress 策略" :bordered="false" class="card-wrapper" size="small">
            <div class="flex flex-wrap gap-1">
              <NTag
                v-for="[k] in Object.entries(project?.egress_policy ?? {}).filter(([, v]) => v === true || (Array.isArray(v) && v.length))"
                :key="k"
                size="small"
                type="warning"
                :bordered="false"
              >
                {{ egressLabels[k] || k }}
              </NTag>
              <span v-if="!Object.keys(project?.egress_policy ?? {}).length" class="text-xs text-gray-400">默认（禁内网 + 禁云元数据）</span>
            </div>
          </NCard>
        </NGi>
      </NGrid>

      <NCard title="该项目扫描" :bordered="false" class="card-wrapper">
        <NDataTable :columns="scanColumns" :data="scans" :loading="loading" :bordered="false" size="small" :single-line="false">
          <template #empty><NEmpty description="暂无扫描" /></template>
        </NDataTable>
      </NCard>
    </NSpace>

    <NModal v-model:show="scopeVisible" preset="card" title="编辑 Scope" style="width: 560px" :bordered="false">
      <NSpace vertical :size="16">
        <NFormItem label="Scope 域名（每行一个）">
          <NInput v-model:value="scopeForm.scope_domains" type="textarea" :rows="5" class="font-mono" />
        </NFormItem>
        <NFormItem label="Scope CIDR（每行一个）">
          <NInput v-model:value="scopeForm.scope_cidrs" type="textarea" :rows="3" class="font-mono" />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="scopeVisible = false">取消</NButton>
          <NButton type="primary" @click="submitScope">保存</NButton>
        </div>
      </NSpace>
    </NModal>
  </div>
</template>

<style scoped></style>
