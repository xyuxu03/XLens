<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import { fetchListAssetsPaged, fetchListProjects } from '@/service/api';
import { formatFromNow, profileKindForAssetType } from '@/utils/format';
import AssetGraphDrawer from '@/components/custom/asset-graph-drawer/index.vue';
import { NTag, NDrawer, NDrawerContent, NCode, NCollapse, NCollapseItem } from 'naive-ui';

const props = defineProps<{
  /** asset types to list; empty = all types (全部资产视图) */
  types?: Api.Asset.AssetType[];
  /** project scoping (project detail / per-project views) */
  projectId?: string;
  /** lock the list to one scan's yield (scan detail view) */
  scanId?: string;
  /** show the project filter select (全部资产 page) */
  showProjectFilter?: boolean;
  /** override the header title (scan detail injects its own summary instead) */
  title?: string;
}>();

const router = useRouter();

const pageSizes = [50, 100, 200];
const pageSize = ref(50);

/** 单类型页标题/图标（types.length===1 时显示；多类型合并页显示「资产」） */
const TYPE_META: Partial<Record<Api.Asset.AssetType, { label: string; icon: string }>> = {
  domain: { label: '域名资产', icon: 'mdi:dns-outline' },
  subdomain: { label: '子域名资产', icon: 'mdi:sitemap-outline' },
  ip: { label: 'IP 资产', icon: 'mdi:ip-network-outline' },
  cidr: { label: 'CIDR 资产', icon: 'mdi:ip-network' },
  port: { label: '端口资产', icon: 'mdi:ethernet' },
  service: { label: '服务资产', icon: 'mdi:server-network-outline' },
  url: { label: 'URL 资产', icon: 'mdi:link-variant' },
  webapp: { label: 'Web 应用', icon: 'mdi:web' },
  endpoint: { label: '端点资产', icon: 'mdi:link-variant' },
  technology: { label: '技术栈', icon: 'mdi:application-brackets-outline' },
  certificate: { label: '证书资产', icon: 'mdi:certificate-outline' },
  asn: { label: 'ASN 资产', icon: 'mdi:router-network' },
  cdn: { label: 'CDN 资产', icon: 'mdi:cloud-outline' },
  waf: { label: 'WAF 资产', icon: 'mdi:shield-outline' },
  vulnerability: { label: '漏洞', icon: 'mdi:bug-outline' },
  secret: { label: '敏感信息', icon: 'mdi:key-outline' }
};
const typeTitle = computed(() => props.title ?? (props.types?.length === 1 ? TYPE_META[props.types[0]!]?.label ?? '资产' : '全部资产'));
const typeIcon = computed(() =>
  props.types?.length === 1 ? TYPE_META[props.types[0]!]?.icon ?? 'mdi:circle-medium' : 'mdi:database-outline'
);

/** 是否漏洞视图（决定是否显示 severity 筛选和结构化列） */
const isVulnView = computed(() => props.types?.length === 1 && props.types[0] === 'vulnerability');

/** 是否锁定单类型（隐藏类型切换下拉） */
const isLockedType = computed(() => (props.types?.length ?? 0) > 0);

/** 类型筛选下拉（仅"全部资产"页显示） */
const typeFilterOptions = Object.entries(TYPE_META).map(([v, m]) => ({ label: m!.label, value: v }));
const typeFilter = ref<string>('');

/** severity 筛选（仅漏洞视图） */
const severityOptions = [
  { label: '严重', value: 'critical' },
  { label: '高危', value: 'high' },
  { label: '中危', value: 'medium' },
  { label: '低危', value: 'low' },
  { label: '信息', value: 'info' }
];
const severityFilter = ref<string[]>([]);

const loading = ref(false);
const assets = ref<Api.Asset.Asset[]>([]);
const projectFilter = ref('');
const sinceRange = ref<string | null>(null);
const searchInput = ref('');
const search = ref('');
const page = ref(1);
const total = ref(0);
const graphVisible = ref(false);
const graphAssetId = ref<string | undefined>(undefined);

/** 详情抽屉 */
const detailVisible = ref(false);
const detailAsset = ref<Api.Asset.Asset | null>(null);

function openGraph(asset: Api.Asset.Asset) {
  graphAssetId.value = asset.id;
  graphVisible.value = true;
}

function openDetail(asset: Api.Asset.Asset) {
  detailAsset.value = asset;
  detailVisible.value = true;
}

