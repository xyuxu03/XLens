import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Scans } from '@/features/scans'
import { SCAN_STATUS_FILTER_VALUES } from '@/features/scans/utils'

/**
 * 扫描任务列表 URL search：项目、状态 Tab、搜索、策略、批次与分页。
 * 全部筛选都可由仪表盘 / 项目详情深链带入，刷新后保持。
 */
const scansSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
  status: z.enum(SCAN_STATUS_FILTER_VALUES).optional().catch(''),
  q: z.string().optional().catch(''),
  strategy: z.string().optional().catch(''),
  batch_id: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(10),
})

export const Route = createFileRoute('/_authenticated/scans/')({
  validateSearch: scansSearchSchema,
  component: Scans,
})
