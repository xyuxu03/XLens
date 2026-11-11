<script setup lang="ts">
import { computed, h, nextTick, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NButton, NTag } from 'naive-ui';
import {
  fetchListAssets,
  fetchListAssetsPaged,
  fetchAssetTypeCountsFiltered,
  fetchListProjects,
  fetchBulkDeleteAssets
} from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';
import AssetGraphDrawer from '@/components/custom/asset-graph-drawer/index.vue';
import AssetDetailDrawer from './asset-detail-drawer.vue';
import RiskCruiseModal from './risk-cruise-modal.vue';
import {
  ASSET_DIMENSIONS,
  AUTH_REQUIRED_OPTIONS,
  SEVERITY_OPTIONS,
  SEVERITY_STYLE,
  SINCE_OPTIONS,
  STATUS_CODE_OPTIONS,
  dimensionByKey,
  dimensionIsScannable,
  type AssetDimension
} from './catalog';
import {
  buildAssetListQuery,
  buildAssetSelectionQuery,
  createAssetDimensionState,
  parseAssetExplorerSession,
  type AssetDimensionState
} from './asset-query';
import { usePagedQuery } from '@/composables/usePagedQuery';

const props = withDefaults(
  defineProps<{
    /** data scope: whole platform / one asset group / one scan */
    scope?: 'global' | 'project' | 'scan';
    projectId?: string;
    scanId?: string;
    /** show the project (资产组) filter — global scope only */
    showProjectFilter?: boolean;
    /** restrict the visible dimensions */
    dimensions?: string[];
    /** sync the active tab + severity into the URL (deep links) */
    syncUrl?: boolean;
    /** compact mode hides the scope hint, not list actions */
    compact?: boolean;
  }>(),
  { scope: 'global', compact: false }
);

const route = useRoute();
const router = useRouter();

const dimensions = computed<AssetDimension[]>(() => {
  if (!props.dimensions?.length) return ASSET_DIMENSIONS;
  return ASSET_DIMENSIONS.filter(d => props.dimensions!.includes(d.key));
});

const sessionKey = `xlens:asset-explorer:${props.scope}:${props.scanId || props.projectId || 'all'}`;
const restoredSession = parseAssetExplorerSession(
  typeof window === 'undefined' ? null : sessionStorage.getItem(sessionKey)
);
const dimensionStates = reactive<Record<string, AssetDimensionState>>({});
for (const dim of dimensions.value) {
  dimensionStates[dim.key] = restoredSession.dimensions[dim.key] ?? createAssetDimensionState();
}

const initialTab = (route.query.tab as string) || restoredSession.active || props.dimensions?.[0] || 'site';
const active = ref(dimensions.value.some(d => d.key === initialTab) ? initialTab : dimensions.value[0]!.key);
const checkedRowKeys = ref<string[]>([]);
const dimension = computed(() => dimensionByKey(active.value));
const filterState = computed(() => dimensionStates[active.value]!);
if (typeof route.query.severity === 'string') {
  filterState.value.severity = route.query.severity.split(',').filter(Boolean);
}

const projectFilter = ref(restoredSession.projectId ?? '');
const projects = ref<Api.Project.Project[]>([]);
const projectOptions = computed(() => projects.value.map(p => ({ label: p.name, value: p.id })));
const effectiveProject = computed(() =>
  props.scope === 'global' ? projectFilter.value || undefined : props.projectId || undefined
);
const queryContext = computed(() => ({
  projectId: effectiveProject.value,
  scanId: props.scope === 'scan' ? props.scanId : undefined
}));

function persistSession() {
  if (typeof window === 'undefined') return;
  try {
    sessionStorage.setItem(
      sessionKey,
      JSON.stringify({ active: active.value, projectId: projectFilter.value, dimensions: dimensionStates })
    );
  } catch {
    // Storage can be disabled; the in-memory per-tab state still works.
  }
}
watch(dimensionStates, persistSession, { deep: true });
watch([active, projectFilter], persistSession);

