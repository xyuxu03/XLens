<script setup lang="ts">
import { useRoute } from 'vue-router';
import Panel from '@/components/custom/settings/ai-settings.vue';

const route = useRoute();
</script>

<template>
  <div class="h-full overflow-y-auto">
    <div class="flex flex-col gap-12px pb-24px">
      <div class="flex items-center gap-8px px-2px pt-4px">
        <SvgIcon :icon="String(route.meta.icon || 'mdi:brain')" class="text-18px text-primary" />
        <span class="text-16px font-600">AI 配置</span>
        <span class="text-xs text-secondary">模型端点、密钥与助手运行参数</span>
      </div>
      <Panel />
    </div>
  </div>
</template>
