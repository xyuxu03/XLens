import { useState } from 'react'
import { getRouteApi } from '@tanstack/react-router'
import {
  DatabaseIcon,
  FileCheck2Icon,
  LoaderIcon,
  RadioIcon,
} from 'lucide-react'
import { useCapabilities } from '@/hooks/use-capabilities'
import { Card, CardContent } from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Main } from '@/components/layout/main'
import { PageHeader } from '@/components/shared'
import { LookupTab } from './components/lookup-tab'
import { TasksTab } from './components/tasks-tab'
import { useICPLookup, useICPProjects, useICPTasks } from './query'
import {
  clearRecentQueries,
  loadRecentQueries,
  rememberRecentQuery,
  type IcpSearch,
  type IcpTab,
} from './utils'

const route = getRouteApi('/_authenticated/icp/')

type FiltersPatch = Partial<IcpSearch>

/** ICP 备案：同步查询 + 异步任务 */
export function ICP() {
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const { canWrite } = useCapabilities()

  const tab = (search.tab ?? 'lookup') as IcpTab
  const projectId = search.project_id ?? ''
  const status = search.status ?? ''
  const q = search.q ?? ''
  const page = search.page ?? 1
  const pageSize = search.pageSize ?? 10

  const [lookupInput, setLookupInput] = useState('')
  const [lookupQuery, setLookupQuery] = useState('')
  const [recent, setRecent] = useState<string[]>(() => loadRecentQueries())

  const lookup = useICPLookup(lookupQuery)
  const projectsQuery = useICPProjects()
  const tasksQuery = useICPTasks({
    project_id: projectId || undefined,
    status: (status || undefined) as Api.Enrich.TaskStatus | undefined,
    q: q || undefined,
    limit: pageSize,
    offset: (page - 1) * pageSize,
  })

  const projects = projectsQuery.data ?? []
  const taskData = tasksQuery.data
  const tasks = taskData?.items ?? []
  const stats = taskData?.stats

  function setSearch(patch: FiltersPatch) {
    void navigate({
      to: '/icp',
      search: {
        tab,
        project_id: projectId,
        status,
        q,
        page,
        pageSize,
        ...patch,
      } satisfies IcpSearch,
      replace: true,
    })
  }

  function runLookup(value: string) {
    const next = value.trim()
    if (!next) return
    setLookupInput(next)
    setRecent(rememberRecentQuery(next))
    if (next === lookupQuery) void lookup.refetch()
    else setLookupQuery(next)
  }

  function clearRecent() {
    clearRecentQueries()
    setRecent([])
  }

  const statItems = [
    {
      key: 'records',
      label: '当前查询记录',
      value: (lookup.data?.total ?? 0).toLocaleString('zh-CN'),
      icon: FileCheck2Icon,
      className: 'text-primary',
    },
    {
      key: 'tasks',
      label: '异步任务',
      value: (taskData?.total ?? 0).toLocaleString('zh-CN'),
      icon: DatabaseIcon,
      className: 'text-info',
    },
    {
      key: 'running',
      label: '运行中',
      value: (stats?.running ?? 0).toLocaleString('zh-CN'),
      icon: LoaderIcon,
      className: 'text-warning',
    },
    {
      key: 'completed',
      label: '已完成',
      value: (stats?.completed ?? 0).toLocaleString('zh-CN'),
      icon: RadioIcon,
      className: 'text-success',
    },
  ]

  return (
    <Main className='flex flex-1 flex-col gap-4 sm:gap-6'>
      <PageHeader
        title='ICP 备案'
        description='工信部备案查询与异步任务：支持网站、APP、小程序与快应用'
      />

      <div className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
        {statItems.map((item) => {
          const Icon = item.icon
          return (
            <Card key={item.key}>
              <CardContent className='flex items-center gap-3'>
                <span className='flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted'>
                  <Icon
                    aria-hidden='true'
                    className={`size-4 ${item.className}`}
                  />
                </span>
                <div className='min-w-0'>
                  <div className='truncate text-lg leading-tight font-semibold tabular-nums'>
                    {item.value}
                  </div>
                  <div className='truncate text-xs text-muted-foreground'>
                    {item.label}
                  </div>
                </div>
              </CardContent>
            </Card>
          )
        })}
      </div>

      <Tabs
        value={tab}
        onValueChange={(next) => setSearch({ tab: next as IcpTab, page: 1 })}
        className='gap-3'
      >
        <TabsList className='h-auto w-full flex-wrap justify-start'>
          <TabsTrigger value='lookup' className='h-8 flex-none'>
            备案查询
          </TabsTrigger>
          <TabsTrigger value='tasks' className='h-8 flex-none'>
            异步任务
            <span className='font-mono text-xs text-muted-foreground tabular-nums'>
              {taskData?.total ?? 0}
            </span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value='lookup' className='mt-0'>
          <LookupTab
            input={lookupInput}
            onInputChange={setLookupInput}
            onSubmit={() => runLookup(lookupInput)}
            onQuickSearch={runLookup}
            query={lookup}
            recent={recent}
            onClearRecent={clearRecent}
          />
        </TabsContent>

        <TabsContent value='tasks' className='mt-0'>
          <TasksTab
            canWrite={canWrite}
            tasks={tasks}
            total={taskData?.total ?? 0}
            stats={stats}
            projects={projects}
            projectId={projectId}
            status={status}
            q={q}
            page={page}
            pageSize={pageSize}
            isLoading={tasksQuery.isLoading}
            isFetching={tasksQuery.isFetching}
            isError={tasksQuery.isError}
            error={tasksQuery.error}
            onFiltersChange={setSearch}
            onRefresh={() => void tasksQuery.refetch()}
          />
        </TabsContent>
      </Tabs>
    </Main>
  )
}