/** tab badge counts: one aggregate request per scope (never N per-dimension calls) */
const counts = ref<Record<string, number>>({});
async function loadCounts() {
  const params = {
    project_id: effectiveProject.value,
    scan_id: props.scope === 'scan' ? props.scanId : undefined
  };
  const requests = [
    fetchAssetTypeCountsFiltered(params),
    ...dimensions.value.filter(dim => dim.source).map(dim => fetchAssetTypeCountsFiltered({ ...params, source: dim.source }))
  ];
  const responses = await Promise.all(requests);
  const next: Record<string, number> = { ...responses[0]?.data };
  dimensions.value.filter(dim => dim.source).forEach((dim, index) => {
    const scoped = responses[index + 1]?.data ?? {};
    next[`dimension:${dim.key}`] = dim.types.reduce((sum, type) => sum + (scoped[type] ?? 0), 0);
  });
  counts.value = next;
}
function dimensionCount(dim: AssetDimension) {
  if (dim.source) return counts.value[`dimension:${dim.key}`] ?? 0;
  return dim.types.reduce((sum, t) => sum + (counts.value[t] ?? 0), 0);
}

const queryFilters = computed(() => buildAssetListQuery(dimension.value, filterState.value, queryContext.value));
const { items, total, page, pageSize, pageSizes, loading, load, reload } = usePagedQuery<
  Api.Asset.Asset,
  Api.Asset.AssetQuery
>({
  filters: queryFilters,
  fetcher: async q => {
    const { data, error } = await fetchListAssetsPaged(q);
    return { data, error };
  }
});

// Restore each dimension's own pagination after the initial query has been created.
const restoredPage = filterState.value.page;
const restoredPageSize = filterState.value.pageSize;
if (pageSize.value !== restoredPageSize) pageSize.value = restoredPageSize;
if (page.value !== restoredPage) page.value = restoredPage;
watch(page, value => {
  filterState.value.page = value;
});
watch(pageSize, value => {
  filterState.value.pageSize = value;
});

let tabSwitchSeq = 0;
async function switchDimension(value: string | number) {
  const next = String(value);
  if (next === active.value || !dimensionStates[next]) return;
  const switchSeq = ++tabSwitchSeq;
  filterState.value.page = page.value;
  filterState.value.pageSize = pageSize.value;
  const targetPage = dimensionStates[next]!.page;
  const targetPageSize = dimensionStates[next]!.pageSize;
  active.value = next;
  await nextTick();
  if (switchSeq !== tabSwitchSeq) return;
  if (pageSize.value !== targetPageSize) {
    pageSize.value = targetPageSize;
    await nextTick();
  }
  if (switchSeq !== tabSwitchSeq) return;
  if (page.value !== targetPage) page.value = targetPage;
  else await load();
}

watch(active, () => {
  checkedRowKeys.value = [];
  if (props.syncUrl) {
    router.replace({
      query: { ...route.query, tab: active.value, severity: filterState.value.severity.join(',') || undefined }
    });
  }
});
watch(projectFilter, () => void loadCounts());
watch(
  () => filterState.value.severity.join(','),
  severity => {
    if (props.syncUrl) router.replace({ query: { ...route.query, severity: severity || undefined } });
  }
);

onMounted(() => {
  void loadCounts();
  if (props.showProjectFilter) {
    void fetchListProjects().then(({ data, error }) => {
      if (!error && data) projects.value = data;
    });
  }
});

function refresh() {
  void loadCounts();
  reload();
}

function resetFilters() {
  const pageSizeValue = filterState.value.pageSize;
  Object.assign(filterState.value, createAssetDimensionState(), { pageSize: pageSizeValue });
  checkedRowKeys.value = [];
  reload();
}

// ---------------------------------------------------------------------------
// row actions
// ---------------------------------------------------------------------------
const detailVisible = ref(false);
const detailAsset = ref<Api.Asset.Asset | null>(null);
const graphVisible = ref(false);
const graphAssetId = ref<string>();

