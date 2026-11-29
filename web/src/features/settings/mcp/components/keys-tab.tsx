import { useMemo, useState } from 'react'
import type { ColumnDef } from '@tanstack/react-table'
import { fetchDeleteMCPToken } from '@/api'
import { PlusIcon, RotateCwIcon, Trash2Icon } from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime, formatFromNow } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { QueryState } from '@/components/shared'
import { useMCPConfig, useMCPPolicy, useMCPTokens } from '../query'
import {
  TOKEN_STATUS_META,
  tokenStatus,
  tokenToolsLabel,
  type TokenStatus,
} from '../utils'
import { TokenCreatedDialog } from './token-created-dialog'
import { TokenIssueDialog } from './token-issue-dialog'
import { TokenPolicyDialog } from './token-policy-dialog'

type KeysTabProps = {
  /** 通知父级记录本次会话签发的 Token（接入 Tab 展示 opencode 配置） */
  onIssued: (created: Api.MCP.TokenCreated) => void
}

type TokenColumnContext = {
  onEditPolicy: (token: Api.MCP.TokenRow) => void
  onRevoke: (token: Api.MCP.TokenRow) => void
}

function statusBadge(status: TokenStatus) {
  const meta = TOKEN_STATUS_META[status]
  return (
    <Badge variant={meta.variant} className={cn('w-fit', meta.className)}>
      {meta.label}
    </Badge>
  )
}

function buildColumns(
  context: TokenColumnContext
): ColumnDef<Api.MCP.TokenRow>[] {
  return [
    {
      id: 'select',
      header: ({ table }) => (
        <Checkbox
          checked={
            table.getIsAllPageRowsSelected() ||
            (table.getIsSomePageRowsSelected() && 'indeterminate')
          }
          onCheckedChange={(value) => table.toggleAllPageRowsSelected(!!value)}
          aria-label='全选本页'
          className='translate-y-0.5'
        />
      ),
      cell: ({ row }) => (
        <Checkbox
          checked={row.getIsSelected()}
          onCheckedChange={(value) => row.toggleSelected(!!value)}
          aria-label={`选择 Token ${row.original.name}`}
          className='translate-y-0.5'
        />
      ),
      enableSorting: false,
      enableHiding: false,
    },
    {
      id: 'name',
      header: '用途名称',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          className='flex max-w-64 min-w-0 flex-col text-start'
          onClick={() => context.onEditPolicy(row.original)}
          title={row.original.name}
        >
          <span className='truncate font-medium text-primary hover:underline'>
            {row.original.name}
          </span>
          <span className='truncate text-xs text-muted-foreground'>
            {tokenToolsLabel(row.original)}
          </span>
        </button>
      ),
      meta: { className: 'min-w-40' },
    },
    {
      id: 'created_at',
      header: '创建时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatDateTime(row.original.created_at)}
        </span>
      ),
      meta: { className: 'hidden w-40 md:table-cell' },
    },
    {
      id: 'last_used_at',
      header: '最近使用',
      enableSorting: false,
      cell: ({ row }) =>
        row.original.last_used_at ? (
          <span
            className='text-xs whitespace-nowrap text-muted-foreground'
            title={formatDateTime(row.original.last_used_at)}
          >
            {formatFromNow(row.original.last_used_at)}
          </span>
        ) : (
          <span className='text-xs whitespace-nowrap text-muted-foreground'>
            从未使用
          </span>
        ),
      meta: { className: 'hidden w-32 lg:table-cell' },
    },
    {
      id: 'status',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-col gap-0.5'>
          {statusBadge(tokenStatus(row.original))}
          <span className='text-xs whitespace-nowrap text-muted-foreground'>
            {row.original.expires_at
              ? `到期 ${formatDateTime(row.original.expires_at)}`
              : '长期有效'}
          </span>
        </div>
      ),
      meta: { className: 'w-36' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => (
        <div className='flex items-center justify-end gap-1'>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-8 px-1'
            onClick={() => context.onEditPolicy(row.original)}
          >
            权限
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-8 px-1 text-destructive'
            onClick={() => context.onRevoke(row.original)}
          >
            吊销
          </Button>
        </div>
      ),
      meta: { className: 'w-28' },
    },
  ]
}

