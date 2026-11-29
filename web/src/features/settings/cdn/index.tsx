import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import {
  fetchCDNRules,
  fetchCreateCDNRule,
  fetchDeleteCDNRule,
  fetchDeleteCDNRules,
  fetchTestCDNRule,
  fetchUpdateCDNRule,
  queryKeys,
} from '@/api'
import { LoaderCircleIcon, PlusIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { formatFromNow } from '@/lib/format'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { BulkActionBar, QueryState } from '@/components/shared'
import { SettingsSection } from '../components/settings-section'

type FormState = {
  provider: string
  cidrs: string
  cnameSuffixes: string
  enabled: boolean
}

const EMPTY_FORM: FormState = {
  provider: '',
  cidrs: '',
  cnameSuffixes: '',
  enabled: true,
}

function splitLines(value: string) {
  return value
    .split('\n')
    .map((item) => item.trim())
    .filter(Boolean)
}

function buildColumns(context: {
  onEdit: (rule: Api.Rules.CDNRule) => void
  onDelete: (rule: Api.Rules.CDNRule) => void
  onToggle: (rule: Api.Rules.CDNRule, enabled: boolean) => void
  busyId: string | null
}): ColumnDef<Api.Rules.CDNRule>[] {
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
          aria-label={`选择 CDN 规则 ${row.original.provider}`}
          className='translate-y-0.5'
        />
      ),
      enableSorting: false,
      enableHiding: false,
    },
    {
      id: 'provider',
      header: 'CDN 厂商',
      enableSorting: false,
      cell: ({ row }) => (
        <button
          type='button'
          className='max-w-48 truncate text-start font-medium text-primary hover:underline'
          onClick={() => context.onEdit(row.original)}
          title={row.original.provider}
        >
          {row.original.provider}
        </button>
      ),
      meta: { className: 'min-w-32' },
    },
    {
      id: 'cidrs',
      header: 'IP CIDR',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-wrap gap-1'>
          {row.original.cidrs.length
            ? row.original.cidrs.slice(0, 3).map((value) => (
                <Badge
                  key={value}
                  variant='outline'
                  className='font-mono text-xs'
                >
                  {value}
                </Badge>
              ))
            : '—'}
          {row.original.cidrs.length > 3 ? (
            <Badge variant='secondary' className='text-xs'>
              +{row.original.cidrs.length - 3}
            </Badge>
          ) : null}
        </div>
      ),
      meta: { className: 'min-w-48' },
    },
    {
      id: 'cname_suffixes',
      header: 'CNAME 后缀',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex flex-wrap gap-1'>
          {row.original.cname_suffixes.length
            ? row.original.cname_suffixes.slice(0, 3).map((value) => (
                <Badge
                  key={value}
                  variant='outline'
                  className='font-mono text-xs'
                >
                  {value}
                </Badge>
              ))
            : '—'}
          {row.original.cname_suffixes.length > 3 ? (
            <Badge variant='secondary' className='text-xs'>
              +{row.original.cname_suffixes.length - 3}
            </Badge>
          ) : null}
        </div>
      ),
      meta: { className: 'hidden min-w-48 xl:table-cell' },
    },
    {
      id: 'enabled',
      header: '状态',
      enableSorting: false,
      cell: ({ row }) => (
        <div className='flex items-center gap-2'>
          <Switch
            checked={row.original.enabled}
            disabled={context.busyId === row.original.id}
            onCheckedChange={(enabled) =>
              context.onToggle(row.original, enabled)
            }
            aria-label={`${row.original.enabled ? '停用' : '启用'} CDN 规则`}
          />
          <span className='text-xs whitespace-nowrap text-muted-foreground'>
            {row.original.enabled ? '启用' : '停用'}
          </span>
        </div>
      ),
      meta: { className: 'w-24' },
    },
    {
      id: 'updated_at',
      header: '更新时间',
      enableSorting: false,
      cell: ({ row }) => (
        <span className='text-xs whitespace-nowrap text-muted-foreground'>
          {formatFromNow(row.original.updated_at)}
        </span>
      ),
      meta: { className: 'hidden w-28 lg:table-cell' },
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
            onClick={() => context.onEdit(row.original)}
          >
            编辑
          </Button>
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='h-8 px-1 text-destructive'
            onClick={() => context.onDelete(row.original)}
          >
            删除
          </Button>
        </div>
      ),
      meta: { className: 'w-28' },
    },
  ]
}

