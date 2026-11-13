<script setup lang="ts">
import { computed } from 'vue';

/**
 * 页面标题区（工作台风格）：
 * 第一行：图标 + 标题 + 说明，右侧放页面级操作；
 * 第二行：3~4 张轻量统计卡（真实接口数据，可点击切换筛选）。
 *
 * 标题单独占一行，避免统计卡把标题挤成省略号。
 */
export interface HeroStat {
  icon: string;
  label: string;
  value: string | number;
  /** 环比文案，例如 "12%" 或 "+24"；为空则不展示 */
  delta?: string;
  /** 上涨/下跌决定箭头与颜色；默认上涨 */
  trend?: 'up' | 'down';
  tone?: 'primary' | 'success' | 'warning' | 'error' | 'info' | 'default';
  /** 迷你折线数据点（0~100 相对值即可） */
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

const emit = defineEmits<{ (e: 'stat-click', stat: HeroStat): void }>();

const toneVar = (tone: HeroStat['tone']) =>
  tone === 'default' || !tone ? 'var(--xl-text-tertiary)' : `rgb(var(--${tone}-color))`;

/** 把数据点映射成 100×30 的折线坐标。 */
function sparkPath(points: number[]): string {
  if (points.length < 2) return '';
  const max = Math.max(...points);
  const min = Math.min(...points);
  const span = max - min || 1;
  return points
    .map((p, i) => {
      const x = (i / (points.length - 1)) * 100;
      const y = 28 - ((p - min) / span) * 24;
      return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
}

const statItems = computed(() => props.stats);
</script>

<template>
  <section class="page-hero">
    <div class="page-hero__head">
      <div class="page-hero__main">
        <div v-if="icon" class="page-hero__icon">
          <SvgIcon :icon="icon" />
        </div>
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
      <button
        v-for="stat in statItems"
        :key="stat.label"
        type="button"
        class="hero-stat"
        :class="{ 'is-clickable': stat.clickable, 'is-active': stat.active }"
        :aria-pressed="stat.active"
        @click="stat.clickable && emit('stat-click', stat)"
      >
        <span class="hero-stat__icon" :style="{ color: toneVar(stat.tone), background: `color-mix(in srgb, ${toneVar(stat.tone)} 12%, transparent)` }">
          <SvgIcon :icon="stat.icon" />
        </span>
        <span class="min-w-0 flex-1">
          <span class="hero-stat__label">{{ stat.label }}</span>
          <span class="flex items-baseline gap-6px">
            <span class="hero-stat__value">{{ stat.value }}</span>
            <span v-if="stat.delta" class="hero-stat__delta" :class="{ 'is-down': stat.trend === 'down' }">
              <SvgIcon :icon="stat.trend === 'down' ? 'mdi:arrow-down' : 'mdi:arrow-up'" />
              {{ stat.delta }}
            </span>
          </span>
        </span>
        <svg v-if="stat.points && stat.points.length > 1" class="hero-stat__spark" viewBox="0 0 100 30" preserveAspectRatio="none">
          <path :d="sparkPath(stat.points)" fill="none" :stroke="toneVar(stat.tone)" stroke-width="2" stroke-linecap="round" />
        </svg>
      </button>
    </div>
  </section>
</template>

<style scoped>
.page-hero {
  display: flex;
  flex-shrink: 0;
  flex-direction: column;
  gap: 14px;
  padding: 16px 18px;
  overflow: hidden;
  background:
    radial-gradient(120% 180% at 0% 0%, rgb(var(--primary-color) / 0.12), transparent 55%),
    linear-gradient(100deg, rgb(var(--primary-color) / 0.06), rgb(var(--primary-color) / 0.015) 55%, transparent 82%),
    rgb(var(--container-bg-color));
  border: 1px solid rgb(var(--primary-color) / 0.12);
  border-radius: var(--xl-radius-lg);
}

.page-hero__head {
  display: flex;
  min-width: 0;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.page-hero__main {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
  gap: 14px;
}

.page-hero__icon {
  display: flex;
  width: 48px;
  height: 48px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  color: #fff;
  font-size: 26px;
  background: linear-gradient(135deg, rgb(var(--primary-color) / 0.95), rgb(var(--primary-color) / 0.7));
  border-radius: 14px;
  box-shadow: 0 8px 20px rgb(var(--primary-color) / 0.24);
}

.page-hero__title {
  overflow: hidden;
  margin: 0;
  color: var(--xl-text);
  font-size: 20px;
  font-weight: 650;
  letter-spacing: -0.01em;
  line-height: 1.3;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.page-hero__desc {
  overflow: hidden;
  margin: 2px 0 0;
  color: var(--xl-text-secondary);
  font-size: 12.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.page-hero__actions {
  display: flex;
  flex-shrink: 0;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}

.page-hero__stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(168px, 1fr));
  gap: 10px;
}

.hero-stat {
  display: flex;
  min-width: 0;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  text-align: left;
  background: rgb(var(--container-bg-color) / 0.86);
  border: 1px solid var(--xl-border);
  border-radius: var(--xl-radius-md);
  transition:
    border-color 0.18s ease,
    background-color 0.18s ease,
    transform 0.18s ease;
}

.hero-stat.is-clickable {
  cursor: pointer;
}

.hero-stat.is-clickable:hover {
  background: rgb(var(--container-bg-color));
  border-color: rgb(var(--primary-color) / 0.35);
  transform: translateY(-1px);
}

.hero-stat.is-active {
  background: rgb(var(--primary-color) / 0.05);
  border-color: rgb(var(--primary-color) / 0.38);
}

.hero-stat__icon {
  display: flex;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  font-size: 17px;
  border-radius: 10px;
}

.hero-stat__label {
  display: block;
  overflow: hidden;
  color: var(--xl-text-secondary);
  font-size: 11.5px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.hero-stat__value {
  color: var(--xl-text);
  font-size: 18px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
  letter-spacing: -0.02em;
  line-height: 1.25;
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

.hero-stat__delta :deep(svg) {
  font-size: 12px;
}

.hero-stat__spark {
  width: 42px;
  height: 22px;
  flex-shrink: 0;
  opacity: 0.75;
}

@media (max-width: 900px) {
  .page-hero__head {
    flex-direction: column;
    align-items: flex-start;
  }

  .page-hero__actions {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