/** server-side paging with the total envelope (with_total=1) */
async function load() {
  loading.value = true;
  const types = typeFilter.value ? [typeFilter.value as Api.Asset.AssetType] : (props.types ?? []);
  const { data, error } = await fetchListAssetsPaged({
    limit: pageSize.value,
    offset: (page.value - 1) * pageSize.value,
    type: types.join(','),
    project_id: projectFilter.value || props.projectId,
    scan_id: props.scanId,
    since: sinceRange.value || undefined,
    search: search.value || undefined,
    severity: isVulnView.value && severityFilter.value.length > 0 ? severityFilter.value.join(',') : undefined
  });
  if (!error && data) {
    assets.value = data.items ?? [];
    total.value = data.total ?? 0;
  } else if (error) {
    assets.value = [];
    total.value = 0;
  }
  loading.value = false;
}

onMounted(() => {
  load();
  if (props.showProjectFilter) void loadProjects();
});

/** 项目筛选下拉（仅 showProjectFilter 时拉取） */
const projectOptions = ref<{ label: string; value: string }[]>([]);
async function loadProjects() {
  const { data, error } = await fetchListProjects();
  if (!error && data) projectOptions.value = data.map(p => ({ label: p.name, value: String(p.seq) }));
}
watch(() => [props.types, props.projectId, props.scanId], () => {
  page.value = 1;
  load();
});
// Filter changes reset to page 1; page change just loads (no reset).
watch([sinceRange, typeFilter, severityFilter], () => {
  page.value = 1;
  load();
});
watch(page, () => {
  load();
});

let debounce: ReturnType<typeof setTimeout> | null = null;
watch(searchInput, v => {
  if (debounce) clearTimeout(debounce);
  debounce = setTimeout(() => {
    search.value = v.trim();
    page.value = 1;
    if (page.value === 1) load();
  }, 400);
});

function goProfile(asset: Api.Asset.Asset) {
  if (asset.type === 'secret' && asset.attrs?.from) {
    try {
      const u = new URL(String(asset.attrs.from));
      const scheme = u.protocol.replace(/:$/, '');
      router.push({ path: '/profile', query: { kind: 'webapp', subject: `${scheme}://${u.host}` } });
      return;
    } catch {
      /* fall through to the default mapping */
    }
  }
  router.push({ path: '/profile', query: { kind: profileKindForAssetType(asset.type), subject: asset.value } });
}

/** severity → 颜色映射 */
const SEVERITY_STYLE: Record<string, { type: 'error' | 'warning' | 'info' | 'success' | 'default'; label: string }> = {
  critical: { type: 'error', label: '严重' },
  high: { type: 'error', label: '高危' },
  medium: { type: 'warning', label: '中危' },
  low: { type: 'info', label: '低危' },
  info: { type: 'default', label: '信息' }
};

/** 通用列（非漏洞类型） */
const genericColumns = [
  {
    title: '值',
    key: 'value',
    render: (row: Api.Asset.Asset) => h('a', { class: 'font-mono text-sm text-primary', onClick: () => openDetail(row) }, row.value)
  },
  {
    title: '属性',
    key: 'attrs',
    render: (row: Api.Asset.Asset) => {
      const keys = row.attrs ? Object.keys(row.attrs).slice(0, 5) : [];
      if (!keys.length) return '—';
      return h(
        'div',
        { class: 'flex flex-wrap gap-1' },
        keys.map(k => h('span', { class: 'rounded bg-gray-100 px-1.5 py-0.5 font-mono text-xs opacity-70' }, `${k}: ${String(row.attrs![k])}`))
      );
    }
  },
  { title: '最近发现', key: 'last_seen', width: 130, render: (row: Api.Asset.Asset) => formatFromNow(row.last_seen) },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    render: (row: Api.Asset.Asset) =>
      h('div', { class: 'flex gap-2' }, [
        h('a', { class: 'text-sm text-primary', onClick: () => openDetail(row) }, '详情'),
        h('a', { class: 'text-sm text-primary', onClick: () => goProfile(row) }, '画像'),
        h('a', { class: 'text-sm text-primary', onClick: () => openGraph(row) }, '图谱')
      ])
  }
];

