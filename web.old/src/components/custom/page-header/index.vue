<script setup lang="ts">
import { computed } from 'vue';
import { useRoute } from 'vue-router';

/**
 * 全站唯一页头（docs/ui-guidelines.md 4.2）。
 * 不传 icon 时回退到 route.meta.icon，保证与侧边栏菜单图标一致。
 */
const props = withDefaults(
  defineProps<{
    title: string;
    eyebrow?: string;
    icon?: string;
  }>(),
  {
    eyebrow: '',
    icon: ''
  }
);

const route = useRoute();
const resolvedIcon = computed(() => props.icon || (route.meta?.icon as string | undefined) || '');
</script>

<template>
  <header class="page-header">
    <div class="page-header__copy">
      <div v-if="resolvedIcon" class="page-header__icon">
        <SvgIcon :icon="resolvedIcon" />
      </div>
      <div class="min-w-0">
        <div v-if="eyebrow" class="page-header__eyebrow">{{ eyebrow }}</div>
        <div class="flex-y-center flex-wrap gap-8px">
          <slot name="title">
            <h1 class="page-header__title">{{ title }}</h1>
          </slot>
          <slot name="badge" />
        </div>
        <slot />
      </div>
    </div>
    <div v-if="$slots.filters" class="page-header__filters">
      <slot name="filters" />
    </div>
    <div v-if="$slots.actions" class="page-header__actions">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.page-header__copy {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.page-header__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  flex: 0 0 auto;
  color: rgb(var(--primary-color));
  font-size: 20px;
}

.page-header__eyebrow {
  margin-bottom: 2px;
  color: rgb(var(--primary-color));
  font-size: 11px;
  font-weight: 650;
  letter-spacing: 0.12em;
  line-height: 1.4;
  text-transform: uppercase;
}

.page-header__title {
  margin: 0;
  color: rgb(var(--base-text-color));
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.01em;
  line-height: 1.4;
}

.page-header__filters {
  display: flex;
  min-width: 0;
  flex: 1;
  align-items: center;
  gap: 10px;
}

.page-header__actions {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: 8px;
}

@media (max-width: 720px) {
  .page-header {
    align-items: flex-start;
    flex-direction: column;
    gap: 12px;
  }

  .page-header__actions {
    flex-wrap: wrap;
  }
}
</style>