function openDetail(row: Api.Asset.Asset) {
  detailAsset.value = row;
  detailVisible.value = true;
}
function openGraph(row: Api.Asset.Asset) {
  graphAssetId.value = row.id;
  graphVisible.value = true;
}
function goProfile(row: Api.Asset.Asset) {
  router.push({
    path: '/profile',
    query: { kind: profileKindForAssetType(row.type), subject: row.value, project_id: effectiveProject.value }
  });
}

// ---------------------------------------------------------------------------
// export and risk cruising use exactly the active dimension's filters
// ---------------------------------------------------------------------------
const exporting = ref(false);
async function exportCsv() {
  exporting.value = true;
  const { data, error } = await fetchListAssets({
    ...buildAssetListQuery(dimension.value, filterState.value, queryContext.value),
    limit: 1000
  });
  exporting.value = false;
  if (error || !data) {
    window.$message?.error('导出失败');
    return;
  }
  const rows = data.map(a => [a.type, a.value, a.source ?? '', a.last_seen, JSON.stringify(a.attrs ?? {})]);
  const csv = [
    'type,value,source,last_seen,attrs',
    ...rows.map(r => r.map(v => `"${String(v).replace(/"/g, '""')}"`).join(','))
  ].join('\n');
  const blob = new Blob([`﻿${csv}`], { type: 'text/csv;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `xlens-${active.value}-${Date.now()}.csv`;
  a.click();
  URL.revokeObjectURL(url);
  window.$message?.success(`已导出 ${rows.length} 条`);
}

const riskVisible = ref(false);
const canCruise = computed(() => dimensionIsScannable(dimension.value));
const riskAssetQuery = computed(() =>
  buildAssetSelectionQuery(dimension.value, filterState.value, { scanId: queryContext.value.scanId })
);

// ---------------------------------------------------------------------------
// columns (per-dimension presets)
// ---------------------------------------------------------------------------
function attrChips(row: Api.Asset.Asset, keys: string[]) {
  return keys
    .filter(k => row.attrs?.[k] !== undefined && row.attrs?.[k] !== '')
    .map(k =>
      h(
        'span',
        { class: 'rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs opacity-70' },
        `${k}: ${String(row.attrs![k])}`
      )
    );
}

function actionsColumn(width = 150) {
  return {
    title: '操作',
    key: 'actions',
    width,
    fixed: 'right' as const,
    render: (row: Api.Asset.Asset) =>
      h('div', { class: 'xl-row-actions' }, [
        h(NButton, { size: 'small', onClick: () => openDetail(row) }, { default: () => '详情' }),
        h(NButton, { size: 'small', onClick: () => goProfile(row) }, { default: () => '画像' }),
        h(NButton, { size: 'small', onClick: () => openGraph(row) }, { default: () => '图谱' })
      ])
  };
}

const selectable = computed(() => props.scope !== 'global' || canCruise.value);
const showBulkDelete = computed(() => props.scope !== 'global');
const deleting = ref(false);
async function bulkDelete() {
  deleting.value = true;
  const { data, error } = await fetchBulkDeleteAssets(checkedRowKeys.value);
  deleting.value = false;
  if (error) {
    window.$message?.error('批量删除失败');
    return;
  }
  window.$message?.success(`已删除 ${data?.deleted ?? 0} 条资产`);
  checkedRowKeys.value = [];
  refresh();
}

const columns = computed(() => {
  const preset = dimension.value.preset;
  if (preset === 'vulnerability') {
    return [
      {
        title: '漏洞名称',
        key: 'name',
        minWidth: 240,
        render: (row: Api.Asset.Asset) => {
          const name = String(row.attrs?.name ?? row.value);
          const tid = row.attrs?.template_id ? String(row.attrs.template_id) : '';
          const cve = row.attrs?.cve ? String(row.attrs.cve) : '';
          return h('div', { class: 'flex-col gap-2px' }, [
            h('a', { class: 'font-600 text-sm text-primary', onClick: () => openDetail(row) }, name),
            h('div', { class: 'flex gap-6px' }, [
              tid ? h('span', { class: 'font-mono text-xs opacity-50' }, tid) : null,
              cve ? h('span', { class: 'font-mono text-xs text-red-500' }, cve) : null
            ])
          ]);
        }
      },
      {
        title: '严重度',
        key: 'severity',
        width: 80,
        render: (row: Api.Asset.Asset) => {
          const sev = String(row.attrs?.severity ?? '').toLowerCase();
          const style = SEVERITY_STYLE[sev] ?? SEVERITY_STYLE.info;
          return h(
            NTag,
            { type: style.type, size: 'small', bordered: false, round: true },
            { default: () => style.label }
          );
        }
      },
      {
        title: '目标',
        key: 'target',
        minWidth: 200,
        render: (row: Api.Asset.Asset) =>
          h(
            'span',
            { class: 'font-mono text-sm' },
            String(row.attrs?.matched_url ?? row.value.split('@')[1] ?? row.value)
          )
      },
      {
        title: 'CVSS',
        key: 'cvss',
        width: 70,
        render: (row: Api.Asset.Asset) => (row.attrs?.cvss ? String(row.attrs.cvss) : '—')
      },
      {
        title: '发现时间',
        key: 'last_seen',
        width: 120,
        render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen)
      },
      {
        title: '操作',
        key: 'actions',
        width: 70,
        fixed: 'right' as const,
        render: (row: Api.Asset.Asset) =>
          h(NButton, { size: 'small', onClick: () => openDetail(row) }, { default: () => '详情' })
      }
    ];
  }
  if (preset === 'site') {
    return [
      {
        title: '站点',
        key: 'value',
        minWidth: 200,
        render: (row: Api.Asset.Asset) =>
          h('a', { class: 'font-mono text-sm text-primary', onClick: () => openDetail(row) }, row.value)
      },
      {
        title: '标题 / 状态',
        key: 'title',
        minWidth: 180,
        render: (row: Api.Asset.Asset) => {
          const title = row.attrs?.title ? String(row.attrs.title) : '';
          const status = row.attrs?.status_code ?? row.attrs?.status;
          return h('div', { class: 'flex items-center gap-6px' }, [
            status ? h(NTag, { size: 'small', bordered: false }, { default: () => String(status) }) : null,
            h('span', { class: 'text-sm truncate' }, title || '—')
          ]);
        }
      },
      {
        title: '指纹',
        key: 'tech',
        minWidth: 160,
        render: (row: Api.Asset.Asset) => {
          const tech = row.attrs?.technologies ?? row.attrs?.tech ?? row.attrs?.webserver;
          const list = Array.isArray(tech) ? tech : tech ? [tech] : [];
          if (!list.length) return '—';
          return h(
            'div',
            { class: 'flex flex-wrap gap-1' },
            list.slice(0, 4).map(t => h(NTag, { size: 'small', bordered: false }, { default: () => String(t) }))
          );
        }
      },
      {
        title: '最近发现',
        key: 'last_seen',
        width: 120,
        render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen)
      },
      actionsColumn()
    ];
  }
  if (preset === 'subdomain') {
    return [
      {
        title: '域名',
        key: 'value',
        minWidth: 220,
        render: (row: Api.Asset.Asset) =>
          h('a', { class: 'font-mono text-sm text-primary', onClick: () => openDetail(row) }, row.value)
      },
      { title: '类型', key: 'type', width: 100, render: (row: Api.Asset.Asset) => row.type },
      {
        title: '解析 / 属性',
        key: 'attrs',
        minWidth: 200,
        render: (row: Api.Asset.Asset) =>
          h('div', { class: 'flex flex-wrap gap-1' }, attrChips(row, ['ips', 'ip', 'cname', 'record_type']).slice(0, 4))
      },
      {
        title: '最近发现',
        key: 'last_seen',
        width: 120,
        render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen)
      },
      actionsColumn()
    ];
  }
  if (preset === 'endpoint') {
    return [
      {
        title: '端点',
        key: 'value',
        minWidth: 240,
        render: (row: Api.Asset.Asset) =>
          h('a', { class: 'font-mono text-sm text-primary', onClick: () => openDetail(row) }, row.value)
      },
      {
        title: '属性',
        key: 'attrs',
        minWidth: 200,
        render: (row: Api.Asset.Asset) =>
          h(
            'div',
            { class: 'flex flex-wrap gap-1' },
            attrChips(row, ['method', 'status_code', 'auth_required', 'params']).slice(0, 4)
          )
      },
      {
        title: '最近发现',
        key: 'last_seen',
        width: 120,
        render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen)
      },
      actionsColumn()
    ];
  }
  return [
    {
      title: '值',
      key: 'value',
      minWidth: 220,
      render: (row: Api.Asset.Asset) =>
        h('a', { class: 'font-mono text-sm text-primary', onClick: () => openDetail(row) }, row.value)
    },
    {
      title: '属性',
      key: 'attrs',
      minWidth: 240,
      render: (row: Api.Asset.Asset) => {
        const keys = row.attrs ? Object.keys(row.attrs).slice(0, 4) : [];
        if (!keys.length) return '—';
        return h('div', { class: 'flex flex-wrap gap-1' }, attrChips(row, keys));
      }
    },
    { title: '最近发现', key: 'last_seen', width: 120, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) },
    actionsColumn()
  ];
});

