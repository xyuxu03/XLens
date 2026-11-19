<script setup lang="ts">
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
import PageHero from '@/components/custom/layout/page-hero.vue';
</script>

<template>
  <div class="xl-page">
    <PageHero
      title="资产搜索"
      description="按站点、域名、IP、端口、服务与漏洞等维度检索全平台资产"
      icon="mdi:magnify-scan"
    />
    <AssetExplorer scope="global" show-project-filter sync-url hide-title class="min-h-0 flex-1" />
  </div>
</template>
