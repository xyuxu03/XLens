<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue';
import { NButton, NPopconfirm, NTag } from 'naive-ui';
import type { DataTableColumns, UploadCustomRequestOptions } from 'naive-ui';
import {
  fetchCreatePoCPlugin,
  fetchDeletePoCPlugin,
  fetchDeletePoCPlugins,
  fetchDownloadPoCTemplate,
  fetchExportPoCPlugins,
  fetchPoCPlugins,
  fetchPoCPluginSource,
  fetchSavePoCPluginSource,
  fetchSyncPoCPlugins,
  uploadPoCPlugin
} from '@/service/api';
import { SEVERITY_STYLE } from '@/components/custom/asset/catalog';
import { formatFromNow } from '@/utils/format';

const defaultSource = `from xing.core.BasePlugin import BasePlugin
from xing.utils import http_req
from xing.core import PluginType, SchemeType

class Plugin(BasePlugin):
    def __init__(self):
        super(Plugin, self).__init__()
        self.plugin_type = PluginType.POC
        self.vul_name = "漏洞名称"
        self.app_name = "应用名称"
        self.severity = "High"
        self.scheme = [SchemeType.HTTPS, SchemeType.HTTP]

    def verify(self, target):
        conn = http_req(target)
        if conn.status_code == 200 and b"keyword" in conn.content:
            return target
`;
const loading = ref(false);
const rows = ref<Api.Rules.PoCPlugin[]>([]);
const checked = ref<string[]>([]);
const filters = reactive({ search: '', app: '', severity: '', type: '' });
const filtered = computed(() => rows.value.filter(row =>
  (!filters.app || row.app_name.toLowerCase().includes(filters.app.toLowerCase())) &&
  (!filters.severity || row.severity.toLowerCase() === filters.severity) &&
  (!filters.type || row.plugin_type === filters.type)
));
async function load() {
  loading.value = true;
  const { data, error } = await fetchPoCPlugins({ search: filters.search || undefined });
  if (!error && data) rows.value = data.items ?? [];
  loading.value = false;
}
onMounted(load);

const editorVisible = ref(false);
const editorLoading = ref(false);
const saving = ref(false);
const editing = ref('');
const form = reactive({ plugin_name: '', content: '' });
function openCreate() {
  editing.value = '';
  Object.assign(form, { plugin_name: '', content: defaultSource });
  editorVisible.value = true;
}
async function openEdit(row: Api.Rules.PoCPlugin) {
  editing.value = row.plugin_name;
  form.plugin_name = row.plugin_name;
  form.content = '';
  editorVisible.value = true;
  editorLoading.value = true;
  const { data, error } = await fetchPoCPluginSource(row.plugin_name);
  editorLoading.value = false;
  if (!error && data) form.content = data.content;
}
async function save() {
  if (!form.plugin_name.trim() || !form.content.trim()) return;
  saving.value = true;
  const payload = { plugin_name: form.plugin_name.trim(), content: form.content };
  const { error } = editing.value ? await fetchSavePoCPluginSource(payload) : await fetchCreatePoCPlugin(payload);
  saving.value = false;
  if (!error) {
    editorVisible.value = false;
    window.$message?.success('已保存');
    await load();
  }
}
async function remove(names: string[]) {
  const { error } = names.length === 1 ? await fetchDeletePoCPlugin(names[0]!) : await fetchDeletePoCPlugins(names);
  if (!error) {
    checked.value = [];
    await load();
  }
}
async function upload({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) return;
  try {
    await uploadPoCPlugin(file.file);
    await load();
    onFinish();
  } catch {
    onError();
  }
}
function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = name;
  anchor.click();
  URL.revokeObjectURL(url);
}
async function exportSelected() {
  try {
    saveBlob(await fetchExportPoCPlugins(checked.value), 'xlens-poc-plugins.zip');
  } catch {
    window.$message?.error('导出失败');
  }
}
async function downloadTemplate() {
  try {
    saveBlob(await fetchDownloadPoCTemplate(), 'poc_template.py');
  } catch {
    window.$message?.error('下载失败');
  }
}
async function synchronize() {
  const { data, error } = await fetchSyncPoCPlugins();
  if (!error) {
    window.$message?.success(`已同步 ${data?.synchronized ?? 0} 个插件`);
    await load();
  }
}
const columns: DataTableColumns<Api.Rules.PoCPlugin> = [
  { type: 'selection', width: 36 },
  { title: '漏洞名称', key: 'vul_name', minWidth: 200, render: row => h('a', { class: 'text-primary', onClick: () => openEdit(row) }, row.vul_name || row.plugin_name) },
  { title: '应用', key: 'app_name', width: 140 },
  {
    title: '严重度',
    key: 'severity',
    width: 90,
    render: row => {
      const style = SEVERITY_STYLE[row.severity.toLowerCase()] ?? SEVERITY_STYLE.info;
      return h(NTag, { size: 'small', type: style.type, bordered: false }, { default: () => row.severity || '—' });
    }
  },
  { title: '类型', key: 'plugin_type', width: 90 },
  { title: '协议', key: 'scheme', minWidth: 160 },
  { title: '插件名', key: 'plugin_name', minWidth: 160, render: row => h('span', { class: 'font-mono text-xs' }, row.plugin_name) },
  { title: '更新时间', key: 'updated_at', width: 120, render: row => formatFromNow(row.updated_at) },
  {
    title: '操作',
    key: 'actions',
    width: 130,
    render: row => h('div', { class: 'xl-row-actions' }, [
      h(NButton, { size: 'small', onClick: () => openEdit(row) }, { default: () => '编辑' }),
      h(NPopconfirm, { onPositiveClick: () => remove([row.plugin_name]) }, {
        trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
        default: () => '删除该插件？'
      })
    ])
  }
];
</script>

