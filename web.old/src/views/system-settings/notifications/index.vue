<script setup lang="ts">
import Panel from '@/components/custom/settings/notifications.vue';
</script>

<template>
  <div class="h-full">
    <NCard size="small" :bordered="false" class="xl-workbench" content-class="h-full flex flex-col">
      <div class="min-h-0 flex-1 overflow-y-auto">
        <Panel />
      </div>
    </NCard>
  </div>
</template>
