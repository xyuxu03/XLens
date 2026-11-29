import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { ICP } from '@/features/icp'

/** ICP 备案 URL：Tab、项目、状态、关键字与分页 */
const icpSearchSchema = z.object({
  tab: z.enum(['lookup', 'tasks']).optional().catch('lookup'),
  project_id: z.string().optional().catch(''),
  status: z.string().optional().catch(''),
  q: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(10),
})

export const Route = createFileRoute('/_authenticated/icp/')({
  validateSearch: icpSearchSchema,
  component: ICP,
})
