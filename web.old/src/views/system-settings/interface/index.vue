<script setup lang="ts">
import { useRoute } from 'vue-router';
import Panel from '@/components/custom/settings/interface-settings.vue';

const route = useRoute();
</script>

<template>
  <div class="h-full overflow-y-auto">
    <div class="flex flex-col gap-12px pb-24px">
      <div class="flex items-center gap-8px px-2px pt-4px">
        <SvgIcon :icon="String(route.meta.icon || 'mdi:view-dashboard-outline')" class="text-18px text-primary" />
        <span class="text-16px font-600">菜单与界面</span>
        <span class="text-xs text-secondary">侧边栏菜单、页面布局与自定义背景</span>
      </div>
      <Panel />
    </div>
  </div>
</template>
