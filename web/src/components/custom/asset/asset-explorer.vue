<script setup lang="ts">
import { computed, h, nextTick, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NButton, NDropdown, NTag } from 'naive-ui';
import {
  fetchAllAssets,
  fetchListAssetsPaged,
  fetchAssetTypeCountsFiltered,
  fetchListProjects,
  fetchBulkDeleteAssets
} from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';
import { csvCell } from '@/utils/csv';
import AssetGraphDrawer from '@/components/custom/asset-graph-drawer/index.vue';
import SvgIcon from '@/components/custom/svg-icon.vue';
import AssetDetailDrawer from './asset-detail-drawer.vue';
import RiskCruiseModal from './risk-cruise-modal.vue';
import {
  ASSET_DIMENSIONS,
  SEVERITY_OPTIONS,
  SEVERITY_STYLE,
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
import { csvQuery, enumQuery, stringQuery, useRouteQueryState } from '@/composables/useRouteQueryState';
import { DRAWER_WIDTH } from '@/constants/ui';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite } = useCapabilities();
const props = withDefaults(
  defineProps<{
    /** data scope: whole platform / one asset group / one scan */
    scope?: 'global' | 'project' | 'scan';
    projectId?: string;
    scanId?: string;
    /** show the project filter — global scope only */
    showProjectFilter?: boolean;
    /** restrict the visible dimensions */
    dimensions?: string[];
    /** sync the active tab + severity into the URL (deep links) */
    syncUrl?: boolean;
    /** optional page title, used by project detail */
    title?: string;
    /** compact mode hides the scope hint, not list actions */
    compact?: boolean;
    /** 页面外层已经有 PageHero 标题时，隐藏组件自带的标题 */
    hideTitle?: boolean;
  }>(),
  {
    scope: 'global',
    projectId: '',
    scanId: '',
    dimensions: () => [],
    title: '',
    compact: false,
    hideTitle: false
  }
);

const route = useRoute();
const router = useRouter();

const dimensions = computed<AssetDimension[]>(() => {
  if (!props.dimensions?.length) return ASSET_DIMENSIONS;
  return ASSET_DIMENSIONS.filter(d => props.dimensions!.includes(d.key));
});

// 高频维度直出 Tab，低频维度收进"更多"下拉（16 个维度一行放不下）
const primaryDims = computed(() => dimensions.value.filter(d => !d.minor));
const minorDims = computed(() => dimensions.value.filter(d => d.minor));

const sessionKey = `xlens:asset-explorer:${props.scope}:${props.scanId || props.projectId || 'all'}`;
const restoredSession = parseAssetExplorerSession(
  typeof window === 'undefined' ? null : sessionStorage.getItem(sessionKey)
);
const dimensionStates = reactive<Record<string, AssetDimensionState>>({});
for (const dim of dimensions.value) {
  dimensionStates[dim.key] = restoredSession.dimensions[dim.key] ?? createAssetDimensionState();
}

const requestedTab = (typeof route.query.tab === 'string' ? route.query.tab : '') || restoredSession.active;
const fallbackTab = dimensions.value.some(dim => dim.key === requestedTab) ? requestedTab! : dimensions.value[0]!.key;
const severityCodec = csvQuery(
  [],
  SEVERITY_OPTIONS.map(option => option.value)
);
const initialSeverity = route.query.severity === undefined ? null : severityCodec.parse(route.query.severity);

/**
 * The active dimension, asset group and severity are shareable view state.
 * Pagination and per-dimension filters remain in sessionStorage so Back can
 * restore the exact working context without turning the URL into a dump.
 */
const routeState = useRouteQueryState(
  {
    tab: enumQuery(
      dimensions.value.map(dim => dim.key),
      fallbackTab
    ),
    project_id: stringQuery(props.scope === 'global' ? (restoredSession.projectId ?? '') : ''),
    severity: severityCodec
  },
  { enabled: Boolean(props.syncUrl) }
);

const active = ref(routeState.tab);
const checkedRowKeys = ref<string[]>([]);
const dimension = computed(() => dimensionByKey(active.value));
const filterState = computed(() => dimensionStates[active.value]!);
if (initialSeverity?.length) {
  filterState.value.severity = [...initialSeverity];
}

