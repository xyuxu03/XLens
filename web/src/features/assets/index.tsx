import { useEffect, useMemo, useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { RotateCwIcon, SlidersHorizontalIcon } from 'lucide-react'
import { toast } from 'sonner'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import {
  ActiveFilterChips,
  PageHeader,
  type FilterChip,
} from '@/components/shared'
import { AssetsExportButton } from '@/components/workbench'
import { AssetAdvancedFilters } from './components/asset-advanced-filters'
import { AssetBulkBar } from './components/asset-bulk-bar'
import {
  assetSelectColumn,
  buildAssetColumns,
} from './components/asset-columns'
import { AssetDetailSheet } from './components/asset-detail-sheet'
import { AssetDimensionTabs } from './components/asset-dimension-tabs'
import { AssetRiskCruise } from './components/asset-risk-cruise'
import { useAssetList, useAssetProjects, useAssetTypeCounts } from './query'
import {
  buildAssetQuery,
  buildAssetSelectionQuery,
  dimensionByKey,
  dimensionIsScannable,
  SEVERITY_OPTIONS,
  SINCE_OPTIONS,
  type AssetFilterValues,
  type AssetsSearch,
} from './utils'

const route = getRouteApi('/_authenticated/assets/')
const ALL_PROJECTS = '__all__'

function parseFilters(raw?: string): AssetFilterValues {
  if (!raw) return {}
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed))
      return {}
    const result: AssetFilterValues = {}
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'string' && value.trim()) result[key] = value
    }
    return result
  } catch {
    return {}
  }
}

