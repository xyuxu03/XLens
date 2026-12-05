import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import {
  fetchAddDictionaryEntries,
  fetchDeleteDictionaryEntries,
  fetchExportDictionary,
  fetchResetDictionary,
  importDictionary,
  queryKeys,
} from '@/api'
import {
  AlertCircleIcon,
  DownloadIcon,
  LoaderCircleIcon,
  PlusIcon,
  RotateCcwIcon,
  UploadIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { DetailSheet } from '@/components/shared'
import { useDictionaryEntries, useDictionaries } from '../query'
import { saveBlob } from '../utils'

type DictionariesTabProps = {
  canWrite: boolean
}

/** 字典详情（Panel）分页档位，默认 20。 */
const PAGE_SIZES = [20, 50, 100]

const fmt = (value: number) => value.toLocaleString('zh-CN')

function kindLabel(kind?: Api.Rules.DictionaryEntryKind): string {
  if (kind === 'username') return '用户名'
  if (kind === 'password') return '密码'
  return '词条'
}

export function DictionariesTab({ canWrite }: DictionariesTabProps) {
  const dictsQuery = useDictionaries()
  const dicts = dictsQuery.data?.items ?? []
  const [activeName, setActiveName] = useState<string | null>(null)
  // 由名字实时推导，写操作 invalidate 后详情内计数同步刷新。
  const active = dicts.find((item) => item.name === activeName) ?? null

  return (
    <div className='flex flex-col gap-3'>
      {dictsQuery.error ? (
        <Alert variant='destructive'>
          <AlertCircleIcon className='size-4' />
          <AlertTitle>字典加载失败</AlertTitle>
          <AlertDescription className='flex flex-wrap items-center justify-between gap-3'>
            <span>
              {dictsQuery.error instanceof Error && dictsQuery.error.message
                ? dictsQuery.error.message
                : '请检查网络连接后重试。'}
            </span>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => void dictsQuery.refetch()}
            >
              重试
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      {dictsQuery.isLoading ? (
        <div className='grid gap-3 md:grid-cols-2 xl:grid-cols-3'>
          {Array.from({ length: 4 }, (_, index) => (
            <Card key={index} className='gap-3 py-4'>
              <CardHeader className='gap-2 px-4'>
                <Skeleton className='h-5 w-32' />
                <Skeleton className='h-4 w-full max-w-56' />
              </CardHeader>
              <CardContent className='px-4'>
                <Skeleton className='h-4 w-24' />
              </CardContent>
            </Card>
          ))}
        </div>
      ) : dicts.length ? (
        <div className='grid gap-3 md:grid-cols-2 xl:grid-cols-3'>
          {dicts.map((dict) => (
            <Card
              key={dict.name}
              role='button'
              tabIndex={0}
              onClick={() => setActiveName(dict.name)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' || event.key === ' ') {
                  event.preventDefault()
                  setActiveName(dict.name)
                }
              }}
              className='cursor-pointer gap-3 py-4 transition-colors outline-none hover:border-primary/40 hover:bg-muted/40 focus-visible:ring-[3px] focus-visible:ring-ring/50'
            >
              <CardHeader className='px-4'>
                <CardTitle className='flex items-center gap-2 text-base'>
                  <span className='truncate'>{dict.title}</span>
                  {dict.modified ? (
                    <Badge variant='secondary' className='shrink-0 text-xs'>
                      已修改
                    </Badge>
                  ) : null}
                </CardTitle>
                <CardDescription className='line-clamp-2'>
                  {dict.description}
                </CardDescription>
                <CardAction>
                  <Badge
                    variant='outline'
                    className='shrink-0 font-mono text-xs tabular-nums'
                  >
                    {fmt(dict.entries)} 条
                  </Badge>
                </CardAction>
              </CardHeader>
              <CardContent className='px-4 text-sm text-muted-foreground'>
                {dict.kind === 'credential' ? (
                  <span className='tabular-nums'>
                    用户名 {fmt(dict.usernames ?? 0)} / 密码{' '}
                    {fmt(dict.passwords ?? 0)}
                  </span>
                ) : (
                  <span>共 {fmt(dict.entries)} 条词条</span>
                )}
              </CardContent>
            </Card>
          ))}
        </div>
      ) : (
        <p className='rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground'>
          暂无字典
        </p>
      )}

      <DictionaryDetailSheet
        open={active !== null}
        dict={active}
        canWrite={canWrite}
        onOpenChange={(open) => {
          if (!open) setActiveName(null)
        }}
      />
    </div>
  )
}

