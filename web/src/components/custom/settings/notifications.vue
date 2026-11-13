<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { NButton, NPopconfirm, NSpace, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import {
  fetchCreateChannel,
  fetchDeleteChannel,
  fetchListChannels,
  fetchNotifyEvents,
  fetchTestChannel,
  fetchUpdateChannel
} from '@/service/api';
import { formatFromNow } from '@/utils/format';
import { copyToClipboard } from '@/utils/clipboard';
import { MODAL_WIDTH } from '@/constants/ui';
import { useTablePage } from '@/composables/useTablePage';

const loading = ref(false);
const rows = ref<Api.Notify.Channel[]>([]);
const eventsCatalog = ref<string[]>([]);
const kindsCatalog = ref<string[]>([]);

async function load() {
  loading.value = true;
  const [cRes, eRes] = await Promise.all([fetchListChannels(), fetchNotifyEvents()]);
  if (!cRes.error && cRes.data) rows.value = cRes.data;
  if (!eRes.error && eRes.data) {
    eventsCatalog.value = eRes.data.events;
    kindsCatalog.value = eRes.data.kinds;
  }
  loading.value = false;
}

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => rows.value);

const kindMeta: Record<string, { label: string; icon: string }> = {
  webhook: { label: 'Webhook', icon: 'mdi:webhook' },
  feishu: { label: '飞书', icon: 'simple-icons:feishu' },
  dingtalk: { label: '钉钉', icon: 'simple-icons:dingtalk' },
  wps: { label: 'WPS 协作', icon: 'mdi:webhook' },
  serverchan: { label: 'Server酱', icon: 'mdi:bell-ring-outline' },
  telegram: { label: 'Telegram', icon: 'mdi:telegram' }
};

const eventLabel: Record<string, string> = {
  scan_completed: '扫描完成',
  scan_failed: '扫描失败',
  new_assets: '新增资产',
  vuln_found: '发现漏洞',
  intel_new: '情报监控新结果'
};

// kind → config fields ([key, label, secret?, required?])
const kindFields: Record<string, [string, string, boolean, boolean][]> = {
  webhook: [
    ['url', 'Webhook 回调地址', false, true],
    ['secret', '签名密钥', true, false]
  ],
  feishu: [
    ['webhook_url', '机器人 Webhook URL', false, true],
    ['secret', '签名校验密钥', true, false]
  ],
  dingtalk: [
    ['webhook_url', '机器人 Webhook URL', false, true],
    ['secret', '加签密钥', true, false]
  ],
  wps: [
    ['url', 'Webhook 地址', false, true],
    ['secret', '签名密钥', true, false],
    ['key', '机器人 Key', false, true]
  ],
  serverchan: [['key', 'SendKey', true, true]],
  telegram: [
    ['bot_token', 'Bot Token', true, true],
    ['chat_id', 'Chat ID', false, true]
  ]
};

const modal = ref(false);
const editing = ref<Api.Notify.Channel | null>(null);
const testing = ref('');
const form = reactive({
  name: '',
  kind: 'webhook',
  config: {} as Record<string, string>,
  events: [] as string[],
  enabled: true
});

const configFields = computed(() => kindFields[form.kind] || []);

function openCreate() {
  editing.value = null;
  Object.assign(form, { name: '', kind: kindsCatalog.value[0] || 'webhook', config: {}, events: ['scan_completed', 'new_assets', 'intel_new'], enabled: true });
  modal.value = true;
}

function openEdit(ch: Api.Notify.Channel) {
  editing.value = ch;
  const cfg: Record<string, string> = {};
  for (const [k, v] of Object.entries(ch.config || {})) cfg[k] = String(v ?? '');
  Object.assign(form, {
    name: ch.name,
    kind: ch.kind,
    config: cfg,
    events: [...(ch.events || [])],
    enabled: ch.enabled
  });
  modal.value = true;
}

async function save() {
  if (!form.name.trim()) {
    window.$message?.error('名称不能为空');
    return;
  }
  for (const [key, label, , required] of configFields.value) {
    if (required && !String(form.config[key] || '').trim()) {
      window.$message?.error(`${label} 不能为空`);
      return;
    }
  }
  const payload: Api.Notify.Request = {
    name: form.name,
    kind: form.kind,
    config: { ...form.config },
    events: form.events,
    enabled: form.enabled
  };
  const { error } = editing.value
    ? await fetchUpdateChannel(editing.value.id, payload)
    : await fetchCreateChannel(payload);
  if (error) {
    window.$message?.error(String((error as { msg?: string }).msg || '保存失败'));
    return;
  }
  window.$message?.success('已保存');
  modal.value = false;
  load();
}

