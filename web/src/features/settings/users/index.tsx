import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import {
  fetchCreateUser,
  fetchListUsers,
  fetchPatchUser,
  queryKeys,
} from '@/api'
import { LoaderCircleIcon, PlusIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatFromNow } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { getRoleLabel } from '@/hooks/use-capabilities'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { QueryState } from '@/components/shared'
import { SettingsSection } from '../components/settings-section'

const ROLE_OPTIONS: { value: Api.User.Role; label: string }[] = [
  { value: 'system_admin', label: '系统管理员' },
  { value: 'admin', label: '管理员' },
  { value: 'viewer', label: '只读成员' },
]

function roleBadgeVariant(role: Api.User.Role) {
  if (role === 'system_admin') return 'destructive' as const
  if (role === 'admin') return 'default' as const
  return 'secondary' as const
}

/** 用户与角色：账号创建、角色调整、禁用与密码重置 */
export function SettingsUsers() {
  const usersQuery = useQuery({
    queryKey: queryKeys.users.list(),
    queryFn: fetchListUsers,
    staleTime: 15_000,
  })

  const [search, setSearch] = useState('')
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [createOpen, setCreateOpen] = useState(false)
  const [createForm, setCreateForm] = useState<Api.User.CreateUserRequest>({
    username: '',
    password: '',
    role: 'viewer',
  })
  const [creating, setCreating] = useState(false)
  const [resetTarget, setResetTarget] = useState<Api.User.User | null>(null)
  const [resetPassword, setResetPassword] = useState('')
  const [resetting, setResetting] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)

  const users = useMemo(() => usersQuery.data ?? [], [usersQuery.data])
  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    if (!keyword) return users
    return users.filter((user) =>
      `${user.username} ${getRoleLabel(user.role) ?? user.role}`
        .toLowerCase()
        .includes(keyword)
    )
  }, [users, search])

  const pageCount = Math.max(
    1,
    Math.ceil(filtered.length / pagination.pageSize)
  )
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = filtered.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )

  async function createUser() {
    if (!createForm.username.trim()) {
      toast.error('请输入用户名')
      return
    }
    if (createForm.password.length < 8) {
      toast.error('密码至少 8 位')
      return
    }
    setCreating(true)
    try {
      await fetchCreateUser({
        username: createForm.username.trim(),
        password: createForm.password,
        role: createForm.role,
      })
      toast.success('账号已创建')
      setCreateOpen(false)
      setCreateForm({ username: '', password: '', role: 'viewer' })
      await usersQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '创建账号失败'))
    } finally {
      setCreating(false)
    }
  }

  async function changeRole(user: Api.User.User, role: Api.User.Role) {
    if (role === user.role) return
    setBusyId(user.id)
    try {
      await fetchPatchUser(user.id, { role })
      toast.success(`角色已切换为${getRoleLabel(role)}`)
      await usersQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换角色失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function toggleDisabled(user: Api.User.User) {
    setBusyId(user.id)
    try {
      await fetchPatchUser(user.id, { disabled: !user.disabled })
      toast.success(user.disabled ? '账号已启用' : '账号已禁用')
      await usersQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换账号状态失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function submitResetPassword() {
    if (!resetTarget) return
    if (resetPassword.length < 8) {
      toast.error('密码至少 8 位')
      return
    }
    setResetting(true)
    try {
      await fetchPatchUser(resetTarget.id, { password: resetPassword })
      toast.success('密码已更新')
      setResetTarget(null)
      setResetPassword('')
    } catch (error) {
      toast.error(getErrorMessage(error, '重置密码失败'))
    } finally {
      setResetting(false)
    }
  }

  const columns: ColumnDef<Api.User.User>[] = [
    {
      id: 'username',
      header: '用户名',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-medium'>{row.original.username}</span>
      ),
      meta: { className: 'min-w-40' },
    },
    {
      id: 'role',
      header: '角色',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant={roleBadgeVariant(row.original.role)}>
          {getRoleLabel(row.original.role)}
        </Badge>
      ),
      meta: { className: 'w-32' },
    },
    {
      id: 'disabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant={row.original.disabled ? 'destructive' : 'secondary'}>
          {row.original.disabled ? '已禁用' : '正常'}
        </Badge>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'last_login_at',
      header: '最近登录',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {row.original.last_login_at
            ? formatFromNow(row.original.last_login_at)
            : '—'}
        </span>
      ),
      meta: { className: 'hidden w-28 xl:table-cell' },
    },
    {
      id: 'created_at',
      header: '创建',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.created_at)}
        </span>
      ),
      meta: { className: 'hidden w-28 2xl:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        const user = row.original
        const protectedAccount = user.role === 'system_admin'
        return (
          <div className='flex flex-nowrap items-center justify-end gap-1'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='h-8 px-1'
              onClick={() => {
                setResetTarget(user)
                setResetPassword('')
              }}
            >
              改密码
            </Button>
            {protectedAccount ? (
              <span className='text-xs text-muted-foreground'>受保护</span>
            ) : (
              <>
                <Select
                  value={user.role}
                  onValueChange={(value) =>
                    void changeRole(user, value as Api.User.Role)
                  }
                  disabled={busyId === user.id}
                >
                  <SelectTrigger
                    size='sm'
                    className='w-28'
                    aria-label={`调整 ${user.username} 的角色`}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ROLE_OPTIONS.filter(
                      (option) => option.value !== 'system_admin'
                    ).map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className={
                    user.disabled ? 'h-8 px-1' : 'h-8 px-1 text-destructive'
                  }
                  disabled={busyId === user.id}
                  onClick={() => void toggleDisabled(user)}
                >
                  {user.disabled ? '启用' : '禁用'}
                </Button>
              </>
            )}
          </div>
        )
      },
      meta: { className: 'w-64' },
    },
  ]

  return (
    <div className='flex flex-col gap-4'>
      <SettingsSection
        title='用户与角色'
        description='账号由系统管理员统一创建；系统管理员账号受后端保护，不能降级或停用。'
        actions={
          <>
            <Button
              type='button'
              size='sm'
              onClick={() => {
                setCreateForm({ username: '', password: '', role: 'viewer' })
                setCreateOpen(true)
              }}
            >
              <PlusIcon />
              新建账号
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void usersQuery.refetch()}
              disabled={usersQuery.isFetching}
            >
              <RotateCwIcon
                className={usersQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      >
        <div className='flex flex-wrap items-center gap-2'>
          <Input
            value={search}
            onChange={(event) => {
              setSearch(event.target.value)
              setPagination((prev) => ({ ...prev, pageIndex: 0 }))
            }}
            placeholder='搜索用户名 / 角色'
            aria-label='搜索用户'
            className='h-9 w-full max-w-64'
          />
          <Badge variant='secondary'>{filtered.length} 个账号</Badge>
        </div>

        <QueryState
          isLoading={usersQuery.isLoading}
          isError={usersQuery.isError}
          error={usersQuery.error}
          onRetry={() => void usersQuery.refetch()}
        >
          <ServerDataTable
            caption='账号列表'
            columns={columns}
            data={paged}
            total={filtered.length}
            pagination={{
              pageIndex: safePageIndex,
              pageSize: pagination.pageSize,
            }}
            onPaginationChange={(updater) => {
              const next =
                typeof updater === 'function'
                  ? updater({
                      pageIndex: safePageIndex,
                      pageSize: pagination.pageSize,
                    })
                  : updater
              setPagination(next)
            }}
            isLoading={usersQuery.isLoading}
            isFetching={usersQuery.isFetching}
            emptyMessage={search ? '没有匹配的账号' : '暂无账号'}
            getRowId={(row) => row.id}
          />
        </QueryState>
      </SettingsSection>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>新建账号</DialogTitle>
            <DialogDescription>
              创建后立即生效；只读成员不能执行写操作。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='user-username'>用户名</Label>
              <Input
                id='user-username'
                value={createForm.username}
                onChange={(event) =>
                  setCreateForm((prev) => ({
                    ...prev,
                    username: event.target.value,
                  }))
                }
                autoComplete='off'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='user-password'>密码</Label>
              <Input
                id='user-password'
                type='password'
                value={createForm.password}
                onChange={(event) =>
                  setCreateForm((prev) => ({
                    ...prev,
                    password: event.target.value,
                  }))
                }
                placeholder='至少 8 位'
                autoComplete='new-password'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label>角色</Label>
              <Select
                value={createForm.role}
                onValueChange={(value) =>
                  setCreateForm((prev) => ({
                    ...prev,
                    role: value as Api.User.Role,
                  }))
                }
              >
                <SelectTrigger className='w-full' aria-label='角色'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ROLE_OPTIONS.filter(
                    (option) => option.value !== 'system_admin'
                  ).map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {option.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className='text-xs text-muted-foreground'>
                系统管理员账号只能由已有系统管理员通过后端创建。
              </p>
            </div>
          </div>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => setCreateOpen(false)}
              disabled={creating}
            >
              取消
            </Button>
            <Button
              type='button'
              onClick={() => void createUser()}
              disabled={creating}
            >
              {creating ? (
                <>
                  <LoaderCircleIcon className='animate-spin' />
                  创建中…
                </>
              ) : (
                '创建账号'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={resetTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setResetTarget(null)
            setResetPassword('')
          }
        }}
      >
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>重置密码 · {resetTarget?.username}</DialogTitle>
            <DialogDescription>请输入新密码，至少 8 位。</DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-1.5'>
            <Label htmlFor='user-reset-password'>新密码</Label>
            <Input
              id='user-reset-password'
              type='password'
              value={resetPassword}
              onChange={(event) => setResetPassword(event.target.value)}
              autoComplete='new-password'
            />
          </div>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => setResetTarget(null)}
              disabled={resetting}
            >
              取消
            </Button>
            <Button
              type='button'
              onClick={() => void submitResetPassword()}
              disabled={resetting || resetPassword.length < 8}
            >
              {resetting ? '更新中…' : '确认'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