/** 漏洞专用列（结构化展示） */
const vulnColumns = [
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
        h('div', { class: 'flex gap-2px' }, [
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
      return h(NTag, { type: style.type, size: 'small', bordered: false, round: true }, { default: () => style.label });
    }
  },
  {
    title: '目标',
    key: 'target',
    minWidth: 200,
    render: (row: Api.Asset.Asset) => {
      const matched = row.attrs?.matched_url ? String(row.attrs.matched_url) : '';
      return h('span', { class: 'font-mono text-sm' }, matched || row.value.split('@')[1] || row.value);
    }
  },
  {
    title: 'CVSS',
    key: 'cvss',
    width: 60,
    render: (row: Api.Asset.Asset) => (row.attrs?.cvss ? String(row.attrs.cvss) : '—')
  },
  {
    title: '操作',
    key: 'actions',
    width: 80,
    render: (row: Api.Asset.Asset) => h('a', { class: 'text-sm text-primary', onClick: () => openDetail(row) }, '详情')
  }
];

const columns = computed(() => (isVulnView.value ? vulnColumns : genericColumns));
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <!-- 标题栏 -->
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="typeIcon" class="text-20px" />
        {{ typeTitle }}
      </span>
      <NSelect
        v-if="showProjectFilter"
        v-model:value="projectFilter"
        :options="projectOptions"
        size="small"
        placeholder="全部项目"
        clearable
        style="width: 180px"
        class="shrink-0"
      />
      <!-- 类型切换仅"全部资产"页显示，单类型页不显示 -->
      <NSelect
        v-if="!isLockedType"
        v-model:value="typeFilter"
        :options="typeFilterOptions"
        size="small"
        placeholder="全部类型"
        style="width: 150px"
        class="shrink-0"
      />
      <!-- 漏洞视图：severity 多选筛选 -->
      <NSelect
        v-if="isVulnView"
        v-model:value="severityFilter"
        :options="severityOptions"
        size="small"
        placeholder="全部严重度"
        multiple
        clearable
        style="width: 180px"
        class="shrink-0"
        :max-tag-count="2"
      />
      <NSelect
        v-model:value="sinceRange"
        size="small"
        placeholder="全部时间"
        style="width: 150px"
        clearable
        class="shrink-0"
        :options="[
          { label: '近 24 小时新增', value: '24h' },
          { label: '近 7 天新增', value: '7d' },
          { label: '近 30 天新增', value: '30d' }
        ]"
      />
      <div class="flex-1" />
      <NInput v-model:value="searchInput" placeholder="搜索…" size="small" clearable style="width: 200px" class="shrink-0" />
      <NButton size="small" @click="load" class="shrink-0">
        <template #icon><SvgIcon icon="mdi:refresh" /></template>
        刷新
      </NButton>
    </div>

    <!-- 表格区 -->
    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        :columns="columns"
        :data="assets"
        :loading="loading"
        :bordered="false"
        size="small"
        :single-line="false"
        flex-height
        class="h-full"
      >
        <template #empty>
          <NEmpty description="暂无资产" size="large" class="py-12" />
        </template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker @update:page-size="page = 1; load()">
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <AssetGraphDrawer v-model:show="graphVisible" :asset-id="graphAssetId" />

    <!-- 资产/漏洞详情抽屉 -->
    <NDrawer v-model:show="detailVisible" :width="640" placement="right">
      <NDrawerContent v-if="detailAsset" :title="detailAsset.type === 'vulnerability' ? '漏洞详情' : '资产详情'" closable>
        <!-- 漏洞详情 -->
        <template v-if="detailAsset.type === 'vulnerability'">
          <div class="flex-col gap-16px">
            <!-- 标题 + severity -->
            <div class="flex items-center gap-8px">
              <NTag
                v-if="detailAsset.attrs?.severity"
                :type="SEVERITY_STYLE[String(detailAsset.attrs.severity).toLowerCase()]?.type ?? 'default'"
                size="small"
                :bordered="false"
                round
              >
                {{ SEVERITY_STYLE[String(detailAsset.attrs.severity).toLowerCase()]?.label ?? detailAsset.attrs.severity }}
              </NTag>
              <span v-if="detailAsset.attrs?.cvss" class="font-mono text-sm">CVSS {{ detailAsset.attrs.cvss }}</span>
              <span v-if="detailAsset.attrs?.cve" class="font-mono text-sm text-red-500">{{ detailAsset.attrs.cve }}</span>
            </div>

            <!-- 漏洞名称 -->
            <div class="text-lg font-600">{{ detailAsset.attrs?.name ?? detailAsset.value }}</div>

            <!-- 描述 -->
            <div v-if="detailAsset.attrs?.description" class="text-sm leading-relaxed opacity-80">
              {{ detailAsset.attrs.description }}
            </div>

            <!-- 触发 URL -->
            <div v-if="detailAsset.attrs?.matched_url">
              <div class="text-xs opacity-50 mb-4px">触发 URL</div>
              <div class="font-mono text-sm bg-gray-50 rounded px-2 py-1 break-all">{{ detailAsset.attrs.matched_url }}</div>
            </div>

            <!-- 复现命令 -->
            <div v-if="detailAsset.attrs?.curl">
              <div class="text-xs opacity-50 mb-4px">复现命令</div>
              <div class="flex gap-8px">
                <div class="flex-1 font-mono text-xs bg-gray-50 rounded px-2 py-1 break-all">{{ detailAsset.attrs.curl }}</div>
                <NButton size="tiny" @click="navigator.clipboard?.writeText(String(detailAsset.attrs!.curl))">复制</NButton>
              </div>
            </div>

            <!-- 请求/响应 -->
            <NCollapse v-if="detailAsset.attrs?.request || detailAsset.attrs?.response">
              <NCollapseItem v-if="detailAsset.attrs?.request" title="请求" name="request">
                <NCode :code="String(detailAsset.attrs.request)" language="http" word-wrap />
              </NCollapseItem>
              <NCollapseItem v-if="detailAsset.attrs?.response" title="响应" name="response">
                <NCode :code="String(detailAsset.attrs.response)" language="http" word-wrap />
              </NCollapseItem>
            </NCollapse>

            <!-- 参考链接 -->
            <div v-if="detailAsset.attrs?.reference && Array.isArray(detailAsset.attrs.reference) && (detailAsset.attrs.reference as string[]).length">
              <div class="text-xs opacity-50 mb-4px">参考链接</div>
              <div class="flex-col gap-4px">
                <a
                  v-for="(ref, i) in (detailAsset.attrs.reference as string[])"
                  :key="i"
                  :href="ref"
                  target="_blank"
                  class="text-sm text-primary break-all hover:underline"
                >{{ ref }}</a>
              </div>
            </div>

            <!-- 模板链接 -->
            <div v-if="detailAsset.attrs?.template_url">
              <a :href="String(detailAsset.attrs.template_url)" target="_blank" class="text-sm text-primary hover:underline">查看模板源码 →</a>
            </div>

            <!-- 标签 -->
            <div v-if="detailAsset.attrs?.tags && Array.isArray(detailAsset.attrs.tags)">
              <div class="text-xs opacity-50 mb-4px">标签</div>
              <div class="flex flex-wrap gap-4px">
                <NTag v-for="(t, i) in (detailAsset.attrs.tags as string[])" :key="i" size="small" :bordered="false">{{ t }}</NTag>
              </div>
            </div>
          </div>
        </template>

        <!-- 通用资产详情 -->
        <template v-else>
          <div class="flex-col gap-12px">
            <div class="text-lg font-600 font-mono">{{ detailAsset.value }}</div>
            <NDescriptions :column="1" label-placement="left" size="small" bordered>
              <NDescriptionsItem label="类型">{{ detailAsset.type }}</NDescriptionsItem>
              <NDescriptionsItem label="来源">{{ detailAsset.source ?? '—' }}</NDescriptionsItem>
              <NDescriptionsItem label="首次发现">{{ formatFromNow(detailAsset.first_seen) }}</NDescriptionsItem>
              <NDescriptionsItem label="最近发现">{{ formatFromNow(detailAsset.last_seen) }}</NDescriptionsItem>
            </NDescriptions>
            <div v-if="detailAsset.attrs && Object.keys(detailAsset.attrs).length">
              <div class="text-xs opacity-50 mb-8px">属性</div>
              <NDescriptions :column="1" label-placement="left" size="small" bordered>
                <NDescriptionsItem v-for="(v, k) in detailAsset.attrs" :key="k" :label="String(k)">
                  <span class="font-mono text-sm break-all">{{ Array.isArray(v) ? (v as string[]).join(', ') : String(v) }}</span>
                </NDescriptionsItem>
              </NDescriptions>
            </div>
            <div v-if="detailAsset.tags?.length">
              <div class="text-xs opacity-50 mb-4px">标签</div>
              <div class="flex flex-wrap gap-4px">
                <NTag v-for="t in detailAsset.tags" :key="t" size="small" :bordered="false">{{ t }}</NTag>
              </div>
            </div>
          </div>
        </template>
      </NDrawerContent>
    </NDrawer>
  </div>
</template>

<style scoped></style>
