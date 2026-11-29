import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Rules } from '@/features/rules'

const rulesSearchSchema = z.object({
  tab: z
    .enum(['templates', 'fingerprints', 'dicts'])
    .optional()
    .catch('templates'),
})

export const Route = createFileRoute('/_authenticated/rules/')({
  validateSearch: rulesSearchSchema,
  component: Rules,
})
