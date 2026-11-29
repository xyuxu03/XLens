import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/system-settings` 兼容入口。 */
export const Route = createFileRoute('/_authenticated/system-settings/')({
  beforeLoad: () => {
    throw redirect({ to: '/settings', replace: true })
  },
})
