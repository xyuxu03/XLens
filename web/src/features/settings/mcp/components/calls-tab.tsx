import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef, PaginationState } from '@tanstack/react-table'
import { fetchAuditLogs, queryKeys } from '@/api'
import { DownloadIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { downloadCsv } from '@/lib/csv'
import { formatDateTime, formatFromNow } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import {
  DetailSheet,
  EvidenceViewer,
  KeyValueList,
  QueryState,
} from '@/components/shared'
import { useMCPPolicy } from '../query'
import {
  CALL_RANGE_OPTIONS,
  EMPTY_CALL_FILTERS,
  MCP_CALL_ACTION,
  MCP_EXPORT_LIMIT,
  collectCallLogs,
  outcomeMeta,
  parseCallDetail,
  rangeSince,
  type CallFilters,
  type CallRange,
} from '../utils'

const ALL = '__all__'

const ACTOR_KIND_LABELS: Record<string, string> = {
  user: '用户',
  agent: 'Agent',
  system: '系统',
}

/** 调用日志：按工具 / 调用方 / 时间范围筛选 mcp_tool_call 审计记录 */
export function CallsTab() {
  const policyQuery = useMCPPolicy()

  const [filters, setFilters] = useState<CallFilters>(EMPTY_CALL_FILTERS)
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [detail, setDetail] = useState<Api.Audit.LogEntry | null>(null)
  const [exporting, setExporting] = useState(false)

  const [actorText, setActorText] = useState(filters.actor)
  const [prevActor, setPrevActor] = useState(filters.actor)
  if (filters.actor !== prevActor) {
    setPrevActor(filters.actor)
    setActorText(filters.actor)
  }

  useEffect(() => {
    if (actorText === filters.actor) return
    const timer = setTimeout(() => {
      setFilters((prev) => ({ ...prev, actor: actorText }))
      setPagination((prev) => ({ ...prev, pageIndex: 0 }))
    }, 350)
    return () => clearTimeout(timer)
  }, [actorText, filters.actor])

  const params: Api.Audit.ListParams = useMemo(
    () => ({
      action: MCP_CALL_ACTION,
      actor: filters.actor.trim() || undefined,
      object_id: filters.tool || undefined,
      since: rangeSince(filters.range),
      limit: pagination.pageSize,
      offset: pagination.pageIndex * pagination.pageSize,
    }),
    [filters.actor, filters.tool, filters.range, pagination]
  )

  const callsQuery = useQuery({
    queryKey: queryKeys.audit.list(params),
    queryFn: () => fetchAuditLogs(params),
    placeholderData: (previous) => previous,
    staleTime: 10_000,
  })

  const entries = callsQuery.data?.items ?? []
  const total = callsQuery.data?.total ?? 0
  const tools = policyQuery.data?.tools ?? []
  const hasFilters = Boolean(
    filters.tool || filters.actor || filters.range !== 'all'
  )

  function updateFilters(patch: Partial<CallFilters>) {
    setFilters((prev) => ({ ...prev, ...patch }))
    setPagination((prev) => ({ ...prev, pageIndex: 0 }))
  }

  function resetFilters() {
    setFilters(EMPTY_CALL_FILTERS)
    setPrevActor(EMPTY_CALL_FILTERS.actor)
    setActorText(EMPTY_CALL_FILTERS.actor)
    setPagination((prev) => ({ ...prev, pageIndex: 0 }))
  }

  async function exportCalls() {
    setExporting(true)
    try {
      const rows = await collectCallLogs(
        { ...params, offset: 0 },
        fetchAuditLogs
      )
      if (!rows.length) {
        toast.info('当前筛选条件下没有可导出的调用记录')
        return
      }
      downloadCsv(`mcp-calls-${new Date().toISOString().slice(0, 10)}.csv`, [
        [
          '时间',
          '调用方',
          '调用方类型',
          '工具',
          '结果',
          '耗时(ms)',
          'Transport',
          'Project',
          'Session',
          '原因',
          '参数摘要',
        ],
        ...rows.map((entry) => {
          const call = parseCallDetail(entry.detail)
          return [
            formatDateTime(entry.created_at),
            entry.actor,
            ACTOR_KIND_LABELS[entry.actor_kind] ?? entry.actor_kind,
            entry.object_id ?? '',
            outcomeMeta(call?.outcome).label,
            call?.duration_ms ?? '',
            call?.transport ?? '',
            call?.project_id ?? '',
            call?.session_id ?? '',
            call?.reason ?? '',
            call?.params_sha256 ?? '',
          ]
        }),
      ])
      toast.success(`已导出 ${rows.length} 条调用记录`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出调用记录失败'))
    } finally {
      setExporting(false)
    }
  }

  const columns: ColumnDef<Api.Audit.LogEntry>[] = useMemo(
    () => [
      {
        id: 'created_at',
        header: '时间',
        enableSorting: false,
        cell: ({ row }) => (
          <span
            className='text-xs whitespace-nowrap'
            title={formatDateTime(row.original.created_at)}
          >
            {formatFromNow(row.original.created_at)}
          </span>
        ),
        meta: { className: 'w-28' },
      },
      {
        id: 'actor',
        header: '调用方',
        enableSorting: false,
        cell: ({ row }) => (
          <div className='flex flex-col items-start gap-0.5'>
            <span
              className='max-w-40 truncate font-medium'
              title={row.original.actor}
            >
              {row.original.actor}
            </span>
            <Badge variant='outline' className='text-[10px]'>
              {ACTOR_KIND_LABELS[row.original.actor_kind] ??
                row.original.actor_kind}
            </Badge>
          </div>
        ),
        meta: { className: 'min-w-32' },
      },
      {
        id: 'tool',
        header: '工具',
        enableSorting: false,
        cell: ({ row }) => (
          <span
            className='block max-w-56 truncate font-mono text-xs'
            title={row.original.object_id ?? ''}
          >
            {row.original.object_id || '—'}
          </span>
        ),
        meta: { className: 'min-w-40' },
      },
      {
        id: 'outcome',
        header: '结果',
        enableSorting: false,
        cell: ({ row }) => {
          const meta = outcomeMeta(
            parseCallDetail(row.original.detail)?.outcome
          )
          return (
            <Badge
              variant={meta.variant}
              className={cn('w-fit', meta.className)}
            >
              {meta.label}
            </Badge>
          )
        },
        meta: { className: 'w-20' },
      },
      {
        id: 'duration',
        header: '耗时',
        enableSorting: false,
        cell: ({ row }) => {
          const duration = parseCallDetail(row.original.detail)?.duration_ms
          return (
            <span className='font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums'>
              {duration == null ? '—' : `${duration} ms`}
            </span>
          )
        },
        meta: { className: 'hidden w-24 sm:table-cell' },
      },
      {
        id: 'transport',
        header: 'Transport',
        enableSorting: false,
        cell: ({ row }) => {
          const transport = parseCallDetail(row.original.detail)?.transport
          return (
            <span className='block max-w-28 truncate font-mono text-xs text-muted-foreground'>
              {transport || '—'}
            </span>
          )
        },
        meta: { className: 'hidden w-28 md:table-cell' },
      },
      {
        id: 'project',
        header: 'Project',
        enableSorting: false,
        cell: ({ row }) => {
          const projectId = parseCallDetail(row.original.detail)?.project_id
          return (
            <span
              className='block max-w-40 truncate font-mono text-xs text-muted-foreground'
              title={projectId ?? ''}
            >
              {projectId || '—'}
            </span>
          )
        },
        meta: { className: 'hidden min-w-32 lg:table-cell' },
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

  const detailCall = detail ? parseCallDetail(detail.detail) : null

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-end gap-2'>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='mcp-calls-tool' className='text-xs'>
            工具
          </Label>
          <Select
            value={filters.tool || ALL}
            onValueChange={(value) =>
              updateFilters({ tool: value === ALL ? '' : value })
            }
          >
            <SelectTrigger
              id='mcp-calls-tool'
              size='sm'
              className='w-48'
              aria-label='按工具筛选'
            >
              <SelectValue placeholder='全部工具' />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>全部工具</SelectItem>
              {tools.map((tool) => (
                <SelectItem key={tool.name} value={tool.name}>
                  {tool.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className='flex flex-col gap-1'>
          <Label htmlFor='mcp-calls-actor' className='text-xs'>
            调用方
          </Label>
          <Input
            id='mcp-calls-actor'
            value={actorText}
            onChange={(event) => setActorText(event.target.value)}
            placeholder='Token 名称 / 用户名'
            aria-label='按调用方筛选'
            className='h-9 w-44'
          />
        </div>

        <div className='flex flex-col gap-1'>
          <Label htmlFor='mcp-calls-range' className='text-xs'>
            时间范围
          </Label>
          <Select
            value={filters.range}
            onValueChange={(value) =>
              updateFilters({ range: value as CallRange })
            }
          >
            <SelectTrigger
              id='mcp-calls-range'
              size='sm'
              className='w-36'
              aria-label='按时间范围筛选'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {CALL_RANGE_OPTIONS.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        {hasFilters ? (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={resetFilters}
          >
            重置
          </Button>
        ) : null}

        <div className='ms-auto flex flex-wrap items-center gap-2'>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void exportCalls()}
            disabled={exporting || total === 0}
            title={`最多导出 ${MCP_EXPORT_LIMIT.toLocaleString('zh-CN')} 条`}
          >
            <DownloadIcon />
            {exporting ? '导出中…' : '导出 CSV'}
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void callsQuery.refetch()}
            disabled={callsQuery.isFetching}
          >
            <RotateCwIcon
              className={callsQuery.isFetching ? 'animate-spin' : ''}
              aria-hidden='true'
            />
            刷新
          </Button>
        </div>
      </div>

      <p className='text-xs text-muted-foreground'>
        记录来自审计日志（action=mcp_tool_call）；调用参数仅保留 SHA-256
        摘要，不落盘原始内容。
      </p>

      <QueryState
        isLoading={callsQuery.isLoading}
        isError={callsQuery.isError}
        error={callsQuery.error}
        onRetry={() => void callsQuery.refetch()}
      >
        <ServerDataTable
          caption='MCP 调用日志'
          columns={columns}
          data={entries}
          total={total}
          pagination={pagination}
          onPaginationChange={setPagination}
          pageSizes={[10, 20, 50]}
          isLoading={callsQuery.isLoading}
          isFetching={callsQuery.isFetching}
          error={callsQuery.error instanceof Error ? callsQuery.error : null}
          onRetry={() => void callsQuery.refetch()}
          emptyMessage={
            hasFilters
              ? '当前筛选条件下没有 MCP 调用记录'
              : '暂无 MCP 调用记录：AI 客户端调用工具后会在此留下审计记录'
          }
          getRowId={(row) => row.id}
        />
      </QueryState>

      <DetailSheet
        open={detail !== null}
        onOpenChange={(open) => {
          if (!open) setDetail(null)
        }}
        title='MCP 调用详情'
        description={
          detail
            ? `${formatDateTime(detail.created_at)} · ${
                detail.object_id ?? '未知工具'
              }`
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
                { id: 'actor', label: '调用方', value: detail.actor },
                {
                  id: 'actor_kind',
                  label: '调用方类型',
                  value:
                    ACTOR_KIND_LABELS[detail.actor_kind] ?? detail.actor_kind,
                },
                {
                  id: 'tool',
                  label: '工具',
                  value: (
                    <span className='font-mono text-xs'>
                      {detail.object_id || '—'}
                    </span>
                  ),
                },
                {
                  id: 'outcome',
                  label: '结果',
                  value: outcomeMeta(detailCall?.outcome).label,
                },
                {
                  id: 'duration',
                  label: '耗时',
                  value:
                    detailCall?.duration_ms == null
                      ? '—'
                      : `${detailCall.duration_ms} ms`,
                },
                {
                  id: 'transport',
                  label: 'Transport',
                  value: detailCall?.transport || '—',
                },
                {
                  id: 'project',
                  label: 'Project',
                  value: detailCall?.project_id || '—',
                },
                {
                  id: 'session',
                  label: 'Session',
                  value: detailCall?.session_id || '—',
                },
                {
                  id: 'reason',
                  label: '原因',
                  value: detailCall?.reason || '—',
                },
                {
                  id: 'params',
                  label: '参数摘要（SHA-256）',
                  value: (
                    <span className='font-mono text-xs break-all'>
                      {detailCall?.params_sha256 || '—'}
                    </span>
                  ),
                },
                { id: 'ip', label: '来源 IP', value: detail.ip || '—' },
              ]}
            />

            <section className='flex flex-col gap-2'>
              <h3 className='text-sm font-medium'>audit detail JSON</h3>
              <EvidenceViewer
                data={detailCall ?? (detail.detail || '—')}
                title='MCP 调用详情'
                defaultCollapsed={false}
              />
            </section>
          </div>
        ) : null}
      </DetailSheet>
    </div>
  )
}
