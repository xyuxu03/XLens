<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NDropdown, NPopconfirm, NTag } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchListProjects,
  fetchCreateProject,
  fetchDeleteProject,
  fetchUpdateProjectScope,
  fetchUpdateProjectGroup,
  fetchListProxies,
  fetchGetDefaultProxy,
  fetchAssetTypeCounts,
  fetchListScansPaged
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { splitScopeText as splitScope, projectScopeList as scopeList } from '@/utils/scope';
import { MODAL_WIDTH } from '@/constants/ui';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import { useTablePage } from '@/composables/useTablePage';
import { useCapabilities } from '@/composables/useCapabilities';

const router = useRouter();
const { canWrite } = useCapabilities();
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
/** per-project scan counts (关联任务数) */
const scanTotals = ref<Record<string, number>>({});

async function load() {
  loading.value = true;
  const [projRes, listRes, defRes] = await Promise.all([fetchListProjects(), fetchListProxies(), fetchGetDefaultProxy()]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
    void loadAssetTotals(projRes.data);
    void loadScanTotals(projRes.data);
  }
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

/** 扫描任务按项目聚合：with_total 返回准确总数，不受列表分页上限影响。 */
async function loadScanTotals(list: Api.Project.Project[]) {
  const results = await Promise.allSettled(
    list.map(project => fetchListScansPaged({ project_id: project.id, limit: 1, offset: 0 }))
  );
  const totals: Record<string, number> = {};
  results.forEach((result, index) => {
    if (result.status === 'fulfilled' && !result.value.error && result.value.data) {
      totals[list[index]!.id] = result.value.data.total;
    }
  });
  scanTotals.value = totals;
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
    { label: '全部项目', value: '' },
    { label: '未分组', value: '__ungrouped__' },
    ...groups.map(value => ({ label: value, value }))
  ];
});

/** 页头指标：全部走真实数据，不造环比。 */
const heroStats = computed<HeroStat[]>(() => {
  const assetTotal = Object.values(assetTotals.value).reduce((sum, value) => sum + value, 0);
  const groups = new Set(projects.value.map(project => project.group).filter(Boolean));
  return [
    { icon: 'mdi:folder-multiple-outline', label: '项目总数', value: projects.value.length, tone: 'primary' },
    { icon: 'mdi:database-outline', label: '资产总数', value: assetTotal.toLocaleString(), tone: 'info' },
    { icon: 'mdi:account-group-outline', label: '集团分组', value: groups.size, tone: 'success' }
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
  if (!pid) return defaultProxy.value.url ? `默认 · ${defaultProxy.value.name}` : '直连';
  const p = proxies.value.find(x => x.id === pid);
  return p ? p.name : `未知代理`;
}

const proxyOptions = () => {
  const opts = [];
  if (defaultProxy.value.url) opts.push({ label: `平台默认 · ${defaultProxy.value.name}`, value: '' });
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
    window.$message?.success('项目已创建');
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
    window.$message?.success('范围约束已更新');
    scopeVisible.value = false;
    load();
  }
}

async function removeProject(row: Api.Project.Project) {
  const { error } = await fetchDeleteProject(String(row.seq));
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '删除失败，可能还有进行中的扫描'));
    return;
  }
  window.$message?.success('项目已删除');
  load();
}

