import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Dashboard } from '@/features/dashboard'

/** 总览 URL：项目筛选与 7/30 天趋势窗口，可刷新/分享保持 */
const dashboardSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
  days: z.number().int().optional().catch(7),
})

export const Route = createFileRoute('/_authenticated/dashboard')({
  validateSearch: dashboardSearchSchema,
  component: Dashboard,
})