/** 密钥管理：签发 Token、查看使用情况、调整权限与吊销 */
export function KeysTab({ onIssued }: KeysTabProps) {
  const tokensQuery = useMCPTokens()
  const configQuery = useMCPConfig()
  const policyQuery = useMCPPolicy()

  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [issueOpen, setIssueOpen] = useState(false)
  const [created, setCreated] = useState<Api.MCP.TokenCreated | null>(null)
  const [policyTarget, setPolicyTarget] = useState<Api.MCP.TokenRow | null>(
    null
  )
  const [revokeTarget, setRevokeTarget] = useState<Api.MCP.TokenRow | null>(
    null
  )
  const [revokeOpen, setRevokeOpen] = useState(false)
  const [revoking, setRevoking] = useState(false)

  const tokens = useMemo(() => tokensQuery.data ?? [], [tokensQuery.data])
  const tools = useMemo(() => policyQuery.data?.tools ?? [], [policyQuery.data])
  const tokenStore = configQuery.data?.token_store ?? false
  const storeKnown = !configQuery.isLoading && !configQuery.isError

  const pageCount = Math.max(1, Math.ceil(tokens.length / pagination.pageSize))
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = tokens.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )
  const selected = tokens.filter((token) => rowSelection[token.id])

  function refresh() {
    void tokensQuery.refetch()
  }

  async function revokeTokens(targets: Api.MCP.TokenRow[]) {
    if (!targets.length) return
    setRevoking(true)
    try {
      await Promise.all(targets.map((token) => fetchDeleteMCPToken(token.id)))
      toast.success(
        targets.length === 1
          ? `已吊销 Token「${targets[0].name}」`
          : `已吊销 ${targets.length} 个 Token`
      )
      setRowSelection({})
      setRevokeTarget(null)
      setRevokeOpen(false)
      await tokensQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '吊销 Token 失败'))
    } finally {
      setRevoking(false)
    }
  }

  const columns = buildColumns({
    onEditPolicy: setPolicyTarget,
    onRevoke: (token) => {
      setRevokeTarget(token)
      setRevokeOpen(true)
    },
  })

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <Button
          type='button'
          size='sm'
          onClick={() => setIssueOpen(true)}
          disabled={storeKnown && !tokenStore}
          title={
            storeKnown && !tokenStore
              ? '未配置 Token 存储，无法签发 Token'
              : undefined
          }
        >
          <PlusIcon />
          签发 Token
        </Button>
        <Button
          type='button'
          variant='destructive'
          size='sm'
          disabled={!selected.length || revoking}
          onClick={() => {
            setRevokeTarget(null)
            setRevokeOpen(true)
          }}
        >
          <Trash2Icon />
          批量吊销
          {selected.length ? ` (${selected.length})` : ''}
        </Button>
        {selected.length ? (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => setRowSelection({})}
          >
            取消选择
          </Button>
        ) : null}
        <Badge variant='secondary'>{tokens.length} 个 Token</Badge>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='ms-auto'
          onClick={refresh}
          disabled={tokensQuery.isFetching}
        >
          <RotateCwIcon
            className={tokensQuery.isFetching ? 'animate-spin' : ''}
            aria-hidden='true'
          />
          刷新
        </Button>
      </div>

      {storeKnown && !tokenStore ? (
        <p className='text-xs text-muted-foreground'>
          当前部署未配置文件化 Token 存储，无法签发或管理 Token。
        </p>
      ) : null}

      <QueryState
        isLoading={tokensQuery.isLoading}
        isError={tokensQuery.isError}
        error={tokensQuery.error}
        onRetry={refresh}
      >
        <ServerDataTable
          caption='MCP Token 列表'
          columns={columns}
          data={paged}
          total={tokens.length}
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
          isLoading={tokensQuery.isLoading}
          isFetching={tokensQuery.isFetching}
          error={tokensQuery.error instanceof Error ? tokensQuery.error : null}
          onRetry={refresh}
          emptyMessage={
            storeKnown && !tokenStore
              ? '未配置 Token 存储，暂无 Token'
              : '还没有签发 Token，点击「签发 Token」为 AI 客户端创建凭据'
          }
          getRowId={(row) => row.id}
          rowSelection={rowSelection}
          onRowSelectionChange={setRowSelection}
        />
      </QueryState>

      {selected.length ? (
        <p className='text-xs text-muted-foreground'>
          已选 {selected.length} 个 Token，批量吊销后立即失效且不可恢复。
        </p>
      ) : null}

      <TokenIssueDialog
        open={issueOpen}
        onOpenChange={setIssueOpen}
        tools={tools}
        onIssued={(issued) => {
          setCreated(issued)
          onIssued(issued)
          refresh()
        }}
      />

      <TokenCreatedDialog
        created={created}
        onOpenChange={(open) => {
          if (!open) setCreated(null)
        }}
      />

      <TokenPolicyDialog
        key={policyTarget?.id ?? 'mcp-policy-none'}
        token={policyTarget}
        tools={tools}
        onOpenChange={(open) => {
          if (!open) setPolicyTarget(null)
        }}
        onSaved={refresh}
      />

      <ConfirmDialog
        open={revokeOpen}
        onOpenChange={setRevokeOpen}
        title='吊销 MCP Token'
        desc={
          revokeTarget
            ? `确认吊销 Token「${revokeTarget.name}」？使用该 Token 的客户端将立即无法认证，且不可恢复。`
            : `确认吊销选中的 ${selected.length} 个 Token？使用这些 Token 的客户端将立即无法认证，且不可恢复。`
        }
        confirmText='吊销'
        destructive
        isLoading={revoking}
        handleConfirm={() =>
          void revokeTokens(revokeTarget ? [revokeTarget] : selected)
        }
      />
    </div>
  )
}
