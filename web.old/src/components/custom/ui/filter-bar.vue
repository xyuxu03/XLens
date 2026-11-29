<script setup lang="ts">
/**
 * 统一查询 / 筛选栏。
 *
 * 左侧放筛选控件（自动换行），右侧固定放操作按钮。
 * 控件宽度请使用 `.xl-control-search` / `.xl-control-input` / `.xl-control-select`，
 * 不要在页面里写 `w-240px`——naive-ui 的输入框选择器优先级更高，会撑满整行。
 */
withDefaults(
  defineProps<{
    /** 是否显示为白色卡片（页面主体筛选区默认开启） */
    card?: boolean;
  }>(),
  { card: true }
);
</script>

<template>
  <div class="xl-filter-bar" :class="{ 'xl-filter-bar--card': card }">
    <slot />
    <div v-if="$slots.actions" class="xl-page-actions">
      <slot name="actions" />
    </div>
  </div>
</template>
