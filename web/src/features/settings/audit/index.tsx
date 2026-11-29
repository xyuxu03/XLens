import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { deleteAuditLogs, fetchAuditLogs, queryKeys } from '@/api'
import { RotateCwIcon, Trash2Icon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import {
  BulkActionBar,
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
  QueryState,
} from '@/components/shared'
import { SettingsSection } from '../components/settings-section'

const route = getRouteApi('/_authenticated/settings/audit')
const ALL = '__all__'

const ACTION_META: Record<
  string,
  {
    label: string
    variant: 'default' | 'secondary' | 'destructive' | 'outline'
  }
> = {
  login_success: { label: '登录成功', variant: 'secondary' },
  login_failed: { label: '登录失败', variant: 'destructive' },
  registered: { label: '注册账号', variant: 'secondary' },
  user_created: { label: '创建账号', variant: 'secondary' },
  user_updated: { label: '更新账号', variant: 'outline' },
  mcp_token_issued: { label: '签发 MCP Token', variant: 'secondary' },
  mcp_token_revoked: { label: '吊销 MCP Token', variant: 'outline' },
  mcp_tokens_toggled: { label: '开关 MCP 服务', variant: 'outline' },
  project_scope_updated: { label: '修改项目范围', variant: 'outline' },
  project_egress_updated: { label: '修改出网策略', variant: 'outline' },
  project_auth_updated: { label: '修改项目认证', variant: 'outline' },
  project_created: { label: '创建项目', variant: 'secondary' },
  project_deleted: { label: '删除项目', variant: 'destructive' },
  scan_created: { label: '创建扫描', variant: 'secondary' },
  scan_deleted: { label: '删除扫描', variant: 'destructive' },
  channel_created: { label: '创建通知渠道', variant: 'secondary' },
  channel_updated: { label: '更新通知渠道', variant: 'outline' },
  channel_deleted: { label: '删除通知渠道', variant: 'destructive' },
  proxy_created: { label: '新增代理', variant: 'secondary' },
  proxy_updated: { label: '更新代理', variant: 'outline' },
  proxy_deleted: { label: '删除代理', variant: 'destructive' },
  proxy_default_updated: { label: '设置默认代理', variant: 'outline' },
  capture_updated: { label: '修改流量捕获', variant: 'outline' },
  ai_config_updated: { label: '更新 AI 配置', variant: 'outline' },
  scan_runtime_config_updated: {
    label: '更新扫描设置',
    variant: 'outline',
  },
  cdn_rule_created: { label: '创建 CDN 规则', variant: 'secondary' },
  cdn_rule_updated: { label: '更新 CDN 规则', variant: 'outline' },
  cdn_rule_deleted: { label: '删除 CDN 规则', variant: 'destructive' },
  audit_logs_deleted: { label: '删除审计日志', variant: 'destructive' },
  mcp_tool_call: { label: 'MCP 工具调用', variant: 'outline' },
}

const ACTION_OPTIONS = Object.entries(ACTION_META).map(([value, meta]) => ({
  value,
  label: meta.label,
}))

const ACTOR_KIND_META: Record<
  string,
  { label: string; variant: 'default' | 'secondary' | 'outline' }
> = {
  user: { label: '用户', variant: 'secondary' },
  agent: { label: 'Agent', variant: 'default' },
  system: { label: '系统', variant: 'outline' },
}

function toDateTimeLocal(iso?: string) {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(
    date.getDate()
  )}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function fromDateTimeLocal(value: string) {
  if (!value) return undefined
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return undefined
  return date.toISOString()
}

/** 审计日志：操作者、动作、时间窗口筛选与批量删除 */
export function SettingsAudit() {
  const search = route.useSearch()
  const navigate = route.useNavigate()

  const action = search.action ?? ''
  const actor = search.actor ?? ''
  const since = search.since ?? ''
  const until = search.until ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 20

  const [actorText, setActorText] = useState(actor)
  const [prevActor, setPrevActor] = useState(actor)
  if (actor !== prevActor) {
    setPrevActor(actor)
    setActorText(actor)
  }

  useEffect(() => {
    if (actorText === actor) return
    const timer = setTimeout(() => {
      void navigate({
        to: '/settings/audit',
        search: {
          action,
          actor: actorText,
          since,
          until,
          page: 1,
          pageSize,
        },
        replace: true,
      })
    }, 350)
    return () => clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [actorText, actor])

  const params: Api.Audit.ListParams = {
    action: action || undefined,
    actor: actor || undefined,
    since: since || undefined,
    until: until || undefined,
    limit: pageSize,
    offset: (page - 1) * pageSize,
  }

  const auditQuery = useQuery({
    queryKey: queryKeys.audit.list(params),
    queryFn: () => fetchAuditLogs(params),
    placeholderData: (previous) => previous,
    staleTime: 10_000,
  })

  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [detail, setDetail] = useState<Api.Audit.LogEntry | null>(null)

  const entries = auditQuery.data?.items ?? []
  const total = auditQuery.data?.total ?? 0
  const selected = entries.filter((entry) => rowSelection[entry.id])
  const hasFilters = Boolean(action || actor || since || until)

  function setSearch(patch: Partial<typeof search>) {
    void navigate({
      to: '/settings/audit',
      search: {
        action,
        actor,
        since,
        until,
        page,
        pageSize,
        ...patch,
      },
      replace: true,
    })
  }

  async function removeSelected() {
    if (!selected.length) return
    setDeleting(true)
    try {
      const result = await deleteAuditLogs(selected.map((entry) => entry.id))
      toast.success(`已删除 ${result.deleted ?? selected.length} 条审计日志`)
      setRowSelection({})
      setDeleteOpen(false)
      if (entries.length === selected.length && page > 1) {
        setSearch({ page: page - 1 })
      } else {
        await auditQuery.refetch()
      }
    } catch (error) {
      toast.error(getErrorMessage(error, '删除审计日志失败'))
    } finally {
      setDeleting(false)
    }
  }

  const columns: ColumnDef<Api.Audit.LogEntry>[] = useMemo(
    () => [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={
              table.getIsAllPageRowsSelected() ||
              (table.getIsSomePageRowsSelected() && 'indeterminate')
            }
            onCheckedChange={(value) =>
              table.toggleAllPageRowsSelected(!!value)
            }
            aria-label='全选本页'
            className='translate-y-0.5'
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(!!value)}
            aria-label={`选择审计日志 ${row.original.id}`}
            className='translate-y-0.5'
          />
        ),
        enableSorting: false,
        enableHiding: false,
      },
      {
        id: 'created_at',
        header: '时间',
        enableSorting: false,
        cell: ({ row }) => (
          <span className='text-xs whitespace-nowrap'>
            {formatDateTime(row.original.created_at)}
          </span>
        ),
        meta: { className: 'w-36' },
      },
      {
        id: 'actor',
        header: '操作者',
        enableSorting: false,
        cell: ({ row }) => (
          <div className='flex items-center gap-1.5'>
            <span className='font-medium'>{row.original.actor}</span>
            <Badge
              variant={
                ACTOR_KIND_META[row.original.actor_kind]?.variant ?? 'outline'
              }
              className='text-xs'
            >
              {ACTOR_KIND_META[row.original.actor_kind]?.label ??
                row.original.actor_kind}
            </Badge>
          </div>
        ),
        meta: { className: 'min-w-36' },
      },
      {
        id: 'action',
        header: '动作',
        enableSorting: false,
        cell: ({ row }) => {
          const meta = ACTION_META[row.original.action]
          return (
            <Badge variant={meta?.variant ?? 'outline'} className='text-xs'>
              {meta?.label ?? row.original.action}
            </Badge>
          )
        },
        meta: { className: 'w-32' },
      },
      {
        id: 'object',
        header: '对象',
        enableSorting: false,
        cell: ({ row }) => {
          const { object_type: objectType, object_id: objectId } = row.original
          if (!objectType)
            return <span className='text-muted-foreground'>—</span>
          const shortId =
            objectId && objectId.length > 18
              ? `${objectId.slice(0, 8)}…`
              : objectId
          return (
            <span
              className='block max-w-48 truncate font-mono text-xs'
              title={`${objectType}:${objectId ?? ''}`}
            >
              {objectType}:{shortId}
            </span>
          )
        },
        meta: { className: 'hidden min-w-40 md:table-cell' },
      },
      {
        id: 'detail',
        header: '详情',
        enableSorting: false,
        cell: ({ row }) => (
          <span
            className='block max-w-80 truncate text-xs text-muted-foreground'
            title={row.original.detail || undefined}
          >
            {row.original.detail || '—'}
          </span>
        ),
        meta: { className: 'hidden min-w-52 xl:table-cell' },
      },
      {
        id: 'ip',
        header: '来源 IP',
        enableSorting: false,
        cell: ({ row }) => (
          <span className='font-mono text-xs'>{row.original.ip || '—'}</span>
        ),
        meta: { className: 'hidden w-28 xl:table-cell' },
      },
      {
        id: 'actions',
        header: () => <span className='sr-only'>操作</span>,
        enableSorting: false,
        enableHiding: false,
        cell: ({ row }) => (
          <div className='text-end'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='h-8 px-1'
              onClick={() => setDetail(row.original)}
            >
              详情
            </Button>
          </div>
        ),
        meta: { className: 'w-16' },
      },
    ],
    []
  )

  return (
    <div className='flex flex-col gap-4'>
      <SettingsSection
        title='审计日志'
        description='登录、配置变更与扫描操作记录；仅系统管理员可查看与删除。'
        actions={
          <>
            <Button
              type='button'
              variant='destructive'
              size='sm'
              disabled={!selected.length || deleting}
              onClick={() => setDeleteOpen(true)}
            >
              <Trash2Icon />
              删除选中{selected.length ? ` (${selected.length})` : ''}
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void auditQuery.refetch()}
              disabled={auditQuery.isFetching}
            >
              <RotateCwIcon
                className={auditQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      >
        <div className='flex flex-wrap items-end gap-2'>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='audit-action' className='text-xs'>
              动作
            </Label>
            <Select
              value={action || ALL}
              onValueChange={(value) =>
                setSearch({ action: value === ALL ? '' : value, page: 1 })
              }
            >
              <SelectTrigger
                id='audit-action'
                size='sm'
                className='w-48'
                aria-label='按动作筛选'
              >
                <SelectValue placeholder='全部动作' />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>全部动作</SelectItem>
                {ACTION_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className='flex flex-col gap-1'>
            <Label htmlFor='audit-actor' className='text-xs'>
              操作者
            </Label>
            <Input
              id='audit-actor'
              value={actorText}
              onChange={(event) => setActorText(event.target.value)}
              placeholder='操作者'
              aria-label='按操作者筛选'
              className='h-9 w-44'
            />
          </div>

          <div className='flex flex-col gap-1'>
            <Label htmlFor='audit-since' className='text-xs'>
              开始时间
            </Label>
            <Input
              id='audit-since'
              type='datetime-local'
              value={toDateTimeLocal(since)}
              onChange={(event) =>
                setSearch({
                  since: fromDateTimeLocal(event.target.value) ?? '',
                  page: 1,
                })
              }
              className='h-9 w-52'
            />
          </div>

          <div className='flex flex-col gap-1'>
            <Label htmlFor='audit-until' className='text-xs'>
              结束时间
            </Label>
            <Input
              id='audit-until'
              type='datetime-local'
              value={toDateTimeLocal(until)}
              onChange={(event) =>
                setSearch({
                  until: fromDateTimeLocal(event.target.value) ?? '',
                  page: 1,
                })
              }
              className='h-9 w-52'
            />
          </div>

          {hasFilters ? (
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() =>
                setSearch({
                  action: '',
                  actor: '',
                  since: '',
                  until: '',
                  page: 1,
                })
              }
            >
              重置
            </Button>
          ) : null}
        </div>

        <QueryState
          isLoading={auditQuery.isLoading}
          isError={auditQuery.isError}
          error={auditQuery.error}
          onRetry={() => void auditQuery.refetch()}
        >
          <ServerDataTable
            caption='审计日志列表'
            columns={columns}
            data={entries}
            total={total}
            pagination={{ pageIndex: page - 1, pageSize }}
            onPaginationChange={(updater) => {
              const next =
                typeof updater === 'function'
                  ? updater({ pageIndex: page - 1, pageSize })
                  : updater
              setSearch({
                page: Math.max(1, next.pageIndex + 1),
                pageSize: next.pageSize,
              })
            }}
            isLoading={auditQuery.isLoading}
            isFetching={auditQuery.isFetching}
            emptyMessage={
              hasFilters ? '当前筛选条件下没有审计日志' : '暂无审计日志'
            }
            getRowId={(row) => row.id}
            rowSelection={rowSelection}
            onRowSelectionChange={setRowSelection}
            bulkActions={
              <BulkActionBar
                selectedCount={selected.length}
                onClearSelection={() => setRowSelection({})}
                notice={`当前选择仅覆盖已加载的行（共 ${total} 条）`}
              >
                <Button
                  type='button'
                  variant='destructive'
                  size='sm'
                  disabled={deleting}
                  onClick={() => setDeleteOpen(true)}
                >
                  批量删除
                </Button>
              </BulkActionBar>
            }
          />
        </QueryState>
      </SettingsSection>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title='删除审计日志'
        desc={`确认删除选中的 ${selected.length} 条审计日志？此操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void removeSelected()}
      />

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title='审计日志详情'
        description={
          detail
            ? `${formatDateTime(detail.created_at)} · ${detail.action}`
            : undefined
        }
        width='xl'
      >
        {detail ? (
          <div className='flex flex-col gap-5'>
            <KeyValueList
              columns={2}
              items={[
                {
                  id: 'time',
                  label: '时间',
                  value: formatDateTime(detail.created_at),
                },
                { id: 'actor', label: '操作者', value: detail.actor },
                {
                  id: 'actor_kind',
                  label: '操作者类型',
                  value:
                    ACTOR_KIND_META[detail.actor_kind]?.label ??
                    detail.actor_kind,
                },
                {
                  id: 'action',
                  label: '动作',
                  value: ACTION_META[detail.action]?.label ?? detail.action,
                },
                {
                  id: 'object',
                  label: '对象',
                  value: detail.object_type
                    ? `${detail.object_type}:${detail.object_id ?? ''}`
                    : '—',
                },
                { id: 'ip', label: '来源 IP', value: detail.ip || '—' },
                {
                  id: 'detail',
                  label: '详情',
                  value: (
                    <span className='break-all'>{detail.detail || '—'}</span>
                  ),
                },
              ]}
            />
            <section className='flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>原始记录</h3>
              <EvidenceViewer data={detail} title='审计日志' />
            </section>
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
