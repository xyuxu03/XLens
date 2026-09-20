<script setup lang="ts">
defineProps<{
  title: string;
  desc?: string;
}>();
</script>

<template>
  <div class="h-full-flex flex-col items-center justify-center gap-3 p-8">
    <NEmpty :description="desc || '敬请期待'">
      <template #icon>
        <SvgIcon icon="mdi:radar" class="text-5xl" />
      </template>
    </NEmpty>
    <p class="text-lg font-medium text-primary">{{ title }}</p>
  </div>
</template>

<style scoped></style>
