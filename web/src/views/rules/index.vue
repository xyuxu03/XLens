<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { NButton, NDropdown, NTag } from 'naive-ui';
import type { UploadCustomRequestOptions } from 'naive-ui';
import {
  fetchCreateFingerprint,
  fetchCreateNucleiTemplate,
  fetchDeleteFingerprints,
  fetchDeleteNucleiTemplate,
  fetchDictionaries,
  fetchDictionaryPreview,
  fetchDownloadNucleiTemplate,
  fetchDryRunNucleiTemplate,
  fetchExportNucleiTemplates,
  fetchFingerprints,
  fetchListProjects,
  fetchNucleiSyncStatus,
  fetchNucleiTemplateSource,
  fetchNucleiTemplates,
  fetchSetNucleiTemplateEnabled,
  fetchSyncNucleiTemplates,
  fetchUpdateFingerprint,
  fetchUpdateNucleiTemplate,
  uploadDictionary,
  uploadNucleiTemplates
} from '@/service/api';
import { usePagedQuery } from '@/composables/usePagedQuery';
import { DRAWER_WIDTH } from '@/constants/ui';
import { SEVERITY_STYLE } from '@/components/custom/asset/catalog';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';
import { useCapabilities } from '@/composables/useCapabilities';

const { canWrite } = useCapabilities();
const activeTab = ref('templates');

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
// 漏洞模板库（内置 + 自建）
// ---------------------------------------------------------------------------
const templateChecked = ref<string[]>([]);
const templateQuery = computed<Api.Rules.TemplateQuery>(() => ({
  // 内置语料 + 自建模板，禁用项也要可见/可恢复。
  include_disabled: '1'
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

watch(activeTab, () => {
  templateChecked.value = [];
});

async function refreshTemplates() {
  templateChecked.value = [];
  reload();
}

async function rebuildIndex() {
  const { error } = await fetchNucleiTemplates({ refresh: '1', limit: 1 });
  if (error) return;
  window.$message?.success('模板索引已刷新');
  await refreshTemplates();
}

const syncing = ref(false);
const syncState = ref<Api.Rules.SyncStatus | null>(null);
let syncPollTimer: ReturnType<typeof setTimeout> | undefined;
let syncPollInFlight = false;
let syncPageActive = false;

function scheduleSyncPoll() {
  if (syncPollTimer) clearTimeout(syncPollTimer);
  if (syncPageActive) syncPollTimer = setTimeout(() => void pollNucleiSync(), 2000);
}

async function pollNucleiSync(notify = true) {
  if (syncPollInFlight) return;
  syncPollInFlight = true;
  const { data, error } = await fetchNucleiSyncStatus();
  syncPollInFlight = false;
  if (!syncPageActive) return;
  if (error || !data) {
    syncing.value = false;
    return;
  }
  syncState.value = data;
  syncing.value = data.running;
  if (data.running) {
    scheduleSyncPoll();
    return;
  }
  if (!notify) return;
  if (data.status === 'completed') {
    window.$message?.success(`已从 ${data.source ?? '官方源'} 同步 ${data.extracted} 个模板`);
    await refreshTemplates();
  } else if (data.status === 'failed') {
    window.$message?.error(data.error || '模板同步失败，请更换源后重试');
  }
}

/** 同步源：空 = 后端按内置列表自动回退，国内镜像优先，适配无法访问 GitHub 的服务器 */
const SYNC_SOURCE_OPTIONS = [
  { label: '自动选择源（推荐）', value: '' },
  { label: 'ghfast.top 镜像', value: 'https://ghfast.top/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip' },
  { label: 'gh-proxy.com 镜像', value: 'https://gh-proxy.com/https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip' },
  { label: 'Gitee HAYPO 镜像', value: 'https://gitee.com/HAYPO/nuclei-templates/repository/archive/master.zip' },
  { label: 'GitHub 官方', value: 'https://github.com/projectdiscovery/nuclei-templates/archive/refs/heads/main.zip' },
  { label: '自定义源…', value: '__custom__' }
];
const syncSource = ref('');
const customSyncSource = ref('');

async function syncCommunity() {
  const isCustom = syncSource.value === '__custom__';
  const source = isCustom ? customSyncSource.value.trim() : syncSource.value;
  if (isCustom && !source) {
    window.$message?.warning('请输入自定义模板包地址');
    return;
  }
  syncing.value = true;
  const { data, error } = await fetchSyncNucleiTemplates(source || undefined);
  if (error || !data) {
    syncing.value = false;
    return;
  }
  syncState.value = data;
  window.$message?.info('后台同步已启动，可以切换界面；下载不会随页面请求中断');
  await pollNucleiSync();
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
  const base = (sourcePath.value.split(/[\\/]/).pop() || '模板').replace(/^xray-/, '');
  return `${canWrite.value && sourceManaged.value ? '编辑' : '查看'} ${base}`;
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

function deleteTemplate(row: Api.Rules.Template) {
  window.$dialog?.warning({
    title: '删除模板',
    content: `确认删除模板「${row.name || row.id}」？`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      const { error } = await fetchDeleteNucleiTemplate(row.path);
      if (error) return;
      window.$message?.success('模板已删除');
      if (sourceVisible.value && sourcePath.value === row.path) sourceVisible.value = false;
      await refreshTemplates();
    }
  });
}

async function downloadTemplate(row: Api.Rules.Template) {
  try {
    const blob = await fetchDownloadNucleiTemplate(row.path);
    const base = row.path.split(/[\\/]/).pop() || `${row.id}.yaml`;
    saveBlob(blob, base.replace(/^xray-/, ''));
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
  ...(canWrite.value ? [{ type: 'selection' as const, width: 36 }] : []),
  {
    title: '模板 ID',
    key: 'id',
    minWidth: 190, ellipsis: { tooltip: true },
    render: (row: Api.Rules.Template) =>
      h('a', { class: 'font-mono text-sm text-primary', onClick: () => openSource(row) }, row.id)
  },
  {
    title: '漏洞名称',
    key: 'name',
    minWidth: 230, ellipsis: { tooltip: true },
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
    title: '操作',
    key: 'actions',
    width: 190,
    fixed: 'right' as const,
    render: (row: Api.Rules.Template) => {
      const actions = [
        h(NButton, { size: 'tiny', quaternary: true, onClick: () => openSource(row) }, { default: () => (canWrite.value && row.managed ? '编辑' : '源码') })
      ];
      if (canWrite.value && row.enabled) {
        actions.push(h(NButton, { size: 'tiny', quaternary: true, onClick: () => openDryRun(row) }, { default: () => 'DryRun' }));
      }
      actions.push(
        h(
          NDropdown,
          {
            trigger: 'click',
            options: [
              { label: '下载', key: 'download' },
              ...(canWrite.value && row.managed
                ? [
                    { label: row.enabled ? '禁用' : '启用', key: 'toggle' },
                    { label: () => h('span', { class: 'text-error' }, '删除'), key: 'delete' }
                  ]
                : [])
            ],
            onSelect: (key: string) => {
              if (key === 'download') void downloadTemplate(row);
              else if (key === 'toggle') void toggleTemplate(row);
              else if (key === 'delete') deleteTemplate(row);
            }
          },
          { default: () => h(NButton, { size: 'tiny', quaternary: true }, { default: () => '更多' }) }
        )
      );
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
// 文本字典
// ---------------------------------------------------------------------------
const dicts = ref<Api.Rules.Dictionary[]>([]);
const dictName = ref<Api.Rules.Dictionary['name']>('subdomain-brute');
const {
  items: words,
  total: wordTotal,
  page: wordPage,
  pageSize: wordPageSize,
  pageSizes: wordPageSizes,
  loading: wordLoading,
  reload: reloadWords
} = usePagedQuery<string, { name: string }>({
  filters: computed(() => ({ name: dictName.value })),
  pageSize: 100,
  fetcher: async query => {
    const { data, error } = await fetchDictionaryPreview(query);
    return { data, error };
  }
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

const dictionaryUploading = ref(false);
async function onDictionaryUpload({ file, onFinish, onError }: UploadCustomRequestOptions) {
  if (!file.file) {
    onError();
    return;
  }
  dictionaryUploading.value = true;
  try {
    const result = await uploadDictionary(dictName.value, file.file);
    window.$message?.success(`字典已上传，${result.count} 行`);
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
// 指纹库（内置语料 + 操作员自建；内置项只读）
// ---------------------------------------------------------------------------
const fpRules = ref<Api.Rules.Fingerprint[]>([]);
const fpLoading = ref(false);
const fpChecked = ref<string[]>([]);
const fpSearch = ref('');
const fpPage = ref(1);
const fpPageSize = ref(50);
const fpPageSizes = [50, 100, 200, 500];
const fpTotal = ref(0);
let fpSearchTimer: ReturnType<typeof setTimeout> | undefined;

async function loadFingerprints() {
  fpLoading.value = true;
  // Capture the query key so a slow response does not overwrite a newer
  // search/page result (A/B race).
  const requestedKey = `${fpSearch.value.trim()}|${fpPage.value}|${fpPageSize.value}`;
  const { data, error } = await fetchFingerprints({
    q: fpSearch.value.trim() || undefined,
    limit: fpPageSize.value,
    offset: (fpPage.value - 1) * fpPageSize.value
  });
  const currentKey = `${fpSearch.value.trim()}|${fpPage.value}|${fpPageSize.value}`;
  if (requestedKey !== currentKey) return; // stale response
  if (!error && data) {
    fpRules.value = data.items ?? [];
    fpTotal.value = data.total ?? 0;
  }
  fpLoading.value = false;
}

watch(fpSearch, () => {
  fpPage.value = 1;
  clearTimeout(fpSearchTimer);
  fpSearchTimer = setTimeout(loadFingerprints, 250);
});
watch([fpPage, fpPageSize], loadFingerprints);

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
  // Built-in rows have no database id and cannot be deleted.
  const customIds = ids.filter(Boolean);
  if (!customIds.length) return;
  const { error } = await fetchDeleteFingerprints(customIds);
  if (error) return;
  window.$message?.success(`已删除 ${customIds.length} 条`);
  fpChecked.value = [];
  await loadFingerprints();
}

const fpColumns = computed(() => [
  ...(canWrite.value ? [{ type: 'selection' as const, width: 36 }] : []),
  {
    title: '指纹名称',
    key: 'name',
    minWidth: 160,
    ellipsis: { tooltip: true },
    render: (row: Api.Rules.Fingerprint) => canWrite.value
      ? h('a', { class: 'text-primary', onClick: () => openFpEdit(row) }, row.name)
      : h('span', row.name)
  },
  { title: '匹配字段', key: 'field', width: 110 },
  {
    title: '规则',
    key: 'pattern',
    minWidth: 240,
    ellipsis: { tooltip: true },
    render: (row: Api.Rules.Fingerprint) => h('span', { class: 'font-mono text-xs' }, row.pattern)
  },
  {
    title: '类型',
    key: 'regex',
    width: 80,
    render: (row: Api.Rules.Fingerprint) => (row.regex ? '正则' : '文本')
  },
  ...(canWrite.value
    ? [{
        title: '操作',
        key: 'actions',
        width: 120,
        render: (row: Api.Rules.Fingerprint) =>
          h('div', { class: 'xl-row-actions' }, [
            h(NButton, { size: 'tiny', quaternary: true, onClick: () => openFpEdit(row) }, { default: () => '编辑' }),
            h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => deleteFp([row.id]) }, { default: () => '删除' })
          ])
      }]
    : [])
]);

onMounted(async () => {
  syncPageActive = true;
  await Promise.all([loadFingerprints(), loadDictionaries()]);
  await pollNucleiSync(false);
});

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:file-code-outline', label: '漏洞模板', value: total.value.toLocaleString(), tone: 'primary' },
  { icon: 'mdi:fingerprint', label: '指纹规则', value: fpTotal.value.toLocaleString(), tone: 'info' },
  { icon: 'mdi:book-open-variant', label: '字典条目', value: wordTotal.value.toLocaleString(), tone: 'success' },
  {
    icon: 'mdi:cloud-sync-outline',
    label: '模板同步',
    value: syncing.value ? '同步中' : syncState.value?.status === 'failed' ? '异常' : '就绪',
    tone: syncing.value ? 'warning' : syncState.value?.status === 'failed' ? 'error' : 'default'
  }
]);

onUnmounted(() => {
  syncPageActive = false;
  if (syncPollTimer) clearTimeout(syncPollTimer);
  // Only stop polling in this view. The backend job has its own context and
  // continues across route changes, refreshes and proxy disconnects.
});
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
      <PageHero
        title="规则与模板库"
        description="Nuclei 漏洞模板、Web 指纹与爆破字典的统一管理"
        icon="mdi:file-code-outline"
        :stats="heroStats"
      />

      <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
        <NTab name="templates">
          <span class="xl-tab-label">漏洞模板<span class="xl-tab-count">{{ total }}</span></span>
        </NTab>
        <NTab name="fingerprints">
          <span class="xl-tab-label">指纹库<span class="xl-tab-count">{{ fpTotal }}</span></span>
        </NTab>
        <NTab name="dicts">
          <span class="xl-tab-label">字典<span class="xl-tab-count">{{ dicts.length }}</span></span>
        </NTab>
      </NTabs>

      <div class="xl-filter-bar xl-filter-bar--card">
        <template v-if="activeTab === 'dicts'">
          <NSelect
            v-model:value="dictName"
            :options="dicts.map(item => ({ label: `${item.title}${item.custom ? ' · 自定义' : ''}`, value: item.name }))"
            size="small"
            class="xl-control-input"
          />
        </template>
        <template v-else-if="activeTab === 'fingerprints'">
          <NInput
            v-model:value="fpSearch"
            placeholder="搜索指纹名称 / 匹配规则"
            size="small"
            clearable
            class="xl-control-search"
          >
            <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
          </NInput>
        </template>
        <span v-else class="text-xs" style="color: var(--xl-text-secondary)">
          内置模板 + 自建模板，禁用项同样可见并可恢复
        </span>
        <div class="flex-1" />
        <template v-if="activeTab === 'templates'">
          <NPopover v-if="canWrite" trigger="click" placement="bottom-end" :show-arrow="false">
            <template #trigger>
              <NButton size="small" :loading="syncing">
                <template #icon><SvgIcon icon="mdi:cloud-sync-outline" /></template>
                {{ syncing ? '后台同步中' : '同步模板' }}
              </NButton>
            </template>
            <div class="w-360px flex-col gap-12px">
              <div>
                <div class="text-sm font-600">同步 Nuclei 模板</div>
                <div class="mt-4px text-xs text-secondary">同步在后台运行，切换页面不会中断任务。</div>
              </div>
              <NSelect v-model:value="syncSource" size="small" :options="SYNC_SOURCE_OPTIONS" />
              <NInput
                v-if="syncSource === '__custom__'"
                v-model:value="customSyncSource"
                size="small"
                placeholder="https://…/nuclei-templates.zip"
              />
              <NButton
                size="small"
                type="primary"
                :loading="syncing"
                :disabled="syncSource === '__custom__' && !customSyncSource.trim()"
                @click="syncCommunity"
              >
                <template #icon><SvgIcon icon="mdi:cloud-sync-outline" /></template>
                开始同步
              </NButton>
            </div>
          </NPopover>
          <NUpload v-if="canWrite" :show-file-list="false" accept=".zip,.yaml,.yml" :custom-request="onUpload">
            <NButton size="small" :loading="uploading">
              <template #icon><SvgIcon icon="mdi:upload-outline" /></template>
              上传模板
            </NButton>
          </NUpload>
          <NButton circle size="small" :loading="loading" title="刷新模板索引" aria-label="刷新模板索引" @click="rebuildIndex">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
          </NButton>
          <NButton v-if="canWrite" size="small" type="primary" @click="openTemplateCreate">
            <template #icon><SvgIcon icon="mdi:plus" /></template>
            新建模板
          </NButton>
        </template>
        <template v-else-if="activeTab === 'dicts'">
          <NUpload v-if="canWrite" :show-file-list="false" accept=".txt,text/plain" :custom-request="onDictionaryUpload">
            <NButton size="small" :loading="dictionaryUploading">
              <template #icon><SvgIcon icon="mdi:upload-outline" /></template>
              上传 TXT
            </NButton>
          </NUpload>
          <NButton circle size="small" :loading="wordLoading" title="刷新字典" aria-label="刷新字典" @click="reloadWords">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
          </NButton>
        </template>
        <template v-else>
          <NButton circle size="small" :loading="fpLoading" title="刷新指纹" aria-label="刷新指纹" @click="loadFingerprints">
            <template #icon><SvgIcon icon="mdi:refresh" /></template>
          </NButton>
          <NButton v-if="canWrite" size="small" type="primary" @click="openFpCreate">
            <template #icon><SvgIcon icon="mdi:plus" /></template>
            新建指纹
          </NButton>
        </template>
      </div>

      <NAlert v-if="activeTab === 'templates' && syncState?.running" type="info" :bordered="false" class="shrink-0">
        模板正在后台同步，可以切换界面或刷新页面；重新进入后会继续显示状态。
      </NAlert>
      <NAlert v-else-if="activeTab === 'templates' && syncState?.status === 'failed'" type="error" :bordered="false" class="shrink-0">
        {{ syncState.error }}。可在“同步模板”中更换同步源后重试。
      </NAlert>

      <template v-if="activeTab === 'templates'">
        <div v-if="canWrite && templateChecked.length" class="xl-selection-bar">
          <span class="text-xs text-secondary">已选 {{ templateChecked.length }} 个模板</span>
          <NButton size="small" @click="exportSelectedTemplates">
            <template #icon><SvgIcon icon="mdi:download-outline" /></template>
            导出选中
          </NButton>
          <NButton size="small" quaternary @click="templateChecked = []">取消选择</NButton>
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
              <EmptyState compact icon="mdi:file-search-outline" title="没有匹配的模板" description="调整搜索条件，或同步/上传新的 Nuclei 模板。" />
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

      <template v-else-if="activeTab === 'dicts'">
        <div class="xl-data-region">
          <NDataTable
            :columns="wordColumns"
            :data="wordRows"
            :loading="wordLoading"
            :bordered="false"
            size="small"
            flex-height
            class="h-full"
          >
            <template #empty><EmptyState compact icon="mdi:book-open-page-variant-outline" title="暂无字典条目" description="上传 TXT 字典或切换其他字典查看。" /></template>
          </NDataTable>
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
        <div v-if="canWrite && fpChecked.length" class="xl-selection-bar">
          <span class="text-xs text-secondary">已选 {{ fpChecked.length }} 条自定义指纹</span>
          <NButton size="small" type="error" @click="deleteFp(fpChecked)">
            <template #icon><SvgIcon icon="mdi:delete-outline" /></template>
            删除选中
          </NButton>
          <NButton size="small" quaternary @click="fpChecked = []">取消选择</NButton>
        </div>
        <div class="xl-data-region">
          <NDataTable
            v-model:checked-row-keys="fpChecked"
            :columns="fpColumns"
            :data="fpRules"
            :loading="fpLoading"
            :bordered="false"
            size="small"
            flex-height
            class="h-full"
            :row-key="(row: Api.Rules.Fingerprint) => row.id"
          >
            <template #empty><EmptyState compact icon="mdi:fingerprint-off" title="没有匹配的指纹" description="尝试更换关键词，或新建一条自定义指纹。" /></template>
          </NDataTable>
        </div>
        <div class="xl-pagination">
          <div class="flex-1" />
          <NPagination
            v-model:page="fpPage"
            v-model:page-size="fpPageSize"
            :item-count="fpTotal"
            :page-sizes="fpPageSizes"
            show-size-picker
          >
            <template #prefix>共 {{ fpTotal }} 条</template>
          </NPagination>
        </div>
      </template>

      <NDrawer v-model:show="sourceVisible" :width="DRAWER_WIDTH.wide" placement="right">
        <NDrawerContent :title="sourceTitle" closable>
          <NSpin :show="sourceLoading">
            <div class="h-full flex-col gap-12px">
              <NFormItem label="模板路径" :show-feedback="false">
                <NInput v-model:value="sourcePath" :readonly="!canWrite || !sourceIsNew" placeholder="custom/example.yaml" />
              </NFormItem>
              <NInput
                v-model:value="sourceText"
                type="textarea"
                class="font-mono text-xs"
                :readonly="!canWrite || (!sourceIsNew && !sourceManaged)"
                :autosize="{ minRows: 24, maxRows: 38 }"
                placeholder="Nuclei YAML"
              />
              <div class="flex-y-center justify-end gap-8px">
                <NTag v-if="!sourceIsNew && !sourceManaged" size="small" :bordered="false">外部目录只读</NTag>
                <NTag v-if="!sourceEnabled" size="small" :bordered="false">已禁用</NTag>
                <NButton @click="sourceVisible = false">关闭</NButton>
                <NButton
                  v-if="canWrite && (sourceIsNew || sourceManaged)"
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

      <NModal v-if="canWrite" v-model:show="dryRunVisible" preset="card" title="单模板 DryRun" style="width: 640px; max-width: calc(100vw - 40px)" :bordered="false">
        <NForm label-placement="top">
          <NFormItem label="模板">
            <NInput :value="dryRunTemplate?.id" readonly />
          </NFormItem>
          <NFormItem label="项目">
            <NSelect
              v-model:value="dryRunForm.project_id"
              :options="projectOptions"
              placeholder="选择项目"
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

      <NModal
        v-if="canWrite"
        v-model:show="fpModal"
        preset="card"
        :title="fpEditing ? '编辑指纹' : '新建指纹'"
        style="width: 600px; max-width: calc(100vw - 40px)"
        :bordered="false"
      >
        <NForm label-placement="top" class="flex flex-col gap-12px">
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
    </NCard>
  </div>
</template>
