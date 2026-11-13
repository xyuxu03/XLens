<script setup lang="ts">
/**
 * 统一区块卡：标题 + 说明 + 右上角操作 + 内容。
 *
 * 只用于仪表盘 / 详情页这种「一屏多块」的布局；
 * 列表页不要拿它把整张表格包起来（会变成大卡片）。
 */
withDefaults(
  defineProps<{
    title?: string;
    description?: string;
    icon?: string;
    /** 去掉内边距，交给内部表格/图表自己控制 */
    flush?: boolean;
  }>(),
  { title: '', description: '', icon: '', flush: false }
);
</script>

<template>
  <section class="xl-section">
    <header v-if="title || $slots.extra" class="xl-section__header">
      <div class="min-w-0">
        <h3 class="xl-section__title">
          <SvgIcon v-if="icon" :icon="icon" class="xl-section__icon" />
          {{ title }}
        </h3>
        <p v-if="description" class="xl-section__desc">{{ description }}</p>
      </div>
      <div v-if="$slots.extra" class="xl-section__extra">
        <slot name="extra" />
      </div>
    </header>
    <div class="xl-section__body" :class="{ 'is-flush': flush }">
      <slot />
    </div>
  </section>
</template>

<style scoped>
.xl-section {
  display: flex;
  min-width: 0;
  flex-direction: column;
  background: var(--xl-surface);
  border: 1px solid var(--xl-border);
  border-radius: var(--xl-radius-md);
  box-shadow: var(--xl-shadow);
}

.xl-section__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px 10px;
  border-bottom: 1px solid var(--xl-border);
}

.xl-section__title {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
  color: var(--xl-text);
  font-size: 13px;
  font-weight: 600;
  line-height: 1.4;
}

.xl-section__icon {
  color: rgb(var(--primary-color));
  font-size: 16px;
}

.xl-section__desc {
  margin: 2px 0 0;
  color: var(--xl-text-secondary);
  font-size: 12px;
}

.xl-section__extra {
  display: flex;
  flex-shrink: 0;
  align-items: center;
  gap: 8px;
}

.xl-section__body {
  min-height: 0;
  flex: 1;
  padding: 14px 16px;
}

.xl-section__body.is-flush {
  padding: 0;
}
</style>