async function removeSelected() {
  const selected = projects.value.filter(project => checkedRowKeys.value.includes(project.id));
  let failed = 0;
  for (const project of selected) {
    const { error } = await fetchDeleteProject(String(project.seq));
    if (error) failed += 1;
  }
  if (failed) window.$message?.warning(`${failed} 个项目删除失败`);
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

const columns = computed(() => [
  ...(canWrite.value ? [{ type: 'selection' as const, width: 38 }] : []),
  {
    title: '项目名称',
    key: 'name',
    minWidth: 200,
    ellipsis: { tooltip: true },
    render: (row: Api.Project.Project) =>
      h('div', { class: 'flex flex-col gap-1px' }, [
        h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/group-detail/${row.seq}`) }, row.name),
        h('span', { class: 'xl-mono opacity-50' }, `#${row.seq} · ${row.group || '未分组'}`)
      ])
  },
  {
    title: '范围约束',
    key: 'scope',
    minWidth: 240,
    ellipsis: { tooltip: true },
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
    width: 100,
    render: (row: Api.Project.Project) => h('span', { class: 'xl-num' }, assetTotals.value[row.id]?.toLocaleString() ?? '—')
  },
  {
    title: '任务数',
    key: 'scans',
    width: 90,
    render: (row: Api.Project.Project) => h('span', { class: 'xl-num' }, scanTotals.value[row.id] ?? 0)
  },
  { title: '出站代理', key: 'egress', width: 140, ellipsis: { tooltip: true }, render: (row: Api.Project.Project) => proxyLabel(row.egress_policy) },
  { title: '创建', key: 'created_at', width: 110, render: (row: Api.Project.Project) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 210,
    fixed: 'right' as const,
    render: (row: Api.Project.Project) => {
      const rowBtn = (label: string, onClick: () => void) =>
        h(NButton, { size: 'tiny', quaternary: true, onClick }, { default: () => label });
      const buttons = [rowBtn('详情', () => router.push(`/group-detail/${row.seq}`))];
      if (canWrite.value) {
        buttons.push(
          rowBtn('扫描', () => router.push({ path: '/task-new', query: { project_id: row.id } })),
          rowBtn('范围约束', () => openScope(row))
        );
      }
      buttons.push(
        h(
          NDropdown,
          {
            trigger: 'click',
            options: [
              ...(canWrite.value ? [{ label: '项目设置', key: 'settings' }] : []),
              { label: '监控', key: 'monitor' },
              ...(canWrite.value
                ? [{ label: () => h('span', { class: 'text-error' }, '删除'), key: 'delete' }]
                : [])
            ],
            onSelect: key => {
              if (key === 'settings') {
                router.push({ path: `/group-detail/${row.seq}`, query: { settings: '1' } });
              } else if (key === 'monitor') {
                router.push({ path: '/schedules', query: { tab: 'monitor', project_id: row.id } });
              } else if (key === 'delete') {
                window.$dialog?.warning({
                  title: '删除项目',
                  content: `删除项目「${row.name}」及其全部资产、扫描与调度？该操作不可恢复。`,
                  positiveText: '删除',
                  negativeText: '取消',
                  onPositiveClick: () => removeProject(row)
                });
              }
            }
          },
          { default: () => h(NButton, { size: 'tiny', quaternary: true }, { default: () => '更多' }) }
        )
      );
      return h('div', { class: 'xl-row-actions' }, buttons);
    }
  }
]);
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
      <PageHero
        title="项目管理"
        description="按业务边界组织资产，统一维护范围约束与出站策略"
        icon="mdi:folder-multiple-outline"
        :stats="heroStats"
      />

      <div class="xl-filter-bar xl-filter-bar--card">
        <NSelect v-model:value="groupFilter" :options="groupOptions" size="small" class="xl-control-select" />
        <NInput
          v-model:value="nameFilter"
          size="small"
          placeholder="搜索名称 / 范围"
          clearable
          class="xl-control-search"
        >
          <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
        </NInput>
        <div class="flex-1" />
        <NButton size="small" :disabled="!groupFilter && !nameFilter" @click="() => { groupFilter = ''; nameFilter = ''; }">
          <template #icon><SvgIcon icon="mdi:filter-off-outline" /></template>
          重置
        </NButton>
        <NButton size="small" @click="exportGroups">
          <template #icon><SvgIcon icon="mdi:download-outline" /></template>
          导出
        </NButton>
        <NButton size="small" :loading="loading" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton v-if="canWrite" size="small" type="primary" @click="showCreate = true">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建项目
        </NButton>
      </div>

      <div v-if="canWrite && checkedRowKeys.length" class="xl-selection-bar">
        <span class="text-xs text-secondary">已选 {{ checkedRowKeys.length }} 个项目</span>
        <NInput v-model:value="moveGroup" size="small" placeholder="目标集团" class="w-180px" />
        <NButton size="small" @click="assignGroup">移动到集团</NButton>
        <NPopconfirm @positive-click="removeSelected">
          <template #trigger><NButton size="small" type="error">批量删除</NButton></template>
          删除选中的 {{ checkedRowKeys.length }} 个项目及其资产、扫描与调度？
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
            <EmptyState
              compact
              icon="mdi:folder-multiple-outline"
              title="暂无项目"
              description="新建项目后即可按业务边界组织资产与扫描任务。"
            >
              <NButton v-if="canWrite" size="small" type="primary" @click="showCreate = true">新建项目</NButton>
            </EmptyState>
          </template>
        </NDataTable>
      </div>

      <div class="xl-pagination">
        <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
          <template #prefix>共 {{ total }} 条</template>
        </NPagination>
      </div>

      <NModal v-if="canWrite" v-model:show="showCreate" preset="card" title="新建项目" :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 40px)' }" :bordered="false">
        <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-16px">
          <NFormItem label="项目名称">
            <NInput v-model:value="createForm.name" placeholder="例如：某集团外部暴露面" @keyup.enter="submitCreate" />
          </NFormItem>
          <NFormItem label="所属集团">
            <NInput v-model:value="createForm.group" placeholder="集团名称" />
          </NFormItem>
          <NFormItem label="出站代理">
            <NSelect v-model:value="createForm.proxyId" :options="proxyOptions()" placeholder="扫描流量经哪个代理出站" />
          </NFormItem>
          <NCollapse>
            <NCollapseItem title="扫描范围约束（可选）" name="scope">
              <div class="flex-col gap-8px">
                <div class="text-xs text-tertiary">
                  留空表示不限制目标；设置后，新建任务的目标必须落在该范围内。
                </div>
                <NInput
                  v-model:value="createForm.scope"
                  type="textarea"
                  :rows="4"
                  class="font-mono"
                  placeholder="example.com&#10;1.2.3.0/24"
                />
              </div>
            </NCollapseItem>
          </NCollapse>
          <div class="flex justify-end gap-2">
            <NButton @click="showCreate = false">取消</NButton>
            <NButton type="primary" :disabled="!createForm.name.trim()" @click="submitCreate">创建</NButton>
          </div>
        </NForm>
      </NModal>

      <NModal v-if="canWrite" v-model:show="scopeVisible" preset="card" title="编辑范围约束" :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 40px)' }" :bordered="false">
        <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-16px">
          <NFormItem label="所属集团"><NInput v-model:value="scopeForm.group" placeholder="留空表示未分组" /></NFormItem>
          <NFormItem :label="`项目：${scopeForm.name}`">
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