const tableColumns = computed(() => {
  if (!selectable.value) return columns.value;
  return [{ type: 'selection' as const, width: 36 }, ...columns.value];
});

const scopeHint = computed(() => {
  if (props.scope === 'project') return '本资产组范围';
  if (props.scope === 'scan') return '本次任务范围';
  return '全库范围';
});
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
    <div class="xl-toolbar">
      <NTag v-if="!compact" size="small" :bordered="false" type="info">{{ scopeHint }}</NTag>
      <NSelect
        v-if="!compact && showProjectFilter"
        v-model:value="projectFilter"
        :options="projectOptions"
        size="small"
        placeholder="全部资产组"
        clearable
        filterable
        style="width: 180px"
      />
      <div class="flex-1" />
      <span class="text-xs opacity-60">共 {{ total }} 条</span>
      <NButton v-if="canCruise" size="small" type="primary" @click="riskVisible = true">
        <template #icon><SvgIcon icon="mdi:shield-alert-outline" /></template>
        风险巡航
      </NButton>
      <NButton size="small" :loading="exporting" @click="exportCsv">
        <template #icon><SvgIcon icon="mdi:download-outline" /></template>
        导出 CSV
      </NButton>
      <NButton size="small" @click="refresh">
        <template #icon><SvgIcon icon="mdi:refresh" /></template>
        刷新
      </NButton>
    </div>

    <NTabs
      :value="active"
      type="card"
      size="small"
      class="xl-tabs asset-dimension-tabs"
      :tabs-padding="0"
      @update:value="switchDimension"
    >
      <NTab v-for="dim in dimensions" :key="dim.key" :name="dim.key">
        <span class="xl-tab-label">
          <SvgIcon :icon="dim.icon" class="text-14px" />
          {{ dim.label }}
          <span class="xl-tab-count">{{ dimensionCount(dim) }}</span>
        </span>
      </NTab>
    </NTabs>

    <div class="xl-filter-panel asset-filter-panel">
      <NInput
        v-model:value="filterState.search"
        class="asset-filter-search"
        :placeholder="dimension.searchPlaceholder ?? '搜索…'"
        size="small"
        clearable
        style="width: 200px"
      />
      <NInput
        v-model:value="filterState.source"
        placeholder="来源 source"
        size="small"
        clearable
        style="width: 130px"
      />
      <template v-for="field in dimension.filters" :key="field.key">
        <NSelect
          v-if="field.kind === 'status'"
          v-model:value="filterState.statusCodes"
          :options="STATUS_CODE_OPTIONS"
          size="small"
          placeholder="状态码"
          multiple
          clearable
          :max-tag-count="1"
          style="width: 145px"
        />
        <NSelect
          v-else-if="field.kind === 'auth'"
          :value="filterState.authRequired || null"
          :options="AUTH_REQUIRED_OPTIONS"
          size="small"
          placeholder="认证"
          clearable
          style="width: 125px"
          @update:value="filterState.authRequired = $event ?? ''"
        />
        <NInput
          v-else
          :value="filterState.attrs[field.key] ?? ''"
          :placeholder="field.placeholder ?? field.label"
          size="small"
          clearable
          style="width: 140px"
          @update:value="filterState.attrs[field.key] = $event"
        />
      </template>
      <NSelect
        v-if="dimension.severity"
        v-model:value="filterState.severity"
        :options="SEVERITY_OPTIONS"
        size="small"
        placeholder="全部严重度"
        multiple
        clearable
        style="width: 175px"
        :max-tag-count="2"
      />
      <NSelect
        :value="filterState.since || null"
        :options="SINCE_OPTIONS"
        size="small"
        placeholder="新增时间"
        clearable
        style="width: 150px"
        @update:value="filterState.since = $event ?? ''"
      />
      <NCheckbox v-if="dimension.key === 'vulnerability'" v-model:checked="filterState.includeSuppressed" size="small">
        显示误报
      </NCheckbox>
      <NButton size="small" @click="resetFilters">重置</NButton>
    </div>

    <div
      v-if="checkedRowKeys.length"
      class="xl-selection-bar"
    >
      <span class="text-sm">已选 {{ checkedRowKeys.length }} 条</span>
      <NButton v-if="canCruise" size="small" type="primary" @click="riskVisible = true">风险巡航</NButton>
      <NPopconfirm v-if="showBulkDelete" @positive-click="bulkDelete">
        <template #trigger>
          <NButton size="small" :loading="deleting">批量删除</NButton>
        </template>
        删除选中的 {{ checkedRowKeys.length }} 条资产及其关系边？
      </NPopconfirm>
      <NButton size="small" @click="checkedRowKeys = []">取消选择</NButton>
    </div>

    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checkedRowKeys"
        :columns="tableColumns"
        :data="items"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
        :scroll-x="1000"
        :row-key="(row: Api.Asset.Asset) => row.id"
      >
        <template #empty>
          <NEmpty description="暂无资产" size="large" class="py-12" />
        </template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <NPagination
        v-model:page="page"
        v-model:page-size="pageSize"
        :item-count="total"
        :page-sizes="pageSizes"
        show-size-picker
      >
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>
    </NCard>

    <AssetDetailDrawer v-model:show="detailVisible" :asset="detailAsset" @updated="refresh" />
    <AssetGraphDrawer v-model:show="graphVisible" :asset-id="graphAssetId" />
    <RiskCruiseModal
      v-if="canCruise"
      v-model:show="riskVisible"
      :scope="scope"
      :project-id="effectiveProject"
      :dimension-label="dimension.label"
      :selected-ids="checkedRowKeys"
      :filtered-count="total"
      :asset-query="riskAssetQuery"
    />
  </div>
</template>

<style scoped>
.asset-dimension-tabs :deep(.n-tabs-nav) {
  padding: 0 4px;
  overflow: visible;
}

/* 12 个维度在窄屏/任务详情 compact 布局下会超出宽度；让页签横向滚动，
   而不是被裁掉。 */
.asset-dimension-tabs :deep(.n-tabs-nav-scroll-wrapper) {
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: thin;
}

.asset-dimension-tabs :deep(.n-tabs-nav-scroll-content) {
  min-width: max-content;
}
</style>