<template>
  <div class="xl-tab-body">
    <div class="xl-filter-bar">
      <NInput v-model:value="filters.search" size="small" clearable placeholder="漏洞 / 应用 / 插件名" style="width: 210px" @keyup.enter="load" />
      <NInput v-model:value="filters.app" size="small" clearable placeholder="应用" style="width: 130px" />
      <NSelect v-model:value="filters.severity" :options="['critical', 'high', 'medium', 'low', 'info'].map(value => ({ label: value, value }))" size="small" clearable placeholder="严重度" style="width: 120px" />
      <NSelect v-model:value="filters.type" :options="[{ label: 'PoC', value: 'poc' }, { label: '弱口令', value: 'brute' }]" size="small" clearable placeholder="类型" style="width: 120px" />
      <NButton size="small" @click="load">查询</NButton>
      <div class="flex-1" />
      <NButton size="small" @click="synchronize">同步</NButton>
      <NButton size="small" @click="downloadTemplate">模板下载</NButton>
      <NUpload :show-file-list="false" accept=".py" :custom-request="upload"><NButton size="small">导入 .py</NButton></NUpload>
      <NButton size="small" type="primary" @click="openCreate">新建 PoC</NButton>
      <NButton v-if="checked.length" size="small" @click="exportSelected">导出选中（{{ checked.length }}）</NButton>
      <NButton v-if="checked.length" size="small" @click="remove(checked)">删除选中</NButton>
    </div>
    <div class="xl-data-region">
      <NDataTable
        v-model:checked-row-keys="checked"
        :columns="columns"
        :data="filtered"
        :loading="loading"
        :bordered="false"
        size="small"
        :row-key="row => row.plugin_name"
        :scroll-x="1250"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="暂无 Python PoC 插件" /></template>
      </NDataTable>
    </div>

    <NModal v-model:show="editorVisible" preset="card" :title="editing ? `编辑 ${editing}` : '新建 Python PoC'" style="width: min(900px, calc(100vw - 32px))" :bordered="false">
      <NSpin :show="editorLoading">
        <NForm label-placement="top" size="small" :show-feedback="false">
          <NFormItem label="插件文件名（字母、数字、下划线）"><NInput v-model:value="form.plugin_name" :disabled="!!editing" placeholder="example_poc.py" /></NFormItem>
          <NFormItem label="Python 源码"><NInput v-model:value="form.content" type="textarea" :rows="24" class="font-mono text-12px" /></NFormItem>
        </NForm>
      </NSpin>
      <template #footer><div class="flex justify-end gap-8px"><NButton @click="editorVisible = false">取消</NButton><NButton type="primary" :loading="saving" @click="save">保存</NButton></div></template>
    </NModal>
  </div>
</template>
