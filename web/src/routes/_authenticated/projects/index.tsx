import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Projects } from '@/features/projects'

/**
 * 列表页 URL search 同步：关键字、集团、页码与页大小。
 * 筛选/分页均为客户端行为（GET /projects 返回全量），search 只保存状态。
 */
const projectsSearchSchema = z.object({
  q: z.string().optional().catch(''),
  group: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(10),
})

export const Route = createFileRoute('/_authenticated/projects/')({
  validateSearch: projectsSearchSchema,
  component: Projects,
})
