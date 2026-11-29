<script setup lang="ts">
import { h, onMounted, reactive, ref } from 'vue';
import { NButton, NDatePicker, NInput, NSelect, NTag, useMessage } from 'naive-ui';
import type { DataTableColumns, PaginationProps } from 'naive-ui';
import { deleteAuditLogs, fetchAuditLogs } from '@/service/api';
import { formatDateTime } from '@/utils/format';

const message = useMessage();
const loading = ref(false);
const entries = ref<Api.Audit.LogEntry[]>([]);
const checkedRowKeys = ref<string[]>([]);
const deleting = ref(false);

// Filter set (server-side): action, actor, time window.
const action = ref<string | null>(null);
const actor = ref('');
const range = ref<[number, number] | null>(null);

const actionMeta: Record<string, { label: string; kind: 'success' | 'error' | 'warning' | 'info' | 'default' }> = {
  login_success: { label: '登录成功', kind: 'success' },
  login_failed: { label: '登录失败', kind: 'error' },
  registered: { label: '注册账号', kind: 'info' },
  user_created: { label: '创建账号', kind: 'info' },
  user_updated: { label: '更新账号', kind: 'warning' },
  mcp_token_issued: { label: '签发 MCP Token', kind: 'info' },
  mcp_token_revoked: { label: '吊销 MCP Token', kind: 'warning' },
  mcp_tokens_toggled: { label: '开关 MCP 服务', kind: 'warning' },
  project_scope_updated: { label: '修改项目范围', kind: 'warning' },
  project_egress_updated: { label: '修改出网策略', kind: 'warning' },
  project_auth_updated: { label: '修改项目认证', kind: 'warning' },
  project_created: { label: '创建项目', kind: 'info' },
  project_deleted: { label: '删除项目', kind: 'error' },
  scan_created: { label: '创建扫描', kind: 'info' },
  scan_deleted: { label: '删除扫描', kind: 'error' },
  channel_created: { label: '创建通知渠道', kind: 'info' },
  channel_updated: { label: '更新通知渠道', kind: 'warning' },
  channel_deleted: { label: '删除通知渠道', kind: 'error' },
  proxy_created: { label: '新增代理', kind: 'info' },
  proxy_updated: { label: '更新代理', kind: 'warning' },
  proxy_deleted: { label: '删除代理', kind: 'error' },
  proxy_default_updated: { label: '设置默认代理', kind: 'warning' },
  capture_updated: { label: '修改流量捕获', kind: 'warning' },
  audit_logs_deleted: { label: '删除审计日志', kind: 'error' }
};
const actionOptions = Object.entries(actionMeta).map(([value, m]) => ({ label: m.label, value }));

const actorKindMeta: Record<string, { label: string; type: 'success' | 'info' | 'default' }> = {
  user: { label: '用户', type: 'info' },
  agent: { label: 'Agent', type: 'success' },
  system: { label: '系统', type: 'default' }
};

const pagination = reactive<PaginationProps>({
  page: 1,
  pageSize: 50,
  itemCount: 0,
  showSizePicker: true,
  pageSizes: [20, 50, 100],
  onChange: (page: number) => {
    pagination.page = page;
    load();
  },
  onUpdatePageSize: (pageSize: number) => {
    pagination.pageSize = pageSize;
    pagination.page = 1;
    load();
  }
});

async function load() {
  loading.value = true;
  const params: Api.Audit.ListParams = {
    limit: pagination.pageSize ?? 50,
    offset: ((pagination.page ?? 1) - 1) * (pagination.pageSize ?? 50)
  };
  if (action.value) params.action = action.value;
  if (actor.value.trim()) params.actor = actor.value.trim();
  if (range.value) {
    params.since = new Date(range.value[0]).toISOString();
    params.until = new Date(range.value[1]).toISOString();
  }
  const { data, error } = await fetchAuditLogs(params);
  if (!error && data) {
    entries.value = data.items;
    pagination.itemCount = data.total;
  } else {
    const status = (error as { response?: { status?: number } } | null)?.response?.status;
    if (status === 403) message.error('仅系统管理员可查看审计日志');
  }
  loading.value = false;
}

