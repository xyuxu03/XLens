import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import {
  fetchDeleteNucleiTemplate,
  fetchDownloadNucleiTemplate,
  fetchExportNucleiTemplates,
  fetchNucleiTemplates,
  fetchSetNucleiTemplateEnabled,
  queryKeys,
  uploadNucleiTemplates,
} from '@/api'
import {
  CloudDownloadIcon,
  DownloadIcon,
  MoreHorizontalIcon,
  PlusIcon,
  RefreshCwIcon,
  UploadIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { SeverityBadge } from '@/components/shared'
import {
  useNucleiStats,
  useRuleProjects,
  useSyncStatus,
  useTemplates,
} from '../query'
import {
  SEVERITY_LABELS,
  SEVERITY_ORDER,
  TEMPLATE_SCOPE_OPTIONS,
  TEMPLATE_STATUS_OPTIONS,
  templateFilename,
  saveBlob,
} from '../utils'
import { TemplateDryRunDialog } from './template-dryrun-dialog'
import { TemplateSourceSheet } from './template-source-sheet'
import { TemplateSyncDialog } from './template-sync-dialog'

const ALL = '__all__'

type TemplatesTabProps = {
  canWrite: boolean
}

export function TemplatesTab({ canWrite }: TemplatesTabProps) {
  const queryClient = useQueryClient()
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(20)
  const [searchText, setSearchText] = useState('')
  const [search, setSearch] = useState('')
  const [severity, setSeverity] = useState('')
  const [scope, setScope] = useState('')
  const [status, setStatus] = useState('')
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [sourceOpen, setSourceOpen] = useState(false)
  const [sourceTemplate, setSourceTemplate] =
    useState<Api.Rules.Template | null>(null)
  const [syncOpen, setSyncOpen] = useState(false)
  const [dryRunTemplate, setDryRunTemplate] =
    useState<Api.Rules.Template | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Api.Rules.Template | null>(
    null
  )
  const [busyPath, setBusyPath] = useState<string | null>(null)
  const [uploading, setUploading] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(searchText)
      setPage(0)
    }, 350)
    return () => clearTimeout(timer)
  }, [searchText])

  const params = useMemo<Api.Rules.TemplateQuery>(
    () => ({
      search: search.trim() || undefined,
      severity: severity || undefined,
      scope: (scope || undefined) as 'community' | 'custom' | undefined,
      enabled: (status || undefined) as '0' | '1' | undefined,
      include_disabled: '1',
      limit: pageSize,
      offset: page * pageSize,
    }),
    [search, severity, scope, status, pageSize, page]
  )

  const templatesQuery = useTemplates(params)
  const statsQuery = useNucleiStats()
  const syncQuery = useSyncStatus()
  const projectsQuery = useRuleProjects()

  const templates = templatesQuery.data?.items ?? []
  const total = templatesQuery.data?.total ?? 0
  const stats = statsQuery.data
  const syncStatus = syncQuery.data
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])

  const selected = templates.filter((template) => rowSelection[template.path])

  async function refresh() {
    setRowSelection({})
    await Promise.all([templatesQuery.refetch(), statsQuery.refetch()])
  }

  async function rebuildIndex() {
    try {
      await fetchNucleiTemplates({ refresh: '1', limit: 1 })
      toast.success('模板索引已刷新')
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '刷新索引失败'))
    }
  }

  async function upload(file: File) {
    setUploading(true)
    try {
      const result = await uploadNucleiTemplates(file)
      toast.success(
        `已写入 ${result.extracted} 个模板，当前启用 ${result.total} 个`
      )
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '上传模板失败'))
    } finally {
      setUploading(false)
    }
  }

  async function toggle(template: Api.Rules.Template) {
    setBusyPath(template.path)
    try {
      await fetchSetNucleiTemplateEnabled(template.path, !template.enabled)
      toast.success(template.enabled ? '模板已移出扫描目录' : '模板已恢复')
      await refresh()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换模板状态失败'))
    } finally {
      setBusyPath(null)
    }
  }

  async function download(template: Api.Rules.Template) {
    try {
      const blob = await fetchDownloadNucleiTemplate(template.path)
      saveBlob(blob, templateFilename(template.path, template.id))
    } catch (error) {
      toast.error(getErrorMessage(error, '下载模板失败'))
    }
  }

  async function exportSelected() {
    if (!selected.length) return
    setExporting(true)
    try {
      const blob = await fetchExportNucleiTemplates(
        selected.map((template) => template.path)
      )
      saveBlob(blob, 'xlens-nuclei-templates.zip')
      setRowSelection({})
      toast.success(`已导出 ${selected.length} 个模板`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出模板失败'))
    } finally {
      setExporting(false)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteNucleiTemplate(deleteTarget.path)
      toast.success('模板已删除')
      setDeleteTarget(null)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '删除模板失败'))
    } finally {
      setDeleting(false)
    }
  }

  function openCreate() {
    setSourceTemplate(null)
    setSourceOpen(true)
  }

  function openSource(template: Api.Rules.Template) {
    setSourceTemplate(template)
    setSourceOpen(true)
  }

  const columns: ColumnDef<Api.Rules.Template>[] = [
    ...(canWrite
      ? [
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
              />
            ),
            cell: ({ row }) => (
              <Checkbox
                checked={row.getIsSelected()}
                onCheckedChange={(value) => row.toggleSelected(!!value)}
                aria-label={`选择模板 ${row.original.id}`}
              />
            ),
            enableSorting: false,
            enableHiding: false,
            meta: { className: 'w-10' },
          } satisfies ColumnDef<Api.Rules.Template>,
        ]
      : []),
    {
      id: 'id',
      header: '模板 ID',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          onClick={() => openSource(row.original)}
          className='block max-w-64 truncate text-start font-mono text-xs text-primary hover:underline'
          title={row.original.id}
        >
          {row.original.id}
        </button>
      ),
    },
    {
      id: 'name',
      header: '漏洞名称',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-72 truncate text-sm'
          title={row.original.name}
        >
          {row.original.name}
        </span>
      ),
    },
    {
      id: 'severity',
      header: '严重度',
      enableSorting: false,
      cell: ({ row }) => <SeverityBadge severity={row.original.severity} />,
      meta: { className: 'w-24' },
    },
    {
      id: 'tags',
      header: '标签',
      enableSorting: false,
      cell: ({ row }) => {
        const tags = row.original.tags ?? []
        if (!tags.length)
          return <span className='text-muted-foreground'>—</span>
        return (
          <div className='flex max-w-40 gap-1 overflow-hidden'>
            {tags.slice(0, 3).map((tag) => (
              <Badge
                key={tag}
                variant='secondary'
                className='font-mono text-xs font-normal'
              >
                {tag}
              </Badge>
            ))}
          </div>
        )
      },
      meta: { className: 'hidden lg:table-cell' },
    },
    {
      id: 'origin',
      header: '来源',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant='outline' className='text-xs'>
          {row.original.origin === 'custom' ? '自建' : '官方'}
        </Badge>
      ),
      meta: { className: 'hidden w-20 sm:table-cell' },
    },
    {
      id: 'enabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge
          variant='outline'
          className={
            row.original.enabled
              ? 'border-success/25 bg-success/10 text-xs text-success'
              : 'bg-muted text-xs text-muted-foreground'
          }
        >
          {row.original.enabled ? '启用' : '禁用'}
        </Badge>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) => {
        const template = row.original
        return (
          <div className='flex items-center justify-end gap-1'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='h-8 px-1'
              onClick={() => openSource(template)}
            >
              {canWrite && template.managed ? '编辑' : '源码'}
            </Button>
            {canWrite && template.enabled ? (
              <Button
                type='button'
                variant='ghost'
                size='sm'
                className='h-8 px-1'
                onClick={() => setDryRunTemplate(template)}
              >
                DryRun
              </Button>
            ) : null}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  className='size-8'
                  aria-label={`更多模板操作：${template.id}`}
                  disabled={busyPath === template.path}
                >
                  <MoreHorizontalIcon />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end' className='w-32'>
                <DropdownMenuItem onSelect={() => void download(template)}>
                  <DownloadIcon />
                  下载
                </DropdownMenuItem>
                {canWrite && template.managed ? (
                  <>
                    <DropdownMenuItem onSelect={() => void toggle(template)}>
                      {template.enabled ? '禁用' : '启用'}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      variant='destructive'
                      onSelect={() => setDeleteTarget(template)}
                    >
                      删除
                    </DropdownMenuItem>
                  </>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )
      },
      meta: { className: 'w-40' },
    },
  ]

  return (
    <div className='flex flex-col gap-3'>
      {syncStatus?.running ? (
        <Alert>
          <CloudDownloadIcon className='animate-pulse' />
          <AlertTitle>模板正在后台同步</AlertTitle>
          <AlertDescription>
            已提取 {syncStatus.extracted} / {syncStatus.total}{' '}
            个模板；可以切换界面或刷新页面。
          </AlertDescription>
        </Alert>
      ) : syncStatus?.status === 'failed' ? (
        <Alert variant='destructive'>
          <AlertTitle>上次同步失败</AlertTitle>
          <AlertDescription>
            {syncStatus.error || '请更换同步源后重试。'}
          </AlertDescription>
        </Alert>
      ) : null}

      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={searchText}
          onChange={(event) => setSearchText(event.target.value)}
          placeholder='搜索模板 ID / 名称'
          aria-label='搜索模板'
          className='h-9 w-full max-w-64'
        />
        <Select
          value={severity || ALL}
          onValueChange={(value) => {
            setSeverity(value === ALL ? '' : value)
            setPage(0)
          }}
        >
          <SelectTrigger size='sm' className='w-32' aria-label='按严重度筛选'>
            <SelectValue placeholder='严重度' />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>全部严重度</SelectItem>
            {SEVERITY_ORDER.map((item) => (
              <SelectItem key={item} value={item}>
                {SEVERITY_LABELS[item]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={scope || ALL}
          onValueChange={(value) => {
            setScope(value === ALL ? '' : value)
            setPage(0)
          }}
        >
          <SelectTrigger size='sm' className='w-28' aria-label='按来源筛选'>
            <SelectValue placeholder='来源' />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>全部来源</SelectItem>
            {TEMPLATE_SCOPE_OPTIONS.filter((option) => option.value).map(
              (option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              )
            )}
          </SelectContent>
        </Select>
        <Select
          value={status || ALL}
          onValueChange={(value) => {
            setStatus(value === ALL ? '' : value)
            setPage(0)
          }}
        >
          <SelectTrigger size='sm' className='w-28' aria-label='按状态筛选'>
            <SelectValue placeholder='状态' />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>全部状态</SelectItem>
            {TEMPLATE_STATUS_OPTIONS.filter((option) => option.value).map(
              (option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              )
            )}
          </SelectContent>
        </Select>

        <div className='ms-auto flex flex-wrap items-center gap-2'>
          {selected.length ? (
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void exportSelected()}
              disabled={exporting}
            >
              <DownloadIcon />
              导出选中（{selected.length}）
            </Button>
          ) : null}
          {canWrite ? (
            <>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setSyncOpen(true)}
              >
                <CloudDownloadIcon />
                同步模板
              </Button>
              <input
                ref={fileRef}
                type='file'
                accept='.zip,.yaml,.yml'
                className='hidden'
                onChange={(event) => {
                  const file = event.target.files?.[0]
                  if (file) void upload(file)
                  event.target.value = ''
                }}
              />
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => fileRef.current?.click()}
                disabled={uploading}
              >
                <UploadIcon />
                上传模板
              </Button>
              <Button type='button' size='sm' onClick={openCreate}>
                <PlusIcon />
                新建模板
              </Button>
            </>
          ) : null}
          <Button
            type='button'
            variant='ghost'
            size='sm'
            onClick={() => void rebuildIndex()}
            disabled={templatesQuery.isFetching}
          >
            <RefreshCwIcon
              className={templatesQuery.isFetching ? 'animate-spin' : ''}
            />
            刷新索引
          </Button>
        </div>
      </div>

      <ServerDataTable
        caption='Nuclei 漏洞模板'
        columns={columns}
        data={templates}
        total={total}
        pagination={{ pageIndex: page, pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex: page, pageSize })
              : updater
          setPage(next.pageIndex)
          setPageSize(next.pageSize)
        }}
        pageSizes={[20, 50, 100]}
        isLoading={templatesQuery.isLoading}
        isFetching={templatesQuery.isFetching}
        error={
          templatesQuery.error instanceof Error ? templatesQuery.error : null
        }
        onRetry={() => void templatesQuery.refetch()}
        emptyMessage='没有匹配的模板，可同步或上传 Nuclei 模板'
        getRowId={(row) => row.path}
        rowSelection={canWrite ? rowSelection : undefined}
        onRowSelectionChange={canWrite ? setRowSelection : undefined}
      />

      <TemplateSourceSheet
        open={sourceOpen}
        onOpenChange={setSourceOpen}
        template={sourceTemplate}
        canWrite={canWrite}
      />
      <TemplateSyncDialog
        open={syncOpen}
        onOpenChange={setSyncOpen}
        status={syncStatus}
      />
      <TemplateDryRunDialog
        open={dryRunTemplate !== null}
        onOpenChange={(open) => {
          if (!open) setDryRunTemplate(null)
        }}
        template={dryRunTemplate}
        projects={projects}
      />
      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除模板'
        desc={
          deleteTarget
            ? `确认删除模板「${deleteTarget.name || deleteTarget.id}」？`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />

      <span className='sr-only'>
        当前共 {stats?.total ?? 0} 个启用模板，{stats?.disabled ?? 0} 个禁用
      </span>
    </div>
  )
}
