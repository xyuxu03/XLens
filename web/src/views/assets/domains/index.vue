<script setup lang="ts">
import AssetTypeList from '@/components/custom/asset-type-list/index.vue';
</script>

<template>
  <div class="h-full">
    <AssetTypeList :types="['domain']" />
  </div>
</template>

<style scoped></style>
