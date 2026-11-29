import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/settings/scan` 兼容入口。 */
export const Route = createFileRoute('/_authenticated/settings/scan')({
  beforeLoad: () => {
    throw redirect({ to: '/scans/new', replace: true })
  },
})