const projectFilter = computed<string>({
  get: () => (props.scope === 'global' ? routeState.project_id : ''),
  set: value => {
    if (props.scope === 'global') routeState.project_id = value ?? '';
  }
});
const projects = ref<Api.Project.Project[]>([]);
const projectOptions = computed(() => [
  { label: '全部项目', value: '' },
  ...projects.value.map(p => ({ label: p.name, value: p.id }))
]);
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
    ...dimensions.value
      .filter(dim => dim.source)
      .map(dim => fetchAssetTypeCountsFiltered({ ...params, source: dim.source }))
  ];
  const responses = await Promise.all(requests);
  const next: Record<string, number> = { ...responses[0]?.data };
  dimensions.value
    .filter(dim => dim.source)
    .forEach((dim, index) => {
      const scoped = responses[index + 1]?.data ?? {};
      next[`dimension:${dim.key}`] = dim.types.reduce((sum, type) => sum + (scoped[type] ?? 0), 0);
    });
  counts.value = next;
}
function dimensionCount(dim: AssetDimension) {
  if (dim.source) return counts.value[`dimension:${dim.key}`] ?? 0;
  return dim.types.reduce((sum, t) => sum + (counts.value[t] ?? 0), 0);
}

const activeMinorDim = computed(() => (dimension.value.minor ? dimension.value : null));
const minorOptions = computed(() =>
  minorDims.value.map(dim => ({
    key: dim.key,
    label: `${dim.label}（${dimensionCount(dim)}）`
  }))
);

const queryFilters = computed(() => buildAssetListQuery(dimension.value, filterState.value, queryContext.value));
const { items, total, page, pageSize, pageSizes, loading, load, reload } = usePagedQuery<
  Api.Asset.Asset,
  Api.Asset.AssetQuery
