<script setup lang="ts">
import { computed, h, onMounted, reactive, ref, watch } from 'vue';
import { NButton, NTag } from 'naive-ui';
import type { UploadCustomRequestOptions } from 'naive-ui';
import {
  fetchCreateFalsePositive,
  fetchCreateFingerprint,
  fetchCreateNucleiTemplate,
  fetchDeleteFalsePositive,
  fetchDeleteFingerprints,
  fetchDeleteNucleiTemplate,
  fetchDictionaries,
  fetchDictionaryPreview,
  fetchDictionarySource,
  fetchDownloadNucleiTemplate,
  fetchDryRunNucleiTemplate,
  fetchExportDictionary,
  fetchExportFingerprints,
  fetchExportNucleiTemplates,
  fetchFalsePositiveBlacklist,
  fetchFingerprints,
  fetchImportFingerprints,
  fetchListProjects,
  fetchNucleiStats,
  fetchNucleiTemplateSource,
  fetchNucleiTemplates,
  fetchSaveDictionary,
  fetchSetNucleiTemplateEnabled,
  fetchSyncNucleiTemplates,
  fetchUpdateFalsePositive,
  fetchUpdateFingerprint,
  fetchUpdateNucleiTemplate,
  uploadDictionary,
  uploadNucleiTemplates
} from '@/service/api';
import { usePagedQuery } from '@/composables/usePagedQuery';
import { SEVERITY_OPTIONS, SEVERITY_STYLE } from '@/components/custom/asset/catalog';
import PoCPlugins from '@/components/custom/rules/poc-plugins.vue';

const activeTab = ref('community');
const stats = ref<Api.Rules.Stats | null>(null);

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename;
  anchor.click();
  URL.revokeObjectURL(url);
}

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

// ---------------------------------------------------------------------------
// Nuclei 社区 / 自建模板
// ---------------------------------------------------------------------------
const filters = reactive({ search: '', severity: '', tag: '' });
const searchInput = ref('');
const tagInput = ref('');
const templateChecked = ref<string[]>([]);
const templateQuery = computed<Api.Rules.TemplateQuery>(() => ({
  search: filters.search || undefined,
  severity: filters.severity || undefined,
  tag: filters.tag || undefined,
  scope: activeTab.value === 'custom' ? 'custom' : 'community',
  include_disabled: activeTab.value === 'custom' ? '1' : undefined
}));
const { items, total, page, pageSize, pageSizes, loading, reload } = usePagedQuery<
  Api.Rules.Template,
  Api.Rules.TemplateQuery
>({
  filters: templateQuery,
  fetcher: async query => {
    const { data, error } = await fetchNucleiTemplates(query);
    return { data, error };
  }
});

let templateDebounce: ReturnType<typeof setTimeout> | undefined;
watch(searchInput, value => {
  if (templateDebounce) clearTimeout(templateDebounce);
  templateDebounce = setTimeout(() => (filters.search = value.trim()), 300);
});
watch(tagInput, value => {
  if (templateDebounce) clearTimeout(templateDebounce);
  templateDebounce = setTimeout(() => (filters.tag = value.trim()), 300);
});
watch(activeTab, () => {
  templateChecked.value = [];
});

async function loadStats() {
  const { data, error } = await fetchNucleiStats();
  if (!error && data) stats.value = data;
}

async function refreshTemplates() {
  templateChecked.value = [];
  await loadStats();
  reload();
}

async function rebuildIndex() {
  const { error } = await fetchNucleiTemplates({ refresh: '1', limit: 1 });
  if (error) return;
  window.$message?.success('模板索引已刷新');
  await refreshTemplates();
}

const syncing = ref(false);
async function syncCommunity() {
  syncing.value = true;
  const { data, error } = await fetchSyncNucleiTemplates();
  syncing.value = false;
  if (error) return;
  window.$message?.success(`已同步 ${data?.extracted ?? 0} 个模板`);
  await refreshTemplates();
}

const uploading = ref(false);
async function onUpload({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) {
    onError();
    return;
  }
  uploading.value = true;
  try {
    const result = await uploadNucleiTemplates(file.file);
    window.$message?.success(`已写入 ${result.extracted} 个模板，当前启用 ${result.total} 个`);
    await refreshTemplates();
    onFinish();
  } catch (error) {
    window.$message?.error(errorMessage(error));
    onError();
  } finally {
    uploading.value = false;
  }
}

const sourceVisible = ref(false);
const sourceLoading = ref(false);
const sourceSaving = ref(false);
const sourceIsNew = ref(false);
const sourceManaged = ref(false);
const sourceEnabled = ref(true);
const sourcePath = ref('');
const sourceText = ref('');
const sourceTitle = computed(() => {
  if (sourceIsNew.value) return '新建 Nuclei 模板';
  return `${sourceManaged.value ? '编辑' : '查看'} ${sourcePath.value.split('/').pop() || '模板'}`;
});

