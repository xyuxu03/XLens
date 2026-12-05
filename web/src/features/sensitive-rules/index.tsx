import { useMemo, useState } from 'react'
import { PlusIcon, ShieldAlertIcon } from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Main } from '@/components/layout/main'
import { PageHeader, FilterBar, type FilterChip } from '@/components/shared'
import { ResultWorkbench } from '@/components/workbench'
import { useProjectOptions } from '@/features/scans/query'
import { useSensitiveRuleMutations, useSensitiveRules } from './query'
import { buildRuleColumns, type RuleScope } from './rule-columns'
import { RuleFormDialog } from './rule-form-dialog'

type SensitiveRulesPageProps = {
  /** 路由集成后对接 ?project_id 搜索参数（当前不影响组件行为） */
  projectId?: string
}

/**
 * 敏感检测规则页（预留给路由 /_authenticated/sensitive-rules）。
 *
 * 权限矩阵：
 *   - 列表/详情对所有角色可见（内置与自定义规则都是配置，不是 secret）
 *   - 项目作用域（默认）：admin/system_admin 可新建/编辑/删除项目规则，
 *     并可对 builtin/全局规则做项目级覆盖启停
 *   - 全局目录作用域：只有 system_admin 有“写”入口；admin 切到全局目录
 *     只能看到只读列表（没有新建全局规则按钮 / 行级编辑删除）
 */
