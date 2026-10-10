<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';
import { NAlert, NButton, NForm, NFormItem, NInput, NInputGroup, NModal, NPopconfirm, NTag, useMessage } from 'naive-ui';

import {
  fetchMCPConfig,
  fetchSetMCPEnabled,
  fetchListMCPTokens,
  fetchCreateMCPToken,
  fetchDeleteMCPToken
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';
import { useTablePage } from '@/composables/useTablePage';

const route = useRoute();
const message = useMessage();

const loading = ref(false);
const switching = ref(false);
const config = reactive<Api.MCP.Config>({
  enabled: true,
  mcp_path: '/mcp',
  token_store: false,
  master_token: false
});
const tokens = ref<Api.MCP.TokenRow[]>([]);
const checkedKeys = ref<string[]>([]);

async function load() {
  loading.value = true;
  const [cfgRes, tokRes] = await Promise.all([fetchMCPConfig(), fetchListMCPTokens()]);
  if (!cfgRes.error && cfgRes.data) Object.assign(config, cfgRes.data);
  if (!tokRes.error && tokRes.data) tokens.value = tokRes.data;
  loading.value = false;
}

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => tokens.value);

async function toggleEnabled(v: boolean) {
  switching.value = true;
  const { error } = await fetchSetMCPEnabled(v);
  if (!error) {
    config.enabled = v;
    message.success(v ? 'MCP 服务已启用' : 'MCP 服务已停用（所有 /mcp 调用即刻拒绝）');
  }
  switching.value = false;
}

// ---------------------------------------------------------------------------
// issue token
// ---------------------------------------------------------------------------

const createOpen = ref(false);
const creating = ref(false);
const newName = ref('');
const created = ref<Api.MCP.TokenCreated | null>(null);

function openCreate() {
  newName.value = '';
  createOpen.value = true;
}

async function submitCreate() {
  const name = newName.value.trim();
  if (!name) {
    message.warning('请输入用途名称（如 opencode）');
    return;
  }
  creating.value = true;
  const { data, error } = await fetchCreateMCPToken(name);
  creating.value = false;
  if (error) return;
  if (data?.token) {
    created.value = data;
    createOpen.value = false;
    load();
  }
}

async function copyText(text: string, what: string) {
  const ok = await copyToClipboard(text);
  if (ok) message.success(`${what}已复制`);
  else message.error('复制失败，请手动选择复制');
}

async function revoke(row: Api.MCP.TokenRow) {
  const { error } = await fetchDeleteMCPToken(row.id);
  if (!error) {
    message.success(`已吊销 Token「${row.name}」`);
    load();
  }
}

async function revokeSelected() {
  const rows = tokens.value.filter(t => checkedKeys.value.includes(t.id));
  let ok = 0;
  for (const r of rows) {
    const { error } = await fetchDeleteMCPToken(r.id);
    if (!error) ok += 1;
  }
  message.success(`已吊销 ${ok} 个 Token`);
  checkedKeys.value = [];
  load();
}

const columns = [
  { type: 'selection' as const, width: 36 },
  { title: '用途名称', key: 'name', width: 200, render: (row: Api.MCP.TokenRow) => h('span', { class: 'font-mono' }, row.name) },
  { title: '创建时间', key: 'created_at', width: 180, render: (row: Api.MCP.TokenRow) => formatFromNow(row.created_at) },
  {
    title: '最近使用',
    key: 'last_used_at',
    width: 180,
    render: (row: Api.MCP.TokenRow) => (row.last_used_at ? formatFromNow(row.last_used_at) : '从未使用')
  },
  {
    title: '操作',
    key: 'actions',
    width: 100,
    render: (row: Api.MCP.TokenRow) =>
      h(
        NPopconfirm,
        { positiveText: '吊销', negativeText: '取消', onPositiveClick: () => revoke(row) },
        {
          trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, { default: () => '吊销' }),
          default: () => '确定吊销此 Token？吊销后立即失效'
        }
      )
  }
];

const origin = computed(() => window.location.origin.replace(/\/$/, ''));
</script>

