import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/users` 演示路由兼容入口。 */
export const Route = createFileRoute('/_authenticated/users/')({
  beforeLoad: () => {
    throw redirect({ to: '/settings/users', replace: true })
  },
})
