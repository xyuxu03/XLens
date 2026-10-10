<script setup lang="ts">
import AssetTypeList from '@/components/custom/asset-type-list/index.vue';
</script>

<template>
  <div class="h-full">
    <AssetTypeList :types="['vulnerability']" />
  </div>
</template>

<style scoped></style>
