import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧路由兼容：/scan-detail/:id → /scans/:id（保留 tab 等 query） */
export const Route = createFileRoute('/_authenticated/scan-detail/$id')({
  beforeLoad: ({ params, location }) => {
    throw redirect({
      href: `/scans/${params.id}${location.searchStr}`,
      replace: true,
    })
  },
})
