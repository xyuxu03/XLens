<script setup lang="ts">
import { useRoute } from 'vue-router';
import Panel from '@/components/custom/settings/runtime-settings.vue';

const route = useRoute();
</script>

<template>
  <div class="h-full overflow-y-auto">
    <div class="flex flex-col gap-12px pb-24px">
      <div class="flex items-center gap-8px px-2px pt-4px">
        <SvgIcon :icon="String(route.meta.icon || 'mdi:speedometer')" class="text-18px text-primary" />
        <span class="text-16px font-600">扫描与安全</span>
        <span class="text-xs text-secondary">引擎并发、限速与禁扫名单；仅影响新任务</span>
      </div>
      <Panel />
    </div>
  </div>
</template>
