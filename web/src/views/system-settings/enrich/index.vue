<script setup lang="ts">
import { useRoute } from 'vue-router';
import Panel from '@/components/custom/settings/enrich-settings.vue';

const route = useRoute();
</script>

<template>
  <div class="h-full overflow-y-auto">
    <div class="flex flex-col gap-12px pb-24px">
      <div class="flex items-center gap-8px px-2px pt-4px">
        <SvgIcon :icon="String(route.meta.icon || 'mdi:database-search-outline')" class="text-18px text-primary" />
        <span class="text-16px font-600">情报源</span>
        <span class="text-xs text-secondary">GitHub 代码泄露搜索与 NVD CVE 查询的凭据配置</span>
      </div>
      <Panel />
    </div>
  </div>
</template>
