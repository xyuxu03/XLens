<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NPopconfirm, NTag } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchListProjects,
  fetchCreateProject,
  fetchDeleteProject,
  fetchUpdateProjectScope,
  fetchUpdateProjectGroup,
  fetchListProxies,
  fetchGetDefaultProxy,
  fetchAssetTypeCounts
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { useTablePage } from '@/composables/useTablePage';

/** split free-form scope lines into the backend's domain / CIDR buckets */
function splitScope(text: string) {
  const domains: string[] = [];
  const cidrs: string[] = [];
  for (const raw of text.split(/[\n,]/)) {
    const s = raw.trim();
    if (!s) continue;
    if (s.includes('/') || /^(\d{1,3}\.){3}\d{1,3}$/.test(s)) cidrs.push(s);
    else domains.push(s);
  }
  return { scope_domains: domains, scope_cidrs: cidrs };
}
function scopeList(p: Api.Project.Project) {
  return [...(p.scope_domains ?? []), ...(p.scope_cidrs ?? [])];
}

const router = useRouter();
const loading = ref(false);
const projects = ref<Api.Project.Project[]>([]);
const showCreate = ref(false);
const createForm = ref({ name: '', group: '', proxyId: '', scope: '' });
const nameFilter = ref('');
const groupFilter = ref('');
const checkedRowKeys = ref<string[]>([]);
const moveGroup = ref('');

const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

/** per-group asset totals for the scale column (best effort, non-blocking) */
const assetTotals = ref<Record<string, number>>({});

async function load() {
  loading.value = true;
  const [projRes, listRes, defRes] = await Promise.all([fetchListProjects(), fetchListProxies(), fetchGetDefaultProxy()]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
    void loadAssetTotals(projRes.data);
  }
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

async function loadAssetTotals(list: Api.Project.Project[]) {
  const results = await Promise.allSettled(list.map(p => fetchAssetTypeCounts(p.id)));
  const totals: Record<string, number> = {};
  results.forEach((r, i) => {
    if (r.status === 'fulfilled' && !r.value.error && r.value.data) {
      totals[list[i]!.id] = Object.values(r.value.data).reduce((a, b) => a + b, 0);
    }
  });
  assetTotals.value = totals;
}

onMounted(load);

const groupOptions = computed(() => {
  const groups = [...new Set(projects.value.map(project => project.group).filter((value): value is string => !!value))].sort();
  return [
    { label: '全部资产组', value: '' },
    { label: '未分组', value: '__ungrouped__' },
    ...groups.map(value => ({ label: value, value }))
  ];
});
const filtered = computed(() => {
  const kw = nameFilter.value.trim().toLowerCase();
  return projects.value.filter(project => {
    if (groupFilter.value === '__ungrouped__' && project.group) return false;
    if (groupFilter.value && groupFilter.value !== '__ungrouped__' && project.group !== groupFilter.value) return false;
    if (!kw) return true;
    return `${project.name} ${project.group ?? ''}`.toLowerCase().includes(kw) || scopeList(project).some(s => s.toLowerCase().includes(kw));
  });
});
const { page, pageSize, paged, total, pageSizes } = useTablePage(() => filtered.value);
watch([nameFilter, groupFilter], () => {
  page.value = 1;
});

function proxyLabel(egress?: Api.Project.EgressPolicy) {
  const pid = egress?.proxy_id ?? '';
  if (pid === 'direct') return '直连';
  if (!pid) return defaultProxy.value.url ? `默认（${defaultProxy.value.name}）` : '直连';
  const p = proxies.value.find(x => x.id === pid);
  return p ? p.name : `未知代理`;
}

const proxyOptions = () => {
  const opts = [];
  if (defaultProxy.value.url) opts.push({ label: `平台默认（${defaultProxy.value.name}）`, value: '' });
  opts.push({ label: '直连', value: 'direct' });
  for (const p of proxies.value.filter(x => x.enabled)) opts.push({ label: `${p.name} · ${p.url}`, value: p.id });
  return opts;
};

async function submitCreate() {
  if (!createForm.value.name.trim()) return;
  const { error } = await fetchCreateProject({
    name: createForm.value.name.trim(),
    group: createForm.value.group.trim() || undefined,
    ...splitScope(createForm.value.scope),
    egress_policy: { proxy_id: createForm.value.proxyId, deny_private: true, deny_metadata: true }
  });
  if (!error) {
    showCreate.value = false;
    createForm.value = { name: '', group: '', proxyId: '', scope: '' };
    window.$message?.success('资产组已创建');
    load();
  }
}

// ---------------------------------------------------------------------------
// scope editing (the group's scan boundary — previously not editable in the UI)
// ---------------------------------------------------------------------------
const scopeVisible = ref(false);
const scopeTarget = ref<Api.Project.Project | null>(null);
const scopeForm = reactive({ name: '', group: '', scopeText: '', saving: false });
function openScope(row: Api.Project.Project) {
  scopeTarget.value = row;
  scopeForm.name = row.name;
  scopeForm.group = row.group ?? '';
  scopeForm.scopeText = scopeList(row).join('\n');
  scopeVisible.value = true;
}
async function saveScope() {
  if (!scopeTarget.value) return;
  scopeForm.saving = true;
  const [scopeResult, groupResult] = await Promise.all([
    fetchUpdateProjectScope(String(scopeTarget.value.seq), splitScope(scopeForm.scopeText)),
    fetchUpdateProjectGroup(String(scopeTarget.value.seq), scopeForm.group.trim())
  ]);
  const error = scopeResult.error || groupResult.error;
  scopeForm.saving = false;
  if (!error) {
    window.$message?.success('资产范围已更新');
    scopeVisible.value = false;
    load();
  }
}

async function removeProject(row: Api.Project.Project) {
  const { error } = await fetchDeleteProject(String(row.seq));
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '删除失败（可能还有进行中的扫描）'));
    return;
  }
  window.$message?.success('资产组已删除');
  load();
}

