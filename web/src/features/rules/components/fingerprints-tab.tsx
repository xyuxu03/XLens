import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { type ColumnDef } from '@tanstack/react-table'
import {
  fetchCreateFingerprint,
  fetchDeleteFingerprints,
  fetchExportFingerprints,
  fetchImportFingerprints,
  fetchUpdateFingerprint,
  queryKeys,
} from '@/api'
import {
  DownloadIcon,
  LoaderCircleIcon,
  PlusIcon,
  UploadIcon,
} from 'lucide-react'
import { toast } from 'sonner'
import { formatDateTime } from '@/lib/format'
import { getErrorMessage } from '@/lib/handle-server-error'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { useFingerprints } from '../query'
import { FINGERPRINT_FIELDS, fingerprintFieldLabel, saveBlob } from '../utils'

type FingerprintsTabProps = {
  canWrite: boolean
}

type FingerprintForm = {
  name: string
  field: Api.Rules.Fingerprint['field']
  pattern: string
  regex: boolean
}

const EMPTY_FORM: FingerprintForm = {
  name: '',
  field: 'body',
  pattern: '',
  regex: false,
}

export function FingerprintsTab({ canWrite }: FingerprintsTabProps) {
  const queryClient = useQueryClient()
  const [searchText, setSearchText] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(20)
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Rules.Fingerprint | null>(null)
  const [form, setForm] = useState<FingerprintForm>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [deleteTarget, setDeleteTarget] =
    useState<Api.Rules.Fingerprint | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)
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
      q: search.trim() || undefined,
      limit: pageSize,
      offset: page * pageSize,
    }),
    [search, pageSize, page]
  )
  const fingerprintsQuery = useFingerprints(params)
  const rows = fingerprintsQuery.data?.items ?? []
  const total = fingerprintsQuery.data?.total ?? 0
  const selected = rows.filter((row) => rowSelection[row.id])

  function patch(next: Partial<FingerprintForm>) {
    setForm((prev) => ({ ...prev, ...next }))
  }

  function openCreate() {
    setEditing(null)
    setForm(EMPTY_FORM)
    setFormOpen(true)
  }

  function openEdit(row: Api.Rules.Fingerprint) {
    setEditing(row)
    setForm({
      name: row.name,
      field: row.field,
      pattern: row.pattern,
      regex: row.regex,
    })
    setFormOpen(true)
  }

  async function save() {
    if (!form.name.trim() || !form.pattern.trim()) {
      toast.error('指纹名称和匹配规则不能为空')
      return
    }
    setSaving(true)
    try {
      if (editing) await fetchUpdateFingerprint(editing.id, { ...form })
      else await fetchCreateFingerprint({ ...form })
      toast.success('指纹已保存')
      setFormOpen(false)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '保存指纹失败'))
    } finally {
      setSaving(false)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteFingerprints([deleteTarget.id])
      toast.success('已删除 1 条指纹')
      setDeleteTarget(null)
      setRowSelection({})
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '删除指纹失败'))
    } finally {
      setDeleting(false)
    }
  }

  async function removeSelected() {
    const ids = selected.map((row) => row.id)
    if (!ids.length) return
    try {
      await fetchDeleteFingerprints(ids)
      toast.success(`已删除 ${ids.length} 条指纹`)
      setRowSelection({})
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '批量删除失败'))
    }
  }

  async function exportAll() {
    setExporting(true)
    try {
      const result = await fetchExportFingerprints()
      saveBlob(
        new Blob([JSON.stringify(result, null, 2)], {
          type: 'application/json',
        }),
        `xlens-fingerprints-${Date.now()}.json`
      )
      toast.success(`已导出 ${result.rules.length} 条指纹`)
    } catch (error) {
      toast.error(getErrorMessage(error, '导出指纹失败'))
    } finally {
      setExporting(false)
    }
  }

  async function importFile(file: File) {
    setImporting(true)
    try {
      const text = await file.text()
      const parsed = JSON.parse(text) as
        | { rules?: Partial<Api.Rules.Fingerprint>[] }
        | Partial<Api.Rules.Fingerprint>[]
      const rules = Array.isArray(parsed) ? parsed : (parsed.rules ?? [])
      const result = await fetchImportFingerprints(rules)
      toast.success(`已导入 ${result.imported} / ${result.total} 条指纹`)
      await queryClient.invalidateQueries({ queryKey: queryKeys.rules.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '导入指纹失败'))
    } finally {
      setImporting(false)
    }
  }

  const columns: ColumnDef<Api.Rules.Fingerprint>[] = [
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
                aria-label={`选择指纹 ${row.original.name}`}
              />
            ),
            enableSorting: false,
            enableHiding: false,
            meta: { className: 'w-10' },
          } satisfies ColumnDef<Api.Rules.Fingerprint>,
        ]
      : []),
    {
      id: 'name',
      header: '指纹名称',
      enableSorting: false,
      cell: ({ row }) =>
        canWrite ? (
          <button
            type='button'
            onClick={() => openEdit(row.original)}
            className='block max-w-56 truncate text-start font-medium text-primary hover:underline'
            title={row.original.name}
          >
            {row.original.name}
          </button>
        ) : (
          <span className='block max-w-56 truncate'>{row.original.name}</span>
        ),
    },
    {
      id: 'field',
      header: '匹配字段',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs text-muted-foreground'>
          {fingerprintFieldLabel(row.original.field)}
        </span>
      ),
      meta: { className: 'w-32' },
    },
    {
      id: 'pattern',
      header: '规则',
      enableSorting: false,
      cell: ({ row }) => (
        <span
          className='block max-w-96 truncate font-mono text-xs'
          title={row.original.pattern}
        >
          {row.original.pattern}
        </span>
      ),
    },
    {
      id: 'regex',
      header: '类型',
      enableSorting: false,
      cell: ({ row }) => (
        <Badge variant='outline' className='text-xs'>
          {row.original.regex ? '正则' : '文本'}
        </Badge>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'updated',
      header: '更新时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatDateTime(row.original.updated_at)}
        </span>
      ),
      meta: { className: 'hidden w-32 lg:table-cell' },
    },
    {
      id: 'actions',
      header: () => <span className='sr-only'>操作</span>,
      enableSorting: false,
      enableHiding: false,
      cell: ({ row }) =>
        canWrite ? (
          <div className='flex items-center justify-end gap-1'>
            <Button
              type='button'
              variant='link'
              size='sm'
              className='h-8 px-1'
              onClick={() => openEdit(row.original)}
            >
              编辑
            </Button>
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
      meta: { className: 'w-32' },
    },
  ]

  return (
    <div className='flex flex-col gap-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <Input
          value={searchText}
          onChange={(event) => setSearchText(event.target.value)}
          placeholder='搜索指纹名称 / 匹配规则'
          aria-label='搜索指纹'
          className='h-9 w-full max-w-64'
        />
        {selected.length ? (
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
          <input
            ref={fileRef}
            type='file'
            accept='.json,application/json'
            className='hidden'
            onChange={(event) => {
              const file = event.target.files?.[0]
              if (file) void importFile(file)
              event.target.value = ''
            }}
          />
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => fileRef.current?.click()}
            disabled={importing}
          >
            {importing ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <UploadIcon />
            )}
            导入
          </Button>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void exportAll()}
            disabled={exporting}
          >
            {exporting ? (
              <LoaderCircleIcon className='animate-spin' />
            ) : (
              <DownloadIcon />
            )}
            导出
          </Button>
          {canWrite ? (
            <Button type='button' size='sm' onClick={openCreate}>
              <PlusIcon />
              新建指纹
            </Button>
          ) : null}
        </div>
      </div>

      <ServerDataTable
        caption='Web 指纹库'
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
        pageSizes={[20, 50, 100, 200, 500]}
        isLoading={fingerprintsQuery.isLoading}
        isFetching={fingerprintsQuery.isFetching}
        error={
          fingerprintsQuery.error instanceof Error
            ? fingerprintsQuery.error
            : null
        }
        onRetry={() => void fingerprintsQuery.refetch()}
        emptyMessage='没有匹配的指纹规则'
        getRowId={(row) => row.id}
        rowSelection={canWrite ? rowSelection : undefined}
        onRowSelectionChange={canWrite ? setRowSelection : undefined}
      />

      <Dialog open={formOpen} onOpenChange={setFormOpen}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>{editing ? '编辑指纹' : '新建指纹'}</DialogTitle>
            <DialogDescription>
              指纹用于 Web 资产识别；正则模式按区分大小写匹配。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-3'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='fp-name'>名称</Label>
              <Input
                id='fp-name'
                value={form.name}
                onChange={(event) => patch({ name: event.target.value })}
                placeholder='例如：ThinkPHP'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label>匹配字段</Label>
              <Select
                value={form.field}
                onValueChange={(value) =>
                  patch({ field: value as Api.Rules.Fingerprint['field'] })
                }
              >
                <SelectTrigger className='w-full' aria-label='匹配字段'>
                  <SelectValue placeholder='选择字段' />
                </SelectTrigger>
                <SelectContent>
                  {FINGERPRINT_FIELDS.map((item) => (
                    <SelectItem key={item.value} value={item.value}>
                      {item.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='fp-pattern'>匹配规则</Label>
              <Textarea
                id='fp-pattern'
                rows={4}
                value={form.pattern}
                onChange={(event) => patch({ pattern: event.target.value })}
                className='font-mono text-xs'
                placeholder='ThinkPHP'
              />
            </div>
            <div className='flex items-center justify-between rounded-lg border p-3'>
              <div className='space-y-0.5'>
                <Label htmlFor='fp-regex'>正则模式</Label>
                <p className='text-xs text-muted-foreground'>
                  关闭时按纯文本包含匹配。
                </p>
              </div>
              <Switch
                id='fp-regex'
                checked={form.regex}
                onCheckedChange={(regex) => patch({ regex })}
                aria-label='正则模式'
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={() => setFormOpen(false)}
              disabled={saving}
            >
              取消
            </Button>
            <Button type='button' onClick={() => void save()} disabled={saving}>
              {saving ? <LoaderCircleIcon className='animate-spin' /> : null}
              保存
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除指纹'
        desc={
          deleteTarget
            ? `确认删除指纹「${deleteTarget.name}」？内置指纹不可删除。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />
    </div>
  )
}
