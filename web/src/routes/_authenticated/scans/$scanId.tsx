import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { ScanDetail } from '@/features/scans/detail'

/** 详情 Tab 保存在 URL，便于分享与刷新保持 */
const scanDetailSearchSchema = z.object({
  tab: z
    .enum(['overview', 'assets', 'diff', 'stages', 'log'])
    .optional()
    .catch('overview'),
})

export const Route = createFileRoute('/_authenticated/scans/$scanId')({
  validateSearch: scanDetailSearchSchema,
  component: ScanDetail,
})
