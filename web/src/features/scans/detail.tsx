import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import {
  fetchCancelScan,
  fetchExportScanReport,
  fetchPauseScan,
  fetchRestartScan,
  fetchResumeScan,
  fetchRetryScan,
  queryKeys,
} from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader, QueryState, StatusBadge } from '@/components/shared'
import { ScanActions } from './components/detail/scan-actions'
import { ScanAssetsTab } from './components/detail/scan-assets-tab'
import { ScanDiffTab } from './components/detail/scan-diff-tab'
import { ScanLogTab } from './components/detail/scan-log-tab'
import { ScanOverviewTab } from './components/detail/scan-overview-tab'
import { ScanStagesTab } from './components/detail/scan-stages-tab'
import {
  useProjectOptions,
  useScanDetail,
  useScanSummary,
  useScanTargets,
  useStrategies,
} from './query'
import {
  isScanActive,
  scanDisplayName,
  shortScanId,
  targetSummary,
  type ScanLifecycleAction,
} from './utils'

const route = getRouteApi('/_authenticated/scans/$scanId')

type ScanDetailTab = 'overview' | 'assets' | 'diff' | 'stages' | 'log'

export function ScanDetail() {
  const { scanId } = route.useParams()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite } = useCapabilities()
  const queryClient = useQueryClient()

  const detailQuery = useScanDetail(scanId)
  const scan = detailQuery.data ?? null
  const active = isScanActive(scan?.status)

  const summaryQuery = useScanSummary(scanId, active)
  const targetsQuery = useScanTargets(scanId, Boolean(scan))
  const projectsQuery = useProjectOptions()
  const strategiesQuery = useStrategies()

  const activeTab: ScanDetailTab = search.tab ?? 'overview'

  const strategyTitles = useMemo(() => {
    const map: Record<string, string> = {}
    for (const item of strategiesQuery.data?.strategies ?? [])
      map[item.name] = item.title
    return map
  }, [strategiesQuery.data])

  const projectName = useMemo(() => {
    const project = (projectsQuery.data ?? []).find(
      (item) => item.id === scan?.project_id
    )
    return project?.name ?? '—'
  }, [projectsQuery.data, scan?.project_id])

  const [pending, setPending] = useState(false)

  const setTab = (tab: string) => {
    void navigate({
      to: '/scans/$scanId',
      params: { scanId },
      search: { tab: tab as ScanDetailTab },
      replace: true,
    })
  }

  async function handleLifecycle(action: ScanLifecycleAction) {
    setPending(true)
    try {
      const fn = {
        pause: fetchPauseScan,
        resume: fetchResumeScan,
        cancel: fetchCancelScan,
        retry: fetchRetryScan,
      }[action]
      await fn(scanId)
      toast.success(
        {
          pause: '已发送暂停指令',
          resume: '已发送恢复指令',
          cancel: '已发送终止指令',
          retry: '已发送重试指令',
        }[action]
      )
      await queryClient.invalidateQueries({ queryKey: queryKeys.scans.all })
    } catch (error) {
      toast.error(getErrorMessage(error, '操作失败'))
    } finally {
      setPending(false)
    }
  }

  async function handleRestart() {
    setPending(true)
    try {
      const result = await fetchRestartScan(scanId)
      if (!result.scan?.seq) {
        toast.error('重新扫描没有返回任务，请检查目标是否有效')
        return
      }
      toast.success('已创建新的扫描任务')
      await navigate({
        to: '/scans/$scanId',
        params: { scanId: String(result.scan.seq) },
      })
    } catch (error) {
      toast.error(getErrorMessage(error, '重新扫描失败'))
    } finally {
      setPending(false)
    }
  }

  async function exportReport(format: 'md' | 'html' | 'json') {
    try {
      const blob = await fetchExportScanReport(scanId, format)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = `xlens-scan-${scanId}.${format}`
      anchor.click()
      URL.revokeObjectURL(url)
      toast.success('报告已开始下载')
    } catch (error) {
      toast.error(getErrorMessage(error, '报告导出失败'))
    }
  }

  const targetValues = useMemo(
    () => (targetsQuery.data?.targets ?? []).map((item) => item.value),
    [targetsQuery.data]
  )

  const descriptionText = scan
    ? [
        targetSummary(targetValues, 2),
        projectName,
        scan.stages.length
          ? `阶段 ${scan.stages.filter((stage) => stage.status === 'done').length}/${scan.stages.length}`
          : null,
        `进度 ${scan.progress?.done ?? 0}/${scan.progress?.total_jobs ?? 0}`,
      ]
        .filter(Boolean)
        .join(' · ')
    : '加载任务信息…'

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title={
          scan
            ? scanDisplayName(scan, strategyTitles)
            : `扫描任务 #${shortScanId(scanId)}`
        }
        description={
          scan ? (
            <span className='flex flex-wrap items-center gap-x-2 gap-y-1'>
              <StatusBadge status={scan.status} />
              <span>{descriptionText}</span>
            </span>
          ) : (
            descriptionText
          )
        }
        breadcrumbs={[
          { label: '扫描任务', href: '/scans' },
          { label: scan ? `#${scan.seq}` : shortScanId(scanId) },
        ]}
        actions={
          scan ? (
            <ScanActions
              status={scan.status}
              canWrite={canWrite}
              pending={pending}
              onLifecycle={(action) => void handleLifecycle(action)}
              onRestart={() => void handleRestart()}
              onExport={(format) => void exportReport(format)}
              onBack={() => void navigate({ to: '/scans' })}
            />
          ) : null
        }
      />

      <QueryState
        isLoading={detailQuery.isLoading}
        isError={detailQuery.isError}
        error={detailQuery.error}
        onRetry={() => void detailQuery.refetch()}
        emptyTitle='任务不存在'
        isEmpty={!detailQuery.isLoading && !detailQuery.isError && !scan}
        emptyDescription='该任务可能已被删除，或链接中的任务 ID 无效。'
      >
        {scan ? (
          <Tabs value={activeTab} onValueChange={setTab}>
            <TabsList className='h-auto w-full flex-wrap justify-start'>
              <TabsTrigger value='overview' className='h-8 flex-none'>
                任务概览
              </TabsTrigger>
              <TabsTrigger value='assets' className='h-8 flex-none'>
                资产结果
              </TabsTrigger>
              <TabsTrigger value='diff' className='h-8 flex-none'>
                新增资产
              </TabsTrigger>
              <TabsTrigger value='stages' className='h-8 flex-none'>
                阶段进度
              </TabsTrigger>
              <TabsTrigger value='log' className='h-8 flex-none'>
                执行日志
              </TabsTrigger>
            </TabsList>

            <TabsContent value='overview' className='mt-4'>
              <ScanOverviewTab
                scan={scan}
                summary={summaryQuery.data}
                targets={targetsQuery.data}
                projectName={projectName}
                strategyTitle={strategyTitles[scan.pipeline] ?? scan.pipeline}
              />
            </TabsContent>

            <TabsContent value='assets' className='mt-4'>
              <ScanAssetsTab
                scanId={scan.id}
                assetCounts={summaryQuery.data?.asset_counts ?? {}}
                active={active}
              />
            </TabsContent>

            <TabsContent value='diff' className='mt-4'>
              <ScanDiffTab
                scanId={scan.id}
                status={scan.status}
                active={active}
              />
            </TabsContent>

            <TabsContent value='stages' className='mt-4'>
              <ScanStagesTab stages={scan.stages} />
            </TabsContent>

            <TabsContent value='log' className='mt-4'>
              <ScanLogTab scanId={scan.id} active={active} />
            </TabsContent>
          </Tabs>
        ) : null}
      </QueryState>
    </Main>
  )
}
