<script setup lang="ts">
import { h, onMounted, ref } from 'vue';
import { NButton, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { fetchCVESearch, fetchGitHubSearch, fetchGitHubStatus } from '@/service/api';
import { formatFromNow } from '@/utils/format';

const activeTab = ref<'github' | 'cve'>('github');

function requestErrorMessage(error: unknown) {
  const e = error as { response?: { data?: { error?: string; hint?: string } }; msg?: string; message?: string } | null;
  return e?.response?.data?.error || e?.msg || e?.message || '请求失败';
}

// ---------------------------------------------------------------------------
// GitHub code leaks
// ---------------------------------------------------------------------------
const githubConfigured = ref(false);
const githubQuery = ref('');
const githubLoading = ref(false);
const githubResult = ref<Api.Intel.GitHubResult | null>(null);
const githubError = ref('');

async function loadGitHubStatus() {
  const { data, error } = await fetchGitHubStatus();
  if (!error && data) githubConfigured.value = data.configured;
}

async function searchGitHub() {
  const q = githubQuery.value.trim();
  if (!q) return;
  githubLoading.value = true;
  githubError.value = '';
  const { data, error } = await fetchGitHubSearch(q);
  githubLoading.value = false;
  if (error) {
    githubError.value = requestErrorMessage(error);
    githubResult.value = null;
    return;
  }
  githubResult.value = data ?? null;
}

const githubColumns: DataTableColumns<Api.Intel.GitHubItem> = [
  { title: '仓库', key: 'repo', minWidth: 200, render: row => h('a', { href: row.repo_url, target: '_blank', rel: 'noopener noreferrer', class: 'text-primary hover:underline' }, row.repo) },
  {
    title: '文件',
    key: 'path',
    minWidth: 260,
    render: row => h('a', { href: row.html_url, target: '_blank', rel: 'noopener noreferrer', class: 'font-mono text-xs break-all hover:underline' }, row.path)
  },
  { title: '名称', key: 'name', width: 160, render: row => h('span', { class: 'font-mono text-xs' }, row.name) },
  {
    title: '可见性',
    key: 'private',
    width: 90,
    render: row => h(NTag, { size: 'tiny', type: row.private ? 'warning' : 'default', bordered: false }, { default: () => (row.private ? '私有' : '公开') })
  }
];

// ---------------------------------------------------------------------------
// CVE
// ---------------------------------------------------------------------------
const cveQuery = ref('');
const cveLoading = ref(false);
const cveResult = ref<Api.Intel.CVEResult | null>(null);
const cveError = ref('');

async function searchCVE() {
  const q = cveQuery.value.trim();
  if (!q) return;
  cveLoading.value = true;
  cveError.value = '';
  const { data, error } = await fetchCVESearch(q);
  cveLoading.value = false;
  if (error) {
    cveError.value = requestErrorMessage(error);
    cveResult.value = null;
    return;
  }
  cveResult.value = data ?? null;
}

const severityType = (severity?: string) => {
  switch ((severity ?? '').toUpperCase()) {
    case 'CRITICAL':
      return 'error' as const;
    case 'HIGH':
      return 'warning' as const;
    case 'MEDIUM':
      return 'info' as const;
    case 'LOW':
      return 'success' as const;
    default:
      return 'default' as const;
  }
};

const cveColumns: DataTableColumns<Api.Intel.CVEItem> = [
  {
    title: 'CVE',
    key: 'id',
    width: 160,
    render: row => h('a', { href: row.url, target: '_blank', rel: 'noopener noreferrer', class: 'font-mono text-xs text-primary hover:underline' }, row.id)
  },
  { title: '严重度', key: 'severity', width: 100, render: row => h(NTag, { size: 'tiny', type: severityType(row.severity), bordered: false }, { default: () => row.severity || '—' }) },
  { title: '评分', key: 'score', width: 70, render: row => row.score || '—' },
  { title: '发布', key: 'published', width: 120, render: row => (row.published ? formatFromNow(row.published) : '—') },
  { title: '描述', key: 'description', minWidth: 420, render: row => h('span', { class: 'text-sm' }, row.description || '—') }
];

onMounted(loadGitHubStatus);
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="xl-workbench__content">
      <div class="xl-page-header">
        <span class="xl-page-title">
          <SvgIcon icon="mdi:shield-search-outline" class="text-20px" />
          情报监控
        </span>
      </div>

      <NTabs v-model:value="activeTab" type="card" size="small" class="xl-tabs">
        <NTab name="github">GitHub 代码泄露</NTab>
        <NTab name="cve">CVE 漏洞</NTab>
      </NTabs>

      <template v-if="activeTab === 'github'">
        <NAlert v-if="!githubConfigured" type="warning" :bordered="false" class="mb-12px">
          未配置 GitHub Token。在 xlens.yaml 设置 <span class="font-mono text-xs">enrich.github.token</span> 或环境变量
          <span class="font-mono text-xs">GITHUB_TOKEN</span> 后重启。
        </NAlert>
        <div class="xl-filter-panel">
          <NInput v-model:value="githubQuery" size="small" clearable placeholder="域名 / 公司 / 关键字" style="width: 360px" @keyup.enter="searchGitHub" />
          <NButton size="small" type="primary" :loading="githubLoading" @click="searchGitHub">搜索</NButton>
          <span v-if="githubResult" class="text-xs opacity-60">
            {{ githubResult.total }} 条结果 · 剩余额度 {{ githubResult.rate_limit_remaining }}
          </span>
        </div>
        <NAlert v-if="githubError" type="error" :bordered="false" class="mb-12px">{{ githubError }}</NAlert>
        <div class="xl-data-region">
          <NDataTable
            :columns="githubColumns"
            :data="githubResult?.items ?? []"
            :loading="githubLoading"
            :bordered="false"
            size="small"
            :single-line="false"
            flex-height
            class="h-full"
            :scroll-x="820"
          >
            <template #empty><NEmpty description="输入关键字搜索公开代码" /></template>
          </NDataTable>
        </div>
      </template>

      <template v-else>
        <div class="xl-filter-panel">
          <NInput v-model:value="cveQuery" size="small" clearable placeholder="CVE 编号 / 关键字 / 产品" style="width: 360px" @keyup.enter="searchCVE" />
          <NButton size="small" type="primary" :loading="cveLoading" @click="searchCVE">搜索</NButton>
          <span v-if="cveResult" class="text-xs opacity-60">{{ cveResult.total }} 条结果</span>
        </div>
        <NAlert v-if="cveError" type="error" :bordered="false" class="mb-12px">{{ cveError }}</NAlert>
        <div class="xl-data-region">
          <NDataTable
            :columns="cveColumns"
            :data="cveResult?.items ?? []"
            :loading="cveLoading"
            :bordered="false"
            size="small"
            :single-line="false"
            flex-height
            class="h-full"
            :scroll-x="1050"
          >
            <template #empty><NEmpty description="输入关键字搜索 NVD" /></template>
          </NDataTable>
        </div>
      </template>
    </NCard>
  </div>
</template>

<style scoped></style>
