<script setup lang="ts">
/**
 * 统一状态展示：圆点 + 文字。
 *
 * 安全平台里状态出现频率极高，实心色块会抢走表格的信息密度；
 * 这里用「7px 圆点 + 12px 文字 + 同色柔光」表达状态，颜色只做辅助。
 */
withDefaults(
  defineProps<{
    label: string;
    tone?: 'default' | 'primary' | 'success' | 'warning' | 'error' | 'info';
    /** 关闭圆点，只保留文字（用于表格内的密集场景） */
    dot?: boolean;
  }>(),
  { tone: 'default', dot: true }
);
</script>

<template>
  <span class="xl-status" :class="`xl-status--${tone}`">
    <span v-if="dot" class="xl-status__dot" />
    {{ label }}
  </span>
</template>
