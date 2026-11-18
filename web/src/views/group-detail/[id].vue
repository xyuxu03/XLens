<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { NButton, NProgress, NTag } from 'naive-ui';
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import SectionCard from '@/components/custom/ui/section-card.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';
import StatusTag from '@/components/custom/ui/status-tag.vue';
import {
  fetchGetProject,
  fetchUpdateProjectAuth,
  fetchUpdateProjectEgress,
  fetchUpdateProjectScope,
  fetchListProxies,
  fetchListScansPaged,
  fetchGetDefaultProxy,
  fetchAssetTypeCounts
} from '@/service/api';
import { scanStatusMeta, formatFromNow, formatDateTime } from '@/utils/format';
import { splitScopeText } from '@/utils/scope';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite } = useCapabilities();
const route = useRoute();
const router = useRouter();
const projectId = route.params.id as string;

const loading = ref(false);
const project = ref<Api.Project.Project | null>(null);
const scopeText = ref('');
const proxies = ref<Api.Proxy.ProxyItem[]>([]);
const defaultProxy = ref<Api.Proxy.DefaultProxy>({ id: '', name: '', url: '' });

const scopeDomains = computed(() => project.value?.scope_domains ?? []);
const scopeCidrs = computed(() => project.value?.scope_cidrs ?? []);
const scopeAll = computed(() => [...scopeDomains.value, ...scopeCidrs.value]);

/** 项目详情：默认「概览」，扫描任务 / 资产 / 配置 分别承接原有能力。 */
const activeTab = ref<'overview' | 'scans' | 'assets' | 'config'>('overview');
const scans = ref<Api.Scan.Scan[]>([]);
const scansLoading = ref(false);
const assetCounts = ref<Record<string, number>>({});

async function loadScans() {
  scansLoading.value = true;
  const { data, error } = await fetchListScansPaged({ project_id: projectId, limit: 100, offset: 0 });
  scansLoading.value = false;
  if (!error && data) scans.value = data.items ?? [];
}

async function loadAssetCounts() {
  const { data, error } = await fetchAssetTypeCounts(projectId);
  if (!error && data) assetCounts.value = data;
}

const totalAssets = computed(() => Object.values(assetCounts.value).reduce((sum, value) => sum + value, 0));

const assetBreakdown = computed(() =>
  Object.entries(assetCounts.value)
    .map(([type, count]) => ({ type, count }))
    .sort((a, b) => b.count - a.count)
    .slice(0, 10)
);

const runningScans = computed(() => scans.value.filter(s => s.status === 'running' || s.status === 'pending').length);
const doneScans = computed(() => scans.value.filter(s => s.status === 'completed').length);
const totalFindings = computed(() => scans.value.reduce((sum, s) => sum + (s.progress?.findings ?? 0), 0));

const recentScans = computed(() =>
  [...scans.value].sort((a, b) => (b.created_at ?? '').localeCompare(a.created_at ?? '')).slice(0, 6)
);

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:clipboard-list-outline', label: '扫描任务', value: scans.value.length, tone: 'primary' },
  { icon: 'mdi:progress-clock', label: '进行中', value: runningScans.value, tone: 'info' },
  { icon: 'mdi:check-circle-outline', label: '已完成', value: doneScans.value, tone: 'success' },
  { icon: 'mdi:radar', label: '累计发现', value: totalFindings.value.toLocaleString(), tone: 'warning' }
]);

const heroDescription = computed(() => {
  const parts = [`所属集团：${project.value?.group || '未分组'}`, `范围约束 ${scopeAll.value.length} 条`];
  if (project.value?.created_at) parts.push(`创建于 ${formatDateTime(project.value.created_at)}`);
  return parts.join(' · ');
});

