import { useMemo, useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import { RotateCwIcon, SparklesIcon } from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ServerDataTable } from '@/components/data-table/server-data-table'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { buildCandidateColumns } from '@/features/endpoints/components/candidate-columns'
import { CandidateDetailSheet } from '@/features/endpoints/components/candidate-detail-sheet'
import { EndpointAIDialog } from '@/features/endpoints/components/endpoint-ai-dialog'
import { ActionsTab } from './components/actions-tab'
import { AISettingsTab } from './components/ai-settings-tab'
import { ChatPanel } from './components/chat-panel'
import { InsightsTab } from './components/insights-tab'
import { RunsTab } from './components/runs-tab'
import { useAICandidates, useAIConfig, useAIProjects } from './query'
import { type AITab } from './utils'

const route = getRouteApi('/_authenticated/ai/')
const ALL_PROJECTS = '__all__'

export function AIWorkbench() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite } = useCapabilities()

  const tab = (search.tab ?? 'chat') as AITab
  const projectId = search.project_id ?? ''

  const configQuery = useAIConfig()
  const projectsQuery = useAIProjects()
  const projects = useMemo(() => projectsQuery.data ?? [], [projectsQuery.data])
  const enabled = configQuery.data?.enabled ?? false

  const [candidatePage, setCandidatePage] = useState(0)
  const [candidateSize, setCandidateSize] = useState(20)
  const [candidateDetail, setCandidateDetail] =
    useState<Api.AI.EndpointCandidate | null>(null)
  const [aiOpen, setAiOpen] = useState(false)

  const candidatesQuery = useAICandidates(
    projectId || undefined,
    candidateSize,
    candidatePage * candidateSize
  )
  const candidates = candidatesQuery.data?.items ?? []
  const candidateTotal = candidatesQuery.data?.total ?? 0

  const setSearch = (patch: { tab?: AITab; project_id?: string }) => {
    void navigate({
      to: '/ai',
      search: {
        tab,
        project_id: projectId || undefined,
        ...patch,
      },
      replace: true,
    })
  }

  const candidateColumns = buildCandidateColumns({
    onDetail: setCandidateDetail,
    onCopyCurl: (candidate) => {
      void navigator.clipboard.writeText(
        `curl -X ${candidate.method.toUpperCase()} '${candidate.url}'`
      )
    },
  })

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='AI 工作台'
        description='流式对话、运行记录、洞察、审批与接口候选'
        actions={
          <>
            <Select
              value={projectId || ALL_PROJECTS}
              onValueChange={(value) =>
                setSearch({
                  project_id: value === ALL_PROJECTS ? undefined : value,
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
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => setAiOpen(true)}
            >
              <SparklesIcon />
              AI API 发现
            </Button>
            <Button
              type='button'
              variant='ghost'
              size='sm'
              onClick={() => void configQuery.refetch()}
              disabled={configQuery.isFetching}
            >
              <RotateCwIcon
                className={configQuery.isFetching ? 'animate-spin' : ''}
              />
              刷新
            </Button>
          </>
        }
      />

      <Tabs
        value={tab}
        onValueChange={(next) => setSearch({ tab: next as AITab })}
        className='gap-3'
      >
        <TabsList className='h-auto w-full flex-wrap justify-start'>
          <TabsTrigger value='chat' className='h-8 flex-none'>
            对话
          </TabsTrigger>
          <TabsTrigger value='runs' className='h-8 flex-none'>
            运行
          </TabsTrigger>
          <TabsTrigger value='insights' className='h-8 flex-none'>
            洞察
          </TabsTrigger>
          <TabsTrigger value='actions' className='h-8 flex-none'>
            审批
          </TabsTrigger>
          <TabsTrigger value='candidates' className='h-8 flex-none'>
            候选
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {candidateTotal}
            </span>
          </TabsTrigger>
          <TabsTrigger value='settings' className='h-8 flex-none'>
            设置
          </TabsTrigger>
        </TabsList>

        <TabsContent value='chat' className='mt-0'>
          <ChatPanel
            enabled={enabled}
            projectId={projectId || undefined}
            onGoSettings={() => setSearch({ tab: 'settings' })}
            onPendingAction={() => setSearch({ tab: 'actions' })}
          />
        </TabsContent>

        <TabsContent value='runs' className='mt-0'>
          <RunsTab projectId={projectId || undefined} canWrite={canWrite} />
        </TabsContent>

        <TabsContent value='insights' className='mt-0'>
          <InsightsTab projectId={projectId || undefined} />
        </TabsContent>

        <TabsContent value='actions' className='mt-0'>
          <ActionsTab projectId={projectId || undefined} canWrite={canWrite} />
        </TabsContent>

        <TabsContent value='candidates' className='mt-0'>
          <ServerDataTable
            caption='AI 端点候选'
            columns={candidateColumns}
            data={candidates}
            total={candidateTotal}
            pagination={{ pageIndex: candidatePage, pageSize: candidateSize }}
            onPaginationChange={(updater) => {
              const next =
                typeof updater === 'function'
                  ? updater({
                      pageIndex: candidatePage,
                      pageSize: candidateSize,
                    })
                  : updater
              setCandidatePage(next.pageIndex)
              setCandidateSize(next.pageSize)
            }}
            pageSizes={[20, 50, 100]}
            isLoading={candidatesQuery.isLoading}
            isFetching={candidatesQuery.isFetching}
            error={
              candidatesQuery.error instanceof Error
                ? candidatesQuery.error
                : null
            }
            onRetry={() => void candidatesQuery.refetch()}
            emptyMessage='暂无 AI 接口候选，点击右上角「AI API 发现」开始'
            getRowId={(row) => row.id}
          />
        </TabsContent>

        <TabsContent value='settings' className='mt-0'>
          <AISettingsTab />
        </TabsContent>
      </Tabs>

      <CandidateDetailSheet
        key={candidateDetail?.id ?? 'candidate-none'}
        candidate={candidateDetail}
        onOpenChange={(open) => {
          if (!open) setCandidateDetail(null)
        }}
      />

      <EndpointAIDialog
        open={aiOpen}
        onOpenChange={setAiOpen}
        projectId={projectId}
        projects={projects}
      />
    </Main>
  )
}