async function removeSelected() {
  const selected = projects.value.filter(project => checkedRowKeys.value.includes(project.id));
  let failed = 0;
  for (const project of selected) {
    const { error } = await fetchDeleteProject(String(project.seq));
    if (error) failed += 1;
  }
  if (failed) window.$message?.warning(`${failed} 个资产组删除失败`);
  checkedRowKeys.value = [];
  await load();
}
async function assignGroup() {
  const selected = projects.value.filter(project => checkedRowKeys.value.includes(project.id));
  for (const project of selected) await fetchUpdateProjectGroup(String(project.seq), moveGroup.value.trim());
  checkedRowKeys.value = [];
  moveGroup.value = '';
  await load();
}
function exportGroups() {
  const selected = checkedRowKeys.value.length
    ? projects.value.filter(project => checkedRowKeys.value.includes(project.id))
    : filtered.value;
  const rows = selected.map(project => [project.seq, project.group ?? '', project.name, scopeList(project).join(' '), assetTotals.value[project.id] ?? 0]);
  const csv = ['id,group,name,scope,assets', ...rows.map(row => row.map(value => `"${String(value).replace(/"/g, '""')}"`).join(','))].join('\n');
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `xlens-groups-${Date.now()}.csv`;
  anchor.click();
  URL.revokeObjectURL(url);
}