export function Assets() {
  const { canWrite } = useCapabilities()
  const navigate = route.useNavigate()
  const search = route.useSearch()

  const dimension = dimensionByKey(search.tab)
  const projectId = search.project_id ?? ''
  const q = search.q ?? ''
  const severity = search.severity ?? ''
  const since = search.since ?? ''
  const includeSuppressed = search.include_suppressed === true
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 20
  const filters = useMemo(() => parseFilters(search.f), [search.f])

  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [detailAsset, setDetailAsset] = useState<Api.Asset.Asset | null>(null)
  const [riskOpen, setRiskOpen] = useState(false)
  const [rowSelection, setRowSelection] = useState<Record<string, boolean>>({})

  // A project/dimension/filter/page change invalidates the previous scope:
  // drop row selection and any open sheet so bulk actions never target rows
  // that are no longer visible or belong to another project.
  const scopeKey = `${dimension.key}|${projectId}|${q}|${severity}|${since}|${includeSuppressed}|${search.f ?? ''}|${page}|${pageSize}`
  useEffect(() => {
    // Resetting interaction state is the purpose of a scope change.
    /* eslint-disable react-hooks/set-state-in-effect */
    setRowSelection({})
    setDetailAsset(null)
    setRiskOpen(false)
    /* eslint-enable react-hooks/set-state-in-effect */
  }, [scopeKey])

  const queryParams = useMemo(
    () =>
      buildAssetQuery({
        dimension,
        projectId: projectId || undefined,
        search: q,
        severity,
        since,
        includeSuppressed,
        filters,
        limit: pageSize,
        offset: (page - 1) * pageSize,
      }),
    [
      dimension,
      projectId,
      q,
      severity,
      since,
      includeSuppressed,
      filters,
      page,
      pageSize,
    ]
  )

  const listQuery = useAssetList(queryParams)
  const countsQuery = useAssetTypeCounts(projectId || undefined)
  const projectsQuery = useAssetProjects()

  const items = useMemo(() => listQuery.data?.items ?? [], [listQuery.data])
  const total = listQuery.data?.total ?? 0
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])

  const setSearch = (patch: Partial<AssetsSearch>) => {
    void navigate({
      to: '/assets',
      search: {
        tab: dimension.key,
        project_id: projectId,
        q,
        severity,
        since,
        include_suppressed: includeSuppressed,
        page,
        pageSize,
        f: search.f ?? '',
        ...patch,
      },
      replace: true,
    })
  }

  const resetAll = () => {
    void navigate({
      to: '/assets',
      search: {
        tab: dimension.key,
        project_id: '',
        q: '',
        severity: '',
        since: '',
        include_suppressed: false,
        page: 1,
        pageSize,
        f: '',
      },
      replace: true,
    })
  }

  const selected = useMemo(
    () => items.filter((asset) => rowSelection[asset.id]),
    [items, rowSelection]
  )

  const canCruise = canWrite && dimensionIsScannable(dimension)
  const selectionQuery = useMemo(
    () =>
      buildAssetSelectionQuery({
        dimension,
        search: q,
        severity,
        since,
        filters,
      }),
    [dimension, q, severity, since, filters]
  )

  const chips = useMemo<FilterChip[]>(() => {
    const list: FilterChip[] = []
    if (projectId) {
      const project = projects.find((item) => item.id === projectId)
      list.push({
        id: 'project',
        label: `项目：${project?.name ?? projectId}`,
        onRemove: () => setSearch({ project_id: '', page: 1 }),
      })
    }
    if (q.trim())
      list.push({
        id: 'q',
        label: `搜索：${q.trim()}`,
        onRemove: () => setSearch({ q: '', page: 1 }),
      })
    if (severity) {
      const labels = severity
        .split(',')
        .filter(Boolean)
        .map(
          (value) =>
            SEVERITY_OPTIONS.find((option) => option.value === value)?.label ??
            value
        )
      list.push({
        id: 'severity',
        label: `风险：${labels.join('、')}`,
        onRemove: () => setSearch({ severity: '', page: 1 }),
      })
    }
    if (since) {
      const label =
        SINCE_OPTIONS.find((option) => option.value === since)?.label ?? since
      list.push({
        id: 'since',
        label: `时间：${label}`,
        onRemove: () => setSearch({ since: '', page: 1 }),
      })
    }
    for (const field of dimension.filters ?? []) {
      const value = filters[field.key]
      if (!value) continue
      list.push({
        id: `f_${field.key}`,
        label: `${field.label}：${value}`,
        onRemove: () => {
          const next = { ...filters }
          delete next[field.key]
          setSearch({
            f: Object.keys(next).length ? JSON.stringify(next) : '',
            page: 1,
          })
        },
      })
    }
    if (includeSuppressed)
      list.push({
        id: 'include_suppressed',
        label: '包含已抑制',
        onRemove: () => setSearch({ include_suppressed: false, page: 1 }),
      })
    return list
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId, projects, q, severity, since, filters, includeSuppressed])

  const advancedCount =
    Object.values(filters).filter(Boolean).length +
    (severity ? 1 : 0) +
    (since ? 1 : 0) +
    (includeSuppressed ? 1 : 0)

  const dimensionColumns = buildAssetColumns(dimension, {
    onDetail: setDetailAsset,
    onCopy: (asset) => {
      void navigator.clipboard.writeText(asset.value)
      toast.success('资产值已复制')
    },
  })
  const columns = canWrite
    ? [assetSelectColumn, ...dimensionColumns]
    : dimensionColumns

  const hasFilters =
    Boolean(projectId || q.trim() || severity || since) ||
    Object.keys(filters).length > 0 ||
    includeSuppressed

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='资产中心'
        description='按 16 个维度检索、下钻与治理全平台资产'
        actions={
          <>
            <AssetsExportButton
              params={{
                project_id: projectId || undefined,
                search: q.trim() || undefined,
                severity: severity || undefined,
                type: dimension.types,
                include_suppressed: includeSuppressed || undefined,
              }}
              basename={`xlens-assets-${dimension.key}`}
              disabled={total === 0}
            />
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void listQuery.refetch()}
              disabled={listQuery.isFetching}
            >
              <RotateCwIcon
                className={listQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      />

      <div className='flex flex-col gap-3'>
        <div className='flex flex-wrap items-center gap-2'>
          <Select
            value={projectId || ALL_PROJECTS}
            onValueChange={(value) =>
              setSearch({
                project_id: value === ALL_PROJECTS ? '' : value,
                page: 1,
              })
            }
          >
            <SelectTrigger size='sm' className='w-44' aria-label='按项目筛选'>
              <SelectValue placeholder='全部项目' />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_PROJECTS}>全部项目</SelectItem>
              {projects.map((project) => (
                <SelectItem key={project.id} value={project.id}>
                  {project.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Input
            value={q}
            onChange={(event) => setSearch({ q: event.target.value, page: 1 })}
            placeholder={dimension.searchPlaceholder ?? '搜索资产'}
            aria-label='搜索资产'
            className='h-9 w-full max-w-80'
          />

          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => setAdvancedOpen(true)}
            aria-label='高级筛选'
          >
            <SlidersHorizontalIcon />
            高级筛选
            {advancedCount > 0 ? (
              <span className='rounded-sm bg-primary px-1.5 font-mono text-xs text-primary-foreground tabular-nums'>
                {advancedCount}
              </span>
            ) : null}
          </Button>

          {hasFilters ? (
            <Button type='button' variant='ghost' size='sm' onClick={resetAll}>
              重置
            </Button>
          ) : null}
        </div>

        {chips.length ? (
          <ActiveFilterChips
            filters={chips}
            onClearAll={resetAll}
            clearAllLabel='清空全部筛选'
          />
        ) : null}

        <AssetDimensionTabs
          active={dimension.key}
          counts={countsQuery.data}
          onChange={(key) =>
            setSearch({ tab: key, f: '', page: 1, severity: '' })
          }
        />

        <ServerDataTable
          caption={`${dimension.label}资产列表`}
          columns={columns}
          data={items}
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
          pageSizes={[20, 50, 100]}
          isLoading={listQuery.isLoading}
          isFetching={listQuery.isFetching}
          error={listQuery.error instanceof Error ? listQuery.error : null}
          onRetry={() => void listQuery.refetch()}
          emptyMessage={
            hasFilters
              ? `当前筛选条件下没有${dimension.label}，可清空筛选或切换维度`
              : `暂无${dimension.label}，运行扫描后资产会出现在这里`
          }
          getRowId={(row) => row.id}
          rowSelection={canWrite ? rowSelection : undefined}
          onRowSelectionChange={canWrite ? setRowSelection : undefined}
          bulkActions={
            canWrite ? (
              <AssetBulkBar
                selected={selected}
                filteredCount={total}
                canCruise={canCruise}
                onRiskCruise={() => setRiskOpen(true)}
                onClearSelection={() => setRowSelection({})}
              />
            ) : null
          }
        />
      </div>

      <AssetAdvancedFilters
        key={dimension.key}
        open={advancedOpen}
        onOpenChange={setAdvancedOpen}
        dimension={dimension}
        value={{ filters, severity, since, includeSuppressed }}
        onApply={(draft) =>
          setSearch({
            f: Object.keys(draft.filters).length
              ? JSON.stringify(draft.filters)
              : '',
            severity: draft.severity,
            since: draft.since,
            include_suppressed: draft.includeSuppressed,
            page: 1,
          })
        }
      />

      <AssetDetailSheet
        key={detailAsset?.id ?? 'none'}
        asset={detailAsset}
        canWrite={canWrite}
        onOpenChange={(open) => {
          if (!open) setDetailAsset(null)
        }}
      />

      <AssetRiskCruise
        open={riskOpen}
        onOpenChange={setRiskOpen}
        dimension={dimension}
        projectId={projectId}
        selectedIds={selected.map((asset) => asset.id)}
        filteredCount={total}
        assetQuery={selectionQuery}
      />
    </Main>
  )
}
