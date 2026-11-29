import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧路由兼容：/tasks → /scans（保留筛选与分页 query） */
export const Route = createFileRoute('/_authenticated/tasks/')({
  beforeLoad: ({ location }) => {
    throw redirect({ href: `/scans${location.searchStr}`, replace: true })
  },
})
