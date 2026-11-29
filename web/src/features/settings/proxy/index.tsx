import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { PaginationState } from '@tanstack/react-table'
import {
  fetchDeleteProxy,
  fetchGetDefaultProxy,
  fetchListProxies,
  fetchSetDefaultProxy,
  fetchUpdateProxy,
  queryKeys,
} from '@/api'
import { PlusIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { QueryState } from '@/components/shared'
import { SettingsSection } from '../components/settings-section'
import { buildProxyColumns } from './components/proxy-columns'
import { ProxyFormDialog } from './components/proxy-form-dialog'

/** 代理池：平台默认代理、出口条目维护与启用状态 */
export function SettingsProxy() {
  const proxiesQuery = useQuery({
    queryKey: queryKeys.proxies.list(),
    queryFn: fetchListProxies,
    staleTime: 15_000,
  })
  const defaultProxyQuery = useQuery({
    queryKey: queryKeys.proxies.default(),
    queryFn: fetchGetDefaultProxy,
    staleTime: 15_000,
  })

  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 10,
  })
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Proxy.ProxyItem | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Proxy.ProxyItem | null>(
    null
  )
  const [deleting, setDeleting] = useState(false)
  const [toggleBusyId, setToggleBusyId] = useState<string | null>(null)
  const [defaultBusyId, setDefaultBusyId] = useState<string | null>(null)
  const [clearingDefault, setClearingDefault] = useState(false)

  const proxies = useMemo(
    () => proxiesQuery.data?.proxies ?? [],
    [proxiesQuery.data]
  )
  const defaultProxy = defaultProxyQuery.data
  const defaultProxyId = defaultProxy?.id ?? ''

  const pageCount = Math.max(1, Math.ceil(proxies.length / pagination.pageSize))
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = useMemo(
    () =>
      proxies.slice(
        safePageIndex * pagination.pageSize,
        (safePageIndex + 1) * pagination.pageSize
      ),
    [proxies, safePageIndex, pagination.pageSize]
  )

  const isLoading = proxiesQuery.isLoading || defaultProxyQuery.isLoading
  const isFetching = proxiesQuery.isFetching || defaultProxyQuery.isFetching

  async function refresh() {
    await Promise.all([proxiesQuery.refetch(), defaultProxyQuery.refetch()])
  }

  async function toggle(proxy: Api.Proxy.ProxyItem, enabled: boolean) {
    setToggleBusyId(proxy.id)
    try {
      await fetchUpdateProxy(proxy.id, {
        name: proxy.name,
        url: proxy.url,
        note: proxy.note,
        enabled,
      })
      if (!enabled && proxy.id === defaultProxyId) {
        toast.warning('平台默认代理已停用：未显式选择代理的项目将直连出站')
      } else {
        toast.success(enabled ? '代理已启用' : '代理已停用')
      }
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换代理状态失败'))
    } finally {
      setToggleBusyId(null)
    }
  }

  async function setDefault(proxy: Api.Proxy.ProxyItem) {
    setDefaultBusyId(proxy.id)
    try {
      await fetchSetDefaultProxy(proxy.id)
      toast.success(`已将「${proxy.name || proxy.url}」设为平台默认代理`)
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '设置默认代理失败'))
    } finally {
      setDefaultBusyId(null)
    }
  }

  async function clearDefault() {
    setClearingDefault(true)
    try {
      await fetchSetDefaultProxy('')
      toast.success('已清除默认代理')
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '清除默认代理失败'))
    } finally {
      setClearingDefault(false)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteProxy(deleteTarget.id)
      toast.success(`已删除代理「${deleteTarget.name || deleteTarget.url}」`)
      setDeleteTarget(null)
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除代理失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns = buildProxyColumns({
    defaultProxyId,
    toggleBusyId,
    defaultBusyId,
    onSetDefault: (proxy) => void setDefault(proxy),
    onToggle: (proxy, enabled) => void toggle(proxy, enabled),
    onEdit: (proxy) => {
      setEditing(proxy)
      setFormOpen(true)
    },
    onDelete: setDeleteTarget,
  })

  return (
    <SettingsSection
      title='代理池'
      description='支持 http / https / socks5 出口。项目未显式选择代理时使用平台默认；选择「直连」表示显式直连。修改对之后启动的扫描生效。'
      actions={
        <>
          <Button
            type='button'
            size='sm'
            onClick={() => {
              setEditing(null)
              setFormOpen(true)
            }}
          >
            <PlusIcon />
            新增代理
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void refresh()}
            disabled={isFetching}
          >
            <RotateCwIcon className={isFetching ? 'animate-spin' : ''} />
            刷新
          </Button>
        </>
      }
    >
      <QueryState
        isLoading={isLoading}
        isError={proxiesQuery.isError || defaultProxyQuery.isError}
        error={proxiesQuery.error ?? defaultProxyQuery.error}
        onRetry={() => void refresh()}
      >
        <div className='flex flex-col gap-3'>
          <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-2'>
            <div className='flex min-w-0 flex-wrap items-center gap-2'>
              <span className='text-xs text-muted-foreground'>平台默认</span>
              {defaultProxy?.id ? (
                <>
                  <Badge variant='secondary'>
                    {defaultProxy.name || '默认代理'}
                  </Badge>
                  <span
                    className='max-w-full min-w-0 truncate font-mono text-xs text-muted-foreground'
                    title={defaultProxy.url}
                  >
                    {defaultProxy.url}
                  </span>
                </>
              ) : (
                <span className='text-xs text-muted-foreground'>
                  未设置 · 项目未选择代理时直连出站
                </span>
              )}
            </div>
            {defaultProxy?.id ? (
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => void clearDefault()}
                disabled={clearingDefault}
              >
                {clearingDefault ? '清除中…' : '清除默认'}
              </Button>
            ) : null}
          </div>

          <ServerDataTable
            caption='代理池列表'
            columns={columns}
            data={paged}
            total={proxies.length}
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
            isLoading={proxiesQuery.isLoading}
            isFetching={proxiesQuery.isFetching}
            emptyMessage='暂无代理，点击右上角「新增代理」'
            getRowId={(row) => row.id}
          />
        </div>
      </QueryState>

      <ProxyFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditing(null)
        }}
        proxy={editing}
        onSaved={refresh}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除代理'
        desc={
          deleteTarget
            ? `删除代理「${
                deleteTarget.name || deleteTarget.url
              }」？仍被项目引用时会删除失败。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />
    </SettingsSection>
  )
}
