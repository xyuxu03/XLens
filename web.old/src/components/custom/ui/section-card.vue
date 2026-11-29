<script setup lang="ts">
/**
 * 统一区块卡：直接使用 Naive NCard 与 Soybean card-wrapper。
 * 自定义样式只负责内容布局，不重复实现圆角、边框、阴影或悬浮效果。
 */
withDefaults(
  defineProps<{
    title?: string;
    description?: string;
    icon?: string;
    /** 去掉内容区内边距，交给内部表格/图表控制 */
    flush?: boolean;
  }>(),
  { title: '', description: '', icon: '', flush: false }
);
</script>

<template>
  <NCard
    size="small"
    class="xl-section card-wrapper"
    :content-class="flush ? 'xl-section__body is-flush' : 'xl-section__body'"
  >
    <template v-if="title || $slots.extra" #header>
      <div class="xl-section__heading">
        <h3 class="xl-section__title">
          <SvgIcon v-if="icon" :icon="icon" class="xl-section__icon" />
          {{ title }}
        </h3>
        <p v-if="description" class="xl-section__desc">{{ description }}</p>
      </div>
    </template>
    <template v-if="$slots.extra" #header-extra>
      <slot name="extra" />
    </template>
    <slot />
  </NCard>
</template>

<style scoped>
.xl-section {
  min-width: 0;
  height: 100%;
}

.xl-section__heading {
  min-width: 0;
}

.xl-section__title {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 0;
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
  font-weight: 400;
}

:deep(.xl-section__body) {
  min-height: 0;
}

:deep(.xl-section__body.is-flush) {
  padding: 0;
}
</style>
