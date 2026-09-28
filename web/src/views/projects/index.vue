<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NButton, NPopconfirm } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import { fetchListProjects, fetchCreateProject, fetchDeleteProject, fetchGetCapabilities } from '@/service/api';
import { formatFromNow } from '@/utils/format';

const route = useRoute();
const router = useRouter();
const loading = ref(false);
const projects = ref<Api.Project.Project[]>([]);
const showCreate = ref(false);
const createForm = ref({ name: '', useProxy: false });

/** platform proxy availability (ADR 0008): gates the per-project switch */
const proxyConfigured = ref(false);

async function load() {
  loading.value = true;
  const [{ data, error }, caps] = await Promise.all([fetchListProjects(), loadCaps()]);
  if (!error && data) projects.value = data;
  proxyConfigured.value = caps;
  loading.value = false;
}

async function loadCaps() {
  const { data, error } = await fetchGetCapabilities();
  return !error && data ? data.proxy_configured : false;
}

onMounted(load);

async function submitCreate() {
  if (!createForm.value.name.trim()) return;
  const { error } = await fetchCreateProject({
    name: createForm.value.name.trim(),
    egress_policy: createForm.value.useProxy ? { use_proxy: true, deny_private: true, deny_metadata: true } : { deny_private: true, deny_metadata: true }
  });
  if (!error) {
    showCreate.value = false;
    createForm.value = { name: '', useProxy: false };
    load();
  }
}

const columns = [
  { title: 'ID', key: 'seq', width: 70, render: (row: Api.Project.Project) => h('span', { class: 'font-mono font-medium tabular-nums' }, `${row.seq}`) },
  {
    title: '名称',
    key: 'name',
    render: (row: Api.Project.Project) =>
      h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/project-detail/${row.seq}`) }, row.name)
  },
  {
    title: '经代理扫描',
    key: 'egress',
    width: 110,
    render: (row: Api.Project.Project) =>
      row.egress_policy?.use_proxy ? '是' : '否'
  },
  { title: '创建', key: 'created_at', width: 140, render: (row: Api.Project.Project) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 220,
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex gap-2' }, [
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push(`/project-detail/${row.seq}`) }, { default: () => '详情' }),
        h(
          NButton,
          { size: 'tiny', quaternary: true, type: 'primary', onClick: () => router.push({ path: '/tasks/new', query: { project_id: row.id } }) },
          { default: () => '新建扫描' }
        ),
        h(
          NPopconfirm,
          { onPositiveClick: () => removeProject(row) },
          {
            trigger: () => h(NButton, { size: 'tiny', type: 'error', quaternary: true }, { default: () => '删除' }),
            default: () => h('span', {}, `删除项目「${row.name}」及其全部资产、扫描与调度？该操作不可恢复。`)
          }
        )
      ])
  }
];

async function removeProject(row: Api.Project.Project) {
  const { error } = await fetchDeleteProject(String(row.seq));
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '删除失败（项目可能还有进行中的扫描）'));
    return;
  }
  window.$message?.success('项目已删除');
  load();
}
</script>

<template>
  <div class="h-full p-4">
    <NCard :bordered="false" class="card-wrapper">
      <template #header>
        <div class="flex items-center gap-2">
          <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-xl" />
          <span class="text-base font-medium">项目</span>
        </div>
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
      <NDataTable
        :columns="columns"
        :data="projects"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        :min-height="420"
      >
        <template #empty>
          <NEmpty description="暂无项目" size="large" class="py-12" />
        </template>
      </NDataTable>
    </NCard>

    <NModal v-model:show="showCreate" preset="card" title="新建项目" style="width: 480px" :bordered="false">
      <NSpace vertical :size="18">
        <NFormItem label="项目名称">
          <NInput v-model:value="createForm.name" placeholder="项目名称" @keyup.enter="submitCreate" />
        </NFormItem>
        <div class="flex items-center justify-between rounded-lg border border-gray-100 px-3 py-2">
          <div>
            <div class="text-sm">经代理扫描</div>
            <div class="text-xs text-gray-400">
              {{ proxyConfigured ? '该项目扫描流量经平台代理出站（隐藏真实 IP）' : '需在服务端 xlens.yaml 配置 proxy.url 后可用' }}
            </div>
          </div>
          <NSwitch v-model:value="createForm.useProxy" :disabled="!proxyConfigured" />
        </div>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" :disabled="!createForm.name.trim()" @click="submitCreate">创建</NButton>
        </div>
      </NSpace>
    </NModal>
  </div>
</template>

<style scoped></style>
