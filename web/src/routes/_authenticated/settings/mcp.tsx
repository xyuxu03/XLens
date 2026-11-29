import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { requireSystemAdmin } from '@/features/settings/guard'
import { SettingsMCP } from '@/features/settings/mcp'

const mcpSearchSchema = z.object({
  tab: z
    .enum(['connect', 'keys', 'tools', 'calls'])
    .optional()
    .catch('connect'),
})

export const Route = createFileRoute('/_authenticated/settings/mcp')({
  validateSearch: mcpSearchSchema,
  beforeLoad: () => requireSystemAdmin(),
  component: SettingsMCP,
})