>({
  filters: queryFilters,
  filterDebounce: 350,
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
  if (routeState.tab !== active.value) routeState.tab = active.value;
  const severity = filterState.value.severity.join(',');
  if (routeState.severity.join(',') !== severity) routeState.severity = severity ? severity.split(',') : [];
});
watch(projectFilter, () => void loadCounts());
watch(
  () => filterState.value.severity.join(','),
  severity => {
    if (routeState.severity.join(',') !== severity) routeState.severity = severity ? severity.split(',') : [];
  }
);
watch(
  () => routeState.tab,
  next => {
    if (next !== active.value) void switchDimension(next);
  }
);
watch(
  () => routeState.severity.join(','),
  severity => {
    if (filterState.value.severity.join(',') !== severity) {
      filterState.value.severity = severity ? severity.split(',') : [];
    }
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

/** 当前维度是否有任何筛选条件（用于「重置」按钮的可用态） */
const hasFilters = computed(() => {
  const state = filterState.value;
  return Boolean(
    state.search.trim() ||
    state.source.trim() ||
    state.since ||
    state.severity.length ||
    state.statusCodes.length ||
    state.authRequired ||
    Object.values(state.attrs).some(value => value.trim())
  );
});

function resetFilters() {
  const pageSizeValue = filterState.value.pageSize;
  Object.assign(filterState.value, createAssetDimensionState(), { pageSize: pageSizeValue });
  void reload();
}

// ---------------------------------------------------------------------------
// 高级筛选（按维度渲染 catalog.filters 里声明的字段）
// ---------------------------------------------------------------------------
const advancedVisible = ref(false);
const advancedDraft = ref<AssetDimensionState>(createAssetDimensionState());

const advancedCount = computed(() => {
  const state = filterState.value;
  return (
    Object.values(state.attrs).filter(value => value.trim()).length +
    (state.since ? 1 : 0) +
    (state.authRequired ? 1 : 0) +
    (state.statusCodes.length ? 1 : 0) +
    (state.includeSuppressed ? 1 : 0)
  );
});

function openAdvanced() {
  advancedDraft.value = JSON.parse(JSON.stringify(filterState.value)) as AssetDimensionState;
  advancedVisible.value = true;
}

function applyAdvanced() {
  Object.assign(filterState.value, advancedDraft.value);
  advancedVisible.value = false;
  void reload();
}

function clearAdvanced() {
  advancedDraft.value = createAssetDimensionState();
}

const sinceOptions = [
  { label: '全部时间', value: '' },
  { label: '近 24 小时', value: '24h' },
  { label: '近 7 天', value: '7d' },
  { label: '近 30 天', value: '30d' }
];

const severityOptions = SEVERITY_OPTIONS;

/** 状态码筛选（如 200,302）→ 数字数组 */
function statusCodeModel(): string {
  return advancedDraft.value.statusCodes.join(', ');
}
function setStatusCodes(text: string) {
  advancedDraft.value.statusCodes = text
    .split(/[,，\s]+/)
    .map(item => Number(item.trim()))
    .filter(code => Number.isInteger(code) && code >= 100 && code <= 599);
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
  const { data, error } = await fetchAllAssets(
    buildAssetListQuery(dimension.value, filterState.value, queryContext.value)
  );
  exporting.value = false;
  if (error || !data) {
    window.$message?.error('导出失败');
    return;
  }
  const rows = data.map(a => [a.type, a.value, a.source ?? '', a.last_seen, JSON.stringify(a.attrs ?? {})]);
  const csv = [
    'type,value,source,last_seen,attrs',
    ...rows.map(r => r.map(v => csvCell(v)).join(','))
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
const canCruise = computed(() => canWrite.value && dimensionIsScannable(dimension.value));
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
        { class: 'rounded bg-[var(--xl-inset)] px-1.5 py-0.5 font-mono text-xs text-secondary' },
        `${k}: ${String(row.attrs![k])}`
      )
    );
}

function actionsColumn(width = 116) {
  return {
    title: '操作',
    key: 'actions',
    width,
    fixed: 'right' as const,
    render: (row: Api.Asset.Asset) =>
      h('div', { class: 'xl-row-actions' }, [
        h(
          NButton,
          { size: 'small', text: true, type: 'primary', onClick: () => openDetail(row) },
          { default: () => '详情' }
        ),
        h(
          NDropdown,
          {
            trigger: 'click',
            options: [
              { label: '资产画像', key: 'profile' },
              { label: '关联图谱', key: 'graph' }
            ],
            onSelect: (key: string) => (key === 'profile' ? goProfile(row) : openGraph(row))
          },
          {
            default: () =>
              h(
                NButton,
                { size: 'small', quaternary: true, circle: true, 'aria-label': '更多资产操作' },
                { icon: () => h(SvgIcon, { icon: 'mdi:dots-horizontal' }) }
              )
          }
        )
      ])
  };
}

const selectable = computed(() => canWrite.value && (props.scope !== 'global' || canCruise.value));
const showBulkDelete = computed(() => canWrite.value && props.scope !== 'global');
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
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) => {
          const name = String(row.attrs?.name ?? row.value);
          const tid = row.attrs?.template_id ? String(row.attrs.template_id) : '';
          const cve = row.attrs?.cve ? String(row.attrs.cve) : '';
          return h('div', { class: 'flex-col gap-2px' }, [
            h('a', { class: 'font-600 text-sm text-primary', onClick: () => openDetail(row) }, name),
            h('div', { class: 'flex gap-6px' }, [
              tid ? h('span', { class: 'font-mono text-xs opacity-50' }, tid) : null,
              cve ? h('span', { class: 'font-mono text-xs text-error' }, cve) : null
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
        ellipsis: { tooltip: true },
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
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) =>
          h(
            'a',
            {
              class: 'block truncate font-mono text-sm text-primary',
              title: row.value,
              onClick: () => openDetail(row)
            },
            row.value
          )
      },
      {
        title: '标题 / 状态',
        key: 'title',
        minWidth: 180,
        ellipsis: { tooltip: true },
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
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) => {
          const tech = row.attrs?.technologies ?? row.attrs?.tech ?? row.attrs?.webserver;
          const list = Array.isArray(tech) ? tech : tech ? [tech] : [];
          if (!list.length) return '—';
          return h(
            'div',
            { class: 'flex flex-nowrap gap-1 overflow-hidden', title: list.join(', ') },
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
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) =>
          h(
            'a',
            {
              class: 'block truncate font-mono text-sm text-primary',
              title: row.value,
              onClick: () => openDetail(row)
            },
            row.value
          )
      },
      { title: '类型', key: 'type', width: 100, render: (row: Api.Asset.Asset) => row.type },
      {
        title: '解析 / 属性',
        key: 'attrs',
        minWidth: 200,
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) => {
          const keys = ['ips', 'ip', 'cname', 'record_type'];
          const titleText = keys
            .filter(k => row.attrs?.[k] !== undefined && row.attrs?.[k] !== '')
            .map(k => `${k}: ${String(row.attrs![k])}`)
            .join(', ');
          // chips 是 VNode 不能直接 join 成 title，会显示 [object Object]
          return h(
            'div',
            { class: 'flex flex-nowrap gap-1 overflow-hidden', title: titleText },
            attrChips(row, keys).slice(0, 4)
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
  if (preset === 'endpoint') {
    return [
      {
        title: '端点',
        key: 'value',
        minWidth: 240,
        ellipsis: { tooltip: true },
        render: (row: Api.Asset.Asset) =>
          h(
            'a',
            {
              class: 'block truncate font-mono text-sm text-primary',
              title: row.value,
              onClick: () => openDetail(row)
            },
            row.value
          )
      },
      {
        title: '属性',
        key: 'attrs',
        minWidth: 200,
        ellipsis: { tooltip: true },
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
      ellipsis: { tooltip: true },
      render: (row: Api.Asset.Asset) =>
        h(
          'a',
          { class: 'block truncate font-mono text-sm text-primary', title: row.value, onClick: () => openDetail(row) },
          row.value
        )
    },
    {
      title: '属性',
      key: 'attrs',
      minWidth: 240,
      ellipsis: { tooltip: true },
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

defineExpose({ counts, switchDimension, dimensions: primaryDims });
</script>

<template>
  <div class="asset-explorer h-full">
    <NCard size="small" class="card-wrapper asset-filter-card">
      <NFlex :wrap="true" align="center" :size="8">
        <span v-if="title && !hideTitle" class="xl-page-title min-w-0 truncate">
          <SvgIcon icon="mdi:folder-outline" class="shrink-0 text-20px" />
          {{ title }}
        </span>
        <span v-else-if="!compact && !hideTitle && scope === 'global'" class="xl-page-title">
          <SvgIcon icon="mdi:magnify-scan" class="text-20px" />
          资产搜索
        </span>
        <NSelect
          v-if="!compact && showProjectFilter"
          v-model:value="projectFilter"
          :options="projectOptions"
          placeholder="全部项目"
          clearable
          filterable
          class="asset-project-filter"
          :input-props="{ 'aria-label': '按项目筛选' }"
        />
        <NInputGroup class="asset-query-input">
          <NInput
            v-model:value="filterState.search"
            clearable
            placeholder="搜索 URL / 标题 / 指纹 / 来源"
            :input-props="{ 'aria-label': '搜索资产' }"
            @keyup.enter="reload()"
          >
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px text-tertiary" /></template>
          </NInput>
          <NButton type="primary" :loading="loading" @click="reload()">搜索</NButton>
        </NInputGroup>
        <NBadge :value="advancedCount" :show="advancedCount > 0" :offset="[-2, 2]">
          <NButton secondary @click="openAdvanced">
            <template #icon><SvgIcon icon="mdi:filter-variant" /></template>
            高级筛选
          </NButton>
        </NBadge>
        <NButton quaternary :disabled="!hasFilters" @click="resetFilters">
          <template #icon><SvgIcon icon="mdi:filter-off-outline" /></template>
          重置
        </NButton>
        <div class="flex-1" />
        <slot name="actions" />
        <NButton secondary :loading="exporting" @click="exportCsv">
          <template #icon><SvgIcon icon="mdi:download-outline" /></template>
          导出
        </NButton>
      </NFlex>
    </NCard>

    <NCard
      size="small"
      class="card-wrapper asset-list-card"
      :class="{ 'is-empty': !loading && !items.length }"
      content-class="asset-list-card__content"
    >
      <NFlex align="center" :wrap="false" class="asset-tabs-row">
        <NTabs
          :value="activeMinorDim ? undefined : active"
          type="line"
          class="asset-dimension-tabs min-w-0 flex-1"
          :tabs-padding="0"
          @update:value="switchDimension"
        >
          <NTab v-for="dim in primaryDims" :key="dim.key" :name="dim.key">
            <span class="asset-tab-label">
              <SvgIcon :icon="dim.icon" />
              {{ dim.label }}
              <span class="asset-tab-count">({{ dimensionCount(dim) }})</span>
            </span>
          </NTab>
        </NTabs>
        <NDropdown v-if="minorDims.length" trigger="click" :options="minorOptions" @select="switchDimension">
          <NButton quaternary :type="activeMinorDim ? 'primary' : 'default'" aria-label="更多资产维度">
            <span class="flex-y-center gap-4px">
              <SvgIcon :icon="activeMinorDim?.icon ?? 'mdi:dots-horizontal'" />
              {{ activeMinorDim?.label ?? '更多' }}
              <SvgIcon icon="mdi:chevron-down" />
            </span>
          </NButton>
        </NDropdown>
      </NFlex>

      <NAlert v-if="checkedRowKeys.length" type="info" size="small" class="asset-selection">
        <NFlex align="center" justify="space-between" :wrap="true" :size="8" class="w-full">
          <span>已选 {{ checkedRowKeys.length }} 条资产</span>
          <NFlex :size="8">
            <NButton v-if="canCruise" size="small" type="primary" @click="riskVisible = true">风险巡航</NButton>
            <NPopconfirm v-if="showBulkDelete" @positive-click="bulkDelete">
              <template #trigger>
                <NButton size="small" :loading="deleting">批量删除</NButton>
              </template>
              删除选中的 {{ checkedRowKeys.length }} 条资产及其关系边？
            </NPopconfirm>
            <NButton size="small" @click="checkedRowKeys = []">取消选择</NButton>
          </NFlex>
        </NFlex>
      </NAlert>

      <div
        class="asset-data-region"
        :class="{ 'is-empty': !loading && !items.length }"
        role="region"
        :aria-label="`${dimension.label}列表`"
        tabindex="0"
      >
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
            <NEmpty size="small" :description="`暂无${dimension.label}，可清空搜索或切换维度查看`">
              <template v-if="hasFilters" #extra>
                <NButton size="small" @click="resetFilters">清空筛选</NButton>
              </template>
            </NEmpty>
          </template>
        </NDataTable>
      </div>

      <template #footer>
        <NFlex justify="end" class="asset-pagination">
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

    <NDrawer v-model:show="advancedVisible" :width="DRAWER_WIDTH.detail" placement="right">
      <NDrawerContent :title="`高级筛选 · ${dimension.label}`" closable>
        <NForm label-placement="top" class="flex flex-col gap-16px">
          <NFormItem
            v-for="field in dimension.filters ?? []"
            :key="field.key"
            :label="field.label"
            :show-feedback="false"
          >
            <NSelect
              v-if="field.kind === 'auth'"
              v-model:value="advancedDraft.authRequired"
              :options="[
                { label: '全部', value: '' },
                { label: '需要认证', value: 'true' },
                { label: '无需认证', value: 'false' }
              ]"
              clearable
            />
            <NInput
              v-else-if="field.kind === 'status'"
              :value="statusCodeModel()"
              clearable
              placeholder="200, 302, 403"
              @update:value="setStatusCodes"
            />
            <NInput
              v-else
              v-model:value="advancedDraft.attrs[field.key]"
              clearable
              :placeholder="field.placeholder || field.label"
            />
          </NFormItem>

          <NFormItem v-if="dimension.severity" label="风险等级" :show-feedback="false">
            <NSelect
              v-model:value="advancedDraft.severity"
              :options="severityOptions"
              multiple
              clearable
              placeholder="全部等级"
            />
          </NFormItem>

          <NFormItem label="发现时间" :show-feedback="false">
            <NSelect v-model:value="advancedDraft.since" :options="sinceOptions" />
          </NFormItem>

          <NFormItem v-if="dimension.key === 'vulnerability'" label="包含已抑制" :show-feedback="false">
            <NSwitch v-model:value="advancedDraft.includeSuppressed" size="small" />
          </NFormItem>
        </NForm>

        <template #footer>
          <div class="flex items-center justify-between">
            <NButton quaternary @click="clearAdvanced">清空条件</NButton>
            <div class="flex gap-8px">
              <NButton @click="advancedVisible = false">取消</NButton>
              <NButton type="primary" @click="applyAdvanced">应用筛选</NButton>
            </div>
          </div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped>
.asset-explorer {
  display: flex;
  min-height: 0;
  flex-direction: column;
  gap: 16px;
}

.asset-filter-card {
  flex-shrink: 0;
  container: asset-filter / inline-size;
}

.asset-project-filter {
  width: 180px;
  flex-shrink: 0;
}

.asset-query-input {
  min-width: 240px;
  max-width: 680px;
  flex: 1 1 360px;
}

.asset-list-card {
  min-height: 0;
  flex: 1;
}

.asset-list-card.is-empty {
  flex: 0 0 auto;
}

:deep(.asset-list-card__content) {
  display: flex;
  height: 100%;
  min-height: 0;
  flex-direction: column;
  padding: 0;
}

.asset-tabs-row {
  flex-shrink: 0;
  padding: 0 12px;
  border-bottom: 1px solid var(--xl-border);
}

.asset-tab-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}

.asset-tab-count {
  color: var(--xl-text-tertiary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.asset-selection {
  flex-shrink: 0;
  margin: 12px 12px 0;
}

.asset-data-region {
  min-height: 0;
  flex: 1;
  overflow: hidden;
}

.asset-data-region.is-empty {
  min-height: 260px;
  flex: 0 0 auto;
}

.asset-pagination {
  overflow-x: auto;
}

/* 页签保持单行，空间不足时在组件内部横向滚动。 */
.asset-dimension-tabs :deep(.n-tabs-nav-scroll-wrapper) {
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: thin;
}

.asset-dimension-tabs :deep(.n-tabs-nav-scroll-content) {
  min-width: max-content;
}

@container asset-filter (width < 640px) {
  .asset-project-filter,
  .asset-query-input {
    width: 100%;
    max-width: none;
    flex-basis: 100%;
  }
}
</style>
