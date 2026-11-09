<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NButton, NPopconfirm } from 'naive-ui';
import type { DataTableColumns, UploadCustomRequestOptions } from 'naive-ui';
import {
  fetchCreateSystemBackup,
  fetchDeleteSystemBackup,
  fetchDownloadSystemBackup,
  fetchSystemBackups,
  uploadSystemRestore
} from '@/service/api';
import { formatFromNow } from '@/utils/format';

const loading = ref(false);
const creating = ref(false);
const restoring = ref(false);
const rows = ref<Api.System.Backup[]>([]);
const restored = ref<Api.System.RestoreResult | null>(null);
function bytes(value: number) {
  if (value >= 1 << 30) return `${(value / (1 << 30)).toFixed(2)} GB`;
  if (value >= 1 << 20) return `${(value / (1 << 20)).toFixed(2)} MB`;
  return `${Math.max(1, Math.round(value / 1024))} KB`;
}
async function load() {
  loading.value = true;
  const { data, error } = await fetchSystemBackups();
  if (!error && data) rows.value = data.items ?? [];
  loading.value = false;
}
onMounted(load);
async function createBackup() {
  creating.value = true;
  const { error } = await fetchCreateSystemBackup();
  creating.value = false;
  if (!error) {
    window.$message?.success('备份已创建');
    await load();
  }
}
async function download(row: Api.System.Backup) {
  const { data, error } = await fetchDownloadSystemBackup(row.name);
  if (error || !data) return;
  const url = URL.createObjectURL(data);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = row.name;
  anchor.click();
  URL.revokeObjectURL(url);
}
async function restore({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) return;
  restoring.value = true;
  try {
    restored.value = await uploadSystemRestore(file.file);
    window.$message?.success('恢复包已暂存，重启后生效');
    onFinish();
  } catch {
    onError();
  } finally {
    restoring.value = false;
  }
}
const columns: DataTableColumns<Api.System.Backup> = [
  { title: '备份文件', key: 'name', minWidth: 300, render: row => h('span', { class: 'font-mono text-xs' }, row.name) },
  { title: '大小', key: 'size', width: 100, render: row => bytes(row.size) },
  { title: 'SHA-256', key: 'sha256', minWidth: 180, ellipsis: { tooltip: true }, render: row => h('span', { class: 'font-mono text-xs' }, row.sha256) },
  { title: '创建时间', key: 'created_at', width: 130, render: row => formatFromNow(row.created_at) },
  {
    title: '操作',
    key: 'actions',
    width: 140,
    render: row => h('div', { class: 'flex gap-2' }, [
      h(NButton, { size: 'small', onClick: () => download(row) }, { default: () => '下载' }),
      h(NPopconfirm, { onPositiveClick: async () => { await fetchDeleteSystemBackup(row.name); await load(); } }, {
        trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
        default: () => '删除该备份？'
      })
    ])
  }
];
</script>

<template>
  <div class="xl-tab-stack h-full min-h-0">
    <div class="xl-toolbar">
      <NButton size="small" type="primary" :loading="creating" @click="createBackup">
        <template #icon><SvgIcon icon="mdi:database-plus-outline" /></template>
        创建备份
      </NButton>
      <NUpload :show-file-list="false" accept=".db,application/octet-stream" :custom-request="restore">
        <NButton size="small" :loading="restoring">
          <template #icon><SvgIcon icon="mdi:database-refresh-outline" /></template>
          上传恢复包
        </NButton>
      </NUpload>
      <NTag v-if="restored" size="small" type="warning" :bordered="false">恢复已暂存 · 重启后生效</NTag>
      <div class="flex-1" />
      <NButton size="small" @click="load">刷新</NButton>
    </div>
    <div class="xl-data-region">
      <NDataTable :columns="columns" :data="rows" :loading="loading" :bordered="false" size="small" :row-key="row => row.name" flex-height class="h-full">
        <template #empty><NEmpty description="暂无备份" /></template>
      </NDataTable>
    </div>
  </div>
</template>