const newTemplateYAML = `id: xlens-custom-template
info:
  name: XLens Custom Template
  author: xlens
  severity: info
  description: Custom HTTP detection
  tags: custom
http:
  - method: GET
    path:
      - "{{BaseURL}}/"
    matchers:
      - type: status
        status:
          - 200
`;

function openTemplateCreate() {
  sourceIsNew.value = true;
  sourceManaged.value = true;
  sourceEnabled.value = true;
  sourcePath.value = 'custom/xlens-custom-template.yaml';
  sourceText.value = newTemplateYAML;
  sourceVisible.value = true;
}

async function openSource(row: Api.Rules.Template) {
  sourceVisible.value = true;
  sourceLoading.value = true;
  sourceIsNew.value = false;
  sourceManaged.value = row.managed;
  sourceEnabled.value = row.enabled;
  sourcePath.value = row.path;
  sourceText.value = '';
  const { data, error } = await fetchNucleiTemplateSource(row.path);
  sourceLoading.value = false;
  if (error || !data) return;
  sourceText.value = data.source;
  sourceManaged.value = data.managed;
  sourceEnabled.value = data.enabled;
}

async function saveSource() {
  if (!sourcePath.value.trim() || !sourceText.value.trim()) return;
  sourceSaving.value = true;
  const payload = { path: sourcePath.value.trim(), source: sourceText.value };
  const { data, error } = sourceIsNew.value
    ? await fetchCreateNucleiTemplate(payload)
    : await fetchUpdateNucleiTemplate(payload);
  sourceSaving.value = false;
  if (error || !data) return;
  if ('path' in data) sourcePath.value = data.path;
  sourceIsNew.value = false;
  sourceManaged.value = true;
  window.$message?.success('模板已保存并刷新索引');
  sourceVisible.value = false;
  await refreshTemplates();
}

async function toggleTemplate(row: Api.Rules.Template) {
  const { error } = await fetchSetNucleiTemplateEnabled(row.path, !row.enabled);
  if (error) return;
  window.$message?.success(row.enabled ? '模板已移出扫描目录' : '模板已恢复');
  await refreshTemplates();
}

async function deleteTemplate(row: Api.Rules.Template) {
  if (!window.confirm(`确认删除模板 ${row.id}？`)) return;
  const { error } = await fetchDeleteNucleiTemplate(row.path);
  if (error) return;
  window.$message?.success('模板已删除');
  if (sourceVisible.value && sourcePath.value === row.path) sourceVisible.value = false;
  await refreshTemplates();
}

async function downloadTemplate(row: Api.Rules.Template) {
  try {
    const blob = await fetchDownloadNucleiTemplate(row.path);
    saveBlob(blob, row.path.split(/[\\/]/).pop() || `${row.id}.yaml`);
  } catch (error) {
    window.$message?.error(errorMessage(error));
  }
}

async function exportSelectedTemplates() {
  if (!templateChecked.value.length) return;
  try {
    const blob = await fetchExportNucleiTemplates(templateChecked.value);
    saveBlob(blob, 'xlens-nuclei-templates.zip');
    templateChecked.value = [];
  } catch (error) {
    window.$message?.error(errorMessage(error));
  }
}

const templateColumns = computed(() => [
  { type: 'selection' as const, width: 36 },
  {
    title: '模板 ID',
    key: 'id',
    minWidth: 190,
    render: (row: Api.Rules.Template) =>
      h('a', { class: 'font-mono text-sm text-primary', onClick: () => openSource(row) }, row.id)
  },
  {
    title: '漏洞名称',
    key: 'name',
    minWidth: 230,
    render: (row: Api.Rules.Template) => h('span', { class: 'text-sm' }, row.name)
  },
  {
    title: '严重度',
    key: 'severity',
    width: 86,
    render: (row: Api.Rules.Template) => {
      const style = SEVERITY_STYLE[row.severity] ?? SEVERITY_STYLE.info;
      return h(NTag, { size: 'small', type: style.type, bordered: false, round: true }, { default: () => style.label });
    }
  },
  {
    title: '状态',
    key: 'enabled',
    width: 76,
    render: (row: Api.Rules.Template) =>
      h(
        NTag,
        { size: 'small', type: row.enabled ? 'success' : 'default', bordered: false },
        { default: () => (row.enabled ? '启用' : '禁用') }
      )
  },
  {
    title: '标签',
    key: 'tags',
    minWidth: 160,
    render: (row: Api.Rules.Template) =>
      h(
        'div',
        { class: 'flex flex-wrap gap-1' },
        (row.tags ?? []).slice(0, 3).map(tag => h(NTag, { size: 'small', bordered: false }, { default: () => tag }))
      )
  },
  {
    title: '操作',
    key: 'actions',
    width: 320,
    fixed: 'right' as const,
    render: (row: Api.Rules.Template) => {
      const actions = [
        h(NButton, { size: 'small', onClick: () => openSource(row) }, { default: () => (row.managed ? '编辑' : '源码') }),
        h(NButton, { size: 'small', onClick: () => downloadTemplate(row) }, { default: () => '下载' })
      ];
      if (row.enabled) {
        actions.push(h(NButton, { size: 'small', onClick: () => openDryRun(row) }, { default: () => 'DryRun' }));
      }
      if (row.managed) {
        actions.push(
          h(NButton, { size: 'small', onClick: () => toggleTemplate(row) }, { default: () => (row.enabled ? '禁用' : '启用') }),
          h(NButton, { size: 'small', onClick: () => deleteTemplate(row) }, { default: () => '删除' })
        );
      }
      return h('div', { class: 'xl-row-actions' }, actions);
    }
  }
]);

