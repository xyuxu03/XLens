<script setup lang="ts">
const isMock = import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCK === 'Y';

const rows: { label: string; value: string }[] = [
  { label: '产品', value: 'XLens · Scanner Platform + Asset Intelligence Platform' },
  { label: '阶段', value: 'M4 服务 + REST/SSE · M5 MCP（stdio + streamable-HTTP）' },
  { label: '前端技术栈', value: 'Vue 3 · TypeScript · Vite · Naive UI · UnoCSS' },
  { label: '后端', value: 'Go（单二进制 + PostgreSQL 持久化队列）' },
  { label: '构建时间', value: BUILD_TIME },
  { label: '数据模式', value: isMock ? 'MSW Mock（VITE_ENABLE_MOCK=Y）' : '真实后端' }
];

const docs = [
  { label: '架构设计 docs/architecture.md', href: 'https://github.com/xyuxu/xlens' },
  { label: '开发规划 docs/development-plan.md', href: 'https://github.com/xyuxu/xlens' },
  { label: 'SoybeanAdmin 文档', href: 'https://docs.soybeanjs.cn' }
];
</script>

<template>
  <div class="h-full p-4">
    <NCard title="系统信息" :bordered="false" class="card-wrapper">
      <NDescriptions :column="1" label-placement="left" size="small" bordered>
        <NDescriptionsItem v-for="r in rows" :key="r.label" :label="r.label">{{ r.value }}</NDescriptionsItem>
      </NDescriptions>
      <div class="mt-4 flex flex-wrap gap-2">
        <NButton v-for="d in docs" :key="d.label" size="small" tag="a" :href="d.href" target="_blank" rel="noopener noreferrer" secondary>
          {{ d.label }}
        </NButton>
      </div>
    </NCard>
  </div>
</template>

<style scoped></style>