export function SensitiveRulesPage({ projectId }: SensitiveRulesPageProps) {
  const { canWrite, canManageSystem } = useCapabilities()
  const projectsQuery = useProjectOptions()

  const [scope, setScope] = useState<RuleScope>(
    projectId ? 'project' : 'global'
  )
  const [selectedProjectId, setSelectedProjectId] = useState(projectId ?? '')
  const [search, setSearch] = useState('')
  const [source, setSource] = useState<string>('all')
  const [enabled, setEnabled] = useState<string>('all')
  const [page, setPage] = useState(0)
  const pageSize = 20

  const effectiveProjectId =
    scope === 'project' && selectedProjectId ? selectedProjectId : undefined

  const listParams: Api.Sensitive.RuleListParams = useMemo(
    () => ({
      project_id: effectiveProjectId,
      search: search.trim() || undefined,
      source: source === 'builtin' || source === 'custom' ? source : undefined,
      enabled:
        enabled === 'true' ? true : enabled === 'false' ? false : undefined,
      limit: pageSize,
      offset: page * pageSize,
    }),
    [effectiveProjectId, search, source, enabled, page]
  )

  const rulesQuery = useSensitiveRules(listParams)
  const pageData = Array.isArray(rulesQuery.data)
    ? { items: rulesQuery.data, total: rulesQuery.data.length }
    : (rulesQuery.data ?? { items: [], total: 0 })

  const mutations = useSensitiveRuleMutations()
  const [formOpen, setFormOpen] = useState(false)
  const [editingRule, setEditingRule] = useState<Api.Sensitive.Rule | null>(
    null
  )
  const [deleteRule, setDeleteRule] = useState<Api.Sensitive.Rule | null>(null)

  const busyId =
    mutations.toggle.isPending && mutations.toggle.variables
      ? mutations.toggle.variables.ref
      : null

  const columns = useMemo(
    () =>
      buildRuleColumns({
        canWrite,
        canManageSystem,
        scope,
        busyId,
        onToggle: (rule, next) =>
          mutations.toggle.mutate({
            ref: rule.id,
            enabled: next,
            projectId: scope === 'project' ? effectiveProjectId : undefined,
          }),
        onEdit: (rule) => {
          setEditingRule(rule)
          setFormOpen(true)
        },
        onDelete: (rule) => setDeleteRule(rule),
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [canWrite, canManageSystem, scope, busyId, effectiveProjectId]
  )

  async function submitRule(
    payload: Api.Sensitive.RuleRequestBody,
    ref?: string
  ) {
    const result =
      ref === undefined
        ? await mutations.create.mutateAsync(payload)
        : await mutations.update.mutateAsync({ ref, data: payload })
    if (result) {
      setFormOpen(false)
      setEditingRule(null)
    }
  }

  async function removeRule() {
    if (!deleteRule) return
    await mutations.remove.mutateAsync({
      ref: deleteRule.id,
      projectId: scope === 'project' ? effectiveProjectId : undefined,
    })
    setDeleteRule(null)
  }

  const projectOptions = (projectsQuery.data ?? []).map((project) => ({
    label: project.name,
    value: project.id,
  }))
  const activeScopeProject = projectOptions.find(
    (option) => option.value === selectedProjectId
  )

  const chips: FilterChip[] = []
  if (scope === 'project') {
    chips.push({
      id: 'scope',
      label: `项目：${activeScopeProject?.label ?? selectedProjectId}`,
      onRemove: () => setScope('global'),
    })
  }
  if (search.trim()) {
    chips.push({
      id: 'search',
      label: `搜索：${search.trim()}`,
      onRemove: () => setSearch(''),
    })
  }
  if (source !== 'all') {
    chips.push({
      id: 'source',
      label: `来源：${source}`,
      onRemove: () => setSource('all'),
    })
  }
  if (enabled !== 'all') {
    chips.push({
      id: 'enabled',
      label: `状态：${enabled === 'true' ? '启用' : '停用'}`,
      onRemove: () => setEnabled('all'),
    })
  }

  const canCreateHere =
    scope === 'global'
      ? canManageSystem
      : canWrite && Boolean(selectedProjectId)

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='敏感信息规则'
        description='内置 + 自定义敏感检测规则；内置支持项目级启停覆盖，检测匹配原文只进管理员通道。'
      />

      <ResultWorkbench
        caption='敏感信息规则列表'
        columns={columns}
        rows={pageData.items}
        total={pageData.total}
        pagination={{ pageIndex: page, pageSize }}
        onPaginationChange={(updater) => {
          const next =
            typeof updater === 'function'
              ? updater({ pageIndex: page, pageSize })
              : updater
          setPage(next.pageIndex)
        }}
        isLoading={rulesQuery.isLoading}
        isFetching={rulesQuery.isFetching}
        error={rulesQuery.error}
        onRetry={() => void rulesQuery.refetch()}
        emptyMessage={
          scope === 'global' ? '全局目录暂无自定义规则' : '当前项目暂无生效规则'
        }
        filtersSlot={
          <FilterBar
            filters={chips}
            onReset={() => {
              setSearch('')
              setSource('all')
              setEnabled('all')
              setPage(0)
            }}
            resetLabel='重置筛选'
          >
            <div className='flex flex-wrap items-center gap-3'>
              <div className='flex items-center gap-2'>
                <Label htmlFor='rule-scope'>作用域</Label>
                <Select
                  value={scope}
                  onValueChange={(value) => {
                    setScope(value as RuleScope)
                    setPage(0)
                  }}
                >
                  <SelectTrigger id='rule-scope' className='h-9 w-32'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='global'>全局目录</SelectItem>
                    <SelectItem value='project'>项目视图</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              {scope === 'project' ? (
                <Select
                  value={selectedProjectId}
                  onValueChange={(value) => {
                    setSelectedProjectId(value)
                    setPage(0)
                  }}
                >
                  <SelectTrigger className='h-9 w-44' aria-label='选择项目'>
                    <SelectValue placeholder='选择项目' />
                  </SelectTrigger>
                  <SelectContent>
                    {projectOptions.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
              <Input
                value={search}
                onChange={(event) => {
                  setSearch(event.target.value)
                  setPage(0)
                }}
                placeholder='搜索 id / 名称 / 正则'
                aria-label='搜索规则'
                className='h-9 w-52'
              />
              <Select value={source} onValueChange={setSource}>
                <SelectTrigger className='h-9 w-28' aria-label='来源筛选'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>全部来源</SelectItem>
                  <SelectItem value='builtin'>内置</SelectItem>
                  <SelectItem value='custom'>自定义</SelectItem>
                </SelectContent>
              </Select>
              <Select value={enabled} onValueChange={setEnabled}>
                <SelectTrigger className='h-9 w-28' aria-label='状态筛选'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='all'>全部状态</SelectItem>
                  <SelectItem value='true'>启用</SelectItem>
                  <SelectItem value='false'>停用</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </FilterBar>
        }
        actionsSlot={
          <>
            {scope === 'global' && !canManageSystem ? (
              <p className='flex items-center gap-1 text-xs text-muted-foreground'>
                <ShieldAlertIcon className='size-3.5' aria-hidden='true' />
                全局目录仅 system_admin 可修改
              </p>
            ) : null}
            {canCreateHere ? (
              <Button
                type='button'
                size='sm'
                onClick={() => {
                  setEditingRule(null)
                  setFormOpen(true)
                }}
              >
                <PlusIcon aria-hidden='true' />
                {scope === 'global' ? '新建全局规则' : '新建项目规则'}
              </Button>
            ) : null}
          </>
        }
        detailContext={{ canWrite, canViewBody: false }}
      />

      <RuleFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditingRule(null)
        }}
        rule={editingRule}
        scope={scope}
        projectId={selectedProjectId}
        projectOptions={projectOptions}
        onSubmit={(payload, ref) => void submitRule(payload, ref)}
        saving={mutations.create.isPending || mutations.update.isPending}
      />

      <ConfirmDialog
        open={deleteRule !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteRule(null)
        }}
        title='删除规则'
        desc={
          deleteRule
            ? `确定删除规则「${deleteRule.name}」？该操作不可撤销；使用该规则的后续扫描不再产生命中。`
            : ''
        }
        destructive
        confirmText='删除'
        isLoading={mutations.remove.isPending}
        handleConfirm={() => void removeRule()}
      />
    </Main>
  )
}
