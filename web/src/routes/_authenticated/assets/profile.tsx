import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { AssetProfile } from '@/features/assets/profile'

const profileSearchSchema = z.object({
  kind: z
    .enum(['domain', 'ip', 'cidr', 'webapp', 'service'])
    .optional()
    .catch('domain'),
  subject: z.string().optional().catch(''),
  project_id: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/assets/profile')({
  validateSearch: profileSearchSchema,
  component: AssetProfile,
})
