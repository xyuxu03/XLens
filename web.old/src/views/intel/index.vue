<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue';
import { NButton, NPopconfirm, NSwitch, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import {
  fetchCVESearch,
  fetchCreateIntelMonitor,
  fetchDeleteIntelMonitor,
  fetchGitHubSearch,
  fetchGitHubStatus,
  fetchIntelMonitorResults,
  fetchIntelMonitors,
  fetchRunIntelMonitor,
  fetchSetIntelMonitorEnabled,
  fetchUpdateIntelMonitor
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { DRAWER_WIDTH, MODAL_WIDTH } from '@/constants/ui';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite, canManageSystem } = useCapabilities();
const activeTab = ref<'github' | 'cve' | 'monitor'>('github');

function requestErrorMessage(error: unknown) {
  const e = error as { response?: { data?: { error?: string; hint?: string } }; msg?: string; message?: string } | null;
  return e?.response?.data?.error || e?.msg || e?.message || '请求失败';
}

// ---------------------------------------------------------------------------
// GitHub code leaks
// ---------------------------------------------------------------------------
const githubConfigured = ref(false);
const githubQuery = ref('');
const githubLoading = ref(false);
const githubResult = ref<Api.Intel.GitHubResult | null>(null);
const githubError = ref('');

async function loadGitHubStatus() {
  const { data, error } = await fetchGitHubStatus();
  if (!error && data) githubConfigured.value = data.configured;
}

async function searchGitHub() {
  const q = githubQuery.value.trim();
  if (!q) return;
  githubLoading.value = true;
  githubError.value = '';
  const { data, error } = await fetchGitHubSearch(q);
  githubLoading.value = false;
  if (error) {
    githubError.value = requestErrorMessage(error);
    githubResult.value = null;
    return;
  }
  githubResult.value = data ?? null;
}

const githubColumns: DataTableColumns<Api.Intel.GitHubItem> = [
  { title: '仓库', key: 'repo', minWidth: 200, ellipsis: { tooltip: true }, render: row => h('a', { href: row.repo_url, target: '_blank', rel: 'noopener noreferrer', class: 'block truncate text-primary hover:underline', title: row.repo }, row.repo) },
  {
    title: '文件',
    key: 'path',
    minWidth: 260, ellipsis: { tooltip: true },
    render: row => h('a', { href: row.html_url, target: '_blank', rel: 'noopener noreferrer', class: 'block truncate font-mono text-xs hover:underline', title: row.path }, row.path)
  },
  { title: '名称', key: 'name', width: 160, render: row => h('span', { class: 'font-mono text-xs' }, row.name) },
  {
    title: '可见性',
    key: 'private',
    width: 90,
    render: row => h(NTag, { size: 'tiny', type: row.private ? 'warning' : 'default', bordered: false }, { default: () => (row.private ? '私有' : '公开') })
  }
];

// ---------------------------------------------------------------------------
// CVE
// ---------------------------------------------------------------------------
const cveQuery = ref('');
const cveLoading = ref(false);
const cveResult = ref<Api.Intel.CVEResult | null>(null);
const cveError = ref('');

async function searchCVE() {
  const q = cveQuery.value.trim();
  if (!q) return;
  cveLoading.value = true;
  cveError.value = '';
  const { data, error } = await fetchCVESearch(q);
  cveLoading.value = false;
  if (error) {
    cveError.value = requestErrorMessage(error);
    cveResult.value = null;
    return;
  }
  cveResult.value = data ?? null;
}

const severityType = (severity?: string) => {
  switch ((severity ?? '').toUpperCase()) {
    case 'CRITICAL':
      return 'error' as const;
    case 'HIGH':
      return 'warning' as const;
    case 'MEDIUM':
      return 'info' as const;
    case 'LOW':
      return 'success' as const;
    default:
      return 'default' as const;
  }
};

const cveColumns: DataTableColumns<Api.Intel.CVEItem> = [
  {
    title: 'CVE',
    key: 'id',
    width: 160,
    render: row => h('a', { href: row.url, target: '_blank', rel: 'noopener noreferrer', class: 'font-mono text-xs text-primary hover:underline' }, row.id)
  },
  { title: '严重度', key: 'severity', width: 100, render: row => h(NTag, { size: 'tiny', type: severityType(row.severity), bordered: false }, { default: () => row.severity || '—' }) },
  { title: '评分', key: 'score', width: 70, render: row => row.score || '—' },
  { title: '发布', key: 'published', width: 120, render: row => (row.published ? formatFromNow(row.published) : '—') },
  { title: '描述', key: 'description', minWidth: 420, ellipsis: { tooltip: true }, render: row => h('span', { class: 'block truncate text-sm', title: row.description || '—' }, row.description || '—') }
];


// ---------------------------------------------------------------------------
// monitors
// ---------------------------------------------------------------------------
const monitors = ref<Api.Intel.Monitor[]>([]);
const monitorLoading = ref(false);
const monitorModal = ref(false);
const monitorSaving = ref(false);
const editingMonitor = ref<Api.Intel.Monitor | null>(null);
const monitorForm = ref<Api.Intel.MonitorRequest>({ name: '', kind: 'github', query: '', cron: '0 3 * * *', enabled: true });
const kindOptions = [
  { label: 'GitHub 代码泄露', value: 'github' },
  { label: 'CVE 漏洞', value: 'cve' }
];
const cronPresets = [
  { label: '每天 03:00', value: '0 3 * * *' },
  { label: '每 6 小时', value: '0 */6 * * *' },
  { label: '每 12 小时', value: '0 */12 * * *' },
  { label: '每周一 03:00', value: '0 3 * * 1' }
];

async function loadMonitors() {
  monitorLoading.value = true;
  const { data, error } = await fetchIntelMonitors();
  monitorLoading.value = false;
  if (!error && data) monitors.value = data.items ?? [];
}

function openMonitorCreate() {
  editingMonitor.value = null;
  monitorForm.value = { name: '', kind: 'github', query: '', cron: '0 3 * * *', enabled: true };
  monitorModal.value = true;
}

function openMonitorEdit(row: Api.Intel.Monitor) {
  editingMonitor.value = row;
  monitorForm.value = { name: row.name, kind: row.kind, query: row.query, cron: row.cron, enabled: row.enabled };
  monitorModal.value = true;
}

async function saveMonitor() {
  if (!monitorForm.value.query.trim()) {
    window.$message?.warning('请输入查询内容');
    return;
  }
  monitorSaving.value = true;
  const { error } = editingMonitor.value
    ? await fetchUpdateIntelMonitor(editingMonitor.value.id, monitorForm.value)
    : await fetchCreateIntelMonitor(monitorForm.value);
  monitorSaving.value = false;
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  monitorModal.value = false;
  window.$message?.success('已保存');
  await loadMonitors();
}

async function toggleMonitor(row: Api.Intel.Monitor, enabled: boolean) {
  const { error } = await fetchSetIntelMonitorEnabled(row.id, enabled);
  if (!error) await loadMonitors();
}

async function runMonitor(row: Api.Intel.Monitor) {
  const { error } = await fetchRunIntelMonitor(row.id);
  if (error) {
    window.$message?.error(requestErrorMessage(error));
    return;
  }
  window.$message?.success('已执行');
  await loadMonitors();
}

async function removeMonitor(row: Api.Intel.Monitor) {
  const { error } = await fetchDeleteIntelMonitor(row.id);
  if (!error) await loadMonitors();
}

const monitorDetailVisible = ref(false);
const monitorDetailLoading = ref(false);
const monitorDetail = ref<Api.Intel.MonitorView | null>(null);

async function openMonitorDetail(row: Api.Intel.Monitor) {
  monitorDetailVisible.value = true;
  monitorDetailLoading.value = true;
  const { data, error } = await fetchIntelMonitorResults(row.id);
  monitorDetailLoading.value = false;
  if (!error && data) monitorDetail.value = data;
}

const monitorColumns = computed<DataTableColumns<Api.Intel.Monitor>>(() => [
  { title: 'ID', key: 'seq', width: 60, render: row => h('span', { class: 'font-mono tabular-nums' }, `${row.seq}`) },
  {
    title: '监控',
    key: 'name',
    minWidth: 180, ellipsis: { tooltip: true },
    render: row =>
      h('div', { class: 'flex-col' }, [
        h('a', { class: 'font-medium text-primary', onClick: () => openMonitorDetail(row) }, row.name || row.query),
        h('span', { class: 'font-mono text-xs opacity-50' }, row.query)
      ])
  },
  {
    title: '类型',
    key: 'kind',
    width: 130,
    render: row => h(NTag, { size: 'small', type: row.kind === 'github' ? 'info' : 'warning', bordered: false }, { default: () => (row.kind === 'github' ? 'GitHub 泄露' : 'CVE') })
  },
  { title: 'Cron', key: 'cron', width: 130, render: row => h('span', { class: 'font-mono text-xs' }, row.cron) },
  { title: '运行', key: 'run_count', width: 70, render: row => row.run_count },
  { title: '上次运行', key: 'last_run_at', width: 120, render: row => (row.last_run_at ? formatFromNow(row.last_run_at) : '—') },
  { title: '下次运行', key: 'next_run_at', width: 120, render: row => (row.enabled && row.next_run_at ? formatFromNow(row.next_run_at) : '—') },
  {
    title: '启用',
    key: 'enabled',
    width: 70,
    render: row => canWrite.value
      ? h(NSwitch, { size: 'small', value: row.enabled, 'onUpdate:value': (v: boolean) => toggleMonitor(row, v) })
      : h(NTag, { size: 'small', bordered: false, type: row.enabled ? 'success' : 'default' }, { default: () => (row.enabled ? '启用' : '停用') })
  },
  {
    title: '操作',
    key: 'actions',
    width: 210,
    fixed: 'right',
    render: row => {
      const buttons = [h(NButton, { size: 'tiny', onClick: () => openMonitorDetail(row) }, { default: () => '结果' })];
      if (canWrite.value) {
        buttons.push(
          h(NButton, { size: 'tiny', onClick: () => runMonitor(row) }, { default: () => '执行' }),
          h(NButton, { size: 'tiny', onClick: () => openMonitorEdit(row) }, { default: () => '编辑' }),
          h(NPopconfirm, { onPositiveClick: () => removeMonitor(row) }, {
            trigger: () => h(NButton, { size: 'tiny' }, { default: () => '删除' }),
            default: () => `删除监控「${row.name || row.query}」及其历史？`
          })
        );
      }
      return h('div', { class: 'xl-row-actions' }, buttons);
    }
  }
]);

const monitorResults = computed(() => monitorDetail.value?.results ?? []);
const monitorRuns = computed(() => monitorDetail.value?.runs ?? []);
const resultColumns: DataTableColumns<Api.Intel.MonitorResult> = [
  { title: '标题', key: 'title', minWidth: 260, ellipsis: { tooltip: true }, render: row => h('a', { href: row.url, target: '_blank', rel: 'noopener noreferrer', class: 'block truncate font-mono text-xs text-primary hover:underline', title: row.title }, row.title) },
  { title: '严重度', key: 'severity', width: 90, render: row => row.severity || '—' },
  { title: '首次发现', key: 'first_seen', width: 120, render: row => formatFromNow(row.first_seen) },
  { title: '最近发现', key: 'last_seen', width: 120, render: row => formatFromNow(row.last_seen) }
];
const runColumns: DataTableColumns<Api.Intel.MonitorRun> = [
  { title: '状态', key: 'status', width: 90, render: row => h(NTag, { size: 'tiny', type: row.status === 'completed' ? 'success' : row.status === 'failed' ? 'error' : 'info', bordered: false }, { default: () => row.status }) },
  { title: '总数', key: 'total', width: 80, render: row => row.total },
  { title: '新增', key: 'new_count', width: 80, render: row => row.new_count },
  { title: '开始', key: 'started_at', width: 160, render: row => formatFromNow(row.started_at) },
  { title: '错误', key: 'error', minWidth: 200, ellipsis: { tooltip: true }, render: row => h('span', { class: 'block truncate', title: row.error || '—' }, row.error || '—') }
];

onMounted(() => {
  void loadGitHubStatus();
  void loadMonitors();
});

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:github', label: 'GitHub 命中', value: (githubResult.value?.total ?? 0).toLocaleString(), tone: 'primary' },
  { icon: 'mdi:bug-outline', label: 'CVE 结果', value: (cveResult.value?.total ?? 0).toLocaleString(), tone: 'error' },
  { icon: 'mdi:radar', label: '监控任务', value: monitors.value.length, tone: 'info' },
  { icon: 'mdi:play-circle-outline', label: '启用中', value: monitors.value.filter(m => m.enabled).length, tone: 'success' }
]);

