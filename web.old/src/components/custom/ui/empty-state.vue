<script setup lang="ts">
/**
 * 统一空状态。
 *
 * 不允许页面在无数据时只留一片白色——图标块 + 一句原因 + 一句下一步做什么，
 * 再按需给出快捷操作（新建 / 去配置 / 清空筛选）。
 */
withDefaults(
  defineProps<{
    title: string;
    description?: string;
    icon?: string;
    /** 紧凑模式：嵌在表格里时高度收一半 */
    compact?: boolean;
  }>(),
  { description: '', icon: 'mdi:inbox-outline', compact: false }
);
</script>

<template>
  <div class="xl-empty" :class="{ 'xl-empty--compact': compact }">
    <div v-if="icon" class="xl-empty__icon">
      <SvgIcon :icon="icon" />
    </div>
    <div class="xl-empty__title">{{ title }}</div>
    <div v-if="description" class="xl-empty__desc">{{ description }}</div>
    <div v-if="$slots.default" class="xl-empty__actions">
      <slot />
    </div>
  </div>
</template>

<style scoped>
.xl-empty--compact {
  min-height: 160px;
  padding: 20px 16px;
}

.xl-empty--compact .xl-empty__icon {
  width: 44px;
  height: 44px;
  font-size: 22px;
  border-radius: 12px;
}
</style>
