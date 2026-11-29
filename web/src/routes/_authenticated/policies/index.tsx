import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/policies` 兼容入口：策略在新建扫描中选择。 */
export const Route = createFileRoute('/_authenticated/policies/')({
  beforeLoad: () => {
    throw redirect({ to: '/scans/new', replace: true })
  },
})
