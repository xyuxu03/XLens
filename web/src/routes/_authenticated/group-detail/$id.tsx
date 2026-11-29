import { z } from 'zod'
import { createFileRoute, redirect } from '@tanstack/react-router'

const legacySearch = z.object({
  settings: z.union([z.string(), z.number()]).optional().catch(''),
  tab: z
    .enum(['overview', 'assets', 'scans', 'config'])
    .optional()
    .catch('overview'),
})

export const Route = createFileRoute('/_authenticated/group-detail/$id')({
  validateSearch: legacySearch,
  beforeLoad: ({ params, search }) => {
    throw redirect({
      to: '/projects/$projectId',
      params: { projectId: params.id },
      search: {
        tab: String(search.settings) === '1' ? 'config' : search.tab,
        settings: search.settings,
      },
      replace: true,
    })
  },
})
