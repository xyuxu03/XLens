<script setup lang="ts">
import { computed } from 'vue';

const props = withDefaults(
  defineProps<{
    label: string;
    value: string | number;
    icon: string;
    hint?: string;
    color?: string;
  }>(),
  {
    hint: '',
    color: '#4f46e5'
  }
);

const iconStyle = computed(() => ({
  color: props.color,
  background: `${props.color}12`,
  borderColor: `${props.color}20`
}));
</script>

<template>
  <div class="metric-card" role="group" :aria-label="`${label}: ${value}`">
    <div class="metric-card__top">
      <span class="metric-card__label">{{ label }}</span>
      <span class="metric-card__icon" :style="iconStyle">
        <SvgIcon :icon="icon" />
      </span>
    </div>
    <div class="metric-card__value">{{ value }}</div>
    <div v-if="hint" class="metric-card__hint">{{ hint }}</div>
  </div>
</template>

<style scoped>
.metric-card {
  position: relative;
  min-width: 0;
  height: 100%;
  padding: 18px 20px;
  overflow: hidden;
  border: 1px solid rgb(var(--base-text-color) / 0.06);
  border-radius: 12px;
  background: rgb(var(--container-color));
  box-shadow: 0 1px 2px rgb(15 23 42 / 0.025);
}

.metric-card__top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.metric-card__label {
  padding-top: 3px;
  color: rgb(var(--base-text-color) / 0.58);
  font-size: 13px;
  font-weight: 500;
}

.metric-card__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  flex: 0 0 auto;
  border: 1px solid;
  border-radius: 9px;
  font-size: 18px;
}

.metric-card__value {
  margin-top: -7px;
  color: rgb(var(--base-text-color));
  font-size: 30px;
  font-weight: 680;
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.035em;
  line-height: 1.35;
}

.metric-card__hint {
  margin-top: 5px;
  overflow: hidden;
  color: rgb(var(--base-text-color) / 0.44);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
