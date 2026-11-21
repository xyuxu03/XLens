<script setup lang="ts">
import { computed, h, ref } from 'vue';
import { NAlert, NButton, NDataTable, NInput, NInputGroup, NSpin, NTag } from 'naive-ui';
import type { DataTableColumns } from 'naive-ui';
import { fetchICP } from '@/service/api';
import { formatDateTime } from '@/utils/format';
import { csvCell } from '@/utils/csv';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';
import EmptyState from '@/components/custom/ui/empty-state.vue';

const RECENT_KEY = 'xlens:icp-recent';

const keyword = ref('');
const loading = ref(false);
const result = ref<Api.Enrich.ICPResult | null>(null);
const errorMessage = ref('');
const recent = ref<string[]>(loadRecent());

function loadRecent(): string[] {
  try {
    const list: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) || '[]');
    return Array.isArray(list) ? list.filter((x): x is string => typeof x === 'string').slice(0, 8) : [];
  } catch {
    return [];
  }
}

function remember(query: string) {
  recent.value = [query, ...recent.value.filter(x => x !== query)].slice(0, 8);
  localStorage.setItem(RECENT_KEY, JSON.stringify(recent.value));
}

function clearRecent() {
  recent.value = [];
  localStorage.removeItem(RECENT_KEY);
}

function errorText(error: unknown) {
  // 后端对限流（429）已返回中文提示（含冷却说明），这里尽量透传
  const err = error as { msg?: string; message?: string } | null;
  return err?.msg || err?.message || '查询失败，请稍后重试';
}

async function search(query = keyword.value) {
  const q = query.trim();
  if (!q || loading.value) return;
  keyword.value = q;
  loading.value = true;
  result.value = null;
  errorMessage.value = '';
  const { data, error } = await fetchICP(q);
  loading.value = false;
  if (error || !data) {
    errorMessage.value = errorText(error);
    return;
  }
  result.value = data;
  remember(q);
}

const mono = (text?: string) => h('span', { class: 'xl-mono block truncate', title: text || '—' }, text || '—');

const columns: DataTableColumns<Api.Enrich.ICPRecord> = [
  {
    title: '域名 / 名称',
    key: 'domain',
    minWidth: 170,
    ellipsis: { tooltip: true },
    render: row => mono(row.domain || row.app_name || row.service_name)
  },
  {
    title: '网站 / 应用名称',
    key: 'service_name',
    minWidth: 150,
    ellipsis: { tooltip: true },
    render: row => row.service_name || row.app_name || '—'
  },
  {
    title: '备案主体',
    key: 'unit_name',
    minWidth: 210,
    ellipsis: { tooltip: true },
    render: row => h('span', { class: 'font-medium', title: row.unit_name || '—' }, row.unit_name || '—')
  },
  {
    title: '主体性质',
    key: 'nature_name',
    width: 100,
    render: row => h(NTag, { size: 'small', bordered: false, round: true }, { default: () => row.nature_name || '—' })
  },
  { title: '服务备案号', key: 'service_licence', width: 190, render: row => mono(row.service_licence) },
  { title: '主备案号', key: 'main_licence', width: 170, render: row => mono(row.main_licence) },
  { title: '审核时间', key: 'update_record_time', width: 130, render: row => row.update_record_time || '—' }
];

const records = computed(() => result.value?.records ?? []);
const unitCount = computed(() => new Set(records.value.map(r => r.unit_name).filter(Boolean)).size);
const siteCount = computed(() => records.value.filter(r => r.domain || r.service_name || r.app_name).length);
const examples = ['example.com', 'baidu.com', '腾讯科技'];

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:database-outline', label: '备案记录', value: (result.value?.total ?? 0).toLocaleString(), tone: 'primary' },
  { icon: 'mdi:domain', label: '网站 / APP', value: siteCount.value.toLocaleString(), tone: 'info' },
  { icon: 'mdi:account-group-outline', label: '备案主体', value: unitCount.value.toLocaleString(), tone: 'success' },
  {
    icon: 'mdi:shield-check-outline',
    label: '数据来源',
    value: result.value ? (result.value.cached ? '缓存' : '实时') : '待查询',
    tone: result.value?.cached ? 'warning' : 'default'
  }
]);

function useExample(value: string) {
  keyword.value = value;
  void search(value);
}

function clearAll() {
  keyword.value = '';
  result.value = null;
  errorMessage.value = '';
}

