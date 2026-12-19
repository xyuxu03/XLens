import { lazy, Suspense, useEffect, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import {
  fetchCancelScan,
  fetchExportScanReport,
  fetchPauseScan,
  fetchRestartScan,
  fetchResumeScan,
  fetchRetryScan,
} from '@/api'
import { toast } from 'sonner'
import { getErrorMessage } from '@/lib/handle-server-error'
import { invalidateAfterScanMutation } from '@/lib/query/query-invalidation'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import {
  LiveStatus,
  PageHeader,
  QueryState,
  StatusBadge,
} from '@/components/shared'
import { ScanActions } from './components/detail/scan-actions'
import { ScanOverviewTab } from './components/detail/scan-overview-tab'
import {
  useProjectOptions,
  useScanDetail,
  useScanSummary,
  useStrategies,
} from './query'
import { useScanLive } from './use-scan-live'
import {
  isScanActive,
  scanDisplayName,
  shortScanId,
  targetSummary,
  type ScanLifecycleAction,
} from './utils'

const route = getRouteApi('/_authenticated/scans/$scanId')

// 重型 Tab 按需加载，只有切换到对应 Tab 时才拉取对应 chunk
const ScanAssetsTab = lazy(() =>
  import('./components/detail/scan-assets-tab').then((module) => ({
    default: module.ScanAssetsTab,
  }))
)
const ScanDiffTab = lazy(() =>
  import('./components/detail/scan-diff-tab').then((module) => ({
    default: module.ScanDiffTab,
  }))
)
const ScanStagesTab = lazy(() =>
  import('./components/detail/scan-stages-tab').then((module) => ({
    default: module.ScanStagesTab,
  }))
)
const ScanLogTab = lazy(() =>
  import('./components/detail/scan-log-tab').then((module) => ({
    default: module.ScanLogTab,
  }))
)

function TabFallback() {
  return (
    <div
      role='status'
      aria-busy='true'
      className='h-64 animate-pulse rounded-md bg-muted/40'
    >
      <span className='sr-only'>正在加载标签页</span>
    </div>
  )
}

type ScanDetailTab = 'overview' | 'assets' | 'diff' | 'stages' | 'log'

export function ScanDetail() {
  const { scanId } = route.useParams()
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite } = useCapabilities()
  const queryClient = useQueryClient()

  const [eventsRefreshKey, setEventsRefreshKey] = useState(0)
  const scanLive = useScanLive(scanId, {
    onEventsChanged: () => setEventsRefreshKey((key) => key + 1),
  })
  const detailEnabled = !scanLive.removed && !scanLive.forbidden
  const detailQuery = useScanDetail(scanId, {
    pollEnabled: scanLive.pollingAllowed,
    live: scanLive.isLive,
    enabled: detailEnabled,
  })
  const scan = detailQuery.data ?? null
  const scanStatus = scan?.status ?? null
  const syncScanStatus = scanLive.syncStatus
  useEffect(() => {
    syncScanStatus(scanStatus)
  }, [scanStatus, syncScanStatus])
  const active = isScanActive(scan?.status)
  const paused = scan?.status === 'paused'

  const summaryQuery = useScanSummary(scanId, active, {
    pollEnabled: scanLive.pollingAllowed,
    live: scanLive.isLive,
    paused,
    enabled: detailEnabled,
  })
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
      await invalidateAfterScanMutation(queryClient)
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
        viewTransition: true,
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
    () => scan?.target_preview ?? [],
    [scan?.target_preview]
  )
  const targetCount = scan?.target_count
  const targetSummaryText =
    targetCount !== undefined
      ? targetCount === 0
        ? '暂无目标'
        : `${targetSummary(targetValues, 2)}${
            targetCount > 2 ? ` · 共 ${targetCount} 个目标` : ''
          }`
      : targetSummary(targetValues, 2)
  const descriptionText = scan
    ? [
        targetSummaryText,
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
              <LiveStatus
                state={
                  scan.status === 'paused' && scanLive.state === 'live'
                    ? 'paused'
                    : scanLive.state
                }
                lastSyncedAt={scanLive.lastSyncedAt}
                onRetry={scanLive.retry}
              />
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
              allowedActions={scan.allowed_actions}
              pending={pending || scanLive.actionsUnconfirmed}
              onLifecycle={(action) => void handleLifecycle(action)}
              onRestart={() => void handleRestart()}
              onExport={(format) => void exportReport(format)}
              onBack={() =>
                void navigate({ to: '/scans', viewTransition: true })
              }
            />
          ) : null
        }
      />

      {scanLive.removed ? (
        <Alert variant='destructive'>
          <AlertTitle>任务已删除</AlertTitle>
          <AlertDescription className='flex flex-wrap items-center gap-2'>
            <span>该任务及其记录已被删除，当前内容不再可用。</span>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() =>
                void navigate({ to: '/scans', viewTransition: true })
              }
            >
              返回任务列表
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}
      {scanLive.forbidden ? (
        <Alert variant='destructive'>
          <AlertTitle>访问已失效</AlertTitle>
          <AlertDescription>
            实时订阅已停止；请刷新页面或重新登录后继续查看。
          </AlertDescription>
        </Alert>
      ) : null}
      {scanLive.terminalSync === 'partial' ? (
        <Alert>
          <AlertTitle>任务已结束，部分数据待同步</AlertTitle>
          <AlertDescription className='flex flex-wrap items-center gap-2'>
            <span>部分结果未能刷新，当前展示的可能是上一次同步的数据。</span>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={scanLive.retryTerminalSync}
            >
              重试同步
            </Button>
          </AlertDescription>
        </Alert>
      ) : null}

      <QueryState
        isLoading={detailQuery.isLoading}
        isError={detailQuery.isError}
        error={detailQuery.error}
        onRetry={() => void detailQuery.refetch()}
        emptyTitle='任务不存在'
        isEmpty={!detailQuery.isLoading && !detailQuery.isError && !scan}
        emptyDescription='该任务可能已被删除，或链接中的任务 ID 无效。'
      >
        {scan && !scanLive.removed && !scanLive.forbidden ? (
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
                summaryError={summaryQuery.error}
                targetsTotal={targetCount}
                projectName={projectName}
                strategyTitle={strategyTitles[scan.pipeline] ?? scan.pipeline}
              />
            </TabsContent>

            <TabsContent value='assets' className='mt-4'>
              {activeTab === 'assets' ? (
                <Suspense fallback={<TabFallback />}>
                  <ScanAssetsTab
                    scanId={scan.id}
                    assetCounts={summaryQuery.data?.asset_counts ?? {}}
                    active={active && scanLive.shouldPoll}
                  />
                </Suspense>
              ) : null}
            </TabsContent>

            <TabsContent value='diff' className='mt-4'>
              {activeTab === 'diff' ? (
                <Suspense fallback={<TabFallback />}>
                  <ScanDiffTab
                    scanId={scan.id}
                    status={scan.status}
                    active={active && scanLive.shouldPoll}
                  />
                </Suspense>
              ) : null}
            </TabsContent>

            <TabsContent value='stages' className='mt-4'>
              {activeTab === 'stages' ? (
                <Suspense fallback={<TabFallback />}>
                  <ScanStagesTab stages={scan.stages} />
                </Suspense>
              ) : null}
            </TabsContent>

            <TabsContent value='log' className='mt-4'>
              {activeTab === 'log' ? (
                <Suspense fallback={<TabFallback />}>
                  <ScanLogTab
                    key={scan.id}
                    scanId={scan.id}
                    active={active}
                    live={scanLive.isLive}
                    pollEnabled={scanLive.pollingAllowed && scanLive.shouldPoll}
                    refreshKey={eventsRefreshKey}
                    eventWindow={scanLive.capabilities.eventWindow}
                    capabilitiesReady={scanLive.capabilities.resolved}
                  />
                </Suspense>
              ) : null}
            </TabsContent>
          </Tabs>
        ) : null}
      </QueryState>
    </Main>
  )
}