const columns = [
  { type: 'selection' as const, width: 38 },
  { title: 'ID', key: 'seq', width: 60, render: (row: Api.Project.Project) => h('span', { class: 'font-mono tabular-nums' }, `${row.seq}`) },
  { title: '所属集团', key: 'group', width: 120, render: (row: Api.Project.Project) => row.group || '未分组' },
  {
    title: '资产组名称',
    key: 'name',
    minWidth: 160,
    render: (row: Api.Project.Project) =>
      h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/group-detail/${row.seq}`) }, row.name)
  },
  {
    title: '种子目标 / 范围',
    key: 'scope',
    minWidth: 220,
    render: (row: Api.Project.Project) => {
      const scope = scopeList(row);
      if (!scope.length) return h('span', { class: 'opacity-40' }, '未设置');
      const shown = scope.slice(0, 2);
      return h('div', { class: 'flex items-center gap-4px flex-wrap' }, [
        ...shown.map(s => h(NTag, { size: 'small', bordered: false }, { default: () => s })),
        scope.length > 2 ? h('span', { class: 'text-xs opacity-60', title: scope.join('\n') }, `+${scope.length - 2}`) : null
      ]);
    }
  },
  {
    title: '资产规模',
    key: 'assets',
    width: 90,
    render: (row: Api.Project.Project) => h('span', { class: 'tabular-nums' }, assetTotals.value[row.id] ?? '—')
  },
  { title: '出站代理', key: 'egress', width: 130, render: (row: Api.Project.Project) => proxyLabel(row.egress_policy) },
  { title: '创建', key: 'created_at', width: 120, render: (row: Api.Project.Project) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 340,
    fixed: 'right' as const,
    render: (row: Api.Project.Project) =>
      h('div', { class: 'xl-row-actions' }, [
        h(NButton, { size: 'small', onClick: () => router.push(`/group-detail/${row.seq}`) }, { default: () => '进入' }),
        h(NButton, { size: 'small', onClick: () => openScope(row) }, { default: () => '范围' }),
        h(
          NButton,
          { size: 'small', onClick: () => router.push({ path: '/task-new', query: { project_id: row.id } }) },
          { default: () => '扫描' }
        ),
        h(
          NButton,
          { size: 'small', onClick: () => router.push({ path: '/schedules', query: { tab: 'monitor', project_id: row.id } }) },
          { default: () => '监控' }
        ),
        h(
          NPopconfirm,
          { onPositiveClick: () => removeProject(row) },
          {
            trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
            default: () => h('span', {}, `删除资产组「${row.name}」及其全部资产、扫描与调度？该操作不可恢复。`)
          }
        )
      ])
  }
];
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
    <div class="xl-page-header">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:folder-outline" class="text-20px" />
        资产组
      </span>
      <div class="xl-page-actions">
        <NButton size="small" @click="exportGroups">导出</NButton>
        <NButton size="small" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton size="small" type="primary" @click="showCreate = true">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建资产组
        </NButton>
      </div>
    </div>

    <div class="xl-filter-panel">
      <NSelect v-model:value="groupFilter" :options="groupOptions" size="small" style="width: 180px" />
      <NInput v-model:value="nameFilter" size="small" placeholder="搜索名称 / 范围" clearable style="width: 240px" />
    </div>

    <div v-if="checkedRowKeys.length" class="xl-selection-bar">
      <span class="text-xs opacity-60">已选 {{ checkedRowKeys.length }} 个资产组</span>
      <NInput v-model:value="moveGroup" size="small" placeholder="目标集团（留空移出）" style="width: 180px" />
      <NButton size="small" @click="assignGroup">移动到集团</NButton>
      <NPopconfirm @positive-click="removeSelected">
        <template #trigger><NButton size="small">批量删除</NButton></template>
        删除选中的 {{ checkedRowKeys.length }} 个资产组及其资产、扫描与调度？
      </NPopconfirm>
      <NButton size="small" @click="checkedRowKeys = []">取消选择</NButton>
    </div>

    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checkedRowKeys"
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
        :scroll-x="1180"
        :row-key="(row: Api.Project.Project) => row.id"
      >
        <template #empty>
          <NEmpty description="暂无资产组" size="large" class="py-12" />
        </template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="showCreate" preset="card" title="新建资产组" style="width: 520px" :bordered="false">
      <NForm label-placement="top" :show-feedback="false" size="small" class="flex flex-col gap-16px">
        <NFormItem label="资产组名称">
          <NInput v-model:value="createForm.name" placeholder="例如：某集团外部暴露面" @keyup.enter="submitCreate" />
        </NFormItem>
        <NFormItem label="所属集团（可选）">
          <NInput v-model:value="createForm.group" placeholder="集团名称" />
        </NFormItem>
        <NFormItem label="种子目标 / 资产范围（每行一个域名、IP 或 CIDR）">
          <NInput v-model:value="createForm.scope" type="textarea" :rows="4" placeholder="example.com&#10;1.2.3.0/24" />
        </NFormItem>
        <NFormItem label="出站代理">
          <NSelect v-model:value="createForm.proxyId" :options="proxyOptions()" placeholder="扫描流量经哪个代理出站" />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="showCreate = false">取消</NButton>
          <NButton type="primary" :disabled="!createForm.name.trim()" @click="submitCreate">创建</NButton>
        </div>
      </NForm>
    </NModal>

    <NModal v-model:show="scopeVisible" preset="card" title="编辑资产范围" style="width: 520px" :bordered="false">
      <NForm label-placement="top" :show-feedback="false" size="small" class="flex flex-col gap-16px">
        <NFormItem label="所属集团"><NInput v-model:value="scopeForm.group" placeholder="留空表示未分组" /></NFormItem>
        <NFormItem :label="`资产组：${scopeForm.name}`">
          <NInput v-model:value="scopeForm.scopeText" type="textarea" :rows="8" placeholder="每行一个域名、IP 或 CIDR" />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="scopeVisible = false">取消</NButton>
          <NButton type="primary" :loading="scopeForm.saving" @click="saveScope">保存</NButton>
        </div>
      </NForm>
    </NModal>
    </NCard>
  </div>
</template>
