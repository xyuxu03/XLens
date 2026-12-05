import { Link } from '@tanstack/react-router'
import { Logo } from '@/assets/logo'
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'
import { HOME_URL } from './types'

export function AppTitle() {
  const { setOpenMobile } = useSidebar()
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <SidebarMenuButton
          size='lg'
          className='gap-0 py-0 hover:bg-transparent active:bg-transparent'
          asChild
        >
          <Link
            to={HOME_URL}
            onClick={() => setOpenMobile(false)}
            className='flex flex-1 items-center gap-2 text-start text-sm leading-tight'
          >
            <Logo aria-hidden='true' className='size-6 shrink-0' />
            <span className='truncate text-base font-bold tracking-tight'>
              XLens
            </span>
          </Link>
        </SidebarMenuButton>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
