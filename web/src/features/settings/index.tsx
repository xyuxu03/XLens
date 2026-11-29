import { Outlet } from '@tanstack/react-router'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { SettingsNav } from './components/settings-nav'

/** 系统设置：左侧子导航 + 内容区 */
export function Settings() {
  const { canManageSystem } = useCapabilities()

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='系统设置'
        description='平台运行、出网代理、通知、MCP、账号与审计'
      />
      <div className='flex flex-col gap-6 lg:flex-row'>
        <aside className='shrink-0 lg:w-56'>
          <SettingsNav canManageSystem={canManageSystem} />
        </aside>
        <div className='min-w-0 flex-1'>
          <Outlet />
        </div>
      </div>
    </Main>
  )
}
