import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { ScanCreate } from '@/features/scans/new'

/** 新建任务支持从项目详情/仪表盘深链带入项目与预设 */
const scanCreateSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
  preset: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/scans/new')({
  validateSearch: scanCreateSearchSchema,
  component: ScanCreate,
})
