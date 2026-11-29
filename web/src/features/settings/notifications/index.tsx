import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  fetchDeleteChannel,
  fetchListChannels,
  fetchNotifyEvents,
  fetchTestChannel,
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
import { buildChannelColumns } from './components/channel-columns'
import { ChannelFormDialog } from './components/channel-form-dialog'
import { EVENT_LABELS, KIND_LABELS } from './utils'

/** 通知渠道：Webhook / 飞书 / 钉钉 / WPS / Server酱 / Telegram */
export function SettingsNotifications() {
  const channelsQuery = useQuery({
    queryKey: queryKeys.notifications.channels(),
    queryFn: () => fetchListChannels(),
    staleTime: 15_000,
  })
  const eventsQuery = useQuery({
    queryKey: queryKeys.notifications.events(),
    queryFn: fetchNotifyEvents,
    staleTime: 300_000,
  })

  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Notify.Channel | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Notify.Channel | null>(
    null
  )
  const [deleting, setDeleting] = useState(false)
  const [testingId, setTestingId] = useState<string | null>(null)

  const channels = useMemo(() => channelsQuery.data ?? [], [channelsQuery.data])

  const eventOptions = useMemo(() => {
    const remote = eventsQuery.data?.events ?? []
    return Array.from(new Set([...Object.keys(EVENT_LABELS), ...remote]))
  }, [eventsQuery.data])

  const kindOptions = useMemo(() => {
    const remote = eventsQuery.data?.kinds ?? []
    return Array.from(new Set([...Object.keys(KIND_LABELS), ...remote]))
  }, [eventsQuery.data])

  const enabledCount = channels.filter((channel) => channel.enabled).length
  const pageCount = Math.max(
    1,
    Math.ceil(channels.length / pagination.pageSize)
  )
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = channels.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )

  function refresh() {
    void channelsQuery.refetch()
    void eventsQuery.refetch()
  }

  function openCreate() {
    setEditing(null)
    setFormOpen(true)
  }

  function openEdit(channel: Api.Notify.Channel) {
    setEditing(channel)
    setFormOpen(true)
  }

  async function testChannel(channel: Api.Notify.Channel) {
    setTestingId(channel.id)
    try {
      await fetchTestChannel(channel.id)
      toast.success('测试消息已发送')
    } catch (error) {
      toast.error(getErrorMessage(error, '测试消息发送失败，请检查渠道配置'))
    } finally {
      setTestingId(null)
    }
  }

  async function removeChannel() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteChannel(deleteTarget.id)
      toast.success('渠道已删除')
      setDeleteTarget(null)
      await channelsQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除通知渠道失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns = buildChannelColumns({
    testingId,
    onTest: (channel) => void testChannel(channel),
    onEdit: openEdit,
    onDelete: setDeleteTarget,
  })

  return (
    <div className='flex flex-col gap-4'>
      <SettingsSection
        title='通知渠道'
        description='扫描完成、新增资产、发现漏洞与情报监控新结果可推送到 Webhook、飞书、钉钉、WPS、Server酱、Telegram。'
        actions={
          <>
            <Button type='button' size='sm' onClick={openCreate}>
              <PlusIcon />
              新建渠道
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={refresh}
              disabled={channelsQuery.isFetching}
            >
              <RotateCwIcon
                className={channelsQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
            <span className='flex items-center gap-2'>
              <Badge variant='secondary'>{channels.length} 个渠道</Badge>
              <Badge variant='outline'>{enabledCount} 个已启用</Badge>
            </span>
          </>
        }
      >
        <QueryState
          isLoading={channelsQuery.isLoading}
          isError={channelsQuery.isError}
          error={channelsQuery.error}
          onRetry={refresh}
        >
          <ServerDataTable
            caption='通知渠道列表'
            columns={columns}
            data={paged}
            total={channels.length}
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
            isLoading={channelsQuery.isLoading}
            isFetching={channelsQuery.isFetching}
            emptyMessage='还没有通知渠道，点击右上角新建'
            getRowId={(row) => row.id}
          />
        </QueryState>
      </SettingsSection>

      <ChannelFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditing(null)
        }}
        channel={editing}
        kindOptions={kindOptions}
        eventOptions={eventOptions}
        onSaved={() => void channelsQuery.refetch()}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除通知渠道'
        desc='确认删除该渠道？'
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void removeChannel()}
      />
    </div>
  )
}