// ---------------------------------------------------------------------------
// 单模板 DryRun
// ---------------------------------------------------------------------------
const dryRunVisible = ref(false);
const dryRunning = ref(false);
const dryRunTemplate = ref<Api.Rules.Template | null>(null);
const dryRunForm = reactive({ project_id: '', target: '' });
const projects = ref<Api.Project.Project[]>([]);
const projectOptions = computed(() =>
  projects.value.map(project => ({ label: `#${project.seq} ${project.name}`, value: project.id }))
);

async function openDryRun(row: Api.Rules.Template) {
  dryRunTemplate.value = row;
  dryRunForm.project_id = '';
  dryRunForm.target = '';
  dryRunVisible.value = true;
  if (!projects.value.length) {
    const { data, error } = await fetchListProjects();
    if (!error && data) projects.value = data;
  }
}

async function submitDryRun() {
  if (!dryRunTemplate.value || !dryRunForm.project_id || !dryRunForm.target.trim()) return;
  dryRunning.value = true;
  const { data, error } = await fetchDryRunNucleiTemplate({
    project_id: dryRunForm.project_id,
    target: dryRunForm.target.trim(),
    path: dryRunTemplate.value.path
  });
  dryRunning.value = false;
  if (error || !data) return;
  window.$message?.success(`DryRun 已创建：${data.scan_id}`);
  dryRunVisible.value = false;
}

// ---------------------------------------------------------------------------
// 内嵌 / 自定义文本字典
// ---------------------------------------------------------------------------
const dicts = ref<Api.Rules.Dictionary[]>([]);
const dictName = ref<Api.Rules.Dictionary['name']>('subdomain-brute');
const dictSearch = ref('');
const dictFilters = reactive({ search: '' });
const {
  items: words,
  total: wordTotal,
  page: wordPage,
  pageSize: wordPageSize,
  pageSizes: wordPageSizes,
  loading: wordLoading,
  reload: reloadWords
} = usePagedQuery<string, { name: string; search?: string }>({
  filters: computed(() => ({ name: dictName.value, search: dictFilters.search || undefined })),
  pageSize: 100,
  fetcher: async query => {
    const { data, error } = await fetchDictionaryPreview(query);
    return { data, error };
  }
});
let dictionaryDebounce: ReturnType<typeof setTimeout> | undefined;
watch(dictSearch, value => {
  if (dictionaryDebounce) clearTimeout(dictionaryDebounce);
  dictionaryDebounce = setTimeout(() => (dictFilters.search = value.trim()), 300);
});

const wordRows = computed(() => words.value.map(word => ({ word })));
const wordColumns = [
  {
    title: '#',
    key: 'idx',
    width: 80,
    render: (_: { word: string }, index: number) => (wordPage.value - 1) * wordPageSize.value + index + 1
  },
  { title: '条目', key: 'word', render: (row: { word: string }) => h('span', { class: 'font-mono text-sm' }, row.word) }
];

async function loadDictionaries() {
  const { data, error } = await fetchDictionaries();
  if (!error && data) dicts.value = data.items;
}

const dictionaryVisible = ref(false);
const dictionaryLoading = ref(false);
const dictionarySaving = ref(false);
const dictionaryContent = ref('');
const dictionaryCustom = ref(false);

async function openDictionaryEditor() {
  dictionaryVisible.value = true;
  dictionaryLoading.value = true;
  dictionaryContent.value = '';
  const { data, error } = await fetchDictionarySource(dictName.value);
  dictionaryLoading.value = false;
  if (error || !data) return;
  dictionaryContent.value = data.content;
  dictionaryCustom.value = data.custom;
}

async function saveDictionaryContent() {
  dictionarySaving.value = true;
  const { error } = await fetchSaveDictionary(dictName.value, dictionaryContent.value);
  dictionarySaving.value = false;
  if (error) return;
  dictionaryCustom.value = true;
  window.$message?.success('自定义字典已保存');
  dictionaryVisible.value = false;
  await loadDictionaries();
  reloadWords();
}

