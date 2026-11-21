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
  fetchListScansPaged
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { csvCell } from '@/utils/csv';
import { splitScopeText as splitScope, projectScopeList as scopeList } from '@/utils/scope';
import { MODAL_WIDTH } from '@/constants/ui';
import PageHero from '@/components/custom/layout/page-hero.vue';
import SvgIcon from '@/components/custom/svg-icon.vue';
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

/** per-project scan counts (关联任务数) */
const scanTotals = ref<Record<string, number>>({});

async function load() {
  loading.value = true;
  const [projRes, listRes, defRes] = await Promise.all([
    fetchListProjects(),
    fetchListProxies(),
    fetchGetDefaultProxy()
  ]);
  if (!projRes.error && projRes.data) {
    projects.value = projRes.data;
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

onMounted(load);

const groupOptions = computed(() => {
  const groups = [
    ...new Set(projects.value.map(project => project.group).filter((value): value is string => !!value))
  ].sort();
  return [
    { label: '全部项目', value: '' },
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
    return (
      `${project.name} ${project.group ?? ''}`.toLowerCase().includes(kw) ||
      scopeList(project).some(s => s.toLowerCase().includes(kw))
    );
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
  const rows = selected.map(project => [
    project.seq,
    project.group ?? '',
    project.name,
    scopeList(project).join(' '),
    scanTotals.value[project.id] ?? 0
  ]);
  const csv = [
    'id,group,name,scope,scans',
    ...rows.map(row => row.map(value => csvCell(value)).join(','))
  ].join('\n');
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `xlens-groups-${Date.now()}.csv`;
  anchor.click();
  URL.revokeObjectURL(url);
}

function handleProjectAction(row: Api.Project.Project, action: string) {
  switch (action) {
    case 'detail':
      router.push(`/group-detail/${row.seq}`);
      break;
    case 'scan':
      router.push({ path: '/task-new', query: { project_id: row.id } });
      break;
    case 'scope':
      openScope(row);
      break;
    case 'settings':
      router.push({ path: `/group-detail/${row.seq}`, query: { settings: '1' } });
      break;
    case 'monitor':
      router.push({ path: '/schedules', query: { tab: 'monitor', project_id: row.id } });
      break;
    case 'delete':
      window.$dialog?.warning({
        title: '删除项目',
        content: `删除项目「${row.name}」及其全部资产、扫描与调度？该操作不可恢复。`,
        positiveText: '删除',
        negativeText: '取消',
        onPositiveClick: () => removeProject(row)
      });
      break;
  }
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
        h(
          'a',
          { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/group-detail/${row.seq}`) },
          row.name
        ),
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
        scope.length > 2
          ? h('span', { class: 'text-xs opacity-60', title: scope.join('\n') }, `+${scope.length - 2}`)
          : null
      ]);
    }
  },
  {
    title: '任务数',
    key: 'scans',
    width: 90,
    render: (row: Api.Project.Project) => h('span', { class: 'xl-num' }, scanTotals.value[row.id] ?? 0)
  },
  {
    title: '出站代理',
    key: 'egress',
    width: 140,
    ellipsis: { tooltip: true },
    render: (row: Api.Project.Project) => proxyLabel(row.egress_policy)
  },
  { title: '创建', key: 'created_at', width: 110, render: (row: Api.Project.Project) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 116,
    fixed: 'right' as const,
    render: (row: Api.Project.Project) => {
      const options = [
        { label: '查看详情', key: 'detail' },
        ...(canWrite.value
          ? [
              { label: '发起扫描', key: 'scan' },
              { label: '范围约束', key: 'scope' },
              { label: '项目设置', key: 'settings' }
            ]
          : []),
        { label: '持续监控', key: 'monitor' },
        ...(canWrite.value ? [{ label: '删除项目', key: 'delete', type: 'error' as const }] : [])
      ];
      return h('div', { class: 'xl-row-actions' }, [
        h(
          NButton,
          { size: 'small', text: true, type: 'primary', onClick: () => handleProjectAction(row, 'detail') },
          { default: () => '详情' }
        ),
        h(
          NDropdown,
          { trigger: 'click', options, onSelect: (key: string) => handleProjectAction(row, key) },
          {
            default: () =>
              h(
                NButton,
                { size: 'small', quaternary: true, circle: true, 'aria-label': '更多项目操作' },
                { icon: () => h(SvgIcon, { icon: 'mdi:dots-horizontal' }) }
              )
          }
        )
      ]);
    }
  }
]);
</script>

<template>
  <div class="groups-page h-full">
    <PageHero title="项目管理" description="统一维护项目范围、扫描任务与出站策略" icon="mdi:folder-multiple-outline" />

    <NCard size="small" class="card-wrapper groups-filter-card">
      <NFlex :wrap="true" align="center" :size="8">
        <NSelect
          v-model:value="groupFilter"
          :options="groupOptions"
          class="groups-select"
          :input-props="{ 'aria-label': '按集团筛选' }"
        />
        <NInputGroup class="groups-search">
          <NInput
            v-model:value="nameFilter"
            placeholder="搜索名称 / 范围"
            clearable
            :input-props="{ 'aria-label': '搜索项目' }"
            @keyup.enter="load"
          >
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px text-tertiary" /></template>
          </NInput>
          <NButton @click="load">搜索</NButton>
        </NInputGroup>
        <div class="flex-1" />
        <NButton
          quaternary
          :disabled="!groupFilter && !nameFilter"
          @click="
            () => {
              groupFilter = '';
              nameFilter = '';
            }
          "
        >
          <template #icon><SvgIcon icon="mdi:filter-off-outline" /></template>
          重置
        </NButton>
        <NButton secondary @click="exportGroups">
          <template #icon><SvgIcon icon="mdi:download-outline" /></template>
          导出
        </NButton>
        <NButton quaternary :loading="loading" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
        <NButton v-if="canWrite" type="primary" @click="showCreate = true">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建项目
        </NButton>
      </NFlex>
    </NCard>

    <NCard
      size="small"
      class="card-wrapper groups-list-card"
      :class="{ 'is-empty': !loading && !paged.length }"
      content-class="groups-list-card__content"
    >
      <NAlert v-if="canWrite && checkedRowKeys.length" type="info" size="small" class="groups-selection">
        <NFlex align="center" justify="space-between" :wrap="true" :size="8" class="w-full">
          <span>已选 {{ checkedRowKeys.length }} 个项目</span>
          <NFlex :size="8" :wrap="true">
            <NInput v-model:value="moveGroup" size="small" placeholder="目标集团" class="w-180px" />
            <NButton size="small" @click="assignGroup">移动到集团</NButton>
            <NPopconfirm @positive-click="removeSelected">
              <template #trigger><NButton size="small" type="error">批量删除</NButton></template>
              删除选中的 {{ checkedRowKeys.length }} 个项目及其资产、扫描与调度？
            </NPopconfirm>
            <NButton size="small" @click="checkedRowKeys = []">取消选择</NButton>
          </NFlex>
        </NFlex>
      </NAlert>

      <div class="groups-data-region" role="region" aria-label="项目列表" tabindex="0">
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
          :scroll-x="1080"
          :row-key="(row: Api.Project.Project) => row.id"
        >
          <template #empty>
            <NEmpty size="small" description="新建项目后即可按业务边界组织扫描任务">
              <template v-if="canWrite" #extra>
                <NButton size="small" type="primary" @click="showCreate = true">新建项目</NButton>
              </template>
            </NEmpty>
          </template>
        </NDataTable>
      </div>

      <template #footer>
        <NFlex justify="end" class="groups-pagination">
          <NPagination
            v-model:page="page"
            v-model:page-size="pageSize"
            :item-count="total"
            :page-sizes="pageSizes"
            show-size-picker
          >
            <template #prefix>共 {{ total }} 条</template>
          </NPagination>
        </NFlex>
      </template>
    </NCard>

    <NModal
      v-if="canWrite"
      v-model:show="showCreate"
      preset="card"
      title="新建项目"
      :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 40px)' }"
      :bordered="false"
    >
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
              <div class="text-xs text-tertiary">留空表示不限制目标；设置后，新建任务的目标必须落在该范围内。</div>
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

    <NModal
      v-if="canWrite"
      v-model:show="scopeVisible"
      preset="card"
      title="编辑范围约束"
      :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 40px)' }"
      :bordered="false"
    >
      <NForm label-placement="top" :show-feedback="false" class="flex flex-col gap-16px">
        <NFormItem label="所属集团"><NInput v-model:value="scopeForm.group" placeholder="留空表示未分组" /></NFormItem>
        <NFormItem :label="`项目：${scopeForm.name}`">
          <NInput
            v-model:value="scopeForm.scopeText"
            type="textarea"
            :rows="8"
            placeholder="每行一个域名、IP 或 CIDR"
          />
        </NFormItem>
        <div class="flex justify-end gap-2">
          <NButton @click="scopeVisible = false">取消</NButton>
          <NButton type="primary" :loading="scopeForm.saving" @click="saveScope">保存</NButton>
        </div>
      </NForm>
    </NModal>
  </div>
</template>

<style scoped>
.groups-page {
  display: flex;
  min-height: 0;
  flex-direction: column;
  gap: 16px;
}

.groups-filter-card {
  flex-shrink: 0;
  container: groups-filter / inline-size;
}

.groups-select {
  width: 150px;
  flex-shrink: 0;
}

.groups-search {
  min-width: 240px;
  max-width: 520px;
  flex: 1 1 300px;
}

.groups-list-card {
  min-height: 0;
  flex: 1;
}

.groups-list-card.is-empty {
  flex: 0 0 auto;
}

:deep(.groups-list-card__content) {
  display: flex;
  height: 100%;
  min-height: 0;
  flex-direction: column;
  padding: 0;
}

.groups-selection {
  flex-shrink: 0;
  margin: 12px 16px 0;
}

.groups-data-region {
  min-height: 0;
  flex: 1;
  overflow: hidden;
}

.groups-list-card.is-empty .groups-data-region {
  min-height: 260px;
  flex: 0 0 auto;
}

.groups-pagination {
  overflow-x: auto;
}

@container groups-filter (width < 680px) {
  .groups-select,
  .groups-search {
    width: 100%;
    max-width: none;
    flex-basis: 100%;
  }
}
</style>