/** 导出当前结果（纯前端生成，不额外占用后端限流额度） */
function exportRecords() {
  if (!records.value.length) return;
  const header = ['domain', 'service_name', 'unit_name', 'nature_name', 'service_licence', 'main_licence', 'update_record_time'];
  const rows = records.value.map(record => [
    record.domain ?? '',
    record.service_name ?? record.app_name ?? '',
    record.unit_name ?? '',
    record.nature_name ?? '',
    record.service_licence ?? '',
    record.main_licence ?? '',
    record.update_record_time ?? ''
  ]);
  const csv = [header, ...rows].map(row => row.map(value => csvCell(value)).join(',')).join('\n');
  const url = URL.createObjectURL(new Blob([`﻿${csv}`], { type: 'text/csv;charset=utf-8' }));
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = `xlens-icp-${result.value?.query ?? 'result'}-${Date.now()}.csv`;
  anchor.click();
  URL.revokeObjectURL(url);
}
</script>

<template>
  <div class="xl-page">
    <PageHero
      title="ICP 备案查询"
      description="输入域名、网站名称或企业名称，直接获取工信部备案记录"
      icon="mdi:file-certificate-outline"
      :stats="heroStats"
    />

    <div class="xl-filter-bar xl-filter-bar--card">
      <NInputGroup class="icp-search">
        <NInput
          v-model:value="keyword"
          class="font-mono"
          placeholder="example.com / 网站名称 / 企业名称"
          clearable
          @keyup.enter="search()"
        >
          <template #prefix><SvgIcon icon="mdi:magnify" class="text-16px opacity-60" /></template>
        </NInput>
        <NButton type="primary" :loading="loading" :disabled="!keyword.trim()" @click="search()">查询</NButton>
        <NButton :disabled="!keyword && !result" @click="clearAll">清空</NButton>
      </NInputGroup>
      <div class="flex-1" />
      <NTag size="small" type="info" :bordered="false" round>实时查询</NTag>
    </div>

    <div v-if="recent.length" class="icp-recent">
      <span class="xl-page-desc">最近查询</span>
      <NTag
        v-for="item in recent"
        :key="item"
        size="small"
        :bordered="false"
        class="cursor-pointer"
        round
        @click="search(item)"
      >
        {{ item }}
      </NTag>
      <NButton text size="tiny" class="xl-page-desc" @click="clearRecent">清空</NButton>
    </div>

    <NAlert v-if="errorMessage" type="error" :bordered="false">{{ errorMessage }}</NAlert>

    <template v-if="result">
      <div class="icp-summary">
        <span class="icp-summary__query xl-mono">「{{ result.query }}」</span>
        <span class="xl-page-desc">
          共 <b class="icp-summary__count xl-num">{{ result.total }}</b> 条记录
        </span>
        <NTag v-if="result.cached" size="small" type="info" :bordered="false" round>缓存结果</NTag>
        <div class="flex-1" />
        <span class="xl-page-desc">更新于 {{ formatDateTime(result.fetched_at) }}</span>
        <NButton size="small" :disabled="!records.length" @click="exportRecords">
          <template #icon><SvgIcon icon="mdi:download-outline" /></template>
          导出 CSV
        </NButton>
      </div>

      <div class="xl-data-region icp-table">
        <NDataTable
          :columns="columns"
          :data="records"
          :bordered="false"
          size="small"
          :single-line="false"
          :scroll-x="1120"
          :max-height="560"
        >
          <template #empty>
            <EmptyState compact icon="mdi:file-certificate-outline" title="未查询到备案记录" description="请确认域名或企业名称拼写是否正确。" />
          </template>
        </NDataTable>
      </div>
    </template>

    <div v-else-if="loading" class="xl-panel icp-placeholder">
      <NSpin size="large" description="正在向工信部接口查询，首次查询可能需要几十秒…" />
    </div>

    <div v-else class="xl-panel icp-placeholder">
      <EmptyState
        icon="mdi:file-certificate-outline"
        title="输入域名、网站名称或企业名称开始查询"
        description="数据来自工信部 ICP/IP 地址/域名信息备案管理系统。"
      >
        <NButton v-for="item in examples" :key="item" size="small" secondary @click="useExample(item)">
          {{ item }}
        </NButton>
      </EmptyState>
    </div>
  </div>
</template>

<style scoped>
.icp-search {
  width: 520px;
  max-width: 100%;
  flex: 0 1 520px;
}

.icp-recent {
  display: flex;
  flex-shrink: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 0 2px;
}

/* 查询摘要：一行信息 + 右侧操作，不再单独占一层卡片 */
.icp-summary {
  display: flex;
  flex-shrink: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 0 2px;
}

.icp-summary__query {
  color: var(--xl-text);
  font-size: 13px;
  font-weight: 600;
}

.icp-summary__count {
  color: rgb(var(--primary-color));
  font-size: 14px;
  font-weight: 650;
}

/* 表格按内容高度撑开，数据多时在 560px 内滚动 */
.icp-table {
  flex: 0 1 auto;
}

.icp-placeholder {
  display: flex;
  min-height: 320px;
  flex: 1;
  align-items: center;
  justify-content: center;
  padding: 40px 24px;
}
</style>
