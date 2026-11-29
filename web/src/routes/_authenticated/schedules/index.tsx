import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Schedules } from '@/features/schedules'

/** 计划与监控 URL：Tab、项目、关键字、类型、状态与分页 */
const schedulesSearchSchema = z.object({
  tab: z.enum(['planning', 'monitor']).optional().catch('planning'),
  project_id: z.string().optional().catch(''),
  q: z.string().optional().catch(''),
  kind: z.string().optional().catch(''),
  status: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(10),
})

export const Route = createFileRoute('/_authenticated/schedules/')({
  validateSearch: schedulesSearchSchema,
  component: Schedules,
})
