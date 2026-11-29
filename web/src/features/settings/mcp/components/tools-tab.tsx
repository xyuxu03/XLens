import { useMemo, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { fetchSetMCPToolEnabled, queryKeys } from '@/api'
import { RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { QueryState } from '@/components/shared'
import { useMCPPolicy } from '../query'

type ToggleVariables = { name: string; enabled: boolean }

type ToolColumnContext = {
  pendingName: string | null
  onToggle: (tool: Api.MCP.ToolPolicy, enabled: boolean) => void
}

function buildColumns(
  context: ToolColumnContext
): ColumnDef<Api.MCP.ToolPolicy>[] {
  return [
    {
      id: 'name',
      header: '工具',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-col gap-0.5'>
          <span className='font-mono text-xs font-medium break-all'>
            {row.original.name}
          </span>
          <span className='text-xs text-muted-foreground'>
            {row.original.mutating ? '可变更数据' : '只读'} · 默认
            {row.original.default_enabled ? '启用' : '停用'}
          </span>
        </div>
      ),
      meta: { className: 'min-w-44' },
    },
    {
      id: 'read_only',
      header: '类型',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant={row.original.read_only ? 'secondary' : 'default'}>
          {row.original.read_only ? '读' : '写'}
        </Badge>
      ),
      meta: { className: 'w-16' },
    },
    {
      id: 'description',
      header: '说明',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-md truncate text-xs text-muted-foreground'
          title={row.original.description}
        >
          {row.original.description}
        </span>
      ),
      meta: { className: 'min-w-56 max-w-md' },
    },
    {
      id: 'enabled',
      header: '启用',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex items-center gap-2'>
          <Switch
            checked={row.original.enabled}
            disabled={
              context.pendingName !== null &&
              context.pendingName === row.original.name
            }
            onCheckedChange={(enabled) =>
              context.onToggle(row.original, enabled)
            }
            aria-label={`${row.original.enabled ? '停用' : '启用'}工具 ${row.original.name}`}
          />
          <span className='text-xs whitespace-nowrap text-muted-foreground'>
            {row.original.enabled ? '已启用' : '已停用'}
          </span>
        </div>
      ),
      meta: { className: 'w-28' },
    },
  ]
}

/** 工具策略：按工具开启/关闭 MCP 能力，切换为乐观更新，失败回滚 */
export function ToolsTab() {
  const policyQuery = useMCPPolicy()
  const queryClient = useQueryClient()

  const [search, setSearch] = useState('')
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })

  const tools = useMemo(() => policyQuery.data?.tools ?? [], [policyQuery.data])

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    if (!keyword) return tools
    return tools.filter((tool) =>
      `${tool.name} ${tool.description}`.toLowerCase().includes(keyword)
    )
  }, [tools, search])

  const pageCount = Math.max(
    1,
    Math.ceil(filtered.length / pagination.pageSize)
  )
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = filtered.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )
  const enabledCount = tools.filter((tool) => tool.enabled).length

  const toggleMutation = useMutation({
    mutationFn: ({ name, enabled }: ToggleVariables) =>
      fetchSetMCPToolEnabled(name, enabled),
    onMutate: async ({ name, enabled }) => {
      await queryClient.cancelQueries({ queryKey: queryKeys.mcp.policy() })
      const previous = queryClient.getQueryData<Api.MCP.PolicyConfig>(
        queryKeys.mcp.policy()
      )
      if (previous) {
        queryClient.setQueryData<Api.MCP.PolicyConfig>(queryKeys.mcp.policy(), {
          ...previous,
          tools: previous.tools.map((tool) =>
            tool.name === name ? { ...tool, enabled } : tool
          ),
        })
      }
      return { previous }
    },
    onError: (error, _variables, context) => {
      if (context?.previous) {
        queryClient.setQueryData(queryKeys.mcp.policy(), context.previous)
      }
      toast.error(getErrorMessage(error, '切换工具状态失败'))
    },
    onSuccess: (_result, variables) => {
      toast.success(
        variables.enabled
          ? `已启用工具 ${variables.name}`
          : `已停用工具 ${variables.name}`
      )
    },
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.mcp.policy() })
    },
  })

  const columns = buildColumns({
    pendingName: toggleMutation.isPending
      ? (toggleMutation.variables?.name ?? null)
      : null,
    onToggle: (tool, enabled) =>
      toggleMutation.mutate({ name: tool.name, enabled }),
  })

  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            setPagination((prev) => ({ ...prev, pageIndex: 0 }))
          }}
          placeholder='搜索工具名称 / 说明'
          aria-label='搜索工具'
          className='h-9 w-full max-w-72'
        />
        <Badge variant='secondary'>{filtered.length} 个工具</Badge>
        <Badge variant='outline' className='text-success'>
          {enabledCount} 个启用
        </Badge>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='ms-auto'
          onClick={() => void policyQuery.refetch()}
          disabled={policyQuery.isFetching}
        >
          <RotateCwIcon
            className={policyQuery.isFetching ? 'animate-spin' : ''}
            aria-hidden='true'
          />
          刷新
        </Button>
      </div>

      {policyQuery.data && !policyQuery.data.persistent ? (
        <p className='text-xs text-muted-foreground'>
          当前部署未持久化工具开关，进程重启后会恢复为工具默认状态。
        </p>
      ) : null}

      <QueryState
        isLoading={policyQuery.isLoading}
        isError={policyQuery.isError}
        error={policyQuery.error}
        onRetry={() => void policyQuery.refetch()}
      >
        <ServerDataTable
          caption='MCP 工具策略列表'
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
          isLoading={policyQuery.isLoading}
          isFetching={policyQuery.isFetching}
          error={policyQuery.error instanceof Error ? policyQuery.error : null}
          onRetry={() => void policyQuery.refetch()}
          emptyMessage={
            search ? '没有匹配的工具' : '工具目录为空：后端未注册任何 MCP 工具'
          }
          getRowId={(row) => row.name}
        />
      </QueryState>

      <p className='text-xs text-muted-foreground'>
        停用工具后，已签发的 Token 也会立即失去该工具权限。
      </p>
    </div>
  )
}
