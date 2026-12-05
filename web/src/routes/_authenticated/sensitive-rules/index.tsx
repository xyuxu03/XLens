/* eslint-disable react-refresh/only-export-components -- 路由适配文件：
   同时注册 Route（非组件）与搜索参数→组件 props 的小适配器，与文件路由
   生成模式一致，不属于可热刷新的组件模块。 */
import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { SensitiveRulesPage } from '@/features/sensitive-rules'

/**
 * 敏感信息规则 URL search：作用域（project|global）、项目、搜索、
 * 来源与启用状态。页面持有筛选/分页的组件内状态，`project_id` 是唯一
 * 可分享的锚点，deep-link 后页面自动切入对应项目的生效视图。
 */
const sensitiveRulesSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/sensitive-rules/')({
  validateSearch: sensitiveRulesSearchSchema,
  component: SensitiveRulesRoute,
})

function SensitiveRulesRoute() {
  const { project_id: projectId } = Route.useSearch()
  return <SensitiveRulesPage projectId={projectId || undefined} />
}
