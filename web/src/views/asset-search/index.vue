<script setup lang="ts">
import { computed, ref } from 'vue';
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
import PageHero, { type HeroStat } from '@/components/custom/layout/page-hero.vue';

/**
 * 资产搜索：全平台资产的统一入口。
 * 顶部 PageHero 给出四类核心资产的实时数量，点击即可切到对应维度；
 * 具体检索 / 筛选 / 导出由 AssetExplorer 负责。
 */
const explorerRef = ref<InstanceType<typeof AssetExplorer> | null>(null);

const counts = computed<Record<string, number>>(() => explorerRef.value?.counts ?? {});

const countOf = (types: string[]) => types.reduce((sum, type) => sum + (counts.value[type] ?? 0), 0);

const total = computed(() => Object.values(counts.value).reduce((sum, value) => sum + value, 0));

const heroStats = computed<HeroStat[]>(() => [
  { icon: 'mdi:database-outline', label: '资产总量', value: total.value.toLocaleString(), tone: 'primary', clickable: true },
  { icon: 'mdi:web', label: '站点', value: countOf(['webapp']).toLocaleString(), tone: 'info', clickable: true },
  { icon: 'mdi:sitemap-outline', label: '域名', value: countOf(['subdomain', 'domain']).toLocaleString(), tone: 'success', clickable: true },
  { icon: 'mdi:shield-alert-outline', label: '漏洞', value: countOf(['vulnerability']).toLocaleString(), tone: 'error', clickable: true }
]);

const statDimension: Record<string, string> = {
  站点: 'site',
  域名: 'subdomain',
  漏洞: 'vulnerability'
};

function onStatClick(stat: HeroStat) {
  const key = statDimension[stat.label];
  if (key) void explorerRef.value?.switchDimension(key);
}
</script>

<template>
  <div class="xl-page">
    <PageHero
      title="资产搜索"
      description="按站点、域名、IP、端口、服务与漏洞等维度检索全平台资产"
      icon="mdi:magnify-scan"
      :stats="heroStats"
      @stat-click="onStatClick"
    />
    <AssetExplorer ref="explorerRef" scope="global" show-project-filter sync-url hide-title class="min-h-0 flex-1" />
  </div>
</template>