type DictionaryDetailSheetProps = {
  open: boolean
  dict: Api.Rules.Dictionary | null
  canWrite: boolean
  onOpenChange: (open: boolean) => void
}

/** 字典详情侧滑：entry 单列表；credential 内 用户名/密码 两组切换。 */
function DictionaryDetailSheet({
  open,
  dict,
  canWrite,
  onOpenChange,
}: DictionaryDetailSheetProps) {
  return (
    <DetailSheet
      open={open}
      onOpenChange={onOpenChange}
      title={dict ? `字典详情 · ${dict.title}` : '字典详情'}
      description={dict?.description}
      width='2xl'
    >
      {dict ? (
        <div className='flex flex-col gap-3'>
          <div className='flex flex-wrap items-center gap-2'>
            <Badge variant='outline' className='font-mono text-xs tabular-nums'>
              共 {fmt(dict.entries)} 条
            </Badge>
            {dict.kind === 'credential' ? (
              <>
                <Badge variant='secondary' className='text-xs tabular-nums'>
                  用户名 {fmt(dict.usernames ?? 0)}
                </Badge>
                <Badge variant='secondary' className='text-xs tabular-nums'>
                  密码 {fmt(dict.passwords ?? 0)}
                </Badge>
              </>
            ) : null}
            {dict.modified ? (
              <Badge variant='secondary' className='text-xs'>
                已修改
              </Badge>
            ) : null}
          </div>

          {dict.kind === 'credential' ? (
            <Tabs defaultValue='username' className='gap-3'>
              <TabsList>
                <TabsTrigger value='username'>
                  用户名（{fmt(dict.usernames ?? 0)}）
                </TabsTrigger>
                <TabsTrigger value='password'>
                  密码（{fmt(dict.passwords ?? 0)}）
                </TabsTrigger>
              </TabsList>
              <TabsContent value='username' className='mt-0'>
                <DictionaryEntriesPanel
                  key={`${dict.name}-username`}
                  dict={dict}
                  kind='username'
                  canWrite={canWrite}
                />
              </TabsContent>
              <TabsContent value='password' className='mt-0'>
                <DictionaryEntriesPanel
                  key={`${dict.name}-password`}
                  dict={dict}
                  kind='password'
                  canWrite={canWrite}
                />
              </TabsContent>
            </Tabs>
          ) : (
            <DictionaryEntriesPanel
              key={dict.name}
              dict={dict}
              canWrite={canWrite}
            />
          )}
        </div>
      ) : null}
    </DetailSheet>
  )
}

type DictionaryEntriesPanelProps = {
  dict: Api.Rules.Dictionary
  /** credential 字典的分组；entry 字典不传。 */
  kind?: Api.Rules.DictionaryEntryKind
  canWrite: boolean
}