async function exportCurrentDictionary() {
  try {
    saveBlob(await fetchExportDictionary(dictName.value), `${dictName.value}.txt`);
  } catch (error) {
    window.$message?.error(errorMessage(error));
  }
}

const dictionaryUploading = ref(false);
async function onDictionaryUpload({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) {
    onError();
    return;
  }
  dictionaryUploading.value = true;
  try {
    const result = await uploadDictionary(dictName.value, file.file);
    window.$message?.success(`字典已上传（${result.count} 行）`);
    await loadDictionaries();
    reloadWords();
    onFinish();
  } catch (error) {
    window.$message?.error(errorMessage(error));
    onError();
  } finally {
    dictionaryUploading.value = false;
  }
}

// ---------------------------------------------------------------------------
// 指纹库
// ---------------------------------------------------------------------------
const fpRules = ref<Api.Rules.Fingerprint[]>([]);
const fpLoading = ref(false);
const fpChecked = ref<string[]>([]);
const fpSearch = ref('');
const fpFiltered = computed(() => {
  const keyword = fpSearch.value.trim().toLowerCase();
  if (!keyword) return fpRules.value;
  return fpRules.value.filter(rule => `${rule.name} ${rule.pattern}`.toLowerCase().includes(keyword));
});

async function loadFingerprints() {
  fpLoading.value = true;
  const { data, error } = await fetchFingerprints();
  if (!error && data) fpRules.value = data.items ?? [];
  fpLoading.value = false;
}

const fpModal = ref(false);
const fpEditing = ref<Api.Rules.Fingerprint | null>(null);
const fpForm = reactive({ name: '', field: 'body' as Api.Rules.Fingerprint['field'], pattern: '', regex: false });
const fpFieldOptions = [
  { label: '响应体 body', value: 'body' },
  { label: '标题 title', value: 'title' },
  { label: 'Server 头', value: 'server' },
  { label: '响应头 headers', value: 'headers' },
  { label: 'URL', value: 'url' },
  { label: '证书 cert', value: 'cert' }
];

function openFpCreate() {
  fpEditing.value = null;
  Object.assign(fpForm, { name: '', field: 'body', pattern: '', regex: false });
  fpModal.value = true;
}

function openFpEdit(row: Api.Rules.Fingerprint) {
  fpEditing.value = row;
  Object.assign(fpForm, { name: row.name, field: row.field, pattern: row.pattern, regex: row.regex });
  fpModal.value = true;
}

async function saveFp() {
  if (!fpForm.name.trim() || !fpForm.pattern.trim()) return;
  const save = fpEditing.value ? fetchUpdateFingerprint.bind(null, fpEditing.value.id) : fetchCreateFingerprint;
  const { error } = await save({ ...fpForm });
  if (error) return;
  window.$message?.success('指纹已保存');
  fpModal.value = false;
  await loadFingerprints();
}

async function deleteFp(ids: string[]) {
  const { error } = await fetchDeleteFingerprints(ids);
  if (error) return;
  window.$message?.success(`已删除 ${ids.length} 条`);
  fpChecked.value = [];
  await loadFingerprints();
}

const fpImportVisible = ref(false);
const fpImportText = ref('');
async function submitFpImport() {
  try {
    const parsed = JSON.parse(fpImportText.value);
    const rules = Array.isArray(parsed) ? parsed : (parsed.rules ?? []);
    if (!rules.length) {
      window.$message?.warning('未解析到指纹规则');
      return;
    }
    const { data, error } = await fetchImportFingerprints(rules);
    if (error) return;
    window.$message?.success(`导入 ${data?.imported ?? 0} 条`);
    fpImportVisible.value = false;
    fpImportText.value = '';
    await loadFingerprints();
  } catch {
    window.$message?.error('JSON 解析失败');
  }
}

async function exportFp() {
  const { data, error } = await fetchExportFingerprints();
  if (error || !data) return;
  saveBlob(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }), 'xlens-fingerprints.json');
}

const fpColumns = [
  { type: 'selection' as const, width: 36 },
  {
    title: '指纹名称',
    key: 'name',
    minWidth: 160,
    render: (row: Api.Rules.Fingerprint) => h('a', { class: 'text-primary', onClick: () => openFpEdit(row) }, row.name)
  },
  { title: '匹配字段', key: 'field', width: 110 },
  {
    title: '规则',
    key: 'pattern',
    minWidth: 240,
    render: (row: Api.Rules.Fingerprint) => h('span', { class: 'font-mono text-xs' }, row.pattern)
  },
  {
    title: '类型',
    key: 'regex',
    width: 80,
    render: (row: Api.Rules.Fingerprint) => (row.regex ? '正则' : '文本')
  },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    render: (row: Api.Rules.Fingerprint) =>
      h('div', { class: 'xl-row-actions' }, [
        h(NButton, { size: 'small', onClick: () => openFpEdit(row) }, { default: () => '编辑' }),
        h(NButton, { size: 'small', onClick: () => deleteFp([row.id]) }, { default: () => '删除' })
      ])
  }
];

