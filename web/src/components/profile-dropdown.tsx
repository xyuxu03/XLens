import { Link } from '@tanstack/react-router'
import { LogOut, Settings } from 'lucide-react'
import {
  useAuthUserView,
  useCapabilities,
  useSignOut,
} from '@/hooks/use-capabilities'
import useDialogState from '@/hooks/use-dialog-state'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { ConfirmDialog } from '@/components/confirm-dialog'

type ProfileDropdownProps = {
  /**
   * 覆盖默认退出行为。默认实现调用 auth.reset() 并跳转 /sign-in。
   */
  onSignOut?: () => void
}

export function ProfileDropdown({ onSignOut }: ProfileDropdownProps = {}) {
  const [open, setOpen] = useDialogState()
  const user = useAuthUserView()
  const { canWrite } = useCapabilities()
  const signOut = useSignOut()

  if (!user) return null

  return (
    <>
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button variant='ghost' className='relative h-8 w-8 rounded-full'>
            <Avatar className='h-8 w-8'>
              <AvatarFallback>
                {user.name.trim().slice(0, 2).toUpperCase() || 'XL'}
              </AvatarFallback>
            </Avatar>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent className='w-56' align='end' forceMount>
          <DropdownMenuLabel className='font-normal'>
            <div className='flex flex-col gap-1.5'>
              <p className='text-sm leading-none font-medium'>{user.name}</p>
              <p className='text-xs leading-none text-muted-foreground'>
                {user.roleLabel ?? ''}
              </p>
            </div>
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          {canWrite && (
            <DropdownMenuGroup>
              <DropdownMenuItem asChild>
                <Link to='/settings' viewTransition>
                  <Settings />
                  系统设置
                </Link>
              </DropdownMenuItem>
            </DropdownMenuGroup>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant='destructive' onClick={() => setOpen(true)}>
            <LogOut />
            退出登录
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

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
