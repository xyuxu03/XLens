import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { SettingsAudit } from '@/features/settings/audit'
import { requireSystemAdmin } from '@/features/settings/guard'

const auditSearchSchema = z.object({
  action: z.string().optional().catch(''),
  actor: z.string().optional().catch(''),
  since: z.string().optional().catch(''),
  until: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(20),
})

export const Route = createFileRoute('/_authenticated/settings/audit')({
  validateSearch: auditSearchSchema,
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsAudit,
})
