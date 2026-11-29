import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { AssetGraphPage } from '@/features/assets/graph'

const graphSearchSchema = z.object({
  asset_id: z.string().optional().catch(''),
})

export const Route = createFileRoute('/_authenticated/assets/graph')({
  validateSearch: graphSearchSchema,
  component: AssetGraphPage,
})