function removeSelected() {
  const count = checkedRowKeys.value.length;
  if (!count || deleting.value) return;
  window.$dialog?.warning({
    title: '删除审计日志',
    content: `确认删除选中的 ${count} 条日志？此操作不可恢复。`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      deleting.value = true;
      const { data, error } = await deleteAuditLogs(checkedRowKeys.value);
      deleting.value = false;
      if (error || !data) {
        message.error('删除审计日志失败');
        return;
      }
      checkedRowKeys.value = [];
      if (entries.value.length === count && (pagination.page ?? 1) > 1) pagination.page = (pagination.page ?? 1) - 1;
      message.success(`已删除 ${data.deleted} 条日志`);
      await load();
    }
  });
}

const rowKey = (row: Api.Audit.LogEntry) => row.id;

const columns: DataTableColumns<Api.Audit.LogEntry> = [
  { type: 'selection', width: 36, fixed: 'left' },
  {
    title: '时间',
    key: 'created_at',
    width: 170,
    render: row => h('span', { class: 'text-12px' }, formatDateTime(row.created_at))
  },
  {
    title: '操作者',
    key: 'actor',
    width: 140,
    render: row =>
      h('div', { class: 'flex items-center gap-2' }, [
        h('span', { class: 'font-medium' }, row.actor),
        h(
          NTag,
          { size: 'tiny', bordered: false, type: actorKindMeta[row.actor_kind]?.type ?? 'default' },
          { default: () => (actorKindMeta[row.actor_kind]?.label ?? row.actor_kind) }
        )
      ])
  },
  {
    title: '动作',
    key: 'action',
    width: 130,
    render: row => {
      const meta = actionMeta[row.action];
      return meta
        ? h(NTag, { size: 'small', bordered: false, type: meta.kind }, { default: () => meta.label })
        : h(NTag, { size: 'small', bordered: false }, { default: () => row.action });
    }
  },
  {
    title: '对象',
    key: 'object',
    width: 220,
    render: row =>
      row.object_type
        ? h(
            'span',
            { class: 'block truncate text-12px', title: `${row.object_type}:${row.object_id || ''}` },
            `${row.object_type}:${row.object_id && row.object_id.length > 18 ? `${row.object_id.slice(0, 8)}…` : row.object_id}`
          )
        : h('span', { class: 'opacity-60' }, '—')
  },
  { title: '详情', key: 'detail', minWidth: 200, ellipsis: { tooltip: true }, render: row => h('span', { class: 'block truncate text-12px', title: row.detail || '—' }, row.detail || '—') },
  { title: '来源 IP', key: 'ip', width: 120, render: row => row.ip || '—' }
];

onMounted(load);
</script>

<template>
  <div class="xl-tab-stack h-full min-h-0">
    <PageHeader title="审计日志" description="登录、配置变更与扫描操作记录">
      <template #actions>
        <NButton
          size="small"
          type="error"
          :disabled="!checkedRowKeys.length"
          :loading="deleting"
          @click="removeSelected"
        >
          <template #icon><SvgIcon icon="mdi:delete-outline" /></template>
          {{ checkedRowKeys.length ? `删除选中 (${checkedRowKeys.length})` : '删除日志' }}
        </NButton>
        <NButton size="small" :loading="loading" @click="load">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新
        </NButton>
      </template>
    </PageHeader>

    <div class="xl-filter-bar">
      <NSelect
        v-model:value="action"
        :options="actionOptions"
        clearable
        placeholder="动作"
        size="small"
        class="w-150px shrink-0"
        @update:value="pagination.page = 1; load()"
      />
      <NInput
        v-model:value="actor"
        placeholder="操作者"
        size="small"
        class="xl-control-input"
        clearable
        @keyup-enter="pagination.page = 1; load()"
        @clear="pagination.page = 1; load()"
      />
      <NDatePicker
        v-model:value="range"
        type="datetimerange"
        clearable
        size="small"
        class="w-320px shrink-0"
        @update:value="pagination.page = 1; load()"
      />
    </div>

    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checkedRowKeys"
        :columns="columns"
        :data="entries"
        :loading="loading"
        :row-key="rowKey"
        :pagination="pagination"
        remote
        :scroll-x="1036"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="暂无审计日志" /></template>
      </NDataTable>
    </div>
  </div>
</template>

<style scoped></style>
