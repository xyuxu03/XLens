import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧路由兼容：/profile → /assets/profile（保留 kind/subject/project_id） */
export const Route = createFileRoute('/_authenticated/profile/')({
  beforeLoad: ({ location }) => {
    throw redirect({
      href: `/assets/profile${location.searchStr}`,
      replace: true,
    })
  },
})
