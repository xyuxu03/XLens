import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧路由兼容：/task-new → /scans/new（保留 project_id / preset） */
export const Route = createFileRoute('/_authenticated/task-new/')({
  beforeLoad: ({ location }) => {
    throw redirect({ href: `/scans/new${location.searchStr}`, replace: true })
  },
})
