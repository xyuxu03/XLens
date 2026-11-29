<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { NButton, NPopconfirm, NSwitch, NTag, useMessage } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import {
  fetchAuditLogs,
  fetchCreateMCPToken,
  fetchDeleteMCPToken,
  fetchListMCPTokens,
  fetchMCPConfig,
  fetchMCPToolPolicy,
  fetchSetMCPEnabled,
  fetchSetMCPToolEnabled,
  fetchUpdateMCPTokenPolicy
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { csvCell } from '@/utils/csv';
import { copyToClipboard } from '@/utils/clipboard';
import { useTablePage } from '@/composables/useTablePage';
import { usePagedQuery } from '@/composables/usePagedQuery';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import SectionCard from '@/components/custom/ui/section-card.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';

const message = useMessage();
const activeTab = ref('connect');
const loading = ref(false);
const switching = ref(false);
const config = reactive<Api.MCP.Config>({ enabled: true, mcp_path: '/mcp', token_store: false, master_token: false });
const tokens = ref<Api.MCP.TokenRow[]>([]);
const checkedKeys = ref<string[]>([]);
const policy = ref<Api.MCP.PolicyConfig | null>(null);

async function load() {
  loading.value = true;
  const [cfgRes, tokRes, policyRes] = await Promise.all([fetchMCPConfig(), fetchListMCPTokens(), fetchMCPToolPolicy()]);
  if (!cfgRes.error && cfgRes.data) Object.assign(config, cfgRes.data);
  if (!tokRes.error && tokRes.data) tokens.value = tokRes.data;
  if (!policyRes.error && policyRes.data) policy.value = policyRes.data;
  loading.value = false;
}
onMounted(load);
const { page, pageSize, paged, total, pageSizes } = useTablePage(() => tokens.value);
const origin = computed(() => (import.meta.env.VITE_SERVICE_BASE_URL || window.location.origin).replace(/\/$/, ''));

async function copyText(text: string, label: string) {
  const ok = await copyToClipboard(text);
  if (ok) message.success(`${label}已复制`);
}
async function toggleEnabled(value: boolean) {
  switching.value = true;
  const { error } = await fetchSetMCPEnabled(value);
  if (!error) config.enabled = value;
  switching.value = false;
}

// ----- tokens --------------------------------------------------------------
const createOpen = ref(false);
const creating = ref(false);
const newName = ref('');
const newAllowedTools = ref<string[]>([]);
const newRestrictTools = ref(false);
const newExpiresAt = ref<number | null>(null);
const created = ref<Api.MCP.TokenCreated | null>(null);
function openCreate() {
  newName.value = '';
  newAllowedTools.value = [];
  newRestrictTools.value = false;
  newExpiresAt.value = null;
  createOpen.value = true;
}
async function submitCreate() {
  if (!newName.value.trim()) return;
  creating.value = true;
  const { data, error } = await fetchCreateMCPToken(newName.value.trim(), {
    allowed_tools: newRestrictTools.value ? newAllowedTools.value : undefined,
    expires_at: newExpiresAt.value ? new Date(newExpiresAt.value).toISOString() : undefined
  });
  creating.value = false;
  if (!error && data?.token) {
    created.value = data;
    createOpen.value = false;
    await load();
  }
}
async function revoke(row: Api.MCP.TokenRow) {
  const { error } = await fetchDeleteMCPToken(row.id);
  if (!error) await load();
}
async function revokeSelected() {
  for (const id of checkedKeys.value) await fetchDeleteMCPToken(id);
  checkedKeys.value = [];
  await load();
}
const tokenPolicyVisible = ref(false);
const tokenPolicySaving = ref(false);
const editingToken = ref<Api.MCP.TokenRow | null>(null);
const tokenPolicyForm = reactive({ allowedTools: [] as string[], restrictTools: false, expiresAt: null as number | null, disabled: false });
function openTokenPolicy(row: Api.MCP.TokenRow) {
  editingToken.value = row;
  Object.assign(tokenPolicyForm, {
    allowedTools: [...(row.allowed_tools ?? [])],
    restrictTools: row.allowed_tools != null,
    expiresAt: row.expires_at ? new Date(row.expires_at).getTime() : null,
    disabled: row.disabled
  });
  tokenPolicyVisible.value = true;
}
async function saveTokenPolicy() {
  if (!editingToken.value) return;
  tokenPolicySaving.value = true;
  const { error } = await fetchUpdateMCPTokenPolicy(editingToken.value.id, {
    allowed_tools: tokenPolicyForm.restrictTools ? tokenPolicyForm.allowedTools : undefined,
    expires_at: tokenPolicyForm.expiresAt ? new Date(tokenPolicyForm.expiresAt).toISOString() : undefined,
    disabled: tokenPolicyForm.disabled
  });
  tokenPolicySaving.value = false;
  if (!error) {
    tokenPolicyVisible.value = false;
    await load();
  }
}
function tokenExpired(row: Api.MCP.TokenRow) {
  return !!row.expires_at && new Date(row.expires_at).getTime() <= Date.now();
}
const tokenColumns: DataTableColumns<Api.MCP.TokenRow> = [
  { type: 'selection', width: 36 },
  { title: '用途名称', key: 'name', minWidth: 200, ellipsis: { tooltip: true }, render: row => h('span', { class: 'font-mono' }, row.name) },
  { title: '创建时间', key: 'created_at', width: 160, render: row => formatFromNow(row.created_at) },
  { title: '最近使用', key: 'last_used_at', width: 140, render: row => (row.last_used_at ? formatFromNow(row.last_used_at) : '从未使用') },
  {
    title: '状态',
    key: 'disabled',
    width: 100,
    render: row => h(NTag, { size: 'small', type: row.disabled || tokenExpired(row) ? 'default' : 'success', bordered: false }, {
      default: () => (row.disabled ? '已停用' : tokenExpired(row) ? '已过期' : '有效')
    })
  },
  {
    title: '操作',
    key: 'actions',
    width: 150,
    render: row => h('div', { class: 'xl-row-actions' }, [
      h(NButton, { size: 'small', onClick: () => openTokenPolicy(row) }, { default: () => '权限' }),
      h(NPopconfirm, { onPositiveClick: () => revoke(row) }, {
        trigger: () => h(NButton, { size: 'small' }, { default: () => '吊销' }),
        default: () => '确定吊销此 Token？'
      })
    ])
  }
];

// ----- per-tool policy -----------------------------------------------------
const toolSearch = ref('');
const toolRows = computed(() => {
  const keyword = toolSearch.value.trim().toLowerCase();
  return (policy.value?.tools ?? []).filter(tool => !keyword || `${tool.name} ${tool.description}`.toLowerCase().includes(keyword));
});
async function toggleTool(row: Api.MCP.ToolPolicy, enabled: boolean) {
  const previous = row.enabled;
  row.enabled = enabled;
  const { error } = await fetchSetMCPToolEnabled(row.name, enabled);
  if (error) row.enabled = previous;
}
const toolColumns: DataTableColumns<Api.MCP.ToolPolicy> = [
  { title: '工具', key: 'name', minWidth: 190, ellipsis: { tooltip: true }, render: row => h('span', { class: 'font-mono text-xs' }, row.name) },
  {
    title: '类型',
    key: 'mutating',
    width: 80,
    render: row => h(NTag, { size: 'small', type: row.mutating ? 'warning' : 'info', bordered: false }, { default: () => (row.mutating ? '写' : '读') })
  },
  { title: '说明', key: 'description', minWidth: 360, ellipsis: { tooltip: true } },
  {
    title: '启用',
    key: 'enabled',
    width: 80,
    fixed: 'right',
    render: row => h(NSwitch, { size: 'small', value: row.enabled, 'onUpdate:value': (value: boolean) => toggleTool(row, value) })
  }
];

// ----- call-level audit ----------------------------------------------------
const callFilters = reactive({ actor: '', object_id: '', since: '' });
const callQuery = computed<Api.Audit.ListParams>(() => ({
  action: 'mcp_tool_call',
  actor: callFilters.actor || undefined,
  object_id: callFilters.object_id || undefined,
  since: callFilters.since ? new Date(Date.now() - Number(callFilters.since) * 86400000).toISOString() : undefined
}));
const {
  items: callItems,
  total: callTotal,
  page: callPage,
  pageSize: callPageSize,
  pageSizes: callPageSizes,
  loading: callLoading,
  reload: reloadCalls
} = usePagedQuery<Api.Audit.LogEntry, Api.Audit.ListParams>({
  filters: callQuery,
  fetcher: async query => {
    const { data, error } = await fetchAuditLogs(query);
    return { data, error };
  }
});
interface CallDetail {
  outcome?: string;
  duration_ms?: number;
  transport?: string;
  session_id?: string;
  reason?: string;
  params_sha256?: string;
  project_id?: string;
}
function callDetail(row: Api.Audit.LogEntry): CallDetail {
  try {
    return JSON.parse(row.detail || '{}') as CallDetail;
  } catch {
    return {};
  }
}
const selectedCall = ref<Api.Audit.LogEntry | null>(null);
const callColumns: DataTableColumns<Api.Audit.LogEntry> = [
  { title: '时间', key: 'created_at', width: 120, render: row => formatFromNow(row.created_at) },
  { title: '调用方', key: 'actor', width: 140 },
  { title: '工具', key: 'object_id', minWidth: 170, ellipsis: { tooltip: true }, render: row => h('span', { class: 'font-mono text-xs' }, row.object_id) },
  {
    title: '结果',
    key: 'outcome',
    width: 90,
    render: row => {
      const outcome = callDetail(row).outcome ?? 'error';
      return h(NTag, { size: 'small', type: outcome === 'success' ? 'success' : outcome === 'denied' ? 'warning' : 'error', bordered: false }, { default: () => outcome });
    }
  },
  { title: '耗时', key: 'duration', width: 90, render: row => `${callDetail(row).duration_ms ?? 0} ms` },
  { title: 'Transport', key: 'transport', width: 130, render: row => callDetail(row).transport ?? '—' },
  { title: 'Project', key: 'project', width: 150, render: row => callDetail(row).project_id ?? '—' },
  {
    title: '操作',
    key: 'actions',
    width: 70,
    render: row => h(NButton, { size: 'small', onClick: () => (selectedCall.value = row) }, { default: () => '详情' })
  }
];
async function exportCalls() {
  // Page through the full result set instead of capping at 500. A cap
  // silently truncated larger audit histories; the export looked complete
  // but was missing every record past 500.
  const allItems: Api.Audit.LogEntry[] = [];
  let offset = 0;
  const exportPageSize = 200;
  // Safety ceiling: 10000 records keeps a runaway export bounded.
  for (let i = 0; i < 50; i++) {
    const { data, error } = await fetchAuditLogs({ ...callQuery.value, limit: exportPageSize, offset });
    if (error || !data) return;
    allItems.push(...data.items);
    if (data.items.length < exportPageSize) break;
    offset += exportPageSize;
  }
  const rows = allItems.map(row => {
    const detail = callDetail(row);
    return [row.created_at, row.actor, row.object_id ?? '', detail.outcome ?? '', detail.duration_ms ?? 0, detail.transport ?? '', detail.project_id ?? '', detail.params_sha256 ?? ''];
  });
  const csv = ['created_at,actor,tool,outcome,duration_ms,transport,project_id,params_sha256', ...rows.map(row => row.map(value => csvCell(value)).join(','))].join('\n');
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `xlens-mcp-calls-${Date.now()}.csv`;
  anchor.click();
  URL.revokeObjectURL(url);
}

const heroStats = computed<HeroStat[]>(() => [
  {
    icon: 'mdi:power',
    label: '服务状态',
    value: config.enabled ? '已启用' : '已停用',
    tone: config.enabled ? 'success' : 'default'
  },
  { icon: 'mdi:key-outline', label: 'Token', value: tokens.value.length, tone: 'primary' },
  { icon: 'mdi:tools', label: '可用工具', value: policy.value?.tools?.length ?? 0, tone: 'info' },
  { icon: 'mdi:history', label: '调用记录', value: callTotal.value.toLocaleString(), tone: 'warning' }
]);
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
      <PageHero
        title="MCP 中心"
        description="把 XLens 的能力以 Model Context Protocol 暴露给 AI 客户端"
        icon="mdi:connection"
        :stats="heroStats"
      >
        <template #actions>
          <span class="text-xs" style="color: var(--xl-text-secondary)">{{ config.enabled ? '服务运行中' : '服务已停用' }}</span>
          <NSwitch :value="config.enabled" :loading="switching" size="small" @update:value="toggleEnabled" />
        </template>
      </PageHero>

      <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
        <NTab name="connect">接入</NTab>
        <NTab name="keys">密钥管理</NTab>
        <NTab name="tools">工具策略</NTab>
        <NTab name="calls">调用日志</NTab>
      </NTabs>

      <div v-if="activeTab === 'connect'" class="mcp-connect">
        <SectionCard title="Streamable HTTP" icon="mdi:connection" description="AI 客户端通过该地址接入 MCP 服务">
          <div class="flex flex-col gap-12px">
            <code class="mcp-endpoint xl-mono">{{ origin }}{{ config.mcp_path }}</code>
            <div class="flex flex-wrap items-center gap-6px">
              <NTag size="small" :bordered="false" round>Authorization: Bearer &lt;Token&gt;</NTag>
              <NTag v-if="config.advanced_path" size="small" :bordered="false" round>高级工具入口：{{ config.advanced_path }}</NTag>
            </div>
            <div class="flex justify-end">
              <NButton size="small" type="primary" @click="copyText(origin + config.mcp_path, '接入地址')">
                <template #icon><SvgIcon icon="mdi:content-copy" /></template>
                复制接入地址
              </NButton>
            </div>
          </div>
        </SectionCard>

        <SectionCard title="opencode 配置" icon="mdi:code-json" description="签发 Token 后自动生成，可直接粘贴到 opencode">
          <template #extra>
            <NButton size="tiny" quaternary @click="activeTab = 'keys'">密钥管理</NButton>
          </template>
          <div v-if="created" class="flex flex-col gap-12px">
            <NInput :value="created.opencode_config" type="textarea" :autosize="{ minRows: 8, maxRows: 16 }" readonly size="small" class="font-mono text-xs" />
            <div class="flex justify-end">
              <NButton size="small" @click="copyText(created.opencode_config, '配置')">复制配置</NButton>
            </div>
          </div>
          <EmptyState
            v-else
            compact
            icon="mdi:code-braces"
            title="尚未生成客户端配置"
            description="在「密钥管理」签发一个 Token，系统会自动生成 opencode 客户端配置。"
          >
            <NButton size="small" type="primary" @click="openCreate">签发 Token</NButton>
          </EmptyState>
        </SectionCard>
      </div>

      <template v-if="activeTab === 'keys'">
        <div class="xl-filter-bar xl-filter-bar--card">
          <NButton type="primary" size="small" :disabled="!config.token_store" @click="openCreate">
            <template #icon><SvgIcon icon="mdi:key-plus" /></template>
            签发 Token
          </NButton>
          <NButton v-if="checkedKeys.length" size="small" @click="revokeSelected">吊销选中 {{ checkedKeys.length }}</NButton>
          <div class="flex-1" />
          <span class="xl-page-desc">{{ tokens.length }} 个 Token</span>
        </div>
        <div class="xl-data-region">
          <NDataTable v-model:checked-row-keys="checkedKeys" :columns="tokenColumns" :data="paged" :loading="loading" :row-key="row => row.id" size="small" flex-height class="h-full">
            <template #empty>
              <EmptyState compact icon="mdi:key-outline" title="还没有 Token" description="签发 Token 后，AI 客户端才能通过 MCP 调用 XLens 工具。" />
            </template>
          </NDataTable>
        </div>
        <div class="xl-pagination">
          <div class="flex-1" />
          <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker />
        </div>
      </template>

      <template v-if="activeTab === 'tools'">
        <div class="xl-filter-bar xl-filter-bar--card">
          <NInput v-model:value="toolSearch" size="small" clearable placeholder="工具名称 / 说明" class="xl-control-search">
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
          </NInput>
          <span class="xl-page-desc">{{ toolRows.length }} 个工具</span>
        </div>
        <div class="xl-data-region">
          <NDataTable :columns="toolColumns" :data="toolRows" :loading="loading" :bordered="false" size="small" :row-key="row => row.name" :scroll-x="900" flex-height class="h-full">
            <template #empty><EmptyState compact icon="mdi:tools" title="没有匹配的工具" description="调整搜索关键词，或检查 MCP 服务是否已启用。" /></template>
          </NDataTable>
        </div>
      </template>

      <template v-if="activeTab === 'calls'">
        <div class="xl-filter-bar xl-filter-bar--card">
          <NSelect
            v-model:value="callFilters.object_id"
            :options="[{ label: '全部工具', value: '' }, ...(policy?.tools ?? []).map(tool => ({ label: tool.name, value: tool.name }))]"
            size="small"
            filterable
            class="xl-control-search"
          />
          <NInput v-model:value="callFilters.actor" size="small" clearable placeholder="调用方" class="xl-control-input" />
          <NSelect v-model:value="callFilters.since" :options="[{ label: '全部时间', value: '' }, { label: '近 24 小时', value: '1' }, { label: '近 7 天', value: '7' }, { label: '近 30 天', value: '30' }]" size="small" class="xl-control-select" />
          <NButton size="small" @click="reloadCalls">刷新</NButton>
          <div class="flex-1" />
          <NButton size="small" @click="exportCalls">导出 CSV</NButton>
        </div>
        <div class="xl-data-region">
          <NDataTable :columns="callColumns" :data="callItems" :loading="callLoading" :bordered="false" size="small" :row-key="row => row.id" :scroll-x="1100" flex-height class="h-full">
            <template #empty><EmptyState compact icon="mdi:history" title="暂无 MCP 调用记录" description="AI 客户端调用工具后会在这里留下审计记录。" /></template>
          </NDataTable>
        </div>
        <div class="xl-pagination">
          <div class="flex-1" />
          <NPagination v-model:page="callPage" v-model:page-size="callPageSize" :item-count="callTotal" :page-sizes="callPageSizes" show-size-picker />
        </div>
      </template>

      <NModal v-model:show="createOpen" preset="card" title="签发 Token" style="width: 560px; max-width: calc(100vw - 40px)" :mask-closable="false">
        <NForm label-placement="top" :show-feedback="false">
          <NFormItem label="用途"><NInput v-model:value="newName" placeholder="用途标识，如 opencode" @keyup.enter="submitCreate" /></NFormItem>
          <NFormItem label="过期时间"><NDatePicker v-model:value="newExpiresAt" type="datetime" clearable class="w-full" /></NFormItem>
          <NCheckbox v-model:checked="newRestrictTools">限制可调用工具</NCheckbox>
          <NSelect
            v-model:value="newAllowedTools"
            :disabled="!newRestrictTools"
            :options="(policy?.tools ?? []).map(tool => ({ label: tool.name, value: tool.name }))"
            multiple
            filterable
            class="mt-8px"
          />
        </NForm>
        <template #footer><div class="flex justify-end gap-8px"><NButton @click="createOpen = false">取消</NButton><NButton type="primary" :loading="creating" @click="submitCreate">签发</NButton></div></template>
      </NModal>

      <NModal v-model:show="tokenPolicyVisible" preset="card" title="Token 权限" style="width: 600px; max-width: calc(100vw - 40px)">
        <NForm label-placement="top" :show-feedback="false">
          <NFormItem label="过期时间"><NDatePicker v-model:value="tokenPolicyForm.expiresAt" type="datetime" clearable class="w-full" /></NFormItem>
          <NCheckbox v-model:checked="tokenPolicyForm.restrictTools">限制可调用工具</NCheckbox>
          <NSelect
            v-model:value="tokenPolicyForm.allowedTools"
            :disabled="!tokenPolicyForm.restrictTools"
            :options="(policy?.tools ?? []).map(tool => ({ label: tool.name, value: tool.name }))"
            multiple
            filterable
            class="my-8px"
          />
          <NCheckbox v-model:checked="tokenPolicyForm.disabled">停用此 Token</NCheckbox>
        </NForm>
        <template #footer><div class="flex justify-end gap-8px"><NButton @click="tokenPolicyVisible = false">取消</NButton><NButton type="primary" :loading="tokenPolicySaving" @click="saveTokenPolicy">保存</NButton></div></template>
      </NModal>

      <NModal :show="!!created" preset="card" title="Token 签发成功" style="width: 760px; max-width: calc(100vw - 40px)" :mask-closable="false" @update:show="value => (created = value ? created : null)">
        <template v-if="created">
          <NForm :show-feedback="false" label-placement="top">
            <NFormItem label="Bearer Token"><NInput :value="created.token" readonly /></NFormItem>
            <NButton size="small" @click="copyText(created.token, 'Token')">复制 Token</NButton>
            <NFormItem label="opencode 配置" class="mt-12px"><NInput :value="created.opencode_config" type="textarea" :rows="8" readonly /></NFormItem>
            <NButton size="small" type="primary" @click="copyText(created.opencode_config, '配置')">复制配置</NButton>
          </NForm>
        </template>
      </NModal>

      <NModal :show="!!selectedCall" preset="card" title="MCP 调用详情" style="width: 760px; max-width: calc(100vw - 40px)" @update:show="value => (selectedCall = value ? selectedCall : null)">
        <NDescriptions v-if="selectedCall" :column="1" size="small" bordered label-placement="left">
          <NDescriptionsItem label="时间">{{ selectedCall.created_at }}</NDescriptionsItem>
          <NDescriptionsItem label="调用方">{{ selectedCall.actor }}</NDescriptionsItem>
          <NDescriptionsItem label="工具">{{ selectedCall.object_id }}</NDescriptionsItem>
          <NDescriptionsItem v-for="(value, key) in callDetail(selectedCall)" :key="key" :label="key">
            <span class="font-mono text-xs break-all">{{ value }}</span>
          </NDescriptionsItem>
        </NDescriptions>
      </NModal>
    </NCard>
  </div>
</template>

<style scoped>
/* 接入：两张卡等宽，内容各自撑开，不拉成整屏高 */
.mcp-connect {
  display: grid;
  min-height: 0;
  grid-template-columns: repeat(auto-fit, minmax(360px, 1fr));
  gap: 12px;
  align-items: start;
  overflow-y: auto;
}

.mcp-endpoint {
  display: block;
  padding: 8px 12px;
  color: var(--xl-text);
  background: var(--xl-inset);
  border: 1px solid var(--xl-border);
  border-radius: var(--xl-radius-sm);
  word-break: break-all;
}
</style>
