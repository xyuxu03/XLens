<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NButton, NPopconfirm } from 'naive-ui';
import { useRoute, useRouter } from 'vue-router';
import {
  fetchListProjects,
  fetchCreateProject,
  fetchDeleteProject,
  fetchListProxies,
  fetchGetDefaultProxy
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { useTablePage } from '@/composables/useTablePage';

const route = useRoute();
const router = useRouter();
const loading = ref(false);
const projects = ref<Api.Project.Project[]>([]);
const showCreate = ref(false);
const createForm = ref({ name: '', proxyId: '' });

/** proxy pool + platform default: the per-project selection source (设置 → 代理) */
const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

async function load() {
  loading.value = true;
  const [projRes, listRes, defRes] = await Promise.all([fetchListProjects(), fetchListProxies(), fetchGetDefaultProxy()]);
  if (!projRes.error && projRes.data) projects.value = projRes.data;
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => projects.value);

/** proxy_id → display label (project table) */
function proxyLabel(egress?: Api.Project.EgressPolicy) {
  const pid = egress?.proxy_id ?? '';
  if (pid === 'direct') return '直连';
  if (!pid) return defaultProxy.value.url ? `默认（${defaultProxy.value.name}）` : '直连';
  const p = proxies.value.find(x => x.id === pid);
  return p ? p.name : `未知代理`;
}

/** create-modal select options: direct / platform default (when set) / enabled pool entries */
const proxyOptions = () => {
  const opts = [];
  if (defaultProxy.value.url) {
    opts.push({ label: `平台默认（${defaultProxy.value.name}）`, value: '' });
  }
  opts.push({ label: '直连', value: 'direct' });
  for (const p of proxies.value.filter(x => x.enabled)) {
    opts.push({ label: `${p.name} · ${p.url}`, value: p.id });
  }
  return opts;
};

async function submitCreate() {
  if (!createForm.value.name.trim()) return;
  const { error } = await fetchCreateProject({
    name: createForm.value.name.trim(),
    egress_policy: {
      proxy_id: createForm.value.proxyId,
      deny_private: true,
      deny_metadata: true
    }
  });
  if (!error) {
    showCreate.value = false;
    createForm.value = { name: '', proxyId: '' };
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
    title: '出站代理',
    key: 'egress',
    width: 150,
    render: (row: Api.Project.Project) => proxyLabel(row.egress_policy)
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
  <div class="flex-col h-full gap-12px">
    <div class="flex-y-center gap-12px shrink-0">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        项目
      </span>
      <div class="flex-1" />
      <NSpace :size="12" class="shrink-0" :wrap="false">
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton size="small" type="primary" @click="showCreate = true">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建项目
        </NButton>
      </NSpace>
    </div>

    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
        :scroll-x="1060"
      >
        <template #empty>
          <NEmpty description="暂无项目" size="large" class="py-12" />
        </template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="showCreate" preset="card" title="新建项目" style="width: 480px" :bordered="false">
      <NForm label-placement="top" :show-feedback="false" size="small" class="flex flex-col gap-16px">
        <NFormItem label="项目名称">
          <NInput v-model:value="createForm.name" placeholder="项目名称" @keyup.enter="submitCreate" />
        </NFormItem>
        <NFormItem label="出站代理">
          <NSelect
            v-model:value="createForm.proxyId"
            :options="proxyOptions()"
            placeholder="扫描流量经哪个代理出站"
          />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" :disabled="!createForm.name.trim()" @click="submitCreate">创建</NButton>
        </div>
      </NForm>
    </NModal>
  </div>
</template>

<style scoped></style>