/** CDN 规则：厂商 CIDR / CNAME 后缀识别与匹配测试 */
export function SettingsCDN() {
  const rulesQuery = useQuery({
    queryKey: queryKeys.rules.cdns(),
    queryFn: fetchCDNRules,
    staleTime: 15_000,
  })

  const [search, setSearch] = useState('')
  const [pagination, setPagination] = useState({
    pageIndex: 0,
    pageSize: 10,
  })
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})
  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<Api.Rules.CDNRule | null>(null)
  const [form, setForm] = useState<FormState>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<Api.Rules.CDNRule | null>(
    null
  )
  const [deleting, setDeleting] = useState(false)
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [busyId, setBusyId] = useState<string | null>(null)
  const [testOpen, setTestOpen] = useState(false)
  const [testForm, setTestForm] = useState({ ips: '', cnames: '' })
  const [testResult, setTestResult] = useState<{
    matched: boolean
    provider: string
  } | null>(null)
  const [testing, setTesting] = useState(false)

  const rules = useMemo(() => rulesQuery.data?.items ?? [], [rulesQuery.data])
  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    if (!keyword) return rules
    return rules.filter((rule) =>
      `${rule.provider} ${rule.cidrs.join(' ')} ${rule.cname_suffixes.join(' ')}`
        .toLowerCase()
        .includes(keyword)
    )
  }, [rules, search])

  const pageCount = Math.max(
    1,
    Math.ceil(filtered.length / pagination.pageSize)
  )
  const safePageIndex = Math.min(pagination.pageIndex, pageCount - 1)
  const paged = filtered.slice(
    safePageIndex * pagination.pageSize,
    (safePageIndex + 1) * pagination.pageSize
  )
  const selected = filtered.filter((rule) => rowSelection[rule.id])

  function openCreate() {
    setEditing(null)
    setForm(EMPTY_FORM)
    setFormOpen(true)
  }

  function openEdit(rule: Api.Rules.CDNRule) {
    setEditing(rule)
    setForm({
      provider: rule.provider,
      cidrs: rule.cidrs.join('\n'),
      cnameSuffixes: rule.cname_suffixes.join('\n'),
      enabled: rule.enabled,
    })
    setFormOpen(true)
  }

  async function save() {
    const provider = form.provider.trim()
    const cidrs = splitLines(form.cidrs)
    const cnameSuffixes = splitLines(form.cnameSuffixes)
    if (!provider) {
      toast.error('请输入 CDN 厂商名称')
      return
    }
    if (!cidrs.length && !cnameSuffixes.length) {
      toast.error('至少填写一个 IP CIDR 或 CNAME 后缀')
      return
    }
    setSaving(true)
    try {
      const payload: Api.Rules.CDNRuleWriteRequest = {
        provider,
        cidrs,
        cname_suffixes: cnameSuffixes,
        enabled: form.enabled,
      }
      if (editing) await fetchUpdateCDNRule(editing.id, payload)
      else await fetchCreateCDNRule(payload)
      toast.success(editing ? 'CDN 规则已更新' : 'CDN 规则已创建')
      setFormOpen(false)
      await rulesQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '保存 CDN 规则失败'))
    } finally {
      setSaving(false)
    }
  }

  async function toggle(rule: Api.Rules.CDNRule, enabled: boolean) {
    setBusyId(rule.id)
    try {
      await fetchUpdateCDNRule(rule.id, {
        provider: rule.provider,
        cidrs: rule.cidrs,
        cname_suffixes: rule.cname_suffixes,
        enabled,
      })
      toast.success(enabled ? '规则已启用' : '规则已停用')
      await rulesQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '切换规则状态失败'))
    } finally {
      setBusyId(null)
    }
  }

  async function remove() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await fetchDeleteCDNRule(deleteTarget.id)
      toast.success(`已删除 CDN 规则「${deleteTarget.provider}」`)
      setDeleteTarget(null)
      await rulesQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '删除 CDN 规则失败'))
    } finally {
      setDeleting(false)
    }
  }

  async function bulkRemove() {
    if (!selected.length) return
    setDeleting(true)
    try {
      const result = await fetchDeleteCDNRules(selected.map((rule) => rule.id))
      toast.success(`已删除 ${result.deleted ?? selected.length} 条 CDN 规则`)
      setRowSelection({})
      setBulkDeleteOpen(false)
      await rulesQuery.refetch()
    } catch (error) {
      toast.error(getErrorMessage(error, '批量删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  async function runTest() {
    setTesting(true)
    try {
      const result = await fetchTestCDNRule({
        ips: splitLines(testForm.ips),
        cnames: splitLines(testForm.cnames),
      })
      setTestResult(result)
    } catch (error) {
      toast.error(getErrorMessage(error, '匹配测试失败'))
    } finally {
      setTesting(false)
    }
  }

  const columns = buildColumns({
    onEdit: openEdit,
    onDelete: setDeleteTarget,
    onToggle: (rule, enabled) => void toggle(rule, enabled),
    busyId,
  })

  return (
    <div className='flex flex-col gap-4'>
      <SettingsSection
        title='CDN 规则'
        description='按厂商维护 IP CIDR 与 CNAME 后缀，用于识别资产是否经过 CDN 加速。'
        actions={
          <>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => {
                setTestResult(null)
                setTestOpen(true)
              }}
            >
              匹配测试
            </Button>
            <Button type='button' size='sm' onClick={openCreate}>
              <PlusIcon />
              新建规则
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void rulesQuery.refetch()}
              disabled={rulesQuery.isFetching}
            >
              <RotateCwIcon
                className={rulesQuery.isFetching ? 'animate-spin' : ''}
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
            placeholder='厂商 / CIDR / CNAME'
            aria-label='搜索 CDN 规则'
            className='h-9 w-full max-w-72'
          />
          <Badge variant='secondary'>{filtered.length} 条规则</Badge>
          <Badge variant='outline' className='text-success'>
            {rules.filter((rule) => rule.enabled).length} 条启用
          </Badge>
        </div>

        <QueryState
          isLoading={rulesQuery.isLoading}
          isError={rulesQuery.isError}
          error={rulesQuery.error}
          onRetry={() => void rulesQuery.refetch()}
        >
          <ServerDataTable
            caption='CDN 规则列表'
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
            isLoading={rulesQuery.isLoading}
            isFetching={rulesQuery.isFetching}
            emptyMessage={
              search ? '没有匹配的 CDN 规则' : '暂无 CDN 规则，点击新建规则'
            }
            getRowId={(row) => row.id}
            rowSelection={rowSelection}
            onRowSelectionChange={setRowSelection}
            bulkActions={
              <BulkActionBar
                selectedCount={selected.length}
                onClearSelection={() => setRowSelection({})}
                notice={`当前选择仅覆盖已加载的行（共 ${filtered.length} 条）`}
              >
                <Button
                  type='button'
                  variant='destructive'
                  size='sm'
                  disabled={deleting}
                  onClick={() => setBulkDeleteOpen(true)}
                >
                  批量删除
                </Button>
              </BulkActionBar>
            }
          />
        </QueryState>
      </SettingsSection>

      <Dialog open={formOpen} onOpenChange={setFormOpen}>
        <DialogContent className='sm:max-w-xl'>
          <DialogHeader>
            <DialogTitle>
              {editing ? '编辑 CDN 规则' : '新建 CDN 规则'}
            </DialogTitle>
            <DialogDescription>
              每行一个值；IP CIDR 与 CNAME 后缀至少填写一项。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='cdn-provider'>厂商名称</Label>
              <Input
                id='cdn-provider'
                value={form.provider}
                onChange={(event) =>
                  setForm((prev) => ({ ...prev, provider: event.target.value }))
                }
                placeholder='Cloudflare / 阿里云 CDN'
              />
            </div>
            <div className='grid gap-4 sm:grid-cols-2'>
              <div className='flex flex-col gap-1.5'>
                <Label htmlFor='cdn-cidrs'>IP CIDR</Label>
                <Textarea
                  id='cdn-cidrs'
                  rows={6}
                  value={form.cidrs}
                  onChange={(event) =>
                    setForm((prev) => ({ ...prev, cidrs: event.target.value }))
                  }
                  placeholder={'103.21.244.0/22\n104.16.0.0/13'}
                  className='font-mono text-sm'
                />
              </div>
              <div className='flex flex-col gap-1.5'>
                <Label htmlFor='cdn-cnames'>CNAME 后缀</Label>
                <Textarea
                  id='cdn-cnames'
                  rows={6}
                  value={form.cnameSuffixes}
                  onChange={(event) =>
                    setForm((prev) => ({
                      ...prev,
                      cnameSuffixes: event.target.value,
                    }))
                  }
                  placeholder={'cdn.example.net\ncloudflare.net'}
                  className='font-mono text-sm'
                />
              </div>
            </div>
            <div className='flex items-center justify-between rounded-lg border p-3'>
              <div className='space-y-0.5'>
                <Label htmlFor='cdn-enabled'>启用规则</Label>
                <p className='text-xs text-muted-foreground'>
                  停用后不参与 CDN 识别。
                </p>
              </div>
              <Switch
                id='cdn-enabled'
                checked={form.enabled}
                onCheckedChange={(enabled) =>
                  setForm((prev) => ({ ...prev, enabled }))
                }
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
              {saving ? (
                <>
                  <LoaderCircleIcon className='animate-spin' />
                  保存中…
                </>
              ) : (
                '保存'
              )}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={testOpen} onOpenChange={setTestOpen}>
        <DialogContent className='sm:max-w-lg'>
          <DialogHeader>
            <DialogTitle>CDN 匹配测试</DialogTitle>
            <DialogDescription>
              输入 IP 或 CNAME，按已启用规则测试是否命中 CDN 厂商。
            </DialogDescription>
          </DialogHeader>
          <div className='flex flex-col gap-4'>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='cdn-test-ips'>IP</Label>
              <Textarea
                id='cdn-test-ips'
                rows={3}
                value={testForm.ips}
                onChange={(event) =>
                  setTestForm((prev) => ({ ...prev, ips: event.target.value }))
                }
                className='font-mono text-sm'
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label htmlFor='cdn-test-cnames'>CNAME</Label>
              <Textarea
                id='cdn-test-cnames'
                rows={3}
                value={testForm.cnames}
                onChange={(event) =>
                  setTestForm((prev) => ({
                    ...prev,
                    cnames: event.target.value,
                  }))
                }
                className='font-mono text-sm'
              />
            </div>
            <div className='flex items-center justify-between'>
              {testResult ? (
                <Badge
                  variant={testResult.matched ? 'default' : 'secondary'}
                  className={testResult.matched ? 'text-success' : undefined}
                >
                  {testResult.matched
                    ? `命中：${testResult.provider}`
                    : '未命中'}
                </Badge>
              ) : (
                <span />
              )}
              <Button
                type='button'
                size='sm'
                onClick={() => void runTest()}
                disabled={testing}
              >
                {testing ? '测试中…' : '测试'}
              </Button>
            </div>
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title='删除 CDN 规则'
        desc={
          deleteTarget
            ? `确认删除 CDN 规则「${deleteTarget.provider}」？该操作不可恢复。`
            : ''
        }
        confirmText='删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void remove()}
      />

      <ConfirmDialog
        open={bulkDeleteOpen}
        onOpenChange={setBulkDeleteOpen}
        title='批量删除 CDN 规则'
        desc={`删除选中的 ${selected.length} 条 CDN 规则？该操作不可恢复。`}
        confirmText='全部删除'
        destructive
        isLoading={deleting}
        handleConfirm={() => void bulkRemove()}
      />
    </div>
  )
}
