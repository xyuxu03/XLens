<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NButton, NPopconfirm, NSpace, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { useRouter } from 'vue-router';
import {
  fetchDeleteCustomPipeline,
  fetchExportPipelineYAML,
  fetchImportPipeline,
  fetchListCustomPipelines
} from '@/service/api';
import { copyToClipboard } from '@/utils/clipboard';
import { useTablePage } from '@/composables/useTablePage';

const router = useRouter();
const loading = ref(false);
const rows = ref<Api.Pipeline.Detail[]>([]);

async function load() {
  loading.value = true;
  const { data, error } = await fetchListCustomPipelines();
  if (!error && data) rows.value = data;
  loading.value = false;
}

onMounted(load);

const { page, pageSize, paged, total, pageSizes } = useTablePage(() => rows.value);

const importVisible = ref(false);
const importText = ref('');
const importing = ref(false);
async function submitImport() {
  if (!importText.value.trim()) return;
  importing.value = true;
  try {
    await fetchImportPipeline(importText.value);
    window.$message?.success('Pipeline 导入成功');
    importVisible.value = false;
    importText.value = '';
    load();
  } catch (e) {
    window.$message?.error(`导入失败：${(e as Error).message}`);
  } finally {
    importing.value = false;
  }
}

function toEditor(ref_: string | number) {
  router.push(`/pipeline-editor/${ref_}`);
}

async function exportYAML(row: Api.Pipeline.Pipeline) {
  try {
    const yaml = await fetchExportPipelineYAML(row.id);
    const blob = new Blob([yaml], { type: 'application/yaml' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${row.name}.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  } catch (e) {
    window.$message?.error(`导出失败：${(e as Error).message}`);
  }
}

async function remove(row: Api.Pipeline.Pipeline) {
  const { error } = await fetchDeleteCustomPipeline(row.id);
  if (!error) {
    window.$message?.success('已删除');
    load();
  }
}

const columns: DataTableColumns<Api.Pipeline.Detail> = [
  {
    title: '序号',
    key: 'seq',
    width: 70,
    render: row => h('span', { class: 'font-mono opacity-70' }, `#${row.pipeline.seq}`)
  },
  {
    title: '名称',
    key: 'name',
    render: row =>
      h('div', { class: 'flex items-center gap-1' }, [
        h('span', { class: 'font-mono font-medium' }, row.pipeline.name),
        h(
          NTag,
          { size: 'tiny', bordered: false, type: row.pipeline.scope === 'project' ? 'warning' : 'default' },
          { default: () => (row.pipeline.scope === 'project' ? '项目' : '全局') }
        )
      ])
  },
  { title: '标题', key: 'title', render: row => row.pipeline.title || '—' },
  {
    title: '阶段',
    key: 'stages',
    render: row =>
      h(
        'div',
        { class: 'flex flex-wrap items-center gap-1' },
        row.pipeline.spec.stages.map(s =>
          h('span', { class: 'rounded border border-[rgba(128,128,128,0.2)] px-1.5 py-0.5 font-mono text-xs' }, s.capability)
        )
      )
  },
  { title: '版本', key: 'version', width: 70, render: row => `v${row.pipeline.version}` },
  {
    title: '诊断',
    key: 'diag',
    width: 90,
    render: row => {
      const errs = (row.compiled.diagnostics || []).filter(d => d.severity === 'error').length;
      return errs
        ? h(NTag, { size: 'tiny', bordered: false }, { default: () => `${errs} 错误` })
        : h(NTag, { size: 'tiny', type: 'success', bordered: false }, { default: () => '通过' });
    }
  },
  {
    title: '操作',
    key: 'actions',
    width: 220,
    render: row =>
      h(NSpace, { size: 4 }, {
        default: () => [
          h(NButton, { size: 'small', onClick: () => toEditor(row.pipeline.seq) }, { default: () => '编排' }),
          h(NButton, { size: 'small', onClick: () => copyToClipboard(row.pipeline.name).then(ok => ok && window.$message?.success('已复制名称')) }, { default: () => '复制名' }),
          h(NButton, { size: 'small', onClick: () => exportYAML(row.pipeline) }, { default: () => '导出' }),
          h(NPopconfirm, { onPositiveClick: () => remove(row.pipeline) }, {
            trigger: () => h(NButton, { size: 'small' }, { default: () => '删除' }),
            default: () => '确认删除该 pipeline？'
          })
        ]
      })
  }
];
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
    <div class="xl-page-header">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:sitemap-outline" />
        自定义 Pipeline
      </span>
      <div class="flex-1" />
      <NButton size="small" @click="importVisible = true" class="shrink-0">
        <template #icon><SvgIcon icon="mdi:upload-outline" /></template>
        导入 YAML
      </NButton>
      <NButton type="primary" size="small" @click="toEditor('new')" class="shrink-0">
        <template #icon><SvgIcon icon="mdi:plus" /></template>
        新建 Pipeline
      </NButton>
    </div>

    <div class="xl-data-region">
      <NDataTable
        :columns="columns"
        :data="paged"
        :loading="loading"
        :bordered="false"
        :row-key="r => r.pipeline.id"
        flex-height
        class="h-full"
      >
        <template #empty><NEmpty description="还没有自定义 Pipeline，点击右上角新建" /></template>
      </NDataTable>
    </div>

    <div class="xl-pagination">
      <div class="flex-1" />
      <NPagination v-model:page="page" v-model:page-size="pageSize" :item-count="total" :page-sizes="pageSizes" show-size-picker>
        <template #prefix>共 {{ total }} 条</template>
      </NPagination>
    </div>
      <NModal v-model:show="importVisible" preset="card" title="导入 Pipeline YAML" style="width: 640px" :bordered="false">
      <NInput v-model:value="importText" type="textarea" :rows="14" placeholder="粘贴 Pipeline YAML 内容" class="font-mono" />
      <div class="mt-12px flex justify-end gap-2">
        <NButton @click="importVisible = false">取消</NButton>
        <NButton type="primary" :loading="importing" :disabled="!importText.trim()" @click="submitImport">导入</NButton>
      </div>
    </NModal>
    </NCard>
  </div>
</template>

<style scoped></style>
