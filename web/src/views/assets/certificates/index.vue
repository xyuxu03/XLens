<script setup lang="ts">
import AssetTypeList from '@/components/custom/asset-type-list/index.vue';
</script>

<template>
  <div class="h-full p-4">
    <AssetTypeList :types="['certificate']" />
  </div>
</template>

<style scoped></style>