const scanColumns = computed(() => [
  { title: '任务 ID', key: 'seq', width: 80, render: (row: Api.Scan.Scan) => h('span', { class: 'xl-mono' }, `#${row.seq ?? row.id.slice(0, 6)}`) },
  {
    title: '任务名称',
    key: 'name',
    minWidth: 180,
    ellipsis: { tooltip: true },
    render: (row: Api.Scan.Scan) =>
      h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/scan-detail/${row.id}`) }, row.name || '未命名任务')
  },
  { title: '目标范围', key: 'targets', minWidth: 160, ellipsis: { tooltip: true }, render: (row: Api.Scan.Scan) => (row.targets ?? []).join(', ') || '—' },
  {
    title: '状态',
    key: 'status',
    width: 100,
    render: (row: Api.Scan.Scan) => {
      const meta = scanStatusMeta(row.status);
      return h(StatusTag, { label: meta.label, tone: meta.color });
    }
  },
  {
    title: '进度',
    key: 'progress',
    width: 180,
    render: (row: Api.Scan.Scan) => {
      const p = row.progress;
      const pct = p?.total_jobs ? Math.round((p.done / p.total_jobs) * 100) : 0;
      return h('div', { class: 'flex items-center gap-8px' }, [
        h(NProgress, { type: 'line', percentage: pct, height: 6, showIndicator: false, class: 'flex-1' }),
        h('span', { class: 'shrink-0 xl-mono opacity-60' }, `${p?.done ?? 0}/${p?.total_jobs ?? 0}`)
      ]);
    }
  },
  { title: '发现', key: 'findings', width: 80, render: (row: Api.Scan.Scan) => h('span', { class: 'xl-num' }, String(row.progress?.findings ?? 0)) },
  { title: '创建', key: 'created_at', width: 110, render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    fixed: 'right' as const,
    render: (row: Api.Scan.Scan) => {
      const buttons = [
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push(`/scan-detail/${row.id}`) }, { default: () => '详情' })
      ];
      if (canWrite.value) {
        buttons.push(
          h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push({ path: '/task-new', query: { project_id: projectId } }) }, { default: () => '再扫描' })
        );
      }
      return h('div', { class: 'xl-row-actions' }, buttons);
    }
  }
]);

const recentScanColumns = [
  {
    title: '任务',
    key: 'name',
    minWidth: 160,
    ellipsis: { tooltip: true },
    render: (row: Api.Scan.Scan) =>
      h('a', { class: 'font-medium text-primary hover:underline', onClick: () => router.push(`/scan-detail/${row.id}`) }, row.name || `#${row.seq}`)
  },
  {
    title: '状态',
    key: 'status',
    width: 90,
    render: (row: Api.Scan.Scan) => {
      const meta = scanStatusMeta(row.status);
      return h(StatusTag, { label: meta.label, tone: meta.color });
    }
  },
  { title: '发现', key: 'findings', width: 70, render: (row: Api.Scan.Scan) => h('span', { class: 'xl-num' }, String(row.progress?.findings ?? 0)) },
  { title: '创建', key: 'created_at', width: 100, render: (row: Api.Scan.Scan) => formatFromNow(row.created_at) }
];

async function load() {
  loading.value = true;
  const [{ data, error }, listRes, defRes] = await Promise.all([
    fetchGetProject(projectId),
    fetchListProxies(),
    fetchGetDefaultProxy(),
    loadScans(),
    loadAssetCounts()
  ]);
  if (!error && data) {
    project.value = data;
    syncAuthForm();
    syncEgressForm();
    scopeText.value = scopeAll.value.join('\n');
  }
  if (!listRes.error && listRes.data) proxies.value = listRes.data.proxies ?? [];
  if (!defRes.error && defRes.data) defaultProxy.value = defRes.data;
  loading.value = false;
}

onMounted(async () => {
  await load();
  if (route.query.settings === '1' && canWrite.value) activeTab.value = 'config';
});

// ---------------------------------------------------------------------------
// project settings: scope / egress / auth
// ---------------------------------------------------------------------------
const scopeSaving = ref(false);

const egressForm = ref({ proxyId: '', denyPrivate: true, denyMetadata: true });
const egressSaving = ref(false);
function syncEgressForm() {
  const e = project.value?.egress_policy || {};
  egressForm.value = {
    proxyId: (e.proxy_id as string) ?? '',
    denyPrivate: e.deny_private !== false,
    denyMetadata: e.deny_metadata !== false
  };
}
function proxyOptions() {
  const opts = [{ label: '直连', value: 'direct' }];
  if (defaultProxy.value.url) opts.unshift({ label: `平台默认 · ${defaultProxy.value.name}`, value: '' });
  for (const p of proxies.value.filter(x => x.enabled)) opts.push({ label: `${p.name} · ${p.url}`, value: p.id });
  return opts;
}
async function saveEgress() {
  egressSaving.value = true;
  const { data, error } = await fetchUpdateProjectEgress(projectId, {
    proxy_id: egressForm.value.proxyId,
    deny_private: egressForm.value.denyPrivate,
    deny_metadata: egressForm.value.denyMetadata
  });
  egressSaving.value = false;
  if (error) return;
  if (data) project.value = data;
  window.$message?.success('出网策略已保存，新扫描生效');
}

async function saveScope() {
  scopeSaving.value = true;
  const { scope_domains, scope_cidrs } = splitScopeText(scopeText.value);
  const { data, error } = await fetchUpdateProjectScope(projectId, { scope_domains, scope_cidrs });
  scopeSaving.value = false;
  if (error) return;
  if (data) project.value = data;
  window.$message?.success('扫描范围约束已保存');
}

const authCookies = ref('');
const authHeadersText = ref('');
const authSaving = ref(false);
const hasAuth = computed(() => Boolean(project.value?.config?.auth));
function headersToText(headers?: Record<string, string>) {
  if (!headers) return '';
  return Object.entries(headers)
    .map(([k, v]) => `${k}: ${v}`)
    .join('\n');
}
function textToHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split('\n')) {
    const l = line.trim();
    if (!l) continue;
    const i = l.indexOf(':');
    if (i <= 0) continue;
    out[l.slice(0, i).trim()] = l.slice(i + 1).trim();
  }
  return out;
}
function syncAuthForm() {
  const a = (project.value?.config?.auth || {}) as Api.Project.Auth;
  authCookies.value = a.cookies || '';
  authHeadersText.value = headersToText(a.headers);
}
async function saveAuth() {
  authSaving.value = true;
  const auth: Api.Project.Auth = {};
  const headers = textToHeaders(authHeadersText.value);
  if (Object.keys(headers).length) auth.headers = headers;
  if (authCookies.value.trim()) auth.cookies = authCookies.value.trim();
  const { data, error } = await fetchUpdateProjectAuth(projectId, { auth: Object.keys(auth).length ? auth : null });
  authSaving.value = false;
  if (error) return;
  if (data) project.value = data;
  window.$message?.success(Object.keys(auth).length ? '认证配置已保存' : '已清除认证配置');
}
</script>

