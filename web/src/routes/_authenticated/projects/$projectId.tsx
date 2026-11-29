import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { ProjectDetail } from '@/features/projects/detail'

/**
 * 项目详情 URL search：tab（概览/资产/扫描/配置）与 settings=1
 * （列表「项目设置」入口直接落到配置 Tab；viewer 深链 config 会被组件强制回落）。
 */
const projectDetailSearchSchema = z.object({
  tab: z
    .enum(['overview', 'assets', 'scans', 'config'])
    .optional()
    .catch('overview'),
  settings: z.union([z.string(), z.number()]).optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/projects/$projectId')({
  validateSearch: projectDetailSearchSchema,
  component: ProjectDetail,
})
