<script setup lang="ts">
import { computed } from 'vue';

/**
 * 统计卡（KPI 卡）。纯白卡壳（与 xl-panel 同级：白底+边框+阴影），
 * 区别于嵌在卡片内部的 xl-stat-card（灰底 inset）。
 * clickable 才有 pointer/hover，纯展示卡不得有交互暗示。
 */
const props = withDefaults(
  defineProps<{
    label: string;
    value: string | number;
    icon: string;
    color?: string;
    clickable?: boolean;
    active?: boolean;
  }>(),
  {
    color: 'rgb(var(--primary-color))',
    clickable: false,
    active: false
  }
);

const emit = defineEmits<{ (e: 'click'): void }>();

const cardClass = computed(() => ({
  'is-clickable': props.clickable,
  'is-active': props.active
}));

function onClick() {
  if (props.clickable) emit('click');
}
</script>

<template>
  <div
    class="xl-panel stat-card"
    :class="cardClass"
    :role="clickable ? 'button' : 'group'"
    :aria-label="`${label}: ${value}`"
    @click="onClick"
  >
    <SvgIcon :icon="icon" class="stat-card__icon" :style="{ color }" />
    <div class="min-w-0 flex-col">
      <div class="stat-card__value">{{ value }}</div>
      <div class="stat-card__label">{{ label }}</div>
    </div>
  </div>
</template>

<style scoped>
.stat-card {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 16px;
  transition:
    border-color 0.2s ease,
    background-color 0.2s ease;
}

.stat-card.is-clickable {
  cursor: pointer;
}

/* xl-panel 的 border 是 !important，同权重覆盖它 */
.stat-card.is-clickable:hover {
  border-color: rgb(var(--primary-color) / 0.34) !important;
}

.stat-card.is-active {
  background: rgb(var(--primary-color) / 0.06);
  border-color: rgb(var(--primary-color) / 0.34) !important;
}

.stat-card__icon {
  flex-shrink: 0;
  font-size: 20px;
}

.stat-card__value {
  overflow: hidden;
  color: rgb(var(--base-text-color));
  font-size: 20px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.stat-card__label {
  overflow: hidden;
  color: var(--xl-text-secondary);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