<template>
  <div class="xl-page">
    <PageHero
      :title="project?.name || '项目详情'"
      :description="heroDescription"
      icon="mdi:folder-outline"
      :stats="heroStats"
    >
      <template #actions>
        <NButton circle size="small" title="返回项目管理" aria-label="返回项目管理" @click="router.push('/groups')">
          <template #icon><SvgIcon icon="mdi:arrow-left" /></template>
        </NButton>
        <NButton v-if="canWrite" size="small" @click="router.push({ path: '/task-new', query: { project_id: projectId } })">
          <template #icon><SvgIcon icon="mdi:radar" /></template>
          发起扫描
        </NButton>
        <NButton v-if="canWrite" circle size="small" title="项目配置" aria-label="项目配置" @click="activeTab = 'config'">
          <template #icon><SvgIcon icon="mdi:tune" /></template>
        </NButton>
      </template>
    </PageHero>

    <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs w-full">
      <NTab name="overview">概览</NTab>
      <NTab name="scans">
        <span class="xl-tab-label">扫描任务<span class="xl-tab-count">{{ scans.length }}</span></span>
      </NTab>
      <NTab name="assets">资产</NTab>
      <NTab v-if="canWrite" name="config">项目配置</NTab>
    </NTabs>

    <!-- 概览 -->
    <div v-if="activeTab === 'overview'" class="project-overview">
      <div class="project-overview__col project-overview__col--main">
        <SectionCard title="资产构成" icon="mdi:chart-donut" description="按资产类型统计当前项目关联的资产">
          <template #extra>
            <span class="project-total xl-num">{{ totalAssets.toLocaleString() }}</span>
          </template>
          <div v-if="assetBreakdown.length" class="asset-breakdown">
            <button
              v-for="item in assetBreakdown"
              :key="item.type"
              type="button"
              class="asset-breakdown__row"
              @click="router.push({ path: '/asset-search', query: { tab: item.type, project_id: projectId } })"
            >
              <span class="asset-breakdown__name xl-mono">{{ item.type }}</span>
              <NProgress
                type="line"
                :percentage="totalAssets ? Math.round((item.count / totalAssets) * 100) : 0"
                :show-indicator="false"
                :height="6"
                class="flex-1"
              />
              <span class="asset-breakdown__value xl-num">{{ item.count.toLocaleString() }}</span>
            </button>
          </div>
          <EmptyState
            v-else
            compact
            icon="mdi:database-off-outline"
            title="还没有关联资产"
            description="发起一次扫描后，该项目的资产会自动汇总到这里。"
          >
            <NButton v-if="canWrite" size="small" type="primary" @click="router.push({ path: '/task-new', query: { project_id: projectId } })">发起扫描</NButton>
          </EmptyState>
        </SectionCard>

        <SectionCard title="最近任务" icon="mdi:history" description="该项目最近创建的扫描任务">
          <template #extra>
            <NButton size="tiny" quaternary @click="activeTab = 'scans'">全部任务</NButton>
          </template>
          <NDataTable
            v-if="recentScans.length"
            :columns="recentScanColumns"
            :data="recentScans"
            :bordered="false"
            size="small"
            :row-key="(row: Api.Scan.Scan) => row.id"
          />
          <EmptyState
            v-else
            compact
            icon="mdi:radar"
            title="还没有扫描任务"
            description="创建第一个任务，开始发现这个项目的资产。"
          />
        </SectionCard>
      </div>

      <div class="project-overview__col">
        <SectionCard title="项目信息" icon="mdi:information-outline">
          <dl class="project-detail-list">
            <div><dt>项目 ID</dt><dd class="font-mono">#{{ project?.seq ?? '—' }}</dd></div>
            <div><dt>所属集团</dt><dd>{{ project?.group || '未分组' }}</dd></div>
            <div><dt>范围约束</dt><dd class="xl-num">{{ scopeAll.length }} 条</dd></div>
            <div><dt>出站代理</dt><dd class="truncate" :title="defaultProxy.name">{{ defaultProxy.url ? `默认 · ${defaultProxy.name}` : '直连' }}</dd></div>
            <div><dt>认证配置</dt><dd>{{ hasAuth ? '已配置' : '未配置' }}</dd></div>
            <div><dt>创建时间</dt><dd class="xl-num">{{ project ? formatDateTime(project.created_at) : '—' }}</dd></div>
          </dl>
        </SectionCard>

        <SectionCard title="范围约束" icon="mdi:crosshairs-gps" description="可选白名单：设置后，新建任务的目标必须落在范围内">
          <div v-if="scopeAll.length" class="flex flex-wrap gap-6px">
            <NTag v-for="item in scopeAll.slice(0, 40)" :key="item" size="small" :bordered="false" round class="xl-mono">{{ item }}</NTag>
            <NTag v-if="scopeAll.length > 40" size="small" :bordered="false" round>+{{ scopeAll.length - 40 }}</NTag>
          </div>
          <p v-else class="project-muted">未设置范围约束，扫描目标不受限制；可在「项目配置」中补充。</p>
        </SectionCard>
      </div>
    </div>

    <!-- 扫描任务 -->
    <div v-else-if="activeTab === 'scans'" class="xl-data-region">
      <NDataTable
        :columns="scanColumns"
        :data="scans"
        :loading="scansLoading"
        :bordered="false"
        size="small"
        flex-height
        class="h-full"
        :scroll-x="1050"
        :row-key="(row: Api.Scan.Scan) => row.id"
      >
        <template #empty>
          <EmptyState compact icon="mdi:radar" title="该项目还没有扫描任务" description="发起扫描后，任务会按创建时间倒序显示在这里。">
            <NButton v-if="canWrite" size="small" type="primary" @click="router.push({ path: '/task-new', query: { project_id: projectId } })">发起扫描</NButton>
          </EmptyState>
        </template>
      </NDataTable>
    </div>

    <!-- 资产 -->
    <div v-else-if="activeTab === 'assets'" class="flex-1 min-h-0">
      <AssetExplorer scope="project" :project-id="projectId" :title="project?.name || '项目详情'" sync-url />
    </div>

    <!-- 项目配置 -->
    <div v-else class="project-config">
      <SectionCard title="扫描范围约束" icon="mdi:crosshairs-gps" description="留空表示不限制目标；设置后，新建任务的目标必须落在该范围内">
        <div class="flex flex-col gap-12px">
          <NInput v-model:value="scopeText" type="textarea" :autosize="{ minRows: 8, maxRows: 16 }" class="font-mono" placeholder="example.com&#10;1.2.3.0/24" />
          <div class="flex justify-end">
            <NButton type="primary" :loading="scopeSaving" @click="saveScope">保存范围约束</NButton>
          </div>
        </div>
      </SectionCard>

      <SectionCard title="出网策略" icon="mdi:transit-connection-variant" description="扫描流量的出口与内网访问限制">
        <div class="flex flex-col gap-16px">
          <NFormItem label="出站代理" :show-feedback="false">
            <NSelect v-model:value="egressForm.proxyId" :options="proxyOptions()" />
          </NFormItem>
          <div class="flex flex-wrap items-center gap-24px">
            <NFormItem label="禁内网地址" :show-feedback="false" class="!mb-0">
              <NSwitch v-model:value="egressForm.denyPrivate" size="small" />
            </NFormItem>
            <NFormItem label="禁云元数据" :show-feedback="false" class="!mb-0">
              <NSwitch v-model:value="egressForm.denyMetadata" size="small" />
            </NFormItem>
          </div>
          <div class="flex justify-end">
            <NButton type="primary" :loading="egressSaving" @click="saveEgress">保存出网策略</NButton>
          </div>
        </div>
      </SectionCard>

      <SectionCard title="认证配置" icon="mdi:shield-key-outline" description="需要登录的站点会自动携带这些认证信息">
        <div class="flex flex-col gap-16px">
          <NFormItem label="状态" :show-feedback="false">
            <NTag size="small" :bordered="false" round :type="hasAuth ? 'success' : 'default'">
              {{ hasAuth ? '已启用' : '未配置' }}
            </NTag>
          </NFormItem>
          <NFormItem label="Cookie" :show-feedback="false">
            <NInput v-model:value="authCookies" type="textarea" :rows="3" placeholder="session=abc; token=xyz" />
          </NFormItem>
          <NFormItem label="请求头" :show-feedback="false">
            <NInput v-model:value="authHeadersText" type="textarea" :rows="3" placeholder="Authorization: Bearer xxx" />
          </NFormItem>
          <div class="flex justify-end">
            <NButton type="primary" :loading="authSaving" @click="saveAuth">保存认证配置</NButton>
          </div>
        </div>
      </SectionCard>
    </div>
  </div>
