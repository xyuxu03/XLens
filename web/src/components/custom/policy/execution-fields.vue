<script setup lang="ts">
import type { ExecutionFormState } from './model';

const props = withDefaults(
  defineProps<{
    modelValue: ExecutionFormState;
    rate?: 'qps' | 'pps' | 'none';
  }>(),
  { rate: 'qps' }
);

const emit = defineEmits<{
  (event: 'update:modelValue', value: ExecutionFormState): void;
}>();

function update(key: keyof ExecutionFormState, value: number | null) {
  emit('update:modelValue', { ...props.modelValue, [key]: value });
}
</script>

<template>
  <NGrid cols="2 s:4" :x-gap="8" responsive="screen" class="w-full">
    <NGi>
      <NFormItem label="并发" :show-feedback="false">
        <NInputNumber
          :value="modelValue.concurrency"
          :min="0"
          :precision="0"
          placeholder="继承"
          clearable
          class="w-full"
          @update:value="update('concurrency', $event)"
        />
      </NFormItem>
    </NGi>
    <NGi v-if="rate !== 'none'">
      <NFormItem :label="rate.toUpperCase()" :show-feedback="false">
        <NInputNumber
          :value="rate === 'qps' ? modelValue.qps : modelValue.pps"
          :min="0"
          :precision="rate === 'qps' ? 2 : 0"
          placeholder="继承"
          clearable
          class="w-full"
          @update:value="update(rate, $event)"
        />
      </NFormItem>
    </NGi>
    <NGi>
      <NFormItem label="重试" :show-feedback="false">
        <NInputNumber
          :value="modelValue.retry"
          :min="0"
          :precision="0"
          placeholder="继承"
          clearable
          class="w-full"
          @update:value="update('retry', $event)"
        />
      </NFormItem>
    </NGi>
    <NGi>
      <NFormItem label="超时（ms）" :show-feedback="false">
        <NInputNumber
          :value="modelValue.timeoutMs"
          :min="0"
          placeholder="继承"
          clearable
          class="w-full"
          @update:value="update('timeoutMs', $event)"
        />
      </NFormItem>
    </NGi>
  </NGrid>
</template>
