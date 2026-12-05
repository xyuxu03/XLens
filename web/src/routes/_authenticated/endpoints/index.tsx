import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { Endpoints } from '@/features/endpoints'

const endpointsSearchSchema = z.object({
  project_id: z.string().optional().catch(''),
  q: z.string().optional().catch(''),
  method: z.string().optional().catch(''),
  source: z.string().optional().catch(''),
  status: z.string().optional().catch(''),
  auth: z.string().optional().catch(''),
  page: z.number().int().positive().optional().catch(1),
  pageSize: z.number().int().positive().optional().catch(20),
})

export const Route = createFileRoute('/_authenticated/endpoints/')({
  validateSearch: endpointsSearchSchema,
  component: Endpoints,
})