// ---------------------------------------------------------------------------
// 误报黑名单
// ---------------------------------------------------------------------------
const suppressionSearch = ref('');
const suppressionChecked = ref<string[]>([]);
const {
  items: suppressionItems,
  total: suppressionTotal,
  page: suppressionPage,
  pageSize: suppressionPageSize,
  pageSizes: suppressionPageSizes,
  loading: suppressionLoading,
  reload: reloadSuppressions
} = usePagedQuery<Api.Rules.FalsePositive, { search?: string; offset?: number; limit?: number }>({
  filters: computed(() => ({ search: suppressionSearch.value || undefined })),
  fetcher: async query => {
    const { data, error } = await fetchFalsePositiveBlacklist(query);
    return { data, error };
  }
});
const suppressionModal = ref(false);
const suppressionSaving = ref(false);
const suppressionForm = reactive({ project_id: '', template_id: '', target: '', matcher: '', reason: '' });
async function openSuppressionCreate() {
  Object.assign(suppressionForm, { project_id: '', template_id: '', target: '', matcher: '', reason: '' });
  suppressionModal.value = true;
  if (!projects.value.length) {
    const { data, error } = await fetchListProjects();
    if (!error && data) projects.value = data;
  }
}
async function saveSuppression() {
  if (!suppressionForm.template_id.trim()) return;
  suppressionSaving.value = true;
  const { error } = await fetchCreateFalsePositive({
    project_id: suppressionForm.project_id || undefined,
    template_id: suppressionForm.template_id.trim(),
    target: suppressionForm.target.trim(),
    matcher: suppressionForm.matcher.trim(),
    reason: suppressionForm.reason.trim()
  });
  suppressionSaving.value = false;
  if (error) return;
  suppressionModal.value = false;
  window.$message?.success('已加入误报黑名单');
  reloadSuppressions();
}
async function deleteSuppressions(ids: string[]) {
  let failed = 0;
  for (const id of ids) {
    const { error } = await fetchDeleteFalsePositive(id);
    if (error) failed += 1;
  }
  if (failed) window.$message?.warning(`${failed} 条删除失败`);
  suppressionChecked.value = [];
  reloadSuppressions();
}
async function toggleSuppression(row: Api.Rules.FalsePositive) {
  const { error } = await fetchUpdateFalsePositive(row.id, {
    project_id: row.project_id,
    template_id: row.template_id,
    target: row.target,
    matcher: row.matcher,
    reason: row.reason,
    enabled: !row.enabled
  });
  if (!error) reloadSuppressions();
}
const suppressionColumns = [
  { type: 'selection' as const, width: 36 },
  { title: '模板 ID', key: 'template_id', minWidth: 180, render: (row: Api.Rules.FalsePositive) => h('span', { class: 'font-mono text-xs' }, row.template_id) },
  { title: '目标匹配', key: 'target', minWidth: 200, render: (row: Api.Rules.FalsePositive) => h('span', { class: 'font-mono text-xs' }, row.target || '全部目标') },
  { title: 'Matcher', key: 'matcher', width: 130 },
  { title: '原因', key: 'reason', minWidth: 160, ellipsis: { tooltip: true } },
  { title: '范围', key: 'project_id', width: 110, render: (row: Api.Rules.FalsePositive) => (row.project_id ? projectName(row.project_id) : '全部资产组') },
  {
    title: '状态',
    key: 'enabled',
    width: 80,
    render: (row: Api.Rules.FalsePositive) => h(NButton, { size: 'small', onClick: () => toggleSuppression(row) }, { default: () => (row.enabled ? '已启用' : '已停用') })
  },
  {
    title: '操作',
    key: 'actions',
    width: 90,
    render: (row: Api.Rules.FalsePositive) => h(NButton, { size: 'small', onClick: () => deleteSuppressions([row.id]) }, { default: () => '解除' })
  }
];
function projectName(id: string) {
  return projects.value.find(project => project.id === id)?.name ?? id;
}