</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
      <PageHero
        title="情报监控"
        description="GitHub 代码泄露、CVE 漏洞检索与定时监控任务"
        icon="mdi:shield-search"
        :stats="heroStats"
      />

      <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
        <NTab name="github">GitHub 代码泄露</NTab>
        <NTab name="cve">CVE 漏洞</NTab>
        <NTab name="monitor">监控任务</NTab>
      </NTabs>

      <template v-if="activeTab === 'github'">
        <NAlert v-if="!githubConfigured" type="warning" :bordered="false" class="mb-12px">
          <div class="flex items-center gap-8px">
            <span>未配置 GitHub Token（搜索限额 10 次/分钟，配置后 30 次/分钟）。</span>
            <NButton v-if="canManageSystem" size="tiny" type="warning" @click="$router.push('/system-settings/enrich')">去配置</NButton>
          </div>
        </NAlert>
        <div class="xl-filter-bar xl-filter-bar--card">
          <NInput v-model:value="githubQuery" size="small" clearable placeholder="域名 / 公司 / 关键字" class="xl-control-search" @keyup.enter="searchGitHub">
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
          </NInput>
          <NButton size="small" type="primary" :loading="githubLoading" @click="searchGitHub">搜索</NButton>
          <span v-if="githubResult" class="text-xs" style="color: var(--xl-text-secondary)">
            {{ githubResult.total }} 条结果 · 本分钟限额剩余 {{ githubResult.rate_limit_remaining }} 次
          </span>
        </div>
        <NAlert v-if="githubError" type="error" :bordered="false" class="mb-12px">{{ githubError }}</NAlert>
        <div class="xl-data-region">
          <NDataTable
            :columns="githubColumns"
            :data="githubResult?.items ?? []"
            :loading="githubLoading"
            :bordered="false"
            size="small"
            :single-line="false"
            flex-height
            class="h-full"
            :scroll-x="820"
          >
            <template #empty>
              <EmptyState compact icon="mdi:github" title="输入关键字搜索公开代码" description="支持域名、公司名或任意关键字，结果来自 GitHub 代码搜索。" />
            </template>
          </NDataTable>
        </div>
      </template>

      <template v-else-if="activeTab === 'cve'">
        <div class="xl-filter-bar xl-filter-bar--card">
          <NInput v-model:value="cveQuery" size="small" clearable placeholder="CVE 编号 / 关键字 / 产品" class="xl-control-search" @keyup.enter="searchCVE">
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
          </NInput>
          <NButton size="small" type="primary" :loading="cveLoading" @click="searchCVE">搜索</NButton>
          <span v-if="cveResult" class="text-xs" style="color: var(--xl-text-secondary)">{{ cveResult.total }} 条结果</span>
        </div>
        <NAlert v-if="cveError" type="error" :bordered="false" class="mb-12px">{{ cveError }}</NAlert>
        <div class="xl-data-region">
          <NDataTable
            :columns="cveColumns"
            :data="cveResult?.items ?? []"
            :loading="cveLoading"
            :bordered="false"
            size="small"
            :single-line="false"
            flex-height
            class="h-full"
            :scroll-x="1050"
          >
            <template #empty>
              <EmptyState compact icon="mdi:bug-outline" title="输入关键字搜索 NVD" description="支持 CVE 编号、产品名或漏洞关键字。" />
            </template>
          </NDataTable>
        </div>
      </template>

      <template v-else>
        <div class="xl-filter-bar xl-filter-bar--card">
          <NButton v-if="canWrite" size="small" type="primary" @click="openMonitorCreate">
            <template #icon><SvgIcon icon="mdi:plus" /></template>
            新建监控
          </NButton>
          <NButton size="small" @click="loadMonitors">刷新</NButton>
          <span class="text-xs" style="color: var(--xl-text-secondary)">{{ monitors.length }} 个监控</span>
        </div>
        <div class="xl-data-region">
          <NDataTable
            :columns="monitorColumns"
            :data="monitors"
            :loading="monitorLoading"
            :bordered="false"
            size="small"
            :single-line="false"
            flex-height
            class="h-full"
            :scroll-x="1180"
            :row-key="(row: Api.Intel.Monitor) => row.id"
          >
            <template #empty>
              <EmptyState compact icon="mdi:radar" title="暂无监控任务" description="新建监控后，系统会按 Cron 周期自动检索并推送新增结果。">
                <NButton v-if="canWrite" size="small" type="primary" @click="openMonitorCreate">新建监控</NButton>
              </EmptyState>
            </template>
          </NDataTable>
        </div>
      </template>

      <NModal v-if="canWrite" v-model:show="monitorModal" preset="card" :title="editingMonitor ? '编辑监控' : '新建监控'" :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 32px)' }" :bordered="false">
        <NForm label-placement="top" :show-feedback="false">
          <NFormItem label="类型">
            <NSelect v-model:value="monitorForm.kind" :options="kindOptions" />
          </NFormItem>
          <NFormItem label="名称">
            <NInput v-model:value="monitorForm.name" placeholder="可选" />
          </NFormItem>
          <NFormItem label="查询内容">
            <NInput v-model:value="monitorForm.query" class="font-mono" placeholder="域名 / 公司 / 关键字" />
          </NFormItem>
          <NFormItem label="执行周期">
            <NSelect v-model:value="monitorForm.cron" :options="cronPresets" filterable tag />
          </NFormItem>
        </NForm>
        <template #footer>
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-8px">
              <NSwitch v-model:value="monitorForm.enabled" />
              <span class="text-xs text-secondary">启用</span>
            </div>
            <div class="flex gap-8px">
              <NButton @click="monitorModal = false">取消</NButton>
              <NButton type="primary" :loading="monitorSaving" @click="saveMonitor">保存</NButton>
            </div>
          </div>
        </template>
      </NModal>

      <NDrawer v-model:show="monitorDetailVisible" :width="DRAWER_WIDTH.xwide" placement="right">
        <NDrawerContent :title="monitorDetail?.monitor.name || monitorDetail?.monitor.query || '监控结果'" closable>
          <div v-if="monitorDetail" class="flex-col gap-16px">
            <div>
              <div class="text-sm font-600 mb-6px">命中结果</div>
              <NDataTable
                :columns="resultColumns"
                :data="monitorResults"
                :loading="monitorDetailLoading"
                :bordered="false"
                size="small"
                :single-line="false"
                :max-height="400"
                :scroll-x="760"
              >
                <template #empty><EmptyState compact icon="mdi:target" title="暂无命中" description="监控执行后命中的结果会出现在这里。" /></template>
              </NDataTable>
            </div>
            <div>
              <div class="text-sm font-600 mb-6px">运行历史</div>
              <NDataTable
                :columns="runColumns"
                :data="monitorRuns"
                :loading="monitorDetailLoading"
                :bordered="false"
                size="small"
                :single-line="false"
                :max-height="300"
                :scroll-x="780"
              >
                <template #empty><EmptyState compact icon="mdi:history" title="暂无运行记录" description="手动执行或等待定时任务触发。" /></template>
              </NDataTable>
            </div>
          </div>
          <NSpin v-else :show="monitorDetailLoading" class="py-60px" />
        </NDrawerContent>
      </NDrawer>
    </NCard>
  </div>
</template>

<style scoped></style>
