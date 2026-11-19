<script setup lang="ts">
import { computed } from 'vue';

/**
 * 全站统一的简洁页头：标题与操作保持轻量，统计项是独立的白色卡片。
 * 不使用渐变、装饰性大图标或嵌套卡片，避免页头抢占业务内容的视觉层级。
 */
export interface HeroStat {
  icon: string;
  label: string;
  value: string | number;
  delta?: string;
  trend?: 'up' | 'down';
  tone?: 'primary' | 'success' | 'warning' | 'error' | 'info' | 'default';
  points?: number[];
  clickable?: boolean;
  active?: boolean;
}

const props = withDefaults(
  defineProps<{
    title: string;
    description?: string;
    icon?: string;
    stats?: HeroStat[];
  }>(),
  {
    description: '',
    icon: '',
    stats: () => []
  }
);

const emit = defineEmits<{ (e: 'statClick', stat: HeroStat): void }>();

const toneVar = (tone: HeroStat['tone']) =>
  tone === 'default' || !tone ? 'var(--xl-text-tertiary)' : `rgb(var(--${tone}-color))`;

function sparkPath(points: number[]): string {
  if (points.length < 2) return '';
  const max = Math.max(...points);
  const min = Math.min(...points);
  const span = max - min || 1;
  return points
    .map((point, index) => {
      const x = (index / (points.length - 1)) * 100;
      const y = 28 - ((point - min) / span) * 24;
      return `${index === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
}

const statItems = computed(() => props.stats);
</script>

<template>
  <section class="page-hero">
    <div class="page-hero__head">
      <div class="page-hero__main">
        <SvgIcon v-if="icon" :icon="icon" class="page-hero__icon" />
        <div class="min-w-0">
          <h1 class="page-hero__title">{{ title }}</h1>
          <p v-if="description" class="page-hero__desc">{{ description }}</p>
          <slot />
        </div>
      </div>

      <div v-if="$slots.actions" class="page-hero__actions">
        <slot name="actions" />
      </div>
    </div>

    <div v-if="statItems.length" class="page-hero__stats">
      <NCard
        v-for="stat in statItems"
        :key="stat.label"
        size="small"
        class="hero-stat card-wrapper"
        :class="{ 'is-clickable': stat.clickable, 'is-active': stat.active }"
        content-class="hero-stat__content"
        :hoverable="stat.clickable"
        :role="stat.clickable ? 'button' : 'group'"
        :aria-label="`${stat.label}: ${stat.value}`"
        :aria-pressed="stat.clickable ? stat.active : undefined"
        :tabindex="stat.clickable ? 0 : undefined"
        @click="stat.clickable && emit('statClick', stat)"
        @keydown.enter.prevent="stat.clickable && emit('statClick', stat)"
        @keydown.space.prevent="stat.clickable && emit('statClick', stat)"
      >
        <span
          class="hero-stat__icon"
          :style="{
            color: toneVar(stat.tone),
            background: `color-mix(in srgb, ${toneVar(stat.tone)} 10%, transparent)`
          }"
        >
          <SvgIcon :icon="stat.icon" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="hero-stat__label">{{ stat.label }}</span>
          <span class="hero-stat__value-row">
            <span class="hero-stat__value">{{ stat.value }}</span>
            <span v-if="stat.delta" class="hero-stat__delta" :class="{ 'is-down': stat.trend === 'down' }">
              <SvgIcon :icon="stat.trend === 'down' ? 'mdi:arrow-down' : 'mdi:arrow-up'" />
              {{ stat.delta }}
            </span>
          </span>
        </span>
        <svg
          v-if="stat.points && stat.points.length > 1"
          class="hero-stat__spark"
          viewBox="0 0 100 30"
          preserveAspectRatio="none"
        >
          <path
            :d="sparkPath(stat.points)"
            fill="none"
            :stroke="toneVar(stat.tone)"
            stroke-width="2"
            stroke-linecap="round"
          />
        </svg>
      </NCard>
    </div>
  </section>
</template>

<style scoped>
.page-hero {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  gap: 16px;
}

.page-hero__head {
  display: flex;
  min-width: 0;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  min-height: 36px;
}

.page-hero__main {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
  gap: 10px;
}

.page-hero__icon {
  flex-shrink: 0;
  color: rgb(var(--primary-color));
  font-size: 22px;
}

.page-hero__title {
  margin: 0;
  color: var(--xl-text);
  font-size: 18px;
  font-weight: 600;
  letter-spacing: -0.01em;
  line-height: 1.4;
}

.page-hero__desc {
  margin: 2px 0 0;
  color: var(--xl-text-secondary);
  font-size: 12px;
  line-height: 1.5;
}

.page-hero__actions {
  display: flex;
  flex-shrink: 0;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.page-hero__stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 16px;
}

.hero-stat {
  min-width: 0;
}

.hero-stat.is-clickable {
  cursor: pointer;
}

:deep(.hero-stat__content) {
  display: flex;
  align-items: center;
  gap: 12px;
}

.hero-stat.is-active {
  background: var(--xl-primary-soft);
  border-color: rgb(var(--primary-color) / 0.42);
}

.hero-stat:focus-visible {
  outline: 2px solid rgb(var(--primary-color) / 0.45);
  outline-offset: 2px;
}

.hero-stat__icon {
  display: flex;
  width: 36px;
  height: 36px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  border-radius: var(--xl-radius-md);
}

.hero-stat__label {
  display: block;
  overflow: hidden;
  color: var(--xl-text-secondary);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hero-stat__value-row {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin-top: 2px;
}

.hero-stat__value {
  color: var(--xl-text);
  font-size: 20px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
}

.hero-stat__delta {
  display: inline-flex;
  align-items: center;
  gap: 1px;
  color: rgb(var(--success-color));
  font-size: 11px;
  font-weight: 600;
}

.hero-stat__delta.is-down {
  color: rgb(var(--error-color));
}

.hero-stat__spark {
  width: 42px;
  height: 22px;
  flex-shrink: 0;
  opacity: 0.7;
}

@media (max-width: 900px) {
  .page-hero__head {
    flex-direction: column;
    align-items: flex-start;
  }

  .page-hero__actions {
    width: 100%;
    justify-content: flex-start;
  }

  .page-hero__stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .hero-stat {
    transition: none;
  }
}
</style>
