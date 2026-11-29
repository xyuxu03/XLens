import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧路由兼容：/asset-search → /assets（保留筛选 query） */
export const Route = createFileRoute('/_authenticated/asset-search/')({
  beforeLoad: ({ location }) => {
    throw redirect({ href: `/assets${location.searchStr}`, replace: true })
  },
})
