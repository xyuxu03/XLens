<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NTag, NButton } from 'naive-ui';
import { useRouter } from 'vue-router';
import { fetchListProjects, fetchCreateProject } from '@/service/api';
import { formatFromNow } from '@/utils/format';

const router = useRouter();
const loading = ref(false);
const projects = ref<Api.Project.Project[]>([]);
const showCreate = ref(false);
const createForm = ref({ name: '', scope_domains: '', scope_cidrs: '' });

async function load() {
  loading.value = true;
  const { data, error } = await fetchListProjects();
  if (!error && data) projects.value = data;
  loading.value = false;
}

onMounted(load);

const splitLines = (s: string) => s.split('\n').map(x => x.trim()).filter(Boolean);

async function submitCreate() {
  if (!createForm.value.name) return;
  const { error } = await fetchCreateProject({
    name: createForm.value.name,
    scope_domains: splitLines(createForm.value.scope_domains),
    scope_cidrs: splitLines(createForm.value.scope_cidrs)
  });
  if (!error) {
    showCreate.value = false;
    createForm.value = { name: '', scope_domains: '', scope_cidrs: '' };
    load();
  }
}

const egressLabels: Record<string, string> = {
  deny_private: '禁内网',
  deny_metadata: '禁云元数据',
  allow_cidrs: '允许 CIDR',
  deny_cidrs: '拒绝 CIDR'
};

const columns = [
  {
    title: '名称',
    key: 'name',
    width: 220,
    render: (row: Api.Project.Project) =>
      h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/project-detail/${row.id}`) }, row.name)
  },
  {
    title: 'Scope 域名',
    key: 'scope_domains',
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex flex-wrap gap-1' },
        row.scope_domains?.length
          ? row.scope_domains.map(d => h('span', { class: 'rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs text-gray-600' }, d))
          : '—')
  },
  {
    title: 'Scope CIDR',
    key: 'scope_cidrs',
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex flex-wrap gap-1' },
        row.scope_cidrs?.length
          ? row.scope_cidrs.map(c => h('span', { class: 'rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs text-gray-600' }, c))
          : '—')
  },
  {
    title: 'Egress',
    key: 'egress',
    width: 160,
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex flex-wrap gap-1' },
        row.egress_policy
          ? Object.entries(row.egress_policy)
              .filter(([, v]) => v === true || (Array.isArray(v) && v.length))
              .map(([k]) => h(NTag, { size: 'tiny', bordered: false, type: 'warning' }, { default: () => egressLabels[k] || k }))
          : '—')
  },
  { title: '创建', key: 'created_at', width: 120, render: (row: Api.Project.Project) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 160,
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex gap-2' }, [
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push(`/project-detail/${row.id}`) }, { default: () => '详情' }),
        h(NButton, { size: 'tiny', quaternary: true, type: 'primary', onClick: () => router.push({ path: '/tasks/new', query: { project_id: row.id } }) }, { default: () => '新建扫描' })
      ])
  }
];
</script>

<template>
  <div class="h-full p-4">
    <NCard :bordered="false" class="card-wrapper">
      <template #header>
        <span class="text-base font-medium">项目</span>
      </template>
      <template #header-extra>
        <NSpace :size="12">
          <NButton size="small" @click="load">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
            刷新
          </NButton>
          <NButton size="small" type="primary" @click="showCreate = true">
            <template #icon><SvgIcon icon="mdi:plus" /></template>
            新建项目
          </NButton>
        </NSpace>
      </template>
      <NDataTable :columns="columns" :data="projects" :loading="loading" :bordered="false" size="small" :single-line="false">
        <template #empty><NEmpty description="暂无项目" /></template>
      </NDataTable>
    </NCard>

    <NModal v-model:show="showCreate" preset="card" title="新建项目" style="width: 560px" :bordered="false">
      <NSpace vertical :size="16">
        <NFormItem label="名称">
          <NInput v-model:value="createForm.name" placeholder="项目名称" />
        </NFormItem>
        <NFormItem label="Scope 域名（每行一个）">
          <NInput v-model:value="createForm.scope_domains" type="textarea" :rows="4" class="font-mono" placeholder="demo.corp" />
        </NFormItem>
        <NFormItem label="Scope CIDR（每行一个）">
          <NInput v-model:value="createForm.scope_cidrs" type="textarea" :rows="3" class="font-mono" placeholder="10.0.0.0/8" />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" @click="submitCreate">创建</NButton>
        </div>
      </NSpace>
    </NModal>
  </div>
</template>

<style scoped></style>
