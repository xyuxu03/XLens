import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Assets } from '@/features/assets'
import { ASSET_DIMENSION_KEYS } from '@/features/assets/utils'

/**
 * 资产中心 URL search：维度、项目、搜索、严重度、时间、分页与
 * JSON 编码的维度筛选（`f`）。所有条件可刷新/分享保持。
 */
const assetsSearchSchema = z.object({
  tab: z.enum(ASSET_DIMENSION_KEYS).optional().catch('site'),
  project_id: z.string().optional().catch(''),
  q: z.string().optional().catch(''),
  severity: z.string().optional().catch(''),
  since: z.string().optional().catch(''),
  include_suppressed: z.boolean().optional().catch(false),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(20),
  f: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/assets/')({
  validateSearch: assetsSearchSchema,
  component: Assets,
})
