import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/mcp` 兼容入口。 */
export const Route = createFileRoute('/_authenticated/mcp/')({
  beforeLoad: () => {
    throw redirect({ to: '/settings/mcp', replace: true })
  },
})
