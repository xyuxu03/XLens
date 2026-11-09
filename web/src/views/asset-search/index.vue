<script setup lang="ts">
import AssetExplorer from '@/components/custom/asset/asset-explorer.vue';
</script>

<template>
  <div class="h-full">
    <AssetExplorer scope="global" show-project-filter sync-url />
  </div>
</template>
