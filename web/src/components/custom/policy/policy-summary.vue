<script setup lang="ts">
import { computed } from 'vue';
import { summarizeScanPolicy } from './model';

const props = defineProps<{
  policy: Api.Policy.CustomPolicy;
}>();

const groups = computed(() => summarizeScanPolicy(props.policy.spec));
const json = computed(() => JSON.stringify(props.policy.spec, null, 2));
</script>

<template>
  <div class="rounded bg-[rgba(128,128,128,0.045)] p-3">
    <NGrid v-if="groups.length" cols="1 m:2" :x-gap="16" :y-gap="12" responsive="screen">
      <NGi v-for="group in groups" :key="group.key">
        <div class="mb-1 flex items-center gap-2 text-xs font-medium">
          <SvgIcon icon="mdi:tune-variant" class="text-primary" />
          {{ group.title }}
          <NTag size="tiny" :bordered="false">{{ group.items.length }}</NTag>
        </div>
        <NDescriptions size="small" :column="1" label-placement="left" bordered>
          <NDescriptionsItem v-for="item in group.items" :key="item.path" :label="item.label">
            <span class="break-all font-mono text-xs">{{ item.value }}</span>
          </NDescriptionsItem>
        </NDescriptions>
      </NGi>
    </NGrid>
    <NEmpty v-else size="small" description="没有覆盖字段，将完整继承基础 Preset" />
    <NCollapse class="mt-2">
      <NCollapseItem title="查看完整 ScanPolicy JSON" name="json">
        <pre class="max-h-80 overflow-auto rounded bg-[rgba(128,128,128,0.08)] p-3 text-xs leading-5">{{ json }}</pre>
      </NCollapseItem>
    </NCollapse>
  </div>
</template>