/** 单个字典（或 credential 字典单组）的搜索 / 表格 / 写操作。 */
function DictionaryEntriesPanel({
  dict,
  kind,
  canWrite,
}: DictionaryEntriesPanelProps) {
  const queryClient = useQueryClient()
  const [searchText, setSearchText] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(20)
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [appendOpen, setAppendOpen] = useState(false)
  const [appendText, setAppendText] = useState('')
  const [adding, setAdding] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [resetOpen, setResetOpen] = useState(false)
  const [resetting, setResetting] = useState(false)
  const [deleteTarget, setDeleteTarget] =
    useState<Api.Rules.DictionaryEntry | null>(null)
  const [deleting, setDeleting] = useState(false)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const timer = setTimeout(() => {
      setSearch(searchText)
      setPage(0)
    }, 300)
    return () => clearTimeout(timer)
  }, [searchText])

  const params = useMemo(
    () => ({
      name: dict.name,
      kind,
      search: search.trim() || undefined,
      offset: page * pageSize,
      limit: pageSize,
    }),
    [dict.name, kind, search, page, pageSize]
  )
  const entriesQuery = useDictionaryEntries(params)
  const rows = entriesQuery.data?.items ?? []
  const total = entriesQuery.data?.total ?? 0
  const selected = rows.filter((row) => rowSelection[String(row.id)])

  async function invalidate() {
    await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
  }

  async function append() {
    const values = appendText
      .split(/\r?\n/)
      .map((line) => line.trim())
      .filter(Boolean)
    if (!values.length) {
      toast.error('请至少输入一条词条')
      return
    }
    setAdding(true)
    try {
      const result = await fetchAddDictionaryEntries({
        name: dict.name,
        kind,
        values,
      })
      toast.success(`已追加 ${result.added} 条，跳过重复 ${result.skipped} 条`)
      setAppendOpen(false)
      setAppendText('')
      await invalidate()
    } catch (error) {
      toast.error(getErrorMessage(error, '追加词条失败'))
    } finally {
      setAdding(false)
    }
  }

  async function upload(file: File) {
    setUploading(true)
    try {
      const result = await importDictionary(dict.name, file, kind)
      toast.success(`已导入 ${result.added} 条，跳过重复 ${result.skipped} 条`)
      await invalidate()
    } catch (error) {
      toast.error(getErrorMessage(error, '上传字典失败'))
    } finally {
      setUploading(false)
    }
  }

  async function exportDict() {
    setExporting(true)
    try {
      const blob = await fetchExportDictionary(dict.name, kind)
      saveBlob(blob, `${dict.name}${kind ? `-${kind}` : ''}.txt`)
      toast.success('字典已导出')
    } catch (error) {
      toast.error(getErrorMessage(error, '导出字典失败'))
    } finally {
      setExporting(false)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      const result = await fetchDeleteDictionaryEntries(dict.name, [
        deleteTarget.id,
      ])
      toast.success(`已删除 ${result.deleted} 条词条`)
      setDeleteTarget(null)
      setRowSelection({})
      await invalidate()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除词条失败'))
    } finally {
      setDeleting(false)
    }
  }

  async function removeSelected() {
    const ids = selected.map((row) => row.id)
    if (!ids.length) return
    try {
      const result = await fetchDeleteDictionaryEntries(dict.name, ids)
      toast.success(`已删除 ${result.deleted} 条词条`)
      setRowSelection({})
      await invalidate()
    } catch (error) {
      toast.error(getErrorMessage(error, '批量删除失败'))
    }
  }

  async function reset() {
    setResetting(true)
    try {
      const result = await fetchResetDictionary(dict.name)
      toast.success(`已重置为默认，当前共 ${fmt(result.entries)} 条词条`)
      setResetOpen(false)
      setRowSelection({})
      await invalidate()
    } catch (error) {
      toast.error(getErrorMessage(error, '重置字典失败'))
    } finally {
      setResetting(false)
    }
  }

  const columns: ColumnDef<Api.Rules.DictionaryEntry>[] = [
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
                aria-label={`选择词条 ${row.original.value}`}
              />
            ),
            enableSorting: false,
            enableHiding: false,
            meta: { className: 'w-10' },
          } satisfies ColumnDef<Api.Rules.DictionaryEntry>,
        ]
      : []),
    {
      id: 'index',
      header: '#',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='font-mono text-xs text-muted-foreground tabular-nums'>
          {page * pageSize + row.index + 1}
        </span>
      ),
      meta: { className: 'w-16' },
    },
    {
      id: 'value',
      header: kindLabel(kind),
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-80 truncate font-mono text-sm'
          title={row.original.value}
        >
          {row.original.value}
        </span>
      ),
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) =>
        canWrite ? (
          <div className='flex items-center justify-end'>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='h-8 px-1 text-destructive'
              onClick={() => setDeleteTarget(row.original)}
            >
              删除
            </Button>
          </div>
        ) : null,
      meta: { className: 'w-20' },
    },
  ]

  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={searchText}
          onChange={(event) => setSearchText(event.target.value)}
          placeholder={`搜索${kindLabel(kind)}`}
          aria-label={`搜索${kindLabel(kind)}`}
          className='h-9 w-full max-w-56'
        />
        {canWrite && selected.length ? (
          <Button
            type='button'
            variant='destructive'
            size='sm'
            onClick={() => void removeSelected()}
          >
            删除选中（{selected.length}）
          </Button>
        ) : null}

        <div className='ms-auto flex flex-wrap items-center gap-2'>
          {canWrite ? (
            <>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setAppendOpen(true)}
              >
                <PlusIcon />
                追加
              </Button>
              <input
                ref={fileRef}
                type='file'
                accept='.txt,text/plain'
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
                {uploading ? (
                  <LoaderCircleIcon className='animate-spin' />
                ) : (
                  <UploadIcon />
                )}
                上传 TXT
              </Button>
              <Button
                type='button'
                variant='outline'
                size='sm'
                onClick={() => setResetOpen(true)}
              >
                <RotateCcwIcon />
                重置为默认
              </Button>
            </>
          ) : null}
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void exportDict()}
            disabled={exporting}
          >
            {exporting ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <DownloadIcon />
            )}
            导出
          </Button>
        </div>
      </div>

      <ServerDataTable
        caption={`${dict.title} · ${kindLabel(kind)}列表`}
        columns={columns}
        data={rows}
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
        pageSizes={PAGE_SIZES}
        isLoading={entriesQuery.isLoading}
        isFetching={entriesQuery.isFetching}
        error={entriesQuery.error instanceof Error ? entriesQuery.error : null}
        onRetry={() => void entriesQuery.refetch()}
        emptyMessage={
          search.trim()
            ? '没有匹配的词条'
            : `字典为空${canWrite ? '，可追加词条或上传 TXT' : ''}`
        }
        getRowId={(row) => String(row.id)}
        rowSelection={canWrite ? rowSelection : undefined}
        onRowSelectionChange={canWrite ? setRowSelection : undefined}
      />

      <Dialog
        open={appendOpen}
        onOpenChange={(open) => {
          setAppendOpen(open)
          if (!open) setAppendText('')
        }}
      >
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>追加{kindLabel(kind)}</DialogTitle>
            <DialogDescription>
              每行一条{kindLabel(kind)}，追加到「{dict.title}
              」，重复词条自动跳过。
            </DialogDescription>
          </DialogHeader>
          <Textarea
            rows={10}
            value={appendText}
            onChange={(event) => setAppendText(event.target.value)}
            className='font-mono text-xs'
            spellCheck={false}
            aria-label={`追加${kindLabel(kind)}`}
            placeholder={`每行一条${kindLabel(kind)}…`}
          />
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => setAppendOpen(false)}
              disabled={adding}
            >
              取消
            </Button>
            <Button
              type='button'
              onClick={() => void append()}
              disabled={adding || !appendText.trim()}
            >
              {adding ? (
                <LoaderCircleIcon className='animate-spin' />
              ) : (
                <PlusIcon />
              )}
              追加
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title={`删除${kindLabel(kind)}`}
        desc={
          deleteTarget
            ? `确认删除${kindLabel(kind)}「${deleteTarget.value}」？`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />

      <ConfirmDialog
        open={resetOpen}
        onOpenChange={setResetOpen}
        title='重置为默认'
        desc={`确认将「${dict.title}」恢复为内置默认内容？所有自定义修改将丢失。`}
        confirmText='重置'
        destructive
        isLoading={resetting}
        handleConfirm={() => void reset()}
      />
    </div>
  )
}
