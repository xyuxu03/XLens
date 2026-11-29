import { Link } from '@tanstack/react-router'
import { ChevronsUpDown, LogOut, Settings } from 'lucide-react'
import {
  useAuthUserView,
  useCapabilities,
  useSignOut,
} from '@/hooks/use-capabilities'
import useDialogState from '@/hooks/use-dialog-state'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@/components/ui/sidebar'
import { ConfirmDialog } from '@/components/confirm-dialog'

type NavUserProps = {
  /**
   * 覆盖默认退出行为。默认实现调用 auth.reset() 并跳转 /sign-in。
   */
  onSignOut?: () => void
}

export function NavUser({ onSignOut }: NavUserProps) {
  const { isMobile } = useSidebar()
  const [open, setOpen] = useDialogState()
  const user = useAuthUserView()
  const { canWrite } = useCapabilities()
  const signOut = useSignOut()

  if (!user) return null

  return (
    <>
      <SidebarMenu>
        <SidebarMenuItem>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <SidebarMenuButton
                size='lg'
                className='data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground'
              >
                <UserAvatar name={user.name} />
                <div className='grid flex-1 text-start text-sm leading-tight'>
                  <span className='truncate font-semibold'>{user.name}</span>
                  <span className='truncate text-xs text-muted-foreground'>
                    {user.roleLabel ?? ''}
                  </span>
                </div>
                <ChevronsUpDown className='ms-auto size-4' />
              </SidebarMenuButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent
              className='w-(--radix-dropdown-menu-trigger-width) min-w-56 rounded-lg'
              side={isMobile ? 'bottom' : 'right'}
              align='end'
              sideOffset={4}
            >
              <DropdownMenuLabel className='p-0 font-normal'>
                <div className='flex items-center gap-2 px-1 py-1.5 text-start text-sm'>
                  <UserAvatar name={user.name} />
                  <div className='grid flex-1 text-start text-sm leading-tight'>
                    <span className='truncate font-semibold'>{user.name}</span>
                    <span className='truncate text-xs text-muted-foreground'>
                      {user.roleLabel ?? ''}
                    </span>
                  </div>
                </div>
              </DropdownMenuLabel>
              <DropdownMenuSeparator />
              {canWrite && (
                <DropdownMenuGroup>
                  <DropdownMenuItem asChild>
                    <Link to='/settings'>
                      <Settings />
                      系统设置
                    </Link>
                  </DropdownMenuItem>
                </DropdownMenuGroup>
              )}
              <DropdownMenuSeparator />
              <DropdownMenuItem
                variant='destructive'
                onClick={() => setOpen(true)}
              >
                <LogOut />
                退出登录
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </SidebarMenuItem>
      </SidebarMenu>

      <ConfirmDialog
        open={!!open}
        onOpenChange={setOpen}
        title='退出登录'
        desc='确定要退出当前账号吗？退出后需要重新登录。'
        confirmText='退出登录'
        destructive
        handleConfirm={() => {
          setOpen(false)
          signOut(onSignOut)
        }}
        className='sm:max-w-sm'
      />
    </>
  )
}

function UserAvatar({ name }: { name: string }) {
  const initials = name.trim().slice(0, 2).toUpperCase() || 'XL'
  return (
    <Avatar className='h-8 w-8 rounded-lg'>
      <AvatarFallback className='rounded-lg'>{initials}</AvatarFallback>
    </Avatar>
  )
}
