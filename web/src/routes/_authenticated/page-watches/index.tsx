/* eslint-disable react-refresh/only-export-components -- 路由适配文件：
   同时注册 Route（非组件）与搜索参数→组件 props 的小适配器，与文件路由
   生成模式一致，不属于可热刷新的组件模块。 */
import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { PageWatchesPage } from '@/features/page-watches'

/** 页面监控 URL search：项目锚点（支持列表过滤/分享定位）。 */
const pageWatchesSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/page-watches/')({
  validateSearch: pageWatchesSearchSchema,
  component: PageWatchesRoute,
})

function PageWatchesRoute() {
  const { project_id: projectId } = Route.useSearch()
  return <PageWatchesPage projectId={projectId || undefined} />
}