</template>

<style scoped>
.project-overview {
  display: grid;
  min-height: 0;
  flex: 1;
  grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
  gap: 12px;
  overflow-y: auto;
  align-items: start;
}

.project-overview__col {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 12px;
}

.project-config {
  display: grid;
  min-height: 0;
  flex: 1;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 12px;
  overflow-y: auto;
  align-items: start;
}

@media (max-width: 1024px) {
  .project-overview {
    grid-template-columns: minmax(0, 1fr);
  }
}

.project-total {
  padding: 1px 10px;
  color: rgb(var(--primary-color));
  font-size: 13px;
  font-weight: 600;
  background: var(--xl-primary-soft);
  border-radius: 999px;
}

.asset-breakdown {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.asset-breakdown__row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 3px 4px;
  background: transparent;
  border: 0;
  border-radius: var(--xl-radius-sm);
  cursor: pointer;
  transition: background-color 0.18s ease;
}

.asset-breakdown__row:hover {
  background: var(--xl-hover);
}

.asset-breakdown__name {
  width: 96px;
  flex-shrink: 0;
  overflow: hidden;
  color: var(--xl-text-secondary);
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.asset-breakdown__value {
  width: 72px;
  flex-shrink: 0;
  color: var(--xl-text);
  font-size: 12px;
  font-weight: 500;
  text-align: right;
}

.project-detail-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  font-size: 13px;
}

.project-detail-list > div {
  display: flex;
  gap: 12px;
}

.project-detail-list dt {
  width: 72px;
  flex-shrink: 0;
  color: var(--xl-text-secondary);
}

.project-detail-list dd {
  min-width: 0;
  margin: 0;
  color: var(--xl-text);
}

.project-muted {
  margin: 0;
  color: var(--xl-text-secondary);
  font-size: 12px;
  line-height: 1.6;
}
</style>
