<script setup lang="ts">
withDefaults(
  defineProps<{
    title: string;
    description?: string;
    eyebrow?: string;
    icon?: string;
  }>(),
  {
    description: '',
    eyebrow: '',
    icon: ''
  }
);
</script>

<template>
  <header class="page-header">
    <div class="page-header__copy">
      <div v-if="icon" class="page-header__icon">
        <SvgIcon :icon="icon" />
      </div>
      <div class="min-w-0">
        <div v-if="eyebrow" class="page-header__eyebrow">{{ eyebrow }}</div>
        <div class="flex-y-center flex-wrap gap-10px">
          <slot name="title">
            <h1 class="page-header__title">{{ title }}</h1>
          </slot>
          <slot name="badge" />
        </div>
        <p v-if="description" class="page-header__description">{{ description }}</p>
        <slot />
      </div>
    </div>
    <div v-if="$slots.actions" class="page-header__actions">
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 20px;
  min-height: 58px;
}

.page-header__copy {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  min-width: 0;
}

.page-header__icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 44px;
  height: 44px;
  flex: 0 0 auto;
  border: 1px solid rgb(var(--primary-color) / 0.12);
  border-radius: 12px;
  background: rgb(var(--primary-color) / 0.08);
  color: rgb(var(--primary-color));
  font-size: 23px;
}

.page-header__eyebrow {
  margin-bottom: 3px;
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
  font-size: 22px;
  font-weight: 650;
  letter-spacing: -0.025em;
  line-height: 1.35;
}

.page-header__description {
  max-width: 760px;
  margin: 5px 0 0;
  color: rgb(var(--base-text-color) / 0.56);
  font-size: 13px;
  line-height: 1.6;
}

.page-header__actions {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: 8px;
}

@media (max-width: 720px) {
  .page-header {
    flex-direction: column;
    gap: 12px;
  }

  .page-header__actions {
    width: 100%;
    flex-wrap: wrap;
  }
}
</style>