onMounted(async () => {
  await Promise.all([loadStats(), loadFingerprints(), loadDictionaries()]);
});
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
    <div class="xl-toolbar">
      <span class="xl-page-title">
        <SvgIcon icon="mdi:library-outline" class="text-20px" />
        规则中心
      </span>
      <NTag size="small" :bordered="false" type="info">启用 {{ stats?.total ?? '…' }}</NTag>
      <NTag size="small" :bordered="false">自建 {{ stats?.managed ?? 0 }}</NTag>
      <NTag size="small" :bordered="false">禁用 {{ stats?.disabled ?? 0 }}</NTag>
      <NTag
        v-for="(count, severity) in stats?.by_severity"
        :key="severity"
        size="small"
        :bordered="false"
        :type="SEVERITY_STYLE[severity]?.type ?? 'default'"
      >
        {{ SEVERITY_STYLE[severity]?.label ?? severity }} {{ count }}
      </NTag>
      <div class="xl-page-actions">
        <NButton v-if="activeTab === 'community'" size="small" type="primary" :loading="syncing" @click="syncCommunity">
          <template #icon><SvgIcon icon="mdi:cloud-sync-outline" /></template>
          同步社区模板
        </NButton>
        <NUpload
          v-if="activeTab === 'community' || activeTab === 'custom'"
          :show-file-list="false"
          accept=".zip,.yaml,.yml"
          :custom-request="onUpload"
        >
          <NButton size="small" :loading="uploading">
            <template #icon><SvgIcon icon="mdi:upload-outline" /></template>
            上传模板
          </NButton>
        </NUpload>
        <NButton v-if="activeTab === 'community' || activeTab === 'custom'" size="small" @click="rebuildIndex">
          <template #icon><SvgIcon icon="mdi:refresh" /></template>
          刷新索引
        </NButton>
      </div>
    </div>

    <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
      <NTab name="community">社区模板</NTab>
      <NTab name="custom">自建模板</NTab>
      <NTab name="pocs">Python PoC</NTab>
      <NTab name="blacklist">误报黑名单</NTab>
      <NTab name="dicts">内嵌 / 自定义字典</NTab>
      <NTab name="fingerprints">指纹库</NTab>
    </NTabs>

    <template v-if="activeTab === 'community' || activeTab === 'custom'">
      <div class="xl-filter-bar">
        <NInput
          v-model:value="searchInput"
          placeholder="模板 ID / 名称 / CVE / 描述"
          size="small"
          clearable
          style="width: 280px"
        />
        <NSelect
          v-model:value="filters.severity"
          :options="SEVERITY_OPTIONS"
          size="small"
          placeholder="全部严重度"
          clearable
          style="width: 130px"
        />
        <NInput v-model:value="tagInput" placeholder="标签" size="small" clearable style="width: 150px" />
        <div class="flex-1" />
        <NButton v-if="templateChecked.length" size="small" @click="exportSelectedTemplates">
          导出选中（{{ templateChecked.length }}）
        </NButton>
        <NButton v-if="activeTab === 'custom'" size="small" type="primary" @click="openTemplateCreate">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建模板
        </NButton>
      </div>
      <div class="xl-data-region">
        <NDataTable
          v-model:checked-row-keys="templateChecked"
          :columns="templateColumns"
          :data="items"
          :loading="loading"
          :bordered="false"
          size="small"
          flex-height
          class="h-full"
          :scroll-x="1250"
          :row-key="(row: Api.Rules.Template) => row.path"
        >
          <template #empty>
            <NEmpty :description="activeTab === 'custom' ? '暂无自建模板' : '没有匹配的模板'" />
          </template>
        </NDataTable>
      </div>
      <div class="xl-pagination">
        <div class="flex-1" />
        <NPagination
          v-model:page="page"
          v-model:page-size="pageSize"
          :item-count="total"
          :page-sizes="pageSizes"
          show-size-picker
        >
          <template #prefix>共 {{ total }} 条</template>
        </NPagination>
      </div>
    </template>

    <PoCPlugins v-else-if="activeTab === 'pocs'" class="min-h-0 flex-1" />

    <template v-else-if="activeTab === 'blacklist'">
      <div class="xl-filter-bar">
        <NInput v-model:value="suppressionSearch" placeholder="模板 / 目标 / 原因" size="small" clearable style="width: 240px" />
        <NButton size="small" type="primary" @click="openSuppressionCreate">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          手动加入
        </NButton>
        <NButton v-if="suppressionChecked.length" size="small" @click="deleteSuppressions(suppressionChecked)">
          解除选中（{{ suppressionChecked.length }}）
        </NButton>
      </div>
      <div class="xl-data-region">
        <NDataTable
          v-model:checked-row-keys="suppressionChecked"
          :columns="suppressionColumns"
          :data="suppressionItems"
          :loading="suppressionLoading"
          :bordered="false"
          size="small"
          flex-height
          class="h-full"
          :scroll-x="1100"
          :row-key="(row: Api.Rules.FalsePositive) => row.id"
        >
          <template #empty><NEmpty description="暂无误报规则" /></template>
        </NDataTable>
      </div>
      <div class="xl-pagination">
        <div class="flex-1" />
        <NPagination
          v-model:page="suppressionPage"
          v-model:page-size="suppressionPageSize"
          :item-count="suppressionTotal"
          :page-sizes="suppressionPageSizes"
          show-size-picker
        >
          <template #prefix>共 {{ suppressionTotal }} 条</template>
        </NPagination>
      </div>
    </template>

    <template v-else-if="activeTab === 'dicts'">
      <div class="xl-filter-bar">
        <NSelect
          v-model:value="dictName"
          :options="dicts.map(item => ({ label: `${item.title}（${item.count}）${item.custom ? ' · 自定义' : ''}`, value: item.name }))"
          size="small"
          style="width: 330px"
        />
        <NInput v-model:value="dictSearch" placeholder="搜索条目" size="small" clearable style="width: 220px" />
        <div class="flex-1" />
        <NButton size="small" type="primary" @click="openDictionaryEditor">编辑内容</NButton>
        <NUpload :show-file-list="false" accept=".txt,text/plain" :custom-request="onDictionaryUpload">
          <NButton size="small" :loading="dictionaryUploading">上传 TXT</NButton>
        </NUpload>
        <NButton size="small" @click="exportCurrentDictionary">导出</NButton>
      </div>
      <div class="xl-data-region">
        <NDataTable
          :columns="wordColumns"
          :data="wordRows"
          :loading="wordLoading"
          :bordered="false"
          size="small"
          flex-height
          class="h-full"
        />
      </div>
      <div class="xl-pagination">
        <NTag v-if="dicts.find(item => item.name === dictName)?.custom" size="small" type="warning" :bordered="false">
          自定义覆盖
        </NTag>
        <div class="flex-1" />
        <NPagination
          v-model:page="wordPage"
          v-model:page-size="wordPageSize"
          :item-count="wordTotal"
          :page-sizes="wordPageSizes"
          show-size-picker
        >
          <template #prefix>共 {{ wordTotal }} 条</template>
        </NPagination>
      </div>
    </template>

    <template v-else-if="activeTab === 'fingerprints'">
      <div class="xl-filter-bar">
        <NInput v-model:value="fpSearch" placeholder="搜索名称 / 规则" size="small" clearable style="width: 220px" />
        <NButton size="small" type="primary" @click="openFpCreate">
          <template #icon><SvgIcon icon="mdi:plus" /></template>
          新建指纹
        </NButton>
        <NButton size="small" @click="fpImportVisible = true">导入 JSON</NButton>
        <NButton size="small" @click="exportFp">导出</NButton>
        <NButton v-if="fpChecked.length" size="small" @click="deleteFp(fpChecked)">
          删除选中（{{ fpChecked.length }}）
        </NButton>
      </div>
      <div class="xl-data-region">
        <NDataTable
          v-model:checked-row-keys="fpChecked"
          :columns="fpColumns"
          :data="fpFiltered"
          :loading="fpLoading"
          :bordered="false"
          size="small"
          flex-height
          class="h-full"
          :row-key="(row: Api.Rules.Fingerprint) => row.id"
        >
          <template #empty><NEmpty description="暂无指纹" /></template>
        </NDataTable>
      </div>
    </template>

    <NDrawer v-model:show="sourceVisible" :width="820" placement="right">
      <NDrawerContent :title="sourceTitle" closable>
        <NSpin :show="sourceLoading">
          <div class="h-full flex-col gap-12px">
            <NFormItem label="模板路径" :show-feedback="false">
              <NInput v-model:value="sourcePath" :readonly="!sourceIsNew" placeholder="custom/example.yaml" />
            </NFormItem>
            <NInput
              v-model:value="sourceText"
              type="textarea"
              class="font-mono text-xs"
              :readonly="!sourceIsNew && !sourceManaged"
              :autosize="{ minRows: 24, maxRows: 38 }"
              placeholder="Nuclei YAML"
            />
            <div class="flex-y-center justify-end gap-8px">
              <NTag v-if="!sourceIsNew && !sourceManaged" size="small" :bordered="false">外部目录只读</NTag>
              <NTag v-if="!sourceEnabled" size="small" :bordered="false">已禁用</NTag>
              <NButton @click="sourceVisible = false">关闭</NButton>
              <NButton
                v-if="sourceIsNew || sourceManaged"
                type="primary"
                :loading="sourceSaving"
                :disabled="!sourcePath.trim() || !sourceText.trim()"
                @click="saveSource"
              >
                保存
              </NButton>
            </div>
          </div>
        </NSpin>
      </NDrawerContent>
    </NDrawer>

    <NModal v-model:show="dryRunVisible" preset="card" title="单模板 DryRun" style="width: 520px" :bordered="false">
      <NForm label-placement="top" size="small">
        <NFormItem label="模板">
          <NInput :value="dryRunTemplate?.id" readonly />
        </NFormItem>
        <NFormItem label="项目">
          <NSelect
            v-model:value="dryRunForm.project_id"
            :options="projectOptions"
            placeholder="选择项目（目标须符合项目范围）"
            filterable
          />
        </NFormItem>
        <NFormItem label="单个目标">
          <NInput v-model:value="dryRunForm.target" placeholder="https://example.com" @keyup.enter="submitDryRun" />
        </NFormItem>
        <div class="flex justify-end gap-8px">
          <NButton @click="dryRunVisible = false">取消</NButton>
          <NButton
            type="primary"
            :loading="dryRunning"
            :disabled="!dryRunForm.project_id || !dryRunForm.target.trim()"
            @click="submitDryRun"
          >
            创建扫描
          </NButton>
        </div>
      </NForm>
    </NModal>

    <NDrawer v-model:show="dictionaryVisible" :width="760" placement="right">
      <NDrawerContent :title="`编辑字典 ${dictName}`" closable>
        <NSpin :show="dictionaryLoading">
          <div class="h-full flex-col gap-12px">
            <NTag v-if="dictionaryCustom" size="small" type="warning" :bordered="false" class="self-start">
              当前为自定义覆盖
            </NTag>
            <NInput
              v-model:value="dictionaryContent"
              type="textarea"
              class="font-mono text-xs"
              :autosize="{ minRows: 26, maxRows: 40 }"
              placeholder="每行一个条目"
            />
            <div class="flex justify-end gap-8px">
              <NButton @click="dictionaryVisible = false">取消</NButton>
              <NButton type="primary" :loading="dictionarySaving" @click="saveDictionaryContent">保存</NButton>
            </div>
          </div>
        </NSpin>
      </NDrawerContent>
    </NDrawer>

    <NModal
      v-model:show="fpModal"
      preset="card"
      :title="fpEditing ? '编辑指纹' : '新建指纹'"
      style="width: 480px"
      :bordered="false"
    >
      <NForm label-placement="top" size="small" class="flex flex-col gap-12px">
        <NFormItem label="指纹名称">
          <NInput v-model:value="fpForm.name" placeholder="例如：泛微 OA" />
        </NFormItem>
        <NFormItem label="匹配字段">
          <NSelect v-model:value="fpForm.field" :options="fpFieldOptions" />
        </NFormItem>
        <NFormItem label="匹配规则">
          <NInput v-model:value="fpForm.pattern" type="textarea" :rows="3" placeholder="文本或正则表达式" />
        </NFormItem>
        <NCheckbox v-model:checked="fpForm.regex">使用正则表达式</NCheckbox>
        <div class="flex justify-end gap-8px">
          <NButton @click="fpModal = false">取消</NButton>
          <NButton type="primary" :disabled="!fpForm.name.trim() || !fpForm.pattern.trim()" @click="saveFp">保存</NButton>
        </div>
      </NForm>
    </NModal>

    <NModal v-model:show="suppressionModal" preset="card" title="手动加入误报黑名单" style="width: 520px" :bordered="false">
      <NForm label-placement="top" size="small" :show-feedback="false">
        <NFormItem label="资产组">
          <NSelect
            v-model:value="suppressionForm.project_id"
            :options="[{ label: '全部资产组', value: '' }, ...projectOptions]"
            clearable
          />
        </NFormItem>
        <NFormItem label="Nuclei 模板 ID"><NInput v-model:value="suppressionForm.template_id" class="font-mono" /></NFormItem>
        <NFormItem label="目标匹配（留空表示全部目标）"><NInput v-model:value="suppressionForm.target" class="font-mono" /></NFormItem>
        <NFormItem label="Matcher（可选）"><NInput v-model:value="suppressionForm.matcher" class="font-mono" /></NFormItem>
        <NFormItem label="误报原因"><NInput v-model:value="suppressionForm.reason" type="textarea" :rows="3" /></NFormItem>
      </NForm>
      <template #footer>
        <div class="flex justify-end gap-8px">
          <NButton @click="suppressionModal = false">取消</NButton>
          <NButton type="primary" :disabled="!suppressionForm.template_id.trim()" :loading="suppressionSaving" @click="saveSuppression">保存</NButton>
        </div>
      </template>
    </NModal>

    <NModal v-model:show="fpImportVisible" preset="card" title="导入指纹 JSON" style="width: 560px" :bordered="false">
      <NInput
        v-model:value="fpImportText"
        type="textarea"
        :rows="10"
        placeholder='[{"name":"宝塔面板","field":"title","pattern":"宝塔","regex":false}]'
        class="font-mono"
      />
      <div class="mt-12px flex justify-end gap-8px">
        <NButton @click="fpImportVisible = false">取消</NButton>
        <NButton type="primary" @click="submitFpImport">导入</NButton>
      </div>
    </NModal>
    </NCard>
  </div>
</template>
