import { createFileRoute, redirect } from '@tanstack/react-router'

/** 旧 `/system-settings/*` 子页兼容：映射到新的 `/settings/*`。 */
export const Route = createFileRoute('/_authenticated/system-settings/$tab')({
  beforeLoad: ({ params }) => {
    switch (params.tab) {
      case 'audit':
        throw redirect({ to: '/settings/audit', replace: true })
      case 'cdn':
        throw redirect({ to: '/settings/cdn', replace: true })
      case 'enrich':
        throw redirect({ to: '/settings/enrich', replace: true })
      case 'mcp':
        throw redirect({ to: '/settings/mcp', replace: true })
      case 'notifications':
        throw redirect({ to: '/settings/notifications', replace: true })
      case 'proxy':
        throw redirect({ to: '/settings/proxy', replace: true })
      case 'runtime':
        throw redirect({ to: '/settings/runtime', replace: true })
      case 'users':
        throw redirect({ to: '/settings/users', replace: true })
      case 'ai':
        throw redirect({
          to: '/ai',
          search: { tab: 'settings' },
          replace: true,
        })
      default:
        throw redirect({ to: '/settings', replace: true })
    }
  },
})
