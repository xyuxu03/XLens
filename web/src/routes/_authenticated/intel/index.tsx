import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Intel } from '@/features/intel'

/** 情报监控 URL：Tab 保持 */
const intelSearchSchema = z.object({
  tab: z.enum(['github', 'cve', 'monitor']).optional().catch('github'),
})

export const Route = createFileRoute('/_authenticated/intel/')({
  validateSearch: intelSearchSchema,
  component: Intel,
})