async function testChannel(ch: Api.Notify.Channel) {
  testing.value = ch.id;
  const { error } = await fetchTestChannel(ch.id);
  testing.value = '';
  if (error) {
    window.$message?.error('测试发送失败：' + String((error as { msg?: string }).msg || ''));
    return;
  }
  window.$message?.success('测试消息已发送');
}

function callbackURL(row: Api.Notify.Channel) {
  const origin = (import.meta.env.VITE_SERVICE_BASE_URL || window.location.origin).replace(/\/$/, '');
  return `${origin}/api/v1/webhooks/wps/${row.id}`;
}

async function copyCallback(row: Api.Notify.Channel) {
  const ok = await copyToClipboard(callbackURL(row));
  window.$message?.[ok ? 'success' : 'error'](ok ? '回调地址已复制' : '复制失败');
}

const columns: DataTableColumns<Api.Notify.Channel> = [
  {
    title: '渠道',
    key: 'name',
    render: row =>
      h('div', {}, [
        h('div', { class: 'font-medium' }, row.name),
        h('div', { class: 'text-xs opacity-60' }, `#${row.seq} · ${kindMeta[row.kind]?.label || row.kind}`)
      ])
  },
  {
    title: '订阅事件',
    key: 'events',
    render: row =>
      h(
        'div',
        { class: 'flex flex-wrap gap-1' },
        (row.events || []).map(e => h(NTag, { size: 'tiny', bordered: false }, { default: () => eventLabel[e] || e }))
      )
  },
  {
    title: '回调地址',
    key: 'callback',
    minWidth: 300, ellipsis: { tooltip: true },
    render: row =>
      row.kind === 'wps'
        ? h('div', { class: 'flex items-center gap-4px' }, [
            h('span', { class: 'block truncate font-mono text-xs', title: callbackURL(row) }, callbackURL(row)),
            h(NButton, { size: 'tiny', onClick: () => copyCallback(row) }, { default: () => '复制' })
          ])
        : '—'
  },
  {
    title: '更新于',
    key: 'updated_at',
    width: 110,
    render: row => formatFromNow(row.updated_at)
  },
  {
    title: '操作',
    key: 'actions',
    width: 230,
    render: row =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { size: 'small', loading: testing.value === row.id, onClick: () => testChannel(row) }, { default: () => '测试' }),
          h(NButton, { size: 'small', onClick: () => openEdit(row) }, { default: () => '编辑' }),
          h(NPopconfirm, { onPositiveClick: async () => { await fetchDeleteChannel(row.id); load(); } }, {
            trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
            default: () => '确认删除该渠道？'
          })
        ]
      })
  }
];
</script>

<template>
  <div class="xl-tab-stack h-full min-h-0">
    <div class="xl-page-header">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:bell-outline" />
        通知渠道
      </span>
      <div class="flex-1" />
      <NButton type="primary" size="small" class="shrink-0" @click="openCreate">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        新建渠道
      </NButton>
    </div>

    <div class="xl-data-region">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        :row-key="r => r.id"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="还没有通知渠道，点击右上角新建" /></template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>

    <NModal v-model:show="modal" preset="card" :title="editing ? '编辑渠道' : '新建渠道'" :style="{ width: `${MODAL_WIDTH.rich}px`, maxWidth: 'calc(100vw - 40px)' }">
      <NForm label-placement="top" :show-feedback="false">
        <div class="grid grid-cols-2 gap-12px">
          <NFormItem label="名称">
            <NInput v-model:value="form.name" placeholder="如：SRC 告警群" />
          </NFormItem>
          <NFormItem label="类型">
            <NSelect v-model:value="form.kind" :options="kindsCatalog.map(k => ({ label: kindMeta[k]?.label || k, value: k }))" />
          </NFormItem>
        </div>
        <NFormItem v-for="[key, label, secret, required] in configFields" :key="key" :label="label" :required="required">
          <NInput v-model:value="form.config[key]" :type="secret ? 'password' : 'text'" :show-password-on="secret ? 'click' : undefined" />
        </NFormItem>
        <NAlert v-if="form.kind === 'wps'" type="info" :bordered="false" class="mb-12px">
          填写机器人 Key 后，可在列表复制回调地址，WPS 群 @机器人 即可让 AI 执行扫描。
        </NAlert>
        <NFormItem label="订阅事件">
          <NCheckboxGroup v-model:value="form.events">
            <NSpace>
              <NCheckbox v-for="e in eventsCatalog" :key="e" :value="e">{{ eventLabel[e] || e }}</NCheckbox>
            </NSpace>
          </NCheckboxGroup>
        </NFormItem>
      </NForm>
      <template #footer>
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-8px">
            <NSwitch v-model:value="form.enabled" />
            <span class="text-xs text-secondary">启用</span>
          </div>
          <div class="flex gap-8px">
            <NButton @click="modal = false">取消</NButton>
            <NButton type="primary" @click="save">保存</NButton>
          </div>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped></style>