<template>
  <div class="flex-col h-full gap-12px">
    <!-- 标题栏：标题 + 状态 + 操作（XShell 三段式） -->
    <div class="flex-y-center gap-12px shrink-0 flex-wrap">
      <span class="flex-y-center gap-8px text-16px font-600 shrink-0">
        <SvgIcon :icon="route.meta.icon" :local-icon="route.meta.localIcon" class="text-20px" />
        MCP 服务与凭证
      </span>
      <NTag size="small" :type="config.enabled ? 'success' : 'default'" :bordered="false" class="shrink-0">
        {{ config.enabled ? '已启用' : '已停用' }}
      </NTag>
      <div class="flex-1" />
      <NSpace :wrap="false" align="center" :size="8" class="shrink-0">
        <NButton v-if="checkedKeys.length" size="small" @click="revokeSelected">
          吊销选中 ({{ checkedKeys.length }})
        </NButton>
        <NButton type="primary" size="small" :disabled="!config.token_store" @click="openCreate">签发 Token</NButton>
        <div class="flex items-center gap-2">
          <span class="text-xs opacity-60">{{ config.enabled ? '启用' : '停用' }}</span>
          <NSwitch :value="config.enabled" :loading="switching" size="small" @update:value="toggleEnabled" />
        </div>
      </NSpace>
    </div>

      <!-- endpoint / 鉴权 / 计数 一行速览 -->
      <div class="mb-4 flex flex-wrap items-center gap-x-6 gap-y-2 text-xs">
        <div class="flex items-center gap-2">
          <span class="opacity-60">Streamable HTTP</span>
          <code class="rounded bg-gray-50 px-2 py-1 font-mono">{{ origin }}{{ config.mcp_path }}</code>
          <NButton size="tiny" quaternary @click="copyText(origin + config.mcp_path, 'URL')">复制</NButton>
        </div>
        <div class="flex items-center gap-2">
          <span class="opacity-60">鉴权</span>
          <NTag size="tiny" :bordered="false">Bearer</NTag>
          <span class="opacity-60">主 Token {{ config.master_token ? '已配置' : '未配置' }}</span>
        </div>
        <div class="flex items-center gap-2">
          <span class="opacity-60">已签发 Token</span>
          <span class="font-mono tabular-nums">{{ tokens.length }}</span>
        </div>
      </div>

    <!-- 表格区撑满剩余高度 -->
    <div class="card-wrapper flex-1 min-h-0 overflow-hidden bg-container">
      <NDataTable
        v-model:checked-row-keys="checkedKeys"
        :columns="columns"
        :data="paged"
        :loading="loading"
        :row-key="(row: Api.MCP.TokenRow) => row.id"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="暂无 Token，点击「签发 Token」为 Agent 创建凭证" /></template>
      </NDataTable>
    </div>

    <div class="flex-y-center gap-8px shrink-0">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <!-- 签发对话框 -->
    <NModal v-model:show="createOpen" preset="card" title="签发 Token" class="w-420px" :mask-closable="false">
      <NInput v-model:value="newName" placeholder="用途标识，如 opencode" @keyup.enter="submitCreate" />
      <div class="mt-8px text-xs opacity-60">Token 用于 MCP 客户端鉴权，明文仅在签发后展示一次。</div>
      <template #footer>
        <NSpace justify="end">
          <NButton @click="createOpen = false">取消</NButton>
          <NButton type="primary" :loading="creating" @click="submitCreate">签发</NButton>
        </NSpace>
      </template>
    </NModal>

    <!-- 一次性明文 -->
    <NModal
      :show="!!created"
      preset="card"
      title="Token 签发成功"
      class="w-620px"
      :mask-closable="false"
      @update:show="v => (created = v ? created : null)"
    >
      <template v-if="created">
        <NAlert type="warning" :show-icon="true" class="mb-16px" title="请立即复制保存，关闭后凭证明文将无法再次查看" />
        <NForm :show-feedback="false" label-placement="top" size="small">
          <NFormItem label="Bearer Token">
            <NInputGroup>
              <NInput :value="created.token" readonly  size="small" />
              <NButton @click="copyText(created.token, 'Token')">复制</NButton>
            </NInputGroup>
          </NFormItem>
          <NFormItem label="opencode 配置片段 (~/.config/opencode/opencode.json)">
            <NInput :value="created.opencode_config" type="textarea" :rows="8" readonly  size="small" />
            <NButton class="mt-8px" type="primary" @click="copyText(created.opencode_config, 'opencode 配置')">
              复制配置片段
            </NButton>
          </NFormItem>
        </NForm>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>