<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { NButton, NPopconfirm, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import {
  fetchCDNRules,
  fetchCreateCDNRule,
  fetchDeleteCDNRule,
  fetchDeleteCDNRules,
  fetchTestCDNRule,
  fetchUpdateCDNRule
} from '@/service/api';
import { formatFromNow } from '@/utils/format';

const loading = ref(false);
const rows = ref<Api.Rules.CDNRule[]>([]);
const checked = ref<string[]>([]);
const search = ref('');
const filtered = computed(() => {
  const keyword = search.value.trim().toLowerCase();
  return keyword ? rows.value.filter(row => `${row.provider} ${row.cidrs.join(' ')} ${row.cname_suffixes.join(' ')}`.toLowerCase().includes(keyword)) : rows.value;
});
async function load() {
  loading.value = true;
  const { data, error } = await fetchCDNRules();
  if (!error && data) rows.value = data.items ?? [];
  loading.value = false;
}
onMounted(load);

const modal = ref(false);
const saving = ref(false);
const editing = ref<Api.Rules.CDNRule | null>(null);
const form = reactive({ provider: '', cidrs: '', cnameSuffixes: '', enabled: true });
function openCreate() {
  editing.value = null;
  Object.assign(form, { provider: '', cidrs: '', cnameSuffixes: '', enabled: true });
  modal.value = true;
}
function openEdit(row: Api.Rules.CDNRule) {
  editing.value = row;
  Object.assign(form, { provider: row.provider, cidrs: row.cidrs.join('\n'), cnameSuffixes: row.cname_suffixes.join('\n'), enabled: row.enabled });
  modal.value = true;
}
function lines(value: string) {
  return value.split('\n').map(item => item.trim()).filter(Boolean);
}
async function save() {
  if (!form.provider.trim() || (!form.cidrs.trim() && !form.cnameSuffixes.trim())) return;
  saving.value = true;
  const payload = { provider: form.provider.trim(), cidrs: lines(form.cidrs), cname_suffixes: lines(form.cnameSuffixes), enabled: form.enabled };
  const { error } = editing.value ? await fetchUpdateCDNRule(editing.value.id, payload) : await fetchCreateCDNRule(payload);
  saving.value = false;
  if (error) return;
  modal.value = false;
  window.$message?.success('已保存');
  await load();
}
async function toggle(row: Api.Rules.CDNRule) {
  const { error } = await fetchUpdateCDNRule(row.id, {
    provider: row.provider,
    cidrs: row.cidrs,
    cname_suffixes: row.cname_suffixes,
    enabled: !row.enabled
  });
  if (!error) await load();
}
async function remove(ids: string[]) {
  const { error } = ids.length === 1 ? await fetchDeleteCDNRule(ids[0]!) : await fetchDeleteCDNRules(ids);
  if (!error) {
    checked.value = [];
    await load();
  }
}

const testVisible = ref(false);
const testing = ref(false);
const testForm = reactive({ ips: '', cnames: '' });
const testResult = ref<{ matched: boolean; provider: string } | null>(null);
async function runTest() {
  testing.value = true;
  const { data, error } = await fetchTestCDNRule({ ips: lines(testForm.ips), cnames: lines(testForm.cnames) });
  testing.value = false;
  if (!error && data) testResult.value = data;
}

const columns: DataTableColumns<Api.Rules.CDNRule> = [
  { type: 'selection', width: 36 },
  { title: 'CDN 厂商', key: 'provider', minWidth: 160, ellipsis: { tooltip: true }, render: row => h('a', { class: 'text-primary', onClick: () => openEdit(row) }, row.provider) },
  {
    title: 'IP CIDR',
    key: 'cidrs',
    minWidth: 220, ellipsis: { tooltip: true },
    render: row => h('div', { class: 'flex flex-wrap gap-4px' }, row.cidrs.length
      ? row.cidrs.slice(0, 4).map(value => h(NTag, { size: 'tiny', bordered: false }, { default: () => value }))
      : '—')
  },
  {
    title: 'CNAME 后缀',
    key: 'cname_suffixes',
    minWidth: 220, ellipsis: { tooltip: true },
    render: row => h('div', { class: 'flex flex-wrap gap-4px' }, row.cname_suffixes.length
      ? row.cname_suffixes.slice(0, 4).map(value => h(NTag, { size: 'tiny', bordered: false }, { default: () => value }))
      : '—')
  },
  {
    title: '状态',
    key: 'enabled',
    width: 90,
    render: row => h('a', { class: row.enabled ? 'text-green-600' : 'opacity-50', onClick: () => toggle(row) }, row.enabled ? '启用' : '停用')
  },
  { title: '更新时间', key: 'updated_at', width: 120, render: row => formatFromNow(row.updated_at) },
  {
    title: '操作',
    key: 'actions',
    width: 130,
    render: row => h('div', { class: 'flex gap-2' }, [
      h(NButton, { size: 'small', onClick: () => openEdit(row) }, { default: () => '编辑' }),
      h(NPopconfirm, { onPositiveClick: () => remove([row.id]) }, {
        trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
        default: () => '删除该 CDN 规则？'
      })
    ])
  }
];
</script>

<template>
  <div class="xl-tab-stack h-full min-h-0">
    <div class="xl-filter-panel">
      <NInput v-model:value="search" size="small" clearable placeholder="厂商 / CIDR / CNAME" style="width: 240px" />
      <NTag size="small" :bordered="false">{{ rows.length }} 条规则</NTag>
      <NTag size="small" type="success" :bordered="false">{{ rows.filter(row => row.enabled).length }} 条启用</NTag>
      <div class="flex-1" />
      <NButton size="small" @click="testVisible = true; testResult = null">匹配测试</NButton>
      <NButton size="small" type="primary" @click="openCreate">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        新建规则
      </NButton>
      <NButton v-if="checked.length" size="small" @click="remove(checked)">删除选中 {{ checked.length }}</NButton>
    </div>
    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checked"
        :columns="columns"
        :data="filtered"
        :loading="loading"
        :bordered="false"
        size="small"
        :row-key="row => row.id"
        :scroll-x="1050"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="暂无 CDN 规则" /></template>
      </NDataTable>
    </div>

    <NModal v-model:show="modal" preset="card" :title="editing ? '编辑 CDN 规则' : '新建 CDN 规则'" style="width: 680px; max-width: calc(100vw - 40px)" :bordered="false">
      <NForm label-placement="top" :show-feedback="false">
        <NFormItem label="厂商名称"><NInput v-model:value="form.provider" placeholder="Cloudflare / 阿里云 CDN" /></NFormItem>
        <NFormItem label="IP CIDR"><NInput v-model:value="form.cidrs" type="textarea" :rows="5" class="font-mono" placeholder="103.21.244.0/22" /></NFormItem>
        <NFormItem label="CNAME 后缀"><NInput v-model:value="form.cnameSuffixes" type="textarea" :rows="5" class="font-mono" placeholder="cdn.example.net" /></NFormItem>
        <NFormItem label="启用"><NSwitch v-model:value="form.enabled" /></NFormItem>
      </NForm>
      <template #footer>
        <div class="flex justify-end gap-8px"><NButton @click="modal = false">取消</NButton><NButton type="primary" :loading="saving" @click="save">保存</NButton></div>
      </template>
    </NModal>

    <NModal v-model:show="testVisible" preset="card" title="CDN 匹配测试" style="width: 640px; max-width: calc(100vw - 40px)" :bordered="false">
      <NForm label-placement="top" :show-feedback="false">
        <NFormItem label="IP"><NInput v-model:value="testForm.ips" type="textarea" :rows="3" class="font-mono" /></NFormItem>
        <NFormItem label="CNAME"><NInput v-model:value="testForm.cnames" type="textarea" :rows="3" class="font-mono" /></NFormItem>
        <div class="flex-y-center justify-between">
          <NTag v-if="testResult" :type="testResult.matched ? 'success' : 'default'" :bordered="false">
            {{ testResult.matched ? `命中：${testResult.provider}` : '未命中' }}
          </NTag>
          <div v-else />
          <NButton type="primary" :loading="testing" @click="runTest">测试</NButton>
        </div>
      </NForm>
    </NModal>
  </div>
</template>
